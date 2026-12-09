package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/testutil/orderrow"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

// The manager side of registrations in the repository: the list, the
// pending count, the featured event, and attendance written only while it
// is still what was read and within the quantity.
func TestEventRepository_ManagedRegistrations(t *testing.T) {
	db := pgtest.New(t)
	repo := NewEventRepository(db)
	ctx := context.Background()
	creator, member := testid.ID("mr-creator"), testid.ID("mr-member")
	seedUser(t, db, creator, "Creator", "c@example.com")
	seedUser(t, db, member, "Member", "m@example.com")
	ev := seedEvent(t, repo, "mr1", creator, lifecycle.Open, evT0)
	regID := testid.ID("mr-reg")
	require.NoError(t, db.Exec(`INSERT INTO registrations (id, event_id, user_id, contact_platform, contact_handle, checkin_code, created_at, updated_at)
		VALUES (?, ?, ?, 'line', '@m', ?, ?, ?)`, regID, ev.ID, member, "mr-checkin-code-0123456789", evT0, evT0).Error)
	item := ev.Items[0].ID
	require.NoError(t, db.Exec(`INSERT INTO registration_items (registration_id, event_item_id, quantity, unit_price) VALUES (?, ?, 2, 100)`,
		regID, item).Error)
	orderrow.InsertPayment(t, db, orderrow.Payment{ID: testid.ID("mr-pay"), RegistrationID: regID, Status: orderrow.PaymentPending,
		Method: orderrow.MethodCash, Amount: 50, PaidAt: orderrow.DefaultTime, RecordedBy: member})

	got, regs, err := repo.ListRegistrations(ctx, ev.ID, func(e *event.Event) error {
		assert.Equal(t, ev.ID, e.ID)
		return nil
	})
	require.NoError(t, err)
	assert.Equal(t, ev.ID, got.ID)
	require.Len(t, regs, 1)
	assert.Len(t, regs[0].Payments, 1)
	assert.Equal(t, "Member", regs[0].User.DisplayName)
	_, _, err = repo.ListRegistrations(ctx, ev.ID, func(*event.Event) error { return domainerr.ErrPermissionDenied })
	assert.ErrorIs(t, err, domainerr.ErrPermissionDenied, "the check stops it")

	n, err := repo.CountPendingPayments(ctx, ev.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, n)

	f, err := repo.GetFeatured(ctx, evT0)
	require.NoError(t, err)
	require.NotNil(t, f)
	assert.Equal(t, ev.ID, f.ID)
	require.NoError(t, db.Exec(`UPDATE events SET registration_deadline = ? WHERE id = ?`, evT0.Add(time.Hour), ev.ID).Error)
	f, err = repo.GetFeatured(ctx, evT0.Add(2*time.Hour))
	require.NoError(t, err)
	assert.Nil(t, f, "past its deadline")

	write := func(c event.AttendanceChange) error {
		_, _, err := repo.SetAttendance(ctx, regID, func(*event.Event, *event.Registration) ([]event.AttendanceChange, error) {
			return []event.AttendanceChange{c}, nil
		})
		return err
	}
	at := evT0.Add(time.Hour)
	for name, c := range map[string]event.AttendanceChange{
		"stale from":    {EventItemID: item, From: 1, To: 2, At: at, By: creator},
		"over quantity": {EventItemID: item, From: 0, To: 3, At: at, By: creator},
		"no such item":  {EventItemID: ev.Items[1].ID, From: 0, To: 1, At: at, By: creator},
	} {
		err := write(c)
		require.ErrorIs(t, err, domainerr.ErrAborted, name)
	}
	require.NoError(t, write(event.AttendanceChange{EventItemID: item, From: 0, To: 2, At: at, By: creator}))
	reg, _, err := repo.SetAttendance(ctx, regID, func(*event.Event, *event.Registration) ([]event.AttendanceChange, error) { return nil, nil })
	require.NoError(t, err)
	assert.Equal(t, 2, reg.Items[0].AttendedQuantity)
	require.NotNil(t, reg.Items[0].AttendedBy)
	assert.Equal(t, creator, reg.Items[0].AttendedBy.ID)

	_, _, err = repo.SetAttendance(ctx, testid.ID("no-such-registration"), func(*event.Event, *event.Registration) ([]event.AttendanceChange, error) {
		t.Fatal("change must not run")
		return nil, nil
	})
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
}

// The lookup by check-in code loads the registration with its event; an
// unknown code is ErrNotFound.
func TestEventRepository_GetRegistrationByCheckinCode(t *testing.T) {
	db := pgtest.New(t)
	repo := NewEventRepository(db)
	ctx := context.Background()
	creator, member := testid.ID("bc-creator"), testid.ID("bc-member")
	seedUser(t, db, creator, "Creator", "c@example.com")
	seedUser(t, db, member, "Member", "m@example.com")
	ev := seedEvent(t, repo, "bc1", creator, lifecycle.Open, evT0)
	regID := testid.ID("bc-reg")
	require.NoError(t, db.Exec(`INSERT INTO registrations (id, event_id, user_id, contact_platform, contact_handle, checkin_code, created_at, updated_at)
		VALUES (?, ?, ?, 'line', '@m', ?, ?, ?)`, regID, ev.ID, member, "bc-checkin-code-0123456789", evT0, evT0).Error)
	require.NoError(t, db.Exec(`INSERT INTO registration_items (registration_id, event_item_id, quantity, unit_price) VALUES (?, ?, 1, 100)`,
		regID, ev.Items[0].ID).Error)

	reg, got, err := repo.GetRegistrationByCheckinCode(ctx, "bc-checkin-code-0123456789")
	require.NoError(t, err)
	assert.Equal(t, regID, reg.ID)
	assert.Equal(t, ev.ID, got.ID)
	assert.Equal(t, "Member", reg.User.DisplayName)
	_, _, err = repo.GetRegistrationByCheckinCode(ctx, "bc-checkin-code-9999999999")
	assert.ErrorIs(t, err, domainerr.ErrNotFound)
}
