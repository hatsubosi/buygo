package service_test

import (
	"context"
	"errors"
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

// --- UpdateEvent ---

func TestUpdateEvent_FieldsUpdate(t *testing.T) {
	db := pgtest.New(t)
	repo := postgres.NewEventRepository(db)
	svc := service.NewEventService(repo)

	creatorCtx := fixtures.AuthContext(fixtures.User(t, db, "creator-1", user.RoleOrganizer))
	e, _ := svc.CreateEvent(creatorCtx, "Original", "Desc", "", "",
		time.Now(), time.Now().Add(time.Hour), nil, nil, false, nil, nil, nil)

	newItems := []*event.EventItem{
		{Name: "VIP Ticket", Price: 500, AllowMultiple: true},
	}

	updated, err := svc.UpdateEvent(creatorCtx, e.ID, "New Title", "New Desc", "Tokyo", "http://cover.jpg",
		time.Now(), time.Now().Add(2*time.Hour), true, newItems, nil, nil)
	require.NoError(t, err)
	assert.Equal(t, "New Title", updated.Title)
	assert.Equal(t, "New Desc", updated.Description)
	assert.Equal(t, "Tokyo", updated.Location)
	assert.Equal(t, "http://cover.jpg", updated.CoverImage)
	assert.True(t, updated.AllowException)
	assert.Len(t, updated.Items, 1)
	assert.NotEmpty(t, updated.Items[0].ID, "Item should get auto-generated ID")
	assert.Equal(t, e.ID, updated.Items[0].EventID)
}

func TestUpdateEvent_NonManagerDenied(t *testing.T) {
	db := pgtest.New(t)
	repo := postgres.NewEventRepository(db)
	svc := service.NewEventService(repo)

	creatorCtx := fixtures.AuthContext(fixtures.User(t, db, "creator-1", user.RoleOrganizer))
	userCtx := fixtures.AuthContext(fixtures.User(t, db, "user-1", user.RoleUser))
	anonCtx := context.Background()

	e, _ := svc.CreateEvent(creatorCtx, "Event", "Desc", "", "",
		time.Now(), time.Now().Add(time.Hour), nil, nil, false, nil, nil, nil)

	// User → denied
	_, err := svc.UpdateEvent(userCtx, e.ID, "Hack", "", "", "",
		time.Now(), time.Now().Add(time.Hour), false, nil, nil, nil)
	assert.True(t, errors.Is(err, service.ErrPermissionDenied))

	// Anon → denied
	_, err = svc.UpdateEvent(anonCtx, e.ID, "Hack", "", "", "",
		time.Now(), time.Now().Add(time.Hour), false, nil, nil, nil)
	assert.True(t, errors.Is(err, service.ErrUnauthorized))
}

func TestUpdateEvent_OnlyCreatorUpdatesManagers(t *testing.T) {
	db := pgtest.New(t)
	repo := postgres.NewEventRepository(db)
	svc := service.NewEventService(repo)

	creatorCtx := fixtures.AuthContext(fixtures.User(t, db, "creator-1", user.RoleOrganizer))

	e, _ := svc.CreateEvent(creatorCtx, "Event", "Desc", "", "",
		time.Now(), time.Now().Add(time.Hour), nil, nil, false, nil, nil, nil)

	// Add a manager
	managerUser := fixtures.User(t, db, "manager-new", user.RoleOrganizer)
	e, err := svc.UpdateEvent(creatorCtx, e.ID, e.Title, e.Description, "", "",
		e.StartTime, e.EndTime, false, nil, []string{fixtures.ID("creator-1"), fixtures.ID("manager-new")}, nil)
	require.NoError(t, err)
	assert.Contains(t, e.ManagerIDs, fixtures.ID("manager-new"))

	// Non-creator manager tries to update ManagerIDs → silently ignored
	managerCtx := fixtures.AuthContext(managerUser)
	e, err = svc.UpdateEvent(managerCtx, e.ID, e.Title, e.Description, "", "",
		e.StartTime, e.EndTime, false, nil, []string{fixtures.ID("manager-new")}, nil)
	require.NoError(t, err)
	// ManagerIDs should NOT have changed (only creator can update)
	assert.Contains(t, e.ManagerIDs, fixtures.ID("creator-1"), "Original creator should still be in managers")
}

// --- UpdateEventStatus ---

func TestUpdateEventStatus_Transitions(t *testing.T) {
	db := pgtest.New(t)
	repo := postgres.NewEventRepository(db)
	svc := service.NewEventService(repo)

	creatorCtx := fixtures.AuthContext(fixtures.User(t, db, "creator-1", user.RoleOrganizer))

	e, _ := svc.CreateEvent(creatorCtx, "Event", "Desc", "", "",
		time.Now(), time.Now().Add(time.Hour), nil, nil, false, nil, nil, nil)
	assert.Equal(t, event.EventStatusDraft, e.Status)

	// Draft → Active
	e, err := svc.UpdateEventStatus(creatorCtx, e.ID, event.EventStatusActive)
	require.NoError(t, err)
	assert.Equal(t, event.EventStatusActive, e.Status)

	// Active → Ended
	e, err = svc.UpdateEventStatus(creatorCtx, e.ID, event.EventStatusEnded)
	require.NoError(t, err)
	assert.Equal(t, event.EventStatusEnded, e.Status)
}

func TestUpdateEventStatus_NonManagerDenied(t *testing.T) {
	db := pgtest.New(t)
	repo := postgres.NewEventRepository(db)
	svc := service.NewEventService(repo)

	creatorCtx := fixtures.AuthContext(fixtures.User(t, db, "creator-1", user.RoleOrganizer))
	userCtx := fixtures.AuthContext(fixtures.User(t, db, "user-1", user.RoleUser))
	anonCtx := context.Background()

	e, _ := svc.CreateEvent(creatorCtx, "Event", "Desc", "", "",
		time.Now(), time.Now().Add(time.Hour), nil, nil, false, nil, nil, nil)

	// User → denied
	_, err := svc.UpdateEventStatus(userCtx, e.ID, event.EventStatusActive)
	assert.True(t, errors.Is(err, service.ErrPermissionDenied))

	// Anon → denied
	_, err = svc.UpdateEventStatus(anonCtx, e.ID, event.EventStatusActive)
	assert.True(t, errors.Is(err, service.ErrUnauthorized))
}

func TestUpdateEventStatus_SysAdminAllowed(t *testing.T) {
	db := pgtest.New(t)
	repo := postgres.NewEventRepository(db)
	svc := service.NewEventService(repo)

	creatorCtx := fixtures.AuthContext(fixtures.User(t, db, "creator-1", user.RoleOrganizer))
	adminCtx := fixtures.AuthContext(fixtures.User(t, db, "admin-1", user.RoleSysAdmin))

	e, _ := svc.CreateEvent(creatorCtx, "Event", "Desc", "", "",
		time.Now(), time.Now().Add(time.Hour), nil, nil, false, nil, nil, nil)

	// Admin can change status even though not creator
	e, err := svc.UpdateEventStatus(adminCtx, e.ID, event.EventStatusActive)
	require.NoError(t, err)
	assert.Equal(t, event.EventStatusActive, e.Status)
}
