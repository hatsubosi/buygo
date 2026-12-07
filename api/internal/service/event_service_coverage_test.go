package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEventService_GetEvent(t *testing.T) {
	db := pgtest.New(t)
	repo := postgres.NewEventRepository(db)
	svc := service.NewEventService(repo)
	ctx := context.Background()

	// Prepare data
	creator := fixtures.User(t, db, "creator-1", user.RoleOrganizer)
	e := &event.Event{
		ID:        fixtures.ID("evt-1"),
		CreatorID: creator.ID,
		Title:     "Test Event",
		Status:    event.EventStatusActive,
		StartTime: time.Now(),
		EndTime:   time.Now().Add(time.Hour),
	}
	require.NoError(t, repo.Create(ctx, e))

	t.Run("Success", func(t *testing.T) {
		got, err := svc.GetEvent(ctx, fixtures.ID("evt-1"))
		require.NoError(t, err)
		assert.Equal(t, "Test Event", got.Title)
	})

	t.Run("NotFound", func(t *testing.T) {
		_, err := svc.GetEvent(ctx, "nonexistent")
		assert.Error(t, err)
	})
}
