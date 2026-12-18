package service

import (
	"encoding/json"
	"net"
	"strconv"
	"strings"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
)

// This fork keeps Xray's two credential-less loopback listeners off the ports
// upstream 3X-UI uses, which is what lets a Sulduz panel and a 3X-UI panel run on
// the same host: the api inbound lives on defaultXrayAPIPort (62790) instead of
// upstreamXrayAPIPort (62789), and metrics on forkXrayMetricsPort (11112) instead
// of upstreamXrayMetricsPort (11111). internal/web/service/config.json carries
// those numbers for a fresh install.
//
// The stored template, though, is data. Importing a backup taken from an older
// Sulduz release — 2.9.4-sx predates the move — or from a 3X-UI database brings
// upstream's ports back, and from then on both cores race for the same two
// sockets: whichever panel starts second loses its API listener, and the panel
// that won is no longer the one the node docs describe. Rewriting the whole
// template would be wrong (an operator may point the api inbound anywhere on
// purpose), so this only moves the two listeners while they still hold upstream's
// factory values.
const (
	upstreamXrayAPIPort     = 62789
	upstreamXrayMetricsPort = 11111
	forkXrayMetricsPort     = 11112
)

// MigrateForkLoopbackPorts re-applies the fork's loopback ports to the stored
// xray template. Idempotent: a template that already carries them (every install
// made from this release) is left untouched, byte for byte.
func (s *SettingService) MigrateForkLoopbackPorts() {
	template, err := s.GetXrayConfigTemplate()
	if err != nil || template == "" {
		if err != nil && !database.IsNotFound(err) {
			logger.Warning("loopback isolation: could not read the config template:", err)
		}
		return
	}
	clean, changed, err := rewriteForkLoopbackPorts(template)
	if err != nil {
		// An unparsable template is the operator's problem to fix in the settings
		// page; guessing a rewrite into it would destroy it.
		logger.Warning("loopback isolation: config template is not JSON, leaving it as stored:", err)
		return
	}
	if !changed {
		return
	}
	if err := s.saveSetting("xrayTemplateConfig", clean); err != nil {
		logger.Warning("loopback isolation: could not save the rewritten template:", err)
		return
	}
	logger.Infof("loopback isolation: the stored template held 3X-UI's ports; api inbound moved to %d and metrics to %d",
		defaultXrayAPIPort, forkXrayMetricsPort)
}

// rewriteForkLoopbackPorts returns the template with upstream's two loopback
// ports replaced by the fork's, and whether anything changed. Decoding with
// UseNumber keeps every other numeric value textual, so a rewrite cannot round a
// large id or reformat a float that the core was happy with.
func rewriteForkLoopbackPorts(template string) (string, bool, error) {
	dec := json.NewDecoder(strings.NewReader(template))
	dec.UseNumber()
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil {
		return template, false, err
	}

	changed := false
	if inbounds, ok := doc["inbounds"].([]any); ok {
		for _, raw := range inbounds {
			inbound, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if tag, _ := inbound["tag"].(string); tag != "api" {
				continue
			}
			if port, ok := inbound["port"].(json.Number); ok && port.String() == strconv.Itoa(upstreamXrayAPIPort) {
				inbound["port"] = json.Number(strconv.Itoa(defaultXrayAPIPort))
				changed = true
			}
		}
	}
	if metrics, ok := doc["metrics"].(map[string]any); ok {
		// Only a loopback metrics endpoint is this fork's concern: a wildcard or
		// public listen was typed deliberately and is not 3X-UI's default shape.
		if listen, ok := metrics["listen"].(string); ok {
			host, port, err := net.SplitHostPort(listen)
			if err == nil && port == strconv.Itoa(upstreamXrayMetricsPort) && hostIsLoopback(host) {
				metrics["listen"] = net.JoinHostPort(host, strconv.Itoa(forkXrayMetricsPort))
				changed = true
			}
		}
	}
	if !changed {
		return template, false, nil
	}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return template, false, err
	}
	return string(out), true, nil
}

func hostIsLoopback(host string) bool {
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}
