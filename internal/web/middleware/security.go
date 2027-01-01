package middleware

import (
	"crypto/rand"
	"encoding/base64"
	"net/http"

	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/session"

	"github.com/gin-gonic/gin"
)

// SecurityHeadersMiddleware adds browser hardening headers to panel responses.
func SecurityHeadersMiddleware(directHTTPS bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		nonce := newCSPNonce()
		c.Set("csp_nonce", nonce)
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("X-Frame-Options", "DENY")
		c.Header("Referrer-Policy", "no-referrer")
		c.Header("Content-Security-Policy", "default-src 'self'; script-src 'self' 'nonce-"+nonce+"'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self' ws: wss:; object-src 'none'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'")
		if directHTTPS {
			c.Header("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		c.Next()
	}
}

func newCSPNonce() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return ""
	}
	return base64.RawStdEncoding.EncodeToString(b[:])
}

// CSRFMiddleware rejects unsafe browser requests lacking the CSRF token; bearer
// (api_authed) callers skip it, and so do callers showing no browser header at all.
// clientIP must honour the trusted-proxy list: c.ClientIP trusts any peer's X-Forwarded-For.
func CSRFMiddleware(clientIP func(*gin.Context) string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.GetBool("api_authed") {
			c.Next()
			return
		}
		if isSafeMethod(c.Request.Method) {
			c.Next()
			return
		}
		// Sulduz fork: the token guard exists because an attacker's page can make a
		// victim's browser send a request the panel would honour. Only a browser can
		// be that victim, and a browser cannot omit Origin, Referer or Sec-Fetch-*
		// from an unsafe request. A request carrying none of them is a script running
		// with the operator's own credentials — WizWiz, curl, a CI job — and for it a
		// session token is an obstacle rather than a protection, because it has to be
		// read out of a session the script already controls. Upstream 3.12.0 required
		// it from everyone and broke that class of client; the fork scopes the check
		// to browser contexts, the same line session.SetLoginUser draws.
		if !session.RequestLooksLikeBrowser(c) {
			logger.Debugf("CSRF token waived for a non-browser caller: method=%s path=%s IP=%s", c.Request.Method, c.Request.URL.Path, clientIP(c))
			c.Next()
			return
		}
		if !session.ValidateCSRFToken(c) {
			// Which half failed says what to fix: a caller that sent nothing is a script
			// stamped with browser headers, a caller that sent one but has no session is
			// working with a cookie the panel never issued.
			sent := c.GetHeader(session.CSRFHeaderName) != "" || c.PostForm(session.CSRFFormFieldName) != ""
			logger.Warningf("CSRF validation failed, request rejected: method=%s path=%s IP=%s token_submitted=%t session=%t legacy_session=%t",
				c.Request.Method, c.Request.URL.Path, clientIP(c), sent, session.HasSessionCookie(c),
				session.UsesLegacySessionName(c))
			c.AbortWithStatus(http.StatusForbidden)
			return
		}
		c.Next()
	}
}

func isSafeMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodTrace:
		return true
	default:
		return false
	}
}
