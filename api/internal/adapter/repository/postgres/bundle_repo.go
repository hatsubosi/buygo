package postgres

import (
	"context"
	"time"

	"github.com/shopspring/decimal"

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
