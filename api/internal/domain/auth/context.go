package auth

import (
	"context"

	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// Identity is who a request acts as, set by the auth interceptor (A-13).
type Identity struct {
	UserID string
	Role   user.Role
	// ViaToken is true when the request authenticated with an access token
	// rather than a session cookie (TK-05).
	ViaToken bool
}

type contextKey struct{}

// NewContext returns ctx carrying id.
func NewContext(ctx context.Context, id Identity) context.Context {
	return context.WithValue(ctx, contextKey{}, id)
}

// FromContext returns the request's identity; ok is false for an anonymous
// request.
func FromContext(ctx context.Context) (Identity, bool) {
	id, ok := ctx.Value(contextKey{}).(Identity)
	return id, ok
}
