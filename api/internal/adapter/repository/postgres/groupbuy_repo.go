package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

type GroupBuyRepository struct {
	db *gorm.DB
}

func NewGroupBuyRepository(db *gorm.DB) *GroupBuyRepository {
	return &GroupBuyRepository{db: db}
}

// legacyFailedItemStatus is order_items.status for a failed item in the
// pre-stage-3 shape of the table (groupbuy.OrderItemStatusFailed).
const legacyFailedItemStatus = int(groupbuy.OrderItemStatusFailed)

// GroupBuy Core

// Create stores the group buy, its pickup options and its managers.
func (r *GroupBuyRepository) Create(ctx context.Context, gb *groupbuy.GroupBuy) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		m := model.FromDomainGroupBuy(gb)
		if err := tx.Omit("Creator", "Managers", "Products").Create(m).Error; err != nil {
			return err
		}
		if len(gb.ManagerIDs) > 0 {
			var managers []*model.User
			for _, id := range gb.ManagerIDs {
				managers = append(managers, &model.User{ID: id})
			}
			if err := tx.Model(m).Omit("Managers.*").Association("Managers").Replace(managers); err != nil {
				return err
			}
		}
		for _, p := range gb.Products {
			pm := model.FromDomainProduct(p)
			pm.GroupBuyID = gb.ID
			if err := tx.Create(pm).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

// withDetails preloads what a group buy response shows, in display order.
func withDetails(q *gorm.DB) *gorm.DB {
	return q.
		Preload("Creator").
		Preload("Managers", func(db *gorm.DB) *gorm.DB { return db.Order("users.id") }).
		Preload("PickupOptions", func(db *gorm.DB) *gorm.DB {
			return db.Order("CASE type WHEN 'self' THEN 1 WHEN 'home' THEN 2 ELSE 3 END")
		}).
		Preload("Products", func(db *gorm.DB) *gorm.DB { return db.Order("sort_order, id") }).
		Preload("Products.Specs", func(db *gorm.DB) *gorm.DB { return db.Order("sort_order, id") })
}

func (r *GroupBuyRepository) GetByID(ctx context.Context, id string) (*groupbuy.GroupBuy, error) {
	return getGroupBuy(r.db.WithContext(ctx), id)
}

func getGroupBuy(db *gorm.DB, id string) (*groupbuy.GroupBuy, error) {
	var m model.GroupBuy
	if err := withDetails(db).First(&m, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domainerr.ErrNotFound
		}
		return nil, err
	}
	return m.ToDomain(), nil
}

// loadInOrder loads the group buys with these IDs, keeping the order of ids.
func (r *GroupBuyRepository) loadInOrder(ctx context.Context, ids []string) ([]*groupbuy.GroupBuy, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var models []*model.GroupBuy
	if err := withDetails(r.db.WithContext(ctx)).Where("id IN ?", ids).Find(&models).Error; err != nil {
		return nil, err
	}
	byID := make(map[string]*model.GroupBuy, len(models))
	for _, m := range models {
		byID[m.ID] = m
	}
	res := make([]*groupbuy.GroupBuy, 0, len(ids))
	for _, id := range ids {
		if m, ok := byID[id]; ok {
			res = append(res, m.ToDomain())
		}
	}
	return res, nil
}

// effectivelyOpen is true for a row that is open at :now (A-1).
const effectivelyOpen = `(status = 'open' AND (deadline IS NULL OR deadline > @now))`

// ListPublic lists effectively open and closed group buys in the order of
// A-15: open ones with a deadline by nearest deadline, open ones without by
// newest; then closed ones by most recent deadline, those without a deadline
// last by newest; ties by id.
func (r *GroupBuyRepository) ListPublic(ctx context.Context, now time.Time, limit, offset int) ([]*groupbuy.GroupBuy, int, error) {
	where := `status IN ('open', 'closed')`
	args := map[string]any{"now": now, "limit": limit, "offset": offset}
	var total int64
	if err := r.db.WithContext(ctx).Raw(`SELECT count(*) FROM group_buys WHERE ` + where).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	var ids []string
	if err := r.db.WithContext(ctx).Raw(`
		SELECT id FROM group_buys WHERE `+where+`
		ORDER BY
			CASE WHEN `+effectivelyOpen+` THEN 0 ELSE 1 END,
			CASE WHEN `+effectivelyOpen+` AND deadline IS NULL THEN 1 ELSE 0 END,
			CASE WHEN `+effectivelyOpen+` THEN deadline END ASC,
			CASE WHEN NOT `+effectivelyOpen+` AND deadline IS NULL THEN 1 ELSE 0 END,
			CASE WHEN NOT `+effectivelyOpen+` THEN deadline END DESC,
			created_at DESC,
			id
		LIMIT @limit OFFSET @offset`, args).Scan(&ids).Error; err != nil {
		return nil, 0, err
	}
	gbs, err := r.loadInOrder(ctx, ids)
	return gbs, int(total), err
}

// ListManaged lists the group buys userID created or manages, newest first,
// with their order counts (A-15).
func (r *GroupBuyRepository) ListManaged(ctx context.Context, userID string, includeArchived bool, limit, offset int) ([]*groupbuy.ManagedGroupBuy, int, error) {
	where := `(g.creator_id = @user OR g.id IN (SELECT group_buy_id FROM group_buy_managers WHERE user_id = @user))`
	if !includeArchived {
		where += ` AND g.status <> 'archived'`
	}
	args := map[string]any{"user": userID, "limit": limit, "offset": offset, "failed": legacyFailedItemStatus}
	var total int64
	if err := r.db.WithContext(ctx).Raw(`SELECT count(*) FROM group_buys g WHERE `+where, args).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []struct {
		ID           string
		OrderCount   int
		ItemQuantity int
	}
	if err := r.db.WithContext(ctx).Raw(`
		SELECT g.id,
			(SELECT count(*) FROM orders o WHERE o.group_buy_id = g.id) AS order_count,
			(SELECT COALESCE(sum(oi.quantity), 0) FROM order_items oi JOIN orders o ON o.id = oi.order_id
			 WHERE o.group_buy_id = g.id AND oi.status <> @failed) AS item_quantity
		FROM group_buys g WHERE `+where+`
		ORDER BY g.created_at DESC, g.id
		LIMIT @limit OFFSET @offset`, args).Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	gbs, err := r.loadInOrder(ctx, ids)
	if err != nil {
		return nil, 0, err
	}
	res := make([]*groupbuy.ManagedGroupBuy, 0, len(gbs))
	for i, gb := range gbs {
		res = append(res, &groupbuy.ManagedGroupBuy{GroupBuy: gb, OrderCount: rows[i].OrderCount, ItemQuantity: rows[i].ItemQuantity})
	}
	return res, int(total), nil
}

// ListAll lists every group buy whose title contains query, newest first.
func (r *GroupBuyRepository) ListAll(ctx context.Context, query string, limit, offset int) ([]*groupbuy.GroupBuy, int, error) {
	where := `TRUE`
	args := map[string]any{"limit": limit, "offset": offset}
	// A named-argument map is only accepted by SQL that names an argument.
	var countArgs []any
	if query != "" {
		where = `title ILIKE @pattern ESCAPE '\'`
		args["pattern"] = "%" + escapeLike(query) + "%"
		countArgs = append(countArgs, map[string]any{"pattern": args["pattern"]})
	}
	var total int64
	if err := r.db.WithContext(ctx).Raw(`SELECT count(*) FROM group_buys WHERE `+where, countArgs...).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	var ids []string
	if err := r.db.WithContext(ctx).Raw(`SELECT id FROM group_buys WHERE `+where+`
		ORDER BY created_at DESC, id LIMIT @limit OFFSET @offset`, args).Scan(&ids).Error; err != nil {
		return nil, 0, err
	}
	gbs, err := r.loadInOrder(ctx, ids)
	return gbs, int(total), err
}

// settingsTx answers the UpdateSettings checks inside its transaction.
type settingsTx struct {
	tx *gorm.DB
	id string
}

func (s settingsTx) HasOrderItems() (bool, error) {
	var exists bool
	err := s.tx.Raw(`SELECT EXISTS (SELECT 1 FROM order_items oi JOIN orders o ON o.id = oi.order_id
		WHERE o.group_buy_id = ?)`, s.id).Scan(&exists).Error
	return exists, err
}

// CountOrdersWithPickup counts the orders that chose the pickup type. Until
// work item 3-1 gives orders a pickup_type column, an order's choice is its
// shipping_method_id, the ID of one of the group buy's pickup options.
func (s settingsTx) CountOrdersWithPickup(t groupbuy.PickupType) (int, error) {
	var n int64
	err := s.tx.Raw(`SELECT count(*) FROM orders o JOIN pickup_options p ON p.id = o.shipping_method_id
		WHERE o.group_buy_id = ? AND p.group_buy_id = ? AND p.type = ?`, s.id, s.id, model.PickupTypeText(t)).Scan(&n).Error
	return int(n), err
}

// UpdateSettings locks the group buy row, lets change decide, and writes the
// settings, the pickup options (one row per type, keeping its ID) and the
// products' final prices.
func (r *GroupBuyRepository) UpdateSettings(ctx context.Context, id string, change func(tx groupbuy.SettingsTx, current *groupbuy.GroupBuy) (*groupbuy.GroupBuy, error)) (*groupbuy.GroupBuy, error) {
	var updated *groupbuy.GroupBuy
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var locked []string
		if err := tx.Raw(`SELECT id FROM group_buys WHERE id = ? FOR UPDATE`, id).Scan(&locked).Error; err != nil {
			return err
		}
		if len(locked) == 0 {
			return domainerr.ErrNotFound
		}
		current, err := getGroupBuy(tx, id)
		if err != nil {
			return err
		}
		next, err := change(settingsTx{tx: tx, id: id}, current)
		if err != nil {
			return err
		}

		m := model.FromDomainGroupBuy(next)
		if err := tx.Model(&model.GroupBuy{ID: id}).
			Select("Title", "Description", "CoverImageKey", "Deadline", "SourceCurrency", "ExchangeRate",
				"ActualExchangeRate", "RoundingMethod", "RoundingDigit", "PricingMode", "NoticeText",
				"ExpectedArrivalText", "PickupTiming", "PaymentTiming", "PaymentTimingChangedAt",
				"PaymentCashEnabled", "PaymentTransferEnabled", "TransferInstructions", "UpdatedAt").
			// UpdateColumns, not Updates: Updates stamps updated_at with the
			// wall clock instead of the service's clock.
			UpdateColumns(m).Error; err != nil {
			return err
		}

		keep := make([]string, 0, len(m.PickupOptions))
		for _, o := range m.PickupOptions {
			keep = append(keep, o.ID)
		}
		drop := tx.Where("group_buy_id = ?", id)
		if len(keep) > 0 {
			drop = drop.Where("id NOT IN ?", keep)
		}
		if err := drop.Delete(&model.PickupOption{}).Error; err != nil {
			return err
		}
		for _, o := range m.PickupOptions {
			if err := tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "id"}},
				DoUpdates: clause.AssignmentColumns([]string{"fee", "info_mode", "external_url", "note"}),
			}).Create(o).Error; err != nil {
				return err
			}
		}

		for _, p := range next.Products {
			if err := tx.Exec(`UPDATE products SET price_final = ? WHERE id = ? AND group_buy_id = ?`,
				p.PriceFinal, p.ID, id).Error; err != nil {
				return err
			}
		}

		updated, err = getGroupBuy(tx, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

// lifecycleTx answers the status and delete checks inside their transaction.
type lifecycleTx struct {
	tx *gorm.DB
	id string
}

func (l lifecycleTx) CountOrders() (int, error) {
	var n int64
	err := l.tx.Raw(`SELECT count(*) FROM orders WHERE group_buy_id = ?`, l.id).Scan(&n).Error
	return int(n), err
}

// pgForeignKeyViolation is the PostgreSQL error code for a foreign key that
// still points at a deleted row (or at a row that does not exist).
const pgForeignKeyViolation = "23503"

func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == pgForeignKeyViolation
}

// lockGroupBuy takes the group buy row FOR UPDATE and loads it with its
// details; domainerr.ErrNotFound if it does not exist.
func lockGroupBuy(tx *gorm.DB, id string) (*groupbuy.GroupBuy, error) {
	var locked []string
	if err := tx.Raw(`SELECT id FROM group_buys WHERE id = ? FOR UPDATE`, id).Scan(&locked).Error; err != nil {
		return nil, err
	}
	if len(locked) == 0 {
		return nil, domainerr.ErrNotFound
	}
	return getGroupBuy(tx, id)
}

// UpdateStatus locks the group buy row, lets change decide, and writes the
// status, the deadline and updated_at.
func (r *GroupBuyRepository) UpdateStatus(ctx context.Context, id string, change func(tx groupbuy.LifecycleTx, current *groupbuy.GroupBuy) (*groupbuy.GroupBuy, error)) (*groupbuy.GroupBuy, error) {
	var updated *groupbuy.GroupBuy
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		current, err := lockGroupBuy(tx, id)
		if err != nil {
			return err
		}
		next, err := change(lifecycleTx{tx: tx, id: id}, current)
		if err != nil {
			return err
		}
		if err := tx.Model(&model.GroupBuy{ID: id}).
			Select("Status", "Deadline", "UpdatedAt").
			// UpdateColumns keeps GORM from stamping updated_at with the real
			// clock; the service passes the clock's now.
			UpdateColumns(model.FromDomainGroupBuy(next)).Error; err != nil {
			return err
		}
		updated, err = getGroupBuy(tx, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

// Delete locks the group buy row, lets check decide, and deletes the row.
// The pickup options, products (with their specs), managers and invites go
// with it (ON DELETE CASCADE).
func (r *GroupBuyRepository) Delete(ctx context.Context, id string, check func(tx groupbuy.LifecycleTx, current *groupbuy.GroupBuy) error) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		current, err := lockGroupBuy(tx, id)
		if err != nil {
			return err
		}
		if err := check(lifecycleTx{tx: tx, id: id}, current); err != nil {
			return err
		}
		return tx.Exec(`DELETE FROM group_buys WHERE id = ?`, id).Error
	})
	if isForeignKeyViolation(err) {
		return fmt.Errorf("%w: %v", domainerr.ErrFailedPrecondition, err)
	}
	return err
}

// Transfer locks the group buy row, lets check decide, and swaps the creator.
func (r *GroupBuyRepository) Transfer(ctx context.Context, id, newCreatorID string, now time.Time, check func(current *groupbuy.GroupBuy) error) (*groupbuy.GroupBuy, error) {
	var updated *groupbuy.GroupBuy
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		current, err := lockGroupBuy(tx, id)
		if err != nil {
			return err
		}
		if err := check(current); err != nil {
			return err
		}
		var exists bool
		if err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM users WHERE id = ?)`, newCreatorID).Scan(&exists).Error; err != nil {
			return err
		}
		if !exists {
			return domainerr.ErrNotFound
		}
		if err := tx.Exec(`UPDATE group_buys SET creator_id = ?, updated_at = ? WHERE id = ?`,
			newCreatorID, now, id).Error; err != nil {
			return err
		}
		if err := tx.Exec(`INSERT INTO group_buy_managers (group_buy_id, user_id) VALUES (?, ?)
			ON CONFLICT DO NOTHING`, id, current.CreatorID).Error; err != nil {
			return err
		}
		if err := tx.Exec(`DELETE FROM group_buy_managers WHERE group_buy_id = ? AND user_id = ?`,
			id, newCreatorID).Error; err != nil {
			return err
		}
		updated, err = getGroupBuy(tx, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

func (r *GroupBuyRepository) CountOrders(ctx context.Context, groupBuyID string) (int, error) {
	var n int64
	err := r.db.WithContext(ctx).Raw(`SELECT count(*) FROM orders WHERE group_buy_id = ?`, groupBuyID).Scan(&n).Error
	return int(n), err
}

func (r *GroupBuyRepository) HasOrder(ctx context.Context, groupBuyID, userID string) (bool, error) {
	var exists bool
	err := r.db.WithContext(ctx).Raw(`SELECT EXISTS (SELECT 1 FROM orders WHERE group_buy_id = ? AND user_id = ?)`,
		groupBuyID, userID).Scan(&exists).Error
	return exists, err
}

// ListInvites lists the group buy's invites that are not revoked and are
// unexpired or already used, newest first (A-1b).
func (r *GroupBuyRepository) ListInvites(ctx context.Context, groupBuyID string, now time.Time) ([]*groupbuy.ManagerInvite, error) {
	var rows []struct {
		ID        string
		ExpiresAt time.Time
		CreatedAt time.Time
		UsedAt    *time.Time
		UsedBy    *string
	}
	if err := r.db.WithContext(ctx).Raw(`
		SELECT id, expires_at, created_at, used_at, used_by FROM manager_invites
		WHERE group_buy_id = ? AND revoked_at IS NULL AND (expires_at > ? OR used_at IS NOT NULL)
		ORDER BY created_at DESC, id`, groupBuyID, now).Scan(&rows).Error; err != nil {
		return nil, err
	}
	res := make([]*groupbuy.ManagerInvite, 0, len(rows))
	for _, row := range rows {
		inv := &groupbuy.ManagerInvite{ID: row.ID, ExpiresAt: row.ExpiresAt, CreatedAt: row.CreatedAt, UsedAt: row.UsedAt}
		if row.UsedBy != nil {
			var u model.User
			if err := r.db.WithContext(ctx).First(&u, "id = ?", *row.UsedBy).Error; err != nil {
				return nil, err
			}
			inv.UsedBy = u.ToDomain()
		}
		res = append(res, inv)
	}
	return res, nil
}

// Product Methods
func (r *GroupBuyRepository) AddProduct(ctx context.Context, product *groupbuy.Product) error {
	m := model.FromDomainProduct(product)
	return r.db.WithContext(ctx).Create(m).Error
}

func (r *GroupBuyRepository) DeleteProduct(ctx context.Context, groupBuyID, productID string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 1. Check existing orders
		var count int64
		if err := tx.Model(&model.OrderItem{}).
			Joins("JOIN orders ON orders.id = order_items.order_id").
			Where("orders.group_buy_id = ? AND order_items.product_id = ?", groupBuyID, productID).
			Count(&count).Error; err != nil {
			return err
		}

		if count > 0 {
			return errors.New("cannot delete product: existing orders found")
		}

		// 2. Delete the product, only when it belongs to this group buy.
		// Its specs go with it (ON DELETE CASCADE).
		return tx.Where("id = ? AND group_buy_id = ?", productID, groupBuyID).Delete(&model.Product{}).Error
	})
}

// Category Methods

func (r *GroupBuyRepository) CreateCategory(ctx context.Context, c *groupbuy.Category) error {
	m := model.FromDomainCategory(c)
	return r.db.WithContext(ctx).Create(m).Error
}

func (r *GroupBuyRepository) ListCategories(ctx context.Context) ([]*groupbuy.Category, error) {
	var models []*model.Category
	if err := r.db.WithContext(ctx).Find(&models).Error; err != nil {
		return nil, err
	}

	var res []*groupbuy.Category
	for _, m := range models {
		res = append(res, m.ToDomain())
	}
	return res, nil
}
