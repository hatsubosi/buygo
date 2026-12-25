package postgres

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// pgUniqueViolation is the PostgreSQL error code for a UNIQUE conflict.
const pgUniqueViolation = "23505"

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation
}

type IdentityRepository struct {
	db *gorm.DB
}

func NewIdentityRepository(db *gorm.DB) *IdentityRepository {
	return &IdentityRepository{db: db}
}

var _ user.IdentityRepository = (*IdentityRepository)(nil)

// lockLiveUser holds the user's row against a concurrent deletion until the
// transaction ends, so that what it writes about them cannot outlive them
// (AU-19); domainerr.ErrNotFound if there is no such user, or no longer.
func lockLiveUser(tx *gorm.DB, userID string) error {
	var locked []string
	if err := tx.Raw(`SELECT id FROM users WHERE id = ? AND deleted_at IS NULL FOR KEY SHARE`, userID).Scan(&locked).Error; err != nil {
		return err
	}
	if len(locked) == 0 {
		return domainerr.ErrNotFound
	}
	return nil
}

// lockLiveUsers is lockLiveUser for several people, each once, in ID order
// (algorithms.md, lock order): domainerr.ErrNotFound for the first who is
// deleted or does not exist.
func lockLiveUsers(tx *gorm.DB, userIDs []string) error {
	ids := slices.Clone(userIDs)
	slices.Sort(ids)
	for _, id := range slices.Compact(ids) {
		if err := lockLiveUser(tx, id); err != nil {
			return err
		}
	}
	return nil
}

// lockUsersForCreate locks the users a new group buy points at, each once, in
// one pass in ID order (algorithms.md, lock order). A required one who is
// deleted or does not exist is domainerr.ErrNotFound, as lockLiveUser; an
// optional one is skipped. It returns the optional IDs that were locked.
func lockUsersForCreate(tx *gorm.DB, required, optional []string) ([]string, error) {
	ids := slices.Concat(required, optional)
	slices.Sort(ids)
	var locked []string
	for _, id := range slices.Compact(ids) {
		err := lockLiveUser(tx, id)
		if errors.Is(err, domainerr.ErrNotFound) && !slices.Contains(required, id) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if slices.Contains(optional, id) {
			locked = append(locked, id)
		}
	}
	return locked, nil
}

// createForLiveUser inserts row, which belongs to the user;
// domainerr.ErrNotFound as lockLiveUser.
func createForLiveUser(ctx context.Context, db *gorm.DB, userID string, row any) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockLiveUser(tx, userID); err != nil {
			return err
		}
		return tx.Create(row).Error
	})
}

// Create stores the identity as given: the caller supplies ID and CreatedAt.
func (r *IdentityRepository) Create(ctx context.Context, i *user.Identity) error {
	err := createForLiveUser(ctx, r.db, i.UserID, model.FromDomainIdentity(i))
	if isUniqueViolation(err) {
		return user.ErrIdentityExists
	}
	return err
}

func (r *IdentityRepository) GetByProviderSubject(ctx context.Context, provider user.Provider, subject string) (*user.Identity, error) {
	var m model.UserIdentity
	err := r.db.WithContext(ctx).First(&m, "provider = ? AND subject = ?", string(provider), subject).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, domainerr.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return m.ToDomain(), nil
}

func (r *IdentityRepository) ListByUser(ctx context.Context, userID string) ([]*user.Identity, error) {
	var ms []model.UserIdentity
	if err := r.db.WithContext(ctx).Where("user_id = ?", userID).Order("created_at, id").Find(&ms).Error; err != nil {
		return nil, err
	}
	res := make([]*user.Identity, 0, len(ms))
	for i := range ms {
		res = append(res, ms[i].ToDomain())
	}
	return res, nil
}

func (r *IdentityRepository) DeleteUnlessLast(ctx context.Context, userID string, provider user.Provider) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Lock the user row: every unlink of this user waits here, so the
		// count below cannot be stale.
		var locked []string
		if err := tx.Raw(`SELECT id FROM users WHERE id = ? FOR UPDATE`, userID).Scan(&locked).Error; err != nil {
			return err
		}
		if len(locked) == 0 {
			return domainerr.ErrNotFound
		}
		var count int64
		if err := tx.Model(&model.UserIdentity{}).Where("user_id = ?", userID).Count(&count).Error; err != nil {
			return err
		}
		var mine int64
		if err := tx.Model(&model.UserIdentity{}).Where("user_id = ? AND provider = ?", userID, string(provider)).Count(&mine).Error; err != nil {
			return err
		}
		if mine == 0 {
			return domainerr.ErrNotFound
		}
		if count <= 1 {
			return domainerr.ErrLastIdentity
		}
		return tx.Where("user_id = ? AND provider = ?", userID, string(provider)).Delete(&model.UserIdentity{}).Error
	})
}

func (r *IdentityRepository) Delete(ctx context.Context, userID string, provider user.Provider) error {
	res := r.db.WithContext(ctx).Where("user_id = ? AND provider = ?", userID, string(provider)).Delete(&model.UserIdentity{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return domainerr.ErrNotFound
	}
	return nil
}
