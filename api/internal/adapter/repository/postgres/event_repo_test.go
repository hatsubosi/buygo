package postgres

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

var evT0 = time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)

// seedEvent stores an event named name with two items (the first capped at
// 10) and one discount.
func seedEvent(t *testing.T, repo *EventRepository, name, creatorID string, status lifecycle.Status, createdAt time.Time) *event.Event {
	t.Helper()
	max := 10
	id := testid.ID(name)
	ev := &event.Event{
		ID: id, CreatorID: creatorID, Title: "Event " + name, TimeZone: "Asia/Tokyo",
		StartTime: evT0.Add(240 * time.Hour), EndTime: evT0.Add(244 * time.Hour),
		Status: status, CashEnabled: true, CreatedAt: createdAt, UpdatedAt: createdAt,
		Items: []*event.Item{
			{ID: testid.ID(name + "-a"), EventID: id, Name: "A", Price: 300, MaxParticipants: &max},
			{ID: testid.ID(name + "-b"), EventID: id, Name: "B", Price: 500, SortOrder: 1},
		},
		Discounts: []*event.Discount{{ID: testid.ID(name + "-d"), MinDistinctItems: 2, DiscountAmount: 100}},
	}
	require.NoError(t, repo.Create(context.Background(), ev))
	return ev
}

func seedRegistration(t *testing.T, db *gorm.DB, name, eventID, userID, itemID string, qty int) string {
	t.Helper()
	id := testid.ID(name)
	require.NoError(t, db.Exec(`INSERT INTO registrations (id, event_id, user_id, contact_platform, contact_handle, checkin_code)
		VALUES (?, ?, ?, 'line', '@x', ?)`, id, eventID, userID, strings.ReplaceAll(id, "-", "")).Error)
	require.NoError(t, db.Exec(`INSERT INTO registration_items (registration_id, event_item_id, quantity, unit_price)
		VALUES (?, ?, ?, 300)`, id, itemID, qty).Error)
	return id
}

func TestEventRepository(t *testing.T) {
	db := pgtest.New(t)
	repo := NewEventRepository(db)
	ctx := context.Background()
	creator, guest := testid.ID("ev-creator"), testid.ID("ev-guest")
	seedUser(t, db, creator, "Creator", "c@example.com")
	seedUser(t, db, guest, "Guest", "g@example.com")

	ev := seedEvent(t, repo, "e1", creator, lifecycle.Open, evT0)
	reg := seedRegistration(t, db, "r1", ev.ID, guest, ev.Items[0].ID, 3)
	require.NoError(t, db.Exec(`INSERT INTO payments (id, registration_id, method, amount, paid_at, recorded_by)
		VALUES (?, ?, 'cash', 300, ?, ?)`, testid.ID("p1"), reg, evT0, guest).Error)

	t.Run("read back with registered quantities", func(t *testing.T) {
		got, err := repo.GetByID(ctx, ev.ID)
		require.NoError(t, err)
		require.Len(t, got.Items, 2)
		assert.Equal(t, 3, got.Items[0].RegisteredQuantity)
		assert.Equal(t, 0, got.Items[1].RegisteredQuantity)
		assert.Equal(t, "Creator", got.Creator.DisplayName)
		assert.Equal(t, "Asia/Tokyo", got.TimeZone)
		require.Len(t, got.Discounts, 1)
		_, err = repo.GetByID(ctx, testid.ID("missing"))
		assert.ErrorIs(t, err, domainerr.ErrNotFound)
	})

	t.Run("lists", func(t *testing.T) {
		seedEvent(t, repo, "e2", creator, lifecycle.Draft, evT0.Add(time.Hour))
		public, total, err := repo.ListPublic(ctx, evT0, 10, 0)
		require.NoError(t, err)
		assert.Equal(t, 1, total, "a draft is not public")
		require.Len(t, public, 1)

		managed, total, err := repo.ListManaged(ctx, creator, false, 10, 0)
		require.NoError(t, err)
		assert.Equal(t, 2, total)
		require.Len(t, managed, 2)
		assert.Equal(t, testid.ID("e2"), managed[0].Event.ID, "newest first")
		assert.Equal(t, 1, managed[1].RegistrationCount)
		assert.Equal(t, 1, managed[1].PendingPaymentCount)

		all, total, err := repo.ListAll(ctx, "e2", 10, 0)
		require.NoError(t, err)
		assert.Equal(t, 1, total)
		assert.Equal(t, testid.ID("e2"), all[0].ID)
		_, total, err = repo.ListAll(ctx, "", 10, 0)
		require.NoError(t, err)
		assert.Equal(t, 2, total)
		_, total, err = repo.ListAll(ctx, "%", 10, 0)
		require.NoError(t, err)
		assert.Equal(t, 0, total, "a LIKE wildcard is matched literally")
	})

	t.Run("update keeps, adds and removes items", func(t *testing.T) {
		got, err := repo.Update(ctx, ev.ID, func(cur *event.Event) (*event.Event, error) {
			next := *cur
			next.Title = "Renamed"
			next.Items = []*event.Item{cur.Items[0], {ID: testid.ID("e1-c"), EventID: ev.ID, Name: "C", Price: 1, SortOrder: 1}}
			next.Discounts = nil
			return &next, nil
		})
		require.NoError(t, err)
		assert.Equal(t, "Renamed", got.Title)
		require.Len(t, got.Items, 2)
		assert.Equal(t, testid.ID("e1-c"), got.Items[1].ID)
		assert.Empty(t, got.Discounts)

		_, err = repo.Update(ctx, ev.ID, func(cur *event.Event) (*event.Event, error) {
			next := *cur
			next.Items = cur.Items[1:]
			return &next, nil
		})
		assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition, "an item with registrations is never deleted")
		got, err = repo.GetByID(ctx, ev.ID)
		require.NoError(t, err)
		assert.Len(t, got.Items, 2, "rolled back")
	})

	t.Run("status, transfer, delete", func(t *testing.T) {
		got, err := repo.UpdateStatus(ctx, ev.ID, func(tx event.LifecycleTx, cur *event.Event) (*event.Event, error) {
			n, err := tx.CountRegistrations()
			require.NoError(t, err)
			assert.Equal(t, 1, n)
			next := *cur
			next.Status = lifecycle.Closed
			return &next, nil
		})
		require.NoError(t, err)
		assert.Equal(t, lifecycle.Closed, got.Status)

		_, err = repo.Transfer(ctx, ev.ID, testid.ID("nobody"), evT0, func(*event.Event) error { return nil })
		assert.ErrorIs(t, err, domainerr.ErrNotFound)
		got, err = repo.Transfer(ctx, ev.ID, guest, evT0, func(*event.Event) error { return nil })
		require.NoError(t, err)
		assert.Equal(t, guest, got.CreatorID)
		assert.Equal(t, []string{creator}, got.ManagerIDs)

		has, err := repo.HasRegistration(ctx, ev.ID, guest)
		require.NoError(t, err)
		assert.True(t, has)
		n, err := repo.CountRegistrations(ctx, ev.ID)
		require.NoError(t, err)
		assert.Equal(t, 1, n)

		e2 := testid.ID("e2")
		require.NoError(t, repo.Delete(ctx, e2, func(event.LifecycleTx, *event.Event) error { return nil }))
		_, err = repo.GetByID(ctx, e2)
		assert.ErrorIs(t, err, domainerr.ErrNotFound)
		assert.ErrorIs(t, repo.Delete(ctx, e2, func(event.LifecycleTx, *event.Event) error { return nil }), domainerr.ErrNotFound)
	})

	t.Run("invites and managers", func(t *testing.T) {
		in := event.NewManagerInvite{ID: testid.ID("inv1"), EventID: ev.ID, TokenHash: []byte("hash-1"), CreatedBy: guest,
			ExpiresAt: evT0.Add(time.Hour), CreatedAt: evT0}
		_, err := repo.CreateInvite(ctx, in, func(*event.Event) error { return nil })
		require.NoError(t, err)
		invites, err := repo.ListInvites(ctx, ev.ID, evT0)
		require.NoError(t, err)
		require.Len(t, invites, 1)
		require.NoError(t, repo.RevokeInvite(ctx, in.ID, evT0, func(*event.Event) error { return nil }))
		invites, err = repo.ListInvites(ctx, ev.ID, evT0)
		require.NoError(t, err)
		assert.Empty(t, invites)
		assert.ErrorIs(t, repo.RevokeInvite(ctx, testid.ID("missing"), evT0, func(*event.Event) error { return nil }), domainerr.ErrNotFound)

		require.NoError(t, repo.RemoveManager(ctx, ev.ID, creator, time.Now(), func(*event.Event) error { return nil }))
		assert.ErrorIs(t, repo.RemoveManager(ctx, ev.ID, creator, time.Now(), func(*event.Event) error { return nil }), domainerr.ErrNotFound)

		require.NoError(t, db.Exec(`INSERT INTO favorite_managers (owner_id, user_id) VALUES (?, ?)`, guest, creator).Error)
		got, err := repo.AddManagersFromFavorites(ctx, ev.ID, guest, []string{creator}, func(*event.Event) error { return nil })
		require.NoError(t, err)
		assert.Equal(t, []string{creator}, got.ManagerIDs)
		_, err = repo.AddManagersFromFavorites(ctx, ev.ID, guest, []string{testid.ID("stranger")}, func(*event.Event) error { return nil })
		assert.ErrorIs(t, err, domainerr.ErrNotFound)

		manages, err := repo.ManagesAnything(ctx, creator)
		require.NoError(t, err)
		assert.True(t, manages)
	})
}

// An event stores the CreatedAt it is given and reads it back; lists order by it.
func TestEventRepository_PersistsCreatedAt(t *testing.T) {
	db := pgtest.New(t)
	repo := NewEventRepository(db)
	creator := testid.ID("ev-creator-created")
	seedUser(t, db, creator, "Creator", "created@example.com")
	created := evT0.Add(-36 * time.Hour)
	ev := seedEvent(t, repo, "created", creator, lifecycle.Open, created)

	got, err := repo.GetByID(context.Background(), ev.ID)
	require.NoError(t, err)
	require.True(t, got.CreatedAt.Equal(created), "read back %v, stored %v", got.CreatedAt, created)
	var stored time.Time
	require.NoError(t, db.Raw(`SELECT created_at FROM events WHERE id = ?`, ev.ID).Scan(&stored).Error)
	require.True(t, stored.Equal(created), "column %v", stored)
}
