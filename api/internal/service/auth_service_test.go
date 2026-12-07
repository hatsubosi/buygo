package service_test

import (
	"context"
	"testing"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

func TestUpdateUserRole(t *testing.T) {
	db := pgtest.New(t)
	svc := service.NewAuthService(postgres.NewUserRepository(db))
	u := fixtures.User(t, db, "user-1", user.RoleUser)

	// Update to Creator
	updated, err := svc.UpdateUserRole(context.Background(), u.ID, user.RoleOrganizer)
	if err != nil {
		t.Fatalf("UpdateUserRole failed: %v", err)
	}
	if updated.Role != user.RoleOrganizer {
		t.Errorf("expected role Creator, got %s", updated.Role)
	}

	// Verify persistence
	fetched, _ := svc.GetMe(context.Background(), u.ID)
	if fetched.Role != user.RoleOrganizer {
		t.Errorf("persisted role should be Creator, got %s", fetched.Role)
	}

	// Update non-existent user
	_, err = svc.UpdateUserRole(context.Background(), fixtures.ID("non-existent"), user.RoleSysAdmin)
	if err == nil {
		t.Error("expected error for non-existent user")
	}
}

func TestListUsers(t *testing.T) {
	db := pgtest.New(t)
	svc := service.NewAuthService(postgres.NewUserRepository(db))
	fixtures.User(t, db, "user-1", user.RoleUser)

	// Default limit (0 → 10)
	users, err := svc.ListUsers(context.Background(), 0, 0)
	if err != nil {
		t.Fatalf("ListUsers failed: %v", err)
	}
	if len(users) != 1 {
		t.Errorf("expected 1 user, got %d", len(users))
	}

	// Explicit limit
	users, err = svc.ListUsers(context.Background(), 5, 0)
	if err != nil {
		t.Fatalf("ListUsers failed: %v", err)
	}
	if len(users) != 1 {
		t.Errorf("expected 1 user, got %d", len(users))
	}
}
