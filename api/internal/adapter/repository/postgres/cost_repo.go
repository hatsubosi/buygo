package postgres

import (
	"context"
	"slices"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// ListCosts lists a group buy's costs; see groupbuy.Repository.
func (r *GroupBuyRepository) ListCosts(ctx context.Context, groupBuyID string, limit, offset int, check func(gb *groupbuy.GroupBuy) error) (*groupbuy.GroupBuy, []*groupbuy.Cost, int, error) {
	var gb *groupbuy.GroupBuy
	var costs []*groupbuy.Cost
	var total int64
	err := r.snapshot(ctx, func(tx *gorm.DB) error {
		var err error
		if gb, err = getGroupBuy(tx, groupBuyID); err != nil {
			return err
		}
		if err := check(gb); err != nil {
			return err
		}
		var models []*model.GroupBuyCost
		if err := tx.Model(&model.GroupBuyCost{}).Where("group_buy_id = ?", groupBuyID).Count(&total).Error; err != nil {
			return err
		}
		if err := tx.Where("group_buy_id = ?", groupBuyID).Order("created_at, id").
			Limit(limit).Offset(offset).Find(&models).Error; err != nil {
			return err
		}
		for _, m := range models {
			costs = append(costs, m.ToDomain())
		}
		return withConfirmedShares(tx, costs...)
	})
	if err != nil {
		return nil, nil, 0, err
	}
	return gb, costs, int(total), nil
}

// withConfirmedShares loads the cost_shares rows of the costs, each with
// its order's member, by member name then order ID (A-9).
func withConfirmedShares(tx *gorm.DB, costs ...*groupbuy.Cost) error {
	if len(costs) == 0 {
		return nil
	}
	ids := make([]string, len(costs))
	byID := make(map[string]*groupbuy.Cost, len(costs))
	for i, c := range costs {
		ids[i] = c.ID
		byID[c.ID] = c
		c.ConfirmedShares = nil
	}
	var rows []struct {
		CostID  string
		OrderID string
		UserID  string
		Amount  int64
	}
	if err := tx.Raw(`SELECT cs.cost_id, cs.order_id, o.user_id, cs.amount
		FROM cost_shares cs
		JOIN orders o ON o.id = cs.order_id
		WHERE cs.cost_id IN ?`, ids).Scan(&rows).Error; err != nil {
		return err
	}
	userIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		userIDs = append(userIDs, row.UserID)
	}
	users, err := usersByID(tx, userIDs)
	if err != nil {
		return err
	}
	for _, row := range rows {
		c := byID[row.CostID]
		c.ConfirmedShares = append(c.ConfirmedShares, &groupbuy.CostShare{
			CostID: row.CostID, OrderID: row.OrderID, User: users[row.UserID], Amount: row.Amount})
	}
	// Sorted in Go, not by the database's collation, so that a preview
	// lists in the same order.
	for _, c := range costs {
		groupbuy.SortShares(c.ConfirmedShares)
	}
	return nil
}

// usersByID loads the users with these IDs, keyed by ID.
func usersByID(tx *gorm.DB, ids []string) (map[string]*user.User, error) {
	out := make(map[string]*user.User, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	var models []*model.User
	if err := tx.Where("id IN ?", ids).Find(&models).Error; err != nil {
		return nil, err
	}
	for _, m := range models {
		out[m.ID] = m.ToDomain()
	}
	return out, nil
}

// orderBasis reads every order of the group buy as a cost split sees it:
// the sums from one statement, then the members' names.
func orderBasis(tx *gorm.DB, groupBuyID string) ([]groupbuy.OrderBasis, error) {
	rows, err := queryOrderTotals(tx, groupBuyID)
	if err != nil {
		return nil, err
	}
	userIDs := make([]string, len(rows))
	for i, row := range rows {
		userIDs[i] = row.UserID
	}
	users, err := usersByID(tx, userIDs)
	if err != nil {
		return nil, err
	}
	basis := make([]groupbuy.OrderBasis, len(rows))
	for i, row := range rows {
		basis[i] = groupbuy.OrderBasis{OrderID: row.OrderID, User: users[row.UserID], Totals: row.totals()}
	}
	return basis, nil
}

// getCost reads a cost row; domainerr.ErrNotFound if there is none. With
// lock it is read FOR UPDATE.
func getCost(tx *gorm.DB, costID string, lock bool) (*groupbuy.Cost, error) {
	q := tx.Where("id = ?", costID)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var models []*model.GroupBuyCost
	if err := q.Limit(1).Find(&models).Error; err != nil {
		return nil, err
	}
	if len(models) == 0 {
		return nil, domainerr.ErrNotFound
	}
	return models[0].ToDomain(), nil
}

// costGroupBuy finds the group buy of costID and, with share, locks its
// row FOR SHARE; domainerr.ErrNotFound if either is gone.
func costGroupBuy(tx *gorm.DB, costID string, share bool) (*groupbuy.GroupBuy, error) {
	var gbIDs []string
	if err := tx.Raw(`SELECT group_buy_id FROM group_buy_costs WHERE id = ?`, costID).Scan(&gbIDs).Error; err != nil {
		return nil, err
	}
	if len(gbIDs) == 0 {
		return nil, domainerr.ErrNotFound
	}
	if share {
		var locked []string
		if err := tx.Raw(`SELECT id FROM group_buys WHERE id = ? FOR SHARE`, gbIDs[0]).Scan(&locked).Error; err != nil {
			return nil, err
		}
		if len(locked) == 0 {
			return nil, domainerr.ErrNotFound
		}
	}
	return getGroupBuy(tx, gbIDs[0])
}

// lockCost runs the head of every cost write (A-9): the group buy row FOR
// SHARE, then the cost row FOR UPDATE.
func lockCost(tx *gorm.DB, costID string) (*groupbuy.GroupBuy, *groupbuy.Cost, error) {
	gb, err := costGroupBuy(tx, costID, true)
	if err != nil {
		return nil, nil, err
	}
	c, err := getCost(tx, costID, true)
	if err != nil {
		return nil, nil, err // deleted while waiting
	}
	return gb, c, nil
}

// CostShareBasis reads what a split preview needs; see groupbuy.Repository.
func (r *GroupBuyRepository) CostShareBasis(ctx context.Context, costID string, check func(gb *groupbuy.GroupBuy, c *groupbuy.Cost) error) (*groupbuy.GroupBuy, *groupbuy.Cost, []groupbuy.OrderBasis, error) {
	var gb *groupbuy.GroupBuy
	var c *groupbuy.Cost
	var basis []groupbuy.OrderBasis
	err := r.snapshot(ctx, func(tx *gorm.DB) error {
		var err error
		if gb, err = costGroupBuy(tx, costID, false); err != nil {
			return err
		}
		if c, err = getCost(tx, costID, false); err != nil {
			return err
		}
		if err := check(gb, c); err != nil {
			return err
		}
		basis, err = orderBasis(tx, gb.ID)
		return err
	})
	if err != nil {
		return nil, nil, nil, err
	}
	return gb, c, basis, nil
}

// CreateCost adds a cost; see groupbuy.Repository.
func (r *GroupBuyRepository) CreateCost(ctx context.Context, groupBuyID string, build func(gb *groupbuy.GroupBuy) (*groupbuy.Cost, error)) (*groupbuy.Cost, error) {
	var stored *groupbuy.Cost
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var locked []string
		if err := tx.Raw(`SELECT id FROM group_buys WHERE id = ? FOR SHARE`, groupBuyID).Scan(&locked).Error; err != nil {
			return err
		}
		if len(locked) == 0 {
			return domainerr.ErrNotFound
		}
		gb, err := getGroupBuy(tx, groupBuyID)
		if err != nil {
			return err
		}
		c, err := build(gb)
		if err != nil {
			return err
		}
		if err := tx.Create(model.FromDomainCost(c)).Error; err != nil {
			return err
		}
		stored, err = getCost(tx, c.ID, false)
		return err
	})
	if err != nil {
		return nil, txError(err)
	}
	return stored, nil
}

// WriteCost edits or deletes a cost; see groupbuy.Repository.
func (r *GroupBuyRepository) WriteCost(ctx context.Context, costID string, change func(gb *groupbuy.GroupBuy, c *groupbuy.Cost) (*groupbuy.Cost, error)) (*groupbuy.Cost, *groupbuy.GroupBuy, error) {
	var stored *groupbuy.Cost
	var gb *groupbuy.GroupBuy
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var c *groupbuy.Cost
		var err error
		if gb, c, err = lockCost(tx, costID); err != nil {
			return err
		}
		edited, err := change(gb, c)
		if err != nil {
			return err
		}
		var res *gorm.DB
		if edited == nil {
			res = tx.Exec(`DELETE FROM group_buy_costs WHERE id = ? AND share_confirmed_at IS NULL`, costID)
			if res.Error == nil && res.RowsAffected != 1 {
				return conflict()
			}
			return res.Error
		}
		res = tx.Model(&model.GroupBuyCost{ID: costID}).Where("share_confirmed_at IS NULL").
			Select("kind", "name", "amount", "currency", "shared", "split_method", "updated_at").
			Updates(model.FromDomainCost(edited))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict()
		}
		stored, err = getCost(tx, costID, false)
		return err
	})
	if err != nil {
		return nil, nil, txError(err)
	}
	return stored, gb, nil
}

// ConfirmCostShare freezes a cost's shares; see groupbuy.Repository.
func (r *GroupBuyRepository) ConfirmCostShare(ctx context.Context, costID string, now time.Time,
	check func(gb *groupbuy.GroupBuy, c *groupbuy.Cost) error,
	split func(gb *groupbuy.GroupBuy, c *groupbuy.Cost, basis []groupbuy.OrderBasis) ([]*groupbuy.CostShare, []notify.Pending, error),
) (*groupbuy.Cost, *groupbuy.GroupBuy, error) {
	var stored *groupbuy.Cost
	var gb *groupbuy.GroupBuy
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var c *groupbuy.Cost
		var err error
		if gb, c, err = lockCost(tx, costID); err != nil {
			return err
		}
		if err := check(gb, c); err != nil {
			return err
		}
		// Every order of the group buy, by ID: a cancellation waiting on
		// one of them then sees the confirmed share (A-3c, A-9).
		var orderIDs []string
		if err := tx.Raw(`SELECT id FROM orders WHERE group_buy_id = ? ORDER BY id FOR UPDATE`, gb.ID).Scan(&orderIDs).Error; err != nil {
			return err
		}
		// Read again under the order locks: a settlement needs its owner's
		// order, so which bundles are still unsettled holds from here on.
		if gb, err = getGroupBuy(tx, gb.ID); err != nil {
			return err
		}
		basis, err := orderBasis(tx, gb.ID)
		if err != nil {
			return err
		}
		// An order committed after the lock statement is not locked: it
		// takes no part, as if it had come after the confirmation.
		locked := make(map[string]bool, len(orderIDs))
		for _, id := range orderIDs {
			locked[id] = true
		}
		var dropped []string
		basis = slices.DeleteFunc(basis, func(b groupbuy.OrderBasis) bool {
			if !locked[b.OrderID] {
				dropped = append(dropped, b.OrderID)
			}
			return !locked[b.OrderID]
		})
		// Unless it holds pieces of a bundle, which may have come to it from
		// an order that is locked: its share would be lost.
		if len(dropped) > 0 {
			var pieces bool
			if err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM order_items
				WHERE order_id IN ? AND bundle_id IS NOT NULL AND status <> 'failed')`, dropped).Scan(&pieces).Error; err != nil {
				return err
			}
			if pieces {
				return conflict()
			}
		}
		shares, notices, err := split(gb, c, basis)
		if err != nil {
			return err
		}
		for _, s := range shares {
			if err := tx.Create(&model.CostShare{CostID: c.ID, OrderID: s.OrderID, Amount: s.Amount}).Error; err != nil {
				return err
			}
		}
		res := tx.Exec(`UPDATE group_buy_costs SET share_confirmed_at = ?, updated_at = ? WHERE id = ? AND shared AND share_confirmed_at IS NULL`, now, now, c.ID)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict()
		}
		if stored, err = getCost(tx, c.ID, false); err != nil {
			return err
		}
		if err := withConfirmedShares(tx, stored); err != nil {
			return err
		}
		return writeNotifications(tx, notices)
	})
	if err != nil {
		return nil, nil, txError(err)
	}
	return stored, gb, nil
}

// UnconfirmCostShare drops a cost's frozen shares; see groupbuy.Repository.
func (r *GroupBuyRepository) UnconfirmCostShare(ctx context.Context, costID string, now time.Time, check func(gb *groupbuy.GroupBuy, c *groupbuy.Cost) error) (*groupbuy.Cost, *groupbuy.GroupBuy, error) {
	var stored *groupbuy.Cost
	var gb *groupbuy.GroupBuy
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var c *groupbuy.Cost
		var err error
		if gb, c, err = lockCost(tx, costID); err != nil {
			return err
		}
		if err := check(gb, c); err != nil {
			return err
		}
		if err := tx.Exec(`DELETE FROM cost_shares WHERE cost_id = ?`, costID).Error; err != nil {
			return err
		}
		res := tx.Exec(`UPDATE group_buy_costs SET share_confirmed_at = NULL, updated_at = ? WHERE id = ? AND share_confirmed_at IS NOT NULL`, now, costID)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict()
		}
		stored, err = getCost(tx, costID, false)
		return err
	})
	if err != nil {
		return nil, nil, txError(err)
	}
	return stored, gb, nil
}
