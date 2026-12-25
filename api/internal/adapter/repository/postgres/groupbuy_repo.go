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
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
)

type GroupBuyRepository struct {
	db *gorm.DB
}

func NewGroupBuyRepository(db *gorm.DB) *GroupBuyRepository {
	return &GroupBuyRepository{db: db}
}

// GroupBuy Core

// Create stores the group buy, its pickup options, its managers and, on its
// VIP list, the creator's 常用 VIP (VP-12). The users are locked first, in one
// pass in ID order (lockUsersForCreate): a creator or manager who deleted
// their account meanwhile is NotFound, as when a manager is added later
// (A-1d), and a favourite who did is left out.
func (r *GroupBuyRepository) Create(ctx context.Context, gb *groupbuy.GroupBuy) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var favorites []string
		if err := tx.Raw(`SELECT user_id FROM favorite_vips WHERE owner_id = ?`, gb.CreatorID).Scan(&favorites).Error; err != nil {
			return err
		}
		live, err := lockUsersForCreate(tx, append([]string{gb.CreatorID}, gb.ManagerIDs...), favorites)
		if err != nil {
			return err
		}
		m := model.FromDomainGroupBuy(gb)
		if err := tx.Omit("Creator", "Managers", "Products").Create(m).Error; err != nil {
			return err
		}
		if err := copyFavoriteVips(tx, gb, live); err != nil {
			return err
		}
		if len(gb.ManagerIDs) > 0 {
			var managers []*model.User
			for _, id := range gb.ManagerIDs {
				managers = append(managers, &model.User{ID: id})
			}
			if err := tx.Model(m).Omit("Managers.*").Association("Managers").Append(managers); err != nil {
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

// copyFavoriteVips puts the creator's 常用 VIP among userIDs, whose user rows
// the caller holds, on the new group buy's VIP list. Their favourite rows are
// locked FOR SHARE (algorithms.md, lock order), so one removed since it was
// first read is left out. The cap of VP-10 (groupbuy.MaxVips) is not counted
// here: a favourite list holds at most user.MaxFavoriteVips, which is below it.
func copyFavoriteVips(tx *gorm.DB, gb *groupbuy.GroupBuy, userIDs []string) error {
	if len(userIDs) == 0 {
		return nil
	}
	var listed []string
	if err := tx.Raw(`SELECT user_id FROM favorite_vips WHERE owner_id = ? AND user_id IN ? FOR SHARE`, gb.CreatorID, userIDs).Scan(&listed).Error; err != nil {
		return err
	}
	for _, id := range listed {
		if err := tx.Exec(`INSERT INTO group_buy_vips (group_buy_id, user_id, created_at) VALUES (?, ?, ?)`,
			gb.ID, id, gb.CreatedAt).Error; err != nil {
			return err
		}
	}
	return nil
}

// withDetails preloads what a group buy response shows, in display order.
func withDetails(q *gorm.DB) *gorm.DB {
	return q.
		Preload("Creator").
		Preload("Managers", func(db *gorm.DB) *gorm.DB { return db.Order("users.id") }).
		Preload("PickupOptions", func(db *gorm.DB) *gorm.DB {
			return db.Order("CASE type WHEN 'self' THEN 1 WHEN 'home' THEN 2 ELSE 3 END")
		}).
		// Listed products first (PX-23); proposed ones, which have no order of
		// their own, by when they were made.
		Preload("Products", func(db *gorm.DB) *gorm.DB {
			return db.Order("(proposed_by IS NOT NULL), sort_order, CASE WHEN proposed_by IS NOT NULL THEN created_at END, id")
		}).
		Preload("Products.Proposer").
		Preload("Products.Specs", func(db *gorm.DB) *gorm.DB { return db.Order("sort_order, id") })
}

func (r *GroupBuyRepository) GetByID(ctx context.Context, id string) (*groupbuy.GroupBuy, error) {
	return getGroupBuy(r.db.WithContext(ctx), id)
}

func getGroupBuy(db *gorm.DB, id string) (*groupbuy.GroupBuy, error) {
	var m model.GroupBuy
	if err := withDetails(db).Select(webhookFlags("group_buys")).First(&m, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domainerr.ErrNotFound
		}
		return nil, err
	}
	gb := m.ToDomain()
	if err := fillOrderedQuantities(db, gb); err != nil {
		return nil, err
	}
	if err := fillBundles(db, gb); err != nil {
		return nil, err
	}
	return gb, nil
}

// getGroupBuys loads the group buys with these IDs, with the same content as
// getGroupBuy, in a fixed number of queries; an ID with no row is left out.
func getGroupBuys(db *gorm.DB, ids []string) (map[string]*groupbuy.GroupBuy, error) {
	out := make(map[string]*groupbuy.GroupBuy, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	var models []*model.GroupBuy
	if err := withDetails(db).Where("id IN ?", ids).Find(&models).Error; err != nil {
		return nil, err
	}
	gbs := make([]*groupbuy.GroupBuy, 0, len(models))
	for _, m := range models {
		gb := m.ToDomain()
		out[gb.ID] = gb
		gbs = append(gbs, gb)
	}
	if err := fillOrderedQuantities(db, gbs...); err != nil {
		return nil, err
	}
	if err := fillBundles(db, gbs...); err != nil {
		return nil, err
	}
	return out, nil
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

// listedOnHome is true for a row the home page may list for any caller: the
// one everyone can see (GB-25, EV-07, HM-04). The lists and the featured pick
// of group buys and of events all carry it.
const listedOnHome = `visibility = 'everyone'`

// ListPublic lists effectively open and closed group buys in the order of
// A-15: open ones with a deadline by nearest deadline, open ones without by
// newest; then closed ones by most recent deadline, those without a deadline
// last by newest; ties by id.
func (r *GroupBuyRepository) ListPublic(ctx context.Context, now time.Time, limit, offset int) ([]*groupbuy.GroupBuy, int, error) {
	where := `status IN ('open', 'closed') AND ` + listedOnHome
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

// GetFeatured returns the first effectively open group buy in ListPublic's
// order (A-15), picked by one query with LIMIT 1; nil when none is open.
func (r *GroupBuyRepository) GetFeatured(ctx context.Context, now time.Time) (*groupbuy.GroupBuy, error) {
	var ids []string
	if err := r.db.WithContext(ctx).Raw(`
		SELECT id FROM group_buys WHERE `+effectivelyOpen+` AND `+listedOnHome+`
		ORDER BY (deadline IS NULL), deadline ASC, created_at DESC, id
		LIMIT 1`, map[string]any{"now": now}).Scan(&ids).Error; err != nil {
		return nil, err
	}
	gbs, err := r.loadInOrder(ctx, ids)
	if err != nil || len(gbs) == 0 {
		return nil, err
	}
	return gbs[0], nil
}

// ListManaged lists the group buys userID created or manages, newest first,
// with their order counts (A-15).
func (r *GroupBuyRepository) ListManaged(ctx context.Context, userID string, includeArchived bool, limit, offset int) ([]*groupbuy.ManagedGroupBuy, int, error) {
	where := `(g.creator_id = @user OR g.id IN (SELECT group_buy_id FROM group_buy_managers WHERE user_id = @user))`
	if !includeArchived {
		where += ` AND g.status <> 'archived'`
	}
	args := map[string]any{"user": userID, "limit": limit, "offset": offset, "failed": string(groupbuy.OrderItemStatusFailed)}
	var total int64
	if err := r.db.WithContext(ctx).Raw(`SELECT count(*) FROM group_buys g WHERE `+where, args).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []struct {
		ID                  string
		OrderCount          int
		ItemQuantity        int
		PendingPaymentCount int
		DeliverableCount    int
		ProposalCount       int
	}
	if err := r.db.WithContext(ctx).Raw(`
		SELECT g.id,
			(SELECT count(*) FROM orders o WHERE o.group_buy_id = g.id) AS order_count,
			(SELECT COALESCE(sum(oi.quantity), 0) FROM order_items oi JOIN orders o ON o.id = oi.order_id
			 WHERE o.group_buy_id = g.id AND oi.status <> @failed) AS item_quantity,
			(SELECT count(*) FROM payments p JOIN orders o ON o.id = p.order_id
			 WHERE o.group_buy_id = g.id AND p.status = 'pending') AS pending_payment_count,
			(SELECT count(*) FROM proposals pr WHERE pr.group_buy_id = g.id AND pr.status = 'pending') AS proposal_count,
			(SELECT count(*) FROM orders o WHERE o.group_buy_id = g.id AND EXISTS
				(SELECT 1 FROM order_items oi WHERE oi.order_id = o.id AND oi.status = 'arrived_domestic')) AS deliverable_count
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
		res = append(res, &groupbuy.ManagedGroupBuy{GroupBuy: gb, OrderCount: rows[i].OrderCount,
			ItemQuantity: rows[i].ItemQuantity, PendingPaymentCount: rows[i].PendingPaymentCount, DeliverableOrderCount: rows[i].DeliverableCount,
			PendingProposalCount: rows[i].ProposalCount})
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
	tx       *gorm.DB
	id       string
	notices  *[]notify.Pending
	takeBack *bool
}

func (s settingsTx) Notify(rows []notify.Pending) { *s.notices = append(*s.notices, rows...) }

// StoreOrders lists the orders that chose a store pickup, by ID.
func (s settingsTx) StoreOrders() ([]*groupbuy.Order, error) {
	var rows []struct{ ID, UserID, PickupExternalURL string }
	if err := s.tx.Raw(`SELECT id, user_id, COALESCE(pickup_external_url, '') AS pickup_external_url FROM orders
		WHERE group_buy_id = ? AND pickup_type = ? ORDER BY id`, s.id,
		model.PickupTypeText(groupbuy.PickupTypeStore)).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]*groupbuy.Order, len(rows))
	for i, r := range rows {
		out[i] = &groupbuy.Order{ID: r.ID, UserID: r.UserID, GroupBuyID: s.id,
			PickupType: groupbuy.PickupTypeStore, PickupExternalURL: r.PickupExternalURL}
	}
	return out, nil
}

func (s settingsTx) TakeBackFallen() { *s.takeBack = true }

func (s settingsTx) HasOrderItems() (bool, error) {
	var exists bool
	err := s.tx.Raw(`SELECT EXISTS (SELECT 1 FROM order_items oi JOIN orders o ON o.id = oi.order_id
		WHERE o.group_buy_id = ?)`, s.id).Scan(&exists).Error
	return exists, err
}

func (s settingsTx) HasBundles() (bool, error) {
	return hasBundles(s.tx, s.id)
}

func (s settingsTx) HasPendingProposals() (bool, error) {
	return hasPendingProposals(s.tx, s.id)
}

// hasPendingProposals is read with the group buy row held FOR UPDATE, and a
// proposal is written holding it FOR SHARE, so none arrives meanwhile.
func hasPendingProposals(tx *gorm.DB, groupBuyID string) (bool, error) {
	var exists bool
	err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM proposals WHERE group_buy_id = ? AND status = 'pending')`, groupBuyID).Scan(&exists).Error
	return exists, err
}

// Costs lists the group buy's costs, oldest first, without their shares.
func (s settingsTx) Costs() ([]*groupbuy.Cost, error) {
	var models []*model.GroupBuyCost
	if err := s.tx.Where("group_buy_id = ?", s.id).Order("created_at, id").Find(&models).Error; err != nil {
		return nil, err
	}
	out := make([]*groupbuy.Cost, len(models))
	for i, m := range models {
		out[i] = m.ToDomain()
	}
	return out, nil
}

// CountOrdersWithPickup counts the orders of the group buy that chose the
// pickup type.
func (s settingsTx) CountOrdersWithPickup(t groupbuy.PickupType) (int, error) {
	var n int64
	err := s.tx.Raw(`SELECT count(*) FROM orders WHERE group_buy_id = ? AND pickup_type = ?`, s.id, model.PickupTypeText(t)).Scan(&n).Error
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
		var notices []notify.Pending
		takeBack := false
		next, err := change(settingsTx{tx: tx, id: id, notices: &notices, takeBack: &takeBack}, current)
		if err != nil {
			return err
		}

		m := model.FromDomainGroupBuy(next)
		if err := tx.Model(&model.GroupBuy{ID: id}).
			Select("Title", "Description", "CoverImageKey", "Deadline", "SourceCurrency", "ExchangeRate",
				"ActualExchangeRate", "RoundingMethod", "RoundingDigit", "PricingMode", "NoticeText",
				"ExpectedArrivalText", "PickupTiming", "PaymentTiming", "PaymentTimingChangedAt",
				"PaymentCashEnabled", "PaymentTransferEnabled", "TransferInstructions", "OrganizerContacts",
				"OrganizerContactVisibility", "Visibility", "ProposalsOpen", "ProposalPendingLimit",
				"ProxyFeeKind", "ProxyFeeAmount", "ProxyFeePercent", "UpdatedAt").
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

		if err := writePrices(tx, id, next.Products); err != nil {
			return err
		}
		if takeBack {
			if err := takeBackFallen(tx, id, next.UpdatedAt); err != nil {
				return err
			}
		}

		if updated, err = getGroupBuy(tx, id); err != nil {
			return err
		}
		// The outbox is the last lock layer.
		return writeNotifications(tx, notices)
	})
	if err != nil {
		return nil, txError(err)
	}
	return updated, nil
}

// writePrices stores the converted prices, the VIP ones included (PR-04,
// VP-02), and the proxy fees (PX-25) of the products of group buy id.
func writePrices(tx *gorm.DB, id string, products []*groupbuy.Product) error {
	for _, p := range products {
		if err := tx.Exec(`UPDATE products SET price_final = ?, vip_price_final = ? WHERE id = ? AND group_buy_id = ?`,
			p.PriceFinal, p.VIPPriceFinal, p.ID, id).Error; err != nil {
			return err
		}
		for _, s := range p.Specs {
			if err := tx.Exec(`UPDATE product_specs SET price_final = ?, vip_price_final = ?, proxy_fee_final = ?, vip_proxy_fee_final = ?
				WHERE id = ? AND product_id = ?`,
				s.PriceFinal, s.VIPPriceFinal, s.ProxyFeeFinal, s.VIPProxyFeeFinal, s.ID, p.ID).Error; err != nil {
				return err
			}
		}
	}
	return nil
}

// lifecycleTx answers the status and delete checks inside their transaction.
type lifecycleTx struct {
	tx *gorm.DB
	id string
	*announcements
}

func (l lifecycleTx) HasBundles() (bool, error) {
	return hasBundles(l.tx, l.id)
}

func (l lifecycleTx) SettleBundles(at, now time.Time) ([]groupbuy.SettledBundle, error) {
	return settleAll(l.tx, l.id, at, now)
}

func (l lifecycleTx) TakeBackFallen(now time.Time) error {
	return takeBackFallen(l.tx, l.id, now)
}

func (l lifecycleTx) CountOrders() (int, error) {
	var n int64
	err := l.tx.Raw(`SELECT count(*) FROM orders WHERE group_buy_id = ?`, l.id).Scan(&n).Error
	return int(n), err
}

func (l lifecycleTx) HasPendingProposals() (bool, error) {
	return hasPendingProposals(l.tx, l.id)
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
// status, the deadline, archived_at and updated_at.
func (r *GroupBuyRepository) UpdateStatus(ctx context.Context, id string, change func(tx groupbuy.LifecycleTx, current *groupbuy.GroupBuy) (*groupbuy.GroupBuy, error)) (*groupbuy.GroupBuy, error) {
	var updated *groupbuy.GroupBuy
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		current, err := lockGroupBuy(tx, id)
		if err != nil {
			return err
		}
		said := &announcements{}
		next, err := change(lifecycleTx{tx: tx, id: id, announcements: said}, current)
		if err != nil {
			return err
		}
		if err := tx.Model(&model.GroupBuy{ID: id}).
			Select("Status", "Deadline", "ArchivedAt", "UpdatedAt").
			// UpdateColumns keeps GORM from stamping updated_at with the real
			// clock; the service passes the clock's now.
			UpdateColumns(model.FromDomainGroupBuy(next)).Error; err != nil {
			return err
		}
		if updated, err = getGroupBuy(tx, id); err != nil {
			return err
		}
		return said.record(tx, "group_buys", "deadline", id)
	})
	if err != nil {
		return nil, txError(err)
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
func (r *GroupBuyRepository) Transfer(ctx context.Context, id, newCreatorID string, now time.Time, check func(current *groupbuy.GroupBuy) error, notices ...notify.Pending) (*groupbuy.GroupBuy, error) {
	var updated *groupbuy.GroupBuy
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		current, err := lockGroupBuy(tx, id)
		if err != nil {
			return err
		}
		if err := check(current); err != nil {
			return err
		}
		if err := transferCreator(tx, groupBuyKind, id, current.CreatorID, newCreatorID, now); err != nil {
			return err
		}
		if updated, err = getGroupBuy(tx, id); err != nil {
			return err
		}
		if err := forgetReminders(tx, id, now); err != nil {
			return err
		}
		return writeNotifications(tx, notices)
	})
	if err != nil {
		return nil, txError(err)
	}
	return updated, nil
}

func (r *GroupBuyRepository) CountOrders(ctx context.Context, groupBuyID string) (int, error) {
	var n int64
	err := r.db.WithContext(ctx).Raw(`SELECT count(*) FROM orders WHERE group_buy_id = ?`, groupBuyID).Scan(&n).Error
	return int(n), err
}

func (r *GroupBuyRepository) CountOrdersOf(ctx context.Context, groupBuyIDs []string) (map[string]int, error) {
	return countsByID(r.db.WithContext(ctx), `SELECT group_buy_id AS id, count(*) AS n FROM orders
		WHERE group_buy_id IN ? GROUP BY group_buy_id`, groupBuyIDs)
}

// countsByID runs a query that takes the IDs and gives rows of id and n.
func countsByID(db *gorm.DB, sql string, ids []string) (map[string]int, error) {
	counts := map[string]int{}
	if len(ids) == 0 {
		return counts, nil
	}
	var rows []struct {
		ID string
		N  int
	}
	if err := db.Raw(sql, ids).Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		counts[row.ID] = row.N
	}
	return counts, nil
}

func (r *GroupBuyRepository) HasOrder(ctx context.Context, groupBuyID, userID string) (bool, error) {
	return hasOrder(r.db.WithContext(ctx), groupBuyID, userID)
}

func hasOrder(db *gorm.DB, groupBuyID, userID string) (bool, error) {
	var exists bool
	err := db.Raw(`SELECT EXISTS (SELECT 1 FROM orders WHERE group_buy_id = ? AND user_id = ?)`,
		groupBuyID, userID).Scan(&exists).Error
	return exists, err
}

// ListInvites lists the group buy's invites that are not revoked and are
// unexpired or already used, newest first (A-1b).
func (r *GroupBuyRepository) ListInvites(ctx context.Context, groupBuyID string, now time.Time) ([]*groupbuy.ManagerInvite, error) {
	return listInvites(r.db.WithContext(ctx), groupBuyKind, groupBuyID, now)
}

// WaitingPayments lists what userID runs that has pending payments.
func (r *GroupBuyRepository) WaitingPayments(ctx context.Context, userID string) ([]payment.Waiting, error) {
	var out []payment.Waiting
	err := r.db.WithContext(ctx).Raw(`SELECT g.id, g.title, count(*) AS count FROM payments p
		JOIN orders c ON c.id = p.order_id JOIN group_buys g ON g.id = c.group_buy_id
		WHERE p.status = 'pending' AND (g.creator_id = @user OR EXISTS
			(SELECT 1 FROM group_buy_managers m WHERE m.group_buy_id = g.id AND m.user_id = @user))
		GROUP BY g.id ORDER BY g.created_at DESC, g.id`, map[string]any{"user": userID}).Scan(&out).Error
	return out, err
}

// WaitingProposals lists what userID runs that has proposals waiting for
// review, newest first; an archived group buy cannot be reviewed (PX-36).
func (r *GroupBuyRepository) WaitingProposals(ctx context.Context, userID string) ([]payment.Waiting, error) {
	var out []payment.Waiting
	err := r.db.WithContext(ctx).Raw(`SELECT g.id, g.title, count(*) AS count FROM proposals p
		JOIN group_buys g ON g.id = p.group_buy_id
		WHERE p.status = 'pending' AND g.status <> 'archived' AND (g.creator_id = @user OR EXISTS
			(SELECT 1 FROM group_buy_managers m WHERE m.group_buy_id = g.id AND m.user_id = @user))
		GROUP BY g.id ORDER BY g.created_at DESC, g.id`, map[string]any{"user": userID}).Scan(&out).Error
	return out, err
}
