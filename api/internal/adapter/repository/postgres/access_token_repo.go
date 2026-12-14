package postgres

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

type AccessTokenRepository struct {
	db *gorm.DB
}

func NewAccessTokenRepository(db *gorm.DB) *AccessTokenRepository {
	return &AccessTokenRepository{db: db}
}

var _ user.AccessTokenRepository = (*AccessTokenRepository)(nil)

// Create stores the token as given: the caller supplies ID and CreatedAt.
func (r *AccessTokenRepository) Create(ctx context.Context, t *user.AccessToken) error {
	return createForLiveUser(ctx, r.db, t.UserID, model.FromDomainAccessToken(t))
}

func (r *AccessTokenRepository) GetByTokenHash(ctx context.Context, hash []byte) (*user.AccessToken, error) {
	var m model.AccessToken
	err := r.db.WithContext(ctx).First(&m, "token_hash = ?", hash).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, domainerr.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return m.ToDomain(), nil
}

func (r *AccessTokenRepository) TouchLastUsed(ctx context.Context, id string, at time.Time) error {
	res := r.db.WithContext(ctx).Model(&model.AccessToken{}).Where("id = ?", id).Update("last_used_at", at)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return domainerr.ErrNotFound
	}
	return nil
}

func (r *AccessTokenRepository) Revoke(ctx context.Context, userID, id string, at time.Time) error {
	res := r.db.WithContext(ctx).Model(&model.AccessToken{}).Where("id = ? AND user_id = ?", id, userID).
		Update("revoked_at", gorm.Expr("COALESCE(revoked_at, ?)", at))
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return domainerr.ErrNotFound
	}
	return nil
}

func (r *AccessTokenRepository) ListByUser(ctx context.Context, userID string, limit, offset int) ([]*user.AccessToken, int, error) {
	var ms []model.AccessToken
	var total int64
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.AccessToken{}).Where("user_id = ?", userID).Count(&total).Error; err != nil {
			return err
		}
		return tx.Where("user_id = ?", userID).Order("created_at DESC, id").Limit(limit).Offset(offset).Find(&ms).Error
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, 0, err
	}
	res := make([]*user.AccessToken, 0, len(ms))
	for i := range ms {
		res = append(res, ms[i].ToDomain())
	}
	return res, int(total), nil
}
