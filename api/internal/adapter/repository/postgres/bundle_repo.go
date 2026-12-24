package postgres

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

// trimmedSpace is every character strings.TrimSpace takes off, for btrim,
// which on its own takes only the space.
const trimmedSpace = "\t\n\v\f\r \u0085\u00a0\u1680\u2000\u2001\u2002\u2003\u2004\u2005\u2006\u2007\u2008\u2009\u200a\u2028\u2029\u202f\u205f\u3000"

// ListPastBundles lists the bundle products of the group buys userID created
// or manages; see groupbuy.Repository. A proposed product is never a bundle
// (products_bundle_listed), so none can be among them.
func (r *GroupBuyRepository) ListPastBundles(ctx context.Context, userID, name, excludeGroupBuyID string, limit, offset int) ([]*groupbuy.PastBundle, int, error) {
	from := ` FROM products p JOIN group_buys g ON g.id = p.group_buy_id
		WHERE (g.creator_id = @user OR g.id IN (SELECT group_buy_id FROM group_buy_managers WHERE user_id = @user))
		AND p.bundle_opening IS NOT NULL`
	args := map[string]any{"user": userID, "limit": limit, "offset": offset}
	if name != "" {
		from += ` AND btrim(p.name, @space) = @name`
		args["space"], args["name"] = trimmedSpace, name
	}
	if excludeGroupBuyID != "" {
		from += ` AND g.id <> @exclude`
		args["exclude"] = excludeGroupBuyID
	}
	var total int64
	if err := r.db.WithContext(ctx).Raw(`SELECT count(*)`+from, args).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []struct {
		ID             string
		Title          string
		Name           string
		SourceCurrency string
		PriceOriginal  decimal.Decimal
		CreatedAt      time.Time
	}
	if err := r.db.WithContext(ctx).Raw(`SELECT p.id, g.title, p.name, g.source_currency, p.price_original, g.created_at`+from+`
		ORDER BY g.created_at DESC, g.id, p.sort_order, p.id
		LIMIT @limit OFFSET @offset`, args).Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	out := make([]*groupbuy.PastBundle, 0, len(rows))
	byID := map[string]*groupbuy.PastBundle{}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		b := &groupbuy.PastBundle{ProductID: row.ID, GroupBuyTitle: row.Title, Name: row.Name,
			SourceCurrency: row.SourceCurrency, PriceOriginal: row.PriceOriginal, CreatedAt: row.CreatedAt}
		out = append(out, b)
		byID[row.ID] = b
		ids = append(ids, row.ID)
	}
	if len(ids) == 0 {
		return out, int(total), nil
	}
	var pieces []struct {
		ProductID      string
		Name           string
		BundleQuantity int
		PriceOriginal  decimal.Decimal
	}
	if err := r.db.WithContext(ctx).Raw(`SELECT product_id, name, bundle_quantity, price_original FROM product_specs
		WHERE product_id IN ? ORDER BY sort_order, id`, ids).Scan(&pieces).Error; err != nil {
		return nil, 0, err
	}
	for _, pc := range pieces {
		b := byID[pc.ProductID]
		b.Pieces = append(b.Pieces, groupbuy.PastPiece{Name: pc.Name, BundleQuantity: pc.BundleQuantity, PriceOriginal: pc.PriceOriginal})
	}
	return out, int(total), nil
}

// fillBundles sets the opened bundles of every bundle product of the group
// buys, with what is held in each, in two queries for all of them; none when
// there is no bundle product.
func fillBundles(db *gorm.DB, gbs ...*groupbuy.GroupBuy) error {
	products := map[string]*groupbuy.Product{}
	var ids []string
	for _, gb := range gbs {
		for _, p := range gb.Products {
			if p.IsBundle() {
				p.Bundles = nil
				products[p.ID] = p
				ids = append(ids, p.ID)
			}
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var models []*model.Bundle
	if err := db.Where("product_id IN ?", ids).Order("number").Find(&models).Error; err != nil {
		return err
	}
	if len(models) == 0 {
		return nil
	}
	byID := make(map[string]*groupbuy.Bundle, len(models))
	bundleIDs := make([]string, 0, len(models))
	for _, m := range models {
		b := m.ToDomain()
		byID[b.ID] = b
		bundleIDs = append(bundleIDs, b.ID)
		products[b.ProductID].Bundles = append(products[b.ProductID].Bundles, b)
	}
	var held []struct {
		BundleID string
		SpecID   string
		Total    int
	}
	if err := db.Raw(`SELECT bundle_id, spec_id, sum(quantity) AS total FROM order_items
		WHERE bundle_id IN ? AND status <> 'failed' GROUP BY bundle_id, spec_id`, bundleIDs).Scan(&held).Error; err != nil {
		return err
	}
	for _, h := range held {
		byID[h.BundleID].Claimed[h.SpecID] = h.Total
	}
	return nil
}

// withBundles sets, in one query for all the orders, the bundles their members
// own and, on each line of a bundle, the bundle's number and whether it is
// settled.
func withBundles(db *gorm.DB, orderIDs []string, byID map[string]*groupbuy.Order) error {
	var rows []struct {
		model.Bundle `gorm:"embedded"`
		OrderID      string
		Owned        bool
	}
	if err := db.Raw(`SELECT b.*, o.id AS order_id, b.owner_id = o.user_id AS owned
		FROM orders o JOIN products p ON p.group_buy_id = o.group_buy_id JOIN bundles b ON b.product_id = p.id
		WHERE o.id IN ? AND (b.owner_id = o.user_id
			OR EXISTS (SELECT 1 FROM order_items oi WHERE oi.order_id = o.id AND oi.bundle_id = b.id))
		ORDER BY p.sort_order, p.id, b.number`, orderIDs).Scan(&rows).Error; err != nil {
		return err
	}
	for _, row := range rows {
		o := byID[row.OrderID]
		for _, it := range o.Items {
			if it.BundleID == row.ID {
				it.BundleNumber, it.BundleSettled = row.Number, row.SettledAt != nil
			}
		}
		if row.Owned && row.FailedAt == nil {
			o.OwnedBundles = append(o.OwnedBundles, row.Bundle.ToDomain())
		}
	}
	return nil
}

// specsOfProductsSQL lists the specs of the listed products among the IDs
// that belong to the group buy.
const specsOfProductsSQL = `SELECT s.id, s.product_id FROM product_specs s JOIN products p ON p.id = s.product_id
	WHERE p.id IN ? AND p.group_buy_id = ? AND p.proposed_by IS NULL`

type productSpecID struct{ ID, ProductID string }

// bundleSpecIDs are all the specs of the products a bundle is written for, to
// be locked before it is; domainerr.ErrNotFound for a product with none.
func bundleSpecIDs(tx *gorm.DB, groupBuyID string, productIDs []string) ([]string, error) {
	if len(productIDs) == 0 {
		return nil, nil
	}
	var rows []productSpecID
	if err := tx.Raw(specsOfProductsSQL, productIDs, groupBuyID).Scan(&rows).Error; err != nil {
		return nil, err
	}
	found := map[string]bool{}
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		found[r.ProductID] = true
		out = append(out, r.ID)
	}
	for _, id := range productIDs {
		if !found[id] {
			return nil, domainerr.ErrNotFound
		}
	}
	return out, nil
}

// checkWholeProducts, after the locks, is a conflict when a product gained a
// spec that was not locked while this waited.
func checkWholeProducts(tx *gorm.DB, groupBuyID string, productIDs []string, locked map[string]*groupbuy.LockedSpec) error {
	if len(productIDs) == 0 {
		return nil
	}
	var rows []productSpecID
	if err := tx.Raw(specsOfProductsSQL, productIDs, groupBuyID).Scan(&rows).Error; err != nil {
		return err
	}
	for _, r := range rows {
		if locked[r.ID] == nil {
			return conflict()
		}
	}
	return nil
}

// LocateProduct: see groupbuy.Repository.
func (r *GroupBuyRepository) LocateProduct(ctx context.Context, productID string) (string, error) {
	var ids []string
	if err := r.db.WithContext(ctx).Raw(`SELECT group_buy_id FROM products WHERE id = ?`, productID).Scan(&ids).Error; err != nil {
		return "", err
	}
	if len(ids) == 0 {
		return "", domainerr.ErrNotFound
	}
	return ids[0], nil
}

// LocateBundle: see groupbuy.Repository.
func (r *GroupBuyRepository) LocateBundle(ctx context.Context, bundleID string) (string, string, error) {
	var rows []struct{ ProductID, GroupBuyID string }
	if err := r.db.WithContext(ctx).Raw(`SELECT b.product_id, p.group_buy_id FROM bundles b
		JOIN products p ON p.id = b.product_id WHERE b.id = ?`, bundleID).Scan(&rows).Error; err != nil {
		return "", "", err
	}
	if len(rows) == 0 {
		return "", "", domainerr.ErrNotFound
	}
	return rows[0].ProductID, rows[0].GroupBuyID, nil
}

// ReadBundles: see groupbuy.Repository.
func (r *GroupBuyRepository) ReadBundles(ctx context.Context, groupBuyID, userID string,
	pick func(gb *groupbuy.GroupBuy, hasOrder bool) ([]*groupbuy.Bundle, error),
) ([]*groupbuy.Order, map[string]string, error) {
	var orders []*groupbuy.Order
	var names map[string]string
	err := r.snapshot(ctx, func(tx *gorm.DB) error {
		gb, err := getGroupBuy(tx, groupBuyID)
		if err != nil {
			return err
		}
		ordered, err := hasOrder(tx, groupBuyID, userID)
		if err != nil {
			return err
		}
		bundles, err := pick(gb, ordered)
		if err != nil {
			return err
		}
		orders, names, err = bundlePeople(tx, groupBuyID, bundles)
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	return orders, names, nil
}

// bundlePeople loads the orders of the owners and claimers of these bundles,
// and the owners' names by user ID, in a fixed number of queries.
func bundlePeople(db *gorm.DB, groupBuyID string, bundles []*groupbuy.Bundle) ([]*groupbuy.Order, map[string]string, error) {
	if len(bundles) == 0 {
		return nil, nil, nil
	}
	bundleIDs := make([]string, len(bundles))
	for i, b := range bundles {
		bundleIDs[i] = b.ID
	}
	var models []*model.Order
	if err := withOrderDetails(db).Where(`group_buy_id = ?
		AND (id IN (SELECT order_id FROM order_items WHERE bundle_id IN ?)
			OR user_id IN (SELECT owner_id FROM bundles WHERE id IN ?))`, groupBuyID, bundleIDs, bundleIDs).
		Find(&models).Error; err != nil {
		return nil, nil, err
	}
	orders, err := withPayments(db, models)
	if err != nil {
		return nil, nil, err
	}
	var owners []struct{ ID, DisplayName string }
	if err := db.Raw(`SELECT id, display_name FROM users WHERE id IN (SELECT owner_id FROM bundles WHERE id IN ?)`,
		bundleIDs).Scan(&owners).Error; err != nil {
		return nil, nil, err
	}
	names := make(map[string]string, len(owners))
	for _, u := range owners {
		names[u.ID] = u.DisplayName
	}
	return orders, names, nil
}

// DueSettlements: see groupbuy.Repository. There is no time window: a host
// that was off catches up.
func (r *GroupBuyRepository) DueSettlements(ctx context.Context, now time.Time) ([]string, error) {
	var ids []string
	err := r.db.WithContext(ctx).Raw(`SELECT DISTINCT p.group_buy_id
		FROM bundles b JOIN products p ON p.id = b.product_id JOIN group_buys g ON g.id = p.group_buy_id
		WHERE b.settled_at IS NULL AND b.failed_at IS NULL
		AND (g.status IN ('closed', 'archived') OR (g.status = 'open' AND g.deadline <= ?))
		ORDER BY 1`, now).Scan(&ids).Error
	return ids, err
}

// SettleDue: see groupbuy.Repository. FOR SHARE is enough: only a change of
// status or deadline, which takes the row FOR UPDATE, alters whether to
// settle, and two settlements queue on the spec rows. It is never upgraded.
func (r *GroupBuyRepository) SettleDue(ctx context.Context, groupBuyID string, now time.Time, notices groupbuy.SettleNotices) ([]groupbuy.SettledBundle, error) {
	var out []groupbuy.SettledBundle
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var locked []string
		if err := tx.Raw(`SELECT id FROM group_buys WHERE id = ? FOR SHARE`, groupBuyID).Scan(&locked).Error; err != nil {
			return err
		}
		if len(locked) == 0 {
			return nil // deleted meanwhile
		}
		gb, err := getGroupBuy(tx, groupBuyID)
		if err != nil {
			return err
		}
		at, due := gb.SettleAt(now)
		if !due {
			return nil // reopened meanwhile
		}
		if out, err = settleAll(tx, groupBuyID, at, now); err != nil {
			return err
		}
		// The outbox is the last lock layer.
		return writeNotifications(tx, notices(out))
	})
	if err != nil {
		return nil, txError(err)
	}
	return out, nil
}

// lockWholeProducts locks every spec of the products, by ID (algorithms.md,
// layer 3), which holds every bundle of theirs still.
func lockWholeProducts(tx *gorm.DB, groupBuyID string, productIDs []string) error {
	ids, err := bundleSpecIDs(tx, groupBuyID, productIDs)
	if err != nil {
		return err
	}
	var rows []string
	if err := tx.Raw(`SELECT id FROM product_specs WHERE id IN ? ORDER BY id FOR UPDATE`, ids).Scan(&rows).Error; err != nil {
		return err
	}
	locked := make(map[string]*groupbuy.LockedSpec, len(rows))
	for _, id := range rows {
		locked[id] = &groupbuy.LockedSpec{}
	}
	return checkWholeProducts(tx, groupBuyID, productIDs, locked)
}

// lockOrdersOf locks the orders of these members in the group buy, in one
// statement by ID (layer 4), and returns their IDs by member.
func lockOrdersOf(tx *gorm.DB, groupBuyID string, userIDs []string) (map[string]string, error) {
	var rows []struct{ ID, UserID string }
	if err := tx.Raw(`SELECT id, user_id FROM orders WHERE group_buy_id = ? AND user_id IN ? ORDER BY id FOR UPDATE`,
		groupBuyID, userIDs).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		out[r.UserID] = r.ID
	}
	return out, nil
}

// settleAll settles every live, unsettled bundle of the group buy; see
// settle.
func settleAll(tx *gorm.DB, groupBuyID string, at, now time.Time) ([]groupbuy.SettledBundle, error) {
	return settle(tx, groupBuyID, nil, at, now)
}

// settleOnly settles those of the named bundles that are live and unsettled;
// see settle. No ids is nothing to do. The answer lists the ones it settled,
// for the caller to compare with what it asked for.
func settleOnly(tx *gorm.DB, groupBuyID string, ids []string, at, now time.Time) ([]groupbuy.SettledBundle, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	only := make([]string, len(ids))
	for i, id := range ids {
		only[i] = strings.ToLower(id)
	}
	return settle(tx, groupBuyID, only, at, now)
}

// settle is A-23's steps for the live, unsettled bundles of the group buy,
// those in only unless it is nil; call it through settleAll or settleOnly.
// It locks all specs of their products in one statement by ID, then their
// owners' orders in one statement by ID. A caller that will touch other
// orders in the same transaction first locks all those specs in one statement
// by ID and then every order it will touch, the owners' included, in one
// statement by ID, FOR UPDATE; otherwise it takes orders in two batches and
// can deadlock with ConfirmCostShare, which locks orders and no spec. Every
// piece nobody claimed becomes a line of the
// owner's order. The caller holds the group buy row and has decided that they
// are to be settled. Running it again, or twice at once, changes nothing:
// what is left to do is read again under the spec locks. No limit of the
// owner's is checked (BD-30).
func settle(tx *gorm.DB, groupBuyID string, only []string, at, now time.Time) ([]groupbuy.SettledBundle, error) {
	query := `SELECT DISTINCT b.product_id FROM bundles b JOIN products p ON p.id = b.product_id
		WHERE p.group_buy_id = @gb AND b.settled_at IS NULL AND b.failed_at IS NULL`
	args := map[string]any{"gb": groupBuyID}
	if only != nil {
		query += ` AND b.id IN @only`
		args["only"] = only
	}
	var productIDs []string
	if err := tx.Raw(query, args).Scan(&productIDs).Error; err != nil || len(productIDs) == 0 {
		return nil, err
	}
	if err := lockWholeProducts(tx, groupBuyID, productIDs); err != nil {
		return nil, err
	}
	// Read under the locks: what is claimed, the prices, and which bundles
	// another settlement has done while this waited.
	gb, err := getGroupBuy(tx, groupBuyID)
	if err != nil {
		return nil, err
	}
	type unsettled struct {
		p *groupbuy.Product
		b *groupbuy.Bundle
	}
	var due []unsettled
	var owners, bundleIDs []string
	for _, p := range gb.Products {
		if !slices.Contains(productIDs, p.ID) {
			continue
		}
		for _, b := range p.Bundles {
			if b.SettledAt == nil && b.FailedAt == nil && (only == nil || slices.Contains(only, b.ID)) {
				due = append(due, unsettled{p, b})
				owners = append(owners, b.OwnerID)
				bundleIDs = append(bundleIDs, b.ID)
			}
		}
	}
	if len(due) == 0 {
		return nil, nil
	}

	orderIDs, err := lockOrdersOf(tx, groupBuyID, owners)
	if err != nil {
		return nil, err
	}
	var models []*model.Order
	if err := withOrderDetails(tx).Where("id IN ?", slices.Collect(maps.Values(orderIDs))).Find(&models).Error; err != nil {
		return nil, err
	}
	orders, err := withPayments(tx, models)
	if err != nil {
		return nil, err
	}
	byOwner := make(map[string]*groupbuy.Order, len(orders))
	for _, o := range orders {
		byOwner[o.UserID] = o
	}

	out := make([]groupbuy.SettledBundle, 0, len(due))
	var grew []string
	var rows []*model.OrderItem
	for _, d := range due {
		o := byOwner[d.b.OwnerID]
		if o == nil {
			// An owner always has an order: nothing is skipped quietly.
			return nil, fmt.Errorf("bundle %s: its owner has no order in group buy %s", d.b.ID, groupBuyID)
		}
		lines, err := gb.FallenLines(o, d.p, d.b)
		if err != nil {
			return nil, err
		}
		orderedAt := at
		if d.b.CreatedAt.After(orderedAt) {
			orderedAt = d.b.CreatedAt
		}
		settled := groupbuy.SettledBundle{BundleID: d.b.ID, OrderID: o.ID, OwnerID: o.UserID}
		for _, it := range lines {
			it.ID, it.OrderID, it.BundleID = uuid.NewString(), o.ID, d.b.ID
			it.BundleFallback, it.OrderedAt = true, orderedAt
			rows = append(rows, model.FromDomainOrderItem(it))
			settled.Pieces += it.Quantity
		}
		if settled.Pieces > 0 {
			grew = append(grew, o.ID)
		}
		out = append(out, settled)
	}
	if len(rows) > 0 {
		if err := tx.CreateInBatches(rows, 500).Error; err != nil {
			return nil, err
		}
	}
	res := tx.Exec(`UPDATE bundles SET settled_at = ? WHERE id IN ? AND settled_at IS NULL AND failed_at IS NULL`, now, bundleIDs)
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected != int64(len(bundleIDs)) {
		return nil, conflict()
	}
	if len(grew) > 0 {
		if err := tx.Exec(`UPDATE orders SET updated_at = ? WHERE id IN ?`, now, grew).Error; err != nil {
			return nil, err
		}
	}
	return out, nil
}

// takenBackSQL lists the bundles a reopening undoes the settling of: settled,
// not ordered, not failed, of an owner who is still there (BD-34).
const takenBackSQL = `SELECT b.id, b.product_id, b.owner_id FROM bundles b
	JOIN products p ON p.id = b.product_id JOIN users u ON u.id = b.owner_id
	WHERE p.group_buy_id = ? AND b.settled_at IS NOT NULL AND b.ordered_at IS NULL AND b.failed_at IS NULL
	AND u.deleted_at IS NULL ORDER BY b.id`

type takenBack struct{ ID, ProductID, OwnerID string }

// takeBackFallen deletes what fell to the owners of the bundles not yet
// ordered and leaves those unsettled (A-23). The caller holds the group buy
// row FOR UPDATE. Confirmed cost shares stay (CO-04).
func takeBackFallen(tx *gorm.DB, groupBuyID string, now time.Time) error {
	var rows []takenBack
	if err := tx.Raw(takenBackSQL, groupBuyID).Scan(&rows).Error; err != nil || len(rows) == 0 {
		return err
	}
	var productIDs []string
	for _, r := range rows {
		productIDs = append(productIDs, r.ProductID)
	}
	slices.Sort(productIDs)
	if err := lockWholeProducts(tx, groupBuyID, slices.Compact(productIDs)); err != nil {
		return err
	}
	rows = nil
	if err := tx.Raw(takenBackSQL, groupBuyID).Scan(&rows).Error; err != nil || len(rows) == 0 {
		return err
	}
	var bundleIDs, owners []string
	for _, r := range rows {
		bundleIDs = append(bundleIDs, r.ID)
		owners = append(owners, r.OwnerID)
	}
	if _, err := lockOrdersOf(tx, groupBuyID, owners); err != nil {
		return err
	}
	var fallen int64
	if err := tx.Raw(`SELECT count(*) FROM order_items WHERE bundle_id IN ? AND bundle_fallback`, bundleIDs).Scan(&fallen).Error; err != nil {
		return err
	}
	var shrunk []string
	if err := tx.Raw(`DELETE FROM order_items WHERE bundle_id IN ? AND bundle_fallback AND status = 'unordered'
		RETURNING order_id`, bundleIDs).Scan(&shrunk).Error; err != nil {
		return err
	}
	if int64(len(shrunk)) != fallen {
		return conflict()
	}
	res := tx.Exec(`UPDATE bundles SET settled_at = NULL
		WHERE id IN ? AND settled_at IS NOT NULL AND ordered_at IS NULL AND failed_at IS NULL`, bundleIDs)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != int64(len(bundleIDs)) {
		return conflict()
	}
	if len(shrunk) > 0 {
		return tx.Exec(`UPDATE orders SET updated_at = ? WHERE id IN ?`, now, shrunk).Error
	}
	return nil
}
