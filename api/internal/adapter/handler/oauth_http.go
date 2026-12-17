package handler

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/hatsubosi/buygo/api/internal/adapter/interceptor"
	"github.com/hatsubosi/buygo/api/internal/adapter/oauth"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// Error codes the callback redirects with (A-13 "錯誤代碼").
const (
	codeStateInvalid          = "state_invalid"
	codeProviderDenied        = "provider_denied"
	codeProviderError         = "provider_error"
	codeLinkSessionMismatch   = "link_session_mismatch"
	codeIdentityTaken         = "identity_taken"
	codeProviderAlreadyLinked = "provider_already_linked"
	codeSuspended             = "suspended"
)

// OAuthSessions is the session side of the flow; service.SessionService
// implements it.
type OAuthSessions interface {
	CreateSession(ctx context.Context, userID string) (string, error)
	DeleteSession(ctx context.Context, plaintext string) error
	AuthenticateSession(ctx context.Context, plaintext string) (*service.Authenticated, error)
}

// IdentityLoginer turns a provider account into a user or links it;
// service.IdentityLoginService implements it.
type IdentityLoginer interface {
	Login(ctx context.Context, provider user.Provider, p service.ExternalProfile) (*user.User, error)
	Link(ctx context.Context, userID string, provider user.Provider, subject string) error
}

// OAuthHTTPConfig configures the login-provider endpoints.
type OAuthHTTPConfig struct {
	// SiteOrigin is BUYGO_SITE_ORIGIN: callback URLs and redirects are built
	// on it, and /link checks the Origin header against it.
	SiteOrigin   string
	SecureCookie bool
	// CookieKey signs the buygo_oauth cookie (BUYGO_COOKIE_KEY).
	CookieKey []byte
	// Providers are the enabled providers; any other gets 404.
	Providers map[user.Provider]oauth.Provider
	Now       func() time.Time
}

// OAuthHTTPHandler serves /auth/{provider}/start, /link and /callback (A-13).
type OAuthHTTPHandler struct {
	sessions OAuthSessions
	logins   IdentityLoginer
	cfg      OAuthHTTPConfig
}

func NewOAuthHTTPHandler(sessions OAuthSessions, logins IdentityLoginer, cfg OAuthHTTPConfig) *OAuthHTTPHandler {
	return &OAuthHTTPHandler{sessions: sessions, logins: logins, cfg: cfg}
}

// Register adds the three routes to mux.
func (h *OAuthHTTPHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /auth/{provider}/start", h.start)
	mux.HandleFunc("POST /auth/{provider}/link", h.link)
	mux.HandleFunc("GET /auth/{provider}/callback", h.callback)
}

// provider returns the enabled provider named in the path, or nil.
func (h *OAuthHTTPHandler) provider(r *http.Request) (user.Provider, oauth.Provider) {
	name := user.Provider(r.PathValue("provider"))
	p, ok := h.cfg.Providers[name]
	if !ok {
		return "", nil
	}
	return name, p
}

func (h *OAuthHTTPHandler) callbackURL(p user.Provider) string {
	return h.cfg.SiteOrigin + "/auth/" + string(p) + "/callback"
}

func (h *OAuthHTTPHandler) start(w http.ResponseWriter, r *http.Request) {
	name, p := h.provider(r)
	if p == nil {
		http.NotFound(w, r)
		return
	}
	authURL, ok := h.beginFlow(w, name, p, oauth.ModeLogin, "", r.URL.Query().Get("redirect"))
	if !ok {
		return
	}
	http.Redirect(w, r, authURL, http.StatusFound) // #nosec G710 -- the provider's own address; the visitor's redirect stays in the signed cookie.
}

func (h *OAuthHTTPHandler) link(w http.ResponseWriter, r *http.Request) {
	name, p := h.provider(r)
	if p == nil {
		http.NotFound(w, r)
		return
	}
	if origins, ok := r.Header["Origin"]; ok && (len(origins) != 1 || origins[0] != h.cfg.SiteOrigin) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	a, err := h.currentSession(r)
	if err != nil {
		internalServerError(w, "Reading the session failed", err)
		return
	}
	if a == nil || a.User.SuspendedAt != nil {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	authURL, ok := h.beginFlow(w, name, p, oauth.ModeLink, a.User.ID, r.URL.Query().Get("redirect"))
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]string{"url": authURL}); err != nil {
		slog.Error("Writing the link response failed", "error", err)
	}
}

// beginFlow sets the signed buygo_oauth cookie and returns the provider's
// authorization URL. On failure it has already answered 500.
func (h *OAuthHTTPHandler) beginFlow(w http.ResponseWriter, name user.Provider, p oauth.Provider, mode, userID, redirect string) (string, bool) {
	state, err := randomToken()
	if err != nil {
		internalServerError(w, "Generating the OAuth state failed", err)
		return "", false
	}
	verifier, err := oauth.NewVerifier()
	if err != nil {
		internalServerError(w, "Generating the PKCE verifier failed", err)
		return "", false
	}
	sealed, err := oauth.SealFlow(h.cfg.CookieKey, oauth.Flow{
		State:     state,
		Provider:  string(name),
		Mode:      mode,
		UserID:    userID,
		Redirect:  safeRedirect(redirect),
		Verifier:  verifier,
		CreatedAt: h.cfg.Now().Unix(),
	})
	if err != nil {
		internalServerError(w, "Sealing the OAuth flow failed", err)
		return "", false
	}
	http.SetCookie(w, oauth.FlowCookie(sealed, int(oauth.FlowLifetime/time.Second), h.cfg.SecureCookie))
	return p.AuthURL(state, h.callbackURL(name), oauth.Challenge(verifier)), true
}

func (h *OAuthHTTPHandler) callback(w http.ResponseWriter, r *http.Request) {
	name, p := h.provider(r)
	if p == nil {
		http.NotFound(w, r)
		return
	}
	// Whatever happens next, the flow is over.
	http.SetCookie(w, oauth.FlowCookie("", -1, h.cfg.SecureCookie))

	q := r.URL.Query()
	f, ok := h.openFlow(r, name, q.Get("state"))
	if !ok {
		h.fail(w, r, oauth.ModeLogin, codeStateInvalid)
		return
	}
	code := q.Get("code")
	if code == "" {
		if q.Get("error") != "" {
			h.fail(w, r, f.Mode, codeProviderDenied)
		} else {
			h.fail(w, r, f.Mode, codeProviderError)
		}
		return
	}

	prof, err := p.Exchange(r.Context(), code, h.callbackURL(name), f.Verifier)
	if err != nil {
		slog.Error("Login provider exchange failed", "provider", string(name), "error", err)
		h.fail(w, r, f.Mode, codeProviderError)
		return
	}
	ext := service.ExternalProfile{
		Subject: prof.Subject, DisplayName: prof.DisplayName, AccountName: prof.AccountName,
		AvatarURL: prof.AvatarURL, Email: prof.Email,
	}

	if f.Mode == oauth.ModeLink {
		h.finishLink(w, r, name, f, ext.Subject)
		return
	}
	h.finishLogin(w, r, name, f, ext)
}

// openFlow verifies the buygo_oauth cookie against the callback.
func (h *OAuthHTTPHandler) openFlow(r *http.Request, name user.Provider, state string) (oauth.Flow, bool) {
	c, err := r.Cookie(oauth.FlowCookieName)
	if err != nil {
		return oauth.Flow{}, false
	}
	f, err := oauth.OpenFlow(h.cfg.CookieKey, c.Value, h.cfg.Now())
	if err != nil || f.Provider != string(name) || state == "" ||
		subtle.ConstantTimeCompare([]byte(f.State), []byte(state)) != 1 ||
		(f.Mode != oauth.ModeLogin && f.Mode != oauth.ModeLink) {
		return oauth.Flow{}, false
	}
	return f, true
}

func (h *OAuthHTTPHandler) finishLink(w http.ResponseWriter, r *http.Request, name user.Provider, f oauth.Flow, subject string) {
	a, err := h.currentSession(r)
	if err != nil {
		internalServerError(w, "Reading the session failed", err)
		return
	}
	if a == nil || a.User.ID != f.UserID {
		h.fail(w, r, f.Mode, codeLinkSessionMismatch)
		return
	}
	switch err := h.logins.Link(r.Context(), a.User.ID, name, subject); {
	case errors.Is(err, service.ErrIdentityTaken):
		h.fail(w, r, f.Mode, codeIdentityTaken)
	case errors.Is(err, service.ErrProviderAlreadyLinked):
		h.fail(w, r, f.Mode, codeProviderAlreadyLinked)
	case err != nil:
		internalServerError(w, "Linking the identity failed", err)
	default:
		http.Redirect(w, r, h.cfg.SiteOrigin+safeRedirect(f.Redirect), http.StatusFound)
	}
}

func (h *OAuthHTTPHandler) finishLogin(w http.ResponseWriter, r *http.Request, name user.Provider, f oauth.Flow, ext service.ExternalProfile) {
	// Logging in replaces whatever session the browser had.
	if c, err := r.Cookie(interceptor.SessionCookieName); err == nil && c.Value != "" {
		if err := h.sessions.DeleteSession(r.Context(), c.Value); err != nil {
			internalServerError(w, "Deleting the previous session failed", err)
			return
		}
	}
	u, err := h.logins.Login(r.Context(), name, ext)
	if err != nil {
		internalServerError(w, "Login failed", err)
		return
	}
	if u.SuspendedAt != nil {
		h.fail(w, r, f.Mode, codeSuspended)
		return
	}
	plaintext, err := h.sessions.CreateSession(r.Context(), u.ID)
	if err != nil {
		internalServerError(w, "Creating a session failed", err)
		return
	}
	http.SetCookie(w, interceptor.SessionCookie(plaintext, sessionCookieMaxAge, h.cfg.SecureCookie))
	http.Redirect(w, r, h.cfg.SiteOrigin+safeRedirect(f.Redirect), http.StatusFound)
}

// fail redirects to the page A-13's error table gives for code.
func (h *OAuthHTTPHandler) fail(w http.ResponseWriter, r *http.Request, mode, code string) {
	page := "/login"
	switch code {
	case codeIdentityTaken, codeProviderAlreadyLinked:
		page = "/me"
	case codeProviderDenied, codeProviderError:
		if mode == oauth.ModeLink {
			page = "/me"
		}
	}
	http.Redirect(w, r, h.cfg.SiteOrigin+page+"?error="+code, http.StatusFound)
}

// currentSession resolves the request's session cookie; nil when there is
// none.
func (h *OAuthHTTPHandler) currentSession(r *http.Request) (*service.Authenticated, error) {
	c, err := r.Cookie(interceptor.SessionCookieName)
	if err != nil || c.Value == "" {
		return nil, nil
	}
	return h.sessions.AuthenticateSession(r.Context(), c.Value)
}

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// internalServerError logs err (never cookies, codes or tokens) and answers
// 500 with a generic body.
func internalServerError(w http.ResponseWriter, msg string, err error) {
	slog.Error(msg, "error", err)
	http.Error(w, "internal error", http.StatusInternalServerError)
}
