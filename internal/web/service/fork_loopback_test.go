package service

import (
	"encoding/json"
	"strings"
	"testing"
)

// upstreamShapedTemplate is what xrayTemplateConfig holds on a backup taken from a
// 3X-UI panel — or from Sulduz 2.9.4-sx, which predates this fork's port move.
const upstreamShapedTemplate = `{
  "log": {"loglevel": "warning"},
  "inbounds": [
    {"listen": "127.0.0.1", "port": 62789, "protocol": "tunnel", "tag": "api"}
  ],
  "metrics": {"listen": "127.0.0.1:11111", "tag": "metrics_out"}
}`

// apiPortAndMetrics reads back the two loopback listeners a template declares.
func apiPortAndMetrics(t *testing.T, tmpl string) (string, string) {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(tmpl))
	dec.UseNumber()
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil {
		t.Fatalf("template is not parsable: %v\n%s", err, tmpl)
	}
	port := ""
	if inbounds, ok := doc["inbounds"].([]any); ok {
		for _, raw := range inbounds {
			inbound, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if tag, _ := inbound["tag"].(string); tag != "api" {
				continue
			}
			if number, ok := inbound["port"].(json.Number); ok {
				port = number.String()
			}
		}
	}
	listen := ""
	if metrics, ok := doc["metrics"].(map[string]any); ok {
		listen, _ = metrics["listen"].(string)
	}
	return port, listen
}

func TestRewriteForkLoopbackPortsMovesAnImportedUpstreamTemplate(t *testing.T) {
	got, changed, err := rewriteForkLoopbackPorts(upstreamShapedTemplate)
	if err != nil {
		t.Fatalf("rewrite: %v", err)
	}
	if !changed {
		t.Fatalf("the imported template was left alone:\n%s", got)
	}
	if port, listen := apiPortAndMetrics(t, got); port != "62790" || listen != "127.0.0.1:11112" {
		t.Errorf("api port %q, metrics %q; want 62790 and 127.0.0.1:11112\n%s", port, listen, got)
	}
	// Re-running must be a no-op, so repeated boots cannot churn the template.
	again, second, err := rewriteForkLoopbackPorts(got)
	if err != nil {
		t.Fatalf("rewrite twice: %v", err)
	}
	if second || again != got {
		t.Errorf("rewrite is not idempotent: changed = %v\n%s", second, again)
	}
}

func TestRewriteForkLoopbackPortsLeavesTheEmbeddedTemplateAlone(t *testing.T) {
	got, changed, err := rewriteForkLoopbackPorts(xrayTemplateConfig)
	if err != nil {
		t.Fatalf("rewrite: %v", err)
	}
	if changed || got != xrayTemplateConfig {
		t.Errorf("the fork's own template was rewritten (changed = %v):\n%s", changed, got)
	}
}

func TestRewriteForkLoopbackPortsLeavesChosenPortsAlone(t *testing.T) {
	in := `{"inbounds":[{"listen":"127.0.0.1","port":63000,"protocol":"tunnel","tag":"api"}],` +
		`"metrics":{"listen":"127.0.0.1:19999","tag":"metrics_out"}}`
	got, changed, err := rewriteForkLoopbackPorts(in)
	if err != nil {
		t.Fatalf("rewrite: %v", err)
	}
	if changed || got != in {
		t.Errorf("an operator-chosen port moved (changed = %v):\n%s", changed, got)
	}
}

func TestRewriteForkLoopbackPortsLeavesPublicMetricsAlone(t *testing.T) {
	// 0.0.0.0:11111 is not 3X-UI's shape; only the loopback endpoint this fork
	// reserves is theirs to move.
	in := `{"inbounds":[{"listen":"127.0.0.1","port":62789,"protocol":"tunnel","tag":"api"}],` +
		`"metrics":{"listen":"0.0.0.0:11111","tag":"metrics_out"}}`
	got, changed, err := rewriteForkLoopbackPorts(in)
	if err != nil {
		t.Fatalf("rewrite: %v", err)
	}
	if !changed {
		t.Fatalf("the api inbound was not moved:\n%s", got)
	}
	if port, listen := apiPortAndMetrics(t, got); port != "62790" || listen != "0.0.0.0:11111" {
		t.Errorf("api port %q, metrics %q; want 62790 and the untouched 0.0.0.0:11111\n%s", port, listen, got)
	}
}

func TestRewriteForkLoopbackPortsKeepsOtherNumbersTextual(t *testing.T) {
	// A float64 round trip would turn that 20-digit interval into 9e+19, and a
	// template is exactly the place big byte counters live.
	in := `{"apiInterval": 90000000000000000000, "stats": {"responseBytes": true},` +
		`"inbounds":[{"listen":"127.0.0.1","port":62789,"protocol":"tunnel","tag":"api"}]}`
	got, changed, err := rewriteForkLoopbackPorts(in)
	if err != nil {
		t.Fatalf("rewrite: %v", err)
	}
	if !changed {
		t.Fatalf("the api inbound was not moved:\n%s", got)
	}
	if !strings.Contains(got, "90000000000000000000") {
		t.Errorf("a 20-digit number was reformatted:\n%s", got)
	}
	if !strings.Contains(got, `"responseBytes": true`) {
		t.Errorf("the stats section lost its shape:\n%s", got)
	}
}

func TestRewriteForkLoopbackPortsRefusesUnparsableTemplate(t *testing.T) {
	for _, in := range []string{"not json at all", `{"inbounds":`, `["an array"]`, ""} {
		got, changed, err := rewriteForkLoopbackPorts(in)
		if err == nil {
			t.Errorf("%q: want a parse error, got changed = %v", in, changed)
		}
		if got != in || changed {
			t.Errorf("%q: bad input must come back untouched, got %q (changed = %v)", in, got, changed)
		}
	}
}

// A restore onto a host that also runs 3X-UI only stays collision-free if the
// migration reaches the stored template, not just the generated config.
func TestMigrateForkLoopbackPortsStoresTheForkPorts(t *testing.T) {
	setupSettingTestDB(t)
	s := &SettingService{}
	if err := s.saveSetting("xrayTemplateConfig", upstreamShapedTemplate); err != nil {
		t.Fatal(err)
	}
	s.MigrateForkLoopbackPorts()

	stored, err := s.GetXrayConfigTemplate()
	if err != nil {
		t.Fatal(err)
	}
	if port, listen := apiPortAndMetrics(t, stored); port != "62790" || listen != "127.0.0.1:11112" {
		t.Fatalf("stored template kept api = %q, metrics = %q:\n%s", port, listen, stored)
	}
	// reservedAPIPort is what the inbound guards and the subscription refusal read,
	// so it has to agree with the template the core is built from.
	if got := reservedAPIPort(); got != defaultXrayAPIPort {
		t.Errorf("reservedAPIPort() = %d, want %d", got, defaultXrayAPIPort)
	}

	before := stored
	s.MigrateForkLoopbackPorts()
	after, err := s.GetXrayConfigTemplate()
	if err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Errorf("the migration rewrote an already isolated template:\n%s", after)
	}
}

// config.json is the promise; the migration constants must not drift from it.
func TestForkLoopbackConstantsMatchTheEmbeddedTemplate(t *testing.T) {
	if port, listen := apiPortAndMetrics(t, xrayTemplateConfig); port != "62790" || listen != "127.0.0.1:11112" {
		t.Errorf("embedded template carries api = %q, metrics = %q; a co-installed 3X-UI owes it 62790/11112", port, listen)
	}
	if defaultXrayAPIPort != 62790 || forkXrayMetricsPort != 11112 {
		t.Errorf("fork loopback constants moved: api %d, metrics %d", defaultXrayAPIPort, forkXrayMetricsPort)
	}
	if upstreamXrayAPIPort != 62789 || upstreamXrayMetricsPort != 11111 {
		t.Errorf("upstream port constants moved: api %d, metrics %d", upstreamXrayAPIPort, upstreamXrayMetricsPort)
	}
}
