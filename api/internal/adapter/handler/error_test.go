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
	"github.com/jackc/pgx/v5/pgconn"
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

// A-17: a deadlock or serialization failure the database reports is a
// conflict the caller can retry, whichever repository call it came from and
// however many layers wrapped it. Other database errors are not mapped here.
func TestMapError_DatabaseConflictIsRetryable(t *testing.T) {
	reasonOf := func(t *testing.T, err error) string {
		t.Helper()
		var ce *connect.Error
		require.ErrorAs(t, err, &ce)
		if len(ce.Details()) == 0 {
			return ""
		}
		val, verr := ce.Details()[0].Value()
		require.NoError(t, verr)
		return val.(*v1.ErrorDetail).Reason
	}
	for _, code := range []string{"40P01", "40001"} {
		pgErr := &pgconn.PgError{Code: code, Message: "deadlock detected"}
		for name, err := range map[string]error{
			"bare":        pgErr,
			"wrapped":     fmt.Errorf("revoke: %w", pgErr),
			"wrapped two": fmt.Errorf("service: %w", fmt.Errorf("repository: %w", pgErr)),
		} {
			t.Run(code+" "+name, func(t *testing.T) {
				got := mapError(err)
				assert.Equal(t, connect.CodeAborted, connect.CodeOf(got))
				assert.Equal(t, "CONFLICT", reasonOf(t, got))
				assert.Contains(t, got.Error(), domainerr.ConflictMessage)
				assert.NotContains(t, got.Error(), "deadlock", "the driver's text stays out of the answer")
			})
		}
	}
	for _, code := range []string{"23503", "23505", "57014"} {
		t.Run("not mapped "+code, func(t *testing.T) {
			got := mapError(fmt.Errorf("write: %w", &pgconn.PgError{Code: code}))
			assert.Equal(t, connect.CodeInternal, connect.CodeOf(got))
			assert.Empty(t, reasonOf(t, got))
		})
	}
	t.Run("not a database error", func(t *testing.T) {
		assert.Equal(t, connect.CodeInternal, connect.CodeOf(mapError(errors.New("40P01"))))
	})
	t.Run("an error with its own meaning keeps it", func(t *testing.T) {
		got := mapError(fmt.Errorf("%w: %w", service.ErrNotFound, &pgconn.PgError{Code: "40P01"}))
		assert.Equal(t, connect.CodeNotFound, connect.CodeOf(got))
	})
}
