package controller

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/session"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
)

// legacyNameEngine wires the session stack the way web.go does — the adopt middleware in
// front of the store registered under the fork's cookie name — and puts one API route behind
// checkAPIAuth.
func legacyNameEngine(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dbDir := t.TempDir()
	t.Setenv("XUI_DB_FOLDER", dbDir)
	dbtest.InitDB(t, filepath.Join(dbDir, "sulduz_xui.db"))
	if err := database.GetDB().Create(&model.User{Username: "wizwiz", Password: "x"}).Error; err != nil {
		t.Fatalf("seed user: %v", err)
	}

	engine := gin.New()
	engine.Use(session.AdoptLegacySessionCookie)
	engine.Use(sessions.Sessions(session.SessionCookieName, cookie.NewStore([]byte("legacy-name-test-secret"))))
	engine.GET("/test-login", func(c *gin.Context) {
		var a APIController
		u, err := a.userService.GetFirstUser()
		if err != nil {
			c.Status(http.StatusInternalServerError)
			return
		}
		if err := session.SetLoginUser(c, u); err != nil {
			c.Status(http.StatusInternalServerError)
			return
		}
		c.Status(http.StatusOK)
	})
	var a APIController
	api := engine.Group("/panel/api")
	api.Use(a.checkAPIAuth)
	api.GET("/ping", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"reached": true})
	})
	return engine
}

func setCookieValues(rec *httptest.ResponseRecorder) map[string]string {
	out := map[string]string{}
	for _, line := range rec.Header().Values("Set-Cookie") {
		name, rest, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		value, _, _ := strings.Cut(rest, ";")
		out[name] = value
	}
	return out
}

// An integration written against the upstream panel names its session cookie "3x-ui": it
// stores that one and sends it back. The fork renamed its cookie, so on 3.12.5-sx such a
// login answered 200 and left the caller anonymous on every call after it — the reported
// "WizWiz cannot log in". A scripted caller therefore has to be served both names, and the
// old name alone has to authenticate the next request.
func TestUpstreamCookieNameAuthenticatesTheAPISession(t *testing.T) {
	engine := legacyNameEngine(t)

	login := httptest.NewRecorder()
	engine.ServeHTTP(login, httptest.NewRequest(http.MethodGet, "/test-login", nil))
	if login.Code != http.StatusOK {
		t.Fatalf("login status = %d, want 200; body=%s", login.Code, login.Body.String())
	}
	issued := setCookieValues(login)
	if issued[session.SessionCookieName] == "" {
		t.Fatalf("login issued no %s cookie: %v", session.SessionCookieName, issued)
	}
	legacy := issued[session.LegacySessionCookieName]
	if legacy == "" {
		t.Fatalf("login issued no %s cookie for a scripted caller: %v",
			session.LegacySessionCookieName, issued)
	}
	if legacy != issued[session.SessionCookieName] {
		t.Fatalf("%s = %q, want the same session as %s",
			session.LegacySessionCookieName, legacy, session.SessionCookieName)
	}

	ping := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/panel/api/ping", nil)
	req.Header.Set("Cookie", session.LegacySessionCookieName+"="+legacy)
	engine.ServeHTTP(ping, req)
	if ping.Code != http.StatusOK || !strings.Contains(ping.Body.String(), `"reached":true`) {
		t.Fatalf("api call with only %s = %d %s, want the handler",
			session.LegacySessionCookieName, ping.Code, ping.Body.String())
	}
}

// The same request as a browser keeps one cookie name, because the fork's rename exists to
// stop two panels on one host reading each other's session.
func TestBrowserSessionKeepsASingleCookieName(t *testing.T) {
	engine := legacyNameEngine(t)

	login := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/test-login", nil)
	req.Header.Set("Origin", "https://dash.example")
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 "+
		"(KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	engine.ServeHTTP(login, req)
	issued := setCookieValues(login)
	if issued[session.SessionCookieName] == "" {
		t.Fatalf("browser login lost its own cookie: %v", issued)
	}
	if _, ok := issued[session.LegacySessionCookieName]; ok {
		t.Fatalf("browser login was issued %s too: %v", session.LegacySessionCookieName, issued)
	}
}

// Rejections are what the owner has to read after a failed attempt, and until now the panel
// answered them with a bare status code. A caller that showed credentials gets one line
// naming what it presented — names and presence only, never the values.
func TestUnauthenticatedAPICallLogsWhatTheCallerPresented(t *testing.T) {
	engine := legacyNameEngine(t)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/panel/api/ping", nil)
	req.RemoteAddr = "203.0.113.7:40000"
	req.Header.Set("Cookie", session.LegacySessionCookieName+"=stale-value")
	engine.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}

	var line string
	for _, l := range logger.GetLogs(80, "WARNING") {
		if strings.Contains(l, "api auth rejected") && strings.Contains(l, "/panel/api/ping") {
			line = l
			break
		}
	}
	if line == "" {
		t.Fatal("an unauthenticated API call left no rejection line")
	}
	if !strings.Contains(line, "session=true") || !strings.Contains(line, "legacy_session=true") {
		t.Fatalf("rejection line does not name the presented cookie: %s", line)
	}
	if !strings.Contains(line, `IP="203.0.113.7"`) {
		t.Fatalf("rejection line is missing the peer IP: %s", line)
	}
	if strings.Contains(line, "stale-value") {
		t.Fatalf("rejection line leaked a cookie value: %s", line)
	}
}

// A caller with nothing at all is an anonymous scan of the public internet, and the journal
// has to stay readable through one.
func TestAnonymousAPICallIsNotLogged(t *testing.T) {
	engine := legacyNameEngine(t)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/panel/api/ping", nil)
	req.RemoteAddr = "203.0.113.8:40000"
	engine.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
	for _, l := range logger.GetLogs(80, "WARNING") {
		if strings.Contains(l, "api auth rejected") && strings.Contains(l, "203.0.113.8") {
			t.Fatalf("an anonymous scan was logged: %s", l)
		}
	}
}
