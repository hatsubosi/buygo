package interceptor

import (
	"context"
	"errors"
	"log/slog"

	"connectrpc.com/connect"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
)

// NewErrorLog logs every unexpected error once, at error level, with the
// procedure it came from (A-17). The handlers' error mapper has already
// replaced the error's text with a fixed sentence (domainerr.Unexpected); this
// is where the cause is written to the log. An error that is not a Connect
// error at all is hidden the same way, since Connect would send its text to
// the client. Put it before the other interceptors so that it sees every
// error. Canceled and timed-out requests are not logged.
func NewErrorLog() connect.UnaryInterceptorFunc {
	return func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			resp, err := next(ctx, req)
			if err == nil {
				return resp, nil
			}
			var ce *connect.Error
			if !errors.As(err, &ce) {
				slog.ErrorContext(ctx, "unexpected error", "procedure", req.Spec().Procedure, "error", err)
				return nil, connect.NewError(connect.CodeInternal, errors.New(domainerr.UnexpectedMessage))
			}
			var u *domainerr.Unexpected
			if errors.As(err, &u) {
				slog.ErrorContext(ctx, "unexpected error", "procedure", req.Spec().Procedure, "error", u.Cause)
			}
			return resp, err
		}
	}
}
