package handler

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

func code(err error) connect.Code { return connect.CodeOf(err) }

func TestInviteHandlers_CodesAndReason(t *testing.T) {
	db := pgtest.New(t)
	clk := clock.New(handlerT0)
	gbh := NewGroupBuyHandler(service.NewGroupBuyService(postgres.NewGroupBuyRepository(db), clk.Now), testImages)
	users := postgres.NewUserRepository(db)
	tokens := postgres.NewAccessTokenRepository(db)
	sessions := service.NewSessionService(users, postgres.NewSessionRepository(db), tokens, clk.Now)
	uh := NewUserHandler(service.NewUserService(users, postgres.NewIdentityRepository(db), tokens,
		postgres.NewManagementRepository(db), postgres.NewUserAdminRepository(db), sessions, clk.Now))

	owner := fixtures.User(t, db, "creator-1", user.RoleOrganizer)
	plain := fixtures.User(t, db, "plain-1", user.RoleUser)
	ownerCtx, plainCtx := fixtures.AuthContext(owner), fixtures.AuthContext(plain)
	gb := createGBProto(t, gbh, ownerCtx, settingsProto())

	create := func(ctx context.Context, id string, exp *timestamppb.Timestamp) (*connect.Response[v1.CreateManagerInviteResponse], error) {
		return gbh.CreateManagerInvite(ctx, connect.NewRequest(&v1.CreateManagerInviteRequest{GroupBuyId: id, ExpiresAt: exp}))
	}
	accept := func(ctx context.Context, token string) (*connect.Response[v1.AcceptManagerInviteResponse], error) {
		return uh.AcceptManagerInvite(ctx, connect.NewRequest(&v1.AcceptManagerInviteRequest{Token: token}))
	}
	revoke := func(ctx context.Context, id string) error {
		_, err := gbh.RevokeManagerInvite(ctx, connect.NewRequest(&v1.RevokeManagerInviteRequest{InviteId: id}))
		return err
	}
	remove := func(ctx context.Context, gbID, userID string) error {
		_, err := gbh.RemoveManager(ctx, connect.NewRequest(&v1.RemoveManagerRequest{GroupBuyId: gbID, UserId: userID}))
		return err
	}

	// CreateManagerInvite
	_, err := create(ownerCtx, "not-a-uuid", nil)
	assert.Equal(t, connect.CodeNotFound, code(err))
	_, err = create(context.Background(), gb.Id, nil)
	assert.Equal(t, connect.CodeUnauthenticated, code(err))
	_, err = create(plainCtx, gb.Id, nil)
	assert.Equal(t, connect.CodeNotFound, code(err), "a draft is hidden")
	_, err = create(ownerCtx, gb.Id, timestamppb.New(handlerT0.Add(31*24*time.Hour)))
	assert.Equal(t, connect.CodeInvalidArgument, code(err))
	resp, err := create(ownerCtx, gb.Id, nil)
	require.NoError(t, err)
	token := resp.Msg.Token
	assert.NotEmpty(t, token)
	assert.NotEmpty(t, resp.Msg.Invite.Id)
	assert.True(t, resp.Msg.Invite.ExpiresAt.AsTime().Equal(handlerT0.Add(7*24*time.Hour)))

	// AcceptManagerInvite
	_, err = accept(context.Background(), token)
	assert.Equal(t, connect.CodeUnauthenticated, code(err))
	_, err = accept(plainCtx, "unknown")
	assert.Equal(t, connect.CodeNotFound, code(err))
	viaToken := auth.NewContext(context.Background(), auth.Identity{UserID: plain.ID, Role: plain.Role, ViaToken: true})
	_, err = accept(viaToken, token)
	assert.Equal(t, connect.CodePermissionDenied, code(err))
	ok, err := accept(plainCtx, token)
	require.NoError(t, err)
	assert.Equal(t, gb.Id, ok.Msg.GroupBuyId)
	assert.Empty(t, ok.Msg.EventId)

	second := fixtures.User(t, db, "plain-2", user.RoleUser)
	_, err = accept(fixtures.AuthContext(second), token)
	require.Equal(t, connect.CodeFailedPrecondition, code(err))
	var ce *connect.Error
	require.ErrorAs(t, err, &ce)
	require.Len(t, ce.Details(), 1)
	val, verr := ce.Details()[0].Value()
	require.NoError(t, verr)
	assert.Equal(t, "INVITE_UNUSABLE", val.(*v1.ErrorDetail).Reason)

	// RevokeManagerInvite
	assert.Equal(t, connect.CodeNotFound, code(revoke(ownerCtx, "not-a-uuid")))
	assert.Equal(t, connect.CodeNotFound, code(revoke(ownerCtx, fixtures.ID("none"))))
	assert.Equal(t, connect.CodePermissionDenied, code(revoke(plainCtx, resp.Msg.Invite.Id)), "a manager")
	assert.Equal(t, connect.CodeFailedPrecondition, code(revoke(ownerCtx, resp.Msg.Invite.Id)), "already used")
	fresh, err := create(ownerCtx, gb.Id, nil)
	require.NoError(t, err)
	require.NoError(t, revoke(ownerCtx, fresh.Msg.Invite.Id))
	_, err = accept(fixtures.AuthContext(second), fresh.Msg.Token)
	require.ErrorAs(t, err, &ce)
	assert.Equal(t, connect.CodeFailedPrecondition, ce.Code())

	// RemoveManager
	assert.Equal(t, connect.CodeNotFound, code(remove(ownerCtx, "x", plain.ID)))
	assert.Equal(t, connect.CodeNotFound, code(remove(ownerCtx, gb.Id, "x")))
	assert.Equal(t, connect.CodeUnauthenticated, code(remove(context.Background(), gb.Id, plain.ID)))
	assert.Equal(t, connect.CodeNotFound, code(remove(fixtures.AuthContext(second), gb.Id, plain.ID)))
	assert.Equal(t, connect.CodeNotFound, code(remove(ownerCtx, gb.Id, owner.ID)), "the creator is no manager")
	require.NoError(t, remove(plainCtx, gb.Id, plain.ID))
	assert.Equal(t, connect.CodeNotFound, code(remove(ownerCtx, gb.Id, plain.ID)))
}

func TestGetManagerInviteHandler_CodesAndShape(t *testing.T) {
	db := pgtest.New(t)
	clk := clock.New(handlerT0)
	gbh := NewGroupBuyHandler(service.NewGroupBuyService(postgres.NewGroupBuyRepository(db), clk.Now), testImages)
	users := postgres.NewUserRepository(db)
	tokens := postgres.NewAccessTokenRepository(db)
	sessions := service.NewSessionService(users, postgres.NewSessionRepository(db), tokens, clk.Now)
	uh := NewUserHandler(service.NewUserService(users, postgres.NewIdentityRepository(db), tokens,
		postgres.NewManagementRepository(db), postgres.NewUserAdminRepository(db), sessions, clk.Now))

	owner := fixtures.User(t, db, "creator-1", user.RoleOrganizer)
	plain := fixtures.User(t, db, "plain-1", user.RoleUser)
	ownerCtx, plainCtx := fixtures.AuthContext(owner), fixtures.AuthContext(plain)
	gb := createGBProto(t, gbh, ownerCtx, settingsProto())
	created, err := gbh.CreateManagerInvite(ownerCtx, connect.NewRequest(&v1.CreateManagerInviteRequest{GroupBuyId: gb.Id}))
	require.NoError(t, err)
	get := func(ctx context.Context, token string) (*connect.Response[v1.GetManagerInviteResponse], error) {
		return uh.GetManagerInvite(ctx, connect.NewRequest(&v1.GetManagerInviteRequest{Token: token}))
	}

	_, err = get(context.Background(), created.Msg.Token)
	assert.Equal(t, connect.CodeUnauthenticated, code(err))

	resp, err := get(plainCtx, created.Msg.Token)
	require.NoError(t, err)
	assert.Equal(t, v1.ManagerInviteKind_MANAGER_INVITE_KIND_GROUP_BUY, resp.Msg.Kind)
	assert.Equal(t, "東京代購", resp.Msg.Title)
	assert.Equal(t, owner.ID, resp.Msg.Inviter.Id)
	assert.Equal(t, owner.DisplayName, resp.Msg.Inviter.DisplayName)

	require.NoError(t, db.Exec(`INSERT INTO events (id, title, creator_id) VALUES (?, '聚餐', ?)`, fixtures.ID("ev"), owner.ID).Error)
	require.NoError(t, db.Exec(`INSERT INTO manager_invites (id, token_hash, event_id, created_by, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`, fixtures.ID("ev-inv"), auth.HashSecret("event-token"), fixtures.ID("ev"), owner.ID, handlerT0.Add(time.Hour), handlerT0).Error)
	resp, err = get(plainCtx, "event-token")
	require.NoError(t, err)
	assert.Equal(t, v1.ManagerInviteKind_MANAGER_INVITE_KIND_EVENT, resp.Msg.Kind)
	assert.Equal(t, "聚餐", resp.Msg.Title)

	// Unknown, empty, used and revoked links answer one and the same NotFound.
	_, err = uh.AcceptManagerInvite(plainCtx, connect.NewRequest(&v1.AcceptManagerInviteRequest{Token: created.Msg.Token}))
	require.NoError(t, err)
	revoked, err := gbh.CreateManagerInvite(ownerCtx, connect.NewRequest(&v1.CreateManagerInviteRequest{GroupBuyId: gb.Id}))
	require.NoError(t, err)
	_, err = gbh.RevokeManagerInvite(ownerCtx, connect.NewRequest(&v1.RevokeManagerInviteRequest{InviteId: revoked.Msg.Invite.Id}))
	require.NoError(t, err)
	var messages []string
	for _, token := range []string{"unknown", "", created.Msg.Token, revoked.Msg.Token} {
		_, err := get(plainCtx, token)
		require.Equal(t, connect.CodeNotFound, code(err), token)
		messages = append(messages, err.Error())
		var ce *connect.Error
		require.ErrorAs(t, err, &ce)
		assert.Empty(t, ce.Details(), "no reason that tells the cases apart")
	}
	for _, m := range messages {
		assert.Equal(t, messages[0], m)
	}
}
