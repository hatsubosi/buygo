package handler

import (
	"context"
	"testing"

	"connectrpc.com/connect"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	domainAuth "github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

func TestAuthHandler_GetMe(t *testing.T) {
	db := pgtest.New(t)
	repo := postgres.NewUserRepository(db)
	_ = repo.Create(context.Background(), &user.User{
		ID:    "user-1",
		Name:  "Test User",
		Email: "user-1@example.test",
		Role:  user.UserRoleUser,
	})
	svc := service.NewAuthService(repo)
	h := NewAuthHandler(svc)

	ctx := domainAuth.NewContext(context.Background(), "user-1", int(user.UserRoleUser))
	resp, err := h.GetMe(ctx, connect.NewRequest(&v1.GetMeRequest{}))
	if err != nil {
		t.Fatalf("GetMe error: %v", err)
	}

	if resp.Msg.User.Name != "Test User" {
		t.Errorf("got name %q, want %q", resp.Msg.User.Name, "Test User")
	}
}
