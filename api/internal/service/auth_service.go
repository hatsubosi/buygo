package service

import (
	"context"
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

type AuthService struct {
	userRepo user.Repository
}

func NewAuthService(userRepo user.Repository) *AuthService {
	return &AuthService{userRepo: userRepo}
}

func (s *AuthService) GetMe(ctx context.Context, userID string) (*user.User, error) {
	return s.userRepo.GetByID(ctx, userID)
}

func (s *AuthService) ListUsers(ctx context.Context, limit, offset int) ([]*user.User, error) {
	if limit <= 0 {
		limit = 10
	}
	return s.userRepo.List(ctx, limit, offset)
}

func (s *AuthService) UpdateUserRole(ctx context.Context, userID string, role user.UserRole) (*user.User, error) {
	u, err := s.userRepo.GetByID(ctx, userID)
	if err != nil {
		return nil, err
	}

	u.Role = role
	u.UpdatedAt = time.Now()

	if err := s.userRepo.Update(ctx, u); err != nil {
		return nil, err
	}
	return u, nil
}
