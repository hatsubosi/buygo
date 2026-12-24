package postgres

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// WriteBundles: see groupbuy.Repository. What write locks follows
// algorithms.md A-23.
func (r *GroupBuyRepository) WriteBundles(ctx context.Context, groupBuyID string, write func(tx groupbuy.BundleTx) error) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var locked []string
		if err := tx.Raw(`SELECT id FROM group_buys WHERE id = ? FOR SHARE`, groupBuyID).Scan(&locked).Error; err != nil {
			return err
		}
		if len(locked) == 0 {
			return domainerr.ErrNotFound
		}
		return write(bundleTx{tx: tx, gb: groupBuyID})
	})
	return txError(err)
}

// LocateItem: see groupbuy.Repository.
func (r *GroupBuyRepository) LocateItem(ctx context.Context, itemID string) (string, string, string, error) {
	var rows []struct{ GroupBuyID, ProductID, BundleID string }
	if err := r.db.WithContext(ctx).Raw(`SELECT o.group_buy_id, i.product_id, COALESCE(i.bundle_id::text, '') AS bundle_id
		FROM order_items i JOIN orders o ON o.id = i.order_id WHERE i.id = ?`, itemID).Scan(&rows).Error; err != nil {
		return "", "", "", err
	}
	if len(rows) == 0 {
		return "", "", "", domainerr.ErrNotFound
	}
	return rows[0].GroupBuyID, rows[0].ProductID, rows[0].BundleID, nil
}

// ReadBundleChange: see groupbuy.Repository.
func (r *GroupBuyRepository) ReadBundleChange(ctx context.Context, groupBuyID string, read func(tx groupbuy.BundleTx) error) error {
	return r.snapshot(ctx, func(tx *gorm.DB) error { return read(bundleTx{tx: tx, gb: groupBuyID}) })
}

type bundleTx struct {
	tx *gorm.DB
	gb string
}

func (b bundleTx) GroupBuy() (*groupbuy.GroupBuy, error) { return getGroupBuy(b.tx, b.gb) }

func (b bundleTx) LockProducts(productIDs []string) error {
	return lockWholeProducts(b.tx, b.gb, productIDs)
}

// ordersOfSQL names the group buy's orders of some members and those with a
// line in some bundles.
const ordersOfSQL = `SELECT id FROM orders WHERE group_buy_id = ? AND (user_id IN ?
	OR id IN (SELECT order_id FROM order_items WHERE bundle_id IN ?)) ORDER BY id`

func (b bundleTx) LockOrders(userIDs, bundleIDs []string) ([]*groupbuy.Order, error) {
	return b.orders(ordersOfSQL+` FOR UPDATE`, userIDs, bundleIDs)
}

func (b bundleTx) ShareOrders(userIDs, bundleIDs []string) ([]*groupbuy.Order, error) {
	return b.orders(ordersOfSQL+` FOR KEY SHARE`, userIDs, bundleIDs)
}

func (b bundleTx) Orders(userIDs, bundleIDs []string) ([]*groupbuy.Order, error) {
	return b.orders(ordersOfSQL, userIDs, bundleIDs)
}

func (b bundleTx) orders(query string, userIDs, bundleIDs []string) ([]*groupbuy.Order, error) {
	var ids []string
	if err := b.tx.Raw(query, b.gb, userIDs, bundleIDs).Scan(&ids).Error; err != nil || len(ids) == 0 {
		return nil, err
	}
	var models []*model.Order
	if err := withOrderDetails(b.tx).Where("id IN ?", ids).Order("id").Find(&models).Error; err != nil {
		return nil, err
	}
	return withPayments(b.tx, models)
}

func (b bundleTx) UserNames(userIDs []string) (map[string]string, error) {
	var rows []struct{ ID, DisplayName string }
	if err := b.tx.Raw(`SELECT id, display_name FROM users WHERE id IN ?`, userIDs).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rows))
	for _, u := range rows {
		out[u.ID] = u.DisplayName
	}
	return out, nil
}

func (b bundleTx) Settle(bundleIDs []string, at, now time.Time) ([]groupbuy.SettledBundle, error) {
	return settleOnly(b.tx, b.gb, bundleIDs, at, now)
}

func (b bundleTx) AdvanceLines(itemIDs []string, from, to groupbuy.OrderItemStatus) error {
	res := b.tx.Exec(`UPDATE order_items SET status = ? WHERE id IN ? AND status = ?`, string(to), itemIDs, string(from))
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != int64(len(itemIDs)) {
		return conflict()
	}
	return nil
}

func (b bundleTx) HasConfirmedShare() (bool, error) {
	var ok bool
	err := b.tx.Raw(`SELECT EXISTS (SELECT 1 FROM group_buy_costs
		WHERE group_buy_id = ? AND share_confirmed_at IS NOT NULL)`, b.gb).Scan(&ok).Error
	return ok, err
}

func (b bundleTx) Fail(bundleID string, itemIDs []string, now time.Time) error {
	if len(itemIDs) > 0 {
		res := b.tx.Exec(`UPDATE order_items SET status = ? WHERE id IN ? AND status NOT IN (?, ?)`,
			string(groupbuy.OrderItemStatusFailed), itemIDs,
			string(groupbuy.OrderItemStatusFailed), string(groupbuy.OrderItemStatusDelivered))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != int64(len(itemIDs)) {
			return conflict()
		}
	}
	res := b.tx.Exec(`UPDATE bundles SET failed_at = ? WHERE id = ? AND failed_at IS NULL`, now, bundleID)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return conflict()
	}
	return nil
}

func (b bundleTx) MarkOrdered(bundleIDs []string, now time.Time) error {
	res := b.tx.Exec(`UPDATE bundles SET ordered_at = ? WHERE id IN ?
		AND ordered_at IS NULL AND failed_at IS NULL AND settled_at IS NOT NULL`, now, bundleIDs)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != int64(len(bundleIDs)) {
		return conflict()
	}
	return nil
}

func (b bundleTx) Notify(rows []notify.Pending) error { return writeNotifications(b.tx, rows) }

func (b bundleTx) User(id string) (*user.User, error) { return orderTx{b.tx}.User(id) }

func (b bundleTx) VIP(userID string) (bool, error) {
	var vip bool
	err := b.tx.Raw(`SELECT EXISTS (SELECT 1 FROM group_buy_vips WHERE group_buy_id = ? AND user_id = ?)`,
		b.gb, userID).Scan(&vip).Error
	return vip, err
}

func (b bundleTx) InsertOrder(o *groupbuy.Order) error { _, err := insertOrder(b.tx, o); return err }

func (b bundleTx) MoveFallen(lines []*groupbuy.OrderItem, fromOrderID, toOrderID string) error {
	for _, it := range lines {
		res := b.tx.Exec(`UPDATE order_items SET order_id = ?, unit_price = ?
			WHERE id = ? AND order_id = ? AND bundle_fallback AND status = ? AND quantity = ?`,
			toOrderID, it.UnitPrice, it.ID, fromOrderID, string(groupbuy.OrderItemStatusUnordered), it.Quantity)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return conflict()
		}
	}
	return nil
}

func (b bundleTx) ChangeOwner(bundleID, from, to string) error {
	res := b.tx.Exec(`UPDATE bundles SET owner_id = ?, self_opened = false
		WHERE id = ? AND owner_id = ? AND ordered_at IS NULL AND failed_at IS NULL`, to, bundleID, from)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return conflict()
	}
	return nil
}

func (b bundleTx) TouchOrders(orderIDs []string, now time.Time) error {
	return b.tx.Exec(`UPDATE orders SET updated_at = ? WHERE id IN ?`, now, orderIDs).Error
}

func (b bundleTx) MoveItem(from, line *groupbuy.OrderItem) error {
	const asRead = ` WHERE id = ? AND order_id = ? AND status = ? AND quantity = ?`
	args := []any{from.ID, from.OrderID, string(groupbuy.OrderItemStatusUnordered), from.Quantity}
	var res *gorm.DB
	if line.Quantity == from.Quantity {
		res = b.tx.Exec(`DELETE FROM order_items`+asRead, args...)
	} else {
		res = b.tx.Exec(`UPDATE order_items SET quantity = quantity - ?`+asRead, append([]any{line.Quantity}, args...)...)
	}
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return conflict()
	}
	return b.tx.Create(model.FromDomainOrderItem(line)).Error
}
