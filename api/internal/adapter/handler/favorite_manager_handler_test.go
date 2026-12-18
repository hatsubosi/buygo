package handler

import (
	"context"
	"fmt"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

func TestFavoriteManagerHandlers_Codes(t *testing.T) {
	db := pgtest.New(t)
	clk := clock.New(handlerT0)
	gbh := NewGroupBuyHandler(service.NewGroupBuyService(postgres.NewGroupBuyRepository(db), clk.Now), testImages)
	users := postgres.NewUserRepository(db)
	tokens := postgres.NewAccessTokenRepository(db)
	sessions := service.NewSessionService(users, postgres.NewSessionRepository(db), tokens, clk.Now)
	uh := NewUserHandler(service.NewUserService(users, postgres.NewIdentityRepository(db), tokens,
		postgres.NewManagementRepository(db), postgres.NewUserAdminRepository(db), sessions, clk.Now))

	owner := fixtures.User(t, db, "creator-1", user.RoleOrganizer)
	mgr := fixtures.User(t, db, "manager-1", user.RoleUser)
	plain := fixtures.User(t, db, "plain-1", user.RoleUser)
	ownerCtx, mgrCtx, plainCtx := fixtures.AuthContext(owner), fixtures.AuthContext(mgr), fixtures.AuthContext(plain)
	gb := createGBProto(t, gbh, ownerCtx, settingsProto())
	fixtures.GroupBuyManager(t, db, gb.Id, mgr.ID)

	list := func(ctx context.Context) ([]*v1.UserRef, error) {
		r, err := uh.ListFavoriteManagers(ctx, connect.NewRequest(&v1.ListFavoriteManagersRequest{}))
		if err != nil {
			return nil, err
		}
		return r.Msg.Users, nil
	}
	add := func(ctx context.Context, id string) error {
		_, err := uh.AddFavoriteManager(ctx, connect.NewRequest(&v1.AddFavoriteManagerRequest{UserId: id}))
		return err
	}
	remove := func(ctx context.Context, id string) error {
		_, err := uh.RemoveFavoriteManager(ctx, connect.NewRequest(&v1.RemoveFavoriteManagerRequest{UserId: id}))
		return err
	}
	fromFavs := func(ctx context.Context, gbID string, ids ...string) (*connect.Response[v1.AddManagersFromFavoritesResponse], error) {
		return gbh.AddManagersFromFavorites(ctx, connect.NewRequest(&v1.AddManagersFromFavoritesRequest{GroupBuyId: gbID, UserIds: ids}))
	}
	viaToken := auth.NewContext(context.Background(), auth.Identity{UserID: owner.ID, Role: owner.Role, ViaToken: true})

	// Unauthenticated
	_, err := list(context.Background())
	assert.Equal(t, connect.CodeUnauthenticated, code(err))
	assert.Equal(t, connect.CodeUnauthenticated, code(add(context.Background(), mgr.ID)))
	assert.Equal(t, connect.CodeUnauthenticated, code(remove(context.Background(), mgr.ID)))
	_, err = fromFavs(context.Background(), gb.Id, mgr.ID)
	assert.Equal(t, connect.CodeUnauthenticated, code(err))

	// AddFavoriteManager
	assert.Equal(t, connect.CodeNotFound, code(add(ownerCtx, "not-a-uuid")))
	assert.Equal(t, connect.CodeInvalidArgument, code(add(ownerCtx, owner.ID)), "myself")
	assert.Equal(t, connect.CodeNotFound, code(add(ownerCtx, plain.ID)), "manages nothing of mine")
	assert.Equal(t, connect.CodeNotFound, code(add(ownerCtx, fixtures.ID("nobody"))))
	require.NoError(t, add(viaToken, mgr.ID), "an access token may call it (TK-05 does not list it)")
	require.NoError(t, add(ownerCtx, mgr.ID), "twice")

	// ListFavoriteManagers
	users1, err := list(viaToken)
	require.NoError(t, err)
	require.Len(t, users1, 1)
	assert.Equal(t, mgr.ID, users1[0].Id)
	assert.Equal(t, mgr.DisplayName, users1[0].DisplayName)
	empty, err := list(plainCtx)
	require.NoError(t, err)
	assert.Empty(t, empty)

	// AddManagersFromFavorites
	_, err = fromFavs(ownerCtx, "not-a-uuid", mgr.ID)
	assert.Equal(t, connect.CodeNotFound, code(err))
	_, err = fromFavs(ownerCtx, gb.Id, "not-a-uuid")
	assert.Equal(t, connect.CodeNotFound, code(err))
	_, err = fromFavs(ownerCtx, gb.Id)
	assert.Equal(t, connect.CodeInvalidArgument, code(err), "no ids")
	many := make([]string, 51)
	for i := range many {
		many[i] = fixtures.ID(fmt.Sprintf("x%d", i))
	}
	_, err = fromFavs(ownerCtx, gb.Id, many...)
	assert.Equal(t, connect.CodeInvalidArgument, code(err), "51 ids")
	_, err = fromFavs(ownerCtx, gb.Id, mgr.ID, plain.ID)
	assert.Equal(t, connect.CodeNotFound, code(err), "one id off the list")
	_, err = fromFavs(mgrCtx, gb.Id, mgr.ID)
	assert.Equal(t, connect.CodePermissionDenied, code(err), "a manager")
	_, err = fromFavs(plainCtx, gb.Id, mgr.ID)
	assert.Equal(t, connect.CodeNotFound, code(err), "a draft is hidden")

	fixtures.FavoriteManager(t, db, owner.ID, plain.ID)
	_, err = fromFavs(viaToken, gb.Id, mgr.ID, plain.ID)
	assert.Equal(t, connect.CodePermissionDenied, code(err), "an access token may not (TK-05)")
	resp, err := fromFavs(ownerCtx, gb.Id, mgr.ID, plain.ID, plain.ID)
	require.NoError(t, err)
	var got []string
	for _, m := range resp.Msg.Managers {
		got = append(got, m.Id)
	}
	assert.ElementsMatch(t, []string{mgr.ID, plain.ID}, got)

	// RemoveFavoriteManager
	assert.Equal(t, connect.CodeNotFound, code(remove(ownerCtx, "not-a-uuid")))
	require.NoError(t, remove(ownerCtx, mgr.ID))
	require.NoError(t, remove(ownerCtx, mgr.ID), "twice")
	users2, err := list(ownerCtx)
	require.NoError(t, err)
	require.Len(t, users2, 1)
	assert.Equal(t, plain.ID, users2[0].Id)
}
