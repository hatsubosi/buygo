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
	if err := r.db.WithContext(ctx).First(&m, "id = ? AND deleted_at IS NULL", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, user.ErrNotFound
		}
		return nil, err
	}
	return m.ToDomain(), nil
}

func (r *UserRepository) GetByEmail(ctx context.Context, email string) (*user.User, error) {
	var m model.User
	if err := r.db.WithContext(ctx).First(&m, "email = ? AND deleted_at IS NULL", email).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, user.ErrNotFound
		}
		return nil, err
	}
	return m.ToDomain(), nil
}

// Update writes what the user edits on the profile page: the display name and
// the default contact, nothing else (NT-03); user.ErrNotFound if there is no
// such user. Every other column has its own statement, so a save made from an
// older read cannot undo a switch, a confirmation, a role or a suspension.
// The condition holds under concurrency: u may have been read before the user
// deleted themselves, and must not bring their data back (AU-19).
func (r *UserRepository) Update(ctx context.Context, u *user.User) error {
	res := r.db.WithContext(ctx).Model(&model.User{}).Where("id = ? AND deleted_at IS NULL", u.ID).
		Select("display_name", "default_contact_platform", "default_contact_handle").
		Updates(model.FromDomainUser(u))
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return user.ErrNotFound
	}
	return nil
}

func (r *UserRepository) Suspend(ctx context.Context, id string, at time.Time) error {
	return r.setSuspendedAt(ctx, id, &at)
}

func (r *UserRepository) Unsuspend(ctx context.Context, id string) error {
	return r.setSuspendedAt(ctx, id, nil)
}

func (r *UserRepository) setSuspendedAt(ctx context.Context, id string, at *time.Time) error {
	res := r.db.WithContext(ctx).Model(&model.User{}).Where("id = ? AND deleted_at IS NULL", id).Update("suspended_at", at)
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
	res := r.db.WithContext(ctx).Model(&model.User{}).Where("id = ? AND deleted_at IS NULL", id).Update("role", string(role))
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return user.ErrNotFound
	}
	return nil
}
