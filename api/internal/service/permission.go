package service

import (
	"context"

	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// Permission Helpers

func checkLogin(ctx context.Context) (string, user.Role, error) {
	userID, role, ok := auth.FromContext(ctx)
	if !ok {
		return "", "", ErrUnauthorized
	}
	return userID, role, nil
}

func requireRole(ctx context.Context, allowed ...user.Role) (string, user.Role, error) {
	userID, role, ok := auth.FromContext(ctx)
	if !ok {
		return "", "", ErrUnauthorized
	}

	for _, r := range allowed {
		if role == r || role == user.RoleSysAdmin {
			return userID, role, nil
		}
	}

	return "", "", ErrPermissionDenied
}

type ManagerChecker interface {
	IsManager(userID string) bool
}

func canManage(role user.Role, userID string, entity ManagerChecker) bool {
	if role == user.RoleSysAdmin {
		return true
	}
	return entity.IsManager(userID)
}

func isSysAdmin(role user.Role) bool {
	return role == user.RoleSysAdmin
}
