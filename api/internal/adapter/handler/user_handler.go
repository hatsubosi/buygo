package handler

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/gen/buygo/v1/buygov1connect"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// UserHandler serves UserService.
type UserHandler struct {
	svc *service.UserService
}

func NewUserHandler(svc *service.UserService) *UserHandler {
	return &UserHandler{svc: svc}
}

var _ buygov1connect.UserServiceHandler = (*UserHandler)(nil)

func (h *UserHandler) GetMe(ctx context.Context, _ *connect.Request[v1.GetMeRequest]) (*connect.Response[v1.GetMeResponse], error) {
	me, err := h.svc.GetMe(ctx)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.GetMeResponse{Me: toProtoMe(me)}), nil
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
	return connect.NewResponse(&v1.UpdateMeResponse{Me: toProtoMe(me)}), nil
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
	return connect.NewResponse(&v1.UnlinkIdentityResponse{Me: toProtoMe(me)}), nil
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

func (h *UserHandler) ListAccessTokens(ctx context.Context, _ *connect.Request[v1.ListAccessTokensRequest]) (*connect.Response[v1.ListAccessTokensResponse], error) {
	tokens, err := h.svc.ListAccessTokens(ctx)
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*v1.AccessToken, 0, len(tokens))
	for _, t := range tokens {
		out = append(out, toProtoAccessToken(t))
	}
	return connect.NewResponse(&v1.ListAccessTokensResponse{Tokens: out}), nil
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
