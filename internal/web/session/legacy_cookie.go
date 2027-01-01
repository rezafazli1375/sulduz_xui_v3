package session

import (
	"net/http"
	"strings"

	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
)

// LegacySessionCookieName is upstream 3X-UI's session cookie name — the one every
// integration written against the upstream panel (the WizWiz sales bot included)
// reads out of Set-Cookie and puts back on the next request. The fork renamed its own
// cookie to SessionCookieName because cookies key on host and not on port, so a
// browser pointed at two panels on one address would send both values under the name
// "3x-ui" and the session lookup would pick either.
//
// The rename had a side effect upstream never had: a scripted client that names the
// cookie itself never sees ours. Its login answers 200, it carries a "3x-ui" cookie the
// panel did not issue, and every call after it is anonymous — the panel answers 401 on
// /panel/api/* and the bot reports "cannot log in". 3.8.5 could not fail this way
// because the name matched. So the fork accepts the old name on the way in and, for
// callers that are not browsers, also issues it on the way out.
const LegacySessionCookieName = "3x-ui"

// AdoptLegacySessionCookie copies a legacy "3x-ui" cookie onto the name the session
// store reads, for requests that carry no session cookie of the fork's own. The session
// store resolves the cookie from the request headers, so rewriting them here is enough
// to give the caller its session back; nothing is sent back to the caller.
//
// Registered before sessions.Sessions in web.go. A request that carries both names keeps
// its own sulduz_xui, so the two-panels-one-host case the rename was made for is
// untouched: this only ever adds a session for a caller that had none.
func AdoptLegacySessionCookie(c *gin.Context) {
	if c == nil || c.Request == nil {
		return
	}
	if _, err := c.Cookie(SessionCookieName); err == nil {
		return
	}
	legacy, err := c.Cookie(LegacySessionCookieName)
	if err != nil || legacy == "" {
		return
	}
	c.Set(adoptedLegacyKey, true)
	cookie := c.Request.Header.Get("Cookie")
	if cookie == "" {
		c.Request.Header.Set("Cookie", SessionCookieName+"="+legacy)
		return
	}
	c.Request.Header.Set("Cookie", cookie+"; "+SessionCookieName+"="+legacy)
}

// adoptedLegacyKey records that the session cookie was copied from the upstream name, so a
// log line can tell "the caller sent our cookie" apart from "the caller sent the old one".
const adoptedLegacyKey = "legacy_session_adopted"

// UsesLegacySessionName reports whether this request's session arrived under upstream's
// cookie name.
func UsesLegacySessionName(c *gin.Context) bool {
	return c != nil && c.GetBool(adoptedLegacyKey)
}

// HasSessionCookie reports whether the request carries a session cookie under the fork's
// name. Adoption above can add one; UsesLegacySessionName says whether it was there already.
func HasSessionCookie(c *gin.Context) bool {
	if c == nil || c.Request == nil {
		return false
	}
	v, err := c.Cookie(SessionCookieName)
	return err == nil && v != ""
}

// IsScriptedClient reports whether a caller may be served the upstream cookie name as
// well. Only a real browser can end up holding two panels on one address, which is the
// case the fork's own name exists for, and a real browser always carries both a header it
// stamps itself (RequestLooksLikeBrowser) and a user agent the platform hands it — every
// desktop and mobile browser starts that string with "Mozilla/". A tool that copies a
// Referer or an Origin into its request keeps its own agent ("curl/8", "python-requests",
// Go-http-client, nothing at all), and a tool is precisely the kind of caller written
// against upstream's cookie name.
//
// This gates the extra cookie only. It changes no security decision: CSRF keeps using
// RequestLooksLikeBrowser, and a mirrored cookie carries a value signed with this panel's
// own secret, so it authenticates nothing the caller could not already present.
func IsScriptedClient(c *gin.Context) bool {
	if c == nil || c.Request == nil {
		return true
	}
	if !RequestLooksLikeBrowser(c) {
		return true
	}
	return !strings.HasPrefix(c.Request.Header.Get("User-Agent"), "Mozilla/")
}

// MirrorLegacySetCookies repeats every session Set-Cookie line the store just wrote under
// the upstream name. It runs right after a save, while the response headers are still
// open, and keeps the attributes of the original line (Path, Max-Age, Expires, HttpOnly,
// Secure, SameSite) verbatim — a delete has to be mirrored as a delete, or the caller
// keeps a session cookie the panel has already dropped.
//
// Only scripted callers get the extra cookie. A browser is the one caller that can
// hold two panels on one host, which is why the fork name exists; a script drives a
// single panel and needs the name its integration was written against.
func MirrorLegacySetCookies(c *gin.Context) {
	if !IsScriptedClient(c) {
		return
	}
	h := c.Writer.Header()
	for {
		lines := h.Values("Set-Cookie")
		added := false
		for _, line := range lines {
			name, rest, ok := strings.Cut(line, "=")
			if !ok || !isSessionCookieName(name) {
				continue
			}
			mirrored := LegacySessionCookieName + strings.TrimPrefix(name, SessionCookieName) + "=" + rest
			if containsLine(lines, mirrored) {
				continue
			}
			h.Add("Set-Cookie", mirrored)
			// Re-read: gorilla chunks a long value over several names, and the line
			// just added is itself one of the names a later pass would mirror.
			added = true
			break
		}
		if !added {
			return
		}
	}
}

// containsLine reports whether an identical Set-Cookie line is already queued, which is
// how the mirror stays idempotent across a second save in the same request.
func containsLine(lines []string, want string) bool {
	for _, line := range lines {
		if line == want {
			return true
		}
	}
	return false
}

// isSessionCookieName accepts the session cookie and the chunked names gorilla/sessions
// writes when a value exceeds the per-cookie size limit ("sulduz_xui1", "sulduz_xui2").
func isSessionCookieName(name string) bool {
	if !strings.HasPrefix(name, SessionCookieName) {
		return false
	}
	rest := name[len(SessionCookieName):]
	if rest == "" {
		return true
	}
	for _, r := range rest {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// saveSession stores the session and mirrors the cookie it wrote onto the legacy name, so
// a caller that only understands "3x-ui" also sees the change — including the saves on the
// invalidation paths, where leaving a live legacy cookie behind would keep a dead session
// in the caller's jar.
func saveSession(c *gin.Context, s sessions.Session) error {
	if err := s.Save(); err != nil {
		return err
	}
	MirrorLegacySetCookies(c)
	return nil
}

// setLegacyCookie mirrors a hand-written cookie line (ClearSession expires the session at
// path "/" in addition to the store's own path) so a legacy caller is logged out too.
func setLegacyCookie(c *gin.Context, cookie *http.Cookie) {
	if !IsScriptedClient(c) {
		return
	}
	legacy := *cookie
	legacy.Name = LegacySessionCookieName
	http.SetCookie(c.Writer, &legacy)
}
