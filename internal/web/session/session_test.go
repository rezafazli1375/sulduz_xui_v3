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

func TestSetLoginUserStoresOnlyUserID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(sessions.Sessions(SessionCookieName, cookie.NewStore([]byte("01234567890123456789012345678901"))))
	router.GET("/", func(c *gin.Context) {
		if err := SetLoginUser(c, &model.User{Id: 7, Username: "admin", Password: "hash"}); err != nil {
			t.Fatal(err)
		}
		got := sessions.Default(c).Get(loginUserKey)
		if got != 7 {
			t.Fatalf("stored session payload = %#v, want user id only", got)
		}
		c.Status(http.StatusNoContent)
	})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusNoContent)
	}
}

func TestSessionUserIDSupportsLegacyUserPayload(t *testing.T) {
	id, ok := sessionUserID(model.User{Id: 11, Username: "admin", Password: "hash"})
	if !ok || id != 11 {
		t.Fatalf("legacy session payload resolved to (%d, %v), want (11, true)", id, ok)
	}
	id, ok = sessionUserID(&model.User{Id: 12, Username: "admin", Password: "hash"})
	if !ok || id != 12 {
		t.Fatalf("legacy pointer session payload resolved to (%d, %v), want (12, true)", id, ok)
	}
}

// loginWithPlantedToken mints an anonymous session carrying a CSRF token, then
// serves a login that carries that cookie back. It returns both tokens.
func loginWithPlantedToken(t *testing.T, browser bool) (planted, afterLogin string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(sessions.Sessions(SessionCookieName, cookie.NewStore([]byte("01234567890123456789012345678901"))))
	router.GET("/csrf", func(c *gin.Context) {
		planted, _ = EnsureCSRFToken(c)
		c.Status(http.StatusNoContent)
	})
	router.GET("/login", func(c *gin.Context) {
		if err := SetLoginUser(c, &model.User{Id: 7}); err != nil {
			t.Fatal(err)
		}
		afterLogin, _ = EnsureCSRFToken(c)
		c.Status(http.StatusNoContent)
	})
	first := httptest.NewRecorder()
	router.ServeHTTP(first, httptest.NewRequest(http.MethodGet, "/csrf", nil))
	req := httptest.NewRequest(http.MethodGet, "/login", nil)
	if browser {
		// Every modern browser stamps these on a same-origin POST.
		req.Header.Set("Origin", "https://panel.example.com")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
	}
	for _, cookie := range first.Result().Cookies() {
		req.AddCookie(cookie)
	}
	router.ServeHTTP(httptest.NewRecorder(), req)
	if planted == "" || afterLogin == "" {
		t.Fatalf("CSRF token before login %q, after login %q; want both minted", planted, afterLogin)
	}
	return planted, afterLogin
}

// Anyone can fetch an anonymous session with its CSRF token and plant that cookie in a
// browser from a sibling host; the token must not survive the login it was planted for.
func TestSetLoginUserReplacesThePreLoginCSRFToken(t *testing.T) {
	planted, afterLogin := loginWithPlantedToken(t, true)
	if afterLogin == planted {
		t.Fatalf("a browser login kept the planted CSRF token %q", afterLogin)
	}
}

// Sulduz fork: the operator's bot authenticates with the panel credentials from a
// script that sends no browser headers and reuses the token it fetched before the
// login, exactly as 3.8.5 allowed. Only the browser-facing protection is kept.
func TestSetLoginUserKeepsThePreLoginCSRFTokenForScriptedClients(t *testing.T) {
	planted, afterLogin := loginWithPlantedToken(t, false)
	if afterLogin != planted {
		t.Fatalf("CSRF token before login %q, after login %q; want the scripted client to keep it", planted, afterLogin)
	}
}

// RequestLooksLikeBrowser is the single predicate the CSRF scope rests on, so every
// header a user agent can stamp must count as a browser context — and nothing a bare
// curl run produces may.
func TestRequestLooksLikeBrowser(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name    string
		headers map[string]string
		raw     [][2]string
		want    bool
	}{
		{name: "bare request"},
		{name: "content type only", headers: map[string]string{"Content-Type": "application/x-www-form-urlencoded"}},
		{name: "user agent only", headers: map[string]string{"User-Agent": "curl/8.5.0"}},
		{name: "origin", headers: map[string]string{"Origin": "https://panel.example.com"}, want: true},
		{name: "referer", headers: map[string]string{"Referer": "https://panel.example.com/login"}, want: true},
		{name: "sec-fetch-site", headers: map[string]string{"Sec-Fetch-Site": "same-origin"}, want: true},
		{name: "sec-fetch-dest", headers: map[string]string{"Sec-Fetch-Dest": "empty"}, want: true},
		{name: "non-canonical sec-fetch key", raw: [][2]string{{"sec-fetch-mode", "cors"}}, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/login", nil)
			for k, v := range tc.headers {
				c.Request.Header.Set(k, v)
			}
			for _, kv := range tc.raw {
				c.Request.Header[kv[0]] = []string{kv[1]}
			}
			if got := RequestLooksLikeBrowser(c); got != tc.want {
				t.Fatalf("RequestLooksLikeBrowser = %v, want %v", got, tc.want)
			}
		})
	}

	// A nil context must not panic: helpers call this on the way to an error path.
	if RequestLooksLikeBrowser(nil) {
		t.Fatal("nil context reported a browser")
	}
}

// The login itself has to end with a token in the session even when the client
// never fetched one, so the login response is never empty for a fresh session and
// the token it carries validates on the next request.
func TestSetLoginUserMintsAUsableTokenWhenTheSessionHadNone(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(sessions.Sessions(SessionCookieName, cookie.NewStore([]byte("01234567890123456789012345678901"))))
	router.GET("/login", func(c *gin.Context) {
		if err := SetLoginUser(c, &model.User{Id: 7}); err != nil {
			t.Fatal(err)
		}
		token, err := EnsureCSRFToken(c)
		if err != nil {
			t.Fatal(err)
		}
		c.String(http.StatusOK, token)
	})
	router.POST("/mutate", func(c *gin.Context) {
		if !ValidateCSRFToken(c) {
			c.Status(http.StatusForbidden)
			return
		}
		c.Status(http.StatusNoContent)
	})

	login := httptest.NewRecorder()
	router.ServeHTTP(login, httptest.NewRequest(http.MethodGet, "/login", nil))
	token := strings.TrimSpace(login.Body.String())
	if token == "" {
		t.Fatal("the logged-in session carries no CSRF token")
	}

	posted := httptest.NewRequest(http.MethodPost, "/mutate", nil)
	posted.Header.Set(CSRFHeaderName, token)
	for _, ck := range login.Result().Cookies() {
		posted.AddCookie(ck)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, posted)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("round trip with the post-login token = %d, want %d", rec.Code, http.StatusNoContent)
	}
}
