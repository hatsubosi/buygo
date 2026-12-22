package postgres

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
)

// withRegistrationDetails preloads a registration's user and items with who
// recorded their attendance.
func withRegistrationDetails(db *gorm.DB) *gorm.DB {
	return db.Preload("User").Preload("Items").Preload("Items.AttendedByUser")
}

// registrationsOf maps the rows to the domain, adds their payment records
// (by created_at, then id) and orders each one's items as events gives
// its event's items.
func registrationsOf(db *gorm.DB, models []*model.Registration, events map[string]*event.Event) ([]*event.Registration, error) {
	out := make([]*event.Registration, 0, len(models))
	if len(models) == 0 {
		return out, nil
	}
	ids := make([]string, len(models))
	byID := make(map[string]*event.Registration, len(models))
	for i, m := range models {
		ids[i] = m.ID
		r := m.ToDomain()
		if ev := events[r.EventID]; ev != nil {
			order := make(map[string]int, len(ev.Items))
			for i, it := range ev.Items {
				order[it.ID] = i
			}
			slices.SortFunc(r.Items, func(a, b *event.RegistrationItem) int { return order[a.EventItemID] - order[b.EventItemID] })
		}
		byID[m.ID] = r
		out = append(out, r)
	}
	var payments []*model.Payment
	if err := db.Where("registration_id IN ?", ids).Order("created_at, id").Find(&payments).Error; err != nil {
		return nil, err
	}
	for _, p := range payments {
		r := byID[*p.RegistrationID]
		r.Payments = append(r.Payments, p.ToDomain())
	}
	return out, nil
}

// getRegistration loads the registration of userID for the event, or nil.
// Only for a caller that has the user: once a registration's ID is known,
// getRegistrationByID reads it (a walk-in has no user).
func getRegistration(db *gorm.DB, ev *event.Event, userID string) (*event.Registration, error) {
	return findRegistration(db, ev, "event_id = ? AND user_id = ?", ev.ID, userID)
}

// getRegistrationByID loads the event's registration with this ID, or nil.
func getRegistrationByID(db *gorm.DB, ev *event.Event, id string) (*event.Registration, error) {
	return findRegistration(db, ev, "event_id = ? AND id = ?", ev.ID, id)
}

func findRegistration(db *gorm.DB, ev *event.Event, where string, args ...any) (*event.Registration, error) {
	var models []*model.Registration
	if err := withRegistrationDetails(db).Where(where, args...).Limit(1).Find(&models).Error; err != nil {
		return nil, err
	}
	if len(models) == 0 {
		return nil, nil
	}
	regs, err := registrationsOf(db, models, map[string]*event.Event{ev.ID: ev})
	if err != nil {
		return nil, err
	}
	return regs[0], nil
}

// registrationKey names the one registration a save is about: a member's by
// (event, user), a walk-in's by its ID (RG-21). Exactly one field is set.
type registrationKey struct{ userID, walkInID string }

// where is the condition on registrations for the key's row of the event. A
// walk-in's never matches a member's row.
func (k registrationKey) where(eventID string) (string, []any) {
	if k.walkInID != "" {
		return "registrations.event_id = ? AND registrations.id = ? AND registrations.user_id IS NULL", []any{eventID, k.walkInID}
	}
	return "registrations.event_id = ? AND registrations.user_id = ?", []any{eventID, k.userID}
}

// registeredItemIDs is the event items the key's registration has, sorted.
func registeredItemIDs(tx *gorm.DB, eventID string, key registrationKey) ([]string, error) {
	var ids []string
	where, args := key.where(eventID)
	err := tx.Raw(`SELECT ri.event_item_id FROM registration_items ri JOIN registrations ON registrations.id = ri.registration_id
		WHERE `+where+` ORDER BY ri.event_item_id`, args...).Scan(&ids).Error
	return ids, err
}

type registrationTx struct {
	tx      *gorm.DB
	notices func(after *event.Registration) []notify.Pending
}

func (r *registrationTx) Notices(f func(after *event.Registration) []notify.Pending) { r.notices = f }

func (r *registrationTx) UsedSeats(eventItemID string) (int, error) {
	var n int64
	err := r.tx.Raw(`SELECT COALESCE(sum(quantity), 0) FROM registration_items WHERE event_item_id = ?`, eventItemID).Scan(&n).Error
	return int(n), err
}

// errItemsMoved is the first mismatch of SaveRegistration: the items the
// registration had changed between the read that chose the locks and the
// registration lock.
var errItemsMoved = errors.New("registration items changed before the lock")

// SaveRegistration runs a registration save; see event.Repository.
func (r *EventRepository) SaveRegistration(ctx context.Context, eventID, userID string, itemIDs []string,
	prepare func(ev *event.Event) (*event.Registration, error),
	change func(tx event.RegistrationTx, ev *event.Event, items map[string]*event.LockedItem, reg *event.Registration, isNew bool) (bool, error),
) (*event.Registration, *event.Event, error) {
	// No such user; never a walk-in (RG-23). Before any query: '' is no uuid.
	if userID == "" {
		return nil, nil, domainerr.ErrNotFound
	}
	return r.save(ctx, eventID, registrationKey{userID: userID}, itemIDs, prepare, change)
}

// SaveWalkInRegistration runs a walk-in's save; see event.Repository.
func (r *EventRepository) SaveWalkInRegistration(ctx context.Context, eventID, registrationID string, itemIDs []string,
	prepare func(ev *event.Event) (*event.Registration, error),
	change func(tx event.RegistrationTx, ev *event.Event, items map[string]*event.LockedItem, reg *event.Registration, isNew bool) (bool, error),
) (*event.Registration, *event.Event, error) {
	return r.save(ctx, eventID, registrationKey{walkInID: registrationID}, itemIDs, prepare, change)
}

func (r *EventRepository) save(ctx context.Context, eventID string, key registrationKey, itemIDs []string,
	prepare func(ev *event.Event) (*event.Registration, error),
	change func(tx event.RegistrationTx, ev *event.Event, items map[string]*event.LockedItem, reg *event.Registration, isNew bool) (bool, error),
) (*event.Registration, *event.Event, error) {
	var stored *event.Registration
	var ev *event.Event
	var err error
	for attempt := range 2 {
		err = r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			stored, ev, err = saveRegistration(tx, eventID, key, itemIDs, prepare, change)
			return err
		})
		if !errors.Is(err, errItemsMoved) {
			break
		}
		if attempt == 1 {
			err = conflict()
		}
	}
	if err != nil {
		return nil, nil, txError(err)
	}
	return stored, ev, nil
}

func saveRegistration(tx *gorm.DB, eventID string, key registrationKey, itemIDs []string,
	prepare func(ev *event.Event) (*event.Registration, error),
	change func(tx event.RegistrationTx, ev *event.Event, items map[string]*event.LockedItem, reg *event.Registration, isNew bool) (bool, error),
) (*event.Registration, *event.Event, error) {
	// 1. The event row, shared: settings, status and discounts stay as read.
	var locked []string
	if err := tx.Raw(`SELECT id FROM events WHERE id = ? FOR SHARE`, eventID).Scan(&locked).Error; err != nil {
		return nil, nil, err
	}
	if len(locked) == 0 {
		return nil, nil, domainerr.ErrNotFound
	}
	ev, err := getEvent(tx, eventID)
	if err != nil {
		return nil, nil, err
	}
	row, err := prepare(ev)
	if err != nil {
		return nil, nil, err
	}

	// 2. The items asked for and those registered now, by ID.
	before, err := registeredItemIDs(tx, eventID, key)
	if err != nil {
		return nil, nil, err
	}
	lockIDs := slices.Compact(slices.Sorted(slices.Values(append(slices.Clone(itemIDs), before...))))
	items := make(map[string]*event.LockedItem, len(lockIDs))
	if len(lockIDs) > 0 {
		var rows []struct {
			ID              string
			Name            string
			Price           int64
			MaxParticipants *int
			AllowMultiple   bool
		}
		if err := tx.Raw(`SELECT id, name, price, max_participants, allow_multiple FROM event_items
			WHERE id IN ? AND event_id = ? ORDER BY id FOR UPDATE`, lockIDs, eventID).Scan(&rows).Error; err != nil {
			return nil, nil, err
		}
		for _, row := range rows {
			items[row.ID] = &event.LockedItem{ID: row.ID, Name: row.Name, Price: row.Price,
				MaxParticipants: row.MaxParticipants, AllowMultiple: row.AllowMultiple}
		}
		for _, id := range itemIDs {
			if items[id] == nil {
				return nil, nil, domainerr.ErrNotFound
			}
		}
	}

	// 3. The registration: inserted when missing, then locked and read.
	isNew := false
	if row != nil {
		insert := tx
		if key.walkInID == "" {
			insert = tx.Clauses(clause.OnConflict{
				Columns:   []clause.Column{{Name: "event_id"}, {Name: "user_id"}},
				DoNothing: true,
			})
		}
		res := insert.Omit("User", "Items").Create(model.FromDomainRegistration(row))
		if isForeignKeyViolation(res.Error) {
			return nil, nil, domainerr.ErrNotFound // no such user (AdjustRegistration)
		}
		if res.Error != nil {
			return nil, nil, res.Error
		}
		isNew = res.RowsAffected == 1
	}
	var ids []string
	where, args := key.where(eventID)
	if err := tx.Raw(`SELECT id FROM registrations WHERE `+where+` FOR UPDATE`, args...).Scan(&ids).Error; err != nil {
		return nil, nil, err
	}
	if len(ids) == 0 {
		if row != nil {
			return nil, nil, conflict()
		}
		if _, err := change(&registrationTx{tx: tx}, ev, items, nil, false); err != nil {
			return nil, nil, err
		}
		return nil, nil, domainerr.ErrNotFound
	}
	id := ids[0]
	current, err := getRegistrationByID(tx, ev, id)
	if err != nil {
		return nil, nil, err
	}
	if isNew && current.User.Deleted() {
		return nil, nil, domainerr.ErrNotFound // deleted before the insert, or while it waited for their row
	}
	now := make([]string, 0, len(current.Items))
	for _, it := range current.Items {
		now = append(now, it.EventItemID)
	}
	slices.Sort(now)
	if !slices.Equal(now, before) {
		return nil, nil, errItemsMoved
	}

	// 4. The change, then the writes it asks for.
	old := make(map[string]*event.RegistrationItem, len(current.Items))
	for _, it := range current.Items {
		c := *it
		old[it.EventItemID] = &c
	}
	seen := &registrationTx{tx: tx}
	remove, err := change(seen, ev, items, current, isNew)
	if err != nil {
		return nil, nil, err
	}
	if remove {
		// What every removal requires (A-14): no seat arrived and the
		// confirmed payments summing to 0. A member's cancel is stricter
		// (no confirmed record at all); change has checked that.
		res := tx.Exec(`DELETE FROM registrations WHERE id = ?
			AND NOT EXISTS (SELECT 1 FROM registration_items WHERE registration_id = ? AND attended_quantity > 0)
			AND (SELECT COALESCE(sum(amount), 0) FROM payments WHERE registration_id = ? AND status = 'confirmed') = 0`,
			current.ID, current.ID, current.ID)
		return nil, ev, oneRow(res)
	}
	if err := writeRegistration(tx, current, old); err != nil {
		return nil, nil, err
	}
	stored, err := getRegistrationByID(tx, ev, id)
	if err != nil {
		return nil, nil, err
	}
	// Reloaded for the registered quantities this save changed; settings,
	// prices and discounts cannot have changed (the event row is held FOR
	// SHARE, and their writers take it FOR UPDATE).
	if ev, err = getEvent(tx, eventID); err != nil {
		return nil, nil, err
	}
	if seen.notices != nil {
		if err := writeNotifications(tx, seen.notices(stored)); err != nil {
			return nil, nil, err
		}
	}
	return stored, ev, nil
}

// writeRegistration stores reg against old, its items as locked: each
// UPDATE and DELETE states what it expects (rule 2 of the lock order).
func writeRegistration(tx *gorm.DB, reg *event.Registration, old map[string]*event.RegistrationItem) error {
	res := tx.Model(&model.Registration{ID: reg.ID}).
		Select("ContactPlatform", "ContactHandle", "Note", "WalkInName", "DiscountAmount", "NoticeAgreedAt", "UpdatedAt").
		Updates(model.FromDomainRegistration(reg))
	if err := oneRow(res); err != nil {
		return err
	}
	keep := make(map[string]bool, len(reg.Items))
	for _, it := range reg.Items {
		keep[it.EventItemID] = true
		prev, ok := old[it.EventItemID]
		switch {
		case !ok:
			err := tx.Exec(`INSERT INTO registration_items (registration_id, event_item_id, quantity, unit_price) VALUES (?, ?, ?, ?)`,
				reg.ID, it.EventItemID, it.Quantity, it.UnitPrice).Error
			if err != nil {
				return err
			}
		case prev.Quantity != it.Quantity:
			res := tx.Exec(`UPDATE registration_items SET quantity = ? WHERE registration_id = ? AND event_item_id = ?
				AND quantity = ? AND attended_quantity <= ?`, it.Quantity, reg.ID, it.EventItemID, prev.Quantity, it.Quantity)
			if err := oneRow(res); err != nil {
				return err
			}
		}
	}
	for id := range old {
		if keep[id] {
			continue
		}
		res := tx.Exec(`DELETE FROM registration_items WHERE registration_id = ? AND event_item_id = ? AND attended_quantity = 0`, reg.ID, id)
		if err := oneRow(res); err != nil {
			return err
		}
	}
	return nil
}

// oneRow checks that a conditional write hit exactly one row; anything else
// means the data is not what the checks read: a conflict to retry.
func oneRow(res *gorm.DB) error {
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return conflict()
	}
	return nil
}

func (r *EventRepository) GetUserRegistration(ctx context.Context, eventID, userID string) (*event.Registration, *event.Event, error) {
	db := r.db.WithContext(ctx)
	ev, err := getEvent(db, eventID)
	if err != nil {
		return nil, nil, err
	}
	reg, err := getRegistration(db, ev, userID)
	return reg, ev, err
}

// ListUserRegistrations reads one page of the user's registrations, newest
// first, with their events and the total, from one snapshot: an event deleted
// meanwhile cannot leave a registration without its event.
func (r *EventRepository) ListUserRegistrations(ctx context.Context, userID string, limit, offset int) ([]*event.Registration, map[string]*event.Event, int, error) {
	var regs []*event.Registration
	var events map[string]*event.Event
	var total int64
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.Registration{}).Where("user_id = ?", userID).Count(&total).Error; err != nil {
			return err
		}
		var models []*model.Registration
		if err := withRegistrationDetails(tx).Where("user_id = ?", userID).
			Order("created_at DESC, id").Limit(limit).Offset(offset).Find(&models).Error; err != nil {
			return err
		}
		eventIDs := make([]string, 0, len(models))
		for _, m := range models {
			eventIDs = append(eventIDs, m.EventID)
		}
		evs, err := loadEventsInOrder(tx, slices.Compact(slices.Sorted(slices.Values(eventIDs))))
		if err != nil {
			return err
		}
		events = make(map[string]*event.Event, len(evs))
		for _, ev := range evs {
			events[ev.ID] = ev
		}
		regs, err = registrationsOf(tx, models, events)
		return err
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, nil, 0, err
	}
	return regs, events, int(total), nil
}

func (r *EventRepository) RegistrationOwner(ctx context.Context, registrationID string) (string, string, error) {
	var rows []struct {
		EventID string
		UserID  *string
	}
	if err := r.db.WithContext(ctx).Raw(`SELECT event_id, user_id FROM registrations WHERE id = ?`, registrationID).Scan(&rows).Error; err != nil {
		return "", "", err
	}
	if len(rows) == 0 {
		// The very error someone else's registration gets (RG-23).
		return "", "", domainerr.ErrNotFound
	}
	userID := ""
	if rows[0].UserID != nil {
		userID = *rows[0].UserID
	}
	return rows[0].EventID, userID, nil
}

// ListRegistrations loads an event and all its registrations; see
// event.Repository.
func (r *EventRepository) ListRegistrations(ctx context.Context, eventID string, check func(ev *event.Event) error) (*event.Event, []*event.Registration, error) {
	var ev *event.Event
	var regs []*event.Registration
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		if ev, err = getEvent(tx, eventID); err != nil {
			return err
		}
		if err := check(ev); err != nil {
			return err
		}
		var models []*model.Registration
		if err := withRegistrationDetails(tx).Where("event_id = ?", eventID).Order("created_at, id").Find(&models).Error; err != nil {
			return err
		}
		regs, err = registrationsOf(tx, models, map[string]*event.Event{ev.ID: ev})
		return err
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, nil, err
	}
	return ev, regs, nil
}

// GetRegistrationByCheckinCode finds a registration by its check-in code;
// see event.Repository.
func (r *EventRepository) GetRegistrationByCheckinCode(ctx context.Context, code string) (*event.Registration, *event.Event, error) {
	var reg *event.Registration
	var ev *event.Event
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var owners []struct{ EventID, ID string }
		if err := tx.Raw(`SELECT event_id, id FROM registrations WHERE checkin_code = ?`, code).Scan(&owners).Error; err != nil {
			return err
		}
		if len(owners) == 0 {
			return domainerr.ErrNotFound
		}
		var err error
		if ev, err = getEvent(tx, owners[0].EventID); err != nil {
			return err
		}
		if reg, err = getRegistrationByID(tx, ev, owners[0].ID); err != nil {
			return err
		}
		if reg == nil {
			return domainerr.ErrNotFound
		}
		return nil
	}, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, nil, err
	}
	return reg, ev, nil
}

// CountPendingPayments counts the event's pending payment records.
func (r *EventRepository) CountPendingPayments(ctx context.Context, eventID string) (int, error) {
	var n int64
	err := r.db.WithContext(ctx).Raw(`SELECT count(*) FROM payments p JOIN registrations g ON g.id = p.registration_id
		WHERE g.event_id = ? AND p.status = 'pending'`, eventID).Scan(&n).Error
	return int(n), err
}
