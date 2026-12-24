package handler

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/gen/buygo/v1/buygov1connect"
	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// UserHandler serves UserService.
type UserHandler struct {
	svc    *service.UserService
	home   *service.HomeService
	images image.PublicBase
	// The deployment's default time zone, sent by GetMe (EV-06).
	defaultZone string
	contactURL  string

	announcements *service.AnnouncementService
	accounts      *service.AccountService
	addresses     *service.AddressService
}

// UserHandlerOption configures a UserHandler.
type UserHandlerOption func(*UserHandler)

// WithHome serves the home page RPCs (GetHomeFeatured, GetMyTodos) from home;
// images is where cover images are shown from. Without it they answer
// Unimplemented.
func WithHome(home *service.HomeService, images image.PublicBase) UserHandlerOption {
	return func(h *UserHandler) { h.home, h.images = home, images }
}

// WithAnnouncements serves the announcement RPCs from announcements. Without
// it they answer Unimplemented.
func WithAnnouncements(announcements *service.AnnouncementService) UserHandlerOption {
	return func(h *UserHandler) { h.announcements = announcements }
}

// WithAccounts serves GetMyDeletionBlockers and DeleteMe from accounts.
// Without it they answer Unimplemented.
func WithAccounts(accounts *service.AccountService) UserHandlerOption {
	return func(h *UserHandler) { h.accounts = accounts }
}

// WithAddresses serves the address and notification RPCs from addresses and
// adds them to the caller's own account. Without it they answer
// Unimplemented.
func WithAddresses(addresses *service.AddressService) UserHandlerOption {
	return func(h *UserHandler) { h.addresses = addresses }
}

// WithDefaultTimeZone sets the zone GetMe reports as the deployment's default
// (BUYGO_DEFAULT_TIME_ZONE). Without it, Asia/Taipei.
func WithDefaultTimeZone(name string) UserHandlerOption {
	return func(h *UserHandler) { h.defaultZone = name }
}

// WithContactURL sets the address GetMe reports for reaching whoever runs
// the site (BUYGO_CONTACT_URL). Without it, none.
func WithContactURL(address string) UserHandlerOption {
	return func(h *UserHandler) { h.contactURL = address }
}

func NewUserHandler(svc *service.UserService, opts ...UserHandlerOption) *UserHandler {
	h := &UserHandler{svc: svc, defaultZone: event.FallbackTimeZone}
	for _, o := range opts {
		o(h)
	}
	return h
}

var _ buygov1connect.UserServiceHandler = (*UserHandler)(nil)

func (h *UserHandler) GetMe(ctx context.Context, _ *connect.Request[v1.GetMeRequest]) (*connect.Response[v1.GetMeResponse], error) {
	me, err := h.svc.GetMe(ctx)
	if err != nil {
		return nil, mapError(err)
	}
	out, err := h.protoMe(ctx, me)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.GetMeResponse{Me: out, DefaultTimeZone: h.defaultZone, ContactUrl: h.contactURL}), nil
}

func (h *UserHandler) UpdateMe(ctx context.Context, req *connect.Request[v1.UpdateMeRequest]) (*connect.Response[v1.UpdateMeResponse], error) {
	platform, handle := "", ""
	if c := req.Msg.DefaultContact; c != nil && c.Platform != v1.ContactPlatform_CONTACT_PLATFORM_UNSPECIFIED {
		var ok bool
		platform, ok = fromProtoContactPlatform(c.Platform)
		if !ok {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("unknown contact platform"))
		}
		handle = c.Handle
	}
	me, err := h.svc.UpdateMe(ctx, req.Msg.DisplayName, platform, handle)
	if err != nil {
		return nil, mapError(err)
	}
	out, err := h.protoMe(ctx, me)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.UpdateMeResponse{Me: out}), nil
}

func (h *UserHandler) UnlinkIdentity(ctx context.Context, req *connect.Request[v1.UnlinkIdentityRequest]) (*connect.Response[v1.UnlinkIdentityResponse], error) {
	provider, ok := fromProtoLoginProvider(req.Msg.Provider)
	if !ok {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("unknown login provider"))
	}
	me, err := h.svc.UnlinkIdentity(ctx, provider)
	if err != nil {
		return nil, mapError(err)
	}
	out, err := h.protoMe(ctx, me)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.UnlinkIdentityResponse{Me: out}), nil
}

func (h *UserHandler) CreateAccessToken(ctx context.Context, req *connect.Request[v1.CreateAccessTokenRequest]) (*connect.Response[v1.CreateAccessTokenResponse], error) {
	if req.Msg.ExpiresAt == nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("expires_at is required"))
	}
	tok, plaintext, err := h.svc.CreateAccessToken(ctx, req.Msg.Name, req.Msg.ExpiresAt.AsTime())
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.CreateAccessTokenResponse{
		Token:     toProtoAccessToken(tok),
		Plaintext: plaintext,
	}), nil
}

func (h *UserHandler) ListAccessTokens(ctx context.Context, req *connect.Request[v1.ListAccessTokensRequest]) (*connect.Response[v1.ListAccessTokensResponse], error) {
	limit, offset, err := pageOf(req.Msg.Page)
	if err != nil {
		return nil, err
	}
	tokens, total, err := h.svc.ListAccessTokens(ctx, limit, offset)
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*v1.AccessToken, 0, len(tokens))
	for _, t := range tokens {
		out = append(out, toProtoAccessToken(t))
	}
	return connect.NewResponse(&v1.ListAccessTokensResponse{Tokens: out, PageInfo: &v1.PageInfo{Total: safeIntToInt32(total)}}), nil
}

func (h *UserHandler) RevokeAccessToken(ctx context.Context, req *connect.Request[v1.RevokeAccessTokenRequest]) (*connect.Response[v1.RevokeAccessTokenResponse], error) {
	if err := checkID(req.Msg.Id); err != nil {
		return nil, err
	}
	if err := h.svc.RevokeAccessToken(ctx, req.Msg.Id); err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.RevokeAccessTokenResponse{}), nil
}

func (h *UserHandler) GetManagerInvite(ctx context.Context, req *connect.Request[v1.GetManagerInviteRequest]) (*connect.Response[v1.GetManagerInviteResponse], error) {
	info, err := h.svc.GetManagerInvite(ctx, req.Msg.Token)
	if err != nil {
		return nil, mapError(err)
	}
	kind := v1.ManagerInviteKind_MANAGER_INVITE_KIND_GROUP_BUY
	if info.Kind == user.ManagerInviteKindEvent {
		kind = v1.ManagerInviteKind_MANAGER_INVITE_KIND_EVENT
	}
	return connect.NewResponse(&v1.GetManagerInviteResponse{Kind: kind, Title: info.Title, Inviter: toProtoUserRef(info.Inviter)}), nil
}

func (h *UserHandler) AcceptManagerInvite(ctx context.Context, req *connect.Request[v1.AcceptManagerInviteRequest]) (*connect.Response[v1.AcceptManagerInviteResponse], error) {
	target, err := h.svc.AcceptManagerInvite(ctx, req.Msg.Token)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.AcceptManagerInviteResponse{GroupBuyId: target.GroupBuyID, EventId: target.EventID}), nil
}

func (h *UserHandler) ListFavoriteManagers(ctx context.Context, req *connect.Request[v1.ListFavoriteManagersRequest]) (*connect.Response[v1.ListFavoriteManagersResponse], error) {
	limit, offset, err := pageOf(req.Msg.Page)
	if err != nil {
		return nil, err
	}
	users, total, err := h.svc.ListFavoriteManagers(ctx, limit, offset)
	if err != nil {
		return nil, mapError(err)
	}
	out := &v1.ListFavoriteManagersResponse{PageInfo: &v1.PageInfo{Total: safeIntToInt32(total)}}
	for _, u := range users {
		out.Users = append(out.Users, toProtoUserRef(u))
	}
	return connect.NewResponse(out), nil
}

func (h *UserHandler) AddFavoriteManager(ctx context.Context, req *connect.Request[v1.AddFavoriteManagerRequest]) (*connect.Response[v1.AddFavoriteManagerResponse], error) {
	if err := checkID(req.Msg.UserId); err != nil {
		return nil, err
	}
	if err := h.svc.AddFavoriteManager(ctx, req.Msg.UserId); err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.AddFavoriteManagerResponse{}), nil
}

func (h *UserHandler) RemoveFavoriteManager(ctx context.Context, req *connect.Request[v1.RemoveFavoriteManagerRequest]) (*connect.Response[v1.RemoveFavoriteManagerResponse], error) {
	if err := checkID(req.Msg.UserId); err != nil {
		return nil, err
	}
	if err := h.svc.RemoveFavoriteManager(ctx, req.Msg.UserId); err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.RemoveFavoriteManagerResponse{}), nil
}

func (h *UserHandler) ListFavoriteVips(ctx context.Context, req *connect.Request[v1.ListFavoriteVipsRequest]) (*connect.Response[v1.ListFavoriteVipsResponse], error) {
	limit, offset, err := pageOf(req.Msg.Page)
	if err != nil {
		return nil, err
	}
	users, total, err := h.svc.ListFavoriteVips(ctx, limit, offset)
	if err != nil {
		return nil, mapError(err)
	}
	out := &v1.ListFavoriteVipsResponse{PageInfo: &v1.PageInfo{Total: safeIntToInt32(total)}}
	for _, u := range users {
		out.Users = append(out.Users, toProtoUserRef(u))
	}
	return connect.NewResponse(out), nil
}

func (h *UserHandler) AddFavoriteVip(ctx context.Context, req *connect.Request[v1.AddFavoriteVipRequest]) (*connect.Response[v1.AddFavoriteVipResponse], error) {
	if err := checkID(req.Msg.UserId); err != nil {
		return nil, err
	}
	if err := h.svc.AddFavoriteVip(ctx, req.Msg.UserId); err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.AddFavoriteVipResponse{}), nil
}

func (h *UserHandler) RemoveFavoriteVip(ctx context.Context, req *connect.Request[v1.RemoveFavoriteVipRequest]) (*connect.Response[v1.RemoveFavoriteVipResponse], error) {
	if err := checkID(req.Msg.UserId); err != nil {
		return nil, err
	}
	if err := h.svc.RemoveFavoriteVip(ctx, req.Msg.UserId); err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.RemoveFavoriteVipResponse{}), nil
}

func (h *UserHandler) LookupUser(ctx context.Context, req *connect.Request[v1.LookupUserRequest]) (*connect.Response[v1.LookupUserResponse], error) {
	if err := checkID(req.Msg.UserId); err != nil {
		return nil, err
	}
	u, err := h.svc.LookupUser(ctx, req.Msg.UserId)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.LookupUserResponse{User: toProtoUserRef(u)}), nil
}

func (h *UserHandler) ListUsers(ctx context.Context, req *connect.Request[v1.ListUsersRequest]) (*connect.Response[v1.ListUsersResponse], error) {
	q := service.ListUsersQuery{Query: req.Msg.Query, SuspendedOnly: req.Msg.SuspendedOnly}
	if p := req.Msg.Page; p != nil {
		q.Limit, q.Offset = int(p.Limit), int(p.Offset)
	}
	if req.Msg.Role != v1.UserRole_USER_ROLE_UNSPECIFIED {
		role, ok := fromProtoUserRole(req.Msg.Role)
		if !ok {
			return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("unknown role"))
		}
		q.Role = role
	}
	users, total, err := h.svc.ListUsers(ctx, q)
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*v1.AdminUser, 0, len(users))
	for _, u := range users {
		out = append(out, toProtoAdminUser(u))
	}
	return connect.NewResponse(&v1.ListUsersResponse{Users: out, PageInfo: &v1.PageInfo{Total: safeIntToInt32(total)}}), nil
}

func (h *UserHandler) UpdateUserRole(ctx context.Context, req *connect.Request[v1.UpdateUserRoleRequest]) (*connect.Response[v1.UpdateUserRoleResponse], error) {
	if err := checkID(req.Msg.UserId); err != nil {
		return nil, err
	}
	role, ok := fromProtoUserRole(req.Msg.Role)
	if !ok {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("role must be user, organizer or sysadmin"))
	}
	u, err := h.svc.UpdateUserRole(ctx, req.Msg.UserId, role)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.UpdateUserRoleResponse{User: toProtoAdminUser(u)}), nil
}

func (h *UserHandler) SetUserSuspended(ctx context.Context, req *connect.Request[v1.SetUserSuspendedRequest]) (*connect.Response[v1.SetUserSuspendedResponse], error) {
	if err := checkID(req.Msg.UserId); err != nil {
		return nil, err
	}
	u, err := h.svc.SetUserSuspended(ctx, req.Msg.UserId, req.Msg.Suspended)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.SetUserSuspendedResponse{User: toProtoAdminUser(u)}), nil
}

func toProtoAdminUser(a *user.AdminUser) *v1.AdminUser {
	u := a.User
	out := &v1.AdminUser{
		Id:               u.ID,
		DisplayName:      u.DisplayName,
		Email:            u.Email,
		Role:             toProtoUserRole(u.Role),
		CreatedAt:        timestamppb.New(u.CreatedAt),
		GroupBuysCreated: safeIntToInt32(a.GroupBuysCreated),
		EventsCreated:    safeIntToInt32(a.EventsCreated),
		ManagedCount:     safeIntToInt32(a.ManagedCount),
	}
	if u.SuspendedAt != nil {
		out.SuspendedAt = timestamppb.New(*u.SuspendedAt)
	}
	for _, p := range a.Providers {
		if lp, ok := toProtoLoginProvider(p); ok {
			out.LinkedProviders = append(out.LinkedProviders, lp)
		}
	}
	return out
}

func toProtoMe(me *service.Me) *v1.Me {
	if me == nil {
		return nil
	}
	u := me.User
	out := &v1.Me{
		Id:              u.ID,
		DisplayName:     u.DisplayName,
		AvatarUrl:       u.AvatarURL,
		Email:           u.Email,
		Role:            toProtoUserRole(u.Role),
		ManagesAnything: me.ManagesAnything,
		CreatedAt:       timestamppb.New(u.CreatedAt),
		EmailConfirmed:  u.Email != "" && u.EmailConfirmedAt != nil,
		NotifyActivity:  u.NotifyActivity,
		NotifyDeadline:  u.NotifyDeadline,
	}
	for _, p := range me.Providers {
		if lp, ok := toProtoLoginProvider(p); ok {
			out.LinkedProviders = append(out.LinkedProviders, lp)
		}
	}
	if platform, ok := toProtoContactPlatform(u.DefaultContactPlatform); ok {
		out.DefaultContact = &v1.Contact{Platform: platform, Handle: u.DefaultContactHandle}
	}
	return out
}

func toProtoAccessToken(t *user.AccessToken) *v1.AccessToken {
	out := &v1.AccessToken{
		Id:        t.ID,
		Name:      t.Name,
		ExpiresAt: timestamppb.New(t.ExpiresAt),
		CreatedAt: timestamppb.New(t.CreatedAt),
	}
	if t.RevokedAt != nil {
		out.RevokedAt = timestamppb.New(*t.RevokedAt)
	}
	if t.LastUsedAt != nil {
		out.LastUsedAt = timestamppb.New(*t.LastUsedAt)
	}
	return out
}

func toProtoUserRole(r user.Role) v1.UserRole {
	switch r {
	case user.RoleUser:
		return v1.UserRole_USER_ROLE_USER
	case user.RoleOrganizer:
		return v1.UserRole_USER_ROLE_ORGANIZER
	case user.RoleSysAdmin:
		return v1.UserRole_USER_ROLE_SYSADMIN
	default:
		return v1.UserRole_USER_ROLE_UNSPECIFIED
	}
}

// fromProtoUserRole has no value for UNSPECIFIED or an unknown number.
func fromProtoUserRole(r v1.UserRole) (user.Role, bool) {
	switch r {
	case v1.UserRole_USER_ROLE_USER:
		return user.RoleUser, true
	case v1.UserRole_USER_ROLE_ORGANIZER:
		return user.RoleOrganizer, true
	case v1.UserRole_USER_ROLE_SYSADMIN:
		return user.RoleSysAdmin, true
	default:
		return "", false
	}
}

// toProtoLoginProvider has no value for providers the API does not name (apple).
func toProtoLoginProvider(p user.Provider) (v1.LoginProvider, bool) {
	switch p {
	case user.ProviderDiscord:
		return v1.LoginProvider_LOGIN_PROVIDER_DISCORD, true
	case user.ProviderLine:
		return v1.LoginProvider_LOGIN_PROVIDER_LINE, true
	case user.ProviderGoogle:
		return v1.LoginProvider_LOGIN_PROVIDER_GOOGLE, true
	case user.ProviderDev:
		return v1.LoginProvider_LOGIN_PROVIDER_DEV, true
	default:
		return v1.LoginProvider_LOGIN_PROVIDER_UNSPECIFIED, false
	}
}

func fromProtoLoginProvider(p v1.LoginProvider) (user.Provider, bool) {
	switch p {
	case v1.LoginProvider_LOGIN_PROVIDER_DISCORD:
		return user.ProviderDiscord, true
	case v1.LoginProvider_LOGIN_PROVIDER_LINE:
		return user.ProviderLine, true
	case v1.LoginProvider_LOGIN_PROVIDER_GOOGLE:
		return user.ProviderGoogle, true
	case v1.LoginProvider_LOGIN_PROVIDER_DEV:
		return user.ProviderDev, true
	default:
		return "", false
	}
}

// contactPlatforms pairs the stored platform text with the API enum.
var contactPlatforms = []struct {
	stored string
	proto  v1.ContactPlatform
}{
	{"line", v1.ContactPlatform_CONTACT_PLATFORM_LINE},
	{"discord", v1.ContactPlatform_CONTACT_PLATFORM_DISCORD},
	{"plurk", v1.ContactPlatform_CONTACT_PLATFORM_PLURK},
	{"other", v1.ContactPlatform_CONTACT_PLATFORM_OTHER},
}

func toProtoContactPlatform(stored string) (v1.ContactPlatform, bool) {
	for _, p := range contactPlatforms {
		if p.stored == stored {
			return p.proto, true
		}
	}
	return v1.ContactPlatform_CONTACT_PLATFORM_UNSPECIFIED, false
}

func fromProtoContactPlatform(p v1.ContactPlatform) (string, bool) {
	for _, c := range contactPlatforms {
		if c.proto == p {
			return c.stored, true
		}
	}
	return "", false
}

func (h *UserHandler) GetHomeFeatured(ctx context.Context, _ *connect.Request[v1.GetHomeFeaturedRequest]) (*connect.Response[v1.GetHomeFeaturedResponse], error) {
	if h.home == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("home is not configured"))
	}
	f, err := h.home.GetHomeFeatured(ctx)
	if err != nil {
		return nil, mapError(err)
	}
	out := &v1.GetHomeFeaturedResponse{}
	if f != nil {
		out.GroupBuyId, out.EventId, out.Title = f.GroupBuyID, f.EventID, f.Title
		out.CoverImageUrl = h.images.URL(f.CoverImageKey, "")
		out.CreatorDisplayName = f.CreatorDisplayName
		if f.Deadline != nil {
			out.Deadline = timestamppb.New(*f.Deadline)
		}
		out.ItemCount = safeIntToInt32(f.ItemCount)
		out.TakesProposals = f.TakesProposals
	}
	return connect.NewResponse(out), nil
}

func (h *UserHandler) GetMyTodos(ctx context.Context, _ *connect.Request[v1.GetMyTodosRequest]) (*connect.Response[v1.GetMyTodosResponse], error) {
	if h.home == nil {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("home is not configured"))
	}
	todos, err := h.home.GetMyTodos(ctx)
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*v1.Todo, 0, len(todos))
	for _, t := range todos {
		kind := v1.TodoKind_TODO_KIND_UNSPECIFIED
		switch t.Kind {
		case groupbuy.TodoChoosePickup:
			kind = v1.TodoKind_TODO_KIND_CHOOSE_PICKUP
		case groupbuy.TodoPayDifference:
			kind = v1.TodoKind_TODO_KIND_PAY_DIFFERENCE
		case groupbuy.TodoFillStoreSystem:
			kind = v1.TodoKind_TODO_KIND_FILL_STORE_SYSTEM
		case groupbuy.TodoConfirmPayments:
			kind = v1.TodoKind_TODO_KIND_CONFIRM_PAYMENTS
		case groupbuy.TodoReviewProposals:
			kind = v1.TodoKind_TODO_KIND_REVIEW_PROPOSALS
		}
		out = append(out, &v1.Todo{Kind: kind, GroupBuyId: t.GroupBuyID, EventId: t.EventID, Title: t.Title, Amount: t.Amount, Count: safeIntToInt32(t.Count)})
	}
	return connect.NewResponse(&v1.GetMyTodosResponse{Todos: out}), nil
}

var errNoAccounts = connect.NewError(connect.CodeUnimplemented, errors.New("account deletion is not configured"))

func (h *UserHandler) GetMyDeletionBlockers(ctx context.Context, _ *connect.Request[v1.GetMyDeletionBlockersRequest]) (*connect.Response[v1.GetMyDeletionBlockersResponse], error) {
	if h.accounts == nil {
		return nil, errNoAccounts
	}
	blockers, err := h.accounts.GetMyDeletionBlockers(ctx)
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*v1.DeletionBlocker, 0, len(blockers))
	for _, b := range blockers {
		out = append(out, &v1.DeletionBlocker{
			Kind: v1.DeletionBlockerKind(safeIntToInt32(b.Kind)), GroupBuyId: b.GroupBuyID, EventId: b.EventID, Title: b.Title,
		})
	}
	return connect.NewResponse(&v1.GetMyDeletionBlockersResponse{Blockers: out}), nil
}

func (h *UserHandler) DeleteMe(ctx context.Context, req *connect.Request[v1.DeleteMeRequest]) (*connect.Response[v1.DeleteMeResponse], error) {
	if h.accounts == nil {
		return nil, errNoAccounts
	}
	if err := h.accounts.DeleteMe(ctx, req.Msg.ConfirmDisplayName); err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.DeleteMeResponse{}), nil
}
