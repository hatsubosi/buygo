package postgres

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// specSummarySQL sums every spec of a group buy per item status in one
// aggregate query. A spec nobody ordered gives one row with a NULL status.
const specSummarySQL = `
SELECT p.id AS product_id, p.name AS product_name, p.sort_order AS product_sort_order,
	p.proposed_by IS NOT NULL AS member_proposed, s.bundle_quantity IS NOT NULL AS bundle,
	s.id AS spec_id, s.name AS spec_name, s.max_quantity, s.is_default, s.sort_order AS spec_sort_order,
	oi.status, COALESCE(sum(oi.quantity), 0) AS quantity
FROM product_specs s
JOIN products p ON p.id = s.product_id
LEFT JOIN order_items oi ON oi.spec_id = s.id
WHERE p.group_buy_id = ?
GROUP BY p.id, s.id, oi.status
ORDER BY (p.proposed_by IS NOT NULL), p.sort_order, CASE WHEN p.proposed_by IS NOT NULL THEN p.created_at END,
	p.id, s.sort_order, s.id, oi.status`

// specSummaryCountsSQL counts the orders with a non-failed item and the
// pending payment records of a group buy.
const specSummaryCountsSQL = `
SELECT
	(SELECT count(DISTINCT oi.order_id) FROM order_items oi JOIN orders o ON o.id = oi.order_id
	 WHERE o.group_buy_id = ? AND oi.status <> 'failed') AS buyers,
	(SELECT count(*) FROM payments pm JOIN orders o ON o.id = pm.order_id
	 WHERE o.group_buy_id = ? AND pm.status = 'pending') AS pending,
	(SELECT count(*) FROM proposals WHERE group_buy_id = ? AND status = 'pending') AS proposals`

// GetSpecSummary returns the overview of every spec; see groupbuy.Repository.
func (r *GroupBuyRepository) GetSpecSummary(ctx context.Context, groupBuyID string, check func(gb *groupbuy.GroupBuy) error) (*groupbuy.SpecSummary, error) {
	var rows []struct {
		ProductID        string
		ProductName      string
		ProductSortOrder int
		MemberProposed   bool
		Bundle           bool
		SpecID           string
		SpecName         string
		MaxQuantity      *int
		IsDefault        bool
		SpecSortOrder    int
		Status           *string
		Quantity         int
	}
	var counts struct {
		Buyers    int
		Pending   int
		Proposals int
	}
	var overseas []*model.TrackingNumber
	err := r.snapshot(ctx, func(tx *gorm.DB) error {
		gb, err := getGroupBuy(tx, groupBuyID)
		if err != nil {
			return err
		}
		if err := check(gb); err != nil {
			return err
		}
		if err := tx.Raw(specSummarySQL, groupBuyID).Scan(&rows).Error; err != nil {
			return err
		}
		if err := tx.Raw(specSummaryCountsSQL, groupBuyID, groupBuyID, groupBuyID).Scan(&counts).Error; err != nil {
			return err
		}
		// After check: only the people who run the group buy read these (TN-05).
		return tx.Where("group_buy_id = ?", groupBuyID).Order("created_at, id").Find(&overseas).Error
	})
	if err != nil {
		return nil, err
	}
	out := &groupbuy.SpecSummary{BuyerCount: counts.Buyers, PendingPaymentCount: counts.Pending,
		PendingProposalCount: counts.Proposals}
	for _, n := range overseas {
		out.OverseasTrackingNumbers = append(out.OverseasTrackingNumbers, n.ToDomain())
	}
	var last *groupbuy.SpecSummaryRow
	for _, row := range rows {
		if last == nil || last.SpecID != row.SpecID {
			last = &groupbuy.SpecSummaryRow{
				ProductID:        row.ProductID,
				ProductName:      row.ProductName,
				Bundle:           row.Bundle,
				SpecID:           row.SpecID,
				SpecName:         row.SpecName,
				MaxQuantity:      row.MaxQuantity,
				IsDefault:        row.IsDefault,
				ProductSortOrder: row.ProductSortOrder,
				SpecSortOrder:    row.SpecSortOrder,
				MemberProposed:   row.MemberProposed,
				Quantities:       map[groupbuy.OrderItemStatus]int{},
			}
			out.Rows = append(out.Rows, last)
		}
		if row.Status != nil && row.Quantity > 0 {
			last.Quantities[groupbuy.OrderItemStatus(*row.Status)] = row.Quantity
		}
	}
	return out, nil
}

// specsOfGroupBuySQL returns the listed specs that belong to the group buy,
// by ID; AllocateItems adds the row lock when it writes.
const specsOfGroupBuySQL = `
SELECT s.id, s.bundle_quantity IS NOT NULL AS bundle
FROM product_specs s JOIN products p ON p.id = s.product_id
WHERE s.id IN ? AND p.group_buy_id = ?
ORDER BY s.id`

// allocItemsSQL reads the items of the listed specs in a status with their
// members, by spec and then earliest order first; AllocateItems flips the
// order within a spec for A-8 and adds the row lock when it writes.
const allocItemsSQL = `
SELECT oi.id, oi.order_id, oi.spec_id, oi.quantity, oi.ordered_at, o.user_id
FROM order_items oi JOIN orders o ON o.id = oi.order_id
WHERE oi.spec_id IN ? AND oi.status = ?`

// lockOrdersOfSpecsSQL locks, by ID, the orders with items of the listed
// specs in a status, as a foreign key to them would.
const lockOrdersOfSpecsSQL = `
SELECT id FROM orders
WHERE id IN (SELECT order_id FROM order_items WHERE spec_id IN ? AND status = ?)
ORDER BY id FOR KEY SHARE`

// AllocateItems runs a batch allocation; see groupbuy.AllocateRequest.
func (r *GroupBuyRepository) AllocateItems(ctx context.Context, req groupbuy.AllocateRequest, check func(gb *groupbuy.GroupBuy) error) ([]*groupbuy.Allocation, error) {
	var out []*groupbuy.Allocation
	run := func(tx *gorm.DB) error {
		var err error
		out, err = allocate(tx, req, check)
		return err
	}
	if !req.Write {
		err := r.snapshot(ctx, run)
		return out, err
	}
	if err := r.db.WithContext(ctx).Transaction(run); err != nil {
		return nil, txError(err)
	}
	return out, nil
}

// allocRow is an order item as allocate reads it.
type allocRow struct {
	ID        string
	OrderID   string
	SpecID    string
	Quantity  int
	OrderedAt time.Time
	UserID    string
}

func allocate(tx *gorm.DB, req groupbuy.AllocateRequest, check func(gb *groupbuy.GroupBuy) error) ([]*groupbuy.Allocation, error) {
	lock := ""
	if req.Write {
		lock = " FOR SHARE"
	}
	var locked []string
	if err := tx.Raw(`SELECT id FROM group_buys WHERE id = ?`+lock, req.GroupBuyID).Scan(&locked).Error; err != nil {
		return nil, err
	}
	if len(locked) == 0 {
		return nil, domainerr.ErrNotFound
	}
	gb, err := getGroupBuy(tx, req.GroupBuyID)
	if err != nil {
		return nil, err
	}
	if err := check(gb); err != nil {
		return nil, err
	}

	lines := slices.Clone(req.Lines)
	slices.SortFunc(lines, func(a, b groupbuy.SpecLine) int { return strings.Compare(a.SpecID, b.SpecID) })
	specIDs := make([]string, len(lines))
	for i, l := range lines {
		specIDs[i] = l.SpecID
	}
	specLock := ""
	if req.Write {
		specLock = " FOR UPDATE OF s"
	}
	var found []struct {
		ID     string
		Bundle bool
	}
	if err := tx.Raw(specsOfGroupBuySQL+specLock, specIDs, req.GroupBuyID).Scan(&found).Error; err != nil {
		return nil, err
	}
	if len(found) != len(specIDs) {
		return nil, domainerr.ErrNotFound
	}
	// BD-37: after existence and permission, and before anything is read of
	// the pieces.
	for _, f := range found {
		if f.Bundle {
			return nil, groupbuy.ErrBundleLine
		}
	}
	if req.Write {
		// The orders before their items, by ID: splitting an item inserts a
		// row whose foreign key locks its order, and by then in spec order.
		// With the specs locked, no order can gain such an item.
		if err := tx.Raw(lockOrdersOfSpecsSQL, specIDs, string(req.From)).Scan(&locked).Error; err != nil {
			return nil, err
		}
	}

	// One read for every spec, locking its rows in spec order and then in
	// allocation order, as one read per spec in spec order did.
	itemsSQL := allocItemsSQL + ` ORDER BY oi.spec_id, oi.ordered_at, oi.id`
	if req.LatestFirst {
		itemsSQL = allocItemsSQL + ` ORDER BY oi.spec_id, oi.ordered_at DESC, oi.id DESC`
	}
	if req.Write {
		itemsSQL += ` FOR UPDATE OF oi`
	}
	var all []allocRow
	if err := tx.Raw(itemsSQL, specIDs, string(req.From)).Scan(&all).Error; err != nil {
		return nil, err
	}
	// Keyed in lower case: the database prints uuids so, a line may not.
	bySpec := map[string][]allocRow{}
	for _, row := range all {
		key := strings.ToLower(row.SpecID)
		bySpec[key] = append(bySpec[key], row)
	}
	type planned struct {
		rows   []allocRow
		allocs []*groupbuy.Allocation
	}
	plans := make([]planned, 0, len(lines))
	users := map[string]*user.User{}
	for _, l := range lines {
		rows := bySpec[strings.ToLower(l.SpecID)]
		items := make([]*groupbuy.AllocItem, len(rows))
		for i, row := range rows {
			items[i] = &groupbuy.AllocItem{ID: row.ID, OrderID: row.OrderID, SpecID: l.SpecID, Quantity: row.Quantity, OrderedAt: row.OrderedAt}
			users[row.UserID] = nil
		}
		allocs, err := groupbuy.Allocate(l.SpecID, items, l.Quantity)
		if err != nil {
			return nil, err
		}
		plans = append(plans, planned{rows: rows, allocs: allocs})
	}

	if err := loadUsers(tx, users); err != nil {
		return nil, err
	}
	var out []*groupbuy.Allocation
	var moves itemMoves
	for _, p := range plans {
		for i, a := range p.allocs {
			row := p.rows[i]
			a.User = users[row.UserID]
			if !req.Write {
				out = append(out, a)
				continue
			}
			if a.Quantity == 0 {
				continue
			}
			moves.add(req, row, a.Quantity)
			out = append(out, a)
		}
	}
	if err := moves.apply(tx, req); err != nil {
		return nil, err
	}
	// The outbox is the last lock layer.
	if req.Write && req.Notices != nil {
		if err := writeNotifications(tx, req.Notices(out)); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// itemMoves collects the writes of one allocation: whole items that change
// status, and items split into a part that stays and a part that moves.
type itemMoves struct {
	whole, splitIDs, newIDs []string
	wholeQty, splitQty      []int
	taken                   []int
}

// add records the move of qty units of the item from req.From to req.To.
// New item IDs are drawn in allocation order.
func (m *itemMoves) add(req groupbuy.AllocateRequest, row allocRow, qty int) {
	if qty == row.Quantity {
		m.whole = append(m.whole, row.ID)
		m.wholeQty = append(m.wholeQty, row.Quantity)
		return
	}
	m.splitIDs = append(m.splitIDs, row.ID)
	m.splitQty = append(m.splitQty, row.Quantity)
	m.taken = append(m.taken, qty)
	m.newIDs = append(m.newIDs, req.NewID())
}

// apply writes the moves in three statements however many items there are.
// Each is conditional on what allocate read under the lock: an item that is
// no longer in req.From with the quantity read is a conflict.
func (m *itemMoves) apply(tx *gorm.DB, req groupbuy.AllocateRequest) error {
	if len(m.whole) > 0 {
		res := tx.Exec(`UPDATE order_items oi SET status = ?
			FROM unnest(?::uuid[], ?::int[]) AS v(id, quantity)
			WHERE oi.id = v.id AND oi.status = ? AND oi.quantity = v.quantity`,
			string(req.To), pq.Array(m.whole), pq.Array(m.wholeQty), string(req.From))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != int64(len(m.whole)) {
			return conflict()
		}
	}
	if len(m.splitIDs) == 0 {
		return nil
	}
	res := tx.Exec(`UPDATE order_items oi SET quantity = oi.quantity - v.taken
		FROM unnest(?::uuid[], ?::int[], ?::int[]) AS v(id, quantity, taken)
		WHERE oi.id = v.id AND oi.status = ? AND oi.quantity = v.quantity`,
		pq.Array(m.splitIDs), pq.Array(m.splitQty), pq.Array(m.taken), string(req.From))
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != int64(len(m.splitIDs)) {
		return conflict()
	}
	res = tx.Exec(`INSERT INTO order_items (id, order_id, product_id, spec_id, quantity, unit_price, unit_fee, status, ordered_at,
			bundle_id, bundle_fallback)
		SELECT v.new_id, oi.order_id, oi.product_id, oi.spec_id, v.taken, oi.unit_price, oi.unit_fee, ?, oi.ordered_at,
			oi.bundle_id, oi.bundle_fallback
		FROM unnest(?::uuid[], ?::uuid[], ?::int[]) AS v(id, new_id, taken)
		JOIN order_items oi ON oi.id = v.id`,
		string(req.To), pq.Array(m.splitIDs), pq.Array(m.newIDs), pq.Array(m.taken))
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != int64(len(m.splitIDs)) {
		return conflict()
	}
	return nil
}

// moveItem moves qty units of one item; FailOrderItem's single write.
func moveItem(tx *gorm.DB, req groupbuy.AllocateRequest, row allocRow, qty int) error {
	var m itemMoves
	m.add(req, row, qty)
	return m.apply(tx, req)
}

// FailOrderItem marks one item failed; see groupbuy.Repository.
func (r *GroupBuyRepository) FailOrderItem(ctx context.Context, itemID string, newID func() string,
	check func(gb *groupbuy.GroupBuy) error, plan func(it *groupbuy.OrderItem) (int, error),
) (*groupbuy.Order, *groupbuy.GroupBuy, error) {
	var stored *groupbuy.Order
	var gb *groupbuy.GroupBuy
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var refs []struct {
			GroupBuyID string
			SpecID     string
			OrderID    string
		}
		if err := tx.Raw(`SELECT o.group_buy_id, oi.spec_id, oi.order_id
			FROM order_items oi JOIN orders o ON o.id = oi.order_id WHERE oi.id = ?`, itemID).Scan(&refs).Error; err != nil {
			return err
		}
		if len(refs) == 0 {
			return domainerr.ErrNotFound
		}
		ref := refs[0]
		var locked []string
		if err := tx.Raw(`SELECT id FROM group_buys WHERE id = ? FOR SHARE`, ref.GroupBuyID).Scan(&locked).Error; err != nil {
			return err
		}
		if len(locked) == 0 {
			return domainerr.ErrNotFound
		}
		var err error
		if gb, err = getGroupBuy(tx, ref.GroupBuyID); err != nil {
			return err
		}
		if err := check(gb); err != nil {
			return err
		}
		if err := tx.Raw(`SELECT id FROM product_specs WHERE id = ? FOR UPDATE`, ref.SpecID).Scan(&locked).Error; err != nil {
			return err
		}
		// The order before its item: a split locks it through the foreign key.
		if err := tx.Raw(`SELECT id FROM orders WHERE id = ? FOR KEY SHARE`, ref.OrderID).Scan(&locked).Error; err != nil {
			return err
		}
		var items []*model.OrderItem
		if err := tx.Raw(`SELECT * FROM order_items WHERE id = ? FOR UPDATE`, itemID).Scan(&items).Error; err != nil {
			return err
		}
		if len(items) == 0 {
			return domainerr.ErrNotFound // removed while waiting for the locks
		}
		m := items[0]
		it := &groupbuy.OrderItem{ID: m.ID, OrderID: m.OrderID, ProductID: m.ProductID, SpecID: m.SpecID,
			Quantity: m.Quantity, UnitPrice: m.UnitPrice, Status: groupbuy.OrderItemStatus(m.Status), OrderedAt: m.OrderedAt}
		if m.BundleID != nil {
			it.BundleID = *m.BundleID // what CheckFailItem refuses a bundle line by (BD-37)
		}
		qty, err := plan(it)
		if err != nil {
			return err
		}
		req := groupbuy.AllocateRequest{From: it.Status, To: groupbuy.OrderItemStatusFailed, NewID: newID}
		if err := moveItem(tx, req, allocRow{ID: it.ID, Quantity: it.Quantity}, qty); err != nil {
			return err
		}
		stored, err = getOrder(tx, ref.OrderID)
		return err
	})
	if err != nil {
		return nil, nil, txError(err)
	}
	return stored, gb, nil
}

// MarkDelivered hands items of one order over; see groupbuy.Repository.
func (r *GroupBuyRepository) MarkDelivered(ctx context.Context, orderID string, itemIDs []string,
	check func(gb *groupbuy.GroupBuy) error,
) (*groupbuy.Order, *groupbuy.GroupBuy, error) {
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
		if err := check(gb); err != nil {
			return err
		}
		// The specs of every item of the order: an item that arrives while
		// we wait must already be covered. Items never change spec.
		var specIDs []string
		if err := tx.Raw(`SELECT DISTINCT spec_id FROM order_items WHERE order_id = ?`, orderID).Scan(&specIDs).Error; err != nil {
			return err
		}
		if len(specIDs) > 0 {
			if err := tx.Raw(`SELECT id FROM product_specs WHERE id IN ? ORDER BY id FOR UPDATE`, specIDs).Scan(&locked).Error; err != nil {
				return err
			}
		}
		if err := tx.Raw(`SELECT id FROM orders WHERE id = ? FOR UPDATE`, orderID).Scan(&locked).Error; err != nil {
			return err
		}
		if len(locked) == 0 {
			return domainerr.ErrNotFound // cancelled while waiting for the locks
		}
		// Read the items only now, under the locks, and the group buy again:
		// the order may have a product added while this waited, and the
		// answer is computed from what holds now.
		o, err := getOrder(tx, orderID)
		if err != nil {
			return err
		}
		if gb, err = getGroupBuy(tx, gbIDs[0]); err != nil {
			return err
		}
		targets, err := groupbuy.PlanDelivery(o, itemIDs)
		if err != nil {
			return err
		}
		for _, it := range targets {
			res := tx.Exec(`UPDATE order_items SET status = 'delivered' WHERE id = ? AND order_id = ? AND status = ?`,
				it.ID, orderID, string(it.Status))
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return conflict()
			}
		}
		stored, err = getOrder(tx, orderID)
		return err
	})
	if err != nil {
		return nil, nil, txError(err)
	}
	return stored, gb, nil
}

// loadUsers fills users (keyed by ID) with the users stored under those IDs.
func loadUsers(tx *gorm.DB, users map[string]*user.User) error {
	if len(users) == 0 {
		return nil
	}
	ids := make([]string, 0, len(users))
	for id := range users {
		ids = append(ids, id)
	}
	var models []*model.User
	if err := tx.Where("id IN ?", ids).Find(&models).Error; err != nil {
		return err
	}
	for _, m := range models {
		users[m.ID] = m.ToDomain()
	}
	for id, u := range users {
		if u == nil {
			return errors.New("order user " + id + " not found")
		}
	}
	return nil
}
