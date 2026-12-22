package postgres

import (
	"context"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"time"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

// inviteRetention is how long an expired invite is kept before
// PurgeExpiredInvites deletes it (A-13).
const inviteRetention = 30 * 24 * time.Hour

// CreateInvite locks the group buy row, lets check decide, and stores the
// invite.
func (r *GroupBuyRepository) CreateInvite(ctx context.Context, in groupbuy.NewManagerInvite, check func(current *groupbuy.GroupBuy) error) (*groupbuy.ManagerInvite, error) {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		current, err := lockGroupBuy(tx, in.GroupBuyID)
		if err != nil {
			return err
		}
		if err := check(current); err != nil {
			return err
		}
		return insertInvite(tx, groupBuyKind, in.ID, in.GroupBuyID, in.TokenHash, in.CreatedBy, in.ExpiresAt, in.CreatedAt)
	})
	if err != nil {
		return nil, txError(err)
	}
	return &groupbuy.ManagerInvite{ID: in.ID, ExpiresAt: in.ExpiresAt, CreatedAt: in.CreatedAt}, nil
}

// RevokeInvite sets revoked_at on a group buy invite.
func (r *GroupBuyRepository) RevokeInvite(ctx context.Context, inviteID string, now time.Time, check func(current *groupbuy.GroupBuy) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return revokeInvite(tx, groupBuyKind, inviteID, now, func(ownerID string) error {
			current, err := getGroupBuy(tx, ownerID)
			if err != nil {
				return err
			}
			return check(current)
		})
	})
}

// RemoveManager removes one manager of the group buy.
func (r *GroupBuyRepository) RemoveManager(ctx context.Context, groupBuyID, userID string, now time.Time, check func(current *groupbuy.GroupBuy) error) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		current, err := lockGroupBuy(tx, groupBuyID)
		if err != nil {
			return err
		}
		if err := check(current); err != nil {
			return err
		}
		return deleteManager(tx, groupBuyKind, groupBuyID, userID, now)
	})
	return txError(err)
}

// AddManagersFromFavorites is A-1d. The favourite rows are read FOR SHARE so
// a concurrent RemoveFavoriteManager waits instead of slipping in between the
// check and the insert.
func (r *GroupBuyRepository) AddManagersFromFavorites(ctx context.Context, groupBuyID, ownerID string, userIDs []string, check func(current *groupbuy.GroupBuy) error, notices ...notify.Pending) (*groupbuy.GroupBuy, error) {
	var result *groupbuy.GroupBuy
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		current, err := lockGroupBuy(tx, groupBuyID)
		if err != nil {
			return err
		}
		if err := check(current); err != nil {
			return err
		}
		added, err := insertFavoritesAsManagers(tx, groupBuyKind, groupBuyID, current.CreatorID, ownerID, userIDs)
		if err != nil {
			return err
		}
		if result, err = getGroupBuy(tx, groupBuyID); err != nil {
			return err
		}
		// The outbox is the last lock layer.
		return writeNotifications(tx, noticesFor(notices, added))
	})
	if err != nil {
		return nil, txError(err)
	}
	return result, nil
}

// PurgeExpiredInvites deletes the invites that expired 30 days ago or more.
func (r *GroupBuyRepository) PurgeExpiredInvites(ctx context.Context, now time.Time) (int64, error) {
	res := r.db.WithContext(ctx).Exec(`DELETE FROM manager_invites WHERE expires_at <= ?`, now.Add(-inviteRetention))
	return res.RowsAffected, res.Error
}
