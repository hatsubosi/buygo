package postgres

import (
	"context"
	"fmt"
	"slices"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

// fillOrderedQuantities sets every spec's OrderedQuantity from the group
// buys' order items that have not failed, in one query for all of them
// (A-4's sum).
func fillOrderedQuantities(db *gorm.DB, gbs ...*groupbuy.GroupBuy) error {
	if len(gbs) == 0 {
		return nil
	}
	ids := make([]string, 0, len(gbs))
	for _, gb := range gbs {
		ids = append(ids, gb.ID)
	}
	var rows []struct {
		SpecID string
		Total  int
	}
	err := db.Raw(`SELECT oi.spec_id, SUM(oi.quantity) AS total
		FROM order_items oi JOIN product_specs s ON s.id = oi.spec_id JOIN products p ON p.id = s.product_id
		WHERE p.group_buy_id IN ? AND oi.status <> ?
		GROUP BY oi.spec_id`, ids, string(groupbuy.OrderItemStatusFailed)).Scan(&rows).Error
	if err != nil {
		return err
	}
	ordered := make(map[string]int, len(rows))
	for _, r := range rows {
		ordered[r.SpecID] = r.Total
	}
	for _, gb := range gbs {
		for _, p := range gb.Products {
			for _, sp := range p.Specs {
				sp.OrderedQuantity = ordered[sp.ID]
			}
		}
	}
	return nil
}

// productTx answers ProductTx inside UpdateProduct and DeleteProduct.
type productTx struct {
	tx        *gorm.DB
	productID string
}

func (p productTx) ReferencedSpecs() (map[string]bool, error) {
	var ids []string
	err := p.tx.Raw(`SELECT DISTINCT oi.spec_id FROM order_items oi JOIN product_specs s ON s.id = oi.spec_id
		WHERE s.product_id = ?`, p.productID).Scan(&ids).Error
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

func (p productTx) Referenced() (bool, error) {
	var exists bool
	err := p.tx.Raw(`SELECT EXISTS (SELECT 1 FROM order_items
		WHERE product_id = @id OR spec_id IN (SELECT id FROM product_specs WHERE product_id = @id))`,
		map[string]any{"id": p.productID}).Scan(&exists).Error
	return exists, err
}

func (p productTx) BundleCounts() (all, live int, err error) {
	var n struct{ Total, Live int }
	err = p.tx.Raw(`SELECT count(*) AS total, count(*) FILTER (WHERE failed_at IS NULL) AS live
		FROM bundles WHERE product_id = ?`, p.productID).Scan(&n).Error
	return n.Total, n.Live, err
}

// hasBundles is read with the group buy row held FOR UPDATE, and a bundle is
// opened holding it FOR SHARE, so none arrives meanwhile.
func hasBundles(tx *gorm.DB, groupBuyID string) (bool, error) {
	var exists bool
	err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM bundles b JOIN products p ON p.id = b.product_id
		WHERE p.group_buy_id = ?)`, groupBuyID).Scan(&exists).Error
	return exists, err
}

// findProduct is the product in a loaded group buy; domainerr.ErrNotFound if
// it is not there.
func findProduct(gb *groupbuy.GroupBuy, productID string) (*groupbuy.Product, error) {
	for _, p := range gb.Products {
		if p.ID == productID {
			return p, nil
		}
	}
	return nil, domainerr.ErrNotFound
}

// lockProduct takes the locks of a product write in the order of
// algorithms.md: the group buy row FOR SHARE, then the product's spec rows
// FOR UPDATE by ID. It loads both afterwards, so what it returns is current;
// a conflict when the product by then has a spec that was not locked, so a
// write that goes on holds the lock of every spec it sees.
func lockProduct(tx *gorm.DB, productID string) (*groupbuy.GroupBuy, *groupbuy.Product, error) {
	var gbIDs []string
	if err := tx.Raw(`SELECT group_buy_id FROM products WHERE id = ?`, productID).Scan(&gbIDs).Error; err != nil {
		return nil, nil, err
	}
	if len(gbIDs) == 0 {
		return nil, nil, domainerr.ErrNotFound
	}
	var locked []string
	if err := tx.Raw(`SELECT id FROM group_buys WHERE id = ? FOR SHARE`, gbIDs[0]).Scan(&locked).Error; err != nil {
		return nil, nil, err
	}
	if len(locked) == 0 {
		return nil, nil, domainerr.ErrNotFound
	}
	var specs []string
	if err := tx.Raw(`SELECT id FROM product_specs WHERE product_id = ? ORDER BY id FOR UPDATE`, productID).Scan(&specs).Error; err != nil {
		return nil, nil, err
	}
	gb, err := getGroupBuy(tx, gbIDs[0])
	if err != nil {
		return nil, nil, err
	}
	// The product may have been deleted between the first read and the locks.
	p, err := findProduct(gb, productID)
	if err != nil {
		return nil, nil, err
	}
	for _, sp := range p.Specs {
		if !slices.Contains(specs, sp.ID) {
			return nil, nil, conflict() // added while this waited, so not locked
		}
	}
	return gb, p, nil
}

// referencedErr turns a foreign key violation (an order item that still
// points at a row) into FailedPrecondition, as algorithms.md asks.
func referencedErr(err error) error {
	if isForeignKeyViolation(err) {
		return fmt.Errorf("%w: 已經有訂單明細參照，不能刪除", domainerr.ErrFailedPrecondition)
	}
	return err
}

// exactlyOne is rule 2 of algorithms.md: a write that changed another number
// of rows than expected means the data moved under us.
func exactlyOne(res *gorm.DB, want int64) error {
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != want {
		return fmt.Errorf("%w: 商品剛被別人改過，請重新整理", domainerr.ErrFailedPrecondition)
	}
	return nil
}

func (r *GroupBuyRepository) CreateProduct(ctx context.Context, groupBuyID string, build func(current *groupbuy.GroupBuy) (*groupbuy.Product, error)) (*groupbuy.Product, error) {
	var stored *groupbuy.Product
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
		p, err := build(gb)
		if err != nil {
			return err
		}
		if err := tx.Raw(`SELECT COALESCE(MAX(sort_order) + 1, 0) FROM products WHERE group_buy_id = ? AND proposed_by IS NULL`, groupBuyID).Scan(&p.SortOrder).Error; err != nil {
			return err
		}
		if err := tx.Create(model.FromDomainProduct(p)).Error; err != nil {
			return err
		}
		if gb, err = getGroupBuy(tx, groupBuyID); err != nil {
			return err
		}
		stored, err = findProduct(gb, p.ID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return stored, nil
}

func (r *GroupBuyRepository) CreateProducts(ctx context.Context, groupBuyID string, build func(current *groupbuy.GroupBuy) ([]*groupbuy.Product, bool, error)) ([]*groupbuy.Product, error) {
	var stored []*groupbuy.Product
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
		ps, write, err := build(gb)
		if err != nil || !write || len(ps) == 0 {
			return err
		}
		var next int
		if err := tx.Raw(`SELECT COALESCE(MAX(sort_order) + 1, 0) FROM products WHERE group_buy_id = ? AND proposed_by IS NULL`, groupBuyID).Scan(&next).Error; err != nil {
			return err
		}
		for i, p := range ps {
			p.SortOrder = next + i
			if err := tx.Create(model.FromDomainProduct(p)).Error; err != nil {
				return err
			}
		}
		if gb, err = getGroupBuy(tx, groupBuyID); err != nil {
			return err
		}
		for _, p := range ps {
			sp, err := findProduct(gb, p.ID)
			if err != nil {
				return err
			}
			stored = append(stored, sp)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return stored, nil
}

func (r *GroupBuyRepository) UpdateProduct(ctx context.Context, productID string, change func(tx groupbuy.ProductTx, gb *groupbuy.GroupBuy, current *groupbuy.Product) (*groupbuy.Product, error)) (*groupbuy.Product, error) {
	var stored *groupbuy.Product
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		gb, cur, err := lockProduct(tx, productID)
		if err != nil {
			return err
		}
		p, err := change(productTx{tx: tx, productID: productID}, gb, cur)
		if err != nil {
			return err
		}
		m := model.FromDomainProduct(p)
		res := tx.Model(&model.Product{}).Where("id = ? AND group_buy_id = ?", cur.ID, cur.GroupBuyID).
			Select("name", "description", "image_key", "external_image_url", "source_url", "price_original",
				"exchange_rate", "rounding_method", "rounding_digit", "price_final", "vip_price_final", "sort_order",
				"bundle_opening", "bundle_max").
			UpdateColumns(m)
		if err := exactlyOne(res, 1); err != nil {
			return err
		}

		kept := map[string]bool{}
		for _, sp := range p.Specs {
			kept[sp.ID] = true
		}
		var gone []string
		for _, sp := range cur.Specs {
			if !kept[sp.ID] {
				gone = append(gone, sp.ID)
			}
		}
		if len(gone) > 0 {
			res := tx.Exec(`DELETE FROM product_specs WHERE product_id = ? AND id IN ?`, cur.ID, gone)
			if err := exactlyOne(res, int64(len(gone))); err != nil {
				return referencedErr(err)
			}
		}
		existing := map[string]bool{}
		for _, sp := range cur.Specs {
			existing[sp.ID] = true
		}
		for _, sp := range p.Specs {
			row := model.FromDomainProductSpec(sp)
			if !existing[sp.ID] {
				if err := tx.Create(row).Error; err != nil {
					return err
				}
				continue
			}
			res := tx.Model(&model.ProductSpec{}).Where("id = ? AND product_id = ?", sp.ID, cur.ID).
				Select("name", "is_default", "max_quantity", "per_person_limit", "image_key",
					"external_image_url", "source_url", "price_original", "price_final", "vip_price_final",
					"proxy_fee_final", "vip_proxy_fee_final", "sort_order", "bundle_quantity").
				UpdateColumns(row)
			if err := exactlyOne(res, 1); err != nil {
				return err
			}
		}

		if gb, err = getGroupBuy(tx, cur.GroupBuyID); err != nil {
			return err
		}
		stored, err = findProduct(gb, productID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return stored, nil
}

func (r *GroupBuyRepository) DeleteProduct(ctx context.Context, productID string, check func(tx groupbuy.ProductTx, gb *groupbuy.GroupBuy, current *groupbuy.Product) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		gb, cur, err := lockProduct(tx, productID)
		if err != nil {
			return err
		}
		if err := check(productTx{tx: tx, productID: productID}, gb, cur); err != nil {
			return err
		}
		// The specs go with it (ON DELETE CASCADE).
		res := tx.Exec(`DELETE FROM products WHERE id = ? AND group_buy_id = ?`, cur.ID, cur.GroupBuyID)
		return referencedErr(exactlyOne(res, 1))
	})
}
