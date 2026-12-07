package service

import (
	"context"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// CreateCategory creates a new product category (sys admin only).
func (s *GroupBuyService) CreateCategory(ctx context.Context, name string, specNames []string) (*groupbuy.Category, error) {
	_, _, err := requireRole(ctx, user.RoleSysAdmin)
	if err != nil {
		return nil, err
	}

	c, err := groupbuy.NewCategory(name, specNames)
	if err != nil {
		return nil, err
	}

	if err := s.repo.CreateCategory(ctx, c); err != nil {
		return nil, err
	}
	return c, nil
}

// ListCategories returns all product categories (creator or sys admin).
func (s *GroupBuyService) ListCategories(ctx context.Context) ([]*groupbuy.Category, error) {
	_, _, err := requireRole(ctx, user.RoleOrganizer)
	if err != nil {
		return nil, err
	}
	return s.repo.ListCategories(ctx)
}
