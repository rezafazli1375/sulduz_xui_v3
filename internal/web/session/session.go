package session

import (
	"encoding/gob"
	"net/http"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"

	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
)

const (
	loginUserKey   = "LOGIN_USER"
	loginEpochKey  = "LOGIN_EPOCH"
	apiAuthUserKey = "api_auth_user"
)

// SessionCookieName is the panel's session cookie. Sulduz fork name: cookies key
// on host, not port, so sharing upstream's "3x-ui" with a 3X-UI panel running on
// another port of the same address makes the browser send two cookies under one
// name and the session lookup picks either.
const SessionCookieName = "sulduz_xui"

func init() {
	gob.Register(model.User{})
}

func SetLoginUser(c *gin.Context, user *model.User) error {
	if user == nil {
		return nil
	}
	s := sessions.Default(c)
	// Anyone can mint the anonymous session this request carried and plant it in a browser,
	// so nothing in it, the CSRF token above all, outlives the privilege change.
	//
	// Sulduz fork: that rule is kept for browsers and relaxed for scripted
	// clients. The planting attack needs a browser to carry the planted cookie
	// through the login, and a browser always stamps a header it cannot hide on a
	// POST (see RequestLooksLikeBrowser). The operator's own bot (WizWiz)
	// authenticates with the panel credentials and sends none of them, and it reuses
	// the token it fetched before logging in — 3.8.5 allowed that, 3.12.0's blanket
	// clear breaks it. So only the header-carrying (browser) session loses its token.
	planted, hasPlanted := csrfTokenOf(s)
	s.Clear()
	switch {
	case hasPlanted && !RequestLooksLikeBrowser(c):
		s.Set(csrfTokenKey, planted)
	default:
		if token, err := newCSRFToken(); err == nil {
			s.Set(csrfTokenKey, token)
		}
	}
	s.Set(loginUserKey, user.Id)
	s.Set(loginEpochKey, user.LoginEpoch)
	return saveSession(c, s)
}

func csrfTokenOf(s sessions.Session) (string, bool) {
	token, ok := s.Get(csrfTokenKey).(string)
	if !ok || token == "" {
		return "", false
	}
	return token, true
}

// RequestLooksLikeBrowser reports whether a request carries a header only a user
// agent can stamp on it. Origin, Referer and the Sec-Fetch-* family are added by the
// browser itself on every unsafe request; a page controls none of them, and a script
// (curl, PHP cURL, the operator's WizWiz bot) sends none unless it deliberately
// imitates one.
//
// This is the fork's boundary between the two kinds of unsafe caller, and it is the
// right one: cross-site request forgery is an attack on a victim's browser driven by
// an attacker's page, and such a request always shows a browser header. A client that
// shows none authenticates with its own credentials, so a forged form submission is
// not the threat to guard against there.
//
// 3.12.0 applies CSRF validation to every unsafe request, which locked the operator's
// bot out of a panel 3.8.5 let it drive; the fork scopes the check to browser contexts
// here and in middleware.CSRFMiddleware.
func RequestLooksLikeBrowser(c *gin.Context) bool {
	if c == nil || c.Request == nil {
		return false
	}
	h := c.Request.Header
	if h.Get("Origin") != "" || h.Get("Referer") != "" {
		return true
	}
	for name := range h {
		if strings.HasPrefix(strings.ToLower(name), "sec-fetch-") {
			return true
		}
	}
	return false
}

func SetAPIAuthUser(c *gin.Context, user *model.User) {
	if user == nil {
		return
	}
	c.Set(apiAuthUserKey, user)
}

func GetLoginUser(c *gin.Context) *model.User {
	if v, ok := c.Get(apiAuthUserKey); ok {
		if u, ok2 := v.(*model.User); ok2 {
			return u
		}
	}
	s := sessions.Default(c)
	obj := s.Get(loginUserKey)
	if obj == nil {
		return nil
	}
	userID, ok := sessionUserID(obj)
	if !ok {
		s.Delete(loginUserKey)
		s.Delete(loginEpochKey)
		if err := saveSession(c, s); err != nil {
			logger.Warning("session: failed to drop stale user payload:", err)
		}
		return nil
	}
	if legacyUserID, ok := legacySessionUserID(obj); ok {
		s.Set(loginUserKey, legacyUserID)
		if err := saveSession(c, s); err != nil {
			logger.Warning("session: failed to migrate legacy user payload:", err)
		}
	}
	user, err := getUserByID(userID)
	if err != nil {
		logger.Warning("session: failed to load user:", err)
		s.Delete(loginUserKey)
		s.Delete(loginEpochKey)
		if saveErr := saveSession(c, s); saveErr != nil {
			logger.Warning("session: failed to drop missing user:", saveErr)
		}
		return nil
	}
	if !sessionEpochMatches(s.Get(loginEpochKey), user.LoginEpoch) {
		s.Delete(loginUserKey)
		s.Delete(loginEpochKey)
		if saveErr := saveSession(c, s); saveErr != nil {
			logger.Warning("session: failed to drop stale epoch:", saveErr)
		}
		return nil
	}
	return user
}

func sessionEpochMatches(cookieVal any, userEpoch int64) bool {
	var got int64
	switch v := cookieVal.(type) {
	case nil:
	case int64:
		got = v
	case int:
		got = int64(v)
	case int32:
		got = int64(v)
	case float64:
		got = int64(v)
	default:
		return false
	}
	return got == userEpoch
}

func IsLogin(c *gin.Context) bool {
	return GetLoginUser(c) != nil
}

func sessionUserID(obj any) (int, bool) {
	switch v := obj.(type) {
	case int:
		return v, v > 0
	case int64:
		return int(v), v > 0
	case int32:
		return int(v), v > 0
	case float64:
		id := int(v)
		return id, v == float64(id) && id > 0
	case model.User:
		return v.Id, v.Id > 0
	case *model.User:
		if v == nil {
			return 0, false
		}
		return v.Id, v.Id > 0
	default:
		return 0, false
	}
}

func legacySessionUserID(obj any) (int, bool) {
	switch v := obj.(type) {
	case model.User:
		return v.Id, v.Id > 0
	case *model.User:
		if v == nil {
			return 0, false
		}
		return v.Id, v.Id > 0
	default:
		return 0, false
	}
}

func getUserByID(id int) (*model.User, error) {
	db := database.GetDB()
	if db == nil {
		return nil, http.ErrServerClosed
	}
	user := &model.User{}
	if err := db.Model(model.User{}).Where("id = ?", id).First(user).Error; err != nil {
		return nil, err
	}
	return user, nil
}

func ClearSession(c *gin.Context) error {
	s := sessions.Default(c)
	s.Clear()
	cookiePath := c.GetString("base_path")
	if cookiePath == "" {
		cookiePath = "/"
	}
	secure := c.Request.TLS != nil
	s.Options(sessions.Options{
		Path:     cookiePath,
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
	if err := saveSession(c, s); err != nil {
		return err
	}
	if cookiePath != "/" {
		expired := &http.Cookie{
			Name:     SessionCookieName,
			Value:    "",
			Path:     "/",
			MaxAge:   -1,
			Expires:  time.Unix(0, 0),
			HttpOnly: true,
			Secure:   secure,
			SameSite: http.SameSiteLaxMode,
		}
		http.SetCookie(c.Writer, expired)
		setLegacyCookie(c, expired)
	}
	return nil
}
