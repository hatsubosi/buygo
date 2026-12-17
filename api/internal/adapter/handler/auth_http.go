package handler

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/hatsubosi/buygo/api/internal/adapter/interceptor"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

const (
	sessionCookieMaxAge = 30 * 24 * 60 * 60
	maxDevNameRunes     = 50
)

// SessionManager starts and ends sessions; service.SessionService implements it.
type SessionManager interface {
	CreateSession(ctx context.Context, userID string) (string, error)
	DeleteSession(ctx context.Context, plaintext string) error
}

// DevLoginer finds or creates the fake-login user; service.DevLoginService
// implements it.
type DevLoginer interface {
	Login(ctx context.Context, name string, role user.Role) (*user.User, error)
}

// AuthHTTPConfig configures the plain HTTP auth endpoints.
type AuthHTTPConfig struct {
	// SiteOrigin is BUYGO_SITE_ORIGIN: redirects go there, and logout checks
	// the Origin header against it.
	SiteOrigin string
	// SecureCookie sets the Secure attribute on the session cookie.
	SecureCookie bool
	// DevLogin registers GET /auth/dev/login.
	DevLogin bool
	// Providers are the enabled login providers, in display order, for
	// GET /auth/providers.
	Providers []string
}

// AuthHTTPHandler serves the auth endpoints that are not Connect RPCs:
// the dev login, logout and the provider list (A-13).
type AuthHTTPHandler struct {
	sessions SessionManager
	dev      DevLoginer
	cfg      AuthHTTPConfig
}

func NewAuthHTTPHandler(sessions SessionManager, dev DevLoginer, cfg AuthHTTPConfig) *AuthHTTPHandler {
	return &AuthHTTPHandler{sessions: sessions, dev: dev, cfg: cfg}
}

// Register adds the routes to mux. The dev login route exists only when
// cfg.DevLogin is set.
func (h *AuthHTTPHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /auth/logout", h.logout)
	mux.HandleFunc("GET /auth/providers", h.providers)
	if h.cfg.DevLogin {
		mux.HandleFunc("GET /auth/dev/login", h.devLogin)
	}
}

func (h *AuthHTTPHandler) devLogin(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	name := strings.TrimSpace(q.Get("name"))
	if n := utf8.RuneCountInString(name); n < 1 || n > maxDevNameRunes || !utf8.ValidString(name) {
		http.Error(w, "name must be 1 to 50 characters", http.StatusBadRequest)
		return
	}
	role := user.RoleUser
	if v := q.Get("role"); v != "" {
		role = user.Role(v)
	}
	if !role.Valid() {
		http.Error(w, "role must be user, organizer or sysadmin", http.StatusBadRequest)
		return
	}

	u, err := h.dev.Login(r.Context(), name, role)
	if err != nil {
		slog.Error("Dev login failed", "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if u.SuspendedAt != nil {
		http.Redirect(w, r, h.cfg.SiteOrigin+"/login?error=suspended", http.StatusFound)
		return
	}

	// Switching user: the request's own session ends first.
	if c, err := r.Cookie(interceptor.SessionCookieName); err == nil && c.Value != "" {
		if err := h.sessions.DeleteSession(r.Context(), c.Value); err != nil {
			slog.Error("Deleting the previous session failed", "error", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
	}
	plaintext, err := h.sessions.CreateSession(r.Context(), u.ID)
	if err != nil {
		slog.Error("Creating a session failed", "error", err)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	http.SetCookie(w, interceptor.SessionCookie(plaintext, sessionCookieMaxAge, h.cfg.SecureCookie))
	http.Redirect(w, r, h.cfg.SiteOrigin+safeRedirect(q.Get("redirect")), http.StatusFound) // #nosec G710 -- safeRedirect only lets a path on our own site through.
}

func (h *AuthHTTPHandler) logout(w http.ResponseWriter, r *http.Request) {
	if origins, ok := r.Header["Origin"]; ok && (len(origins) != 1 || origins[0] != h.cfg.SiteOrigin) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if c, err := r.Cookie(interceptor.SessionCookieName); err == nil && c.Value != "" {
		if err := h.sessions.DeleteSession(r.Context(), c.Value); err != nil {
			slog.Error("Deleting the session failed", "error", err)
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
	}
	http.SetCookie(w, interceptor.SessionCookie("", -1, h.cfg.SecureCookie))
	w.WriteHeader(http.StatusNoContent)
}

func (h *AuthHTTPHandler) providers(w http.ResponseWriter, _ *http.Request) {
	body := struct {
		Providers []string `json:"providers"`
		DevLogin  bool     `json:"dev_login"`
	}{Providers: append([]string{}, h.cfg.Providers...), DevLogin: h.cfg.DevLogin}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Error("Writing the providers response failed", "error", err)
	}
}

// safeRedirect applies the A-13 redirect rule: a path starting with a single
// "/", without "//", a backslash or a control character; anything else is "/".
func safeRedirect(p string) string {
	if !strings.HasPrefix(p, "/") || strings.Contains(p, "//") || strings.Contains(p, `\`) {
		return "/"
	}
	for _, r := range p {
		if unicode.IsControl(r) {
			return "/"
		}
	}
	return p
}
