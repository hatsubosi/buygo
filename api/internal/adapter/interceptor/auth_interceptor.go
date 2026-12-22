package interceptor

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"connectrpc.com/connect"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// SessionCookieName is the browser session cookie (A-13).
const SessionCookieName = "buygo_session"

// SessionCookie builds the buygo_session cookie with the attributes A-13
// fixes: HttpOnly, SameSite=Lax, Path=/, and Secure outside development.
// A maxAge < 0 deletes the cookie.
func SessionCookie(value string, maxAge int, secure bool) *http.Cookie {
	return &http.Cookie{ // #nosec G124 -- Secure is off only in development, over plain http.
		Name:     SessionCookieName,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	}
}

// Authenticator resolves request credentials; service.SessionService
// implements it.
type Authenticator interface {
	// AuthenticateSession returns nil, nil for a cookie that names no live
	// session.
	AuthenticateSession(ctx context.Context, plaintext string) (*service.Authenticated, error)
	// AuthenticateToken returns service.ErrInvalidToken for a bad header or
	// an unusable token.
	AuthenticateToken(ctx context.Context, header string) (*service.Authenticated, error)
}

// Config is the site setup the interceptor needs.
type Config struct {
	// SiteOrigin is BUYGO_SITE_ORIGIN; cookie-authenticated requests that
	// send another Origin are refused (AU-14).
	SiteOrigin string
	// SecureCookie adds Secure to the session cookie (not in development).
	SecureCookie bool
}

// AuthInterceptor resolves who a request acts as and enforces each
// procedure's access level (A-13):
//   - with an Authorization header only the access token counts, never the
//     cookie;
//   - otherwise the buygo_session cookie, whose request must come from the
//     site's own origin when it sends an Origin header;
//   - every request reads the user's current role and suspension, public
//     procedures included;
//   - admin-only procedures refuse token requests (TK-05).
type AuthInterceptor struct {
	authn Authenticator
	cfg   Config
}

func NewAuthInterceptor(authn Authenticator, cfg Config) *AuthInterceptor {
	return &AuthInterceptor{authn: authn, cfg: cfg}
}

func (i *AuthInterceptor) NewUnaryInterceptor() connect.UnaryInterceptorFunc {
	return func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			access := procedureAccess(req.Spec().Procedure)

			cookie, a, err := i.authenticate(ctx, req.Header())
			if err != nil {
				return nil, err
			}

			if a != nil {
				if a.User.SuspendedAt != nil {
					return nil, suspendedError()
				}
				if access == accessSysAdmin && a.ViaToken {
					return nil, connect.NewError(connect.CodePermissionDenied, errors.New("access tokens cannot call admin procedures"))
				}
				ctx = auth.NewContext(ctx, auth.Identity{UserID: a.User.ID, Role: a.User.Role, ViaToken: a.ViaToken})
			}

			switch {
			case access == accessPublic:
			case a == nil:
				return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("login required"))
			case access == accessSysAdmin && a.User.Role != user.RoleSysAdmin:
				return nil, connect.NewError(connect.CodePermissionDenied, errors.New("admin access required"))
			}

			resp, err := next(ctx, req)
			if a != nil && a.RenewMaxAge > 0 {
				setCookie := SessionCookie(cookie, a.RenewMaxAge, i.cfg.SecureCookie).String()
				var ce *connect.Error
				switch {
				case err == nil:
					resp.Header().Add("Set-Cookie", setCookie)
				case errors.As(err, &ce):
					ce.Meta().Add("Set-Cookie", setCookie)
				}
			}
			return resp, err
		}
	}
}

// AdmitUser decides from the headers alone whether a request may go on, so that
// a large body is not read for someone who may not send it: the caller must be
// logged in, not suspended, and allowed. Otherwise it answers with the Connect
// error and returns false. The interceptor still runs afterwards. It also tells
// who the caller is: the user ID when the request may go on, "" when refused.
func (i *AuthInterceptor) AdmitUser(w http.ResponseWriter, r *http.Request, allowed func(context.Context) error) (userID string, ok bool) {
	cookie, a, err := i.authenticate(r.Context(), r.Header)
	switch {
	case err != nil:
	case a == nil:
		err = connect.NewError(connect.CodeUnauthenticated, errors.New("login required"))
	case a.User.SuspendedAt != nil:
		err = suspendedError()
	default:
		// The interceptor sees the session as just renewed and sends no cookie.
		if a.RenewMaxAge > 0 {
			http.SetCookie(w, SessionCookie(cookie, a.RenewMaxAge, i.cfg.SecureCookie))
		}
		err = allowed(auth.NewContext(r.Context(), auth.Identity{UserID: a.User.ID, Role: a.User.Role, ViaToken: a.ViaToken}))
	}
	if err == nil {
		return a.User.ID, true
	}
	if werr := connect.NewErrorWriter().Write(w, r, err); werr != nil {
		slog.WarnContext(r.Context(), "writing a refusal failed", "error", werr)
	}
	return "", false
}

// authenticate returns the session cookie value (when the cookie was used)
// and the resolved identity, nil for an anonymous request.
func (i *AuthInterceptor) authenticate(ctx context.Context, h http.Header) (string, *service.Authenticated, error) {
	if values := h.Values("Authorization"); len(values) > 0 {
		if len(values) != 1 {
			return "", nil, unauthenticatedToken()
		}
		a, err := i.authn.AuthenticateToken(ctx, values[0])
		if errors.Is(err, service.ErrInvalidToken) {
			return "", nil, unauthenticatedToken()
		}
		if err != nil {
			return "", nil, internalError(ctx, err)
		}
		return "", a, nil
	}

	cookie := sessionCookieValue(h)
	if cookie == "" {
		return "", nil, nil
	}
	// Checked before the lookup so a cross-site request cannot even slide
	// the session's expiry.
	if origin := h.Values("Origin"); len(origin) > 0 && (len(origin) != 1 || origin[0] != i.cfg.SiteOrigin) {
		return "", nil, connect.NewError(connect.CodePermissionDenied, errors.New("cross-origin request refused"))
	}
	a, err := i.authn.AuthenticateSession(ctx, cookie)
	if err != nil {
		return "", nil, internalError(ctx, err)
	}
	return cookie, a, nil
}

// sessionCookieValue returns the buygo_session cookie of a request header.
func sessionCookieValue(h http.Header) string {
	r := http.Request{Header: h}
	c, err := r.Cookie(SessionCookieName)
	if err != nil {
		return ""
	}
	return c.Value
}

func unauthenticatedToken() error {
	return connect.NewError(connect.CodeUnauthenticated, errors.New("invalid access token"))
}

func suspendedError() error {
	err := connect.NewError(connect.CodePermissionDenied, errors.New("account suspended"))
	if d, derr := connect.NewErrorDetail(&v1.ErrorDetail{Reason: "SUSPENDED"}); derr == nil {
		err.AddDetail(d)
	}
	return err
}

// internalError logs a lookup failure and hides it from the client. It never
// logs request headers.
func internalError(ctx context.Context, err error) error {
	slog.ErrorContext(ctx, "auth lookup failed", "error", err)
	return connect.NewError(connect.CodeInternal, errors.New("internal error"))
}
