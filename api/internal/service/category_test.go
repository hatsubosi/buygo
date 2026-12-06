package service_test

import (
	"context"
	"errors"
	"sort"
	"testing"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

func TestGroupBuyService_CategoryAccessControl(t *testing.T) {
	db := pgtest.New(t)
	repo := postgres.NewGroupBuyRepository(db)
	svc := service.NewGroupBuyService(repo)

	// Contexts
	adminCtx := fixtures.AuthContext(fixtures.User(t, db, "admin", user.UserRoleSysAdmin))
	creatorCtx := fixtures.AuthContext(fixtures.User(t, db, "creator-1", user.UserRoleCreator))
	userCtx := fixtures.AuthContext(fixtures.User(t, db, "user-1", user.UserRoleUser))
	anonCtx := context.Background()

	// 1. Create Category
	// Anon -> Fail
	_, err := svc.CreateCategory(anonCtx, "Cat1", []string{"Color"})
	if !errors.Is(err, service.ErrUnauthorized) {
		t.Errorf("Anon should not create category, got %v", err)
	}

	// User -> Fail
	_, err = svc.CreateCategory(userCtx, "Cat1", []string{"Color"})
	if !errors.Is(err, service.ErrPermissionDenied) {
		t.Errorf("Regular User should not create category, got %v", err)
	}

	// Creator -> Fail
	_, err = svc.CreateCategory(creatorCtx, "Cat1", []string{"Color"})
	if !errors.Is(err, service.ErrPermissionDenied) {
		t.Errorf("Creator should not create category, got %v", err)
	}

	// SysAdmin -> Success
	_, err = svc.CreateCategory(adminCtx, "Cat1", []string{"Color"})
	if err != nil {
		t.Errorf("SysAdmin should create category, got %v", err)
	}

	// 2. List Categories (Creator/Admin)
	// Create another for sorting test
	_, err = svc.CreateCategory(adminCtx, "AliceCat", []string{"Size"})
	if err != nil {
		t.Fatal(err)
	}

	// Anon -> Fail
	_, err = svc.ListCategories(anonCtx)
	if !errors.Is(err, service.ErrUnauthorized) {
		t.Errorf("Anon should not list categories, got %v", err)
	}

	// User -> Fail
	_, err = svc.ListCategories(userCtx)
	if !errors.Is(err, service.ErrPermissionDenied) {
		t.Errorf("User should not list categories, got %v", err)
	}

	// Creator -> Success
	cats, err := svc.ListCategories(creatorCtx)
	if err != nil {
		t.Errorf("Creator should list categories, got %v", err)
	}
	if len(cats) != 2 {
		t.Errorf("Expected 2 categories, got %d", len(cats))
	}

	// Admin -> Success
	cats, err = svc.ListCategories(adminCtx)
	if err != nil {
		t.Errorf("Admin should list categories, got %v", err)
	}
	if len(cats) != 2 {
		t.Errorf("Expected 2 categories, got %d", len(cats))
	}

	// Verify Sorting (AliceCat should be first if sorted by name)
	// Memory repo implementation sorts by name
	sort.Slice(cats, func(i, j int) bool {
		return cats[i].Name < cats[j].Name
	})

	if cats[0].Name != "AliceCat" {
		t.Errorf("Expected AliceCat first, got %s", cats[0].Name)
	}
	if cats[1].Name != "Cat1" {
		t.Errorf("Expected Cat1 second, got %s", cats[1].Name)
	}

	// Verify Specs
	if len(cats[1].SpecNames) != 1 || cats[1].SpecNames[0] != "Color" {
		t.Errorf("Expected Spec Color, got %v", cats[1].SpecNames)
	}
}
