package postgres

import (
	"context"
	"slices"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
)

// OrderBasis reads the group buy and its orders; see groupbuy.Repository.
func (r *GroupBuyRepository) OrderBasis(ctx context.Context, groupBuyID string, check func(gb *groupbuy.GroupBuy) error) (*groupbuy.GroupBuy, []groupbuy.OrderBasis, error) {
	var gb *groupbuy.GroupBuy
	var basis []groupbuy.OrderBasis
	err := r.snapshot(ctx, func(tx *gorm.DB) error {
		var err error
		if gb, err = getGroupBuy(tx, groupBuyID); err != nil {
			return err
		}
		if err := check(gb); err != nil {
			return err
		}
		basis, err = orderBasis(tx, groupBuyID)
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	return gb, basis, nil
}

// repriceSQL sets every non-failed item of the group buy to the current price
// its member pays for the spec and the proxy fee of one unit at that price
// (A-10, VP-04, PX-26): the VIP ones for a VIP where there are; items already
// at both are left alone.
const repriceSQL = `
UPDATE order_items oi SET unit_price = CASE WHEN v.user_id IS NOT NULL THEN COALESCE(s.vip_price_final, s.price_final) ELSE s.price_final END,
	unit_fee = CASE WHEN v.user_id IS NOT NULL THEN COALESCE(s.vip_proxy_fee_final, s.proxy_fee_final) ELSE s.proxy_fee_final END
FROM product_specs s, orders o
LEFT JOIN group_buy_vips v ON v.group_buy_id = o.group_buy_id AND v.user_id = o.user_id
WHERE s.id = oi.spec_id AND o.id = oi.order_id AND o.group_buy_id = ?
	AND oi.status <> 'failed'
	AND (oi.unit_price IS DISTINCT FROM CASE WHEN v.user_id IS NOT NULL THEN COALESCE(s.vip_price_final, s.price_final) ELSE s.price_final END
		OR oi.unit_fee IS DISTINCT FROM CASE WHEN v.user_id IS NOT NULL THEN COALESCE(s.vip_proxy_fee_final, s.proxy_fee_final) ELSE s.proxy_fee_final END)
	AND oi.spec_id IN ? AND oi.order_id IN ?`

// RepriceOrders re-prices the group buy's orders; see groupbuy.Repository.
func (r *GroupBuyRepository) RepriceOrders(ctx context.Context, groupBuyID string, check func(gb *groupbuy.GroupBuy) error,
	notices func(gb *groupbuy.GroupBuy, before, after []groupbuy.OrderBasis) []notify.Pending,
) (*groupbuy.GroupBuy, []groupbuy.OrderBasis, []groupbuy.OrderBasis, error) {
	var gb *groupbuy.GroupBuy
	var before, after []groupbuy.OrderBasis
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var locked []string
		if err := tx.Raw(`SELECT id FROM group_buys WHERE id = ? FOR SHARE`, groupBuyID).Scan(&locked).Error; err != nil {
			return err
		}
		if len(locked) == 0 {
			return domainerr.ErrNotFound
		}
		var err error
		if gb, err = getGroupBuy(tx, groupBuyID); err != nil {
			return err
		}
		if err := check(gb); err != nil {
			return err
		}
		// Every spec, then every order, each by ID (algorithms.md rule 1):
		// no price change and no write to these orders' items, adjustments,
		// shares or shipping fees runs until the UPDATE is done, so before
		// and after differ only by the re-pricing.
		var specs, orders []string
		if err := tx.Raw(`SELECT s.id FROM product_specs s JOIN products p ON p.id = s.product_id
			WHERE p.group_buy_id = ? ORDER BY s.id FOR UPDATE OF s`, groupBuyID).Scan(&specs).Error; err != nil {
			return err
		}
		if err := tx.Raw(`SELECT id FROM orders WHERE group_buy_id = ? ORDER BY id FOR UPDATE`, groupBuyID).Scan(&orders).Error; err != nil {
			return err
		}
		// A spec or an order that came after its lock statement is left
		// alone, as if it had come after the re-pricing.
		held := make(map[string]bool, len(orders))
		for _, id := range orders {
			held[id] = true
		}
		unlocked := func(b groupbuy.OrderBasis) bool { return !held[b.OrderID] }
		if before, err = orderBasis(tx, groupBuyID); err != nil {
			return err
		}
		before = slices.DeleteFunc(before, unlocked)
		if len(specs) > 0 && len(orders) > 0 {
			if err := tx.Exec(repriceSQL, groupBuyID, specs, orders).Error; err != nil {
				return err
			}
		}
		if after, err = orderBasis(tx, groupBuyID); err != nil {
			return err
		}
		after = slices.DeleteFunc(after, unlocked)
		return writeNotifications(tx, notices(gb, before, after))
	})
	if err != nil {
		return nil, nil, nil, txError(err)
	}
	return gb, before, after, nil
}

// ProfitBasis reads what a profit summary needs; see groupbuy.Repository.
func (r *GroupBuyRepository) ProfitBasis(ctx context.Context, groupBuyID string, check func(gb *groupbuy.GroupBuy) error) (*groupbuy.GroupBuy, []groupbuy.OrderBasis, []*groupbuy.Cost, error) {
	var gb *groupbuy.GroupBuy
	var basis []groupbuy.OrderBasis
	var costs []*groupbuy.Cost
	err := r.snapshot(ctx, func(tx *gorm.DB) error {
		var err error
		if gb, err = getGroupBuy(tx, groupBuyID); err != nil {
			return err
		}
		if err := check(gb); err != nil {
			return err
		}
		if basis, err = orderBasis(tx, groupBuyID); err != nil {
			return err
		}
		var models []*model.GroupBuyCost
		if err := tx.Where("group_buy_id = ?", groupBuyID).Order("created_at, id").Find(&models).Error; err != nil {
			return err
		}
		for _, m := range models {
			costs = append(costs, m.ToDomain())
		}
		return withConfirmedShares(tx, costs...)
	})
	if err != nil {
		return nil, nil, nil, err
	}
	return gb, basis, costs, nil
}
