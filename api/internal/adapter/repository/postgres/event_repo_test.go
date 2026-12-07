package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEventRepository_UpdateManagers(t *testing.T) {
	db := pgtest.New(t)
	repo := NewEventRepository(db)
	ctx := context.Background()

	creatorID := testid.ID("event-creator")
	managerA := testid.ID("event-manager-a")
	managerB := testid.ID("event-manager-b")

	creatorEmail := "creator@test.com"
	managerAEmail := "manager-a@test.com"
	managerBEmail := "manager-b@test.com"
	require.NoError(t, db.Create(&model.User{ID: creatorID, DisplayName: "Creator", Email: &creatorEmail, Role: "user"}).Error)
	require.NoError(t, db.Create(&model.User{ID: managerA, DisplayName: "Manager A", Email: &managerAEmail, Role: "user"}).Error)
	require.NoError(t, db.Create(&model.User{ID: managerB, DisplayName: "Manager B", Email: &managerBEmail, Role: "user"}).Error)

	e := &event.Event{
		ID:             testid.ID("event-update-managers"),
		Title:          "Event Manager Update",
		Description:    "desc",
		Status:         event.EventStatusActive,
		StartTime:      time.Now(),
		EndTime:        time.Now().Add(2 * time.Hour),
		CreatorID:      creatorID,
		ManagerIDs:     []string{managerA},
		PaymentMethods: []string{"Cash"},
	}
	require.NoError(t, repo.Create(ctx, e))

	e.ManagerIDs = []string{managerB}
	require.NoError(t, repo.Update(ctx, e))

	saved, err := repo.GetByID(ctx, e.ID)
	require.NoError(t, err)
	require.Len(t, saved.ManagerIDs, 1)
	assert.Equal(t, managerB, saved.ManagerIDs[0])
	require.Len(t, saved.Managers, 1)
	assert.Equal(t, managerB, saved.Managers[0].ID)
}
