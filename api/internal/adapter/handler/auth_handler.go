package handler

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/gen/buygo/v1/buygov1connect"
	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
)

type AuthHandler struct {
	authService *service.AuthService
}

func NewAuthHandler(authService *service.AuthService) *AuthHandler {
	return &AuthHandler{authService: authService}
}

// Ensure implementation
var _ buygov1connect.AuthServiceHandler = (*AuthHandler)(nil)

func (h *AuthHandler) GetMe(ctx context.Context, req *connect.Request[v1.GetMeRequest]) (*connect.Response[v1.GetMeResponse], error) {
	id, ok := auth.FromContext(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("unauthenticated"))
	}
	userID := id.UserID

	u, err := h.authService.GetMe(ctx, userID)
	if err != nil {
		if errors.Is(err, user.ErrNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, err)
		}
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	return connect.NewResponse(&v1.GetMeResponse{
		User: toProtoUser(u),
	}), nil
}

func (h *AuthHandler) ListUsers(ctx context.Context, req *connect.Request[v1.ListUsersRequest]) (*connect.Response[v1.ListUsersResponse], error) {
	id, ok := auth.FromContext(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("unauthenticated"))
	}
	if id.Role != user.RoleSysAdmin {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("admin access required"))
	}

	limit := int(req.Msg.PageSize)
	limit = normalizePageSize(limit)

	offset, err := decodePageToken(req.Msg.PageToken)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid page_token"))
	}

	users, err := h.authService.ListUsers(ctx, limit+1, offset)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	nextPageToken := ""
	if len(users) > limit {
		users = users[:limit]
		nextPageToken = encodePageToken(offset + limit)
	}

	var protoUsers []*v1.User
	for _, u := range users {
		protoUsers = append(protoUsers, toProtoUser(u))
	}

	return connect.NewResponse(&v1.ListUsersResponse{
		Users:         protoUsers,
		NextPageToken: nextPageToken,
	}), nil
}

func (h *AuthHandler) UpdateUserRole(ctx context.Context, req *connect.Request[v1.UpdateUserRoleRequest]) (*connect.Response[v1.UpdateUserRoleResponse], error) {
	id, ok := auth.FromContext(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("unauthenticated"))
	}
	if id.Role != user.RoleSysAdmin {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("admin access required"))
	}

	targetUserID := req.Msg.UserId
	newRole, ok := fromProtoUserRole(req.Msg.Role)
	if !ok {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid role"))
	}
	if err := checkID(targetUserID); err != nil {
		return nil, err
	}

	u, err := h.authService.UpdateUserRole(ctx, targetUserID, newRole)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	return connect.NewResponse(&v1.UpdateUserRoleResponse{
		User: toProtoUser(u),
	}), nil
}
