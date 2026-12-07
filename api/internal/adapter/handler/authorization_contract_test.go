package handler

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	domainAuth "github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/shopspring/decimal"
)

func TestGroupBuyHandler_UpdateGroupBuy_AccessControl(t *testing.T) {
	db := pgtest.New(t)
	repo := postgres.NewGroupBuyRepository(db)
	svc := service.NewGroupBuyService(repo)
	h := NewGroupBuyHandler(svc)

	fixtures.User(t, db, "creator-1", user.RoleOrganizer)
	fixtures.User(t, db, "manager-1", user.RoleOrganizer)
	now := time.Now()
	_ = repo.Create(context.Background(), &groupbuy.GroupBuy{
		ExchangeRate: decimal.RequireFromString("0.23"), SourceCurrency: "JPY",
		ID:         fixtures.ID("gb-1"),
		Title:      "Old Title",
		Status:     groupbuy.GroupBuyStatusDraft,
		CreatorID:  fixtures.ID("creator-1"),
		ManagerIDs: []string{fixtures.ID("manager-1")},
		CreatedAt:  now,
	})

	_, err := h.UpdateGroupBuy(context.Background(), connect.NewRequest(&v1.UpdateGroupBuyRequest{
		GroupBuyId: fixtures.ID("gb-1"),
		Title:      "New Title",
	}))
	if err == nil {
		t.Fatal("expected unauthenticated for anonymous update")
	}
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("anonymous code = %v, want %v", connect.CodeOf(err), connect.CodeUnauthenticated)
	}

	otherCtx := domainAuth.NewContext(context.Background(), domainAuth.Identity{UserID: fixtures.ID("other"), Role: user.RoleUser})
	_, err = h.UpdateGroupBuy(otherCtx, connect.NewRequest(&v1.UpdateGroupBuyRequest{
		GroupBuyId: fixtures.ID("gb-1"),
		Title:      "New Title",
	}))
	if err == nil {
		t.Fatal("expected permission denied for non-manager update")
	}
	if connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("non-manager code = %v, want %v", connect.CodeOf(err), connect.CodePermissionDenied)
	}

	managerCtx := domainAuth.NewContext(context.Background(), domainAuth.Identity{UserID: fixtures.ID("manager-1"), Role: user.RoleOrganizer})
	resp, err := h.UpdateGroupBuy(managerCtx, connect.NewRequest(&v1.UpdateGroupBuyRequest{
		GroupBuyId: fixtures.ID("gb-1"),
		Title:      "Manager Updated",
	}))
	if err != nil {
		t.Fatalf("manager update error: %v", err)
	}
	if resp.Msg.GroupBuy.GetTitle() != "Manager Updated" {
		t.Fatalf("title = %q, want %q", resp.Msg.GroupBuy.GetTitle(), "Manager Updated")
	}
}

func TestEventHandler_ListEventRegistrations_AccessControl(t *testing.T) {
	db := pgtest.New(t)
	repo := postgres.NewEventRepository(db)
	svc := service.NewEventService(repo)
	h := NewEventHandler(svc)

	fixtures.User(t, db, "creator-1", user.RoleOrganizer)
	fixtures.User(t, db, "manager-1", user.RoleOrganizer)
	now := time.Now()
	_ = repo.Create(context.Background(), &event.Event{
		ID:         fixtures.ID("evt-1"),
		Title:      "Event 1",
		Status:     event.EventStatusActive,
		CreatorID:  fixtures.ID("creator-1"),
		ManagerIDs: []string{fixtures.ID("manager-1")},
		CreatedAt:  now,
		StartTime:  now.Add(24 * time.Hour),
		EndTime:    now.Add(48 * time.Hour),
	})

	_, err := h.ListEventRegistrations(context.Background(), connect.NewRequest(&v1.ListEventRegistrationsRequest{
		EventId: fixtures.ID("evt-1"),
	}))
	if err == nil {
		t.Fatal("expected unauthenticated for anonymous request")
	}
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("anonymous code = %v, want %v", connect.CodeOf(err), connect.CodeUnauthenticated)
	}

	otherCtx := domainAuth.NewContext(context.Background(), domainAuth.Identity{UserID: fixtures.ID("other"), Role: user.RoleUser})
	_, err = h.ListEventRegistrations(otherCtx, connect.NewRequest(&v1.ListEventRegistrationsRequest{
		EventId: fixtures.ID("evt-1"),
	}))
	if err == nil {
		t.Fatal("expected permission denied for non-manager request")
	}
	if connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("non-manager code = %v, want %v", connect.CodeOf(err), connect.CodePermissionDenied)
	}

	creatorCtx := domainAuth.NewContext(context.Background(), domainAuth.Identity{UserID: fixtures.ID("creator-1"), Role: user.RoleOrganizer})
	resp, err := h.ListEventRegistrations(creatorCtx, connect.NewRequest(&v1.ListEventRegistrationsRequest{
		EventId: fixtures.ID("evt-1"),
	}))
	if err != nil {
		t.Fatalf("creator request error: %v", err)
	}
	if len(resp.Msg.Registrations) != 0 {
		t.Fatalf("registrations len = %d, want 0", len(resp.Msg.Registrations))
	}
}

func TestEventHandler_ListManagerEvents_InvalidPageToken(t *testing.T) {
	h := NewEventHandler(service.NewEventService(postgres.NewEventRepository(pgtest.New(t))))
	ctx := domainAuth.NewContext(context.Background(), domainAuth.Identity{UserID: fixtures.ID("manager-1"), Role: user.RoleOrganizer})

	_, err := h.ListManagerEvents(ctx, connect.NewRequest(&v1.ListManagerEventsRequest{
		PageSize:  20,
		PageToken: "-1",
	}))
	if err == nil {
		t.Fatal("expected invalid argument error for negative page token")
	}
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("code = %v, want %v", connect.CodeOf(err), connect.CodeInvalidArgument)
	}
}
