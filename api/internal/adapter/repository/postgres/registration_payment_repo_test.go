package postgres

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
	"github.com/hatsubosi/buygo/api/internal/testutil/orderrow"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

// A registration's payment write states the status it expects: a pending
// edit or delete of a record that is no longer pending is Aborted with
// CONFLICT, and the record stays. An order's record, or none, is not found.
func TestEventRepository_WriteRegistrationPayment(t *testing.T) {
	db := pgtest.New(t)
	repo := NewEventRepository(db)
	ctx := context.Background()
	creator, member := testid.ID("rp-creator"), testid.ID("rp-member")
	seedUser(t, db, creator, "Creator", "c@example.com")
	seedUser(t, db, member, "Member", "m@example.com")
	ev := seedEvent(t, repo, "rp1", creator, lifecycle.Open, evT0)
	regID := testid.ID("rp-reg")
	require.NoError(t, db.Exec(`INSERT INTO registrations (id, event_id, user_id, contact_platform, contact_handle, checkin_code, created_at, updated_at)
		VALUES (?, ?, ?, 'line', '@m', ?, ?, ?)`, regID, ev.ID, member, "rp-checkin-code-0123456789", evT0, evT0).Error)
	payID := testid.ID("rp-pay")
	orderrow.InsertPayment(t, db, orderrow.Payment{ID: payID, RegistrationID: regID, Status: orderrow.PaymentConfirmed,
		Method: orderrow.MethodCash, Amount: 50, PaidAt: orderrow.DefaultTime, RecordedBy: member})

	var seen *event.Registration
	writes := map[string]func(r *event.Registration) *payment.Write{
		"update": func(r *event.Registration) *payment.Write {
			p := *r.Payments[0]
			p.Amount = 1
			return &payment.Write{Update: &p}
		},
		"delete": func(*event.Registration) *payment.Write { return &payment.Write{DeleteID: payID} },
	}
	for name, write := range writes {
		_, _, err := repo.WriteRegistrationPayment(ctx, "", payID, func(e *event.Event, r *event.Registration) (*payment.Write, error) {
			assert.Equal(t, ev.ID, e.ID)
			seen = r
			return write(r), nil
		})
		require.ErrorIs(t, err, domainerr.ErrAborted, name)
		reason, _ := domainerr.ReasonOf(err)
		assert.Equal(t, domainerr.ReasonConflict, reason, name)
	}
	require.NotNil(t, seen)
	assert.Equal(t, regID, seen.ID)
	var amount int64
	require.NoError(t, db.Raw(`SELECT amount FROM payments WHERE id = ?`, payID).Scan(&amount).Error)
	assert.Equal(t, int64(50), amount)

	// No write: the registration comes back as stored.
	got, gotEv, err := repo.WriteRegistrationPayment(ctx, regID, "", func(*event.Event, *event.Registration) (*payment.Write, error) { return nil, nil })
	require.NoError(t, err)
	assert.Equal(t, regID, got.ID)
	assert.Equal(t, ev.ID, gotEv.ID)
	require.Len(t, got.Payments, 1)

	never := func(*event.Event, *event.Registration) (*payment.Write, error) {
		t.Fatal("change must not run")
		return nil, nil
	}
	_, _, err = repo.WriteRegistrationPayment(ctx, testid.ID("no-such-registration"), "", never)
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
	_, _, err = repo.WriteRegistrationPayment(ctx, "", testid.ID("no-such-payment"), never)
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
}
