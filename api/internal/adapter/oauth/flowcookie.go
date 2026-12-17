package oauth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
)

// FlowCookieName is the cookie that carries a login or link flow from start
// to callback (A-13).
const FlowCookieName = "buygo_oauth"

// FlowLifetime is how long a flow may take.
const FlowLifetime = 10 * time.Minute

// MinCookieKeyBytes is the shortest BUYGO_COOKIE_KEY accepted.
const MinCookieKeyBytes = 32

// Flow modes.
const (
	ModeLogin = "login"
	ModeLink  = "link"
)

// Flow is what the buygo_oauth cookie carries.
type Flow struct {
	State    string `json:"s"`
	Provider string `json:"p"`
	Mode     string `json:"m"`
	// UserID is the user who started a link flow; empty for login.
	UserID   string `json:"u,omitempty"`
	Redirect string `json:"r"`
	Verifier string `json:"v"`
	// CreatedAt is Unix seconds.
	CreatedAt int64 `json:"t"`
}

// ErrBadFlowCookie is returned for a cookie that is malformed, not signed
// with the key, or expired.
var ErrBadFlowCookie = errors.New("invalid flow cookie")

// SealFlow encodes f and signs it with HMAC-SHA256 under key.
func SealFlow(key []byte, f Flow) (string, error) {
	payload, err := json.Marshal(f)
	if err != nil {
		return "", err
	}
	p := base64.RawURLEncoding.EncodeToString(payload)
	return p + "." + base64.RawURLEncoding.EncodeToString(sign(key, p)), nil
}

// OpenFlow checks the signature and the age of a sealed flow.
func OpenFlow(key []byte, value string, now time.Time) (Flow, error) {
	p, sig, ok := strings.Cut(value, ".")
	if !ok {
		return Flow{}, ErrBadFlowCookie
	}
	got, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil || !hmac.Equal(got, sign(key, p)) {
		return Flow{}, ErrBadFlowCookie
	}
	payload, err := base64.RawURLEncoding.DecodeString(p)
	if err != nil {
		return Flow{}, ErrBadFlowCookie
	}
	var f Flow
	if err := json.Unmarshal(payload, &f); err != nil {
		return Flow{}, ErrBadFlowCookie
	}
	created := time.Unix(f.CreatedAt, 0)
	if now.Sub(created) > FlowLifetime || created.After(now) {
		return Flow{}, ErrBadFlowCookie
	}
	return f, nil
}

func sign(key []byte, payload string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(payload))
	return m.Sum(nil)
}

// FlowCookie builds the buygo_oauth cookie: HttpOnly, SameSite=Lax,
// Path=/auth, 10 minutes. A maxAge < 0 deletes it.
func FlowCookie(value string, maxAge int, secure bool) *http.Cookie {
	return &http.Cookie{ // #nosec G124 -- Secure is off only in development, over plain http.
		Name:     FlowCookieName,
		Value:    value,
		Path:     "/auth",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	}
}

// ParseCookieKey decodes BUYGO_COOKIE_KEY (base64, standard or URL
// alphabet, padded or not) and checks it has at least 32 bytes.
func ParseCookieKey(value string) ([]byte, error) {
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(value); err == nil {
			if len(b) < MinCookieKeyBytes {
				return nil, errors.New("BUYGO_COOKIE_KEY must decode to at least 32 bytes")
			}
			return b, nil
		}
	}
	return nil, errors.New("BUYGO_COOKIE_KEY is not base64")
}
