package postgres

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// Writes to the VIP list hold the group buy row FOR UPDATE, so no order save
// or re-pricing (FOR SHARE) sees it half changed (VP-11). Two writers take no
// lock on an existing group buy row: creating a group buy (VP-12), which
// writes the list of a row no other transaction can see yet, and deleting
// oneself (A-13c), which can remove a row of a group buy it did not lock, one
// the user was added to at the same moment.

// SetVipRate locks the group buy row, lets change decide, and writes the VIP
// rate, updated_at and the products' prices.
func (r *GroupBuyRepository) SetVipRate(ctx context.Context, id string, change func(current *groupbuy.GroupBuy) (*groupbuy.GroupBuy, error)) (*groupbuy.GroupBuy, error) {
	var updated *groupbuy.GroupBuy
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		current, err := lockGroupBuy(tx, id)
		if err != nil {
			return err
		}
		next, err := change(current)
		if err != nil {
			return err
		}
		if err := tx.Model(&model.GroupBuy{ID: id}).
			Select("vip_exchange_rate", "updated_at").
			// UpdateColumns keeps the service's clock in updated_at.
			UpdateColumns(model.FromDomainGroupBuy(next)).Error; err != nil {
			return err
		}
		if err := writePrices(tx, id, next.Products); err != nil {
			return err
		}
		updated, err = getGroupBuy(tx, id)
		return err
	})
	if err != nil {
		return nil, txError(err)
	}
	return updated, nil
}

// ListVips lists one page of the group buy's VIPs by display name, then user
// ID, with the total, from one snapshot.
func (r *GroupBuyRepository) ListVips(ctx context.Context, groupBuyID string, limit, offset int, check func(gb *groupbuy.GroupBuy) error) ([]*user.User, int, error) {
	var models []*model.User
	var total int64
	err := r.snapshot(ctx, func(tx *gorm.DB) error {
		gb, err := getGroupBuy(tx, groupBuyID)
		if err != nil {
			return err
		}
		if err := check(gb); err != nil {
			return err
		}
		if err := tx.Raw(`SELECT count(*) FROM group_buy_vips WHERE group_buy_id = ?`, groupBuyID).Scan(&total).Error; err != nil {
			return err
		}
		return tx.Raw(`SELECT u.* FROM group_buy_vips v JOIN users u ON u.id = v.user_id
			WHERE v.group_buy_id = ? ORDER BY u.display_name, u.id LIMIT ? OFFSET ?`, groupBuyID, limit, offset).Scan(&models).Error
	})
	if err != nil {
		return nil, 0, err
	}
	out := make([]*user.User, 0, len(models))
	for _, m := range models {
		out = append(out, m.ToDomain())
	}
	return out, int(total), nil
}

// AddVips is in the lock order of algorithms.md: the group buy row FOR
// UPDATE, the users' rows, then the favourite rows.
func (r *GroupBuyRepository) AddVips(ctx context.Context, groupBuyID, listOwnerID string, userIDs []string, now time.Time, check func(current *groupbuy.GroupBuy) error) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		current, err := lockGroupBuy(tx, groupBuyID)
		if err != nil {
			return err
		}
		if err := check(current); err != nil {
			return err
		}
		if err := lockLiveUsers(tx, userIDs); err != nil {
			return err
		}
		if listOwnerID != "" {
			var listed []string
			if err := tx.Raw(`SELECT user_id FROM favorite_vips WHERE owner_id = ? AND user_id IN ? FOR SHARE`, listOwnerID, userIDs).Scan(&listed).Error; err != nil {
				return err
			}
			if len(listed) != len(userIDs) {
				return domainerr.ErrNotFound
			}
		}
		var st struct {
			N      int
			Listed int
		}
		if err := tx.Raw(`SELECT count(*) AS n, count(*) FILTER (WHERE user_id IN @users) AS listed
			FROM group_buy_vips WHERE group_buy_id = @gb`,
			map[string]any{"gb": groupBuyID, "users": userIDs}).Scan(&st).Error; err != nil {
			return err
		}
		if st.Listed < len(userIDs) && st.N+len(userIDs)-st.Listed > groupbuy.MaxVips {
			return fmt.Errorf("%w: VIP 最多 %d 位", domainerr.ErrFailedPrecondition, groupbuy.MaxVips)
		}
		for _, id := range userIDs {
			err := tx.Exec(`INSERT INTO group_buy_vips (group_buy_id, user_id, created_at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`,
				groupBuyID, id, now).Error
			if isForeignKeyViolation(err) {
				return domainerr.ErrNotFound
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
	return txError(err)
}

// RemoveVip takes userID off the VIP list under the group buy row FOR UPDATE.
//
// A deleted user with an order here stays (VP-07, AU-15): their whole-order
// amounts are computed on every read and they cannot be added back. Deletion
// keeps a row only in that case; a deleted user's row without an order cannot
// exist, and would be removed like any other. Deletion locks this group buy
// first, so both are read as they stand.
func (r *GroupBuyRepository) RemoveVip(ctx context.Context, groupBuyID, userID string, check func(current *groupbuy.GroupBuy) error) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		current, err := lockGroupBuy(tx, groupBuyID)
		if err != nil {
			return err
		}
		if err := check(current); err != nil {
			return err
		}
		res := tx.Exec(`DELETE FROM group_buy_vips WHERE group_buy_id = ? AND user_id = ?`, groupBuyID, userID)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return domainerr.ErrNotFound
		}
		var keep bool
		if err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM users u JOIN orders o ON o.user_id = u.id
			WHERE u.id = ? AND u.deleted_at IS NOT NULL AND o.group_buy_id = ?)`, userID, groupBuyID).Scan(&keep).Error; err != nil {
			return err
		}
		if keep {
			// Rolls the DELETE back.
			return fmt.Errorf("%w: 這位使用者已刪除帳號，而且在這個團購有訂單，不能從 VIP 名單移除", domainerr.ErrFailedPrecondition)
		}
		return nil
	})
	return txError(err)
}

func (r *GroupBuyRepository) IsVip(ctx context.Context, groupBuyID, userID string) (bool, error) {
	var exists bool
	err := r.db.WithContext(ctx).Raw(`SELECT EXISTS (SELECT 1 FROM group_buy_vips WHERE group_buy_id = ? AND user_id = ?)`,
		groupBuyID, userID).Scan(&exists).Error
	return exists, err
}
