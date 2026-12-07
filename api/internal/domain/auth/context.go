package auth

import (
	"context"

	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

type contextKey string

const (
	userKey contextKey = "user_id"
	roleKey contextKey = "user_role"
)

func NewContext(ctx context.Context, userID string, role user.Role) context.Context {
	ctx = context.WithValue(ctx, userKey, userID)
	ctx = context.WithValue(ctx, roleKey, role)
	return ctx
}

func FromContext(ctx context.Context) (string, user.Role, bool) {
	id, ok1 := ctx.Value(userKey).(string)
	role, ok2 := ctx.Value(roleKey).(user.Role)
	return id, role, ok1 && ok2
}
