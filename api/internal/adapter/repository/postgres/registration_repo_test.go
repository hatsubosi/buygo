package postgres

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

func TestEventRepository_Registrations(t *testing.T) {
	db := pgtest.New(t)
	repo := NewEventRepository(db)
	ctx := context.Background()
	creator, member := testid.ID("rg-creator"), testid.ID("rg-member")
	seedUser(t, db, creator, "Creator", "c@example.com")
	seedUser(t, db, member, "Member", "m@example.com")
	ev := seedEvent(t, repo, "rg1", creator, lifecycle.Open, evT0)
	other := seedEvent(t, repo, "rg2", creator, lifecycle.Open, evT0.Add(time.Hour))
	a, b := ev.Items[0].ID, ev.Items[1].ID

	newRow := func(*event.Event) (*event.Registration, error) {
		return &event.Registration{ID: testid.ID("reg-1"), EventID: ev.ID, UserID: member, ContactPlatform: "line",
			ContactHandle: "@m", CheckinCode: strings.Repeat("c", 22), CreatedAt: evT0, UpdatedAt: evT0}, nil
	}
	set := func(lines ...*event.RegistrationItem) func(event.RegistrationTx, *event.Event, map[string]*event.LockedItem, *event.Registration, bool) (bool, error) {
		return func(tx event.RegistrationTx, _ *event.Event, items map[string]*event.LockedItem, r *event.Registration, _ bool) (bool, error) {
			for _, l := range lines {
				require.NotNil(t, items[l.EventItemID], "locked")
			}
			r.Items = lines
			r.DiscountAmount = 100
			return false, nil
		}
	}

	t.Run("insert, change, read back", func(t *testing.T) {
		var sawNew bool
		reg, got, err := repo.SaveRegistration(ctx, ev.ID, member, []string{a, b}, newRow,
			func(tx event.RegistrationTx, e *event.Event, items map[string]*event.LockedItem, r *event.Registration, isNew bool) (bool, error) {
				sawNew = isNew
				assert.Equal(t, int64(300), items[a].Price)
				assert.Equal(t, 10, *items[a].MaxParticipants)
				n, err := tx.UsedSeats(a)
				require.NoError(t, err)
				assert.Zero(t, n)
				r.Items = []*event.RegistrationItem{{EventItemID: b, Quantity: 2, UnitPrice: 500}, {EventItemID: a, Quantity: 1, UnitPrice: 300}}
				return false, nil
			})
		require.NoError(t, err)
		assert.True(t, sawNew)
		assert.Equal(t, ev.ID, got.ID)
		require.Len(t, reg.Items, 2)
		assert.Equal(t, a, reg.Items[0].EventItemID, "in the event's item order")
		assert.Equal(t, 1, got.Items[0].RegisteredQuantity)

		reg, _, err = repo.SaveRegistration(ctx, ev.ID, member, []string{b}, newRow, set(&event.RegistrationItem{EventItemID: b, Quantity: 3, UnitPrice: 500}))
		require.NoError(t, err)
		require.Len(t, reg.Items, 1)
		assert.Equal(t, 3, reg.Items[0].Quantity)
		assert.Equal(t, int64(100), reg.DiscountAmount)
		assert.Equal(t, "Member", reg.User.DisplayName)

		r, e, err := repo.GetUserRegistration(ctx, ev.ID, member)
		require.NoError(t, err)
		assert.Equal(t, reg.ID, r.ID)
		assert.Equal(t, ev.ID, e.ID)
		r, _, err = repo.GetUserRegistration(ctx, other.ID, member)
		require.NoError(t, err)
		assert.Nil(t, r)
		_, _, err = repo.GetUserRegistration(ctx, testid.ID("missing"), member)
		assert.ErrorIs(t, err, domainerr.ErrNotFound)

		evID, userID, err := repo.RegistrationOwner(ctx, reg.ID)
		require.NoError(t, err)
		assert.Equal(t, [2]string{ev.ID, member}, [2]string{evID, userID})
		_, _, err = repo.RegistrationOwner(ctx, testid.ID("missing"))
		assert.ErrorIs(t, err, domainerr.ErrNotFound)
	})

	t.Run("refusals", func(t *testing.T) {
		_, _, err := repo.SaveRegistration(ctx, ev.ID, member, []string{other.Items[0].ID}, newRow, set())
		assert.ErrorIs(t, err, domainerr.ErrNotFound, "another event's item")
		_, _, err = repo.SaveRegistration(ctx, testid.ID("missing"), member, nil, newRow, set())
		assert.ErrorIs(t, err, domainerr.ErrNotFound)
		var gotNil bool
		_, _, err = repo.SaveRegistration(ctx, other.ID, member, nil,
			func(*event.Event) (*event.Registration, error) { return nil, nil },
			func(_ event.RegistrationTx, _ *event.Event, _ map[string]*event.LockedItem, r *event.Registration, _ bool) (bool, error) {
				gotNil = r == nil
				return false, nil
			})
		assert.ErrorIs(t, err, domainerr.ErrNotFound, "nothing to change and nothing inserted")
		assert.True(t, gotNil, "change decides with no registration")

		// The writes state what they expect: an item with arrived seats is
		// never deleted or reduced below them, whatever change says.
		require.NoError(t, db.Exec(`UPDATE registration_items SET attended_quantity = 2 WHERE event_item_id = ?`, b).Error)
		_, _, err = repo.SaveRegistration(ctx, ev.ID, member, []string{a}, newRow, set(&event.RegistrationItem{EventItemID: a, Quantity: 1, UnitPrice: 300}))
		assert.ErrorIs(t, err, domainerr.ErrAborted)
		_, _, err = repo.SaveRegistration(ctx, ev.ID, member, []string{b}, newRow, set(&event.RegistrationItem{EventItemID: b, Quantity: 1, UnitPrice: 500}))
		assert.ErrorIs(t, err, domainerr.ErrAborted)
		_, _, err = repo.SaveRegistration(ctx, ev.ID, member, nil, newRow,
			func(event.RegistrationTx, *event.Event, map[string]*event.LockedItem, *event.Registration, bool) (bool, error) {
				return true, nil
			})
		assert.ErrorIs(t, err, domainerr.ErrAborted, "not removed with arrived seats")
		require.NoError(t, db.Exec(`UPDATE registration_items SET attended_quantity = 0 WHERE event_item_id = ?`, b).Error)
	})

	t.Run("list and remove", func(t *testing.T) {
		row2 := func(*event.Event) (*event.Registration, error) {
			return &event.Registration{ID: testid.ID("reg-2"), EventID: other.ID, UserID: member, ContactPlatform: "line",
				ContactHandle: "@m", CheckinCode: strings.Repeat("d", 22), CreatedAt: evT0.Add(time.Hour), UpdatedAt: evT0}, nil
		}
		_, _, err := repo.SaveRegistration(ctx, other.ID, member, []string{other.Items[0].ID}, row2,
			set(&event.RegistrationItem{EventItemID: other.Items[0].ID, Quantity: 1, UnitPrice: 300}))
		require.NoError(t, err)
		require.NoError(t, db.Exec(`INSERT INTO payments (id, registration_id, method, amount, paid_at, recorded_by)
			VALUES (?, ?, 'cash', 300, ?, ?)`, testid.ID("rp1"), testid.ID("reg-2"), evT0, member).Error)

		regs, events, total, err := repo.ListUserRegistrations(ctx, member, 10, 0)
		require.NoError(t, err)
		assert.Equal(t, 2, total)
		require.Len(t, regs, 2)
		assert.Equal(t, other.ID, regs[0].EventID, "newest first")
		require.Len(t, regs[0].Payments, 1)
		assert.Equal(t, "Event rg2", events[other.ID].Title)
		regs, _, _, err = repo.ListUserRegistrations(ctx, member, 1, 1)
		require.NoError(t, err)
		require.Len(t, regs, 1)
		assert.Equal(t, ev.ID, regs[0].EventID)

		reg, _, err := repo.SaveRegistration(ctx, other.ID, member, nil, row2,
			func(event.RegistrationTx, *event.Event, map[string]*event.LockedItem, *event.Registration, bool) (bool, error) {
				return true, nil
			})
		require.NoError(t, err)
		assert.Nil(t, reg)
		var payments int
		require.NoError(t, db.Raw(`SELECT count(*) FROM payments WHERE registration_id = ?`, testid.ID("reg-2")).Scan(&payments).Error)
		assert.Zero(t, payments, "pending payments go with it")
	})
}
