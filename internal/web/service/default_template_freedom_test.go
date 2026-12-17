package service

import (
	"encoding/json"
	"strings"
	"testing"
)

// The embedded template is what every fresh install starts from, so it must not
// carry the freedom strategy keys the core warns about on every config load.
func TestDefaultXrayTemplateKeepsFreedomStrategyOutOfTheLegacyKeys(t *testing.T) {
	var cfg struct {
		Outbounds []map[string]any `json:"outbounds"`
	}
	if err := json.Unmarshal([]byte(xrayTemplateConfig), &cfg); err != nil {
		t.Fatalf("embedded config.json is not JSON: %v", err)
	}
	freedom := 0
	for _, ob := range cfg.Outbounds {
		if ob["protocol"] != "freedom" {
			continue
		}
		freedom++
		tag := ob["tag"]
		if _, ok := ob["targetStrategy"]; ok {
			t.Errorf("freedom outbound %v carries the outbound-root targetStrategy", tag)
		}
		settings, _ := ob["settings"].(map[string]any)
		for _, key := range []string{"domainStrategy", "targetStrategy"} {
			if _, ok := settings[key]; ok {
				t.Errorf("freedom outbound %v carries the deprecated settings.%s", tag, key)
			}
		}
	}
	if freedom == 0 {
		t.Fatal("the default template has no freedom outbound to check")
	}
}

// Sulduz fork: the embedded template is the fresh install's starting point, so
// reverse tunnels have to work from it alone. Cores 26.5+ apply freedom
// finalRules to reverse-delivered egress, which means every freedom outbound
// needs a trailing unconditional allow and must not carry the private-egress
// block upstream seeds. The loopback ports move off 62789 / 11111 so a 3X-UI
// panel can run beside this one.
func TestDefaultXrayTemplateIsReverseSafeAndConflictFree(t *testing.T) {
	var cfg struct {
		Inbounds []struct {
			Port int    `json:"port"`
			Tag  string `json:"tag"`
		} `json:"inbounds"`
		Outbounds []map[string]any `json:"outbounds"`
		Metrics   struct {
			Listen string `json:"listen"`
		} `json:"metrics"`
	}
	if err := json.Unmarshal([]byte(xrayTemplateConfig), &cfg); err != nil {
		t.Fatalf("embedded config.json is not JSON: %v", err)
	}

	freedom := 0
	for _, ob := range cfg.Outbounds {
		if proto, _ := ob["protocol"].(string); !strings.EqualFold(proto, "freedom") {
			continue
		}
		freedom++
		tag := ob["tag"]
		settings, _ := ob["settings"].(map[string]any)
		rules, ok := settings["finalRules"].([]any)
		if !ok || len(rules) == 0 {
			t.Fatalf("freedom outbound %v has no finalRules", tag)
		}
		var sawAllow bool
		for _, r := range rules {
			rule, _ := r.(map[string]any)
			action, _ := rule["action"].(string)
			if action == "block" && isPrivateEgressBlock(rule) {
				t.Fatalf("freedom outbound %v still blocks private egress", tag)
			}
			if action == "allow" && len(rule) == 1 {
				sawAllow = true
			}
		}
		if !sawAllow {
			t.Fatalf("freedom outbound %v has no unconditional allow", tag)
		}
	}
	if freedom == 0 {
		t.Fatal("the default template has no freedom outbound to check")
	}

	for _, in := range cfg.Inbounds {
		if in.Tag == "api" && in.Port == 62789 {
			t.Fatal("the api inbound still holds the upstream 3X-UI port 62789")
		}
	}
	if cfg.Metrics.Listen == "127.0.0.1:11111" {
		t.Fatalf("the metrics listener still holds the upstream port: %s", cfg.Metrics.Listen)
	}
}

func isPrivateEgressBlock(rule map[string]any) bool {
	ips, ok := rule["ip"].([]any)
	if !ok || len(ips) != 1 {
		return false
	}
	s, _ := ips[0].(string)
	return strings.EqualFold(strings.TrimSpace(s), "geoip:private")
}
