package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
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
	err := withOrderDetails(db).First(&m, "id = ?", orderID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, domainerr.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	orders, err := withPayments(db, []*model.Order{&m})
	if err != nil {
		return nil, err
	}
	return orders[0], nil
}

// withOrderDetails preloads an order's items (by ordered_at, then id) and user.
func withOrderDetails(db *gorm.DB) *gorm.DB {
	return db.Preload("User").Preload("Items", func(q *gorm.DB) *gorm.DB { return q.Order("ordered_at, id") })
}

// withPayments maps the orders to the domain and loads their payment
// records, adjustments and tracking numbers, each by created_at then id, and their confirmed
// cost shares, by the cost's created_at then id. It also marks the orders of
// VIPs (Order.VIP): every loaded order passes through here.
func withPayments(db *gorm.DB, models []*model.Order) ([]*groupbuy.Order, error) {
	out := make([]*groupbuy.Order, 0, len(models))
	if len(models) == 0 {
		return out, nil
	}
	ids := make([]string, len(models))
	byID := make(map[string]*groupbuy.Order, len(models))
	for i, m := range models {
		ids[i] = m.ID
		o := m.ToDomain()
		byID[m.ID] = o
		out = append(out, o)
	}
	// Which of them belong to a VIP of their group buy (VP-03), and whether
	// any of their group buys has an opened bundle, one query for all.
	var flags []struct {
		ID      string
		VIP     bool `gorm:"column:vip"`
		Bundled bool
	}
	if err := db.Raw(`SELECT o.id, v.user_id IS NOT NULL AS vip,
			EXISTS (SELECT 1 FROM products p JOIN bundles b ON b.product_id = p.id WHERE p.group_buy_id = o.group_buy_id) AS bundled
		FROM orders o LEFT JOIN group_buy_vips v ON v.group_buy_id = o.group_buy_id AND v.user_id = o.user_id
		WHERE o.id IN ?`, ids).Scan(&flags).Error; err != nil {
		return nil, err
	}
	bundled := false
	for _, f := range flags {
		byID[f.ID].VIP = f.VIP
		bundled = bundled || f.Bundled
	}
	var payments []*model.Payment
	if err := db.Where("order_id IN ?", ids).Order("created_at, id").Find(&payments).Error; err != nil {
		return nil, err
	}
	for _, p := range payments {
		o := byID[*p.OrderID]
		o.Payments = append(o.Payments, p.ToDomain())
	}
	var adjustments []*model.OrderAdjustment
	if err := db.Where("order_id IN ?", ids).Order("created_at, id").Find(&adjustments).Error; err != nil {
		return nil, err
	}
	for _, a := range adjustments {
		o := byID[a.OrderID]
		o.Adjustments = append(o.Adjustments, a.ToDomain())
	}
	var tracking []*model.TrackingNumber
	if err := db.Where("order_id IN ?", ids).Order("created_at, id").Find(&tracking).Error; err != nil {
		return nil, err
	}
	for _, n := range tracking {
		o := byID[*n.OrderID]
		o.TrackingNumbers = append(o.TrackingNumbers, n.ToDomain())
	}
	var shares []struct {
		OrderID  string
		CostID   string
		CostName string
		Amount   int64
	}
	if err := db.Raw(`SELECT cs.order_id, cs.cost_id, c.name AS cost_name, cs.amount
		FROM cost_shares cs JOIN group_buy_costs c ON c.id = cs.cost_id
		WHERE cs.order_id IN ?
		ORDER BY c.created_at, c.id`, ids).Scan(&shares).Error; err != nil {
		return nil, err
	}
	for _, s := range shares {
		o := byID[s.OrderID]
		o.CostShares = append(o.CostShares, &groupbuy.OrderCostShare{CostID: s.CostID, CostName: s.CostName, Amount: s.Amount})
	}
	if bundled {
		if err := withBundles(db, ids, byID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// orderTotalsSQL sums, per order of a group buy, what
// groupbuy.GroupBuy.OrderTotals sums from a loaded order; the two must
// agree (TestAmounts_ListMatchesSingle). The per-item and original sums
// skip failed items; a missing unit price adds 0. The original price of an
// item is its spec's own, else its product's (A-2, PR-13). The order of a VIP
// takes the VIP price where there is one (VP-03).
const orderTotalsSQL = `
SELECT o.id AS order_id,
	o.user_id,
	o.shipping_fee,
	(v.user_id IS NOT NULL) AS vip,
	COALESCE((SELECT sum(oi.quantity)
		FROM order_items oi
		WHERE oi.order_id = o.id AND oi.status <> 'failed'), 0)::bigint AS quantity,
	COALESCE((SELECT sum(COALESCE(oi.unit_price, 0) * oi.quantity)
		FROM order_items oi
		WHERE oi.order_id = o.id AND oi.status <> 'failed'), 0)::bigint AS items_at_unit_price,
	COALESCE((SELECT sum(CASE WHEN v.user_id IS NOT NULL THEN COALESCE(s.vip_price_final, s.price_final) ELSE s.price_final END * oi.quantity)
		FROM order_items oi
		JOIN product_specs s ON s.id = oi.spec_id
		WHERE oi.order_id = o.id AND oi.status <> 'failed'), 0)::bigint AS items_at_final,
	COALESCE((SELECT sum(COALESCE(s.price_original, p.price_original) * oi.quantity)
		FROM order_items oi
		JOIN product_specs s ON s.id = oi.spec_id
		JOIN products p ON p.id = s.product_id
		WHERE oi.order_id = o.id AND oi.status <> 'failed'), 0) AS items_at_original,
	COALESCE((SELECT sum(oi.unit_fee * oi.quantity)
		FROM order_items oi
		WHERE oi.order_id = o.id AND oi.status <> 'failed'), 0)::bigint AS fees_at_unit,
	COALESCE((SELECT sum(CASE WHEN v.user_id IS NOT NULL THEN COALESCE(s.vip_proxy_fee_final, s.proxy_fee_final) ELSE s.proxy_fee_final END * oi.quantity)
		FROM order_items oi
		JOIN product_specs s ON s.id = oi.spec_id
		WHERE oi.order_id = o.id AND oi.status <> 'failed'), 0)::bigint AS fees_at_final,
	COALESCE((SELECT sum(COALESCE(s.price_original, p.price_original) * oi.quantity)
		FROM order_items oi
		JOIN product_specs s ON s.id = oi.spec_id
		JOIN products p ON p.id = s.product_id
		WHERE oi.order_id = o.id AND oi.status <> 'failed' AND p.proposed_by IS NOT NULL), 0) AS proposed_at_original,
	COALESCE((SELECT sum(oi.quantity)
		FROM order_items oi
		JOIN products p ON p.id = oi.product_id
		WHERE oi.order_id = o.id AND oi.status <> 'failed' AND p.proposed_by IS NOT NULL), 0)::bigint AS proposed_quantity,
	COALESCE((SELECT sum(amount) FROM payments WHERE order_id = o.id AND status = 'confirmed'), 0)::bigint AS confirmed,
	COALESCE((SELECT sum(amount) FROM order_adjustments WHERE order_id = o.id), 0)::bigint AS adjustments,
	COALESCE((SELECT sum(amount) FROM cost_shares WHERE order_id = o.id), 0)::bigint AS cost_shares,
	COALESCE((SELECT sum(amount) FROM payments WHERE order_id = o.id AND status = 'pending'), 0)::bigint AS pending
FROM orders o
LEFT JOIN group_buy_vips v ON v.group_buy_id = o.group_buy_id AND v.user_id = o.user_id
WHERE o.group_buy_id = ?
ORDER BY o.id`

// ListOrderTotals reads the group buy's pricing and sums every order of it
// in one aggregate query, keyed by order ID, from one snapshot. A group buy
// without orders gives an empty map; domainerr.ErrNotFound if the group
// buy does not exist.
func (r *GroupBuyRepository) ListOrderTotals(ctx context.Context, groupBuyID string) (groupbuy.Pricing, map[string]groupbuy.OrderTotals, error) {
	var totals map[string]groupbuy.OrderTotals
	var gb model.GroupBuy
	err := r.snapshot(ctx, func(tx *gorm.DB) error {
		if err := tx.First(&gb, "id = ?", groupBuyID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return domainerr.ErrNotFound
			}
			return err
		}
		var err error
		totals, err = scanOrderTotals(tx, groupBuyID)
		return err
	})
	if err != nil {
		return groupbuy.Pricing{}, nil, err
	}
	return gb.ToDomain().Pricing(), totals, nil
}

// orderTotalsRow is one row of orderTotalsSQL.
type orderTotalsRow struct {
	OrderID            string
	UserID             string
	ShippingFee        int64
	VIP                bool `gorm:"column:vip"`
	Quantity           int
	ItemsAtUnitPrice   int64
	ItemsAtFinal       int64
	ItemsAtOriginal    decimal.Decimal
	FeesAtUnit         int64
	FeesAtFinal        int64
	ProposedQuantity   int64
	ProposedAtOriginal decimal.Decimal
	Adjustments        int64
	CostShares         int64
	Confirmed          int64
	Pending            int64
}

func (row orderTotalsRow) totals() groupbuy.OrderTotals {
	// Left as the zero value when there is nothing proposed, as
	// GroupBuy.OrderTotals leaves it.
	var proposed decimal.Decimal
	if !row.ProposedAtOriginal.IsZero() {
		proposed = row.ProposedAtOriginal
	}
	return groupbuy.OrderTotals{
		ItemsAtUnitPrice:   row.ItemsAtUnitPrice,
		ItemsAtFinal:       row.ItemsAtFinal,
		ItemsAtOriginal:    row.ItemsAtOriginal,
		FeesAtUnit:         row.FeesAtUnit,
		FeesAtFinal:        row.FeesAtFinal,
		ProposedQuantity:   row.ProposedQuantity,
		ProposedAtOriginal: proposed,
		ShippingFee:        row.ShippingFee,
		CostShares:         row.CostShares,
		Adjustments:        row.Adjustments,
		Confirmed:          row.Confirmed,
		Pending:            row.Pending,
		Quantity:           row.Quantity,
		VIP:                row.VIP,
	}
}

// queryOrderTotals runs orderTotalsSQL for the group buy: one statement,
// so every row is from the same moment. Rows are by order ID.
func queryOrderTotals(tx *gorm.DB, groupBuyID string) ([]orderTotalsRow, error) {
	var rows []orderTotalsRow
	err := tx.Raw(orderTotalsSQL, groupBuyID).Scan(&rows).Error
	return rows, err
}

// scanOrderTotals runs orderTotalsSQL for the group buy, keyed by order ID.
func scanOrderTotals(tx *gorm.DB, groupBuyID string) (map[string]groupbuy.OrderTotals, error) {
	rows, err := queryOrderTotals(tx, groupBuyID)
	if err != nil {
		return nil, err
	}
	out := make(map[string]groupbuy.OrderTotals, len(rows))
	for _, row := range rows {
		out[row.OrderID] = row.totals()
	}
	return out, nil
}

// ListOrdersForManager lists every order of the group buy for its
// managers; see groupbuy.Repository.
func (r *GroupBuyRepository) ListOrdersForManager(ctx context.Context, groupBuyID string, check func(gb *groupbuy.GroupBuy) error) (*groupbuy.GroupBuy, []*groupbuy.Order, map[string]groupbuy.OrderTotals, error) {
	var gb *groupbuy.GroupBuy
	var orders []*groupbuy.Order
	var totals map[string]groupbuy.OrderTotals
	err := r.snapshot(ctx, func(tx *gorm.DB) error {
		var err error
		if gb, err = getGroupBuy(tx, groupBuyID); err != nil {
			return err
		}
		if err := check(gb); err != nil {
			return err
		}
		var models []*model.Order
		if err := withOrderDetails(tx).Where("group_buy_id = ?", groupBuyID).Order("created_at, id").Find(&models).Error; err != nil {
			return err
		}
		if orders, err = withPayments(tx, models); err != nil {
			return err
		}
		totals, err = scanOrderTotals(tx, groupBuyID)
		return err
	})
	if err != nil {
		return nil, nil, nil, err
	}
	return gb, orders, totals, nil
}

// GetUserOrder loads userID's order in the group buy and the group buy from
// one snapshot; the order is nil when there is none.
func (r *GroupBuyRepository) GetUserOrder(ctx context.Context, groupBuyID, userID string) (*groupbuy.Order, *groupbuy.GroupBuy, error) {
	var o *groupbuy.Order
	var gb *groupbuy.GroupBuy
	err := r.snapshot(ctx, func(tx *gorm.DB) error {
		var err error
		if gb, err = getGroupBuy(tx, groupBuyID); err != nil {
			return err
		}
		var ids []string
		if err := tx.Raw(`SELECT id FROM orders WHERE group_buy_id = ? AND user_id = ?`, groupBuyID, userID).Scan(&ids).Error; err != nil {
			return err
		}
		if len(ids) == 0 {
			return nil
		}
		o, err = getOrder(tx, ids[0])
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	return o, gb, nil
}

// ListUserOrders loads every order of userID with its group buy, from one
// snapshot.
func (r *GroupBuyRepository) ListUserOrders(ctx context.Context, userID string) ([]*groupbuy.Order, map[string]*groupbuy.GroupBuy, error) {
	var orders []*groupbuy.Order
	var gbs map[string]*groupbuy.GroupBuy
	err := r.snapshot(ctx, func(tx *gorm.DB) error {
		var models []*model.Order
		if err := withOrderDetails(tx).Where("user_id = ?", userID).Order("created_at DESC, id").Find(&models).Error; err != nil {
			return err
		}
		var err error
		if orders, err = withPayments(tx, models); err != nil {
			return err
		}
		ids := make([]string, 0, len(orders))
		seen := make(map[string]bool, len(orders))
		for _, o := range orders {
			if !seen[o.GroupBuyID] {
				seen[o.GroupBuyID] = true
				ids = append(ids, o.GroupBuyID)
			}
		}
		gbs, err = getGroupBuys(tx, ids)
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	return orders, gbs, nil
}

// GetOrderByPickupCode finds an order by its pickup code; see
// groupbuy.Repository.
func (r *GroupBuyRepository) GetOrderByPickupCode(ctx context.Context, code string) (string, *groupbuy.GroupBuy, error) {
	var orderID string
	var gb *groupbuy.GroupBuy
	err := r.snapshot(ctx, func(tx *gorm.DB) error {
		var owners []struct{ ID, GroupBuyID string }
		if err := tx.Raw(`SELECT id, group_buy_id FROM orders WHERE pickup_code = ?`, code).Scan(&owners).Error; err != nil {
			return err
		}
		if len(owners) == 0 {
			return domainerr.ErrNotFound
		}
		orderID = owners[0].ID
		var err error
		gb, err = getGroupBuy(tx, owners[0].GroupBuyID)
		return err
	})
	if err != nil {
		return "", nil, err
	}
	return orderID, gb, nil
}

// lockSpecsSQL locks the requested specs that belong to the group buy and may
// go into the order of one member, by ID (algorithms.md: specs before orders,
// each kind by ID). Another member's proposed product is filtered out here, so
// it is neither locked nor told apart from a spec that does not exist
// (PX-20). The last parameter is the order's owner, not the caller.
const lockSpecsSQL = `
SELECT s.id, s.product_id, s.max_quantity, s.per_person_limit, s.price_final, s.vip_price_final,
	s.proxy_fee_final, s.vip_proxy_fee_final, s.bundle_quantity,
	p.proposed_by IS NOT NULL AS proposed
FROM product_specs s JOIN products p ON p.id = s.product_id
WHERE s.id IN ? AND p.group_buy_id = ? AND (p.proposed_by IS NULL OR p.proposed_by = ?)
ORDER BY s.id
FOR UPDATE OF s`

// lockedSpecRow is a row of lockSpecsSQL: the VIP columns are named here
// because GORM would not derive their names from the fields.
type lockedSpecRow struct {
	groupbuy.LockedSpec `gorm:"embedded"`
	VIPPrice            *int64 `gorm:"column:vip_price_final"`
	VIPFee              *int64 `gorm:"column:vip_proxy_fee_final"`
}

// SaveOrder runs a member's order save; see groupbuy.Repository.
func (r *GroupBuyRepository) SaveOrder(ctx context.Context, groupBuyID, userID string, specIDs, bundleProducts []string,
	prepare func(tx groupbuy.OrderTx, gb *groupbuy.GroupBuy) (*groupbuy.Order, error),
	change func(tx groupbuy.OrderTx, gb *groupbuy.GroupBuy, specs map[string]*groupbuy.LockedSpec, o *groupbuy.Order, isNew bool) (*groupbuy.OrderWrite, error),
) (*groupbuy.Order, *groupbuy.GroupBuy, error) {
	var stored *groupbuy.Order
	var gb *groupbuy.GroupBuy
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
		row, err := prepare(orderTx{tx: tx}, gb)
		if err != nil {
			return err
		}

		// A bundle is written only with every spec of its product locked, in
		// one statement with the rest so that all go by ID.
		whole, err := bundleSpecIDs(tx, groupBuyID, bundleProducts)
		if err != nil {
			return err
		}
		specIDs := slices.Compact(slices.Sorted(slices.Values(append(slices.Clone(specIDs), whole...))))

		specs := make(map[string]*groupbuy.LockedSpec, len(specIDs))
		if len(specIDs) > 0 {
			var rows []*lockedSpecRow
			if err := tx.Raw(lockSpecsSQL, specIDs, groupBuyID, userID).Scan(&rows).Error; err != nil {
				return err
			}
			for _, s := range rows {
				s.LockedSpec.VIPPriceFinal, s.LockedSpec.VIPProxyFeeFinal = s.VIPPrice, s.VIPFee
				specs[s.ID] = &s.LockedSpec
			}
			for _, id := range specIDs {
				if specs[id] == nil {
					return domainerr.ErrNotFound
				}
			}
			if err := checkWholeProducts(tx, groupBuyID, bundleProducts, specs); err != nil {
				return err
			}
		}

		isNew := false
		if row != nil {
			inserted, err := insertOrder(tx, row)
			if err != nil {
				return err
			}
			isNew = inserted
		}
		var ids []string
		if err := tx.Raw(`SELECT id FROM orders WHERE group_buy_id = ? AND user_id = ? FOR UPDATE`, groupBuyID, userID).Scan(&ids).Error; err != nil {
			return err
		}
		var o *groupbuy.Order
		switch {
		case len(ids) > 0:
			if o, err = getOrder(tx, ids[0]); err != nil {
				return err
			}
		case row != nil:
			return conflict()
		}
		if isNew && o.User.Deleted() {
			return domainerr.ErrNotFound // deleted while the insert waited for their row
		}
		// Prices and products may have changed while this waited for the
		// locks; what was owed before and after the change, and the response,
		// are computed from what holds now.
		if gb, err = getGroupBuy(tx, groupBuyID); err != nil {
			return err
		}

		w, err := change(orderTx{tx: tx}, gb, specs, o, isNew)
		if err != nil {
			return err
		}
		if o == nil {
			return errors.New("SaveOrder: change wrote to an order that does not exist")
		}
		if w.Delete && w.DeleteBundleID == "" {
			return tx.Exec(`DELETE FROM orders WHERE id = ?`, o.ID).Error
		}
		if err := writeOrder(tx, o.ID, w); err != nil {
			return err
		}
		if w.DeleteBundleID != "" {
			res := tx.Exec(`DELETE FROM bundles WHERE id = ? AND owner_id = ? AND settled_at IS NULL AND failed_at IS NULL`,
				w.DeleteBundleID, o.UserID)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return conflict()
			}
			if w.Delete {
				return tx.Exec(`DELETE FROM orders WHERE id = ?`, o.ID).Error
			}
		}
		if stored, err = getOrder(tx, o.ID); err != nil {
			return err
		}
		// gb was read before the write: what is held in each bundle has changed.
		if err := fillBundles(tx, gb); err != nil {
			return err
		}
		return writeOrderNotices(tx, w.Notices, gb, stored)
	})
	if err != nil {
		return nil, nil, txError(err)
	}
	return stored, gb, nil
}

// UpdateOrderPickup runs a pickup change; see groupbuy.Repository.
func (r *GroupBuyRepository) UpdateOrderPickup(ctx context.Context, orderID string, change func(gb *groupbuy.GroupBuy, o *groupbuy.Order) (groupbuy.OrderNotices, error)) (*groupbuy.Order, *groupbuy.GroupBuy, error) {
	var stored *groupbuy.Order
	var gb *groupbuy.GroupBuy
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var gbIDs []string
		if err := tx.Raw(`SELECT group_buy_id FROM orders WHERE id = ?`, orderID).Scan(&gbIDs).Error; err != nil {
			return err
		}
		if len(gbIDs) == 0 {
			return domainerr.ErrNotFound
		}
		var locked []string
		if err := tx.Raw(`SELECT id FROM group_buys WHERE id = ? FOR SHARE`, gbIDs[0]).Scan(&locked).Error; err != nil {
			return err
		}
		if len(locked) == 0 {
			return domainerr.ErrNotFound
		}
		var err error
		if gb, err = getGroupBuy(tx, gbIDs[0]); err != nil {
			return err
		}
		var ids []string
		if err := tx.Raw(`SELECT id FROM orders WHERE id = ? FOR UPDATE`, orderID).Scan(&ids).Error; err != nil {
			return err
		}
		if len(ids) == 0 {
			return domainerr.ErrNotFound // cancelled while waiting for the lock
		}
		o, err := getOrder(tx, orderID)
		if err != nil {
			return err
		}
		// Read again: the order may now have a product added while this
		// waited for it.
		if gb, err = getGroupBuy(tx, gbIDs[0]); err != nil {
			return err
		}
		notices, err := change(gb, o)
		if err != nil {
			return err
		}
		m := model.FromDomainOrder(o)
		if err := tx.Model(&model.Order{ID: orderID}).
			Select("pickup_type", "shipping_fee", "recipient_name", "recipient_phone", "address",
				"store_brand", "store_name", "pickup_external_url", "pickup_external_done_at", "updated_at").
			Updates(m).Error; err != nil {
			return err
		}
		if stored, err = getOrder(tx, orderID); err != nil {
			return err
		}
		return writeOrderNotices(tx, notices, gb, stored)
	})
	if err != nil {
		return nil, nil, txError(err)
	}
	return stored, gb, nil
}

// writeOrder writes w's order fields, item changes and new items.
func writeOrder(tx *gorm.DB, orderID string, w *groupbuy.OrderWrite) error {
	m := model.FromDomainOrder(w.Order)
	if err := tx.Model(&model.Order{ID: orderID}).
		Select("contact_platform", "contact_handle", "note", "pickup_type", "shipping_fee",
			"recipient_name", "recipient_phone", "address", "store_brand", "store_name",
			"pickup_external_done_at", "notice_agreed_at", "updated_at").
		Updates(m).Error; err != nil {
		return err
	}
	for _, c := range w.Changes {
		var res *gorm.DB
		if c.Quantity == 0 {
			res = tx.Exec(`DELETE FROM order_items WHERE id = ? AND order_id = ? AND status = 'unordered'`, c.ID, orderID)
		} else {
			res = tx.Exec(`UPDATE order_items SET quantity = ? WHERE id = ? AND order_id = ? AND status = 'unordered'`, c.Quantity, c.ID, orderID)
		}
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict()
		}
	}
	for _, it := range w.Insert {
		if err := tx.Create(model.FromDomainOrderItem(it)).Error; err != nil {
			return err
		}
	}
	return nil
}

func conflict() error {
	return domainerr.WithReason(domainerr.ErrAborted, domainerr.ReasonConflict, domainerr.ConflictMessage)
}

// insertOrder stores the order without its lines, unless its member already
// has one in the group buy, and says whether it did.
func insertOrder(tx *gorm.DB, o *groupbuy.Order) (bool, error) {
	m := model.FromDomainOrder(o)
	m.Items = nil
	res := tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "group_buy_id"}, {Name: "user_id"}},
		DoNothing: true,
	}).Omit("User", "Items").Create(m)
	return res.RowsAffected == 1, res.Error
}

type orderTx struct{ tx *gorm.DB }

func (o orderTx) UsedQuantity(specID string) (int, error) {
	var n int64
	err := o.tx.Raw(`SELECT COALESCE(sum(quantity), 0) FROM order_items WHERE spec_id = ? AND status <> 'failed'`, specID).Scan(&n).Error
	return int(n), err
}

func (o orderTx) User(id string) (*user.User, error) {
	var models []*model.User
	if err := o.tx.Where("id = ? AND deleted_at IS NULL", id).Limit(1).Find(&models).Error; err != nil {
		return nil, err
	}
	if len(models) == 0 {
		return nil, nil
	}
	return models[0].ToDomain(), nil
}

// PostgreSQL error codes a transaction may end with under concurrency.
const (
	pgDeadlockDetected     = "40P01"
	pgSerializationFailure = "40001"
)

// txError turns what concurrency does to a transaction into domain errors:
// a deadlock or serialization failure is a conflict to retry (A-17), a
// foreign key pointing at a row deleted meanwhile a failed precondition.
func txError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case pgDeadlockDetected, pgSerializationFailure:
			return domainerr.WithReason(domainerr.ErrAborted, domainerr.ReasonConflict, domainerr.ConflictMessage)
		case pgForeignKeyViolation:
			return fmt.Errorf("%w: 相關的資料已被刪除", domainerr.ErrFailedPrecondition)
		}
	}
	return err
}

// Bundle reads one opened bundle; nil when there is none.
func (o orderTx) Bundle(id string) (*groupbuy.Bundle, error) {
	var models []*model.Bundle
	if err := o.tx.Where("id = ?", id).Limit(1).Find(&models).Error; err != nil {
		return nil, err
	}
	if len(models) == 0 {
		return nil, nil
	}
	return models[0].ToDomain(), nil
}

// InsertBundle waits for a transaction inserting the same ID, and then stores
// nothing.
func (o orderTx) InsertBundle(b *groupbuy.Bundle) (bool, error) {
	res := o.tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoNothing: true}).
		Create(model.FromDomainBundle(b))
	return res.RowsAffected == 1, res.Error
}
