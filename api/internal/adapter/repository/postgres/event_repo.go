package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// EventRepository stores events, their items, discounts, managers and
// invites. Locks follow algorithms.md: the events row first, then
// event_items by ID.
type EventRepository struct {
	db *gorm.DB
}

func NewEventRepository(db *gorm.DB) *EventRepository {
	return &EventRepository{db: db}
}

var _ event.Repository = (*EventRepository)(nil)

// withEventDetails preloads what an event response shows, in display order.
func withEventDetails(q *gorm.DB) *gorm.DB {
	return q.
		Preload("Creator").
		Preload("Managers", func(db *gorm.DB) *gorm.DB { return db.Order("users.display_name, users.id") }).
		Preload("Items", func(db *gorm.DB) *gorm.DB { return db.Order("sort_order, id") }).
		Preload("Discounts", func(db *gorm.DB) *gorm.DB { return db.Order("min_distinct_items, discount_amount, id") })
}

// fillRegistered sets each item's RegisteredQuantity from registration_items.
func fillRegistered(db *gorm.DB, evs ...*event.Event) error {
	var ids []string
	byID := map[string]*event.Item{}
	for _, ev := range evs {
		for _, it := range ev.Items {
			ids = append(ids, it.ID)
			byID[it.ID] = it
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var rows []struct {
		EventItemID string
		Quantity    int
	}
	if err := db.Raw(`SELECT event_item_id, sum(quantity) AS quantity FROM registration_items
		WHERE event_item_id IN ? GROUP BY event_item_id`, ids).Scan(&rows).Error; err != nil {
		return err
	}
	for _, r := range rows {
		byID[r.EventItemID].RegisteredQuantity = r.Quantity
	}
	return nil
}

func getEvent(db *gorm.DB, id string) (*event.Event, error) {
	var m model.Event
	if err := withEventDetails(db).Select(webhookFlags("events")).First(&m, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domainerr.ErrNotFound
		}
		return nil, err
	}
	ev := m.ToDomain()
	if err := fillRegistered(db, ev); err != nil {
		return nil, err
	}
	return ev, nil
}

// lockEvent locks the events row FOR UPDATE and loads it.
func lockEvent(tx *gorm.DB, id string) (*event.Event, error) {
	var locked []string
	if err := tx.Raw(`SELECT id FROM events WHERE id = ? FOR UPDATE`, id).Scan(&locked).Error; err != nil {
		return nil, err
	}
	if len(locked) == 0 {
		return nil, domainerr.ErrNotFound
	}
	return getEvent(tx, id)
}

func (r *EventRepository) loadInOrder(ctx context.Context, ids []string) ([]*event.Event, error) {
	return loadEventsInOrder(r.db.WithContext(ctx), ids)
}

// loadEventsInOrder loads the events with these IDs in the order given, on db
// (a transaction when the caller needs one snapshot).
func loadEventsInOrder(db *gorm.DB, ids []string) ([]*event.Event, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var models []*model.Event
	if err := withEventDetails(db).Where("id IN ?", ids).Find(&models).Error; err != nil {
		return nil, err
	}
	byID := make(map[string]*model.Event, len(models))
	for _, m := range models {
		byID[m.ID] = m
	}
	res := make([]*event.Event, 0, len(ids))
	for _, id := range ids {
		if m, ok := byID[id]; ok {
			res = append(res, m.ToDomain())
		}
	}
	if err := fillRegistered(db, res...); err != nil {
		return nil, err
	}
	return res, nil
}

func insertEventChildren(tx *gorm.DB, ev *event.Event) error {
	for _, it := range ev.Items {
		if err := tx.Create(model.FromDomainEventItem(it)).Error; err != nil {
			return err
		}
	}
	for _, d := range ev.Discounts {
		// #nosec G115 -- arrived as an int32.
		if err := tx.Create(&model.EventDiscount{ID: d.ID, EventID: ev.ID, MinDistinctItems: int32(d.MinDistinctItems),
			DiscountAmount: d.DiscountAmount}).Error; err != nil {
			return err
		}
	}
	return nil
}

func (r *EventRepository) Create(ctx context.Context, ev *event.Event) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockLiveUser(tx, ev.CreatorID); err != nil {
			return err
		}
		if err := tx.Omit("Creator", "Managers", "Items", "Discounts").Create(model.FromDomainEvent(ev)).Error; err != nil {
			return err
		}
		return insertEventChildren(tx, ev)
	})
}

func (r *EventRepository) GetByID(ctx context.Context, id string) (*event.Event, error) {
	return getEvent(r.db.WithContext(ctx), id)
}

// eventOpen is true for a row that is effectively open at :now (A-1).
const eventOpen = `(status = 'open' AND (registration_deadline IS NULL OR registration_deadline > @now))`

// ListPublic is the group buys' order of A-15 with the registration
// deadline: open ones by nearest deadline, those without by newest; then
// closed ones by most recent deadline, those without last by newest.
func (r *EventRepository) ListPublic(ctx context.Context, now time.Time, limit, offset int) ([]*event.Event, int, error) {
	where := `status IN ('open', 'closed') AND ` + listedOnHome
	var total int64
	if err := r.db.WithContext(ctx).Raw(`SELECT count(*) FROM events WHERE ` + where).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	var ids []string
	if err := r.db.WithContext(ctx).Raw(`
		SELECT id FROM events WHERE `+where+`
		ORDER BY
			CASE WHEN `+eventOpen+` THEN 0 ELSE 1 END,
			CASE WHEN `+eventOpen+` AND registration_deadline IS NULL THEN 1 ELSE 0 END,
			CASE WHEN `+eventOpen+` THEN registration_deadline END ASC,
			CASE WHEN NOT `+eventOpen+` AND registration_deadline IS NULL THEN 1 ELSE 0 END,
			CASE WHEN NOT `+eventOpen+` THEN registration_deadline END DESC,
			created_at DESC,
			id
		LIMIT @limit OFFSET @offset`, map[string]any{"now": now, "limit": limit, "offset": offset}).Scan(&ids).Error; err != nil {
		return nil, 0, err
	}
	evs, err := r.loadInOrder(ctx, ids)
	return evs, int(total), err
}

// ListManaged lists the events userID created or manages, newest first, with
// their registration and pending payment counts.
func (r *EventRepository) ListManaged(ctx context.Context, userID string, includeArchived bool, limit, offset int) ([]*event.ManagedEvent, int, error) {
	where := `(e.creator_id = @user OR e.id IN (SELECT event_id FROM event_managers WHERE user_id = @user))`
	if !includeArchived {
		where += ` AND e.status <> 'archived'`
	}
	args := map[string]any{"user": userID, "limit": limit, "offset": offset}
	var total int64
	if err := r.db.WithContext(ctx).Raw(`SELECT count(*) FROM events e WHERE `+where, args).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []struct {
		ID                  string
		RegistrationCount   int
		PendingPaymentCount int
	}
	if err := r.db.WithContext(ctx).Raw(`
		SELECT e.id,
			(SELECT count(*) FROM registrations g WHERE g.event_id = e.id) AS registration_count,
			(SELECT count(*) FROM payments p JOIN registrations g ON g.id = p.registration_id
			 WHERE g.event_id = e.id AND p.status = 'pending') AS pending_payment_count
		FROM events e WHERE `+where+`
		ORDER BY e.created_at DESC, e.id
		LIMIT @limit OFFSET @offset`, args).Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	evs, err := r.loadInOrder(ctx, ids)
	if err != nil {
		return nil, 0, err
	}
	res := make([]*event.ManagedEvent, 0, len(evs))
	for i, ev := range evs {
		res = append(res, &event.ManagedEvent{Event: ev, RegistrationCount: rows[i].RegistrationCount,
			PendingPaymentCount: rows[i].PendingPaymentCount})
	}
	return res, int(total), nil
}

// ListAll lists every event whose title contains query, newest first.
func (r *EventRepository) ListAll(ctx context.Context, query string, limit, offset int) ([]*event.Event, int, error) {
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
	if err := r.db.WithContext(ctx).Raw(`SELECT count(*) FROM events WHERE `+where, countArgs...).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	var ids []string
	if err := r.db.WithContext(ctx).Raw(`SELECT id FROM events WHERE `+where+`
		ORDER BY created_at DESC, id LIMIT @limit OFFSET @offset`, args).Scan(&ids).Error; err != nil {
		return nil, 0, err
	}
	evs, err := r.loadInOrder(ctx, ids)
	return evs, int(total), err
}

// Update is the write of UpdateEvent: the event row FOR UPDATE, then its
// items FOR UPDATE by ID (rule 1 of the lock order: a cap change or an item
// delete queues behind registrations that touch those items), then the load,
// so the registered quantities change sees are current.
func (r *EventRepository) Update(ctx context.Context, id string, change func(current *event.Event) (*event.Event, error)) (*event.Event, error) {
	var updated *event.Event
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var locked []string
		if err := tx.Raw(`SELECT id FROM events WHERE id = ? FOR UPDATE`, id).Scan(&locked).Error; err != nil {
			return err
		}
		if len(locked) == 0 {
			return domainerr.ErrNotFound
		}
		var items []string
		if err := tx.Raw(`SELECT id FROM event_items WHERE event_id = ? ORDER BY id FOR UPDATE`, id).Scan(&items).Error; err != nil {
			return err
		}
		current, err := getEvent(tx, id)
		if err != nil {
			return err
		}
		next, err := change(current)
		if err != nil {
			return err
		}

		if err := tx.Model(&model.Event{ID: id}).
			Select("Title", "Description", "CoverImageKey", "StartTime", "EndTime", "Location", "TimeZone",
				"RegistrationDeadline", "AllowModification", "NoticeText", "PaymentCashEnabled",
				"PaymentTransferEnabled", "TransferInstructions", "OrganizerContacts", "OrganizerContactVisibility",
				"Visibility", "UpdatedAt").
			UpdateColumns(model.FromDomainEvent(next)).Error; err != nil {
			return err
		}

		exists := make(map[string]bool, len(current.Items))
		for _, it := range current.Items {
			exists[it.ID] = true
		}
		keep := map[string]bool{}
		for _, it := range next.Items {
			if exists[it.ID] {
				keep[it.ID] = true
			}
		}
		for _, it := range current.Items {
			if keep[it.ID] {
				continue
			}
			res := tx.Exec(`DELETE FROM event_items WHERE id = ? AND event_id = ?
				AND NOT EXISTS (SELECT 1 FROM registration_items WHERE event_item_id = ?)`, it.ID, id, it.ID)
			if err := oneEventItem(res); err != nil {
				return err
			}
		}
		for _, it := range next.Items {
			m := model.FromDomainEventItem(it)
			if !keep[it.ID] {
				if err := tx.Create(m).Error; err != nil {
					return err
				}
				continue
			}
			res := tx.Model(&model.EventItem{}).Where("id = ? AND event_id = ?", it.ID, id).
				Select("Name", "Price", "StartTime", "EndTime", "MinParticipants", "MaxParticipants", "AllowMultiple", "SortOrder").
				Updates(m)
			if err := oneEventItem(res); err != nil {
				return err
			}
		}
		if err := tx.Exec(`DELETE FROM event_discounts WHERE event_id = ?`, id).Error; err != nil {
			return err
		}
		for _, d := range next.Discounts {
			// #nosec G115 -- arrived as an int32.
			if err := tx.Create(&model.EventDiscount{ID: d.ID, EventID: id, MinDistinctItems: int32(d.MinDistinctItems),
				DiscountAmount: d.DiscountAmount}).Error; err != nil {
				return err
			}
		}
		updated, err = getEvent(tx, id)
		return err
	})
	if err != nil {
		return nil, txError(err)
	}
	return updated, nil
}

type eventLifecycleTx struct {
	tx *gorm.DB
	id string
	*announcements
}

func (l eventLifecycleTx) CountRegistrations() (int, error) {
	var n int64
	err := l.tx.Raw(`SELECT count(*) FROM registrations WHERE event_id = ?`, l.id).Scan(&n).Error
	return int(n), err
}

func (r *EventRepository) UpdateStatus(ctx context.Context, id string, change func(tx event.LifecycleTx, current *event.Event) (*event.Event, error)) (*event.Event, error) {
	var updated *event.Event
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		current, err := lockEvent(tx, id)
		if err != nil {
			return err
		}
		said := &announcements{}
		next, err := change(eventLifecycleTx{tx: tx, id: id, announcements: said}, current)
		if err != nil {
			return err
		}
		if err := tx.Model(&model.Event{ID: id}).
			Select("Status", "RegistrationDeadline", "ArchivedAt", "UpdatedAt").
			UpdateColumns(model.FromDomainEvent(next)).Error; err != nil {
			return err
		}
		if updated, err = getEvent(tx, id); err != nil {
			return err
		}
		return said.record(tx, "events", "registration_deadline", id)
	})
	if err != nil {
		return nil, txError(err)
	}
	return updated, nil
}

func (r *EventRepository) Delete(ctx context.Context, id string, check func(tx event.LifecycleTx, current *event.Event) error) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		current, err := lockEvent(tx, id)
		if err != nil {
			return err
		}
		if err := check(eventLifecycleTx{tx: tx, id: id}, current); err != nil {
			return err
		}
		return tx.Exec(`DELETE FROM events WHERE id = ?`, id).Error
	})
	if isForeignKeyViolation(err) {
		return fmt.Errorf("%w: %v", domainerr.ErrFailedPrecondition, err)
	}
	return err
}

func (r *EventRepository) Transfer(ctx context.Context, id, newCreatorID string, now time.Time, check func(current *event.Event) error, notices ...notify.Pending) (*event.Event, error) {
	var updated *event.Event
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		current, err := lockEvent(tx, id)
		if err != nil {
			return err
		}
		if err := check(current); err != nil {
			return err
		}
		if err := transferCreator(tx, eventKind, id, current.CreatorID, newCreatorID, now); err != nil {
			return err
		}
		if updated, err = getEvent(tx, id); err != nil {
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

func (r *EventRepository) HasRegistration(ctx context.Context, eventID, userID string) (bool, error) {
	var exists bool
	err := r.db.WithContext(ctx).Raw(`SELECT EXISTS (SELECT 1 FROM registrations WHERE event_id = ? AND user_id = ?)`,
		eventID, userID).Scan(&exists).Error
	return exists, err
}

func (r *EventRepository) CountRegistrations(ctx context.Context, eventID string) (int, error) {
	return eventLifecycleTx{tx: r.db.WithContext(ctx), id: eventID}.CountRegistrations()
}

func (r *EventRepository) CountRegistrationsOf(ctx context.Context, eventIDs []string) (map[string]int, error) {
	return countsByID(r.db.WithContext(ctx), `SELECT event_id AS id, count(*) AS n FROM registrations
		WHERE event_id IN ? GROUP BY event_id`, eventIDs)
}

func (r *EventRepository) ListInvites(ctx context.Context, eventID string, now time.Time) ([]*user.ManagerInvite, error) {
	return listInvites(r.db.WithContext(ctx), eventKind, eventID, now)
}

func (r *EventRepository) CreateInvite(ctx context.Context, in event.NewManagerInvite, check func(current *event.Event) error) (*user.ManagerInvite, error) {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		current, err := lockEvent(tx, in.EventID)
		if err != nil {
			return err
		}
		if err := check(current); err != nil {
			return err
		}
		return insertInvite(tx, eventKind, in.ID, in.EventID, in.TokenHash, in.CreatedBy, in.ExpiresAt, in.CreatedAt)
	})
	if err != nil {
		return nil, txError(err)
	}
	return &user.ManagerInvite{ID: in.ID, ExpiresAt: in.ExpiresAt, CreatedAt: in.CreatedAt}, nil
}

func (r *EventRepository) RevokeInvite(ctx context.Context, inviteID string, now time.Time, check func(current *event.Event) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return revokeInvite(tx, eventKind, inviteID, now, func(ownerID string) error {
			current, err := getEvent(tx, ownerID)
			if err != nil {
				return err
			}
			return check(current)
		})
	})
}

func (r *EventRepository) RemoveManager(ctx context.Context, eventID, userID string, now time.Time, check func(current *event.Event) error) error {
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		current, err := lockEvent(tx, eventID)
		if err != nil {
			return err
		}
		if err := check(current); err != nil {
			return err
		}
		return deleteManager(tx, eventKind, eventID, userID, now)
	})
	return txError(err)
}

func (r *EventRepository) AddManagersFromFavorites(ctx context.Context, eventID, ownerID string, userIDs []string, check func(current *event.Event) error, notices ...notify.Pending) (*event.Event, error) {
	var result *event.Event
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		current, err := lockEvent(tx, eventID)
		if err != nil {
			return err
		}
		if err := check(current); err != nil {
			return err
		}
		added, err := insertFavoritesAsManagers(tx, eventKind, eventID, current.CreatorID, ownerID, userIDs)
		if err != nil {
			return err
		}
		if result, err = getEvent(tx, eventID); err != nil {
			return err
		}
		// The outbox is the last lock layer.
		return writeNotifications(tx, noticesFor(notices, added))
	})
	if err != nil {
		return nil, txError(err)
	}
	return result, nil
}

func (r *EventRepository) ManagesAnything(ctx context.Context, userID string) (bool, error) {
	return NewManagementRepository(r.db).ManagesAnything(ctx, userID)
}

// oneEventItem checks that a conditional item write hit its row; the items
// are locked, so a miss means the data is not what the check read.
func oneEventItem(res *gorm.DB) error {
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return fmt.Errorf("%w: 項目剛被別人改過，請重新整理", domainerr.ErrFailedPrecondition)
	}
	return nil
}

// GetFeatured returns the event to feature on the home page; see
// event.Repository.
func (r *EventRepository) GetFeatured(ctx context.Context, now time.Time) (*event.Event, error) {
	var ids []string
	if err := r.db.WithContext(ctx).Raw(`
		SELECT id FROM events WHERE `+eventOpen+` AND `+listedOnHome+`
		ORDER BY (registration_deadline IS NULL), registration_deadline ASC, created_at DESC, id
		LIMIT 1`, map[string]any{"now": now}).Scan(&ids).Error; err != nil {
		return nil, err
	}
	evs, err := r.loadInOrder(ctx, ids)
	if err != nil || len(evs) == 0 {
		return nil, err
	}
	return evs[0], nil
}

// WaitingPayments lists what userID runs that has pending payments.
func (r *EventRepository) WaitingPayments(ctx context.Context, userID string) ([]payment.Waiting, error) {
	var out []payment.Waiting
	err := r.db.WithContext(ctx).Raw(`SELECT g.id, g.title, count(*) AS count FROM payments p
		JOIN registrations c ON c.id = p.registration_id JOIN events g ON g.id = c.event_id
		WHERE p.status = 'pending' AND (g.creator_id = @user OR EXISTS
			(SELECT 1 FROM event_managers m WHERE m.event_id = g.id AND m.user_id = @user))
		GROUP BY g.id ORDER BY g.created_at DESC, g.id`, map[string]any{"user": userID}).Scan(&out).Error
	return out, err
}
