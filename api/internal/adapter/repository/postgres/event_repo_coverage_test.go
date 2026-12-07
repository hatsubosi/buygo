package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEventRepository_Comprehensive(t *testing.T) {
	db := pgtest.New(t)
	repo := NewEventRepository(db)
	ctx := context.Background()

	// The events and registrations tables have foreign keys to users.
	seedUser(t, db, testid.ID("creator-1"), "Creator", "creator-1@test.com")
	seedUser(t, db, testid.ID("user-1"), "User", "user-1@test.com")

	// 1. Create Event
	e := &event.Event{
		ID:        testid.ID("evt-1"),
		CreatorID: testid.ID("creator-1"),
		Title:     "Event 1",
		Status:    event.EventStatusActive,
		StartTime: time.Now(),
		EndTime:   time.Now().Add(24 * time.Hour),
		Items: []*event.EventItem{
			{ID: testid.ID("item-1"), Name: "Item 1", Price: 100},
		},
	}
	require.NoError(t, repo.Create(ctx, e))

	// 2. List (Public)
	res, err := repo.List(ctx, 10, 0, "", false, false)
	require.NoError(t, err)
	assert.Len(t, res, 1)

	// 3. Register
	reg := &event.Registration{
		ID:      testid.ID("reg-1"),
		EventID: testid.ID("evt-1"),
		UserID:  testid.ID("user-1"),
		Status:  event.RegistrationStatusPending,
		SelectedItems: []*event.RegistrationItem{
			{EventItemID: testid.ID("item-1"), Quantity: 1},
		},
	}
	require.NoError(t, repo.Register(ctx, reg))

	// 4. GetRegistration
	gotReg, err := repo.GetRegistration(ctx, testid.ID("reg-1"))
	require.NoError(t, err)
	assert.Equal(t, testid.ID("reg-1"), gotReg.ID)
	assert.Len(t, gotReg.SelectedItems, 1)

	// 5. ListRegistrations
	regs, err := repo.ListRegistrations(ctx, testid.ID("evt-1"), testid.ID("user-1"))
	require.NoError(t, err)
	assert.Len(t, regs, 1)

	// 6. UpdateRegistration
	reg.Status = event.RegistrationStatusConfirmed
	require.NoError(t, repo.UpdateRegistration(ctx, reg))
	gotReg2, _ := repo.GetRegistration(ctx, testid.ID("reg-1"))
	assert.Equal(t, event.RegistrationStatusConfirmed, gotReg2.Status)
}

func TestEventRepository_ListFilters(t *testing.T) {
	db := pgtest.New(t)
	repo := NewEventRepository(db)
	ctx := context.Background()

	// events.creator_id has a foreign key to users, so the creator must exist.
	seedUser(t, db, testid.ID("c1"), "Creator", "c1@test.com")
	require.NoError(t, repo.Create(ctx, &event.Event{ID: testid.ID("active"), Status: event.EventStatusActive, CreatorID: testid.ID("c1")}))
	require.NoError(t, repo.Create(ctx, &event.Event{ID: testid.ID("draft"), Status: event.EventStatusDraft, CreatorID: testid.ID("c1")}))

	t.Run("SysAdmin", func(t *testing.T) {
		res, _ := repo.List(ctx, 10, 0, testid.ID("admin"), true, false)
		assert.Len(t, res, 2)
	})

	t.Run("Manager_ManageOnly", func(t *testing.T) {
		res, _ := repo.List(ctx, 10, 0, testid.ID("c1"), false, true)
		assert.Len(t, res, 2)
	})

	t.Run("Public", func(t *testing.T) {
		res, _ := repo.List(ctx, 10, 0, "", false, false)
		assert.Len(t, res, 1)
		assert.Equal(t, testid.ID("active"), res[0].ID)
	})
}
