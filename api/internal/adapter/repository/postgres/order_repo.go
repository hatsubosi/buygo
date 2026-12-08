package postgres

import (
	"context"
	"database/sql"
	"errors"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

// snapshot runs read in one read-only REPEATABLE READ transaction, so every
// statement in it sees the same committed state. It takes no row locks.
func (r *GroupBuyRepository) snapshot(ctx context.Context, read func(tx *gorm.DB) error) error {
	return r.db.WithContext(ctx).Transaction(read, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
}

// GetOrder loads the order with its items (by ordered_at, then id) and its
// payment records (by created_at, then id). domainerr.ErrNotFound if it
// does not exist.
func (r *GroupBuyRepository) GetOrder(ctx context.Context, orderID string) (*groupbuy.Order, error) {
	var o *groupbuy.Order
	err := r.snapshot(ctx, func(tx *gorm.DB) error {
		var err error
		o, err = getOrder(tx, orderID)
		return err
	})
	return o, err
}

// GetOrderForAmounts loads the order as GetOrder does and its group buy as
// GetByID does, from one snapshot, so the amounts never mix two moments.
func (r *GroupBuyRepository) GetOrderForAmounts(ctx context.Context, orderID string) (*groupbuy.Order, *groupbuy.GroupBuy, error) {
	var o *groupbuy.Order
	var gb *groupbuy.GroupBuy
	err := r.snapshot(ctx, func(tx *gorm.DB) error {
		var err error
		if o, err = getOrder(tx, orderID); err != nil {
			return err
		}
		gb, err = getGroupBuy(tx, o.GroupBuyID)
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	return o, gb, nil
}

func getOrder(db *gorm.DB, orderID string) (*groupbuy.Order, error) {
	var m model.Order
	err := db.Preload("Items", func(q *gorm.DB) *gorm.DB { return q.Order("ordered_at, id") }).
		First(&m, "id = ?", orderID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, domainerr.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var payments []*model.Payment
	if err := db.Where("order_id = ?", orderID).Order("created_at, id").Find(&payments).Error; err != nil {
		return nil, err
	}
	o := m.ToDomain()
	for _, p := range payments {
		o.Payments = append(o.Payments, p.ToDomain())
	}
	return o, nil
}

// orderTotalsSQL sums, per order of a group buy, what
// groupbuy.GroupBuy.OrderTotals sums from a loaded order; the two must
// agree (TestAmounts_ListMatchesSingle). The per-item and original sums
// skip failed items; a missing unit price adds 0. The original price of an
// item is its spec's own, else its product's (A-2, PR-13).
const orderTotalsSQL = `
SELECT o.id AS order_id,
	o.shipping_fee,
	COALESCE((SELECT sum(COALESCE(oi.unit_price, 0) * oi.quantity)
		FROM order_items oi
		WHERE oi.order_id = o.id AND oi.status <> 'failed'), 0)::bigint AS items_at_unit_price,
	COALESCE((SELECT sum(COALESCE(s.price_original, p.price_original) * oi.quantity)
		FROM order_items oi
		JOIN product_specs s ON s.id = oi.spec_id
		JOIN products p ON p.id = s.product_id
		WHERE oi.order_id = o.id AND oi.status <> 'failed'), 0) AS items_at_original,
	COALESCE((SELECT sum(amount) FROM payments WHERE order_id = o.id AND status = 'confirmed'), 0)::bigint AS confirmed,
	COALESCE((SELECT sum(amount) FROM payments WHERE order_id = o.id AND status = 'pending'), 0)::bigint AS pending
FROM orders o
WHERE o.group_buy_id = ?`

// ListOrderTotals reads the group buy's pricing and sums every order of it
// in one aggregate query, keyed by order ID, from one snapshot. Cost shares
// and adjustments are 0 until their tables exist (stage 4). A group buy
// without orders gives an empty map; domainerr.ErrNotFound if the group
// buy does not exist.
func (r *GroupBuyRepository) ListOrderTotals(ctx context.Context, groupBuyID string) (groupbuy.Pricing, map[string]groupbuy.OrderTotals, error) {
	var rows []struct {
		OrderID          string
		ShippingFee      int64
		ItemsAtUnitPrice int64
		ItemsAtOriginal  decimal.Decimal
		Confirmed        int64
		Pending          int64
	}
	var gb model.GroupBuy
	err := r.snapshot(ctx, func(tx *gorm.DB) error {
		if err := tx.First(&gb, "id = ?", groupBuyID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return domainerr.ErrNotFound
			}
			return err
		}
		return tx.Raw(orderTotalsSQL, groupBuyID).Scan(&rows).Error
	})
	if err != nil {
		return groupbuy.Pricing{}, nil, err
	}
	out := make(map[string]groupbuy.OrderTotals, len(rows))
	for _, row := range rows {
		out[row.OrderID] = groupbuy.OrderTotals{
			ItemsAtUnitPrice: row.ItemsAtUnitPrice,
			ItemsAtOriginal:  row.ItemsAtOriginal,
			ShippingFee:      row.ShippingFee,
			Confirmed:        row.Confirmed,
			Pending:          row.Pending,
		}
	}
	return gb.ToDomain().Pricing(), out, nil
}
