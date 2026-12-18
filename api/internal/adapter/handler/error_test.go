package handler

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"connectrpc.com/connect"
	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMapError_Nil(t *testing.T) {
	assert.Nil(t, mapError(nil))
}

func TestMapError_UnknownError(t *testing.T) {
	err := mapError(errors.New("something unexpected"))
	require.Error(t, err)
	var connectErr *connect.Error
	require.True(t, errors.As(err, &connectErr))
	assert.Equal(t, connect.CodeInternal, connectErr.Code())
}

func TestMapError_AllSentinelErrors(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		wantCode connect.Code
	}{
		// Authorization
		{"Unauthorized", service.ErrUnauthorized, connect.CodeUnauthenticated},
		{"PermissionDenied", service.ErrPermissionDenied, connect.CodePermissionDenied},

		// Not found
		{"NotFound", service.ErrNotFound, connect.CodeNotFound},
		{"ProductNotFound", service.ErrProductNotFound, connect.CodeNotFound},
		{"SpecNotFound", service.ErrSpecNotFound, connect.CodeNotFound},

		// Validation
		{"InvalidQuantity", service.ErrInvalidQuantity, connect.CodeInvalidArgument},
		{"InvalidShippingMethod", service.ErrInvalidShippingMethod, connect.CodeInvalidArgument},
		{"InvalidEventItemID", service.ErrInvalidEventItemID, connect.CodeInvalidArgument},
		{"InvalidStatus", service.ErrInvalidStatus, connect.CodeInvalidArgument},
		{"QuantityLimitExceeded", service.ErrQuantityLimitExceeded, connect.CodeInvalidArgument},

		// Business logic / precondition
		{"NotActive", service.ErrNotActive, connect.CodeFailedPrecondition},
		{"DeadlinePassed", service.ErrDeadlinePassed, connect.CodeFailedPrecondition},
		{"AlreadyRegistered", service.ErrAlreadyRegistered, connect.CodeFailedPrecondition},
		{"PaymentConfirmed", service.ErrPaymentConfirmed, connect.CodeFailedPrecondition},
		{"ItemsProcessed", service.ErrItemsProcessed, connect.CodeFailedPrecondition},
		{"ModificationDenied", service.ErrModificationDenied, connect.CodeFailedPrecondition},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := mapError(tt.err)
			require.Error(t, err)
			var connectErr *connect.Error
			require.True(t, errors.As(err, &connectErr))
			assert.Equal(t, tt.wantCode, connectErr.Code())
		})
	}
}

func TestMapError_WrappedErrors(t *testing.T) {
	tests := []struct {
		name     string
		err      error
		wantCode connect.Code
	}{
		{"WrappedNotFound", fmt.Errorf("product xyz: %w", service.ErrProductNotFound), connect.CodeNotFound},
		{"WrappedPaymentConfirmed", fmt.Errorf("order 123: %w", service.ErrPaymentConfirmed), connect.CodeFailedPrecondition},
		{"WrappedInvalidQuantity", fmt.Errorf("item abc: %w", service.ErrInvalidQuantity), connect.CodeInvalidArgument},
		{"WrappedPermissionDenied", fmt.Errorf("user not owner: %w", service.ErrPermissionDenied), connect.CodePermissionDenied},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := mapError(tt.err)
			require.Error(t, err)
			var connectErr *connect.Error
			require.True(t, errors.As(err, &connectErr))
			assert.Equal(t, tt.wantCode, connectErr.Code())
		})
	}
}

// A-17: the detail travels with the Connect error, an event item's ID in
// event_item_id.
func TestMapError_DetailCarriesEventItemID(t *testing.T) {
	err := mapError(domainerr.WithDetail(domainerr.ErrResourceExhausted,
		domainerr.Detail{Reason: domainerr.ReasonQuantityExceeded, EventItemID: "item-1", Remaining: 2}, "名額不足"))
	var cerr *connect.Error
	if !errors.As(err, &cerr) || cerr.Code() != connect.CodeResourceExhausted || len(cerr.Details()) != 1 {
		t.Fatalf("mapped = %v", err)
	}
	msg, derr := cerr.Details()[0].Value()
	if derr != nil {
		t.Fatal(derr)
	}
	d := msg.(*v1.ErrorDetail)
	if d.Reason != domainerr.ReasonQuantityExceeded || d.EventItemId != "item-1" || d.SpecId != "" || d.Remaining != 2 {
		t.Fatalf("detail = %v", d)
	}
}

// A-17: an error no mapping knows is hidden: the client gets a fixed
// sentence, the cause stays reachable for the log.
func TestMapError_UnexpectedErrorIsHidden(t *testing.T) {
	raw := errors.New(`ERROR: bigint out of range (SQLSTATE 22003); constraint "orders_total_check"`)
	for _, err := range []error{raw, fmt.Errorf("sum the goods: %w", raw)} {
		got := mapError(err)
		var ce *connect.Error
		require.True(t, errors.As(got, &ce))
		assert.Equal(t, connect.CodeInternal, ce.Code())
		assert.Equal(t, "系統發生錯誤，請稍後再試", ce.Message())
		assert.NotContains(t, ce.Error(), "bigint")
		assert.NotContains(t, ce.Error(), "SQLSTATE")
		assert.NotContains(t, ce.Error(), "orders_total_check")
		assert.ErrorIs(t, got, raw, "the cause is kept for the log")
	}
}

func TestMapError_CanceledAndTimedOut(t *testing.T) {
	tests := []struct {
		name string
		err  error
		code connect.Code
	}{
		{"Canceled", context.Canceled, connect.CodeCanceled},
		{"WrappedCanceled", fmt.Errorf("query orders: %w", context.Canceled), connect.CodeCanceled},
		{"DeadlineExceeded", context.DeadlineExceeded, connect.CodeDeadlineExceeded},
		{"WrappedDeadlineExceeded", fmt.Errorf("query orders: ERROR: secret: %w", context.DeadlineExceeded), connect.CodeDeadlineExceeded},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var ce *connect.Error
			require.True(t, errors.As(mapError(tt.err), &ce))
			assert.Equal(t, tt.code, ce.Code())
			assert.NotContains(t, ce.Error(), "secret")
			assert.NotContains(t, ce.Error(), "query orders")
		})
	}
}

func TestMapError_MappedErrorsKeepTheirMessage(t *testing.T) {
	err := fmt.Errorf("%w: 這個規格已售完", service.ErrNotActive)
	var ce *connect.Error
	require.True(t, errors.As(mapError(err), &ce))
	assert.Equal(t, connect.CodeFailedPrecondition, ce.Code())
	assert.Equal(t, err.Error(), ce.Message())
}
