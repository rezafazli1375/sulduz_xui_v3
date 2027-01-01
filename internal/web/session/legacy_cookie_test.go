package session

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
)

const testSecret = "01234567890123456789012345678901"

// browserUserAgent is what every desktop and mobile browser puts in front of its UA string,
// and the only thing a copied-Referer tool is missing.
const browserUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 " +
	"(KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

// legacyCompatRouter reproduces the production wiring: the adopt middleware in front of the
// session store, a handler that logs a user in, and one that reports whose session the
// store resolved. The second handler reads the raw payload instead of GetLoginUser so the
// test needs no database.
func legacyCompatRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(AdoptLegacySessionCookie)
	router.Use(sessions.Sessions(SessionCookieName, cookie.NewStore([]byte(testSecret))))
	router.POST("/login", func(c *gin.Context) {
		if err := SetLoginUser(c, &model.User{Id: 7, LoginEpoch: 1}); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"msg": err.Error()})
			return
		}
		c.Status(http.StatusNoContent)
	})
	router.POST("/logout", func(c *gin.Context) {
		if err := ClearSession(c); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"msg": err.Error()})
			return
		}
		c.Status(http.StatusNoContent)
	})
	router.GET("/whoami", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"user": sessions.Default(c).Get(loginUserKey)})
	})
	return router
}

// cookieValues maps the Set-Cookie lines of a response to their values.
func cookieValues(rec *httptest.ResponseRecorder) map[string]string {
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

func TestSetLoginUserIssuesUpstreamCookieNameToScripts(t *testing.T) {
	router := legacyCompatRouter()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/login", nil)
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
	issued := cookieValues(rec)
	fresh, ok := issued[SessionCookieName]
	if !ok || fresh == "" {
		t.Fatalf("login issued no %s cookie: %v", SessionCookieName, issued)
	}
	legacy, ok := issued[LegacySessionCookieName]
	if !ok || legacy == "" {
		t.Fatalf("login issued no %s cookie for a scripted caller: %v", LegacySessionCookieName, issued)
	}
	if legacy != fresh {
		t.Fatalf("%s = %q, want the same value as %s", LegacySessionCookieName, legacy, SessionCookieName)
	}
}

func TestBrowserLoginKeepsOneCookieName(t *testing.T) {
	router := legacyCompatRouter()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/login", nil)
	// A browser is the caller the fork's own name exists for: two panels on one host must
	// not end up handing each other's cookie back and forth.
	req.Header.Set("Origin", "https://dash.example")
	req.Header.Set("User-Agent", browserUserAgent)
	router.ServeHTTP(rec, req)

	issued := cookieValues(rec)
	if _, ok := issued[SessionCookieName]; !ok {
		t.Fatalf("browser login lost its own cookie: %v", issued)
	}
	if _, ok := issued[LegacySessionCookieName]; ok {
		t.Fatalf("browser login was issued %s too: %v", LegacySessionCookieName, issued)
	}
}

// A tool that copies a browser's Referer is still a tool, and it is the caller this
// compatibility exists for, so the user agent has to be what separates the two.
func TestScriptCopyingABrowserHeaderStillGetsBothNames(t *testing.T) {
	router := legacyCompatRouter()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/login", nil)
	req.Header.Set("Referer", "https://dash.example/SulduzServer24/")
	req.Header.Set("User-Agent", "curl/8.5.0")
	router.ServeHTTP(rec, req)

	issued := cookieValues(rec)
	if issued[LegacySessionCookieName] == "" {
		t.Fatalf("a tool with a copied Referer got no %s cookie: %v", LegacySessionCookieName, issued)
	}
	if issued[LegacySessionCookieName] != issued[SessionCookieName] {
		t.Fatalf("%s = %q, want the same session as %s",
			LegacySessionCookieName, issued[LegacySessionCookieName], SessionCookieName)
	}
}

func TestUpstreamCookieNameResolvesTheSession(t *testing.T) {
	router := legacyCompatRouter()

	login := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/login", nil)
	router.ServeHTTP(login, req)
	issued := cookieValues(login)

	// Exactly what a bot written for 3.8.5 sends back: the old name, nothing else.
	rec := httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/whoami", nil)
	req.Header.Set("Cookie", LegacySessionCookieName+"="+issued[LegacySessionCookieName])
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if !strings.Contains(rec.Body.String(), `"user":7`) {
		t.Fatalf("legacy-named session resolved to %s, want user 7", rec.Body.String())
	}
}

func TestOwnSessionCookieIsNeverShadowedByTheLegacyOne(t *testing.T) {
	router := legacyCompatRouter()

	login := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/login", nil)
	router.ServeHTTP(login, req)
	issued := cookieValues(login)

	// Carrying both names is the two-panels-on-one-host case. The request's own
	// sulduz_xui has to win, so a foreign "3x-ui" value cannot borrow this session.
	rec := httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/whoami", nil)
	req.Header.Set("Cookie", SessionCookieName+"=not-a-session; "+LegacySessionCookieName+"="+
		issued[LegacySessionCookieName])
	router.ServeHTTP(rec, req)

	if want := `"user":null`; !strings.Contains(rec.Body.String(), want) {
		t.Fatalf("bad %s cookie resolved to %s, want %s", SessionCookieName, rec.Body.String(), want)
	}
}

func TestLogoutExpiresBothCookieNames(t *testing.T) {
	router := legacyCompatRouter()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/logout", nil)
	req.Header.Set("Cookie", LegacySessionCookieName+"=anything")
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
	var expired, legacy bool
	for _, line := range rec.Header().Values("Set-Cookie") {
		name, _, _ := strings.Cut(line, "=")
		// The store re-encodes the emptied session rather than sending a bare "=", so the
		// clearing that matters is the lifetime on the line.
		cleared := strings.Contains(line, "Max-Age=0") ||
			strings.Contains(line, "Expires=Thu, 01 Jan 1970")
		switch name {
		case SessionCookieName:
			expired = cleared
		case LegacySessionCookieName:
			legacy = cleared
		}
	}
	if !expired {
		t.Fatalf("logout did not clear %s: %v", SessionCookieName, rec.Header().Values("Set-Cookie"))
	}
	if !legacy {
		t.Fatalf("logout left %s live for a scripted caller: %v", LegacySessionCookieName,
			rec.Header().Values("Set-Cookie"))
	}
}

func TestCSRFTokenSaveIsVisibleToUpstreamNamedClient(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(AdoptLegacySessionCookie)
	router.Use(sessions.Sessions(SessionCookieName, cookie.NewStore([]byte(testSecret))))
	router.GET("/csrf", func(c *gin.Context) {
		token, err := EnsureCSRFToken(c)
		if err != nil {
			t.Fatal(err)
		}
		c.String(http.StatusOK, token)
	})

	first := httptest.NewRecorder()
	router.ServeHTTP(first, httptest.NewRequest(http.MethodGet, "/csrf", nil))
	issued := cookieValues(first)
	legacy, ok := issued[LegacySessionCookieName]
	if !ok || legacy == "" {
		t.Fatalf("the anonymous session was not issued as %s: %v", LegacySessionCookieName, issued)
	}

	// The token lives in that session, so sending the old name back must still find it —
	// this is the sequence a scraping client performs before its first unsafe call.
	second := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/csrf", nil)
	req.Header.Set("Cookie", LegacySessionCookieName+"="+legacy)
	router.ServeHTTP(second, req)

	if got, want := second.Body.String(), first.Body.String(); got != want {
		t.Fatalf("second token = %q, want the token from the first call %q", got, want)
	}
}

func TestIsSessionCookieNameCoversChunkedNames(t *testing.T) {
	for _, name := range []string{SessionCookieName, SessionCookieName + "1", SessionCookieName + "12"} {
		if !isSessionCookieName(name) {
			t.Errorf("isSessionCookieName(%q) = false, want true", name)
		}
	}
	for _, name := range []string{LegacySessionCookieName, "x-sulduz_xui", SessionCookieName + "a", ""} {
		if isSessionCookieName(name) {
			t.Errorf("isSessionCookieName(%q) = true, want false", name)
		}
	}
}
