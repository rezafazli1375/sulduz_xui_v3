package web

import (
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

// panelMount returns the URI prefix initRouter attaches the whole panel surface
// under, read through the same setting the router consults so the two can never
// drift. The fork ships "/sulduzxui/" (upstream ships "/") because a 3X-UI panel
// installed beside this one owns "/panel/"; an installed Sulduz panel therefore
// serves /sulduzxui/panel/api/… and /sulduzxui/login.
//
// Tests that dial the router have to build their URLs from this value instead of
// assuming the root mount: on the fork's factory settings an unprefixed "/…"
// request hits the SPA fallback, not the API. The returned string has no trailing
// slash, so `srv.URL + panelMount(t) + "/panel/api/mcp"` reads naturally and
// collapses to the upstream layout whenever the mount is the root path.
func panelMount(t *testing.T) string {
	t.Helper()
	basePath, err := (&service.SettingService{}).GetBasePath()
	if err != nil {
		t.Fatalf("read webBasePath: %v", err)
	}
	return strings.TrimSuffix(basePath, "/")
}
