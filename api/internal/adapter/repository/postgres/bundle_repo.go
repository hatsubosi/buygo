package postgres

import (
	"context"
	"time"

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
