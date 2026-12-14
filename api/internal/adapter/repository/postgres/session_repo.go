package postgres

import (
	"context"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

type SessionRepository struct {
	db *gorm.DB
}

func NewSessionRepository(db *gorm.DB) *SessionRepository {
	return &SessionRepository{db: db}
}

var _ user.SessionRepository = (*SessionRepository)(nil)

// Create stores the session as given: the caller supplies ID and all three
// timestamps (the table has no defaults for them).
func (r *SessionRepository) Create(ctx context.Context, s *user.Session) error {
	return createForLiveUser(ctx, r.db, s.UserID, model.FromDomainSession(s))
}

func (r *SessionRepository) GetByTokenHash(ctx context.Context, hash []byte) (*user.Session, error) {
	var m model.Session
	err := r.db.WithContext(ctx).First(&m, "token_hash = ?", hash).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, domainerr.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return m.ToDomain(), nil
}

func (r *SessionRepository) Touch(ctx context.Context, id string, lastSeenAt, expiresAt time.Time) error {
	res := r.db.WithContext(ctx).Model(&model.Session{}).Where("id = ?", id).
		Updates(map[string]any{"last_seen_at": lastSeenAt, "expires_at": expiresAt})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return domainerr.ErrNotFound
	}
	return nil
}

func (r *SessionRepository) Delete(ctx context.Context, id string) error {
	return r.db.WithContext(ctx).Where("id = ?", id).Delete(&model.Session{}).Error
}

func (r *SessionRepository) DeleteByTokenHash(ctx context.Context, hash []byte) error {
	return r.db.WithContext(ctx).Where("token_hash = ?", hash).Delete(&model.Session{}).Error
}

func (r *SessionRepository) DeleteByUser(ctx context.Context, userID string) error {
	return r.db.WithContext(ctx).Where("user_id = ?", userID).Delete(&model.Session{}).Error
}

func (r *SessionRepository) PurgeExpired(ctx context.Context, now time.Time) (int64, error) {
	res := r.db.WithContext(ctx).Where("expires_at <= ?", now).Delete(&model.Session{})
	return res.RowsAffected, res.Error
}
