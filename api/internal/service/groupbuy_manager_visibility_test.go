package service_test

import (
	"github.com/shopspring/decimal"
	"testing"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

func TestGroupBuyService_ManagerVisibility_ChangesAfterManagerUpdate(t *testing.T) {
	db := pgtest.New(t)
	repo := postgres.NewGroupBuyRepository(db)
	svc := service.NewGroupBuyService(repo)

	creatorCtx := fixtures.AuthContext(fixtures.User(t, db, "creator-1", user.RoleOrganizer))
	managerCtx := fixtures.AuthContext(fixtures.User(t, db, "manager-2", user.RoleOrganizer))

	gb, err := svc.CreateGroupBuy(creatorCtx, "GB", "desc", nil, "", nil, nil, nil, decimal.Zero, nil, "")
	if err != nil {
		t.Fatalf("CreateGroupBuy error: %v", err)
	}

	// Manager should not see it before being assigned.
	before, err := svc.ListManagerGroupBuys(managerCtx, 50, 0)
	if err != nil {
		t.Fatalf("ListManagerGroupBuys before assign error: %v", err)
	}
	if len(before) != 0 {
		t.Fatalf("manager visible count before assign = %d, want 0", len(before))
	}

	// Creator assigns manager-2.
	_, err = svc.UpdateGroupBuy(creatorCtx, gb.ID, "", "", 0, nil, "", nil, nil, []string{fixtures.ID("creator-1"), fixtures.ID("manager-2")}, decimal.Zero, nil, "")
	if err != nil {
		t.Fatalf("UpdateGroupBuy assign manager error: %v", err)
	}

	afterAssign, err := svc.ListManagerGroupBuys(managerCtx, 50, 0)
	if err != nil {
		t.Fatalf("ListManagerGroupBuys after assign error: %v", err)
	}
	if len(afterAssign) != 1 {
		t.Fatalf("manager visible count after assign = %d, want 1", len(afterAssign))
	}

	// Creator removes manager-2 again.
	_, err = svc.UpdateGroupBuy(creatorCtx, gb.ID, "", "", 0, nil, "", nil, nil, []string{fixtures.ID("creator-1")}, decimal.Zero, nil, "")
	if err != nil {
		t.Fatalf("UpdateGroupBuy remove manager error: %v", err)
	}

	afterRemove, err := svc.ListManagerGroupBuys(managerCtx, 50, 0)
	if err != nil {
		t.Fatalf("ListManagerGroupBuys after remove error: %v", err)
	}
	if len(afterRemove) != 0 {
		t.Fatalf("manager visible count after remove = %d, want 0", len(afterRemove))
	}
}
