package handler

import (
	"context"
	"testing"

	"connectrpc.com/connect"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	domainAuth "github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

func TestGroupBuyHandler_UpdateGroupBuy_AccessControl(t *testing.T) {
	db, h, ctx := newGBHandler(t)
	draft := createGBProto(t, h, ctx, settingsProto())
	open := createGBProto(t, h, ctx, settingsProto())
	setGBStatus(t, db, open.Id, "open")
	update := func(ctx context.Context, id, title string) (*v1.UpdateGroupBuyResponse, error) {
		s := settingsProto()
		s.Title = title
		resp, err := h.UpdateGroupBuy(ctx, connect.NewRequest(&v1.UpdateGroupBuyRequest{Id: id, Settings: s}))
		if err != nil {
			return nil, err
		}
		return resp.Msg, nil
	}

	_, err := update(context.Background(), open.Id, "New Title")
	if connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("anonymous code = %v, want %v", connect.CodeOf(err), connect.CodeUnauthenticated)
	}

	otherCtx := domainAuth.NewContext(context.Background(), domainAuth.Identity{UserID: fixtures.ID("other"), Role: user.RoleUser})
	_, err = update(otherCtx, open.Id, "New Title")
	if connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("non-manager code on an open group buy = %v, want %v", connect.CodeOf(err), connect.CodePermissionDenied)
	}
	_, err = update(otherCtx, draft.Id, "New Title")
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("non-manager code on a draft = %v, want %v (GB-05)", connect.CodeOf(err), connect.CodeNotFound)
	}

	manager := fixtures.User(t, db, "manager-1", user.RoleUser)
	fixtures.GroupBuyManager(t, db, open.Id, manager.ID)
	resp, err := update(fixtures.AuthContext(manager), open.Id, "Manager Updated")
	if err != nil {
		t.Fatalf("manager update error: %v", err)
	}
	if resp.GroupBuy.GetSettings().GetTitle() != "Manager Updated" {
		t.Fatalf("title = %q, want %q", resp.GroupBuy.GetSettings().GetTitle(), "Manager Updated")
	}
	if resp.GroupBuy.IsCreator {
		t.Fatal("a manager is not the creator")
	}
}
