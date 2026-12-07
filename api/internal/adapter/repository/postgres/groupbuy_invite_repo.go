package postgres

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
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
		return tx.Exec(`INSERT INTO manager_invites (id, token_hash, group_buy_id, created_by, expires_at, created_at)
			VALUES (?, ?, ?, ?, ?, ?)`, in.ID, in.TokenHash, in.GroupBuyID, in.CreatedBy, in.ExpiresAt, in.CreatedAt).Error
	})
	if err != nil {
		return nil, err
	}
	return &groupbuy.ManagerInvite{ID: in.ID, ExpiresAt: in.ExpiresAt, CreatedAt: in.CreatedAt}, nil
}

// RevokeInvite sets revoked_at on a group buy invite.
func (r *GroupBuyRepository) RevokeInvite(ctx context.Context, inviteID string, now time.Time, check func(current *groupbuy.GroupBuy) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Find the group buy first, so the group buy row is locked before the
		// invite row (the order AcceptManagerInvite and Delete use too).
		var owners []string
		if err := tx.Raw(`SELECT group_buy_id FROM manager_invites WHERE id = ? AND group_buy_id IS NOT NULL`, inviteID).Scan(&owners).Error; err != nil {
			return err
		}
		if len(owners) == 0 {
			return domainerr.ErrNotFound
		}
		var locked []string
		if err := tx.Raw(`SELECT id FROM group_buys WHERE id = ? FOR SHARE`, owners[0]).Scan(&locked).Error; err != nil {
			return err
		}
		if len(locked) == 0 {
			return domainerr.ErrNotFound
		}
		var rows []struct {
			RevokedAt *time.Time
			UsedAt    *time.Time
		}
		if err := tx.Raw(`SELECT revoked_at, used_at FROM manager_invites WHERE id = ? FOR UPDATE`, inviteID).Scan(&rows).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return domainerr.ErrNotFound
		}
		current, err := getGroupBuy(tx, owners[0])
		if err != nil {
			return err
		}
		if err := check(current); err != nil {
			return err
		}
		if rows[0].RevokedAt != nil {
			return nil
		}
		if rows[0].UsedAt != nil {
			return fmt.Errorf("%w: 這個連結已經有人用了，要讓他退出請改為移除管理員", domainerr.ErrFailedPrecondition)
		}
		return tx.Exec(`UPDATE manager_invites SET revoked_at = ? WHERE id = ?`, now, inviteID).Error
	})
}

// RemoveManager removes one manager of the group buy.
func (r *GroupBuyRepository) RemoveManager(ctx context.Context, groupBuyID, userID string, check func(current *groupbuy.GroupBuy) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		current, err := lockGroupBuy(tx, groupBuyID)
		if err != nil {
			return err
		}
		if err := check(current); err != nil {
			return err
		}
		res := tx.Exec(`DELETE FROM group_buy_managers WHERE group_buy_id = ? AND user_id = ?`, groupBuyID, userID)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return domainerr.ErrNotFound
		}
		return nil
	})
}

// AddManagersFromFavorites is A-1d. The favourite rows are read FOR SHARE so
// a concurrent RemoveFavoriteManager waits instead of slipping in between the
// check and the insert.
func (r *GroupBuyRepository) AddManagersFromFavorites(ctx context.Context, groupBuyID, ownerID string, userIDs []string, check func(current *groupbuy.GroupBuy) error) (*groupbuy.GroupBuy, error) {
	var result *groupbuy.GroupBuy
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		current, err := lockGroupBuy(tx, groupBuyID)
		if err != nil {
			return err
		}
		if err := check(current); err != nil {
			return err
		}
		var listed []string
		if err := tx.Raw(`SELECT user_id FROM favorite_managers WHERE owner_id = ? AND user_id IN ? FOR SHARE`, ownerID, userIDs).Scan(&listed).Error; err != nil {
			return err
		}
		if len(listed) != len(userIDs) {
			return domainerr.ErrNotFound
		}
		for _, id := range userIDs {
			if id == current.CreatorID {
				continue
			}
			err := tx.Exec(`INSERT INTO group_buy_managers (group_buy_id, user_id) VALUES (?, ?) ON CONFLICT DO NOTHING`, groupBuyID, id).Error
			if isForeignKeyViolation(err) {
				return domainerr.ErrNotFound
			}
			if err != nil {
				return err
			}
		}
		result, err = getGroupBuy(tx, groupBuyID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// PurgeExpiredInvites deletes the invites that expired 30 days ago or more.
func (r *GroupBuyRepository) PurgeExpiredInvites(ctx context.Context, now time.Time) (int64, error) {
	res := r.db.WithContext(ctx).Exec(`DELETE FROM manager_invites WHERE expires_at <= ?`, now.Add(-inviteRetention))
	return res.RowsAffected, res.Error
}
