package postgres

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

type UserRepository struct {
	db *gorm.DB
}

func NewUserRepository(db *gorm.DB) *UserRepository {
	return &UserRepository{db: db}
}

func (r *UserRepository) Create(ctx context.Context, u *user.User) error {
	m := model.FromDomainUser(u)
	return r.db.WithContext(ctx).Create(m).Error
}

func (r *UserRepository) GetByID(ctx context.Context, id string) (*user.User, error) {
	var m model.User
	if err := r.db.WithContext(ctx).First(&m, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, user.ErrNotFound
		}
		return nil, err
	}
	return m.ToDomain(), nil
}

func (r *UserRepository) GetByEmail(ctx context.Context, email string) (*user.User, error) {
	var m model.User
	if err := r.db.WithContext(ctx).First(&m, "email = ?", email).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, user.ErrNotFound
		}
		return nil, err
	}
	return m.ToDomain(), nil
}

func (r *UserRepository) Update(ctx context.Context, u *user.User) error {
	m := model.FromDomainUser(u)
	return r.db.WithContext(ctx).Save(m).Error
}

func (r *UserRepository) List(ctx context.Context, limit, offset int) ([]*user.User, error) {
	var models []*model.User
	if err := r.db.WithContext(ctx).Limit(limit).Offset(offset).Find(&models).Error; err != nil {
		return nil, err
	}
	var res []*user.User
	for _, m := range models {
		res = append(res, m.ToDomain())
	}
	return res, nil
}

func (r *UserRepository) Suspend(ctx context.Context, id string, at time.Time) error {
	return r.setSuspendedAt(ctx, id, &at)
}

func (r *UserRepository) Unsuspend(ctx context.Context, id string) error {
	return r.setSuspendedAt(ctx, id, nil)
}

func (r *UserRepository) setSuspendedAt(ctx context.Context, id string, at *time.Time) error {
	res := r.db.WithContext(ctx).Model(&model.User{}).Where("id = ?", id).Update("suspended_at", at)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return user.ErrNotFound
	}
	return nil
}

// SetRole writes the user's role; user.ErrNotFound if there is no such user.
// It checks nobody: callers decide whether the change is allowed (the admin
// command runs on the host, UserAdminRepository on behalf of a sysadmin).
func (r *UserRepository) SetRole(ctx context.Context, id string, role user.Role) error {
	res := r.db.WithContext(ctx).Model(&model.User{}).Where("id = ?", id).Update("role", string(role))
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return user.ErrNotFound
	}
	return nil
}
