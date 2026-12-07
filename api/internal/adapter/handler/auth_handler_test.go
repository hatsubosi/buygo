package handler

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

func TestAuthHandler_GetMe(t *testing.T) {
	db := pgtest.New(t)
	repo := postgres.NewUserRepository(db)
	u := &user.User{
		ID:          fixtures.ID("user-1"),
		DisplayName: "Test User",
		Email:       "user-1@example.test",
		Role:        user.RoleUser,
	}
	require.NoError(t, repo.Create(context.Background(), u))
	svc := service.NewAuthService(repo)
	h := NewAuthHandler(svc)

	ctx := fixtures.AuthContext(u)
	resp, err := h.GetMe(ctx, connect.NewRequest(&v1.GetMeRequest{}))
	if err != nil {
		t.Fatalf("GetMe error: %v", err)
	}

	if resp.Msg.User.Name != "Test User" {
		t.Errorf("got name %q, want %q", resp.Msg.User.Name, "Test User")
	}
}
