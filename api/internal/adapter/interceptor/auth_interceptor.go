package interceptor

import (
	"context"
	"errors"

	"connectrpc.com/connect"
)

// AuthInterceptor enforces each procedure's access level.
//
// The old login was removed in work item 1-0 and the new
// session and access-token checks arrive in 1-3. Until then no request carries
// an identity: public procedures run anonymously and every other procedure is
// rejected as unauthenticated.
type AuthInterceptor struct{}

func NewAuthInterceptor() *AuthInterceptor {
	return &AuthInterceptor{}
}

func (i *AuthInterceptor) NewUnaryInterceptor() connect.UnaryInterceptorFunc {
	return func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			if procedureAccess(req.Spec().Procedure) == accessPublic {
				return next(ctx, req)
			}
			return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("login is unavailable"))
		}
	}
}
