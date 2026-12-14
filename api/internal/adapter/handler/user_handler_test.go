package handler

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"
	"gorm.io/gorm"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

var userHandlerT0 = time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)

func newUserHandler(t *testing.T) (*UserHandler, *gorm.DB) {
	t.Helper()
	db := pgtest.New(t)
	clk := clock.New(userHandlerT0)
	users := postgres.NewUserRepository(db)
	tokens := postgres.NewAccessTokenRepository(db)
	sessions := service.NewSessionService(users, postgres.NewSessionRepository(db), tokens, clk.Now)
	svc := service.NewUserService(users, postgres.NewIdentityRepository(db), tokens,
		postgres.NewManagementRepository(db), postgres.NewUserAdminRepository(db), sessions, clk.Now)
	return NewUserHandler(svc), db
}

func TestUserHandler_GetMe(t *testing.T) {
	h, db := newUserHandler(t)

	resp, err := h.GetMe(context.Background(), connect.NewRequest(&v1.GetMeRequest{}))
	require.NoError(t, err)
	assert.Nil(t, resp.Msg.Me, "a guest gets an empty response")
	assert.Equal(t, "Asia/Taipei", resp.Msg.DefaultTimeZone, "guests get the default zone, Taipei unless configured")

	u := fixtures.User(t, db, "organizer-1", user.RoleOrganizer)
	require.NoError(t, postgres.NewIdentityRepository(db).Create(context.Background(), &user.Identity{
		ID: fixtures.ID("identity-1"), UserID: u.ID, Provider: user.ProviderDiscord, Subject: "s", CreatedAt: userHandlerT0,
	}))
	resp, err = h.GetMe(fixtures.AuthContext(u), connect.NewRequest(&v1.GetMeRequest{}))
	require.NoError(t, err)
	me := resp.Msg.Me
	require.NotNil(t, me)
	assert.Equal(t, u.ID, me.Id)
	assert.Equal(t, "organizer-1@example.test", me.Email)
	assert.Equal(t, v1.UserRole_USER_ROLE_ORGANIZER, me.Role)
	assert.True(t, me.ManagesAnything)
	assert.Equal(t, []v1.LoginProvider{v1.LoginProvider_LOGIN_PROVIDER_DISCORD}, me.LinkedProviders)
	assert.Nil(t, me.DefaultContact)
	assert.Equal(t, "Asia/Taipei", resp.Msg.DefaultTimeZone)

	assert.Empty(t, resp.Msg.ContactUrl, "none unless configured")

	configured := NewUserHandler(h.svc, WithDefaultTimeZone("Europe/London"), WithContactURL("https://forms.example/a"))
	for name, ctx := range map[string]context.Context{"guest": context.Background(), "member": fixtures.AuthContext(u)} {
		resp, err := configured.GetMe(ctx, connect.NewRequest(&v1.GetMeRequest{}))
		require.NoError(t, err, name)
		assert.Equal(t, "Europe/London", resp.Msg.DefaultTimeZone, name)
		assert.Equal(t, "https://forms.example/a", resp.Msg.ContactUrl, name)
	}
}

func TestUserHandler_UpdateMe_Contact(t *testing.T) {
	h, db := newUserHandler(t)
	u := fixtures.User(t, db, "user-1", user.RoleUser)
	ctx := fixtures.AuthContext(u)
	contact := func(p v1.ContactPlatform, handle string) *v1.Contact {
		return &v1.Contact{Platform: p, Handle: handle, Note: "ignored"}
	}

	resp, err := h.UpdateMe(ctx, connect.NewRequest(&v1.UpdateMeRequest{
		DisplayName: "Name", DefaultContact: contact(v1.ContactPlatform_CONTACT_PLATFORM_PLURK, "me"),
	}))
	require.NoError(t, err)
	assert.Equal(t, v1.ContactPlatform_CONTACT_PLATFORM_PLURK, resp.Msg.Me.DefaultContact.Platform)
	assert.Equal(t, "me", resp.Msg.Me.DefaultContact.Handle)

	for name, c := range map[string]*v1.Contact{
		"unspecified platform": contact(v1.ContactPlatform_CONTACT_PLATFORM_UNSPECIFIED, "x"),
		"unset contact":        nil,
	} {
		_, err = h.UpdateMe(ctx, connect.NewRequest(&v1.UpdateMeRequest{DisplayName: "Name", DefaultContact: contact(v1.ContactPlatform_CONTACT_PLATFORM_LINE, "again")}))
		require.NoError(t, err)
		resp, err = h.UpdateMe(ctx, connect.NewRequest(&v1.UpdateMeRequest{DisplayName: "Name", DefaultContact: c}))
		require.NoError(t, err, name)
		assert.Nil(t, resp.Msg.Me.DefaultContact, name)
		var row struct{ P, H *string }
		require.NoError(t, db.Raw(`SELECT default_contact_platform AS p, default_contact_handle AS h FROM users WHERE id = ?`, u.ID).Scan(&row).Error)
		assert.Nil(t, row.P, name)
		assert.Nil(t, row.H, name)
	}

	_, err = h.UpdateMe(ctx, connect.NewRequest(&v1.UpdateMeRequest{DisplayName: "Name", DefaultContact: contact(v1.ContactPlatform(99), "x")}))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	_, err = h.UpdateMe(ctx, connect.NewRequest(&v1.UpdateMeRequest{DisplayName: ""}))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	_, err = h.UpdateMe(context.Background(), connect.NewRequest(&v1.UpdateMeRequest{DisplayName: "x"}))
	assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
}

func TestUserHandler_UnlinkIdentity(t *testing.T) {
	h, db := newUserHandler(t)
	u := fixtures.User(t, db, "user-1", user.RoleUser)
	ctx := fixtures.AuthContext(u)
	ids := postgres.NewIdentityRepository(db)
	for i, p := range []user.Provider{user.ProviderDiscord, user.ProviderApple} {
		require.NoError(t, ids.Create(context.Background(), &user.Identity{
			ID: fixtures.ID("identity-" + string(p)), UserID: u.ID, Provider: p, Subject: "s" + string(rune('a'+i)), CreatedAt: userHandlerT0,
		}))
	}

	_, err := h.UnlinkIdentity(ctx, connect.NewRequest(&v1.UnlinkIdentityRequest{}))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "unspecified provider")

	resp, err := h.UnlinkIdentity(ctx, connect.NewRequest(&v1.UnlinkIdentityRequest{Provider: v1.LoginProvider_LOGIN_PROVIDER_DISCORD}))
	require.NoError(t, err)
	assert.Empty(t, resp.Msg.Me.LinkedProviders, "apple has no API value and is not listed")

	_, err = h.UnlinkIdentity(ctx, connect.NewRequest(&v1.UnlinkIdentityRequest{Provider: v1.LoginProvider_LOGIN_PROVIDER_GOOGLE}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
}

func TestUserHandler_AccessTokens(t *testing.T) {
	h, db := newUserHandler(t)
	u := fixtures.User(t, db, "organizer-1", user.RoleOrganizer)
	ctx := fixtures.AuthContext(u)

	_, err := h.CreateAccessToken(ctx, connect.NewRequest(&v1.CreateAccessTokenRequest{Name: "t"}))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "expires_at is required")
	_, err = h.CreateAccessToken(ctx, connect.NewRequest(&v1.CreateAccessTokenRequest{
		Name: "t", ExpiresAt: timestamppb.New(userHandlerT0.Add(-time.Hour)),
	}))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	created, err := h.CreateAccessToken(ctx, connect.NewRequest(&v1.CreateAccessTokenRequest{
		Name: "script", ExpiresAt: timestamppb.New(userHandlerT0.Add(time.Hour)),
	}))
	require.NoError(t, err)
	assert.NotEmpty(t, created.Msg.Plaintext)
	assert.Equal(t, "script", created.Msg.Token.Name)
	assert.Nil(t, created.Msg.Token.RevokedAt)

	list, err := h.ListAccessTokens(ctx, connect.NewRequest(&v1.ListAccessTokensRequest{}))
	require.NoError(t, err)
	require.Len(t, list.Msg.Tokens, 1)

	_, err = h.RevokeAccessToken(ctx, connect.NewRequest(&v1.RevokeAccessTokenRequest{Id: "not-a-uuid"}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = h.RevokeAccessToken(fixtures.AuthContext(fixtures.User(t, db, "organizer-2", user.RoleOrganizer)),
		connect.NewRequest(&v1.RevokeAccessTokenRequest{Id: created.Msg.Token.Id}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "someone else's token")
	_, err = h.RevokeAccessToken(ctx, connect.NewRequest(&v1.RevokeAccessTokenRequest{Id: created.Msg.Token.Id}))
	require.NoError(t, err)
	list, err = h.ListAccessTokens(ctx, connect.NewRequest(&v1.ListAccessTokensRequest{}))
	require.NoError(t, err)
	assert.NotNil(t, list.Msg.Tokens[0].RevokedAt)
}

func TestUserHandler_LookupUser(t *testing.T) {
	h, db := newUserHandler(t)
	target := fixtures.User(t, db, "target-1", user.RoleUser)
	organizer := fixtures.User(t, db, "organizer-1", user.RoleOrganizer)
	plain := fixtures.User(t, db, "user-1", user.RoleUser)

	_, err := h.LookupUser(fixtures.AuthContext(organizer), connect.NewRequest(&v1.LookupUserRequest{UserId: "nope"}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "not a uuid")
	_, err = h.LookupUser(fixtures.AuthContext(plain), connect.NewRequest(&v1.LookupUserRequest{UserId: target.ID}))
	assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	_, err = h.LookupUser(fixtures.AuthContext(organizer), connect.NewRequest(&v1.LookupUserRequest{UserId: fixtures.ID("nobody")}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

	resp, err := h.LookupUser(fixtures.AuthContext(organizer), connect.NewRequest(&v1.LookupUserRequest{UserId: target.ID}))
	require.NoError(t, err)
	assert.Equal(t, target.ID, resp.Msg.User.Id)
	assert.Equal(t, target.DisplayName, resp.Msg.User.DisplayName)
}

func TestToProtoUserRole(t *testing.T) {
	assert.Equal(t, v1.UserRole_USER_ROLE_USER, toProtoUserRole(user.RoleUser))
	assert.Equal(t, v1.UserRole_USER_ROLE_ORGANIZER, toProtoUserRole(user.RoleOrganizer))
	assert.Equal(t, v1.UserRole_USER_ROLE_SYSADMIN, toProtoUserRole(user.RoleSysAdmin))
	assert.Equal(t, v1.UserRole_USER_ROLE_UNSPECIFIED, toProtoUserRole(user.Role("")))
}

func TestUserHandler_AdminRPCs(t *testing.T) {
	h, db := newUserHandler(t)
	admin := fixtures.User(t, db, "admin-1", user.RoleSysAdmin)
	plain := fixtures.User(t, db, "user-1", user.RoleUser)
	target := fixtures.User(t, db, "target-1", user.RoleUser)
	ctx := fixtures.AuthContext(admin)
	code := func(err error) connect.Code { return connect.CodeOf(err) }

	t.Run("ListUsers", func(t *testing.T) {
		resp, err := h.ListUsers(ctx, connect.NewRequest(&v1.ListUsersRequest{
			Page: &v1.Page{Limit: 2}, Role: v1.UserRole_USER_ROLE_USER,
		}))
		require.NoError(t, err)
		assert.Equal(t, int32(2), resp.Msg.PageInfo.Total)
		require.Len(t, resp.Msg.Users, 2)
		var u *v1.AdminUser
		for _, got := range resp.Msg.Users {
			if got.Id == plain.ID {
				u = got
			}
		}
		require.NotNil(t, u, "the plain user is on the page")
		assert.Equal(t, "user-1@example.test", u.Email)
		assert.Equal(t, v1.UserRole_USER_ROLE_USER, u.Role)
		assert.Nil(t, u.SuspendedAt)
		assert.NotNil(t, u.CreatedAt)

		resp, err = h.ListUsers(ctx, connect.NewRequest(&v1.ListUsersRequest{}))
		require.NoError(t, err)
		assert.Len(t, resp.Msg.Users, 3)

		_, err = h.ListUsers(ctx, connect.NewRequest(&v1.ListUsersRequest{Page: &v1.Page{Offset: -1}}))
		assert.Equal(t, connect.CodeInvalidArgument, code(err))
		_, err = h.ListUsers(ctx, connect.NewRequest(&v1.ListUsersRequest{Role: v1.UserRole(99)}))
		assert.Equal(t, connect.CodeInvalidArgument, code(err))
		_, err = h.ListUsers(fixtures.AuthContext(plain), connect.NewRequest(&v1.ListUsersRequest{}))
		assert.Equal(t, connect.CodePermissionDenied, code(err))
		_, err = h.ListUsers(context.Background(), connect.NewRequest(&v1.ListUsersRequest{}))
		assert.Equal(t, connect.CodeUnauthenticated, code(err))
	})

	t.Run("UpdateUserRole", func(t *testing.T) {
		resp, err := h.UpdateUserRole(ctx, connect.NewRequest(&v1.UpdateUserRoleRequest{UserId: target.ID, Role: v1.UserRole_USER_ROLE_ORGANIZER}))
		require.NoError(t, err)
		assert.Equal(t, v1.UserRole_USER_ROLE_ORGANIZER, resp.Msg.User.Role)

		for name, tc := range map[string]struct {
			req  *v1.UpdateUserRoleRequest
			ctx  context.Context
			want connect.Code
		}{
			"unspecified role": {&v1.UpdateUserRoleRequest{UserId: target.ID}, ctx, connect.CodeInvalidArgument},
			"unknown role":     {&v1.UpdateUserRoleRequest{UserId: target.ID, Role: v1.UserRole(99)}, ctx, connect.CodeInvalidArgument},
			"not a uuid":       {&v1.UpdateUserRoleRequest{UserId: "x", Role: v1.UserRole_USER_ROLE_USER}, ctx, connect.CodeNotFound},
			"unknown user":     {&v1.UpdateUserRoleRequest{UserId: fixtures.ID("nobody"), Role: v1.UserRole_USER_ROLE_USER}, ctx, connect.CodeNotFound},
			"self":             {&v1.UpdateUserRoleRequest{UserId: admin.ID, Role: v1.UserRole_USER_ROLE_USER}, ctx, connect.CodeFailedPrecondition},
			"not sysadmin":     {&v1.UpdateUserRoleRequest{UserId: target.ID, Role: v1.UserRole_USER_ROLE_USER}, fixtures.AuthContext(plain), connect.CodePermissionDenied},
		} {
			_, err := h.UpdateUserRole(tc.ctx, connect.NewRequest(tc.req))
			assert.Equal(t, tc.want, code(err), name)
		}
	})

	t.Run("SetUserSuspended", func(t *testing.T) {
		resp, err := h.SetUserSuspended(ctx, connect.NewRequest(&v1.SetUserSuspendedRequest{UserId: target.ID, Suspended: true}))
		require.NoError(t, err)
		assert.NotNil(t, resp.Msg.User.SuspendedAt)
		resp, err = h.SetUserSuspended(ctx, connect.NewRequest(&v1.SetUserSuspendedRequest{UserId: target.ID}))
		require.NoError(t, err)
		assert.Nil(t, resp.Msg.User.SuspendedAt)

		for name, tc := range map[string]struct {
			req  *v1.SetUserSuspendedRequest
			ctx  context.Context
			want connect.Code
		}{
			"not a uuid":   {&v1.SetUserSuspendedRequest{UserId: "x", Suspended: true}, ctx, connect.CodeNotFound},
			"unknown user": {&v1.SetUserSuspendedRequest{UserId: fixtures.ID("nobody"), Suspended: true}, ctx, connect.CodeNotFound},
			"self":         {&v1.SetUserSuspendedRequest{UserId: admin.ID, Suspended: true}, ctx, connect.CodeFailedPrecondition},
			"not sysadmin": {&v1.SetUserSuspendedRequest{UserId: target.ID, Suspended: true}, fixtures.AuthContext(plain), connect.CodePermissionDenied},
		} {
			_, err := h.SetUserSuspended(tc.ctx, connect.NewRequest(tc.req))
			assert.Equal(t, tc.want, code(err), name)
		}
	})
}

func TestUserHandler_HomeRPCs(t *testing.T) {
	db := pgtest.New(t)
	clk := clock.New(userHandlerT0)
	repo := postgres.NewGroupBuyRepository(db)
	gbSvc := service.NewGroupBuyService(repo, clk.Now)
	users := postgres.NewUserRepository(db)
	tokens := postgres.NewAccessTokenRepository(db)
	sessions := service.NewSessionService(users, postgres.NewSessionRepository(db), tokens, clk.Now)
	h := NewUserHandler(service.NewUserService(users, postgres.NewIdentityRepository(db), tokens,
		postgres.NewManagementRepository(db), postgres.NewUserAdminRepository(db), sessions, clk.Now),
		WithHome(service.NewHomeService(gbSvc, nil), testImages))

	// Nothing open: an anonymous caller gets an empty answer.
	resp, err := h.GetHomeFeatured(context.Background(), connect.NewRequest(&v1.GetHomeFeaturedRequest{}))
	require.NoError(t, err)
	assert.Empty(t, resp.Msg.GroupBuyId)
	assert.Empty(t, resp.Msg.EventId)

	org := fixtures.User(t, db, "home-organizer", user.RoleOrganizer)
	orgCtx := fixtures.AuthContext(org)
	deadline := userHandlerT0.Add(48 * time.Hour)
	created, err := gbSvc.CreateGroupBuy(orgCtx, service.GroupBuySettingsInput{
		Title: "東京代購", SourceCurrency: "JPY", ExchangeRate: "0.25", Deadline: &deadline,
		Rounding:    &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodRound},
		PricingMode: groupbuy.PricingModePerItem, PickupTiming: groupbuy.PickupTimingAtOrder, PaymentTiming: groupbuy.PaymentTimingAtOrder,
		Payment:       &service.PaymentSettingsInput{CashEnabled: true},
		PickupOptions: []service.PickupOptionInput{{Type: groupbuy.PickupTypeSelf}},
	})
	require.NoError(t, err)
	gbID := created.GroupBuy.ID
	require.NoError(t, db.Exec(`UPDATE group_buys SET cover_image_key = 'cover/tokyo.jpg' WHERE id = ?`, gbID).Error)
	p, err := gbSvc.AddProduct(orgCtx, gbID, service.ProductInput{Name: "餅乾", PriceOriginal: "100", Specs: []service.SpecInput{{Name: "原味"}}})
	require.NoError(t, err)
	_, err = gbSvc.UpdateGroupBuyStatus(orgCtx, gbID, groupbuy.GroupBuyStatusActive, nil, false)
	require.NoError(t, err)

	resp, err = h.GetHomeFeatured(context.Background(), connect.NewRequest(&v1.GetHomeFeaturedRequest{}))
	require.NoError(t, err)
	assert.Equal(t, gbID, resp.Msg.GroupBuyId)
	assert.Equal(t, "東京代購", resp.Msg.Title)
	assert.Equal(t, "https://img.test/cover/tokyo.jpg", resp.Msg.CoverImageUrl)
	assert.Equal(t, "User home-organizer", resp.Msg.CreatorDisplayName)
	assert.True(t, resp.Msg.Deadline.AsTime().Equal(deadline))
	assert.Equal(t, int32(1), resp.Msg.ItemCount)

	// A guest has no to-do list.
	_, err = h.GetMyTodos(context.Background(), connect.NewRequest(&v1.GetMyTodosRequest{}))
	assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))

	// A buyer who ordered 100 yen at 0.25 owes 25.
	buyer := fixtures.User(t, db, "home-buyer", user.RoleUser)
	ctx := fixtures.AuthContext(buyer)
	_, err = h.GetMyTodos(ctx, connect.NewRequest(&v1.GetMyTodosRequest{}))
	require.NoError(t, err)
	_, _, err = gbSvc.SaveMyOrder(ctx, service.SaveMyOrderInput{
		GroupBuyID: gbID, Items: []service.DesiredQuantity{{SpecID: p.Specs[0].ID, Quantity: 1}},
		Contact: service.ContactInput{Platform: "line", Handle: "@b"}, Pickup: &service.PickupInput{Type: groupbuy.PickupTypeSelf},
	})
	require.NoError(t, err)
	todos, err := h.GetMyTodos(ctx, connect.NewRequest(&v1.GetMyTodosRequest{}))
	require.NoError(t, err)
	require.Len(t, todos.Msg.Todos, 1)
	td := todos.Msg.Todos[0]
	assert.Equal(t, v1.TodoKind_TODO_KIND_PAY_DIFFERENCE, td.Kind)
	assert.Equal(t, gbID, td.GroupBuyId)
	assert.Empty(t, td.EventId)
	assert.Equal(t, "東京代購", td.Title)
	assert.Equal(t, int64(25), td.Amount)
}

func TestDeleteMe(t *testing.T) {
	_, db := newUserHandler(t)
	users := postgres.NewUserRepository(db)
	tokens := postgres.NewAccessTokenRepository(db)
	clk := clock.New(time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC))
	svc := service.NewUserService(users, postgres.NewIdentityRepository(db), tokens, postgres.NewManagementRepository(db),
		postgres.NewUserAdminRepository(db), service.NewSessionService(users, postgres.NewSessionRepository(db), tokens, clk.Now), clk.Now)
	h := NewUserHandler(svc, WithAccounts(service.NewAccountService(postgres.NewAccountRepository(db), clk.Now)))
	org := fixtures.User(t, db, "deleting", user.RoleOrganizer)
	ctx := fixtures.AuthContext(org)
	evID := fixtures.Event(t, db, "own", org.ID)

	list, err := h.GetMyDeletionBlockers(ctx, connect.NewRequest(&v1.GetMyDeletionBlockersRequest{}))
	require.NoError(t, err)
	require.Len(t, list.Msg.Blockers, 1)
	assert.Equal(t, v1.DeletionBlockerKind_DELETION_BLOCKER_KIND_EVENT_NOT_ARCHIVED, list.Msg.Blockers[0].Kind)
	assert.Equal(t, evID, list.Msg.Blockers[0].EventId)
	assert.Empty(t, list.Msg.Blockers[0].GroupBuyId)
	assert.NotEmpty(t, list.Msg.Blockers[0].Title)

	_, err = h.DeleteMe(ctx, connect.NewRequest(&v1.DeleteMeRequest{ConfirmDisplayName: org.DisplayName}))
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	var ce *connect.Error
	require.ErrorAs(t, err, &ce)
	require.Len(t, ce.Details(), 1)
	detail, err := ce.Details()[0].Value()
	require.NoError(t, err)
	assert.Equal(t, "DELETION_BLOCKED", detail.(*v1.ErrorDetail).Reason)

	require.NoError(t, db.Exec(`DELETE FROM events`).Error)
	_, err = h.DeleteMe(ctx, connect.NewRequest(&v1.DeleteMeRequest{ConfirmDisplayName: "x"}))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	_, err = h.DeleteMe(ctx, connect.NewRequest(&v1.DeleteMeRequest{ConfirmDisplayName: org.DisplayName}))
	require.NoError(t, err)
	_, err = h.GetMyDeletionBlockers(ctx, connect.NewRequest(&v1.GetMyDeletionBlockersRequest{}))
	assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))

	_, err = NewUserHandler(svc).DeleteMe(ctx, connect.NewRequest(&v1.DeleteMeRequest{}))
	assert.Equal(t, connect.CodeUnimplemented, connect.CodeOf(err))
}
