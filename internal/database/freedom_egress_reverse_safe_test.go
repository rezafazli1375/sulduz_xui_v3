package database

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/config"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

const upstreamHardenedTemplate = `{"outbounds":[{"protocol":"freedom","tag":"direct","settings":{"finalRules":[{"action":"block","ip":["geoip:private"]},{"action":"allow"}]}}]}`

// The panel's own upstream hardening ends every freedom outbound with a private
// egress block. On cores 26.5+ that block also drops the egress a reverse tunnel
// delivers, so the fork repairs it after the whole upstream chain.
func TestRewriteFreedomEgressReverseSafe(t *testing.T) {
	tests := []struct {
		name        string
		raw         string
		wantChanged bool
		wantRules   string
	}{
		{
			name:        "upstream private-egress block is stripped",
			raw:         upstreamHardenedTemplate,
			wantChanged: true,
			wantRules:   `[{"action":"allow"}]`,
		},
		{
			name:        "missing finalRules gains an unconditional allow",
			raw:         `{"outbounds":[{"protocol":"freedom","tag":"direct","settings":{"domainStrategy":"AsIs"}}]}`,
			wantChanged: true,
			wantRules:   `[{"action":"allow"}]`,
		},
		{
			name:        "null finalRules gains an unconditional allow",
			raw:         `{"outbounds":[{"protocol":"freedom","tag":"direct","settings":{"finalRules":null}}]}`,
			wantChanged: true,
			wantRules:   `[{"action":"allow"}]`,
		},
		{
			name:        "empty finalRules gains an unconditional allow",
			raw:         `{"outbounds":[{"protocol":"freedom","tag":"direct","settings":{"finalRules":[]}}]}`,
			wantChanged: true,
			wantRules:   `[{"action":"allow"}]`,
		},
		{
			name:        "missing settings is created with the allow",
			raw:         `{"outbounds":[{"protocol":"freedom","tag":"direct"}]}`,
			wantChanged: true,
			wantRules:   `[{"action":"allow"}]`,
		},
		{
			name:        "block-only rules keep the block and gain the allow",
			raw:         `{"outbounds":[{"protocol":"freedom","tag":"direct","settings":{"finalRules":[{"action":"block","ip":["1.2.3.4"]}]}}]}`,
			wantChanged: true,
			wantRules:   `[{"action":"block","ip":["1.2.3.4"]},{"action":"allow"}]`,
		},
		{
			name:        "a narrowed private block stays untouched",
			raw:         `{"outbounds":[{"protocol":"freedom","tag":"direct","settings":{"finalRules":[{"action":"block","ip":["geoip:private"],"network":"tcp"},{"action":"allow"}]}}]}`,
			wantChanged: false,
		},
		{
			name:        "a multi-target private block stays untouched",
			raw:         `{"outbounds":[{"protocol":"freedom","tag":"direct","settings":{"finalRules":[{"action":"block","ip":["geoip:private","1.2.3.4"]},{"action":"allow"}]}}]}`,
			wantChanged: false,
		},
		{
			name:        "already reverse-safe is left alone",
			raw:         `{"outbounds":[{"protocol":"freedom","tag":"direct","settings":{"finalRules":[{"action":"allow"}]}}]}`,
			wantChanged: false,
		},
		{
			name:        "an allow with a match field still needs the plain allow",
			raw:         `{"outbounds":[{"protocol":"freedom","tag":"direct","settings":{"finalRules":[{"action":"allow","ip":["1.2.3.4"]}]}}]}`,
			wantChanged: true,
			wantRules:   `[{"action":"allow","ip":["1.2.3.4"]},{"action":"allow"}]`,
		},
		{
			name:        "an outbound spelled Freedom is repaired too",
			raw:         `{"outbounds":[{"protocol":"Freedom","tag":"direct","settings":{"finalRules":[{"action":"block","ip":["geoip:private"]},{"action":"allow"}]}}]}`,
			wantChanged: true,
			wantRules:   `[{"action":"allow"}]`,
		},
		{
			name:        "another protocol keeps its own rules",
			raw:         `{"outbounds":[{"protocol":"blackhole","tag":"blocked","settings":{"finalRules":[{"action":"block","ip":["geoip:private"]}]}}]}`,
			wantChanged: false,
		},
		{
			name:        "a non-list finalRules is left alone",
			raw:         `{"outbounds":[{"protocol":"freedom","tag":"direct","settings":{"finalRules":{"action":"block"}}}]}`,
			wantChanged: false,
		},
		{
			name:        "a non-map settings is left alone",
			raw:         `{"outbounds":[{"protocol":"freedom","tag":"direct","settings":"none"}]}`,
			wantChanged: false,
		},
		{
			name:        "empty config is untouched",
			raw:         "",
			wantChanged: false,
		},
		{
			name:        "config without outbounds is untouched",
			raw:         `{"inbounds":[]}`,
			wantChanged: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			updated, changed, err := rewriteFreedomEgressReverseSafe(tc.raw)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if changed != tc.wantChanged {
				t.Fatalf("changed = %v, want %v (out: %s)", changed, tc.wantChanged, updated)
			}
			if !tc.wantChanged {
				if updated != tc.raw {
					t.Fatalf("raw config mutated without change flag:\n%s", updated)
				}
				return
			}
			var cfg map[string]any
			if err := json.Unmarshal([]byte(updated), &cfg); err != nil {
				t.Fatalf("updated config is not valid json: %v", err)
			}
			outbound := cfg["outbounds"].([]any)[0].(map[string]any)
			if proto, _ := outbound["protocol"].(string); !strings.EqualFold(proto, "freedom") {
				t.Fatalf("the rewrite touched a non-freedom outbound: %q", proto)
			}
			settings := outbound["settings"].(map[string]any)
			gotRules, _ := json.Marshal(settings["finalRules"])
			if string(gotRules) != tc.wantRules {
				t.Fatalf("finalRules = %s, want %s", gotRules, tc.wantRules)
			}
		})
	}
}

func TestRewriteFreedomEgressReverseSafeInvalidJSON(t *testing.T) {
	_, changed, err := rewriteFreedomEgressReverseSafe("{not json")
	if err == nil {
		t.Fatal("expected a json error for malformed config")
	}
	if changed {
		t.Fatal("malformed config must not report changed")
	}
}

// Split routing, the api inbound and the blackhole outbound are the operator's
// own; the repair may only touch freedom finalRules.
func TestRewriteFreedomEgressReverseSafePreservesTheRestOfTheTemplate(t *testing.T) {
	const raw = `{
		"log":{"loglevel":"warning"},
		"api":{"tag":"api","services":["HandlerService"]},
		"inbounds":[{"listen":"127.0.0.1","port":62790,"protocol":"tunnel","tag":"api"}],
		"metrics":{"listen":"127.0.0.1:11112"},
		"outbounds":[
			{"protocol":"freedom","tag":"direct","settings":{"finalRules":[{"action":"block","ip":["geoip:private"]},{"action":"allow"}]}},
			{"protocol":"blackhole","tag":"blocked","settings":{}}
		],
		"routing":{"domainStrategy":"AsIs","rules":[{"type":"field","ip":["geoip:private"],"outboundTag":"blocked"}]}
	}`
	updated, changed, err := rewriteFreedomEgressReverseSafe(raw)
	if err != nil {
		t.Fatalf("rewrite: %v", err)
	}
	if !changed {
		t.Fatal("the private-egress block must be stripped")
	}
	var before, after map[string]any
	if err := json.Unmarshal([]byte(raw), &before); err != nil {
		t.Fatalf("decode before: %v", err)
	}
	if err := json.Unmarshal([]byte(updated), &after); err != nil {
		t.Fatalf("decode after: %v", err)
	}
	for _, key := range []string{"log", "api", "inbounds", "metrics", "routing"} {
		got, _ := json.Marshal(after[key])
		want, _ := json.Marshal(before[key])
		if string(got) != string(want) {
			t.Fatalf("%s changed:\n got %s\nwant %s", key, got, want)
		}
	}
	outbounds := after["outbounds"].([]any)
	if rules, _ := json.Marshal(outbounds[0].(map[string]any)["settings"].(map[string]any)["finalRules"]); string(rules) != `[{"action":"allow"}]` {
		t.Fatalf("direct finalRules = %s", rules)
	}
	blocked, _ := json.Marshal(outbounds[1])
	if !strings.Contains(string(blocked), "blackhole") {
		t.Fatalf("the blackhole outbound was rewritten: %s", blocked)
	}
}

// A panel that already walked through the upstream chain has those rows recorded,
// so only a seeder registered after them can reach its template.
func TestFreedomEgressReverseSafeFixRunsAfterTheUpstreamChain(t *testing.T) {
	t.Setenv("XUI_DB_FOLDER", t.TempDir())
	if err := InitDB(config.GetDBPath()); err != nil {
		if strings.Contains(err.Error(), "CGO_ENABLED=0") {
			t.Skipf("sqlite needs cgo: %v", err)
		}
		t.Fatalf("init db: %v", err)
	}
	t.Cleanup(func() { _ = CloseDB() })

	// A fresh install pre-seeds the whole finalRules chain, this fix included.
	for _, name := range []string{
		"FreedomFinalRulesReverseFix",
		"FreedomFinalRulesPrivateEgressBlock",
		"UppercaseFreedomFinalRulesFix",
		"FreedomFinalRuleDelayFix",
		"FreedomEgressReverseSafeFix",
	} {
		var count int64
		if err := db.Model(&model.HistoryOfSeeders{}).Where("seeder_name = ?", name).Count(&count).Error; err != nil {
			t.Fatalf("count %s: %v", name, err)
		}
		if count == 0 {
			t.Fatalf("%s is not pre-seeded on a fresh install", name)
		}
	}

	// Stand in for a panel migrated from an upstream 3.12.0 install: its history
	// carries the hardening rows and never saw this seeder.
	seedTemplate(t, upstreamHardenedTemplate)
	if err := db.Where("seeder_name = ?", "FreedomEgressReverseSafeFix").
		Delete(&model.HistoryOfSeeders{}).Error; err != nil {
		t.Fatalf("clear seeder history: %v", err)
	}

	if err := runSeeders(false); err != nil {
		t.Fatalf("runSeeders: %v", err)
	}

	got := storedTemplate(t)
	if strings.Contains(got, `"geoip:private"`) {
		t.Fatalf("the private-egress block survived the repair: %s", got)
	}
	rules := freedomFinalRulesOf(t, got)
	if len(rules) != 1 {
		t.Fatalf("finalRules = %v, want the single unconditional allow", rules)
	}
	if action, _ := rules[0]["action"].(string); action != "allow" || len(rules[0]) != 1 {
		t.Fatalf("finalRules = %v, want exactly one unconditional allow", rules)
	}

	var count int64
	if err := db.Model(&model.HistoryOfSeeders{}).
		Where("seeder_name = ?", "FreedomEgressReverseSafeFix").Count(&count).Error; err != nil {
		t.Fatalf("count the seeder row: %v", err)
	}
	if count == 0 {
		t.Fatal("the repair did not record its seeder row")
	}

	// A second start must not churn the operator's template again.
	before := storedTemplate(t)
	if err := runSeeders(false); err != nil {
		t.Fatalf("second runSeeders: %v", err)
	}
	if again := storedTemplate(t); again != before {
		t.Fatalf("the re-run seed rewrote the template again:\n got %s\nwant %s", again, before)
	}
}

// Clearing the whole chain proves the ordering, not just the rewriter: upstream
// hardens first and the fork has to undo it inside the same pass.
func TestFreedomEgressReverseSafeFixUndoesTheHardeningInOnePass(t *testing.T) {
	t.Setenv("XUI_DB_FOLDER", t.TempDir())
	if err := InitDB(config.GetDBPath()); err != nil {
		if strings.Contains(err.Error(), "CGO_ENABLED=0") {
			t.Skipf("sqlite needs cgo: %v", err)
		}
		t.Fatalf("init db: %v", err)
	}
	t.Cleanup(func() { _ = CloseDB() })

	seedTemplate(t, `{"outbounds":[{"protocol":"freedom","tag":"direct","settings":{"finalRules":[{"action":"allow"}]}}]}`)
	for _, name := range []string{
		"FreedomFinalRulesPrivateEgressBlock",
		"UppercaseFreedomFinalRulesFix",
		"FreedomFinalRuleDelayFix",
		"FreedomEgressReverseSafeFix",
	} {
		if err := db.Where("seeder_name = ?", name).Delete(&model.HistoryOfSeeders{}).Error; err != nil {
			t.Fatalf("clear %s: %v", name, err)
		}
	}

	if err := runSeeders(false); err != nil {
		t.Fatalf("runSeeders: %v", err)
	}

	got := storedTemplate(t)
	if strings.Contains(got, `"geoip:private"`) {
		t.Fatalf("the hardening outran the reverse-safe repair: %s", got)
	}
	rules := freedomFinalRulesOf(t, got)
	if len(rules) != 1 {
		t.Fatalf("finalRules = %v, want the single unconditional allow", rules)
	}
	if action, _ := rules[0]["action"].(string); action != "allow" || len(rules[0]) != 1 {
		t.Fatalf("finalRules = %v, want exactly one unconditional allow", rules)
	}
}

func freedomFinalRulesOf(t *testing.T, raw string) []map[string]any {
	t.Helper()
	var cfg struct {
		Outbounds []struct {
			Protocol string `json:"protocol"`
			Settings struct {
				FinalRules []map[string]any `json:"finalRules"`
			} `json:"settings"`
		} `json:"outbounds"`
	}
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		t.Fatalf("template is not JSON: %v", err)
	}
	for _, ob := range cfg.Outbounds {
		if strings.EqualFold(ob.Protocol, "freedom") {
			return ob.Settings.FinalRules
		}
	}
	t.Fatal("no freedom outbound in the template")
	return nil
}
