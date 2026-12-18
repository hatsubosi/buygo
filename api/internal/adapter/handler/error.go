package handler

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// mapError turns a service error into a Connect error. An error that
// carries a reason (domainerr.WithReason) also gets an ErrorDetail with it.
func mapError(err error) error {
	if err == nil {
		return nil
	}
	cerr := mapCode(err)
	if detail, ok := domainerr.DetailOf(err); ok {
		if d, derr := connect.NewErrorDetail(&v1.ErrorDetail{
			Reason:      detail.Reason,
			SpecId:      detail.SpecID,
			EventItemId: detail.EventItemID,
			Remaining:   safeIntToInt32(detail.Remaining),
		}); derr == nil {
			cerr.AddDetail(d)
		}
	}
	return cerr
}

func mapCode(err error) *connect.Error {
	switch {
	// Authorization
	case errors.Is(err, service.ErrUnauthorized):
		return connect.NewError(connect.CodeUnauthenticated, err)
	case errors.Is(err, service.ErrPermissionDenied):
		return connect.NewError(connect.CodePermissionDenied, err)

	// Not found
	case errors.Is(err, service.ErrNotFound),
		errors.Is(err, service.ErrProductNotFound),
		errors.Is(err, service.ErrSpecNotFound):
		return connect.NewError(connect.CodeNotFound, err)

	// Validation
	case errors.Is(err, service.ErrInvalidQuantity),
		errors.Is(err, service.ErrInvalidShippingMethod),
		errors.Is(err, service.ErrInvalidEventItemID),
		errors.Is(err, service.ErrInvalidStatus),
		errors.Is(err, service.ErrQuantityLimitExceeded),
		errors.Is(err, service.ErrInvalidArgument):
		return connect.NewError(connect.CodeInvalidArgument, err)

	// Business logic / precondition
	case errors.Is(err, service.ErrNotActive),
		errors.Is(err, service.ErrDeadlinePassed),
		errors.Is(err, service.ErrAlreadyRegistered),
		errors.Is(err, service.ErrPaymentConfirmed),
		errors.Is(err, service.ErrItemsProcessed),
		errors.Is(err, service.ErrModificationDenied),
		errors.Is(err, service.ErrLastIdentity),
		errors.Is(err, service.ErrSelfChange),
		errors.Is(err, service.ErrFailedPrecondition):
		return connect.NewError(connect.CodeFailedPrecondition, err)

	// Limits
	case errors.Is(err, service.ErrResourceExhausted):
		return connect.NewError(connect.CodeResourceExhausted, err)

	// Concurrency
	case errors.Is(err, service.ErrAborted):
		return connect.NewError(connect.CodeAborted, err)

	// Dependencies
	case errors.Is(err, service.ErrUnavailable):
		return connect.NewError(connect.CodeUnavailable, err)

	// A client that gave up or ran out of time is not a fault (A-17).
	case errors.Is(err, context.Canceled):
		return connect.NewError(connect.CodeCanceled, errors.New("請求已取消"))
	case errors.Is(err, context.DeadlineExceeded):
		return connect.NewError(connect.CodeDeadlineExceeded, errors.New("處理逾時，請稍後再試"))

	// Anything else is a fault: the client gets one fixed sentence and the
	// interceptor's error log gets the cause (A-17).
	default:
		return connect.NewError(connect.CodeInternal, &domainerr.Unexpected{Cause: err})
	}
}
