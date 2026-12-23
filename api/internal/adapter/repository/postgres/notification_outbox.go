package postgres

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
)

// writeNotifications records rows in the outbox inside the transaction of the
// write that caused them (A-20). The outbox is the last layer of the lock
// order: after this the transaction takes no lock and writes no other table.
//
// A row for something already recorded and not yet claimed takes the new
// created_at (the three days before giving up run from the latest time) and
// keeps its not_before (a run of events cannot push the letter back). It must
// lock the existing row until this transaction commits: with DO
// NOTHING the sending loop could claim it meanwhile, read the state from
// before this change and nobody would tell the person about it.
func writeNotifications(tx *gorm.DB, rows []notify.Pending) error {
	if len(rows) == 0 {
		return nil
	}
	key := func(a, b notify.Pending) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.SubjectID, b.SubjectID), cmp.Compare(a.UserID, b.UserID))
	}
	// One row per key, in the order every writer takes them.
	rows = slices.Clone(rows)
	slices.SortStableFunc(rows, key)
	rows = slices.CompactFunc(rows, func(a, b notify.Pending) bool { return key(a, b) == 0 })

	n := len(rows)
	ids, kinds, contexts, subjects := make([]string, n), make([]string, n), make([]string, n), make([]string, n)
	users := make([]*string, n)
	created, notBefore := make([]string, n), make([]string, n)
	for i, p := range rows {
		id, err := uuid.NewV7() // grows with time: a letter's smallest id stays (Message-ID)
		if err != nil {
			return err
		}
		ids[i], kinds[i], contexts[i], subjects[i] = id.String(), string(p.Kind), p.ContextID, p.SubjectID
		if p.UserID != "" {
			users[i] = &rows[i].UserID
		}
		created[i], notBefore[i] = p.CreatedAt.UTC().Format(time.RFC3339Nano), p.NotBefore.UTC().Format(time.RFC3339Nano)
	}
	// A payment_reported row also waits out PaymentReportedEvery from the
	// last one of its key that went, or is on its way (claimed, unfinished).
	// Only the outbox is read, so it stays the last layer.
	return tx.Exec(`INSERT INTO notifications (id, kind, user_id, context_id, subject_id, created_at, not_before)
		SELECT v.id, v.kind, v.user_id, v.context_id, v.subject_id, v.created_at,
			CASE WHEN v.kind = ? THEN greatest(v.not_before, (
				SELECT max(CASE WHEN n.done_at IS NULL THEN n.claimed_at ELSE n.done_at END) + make_interval(secs => ?)
				FROM notifications n
				WHERE n.kind = v.kind AND n.subject_id = v.subject_id AND n.user_id = v.user_id
					AND (n.outcome = 'sent' OR n.done_at IS NULL AND n.claimed_at IS NOT NULL)))
			ELSE v.not_before END
		FROM unnest(?::uuid[], ?::text[], ?::uuid[], ?::uuid[], ?::uuid[], ?::timestamptz[], ?::timestamptz[])
			AS v(id, kind, user_id, context_id, subject_id, created_at, not_before)
		ON CONFLICT (kind, subject_id, user_id) WHERE claimed_at IS NULL AND done_at IS NULL
		DO UPDATE SET not_before = notifications.not_before, created_at = excluded.created_at`,
		string(notify.KindPaymentReported), notify.PaymentReportedEvery.Seconds(),
		pq.Array(ids), pq.Array(kinds), pq.Array(users), pq.Array(contexts), pq.Array(subjects),
		pq.Array(created), pq.Array(notBefore)).Error
}

// writeOrderNotices is writeNotifications for a write of one order; notices
// nil records nothing.
func writeOrderNotices(tx *gorm.DB, notices groupbuy.OrderNotices, gb *groupbuy.GroupBuy, after *groupbuy.Order) error {
	if notices == nil {
		return nil
	}
	rows, err := notices(gb, after)
	if err != nil {
		return err
	}
	return writeNotifications(tx, rows)
}

// mailable keeps the rows whose recipient a letter can reach now: an active
// account with a confirmed address and the order-and-management switch on. A
// plain read, so it locks nothing. When there were rows and none is left, the
// press is refused: nobody would get anything.
func mailable(tx *gorm.DB, rows []notify.Pending) ([]notify.Pending, error) {
	if len(rows) == 0 {
		return rows, nil
	}
	users := make([]string, len(rows))
	for i, r := range rows {
		users[i] = r.UserID
	}
	var found []string
	err := tx.Raw(`SELECT id FROM users WHERE id = ANY(?::uuid[]) AND deleted_at IS NULL AND suspended_at IS NULL
		AND coalesce(email, '') <> '' AND email_confirmed_at IS NOT NULL AND notify_activity`,
		pq.Array(users)).Scan(&found).Error
	if err != nil {
		return nil, err
	}
	rows = slices.DeleteFunc(rows, func(r notify.Pending) bool { return !slices.Contains(found, r.UserID) })
	if len(rows) == 0 {
		return nil, fmt.Errorf("%w: 還沒付清的人都收不到通知信（信箱未確認或通知信已關閉）", domainerr.ErrFailedPrecondition)
	}
	return rows, nil
}

// stampAndRecord ends a reminder: with anybody to tell, it stamps the row of
// table and records the letters.
func stampAndRecord(tx *gorm.DB, table, id string, now time.Time, rows []notify.Pending) error {
	if len(rows) == 0 {
		return nil
	}
	if err := tx.Exec(`UPDATE `+table+` SET unpaid_reminded_at = ? WHERE id = ?`, now, id).Error; err != nil {
		return err
	}
	return writeNotifications(tx, rows)
}

// RemindUnpaid runs 通知還沒付清的人; see groupbuy.Repository.
func (r *GroupBuyRepository) RemindUnpaid(ctx context.Context, id string, now time.Time,
	due func(gb *groupbuy.GroupBuy, orders []*groupbuy.Order) ([]notify.Pending, error),
) (int, error) {
	var n int
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Two presses queue here; the second reads the first one's stamp.
		var locked []string
		if err := tx.Raw(`SELECT id FROM group_buys WHERE id = ? FOR NO KEY UPDATE`, id).Scan(&locked).Error; err != nil {
			return err
		}
		if len(locked) == 0 {
			return domainerr.ErrNotFound
		}
		gb, err := getGroupBuy(tx, id)
		if err != nil {
			return err
		}
		var models []*model.Order
		if err := withOrderDetails(tx).Where("group_buy_id = ?", id).Order("id").Find(&models).Error; err != nil {
			return err
		}
		orders, err := withPayments(tx, models)
		if err != nil {
			return err
		}
		rows, err := due(gb, orders)
		if err != nil {
			return err
		}
		if rows, err = mailable(tx, rows); err != nil {
			return err
		}
		n = len(rows)
		return stampAndRecord(tx, "group_buys", id, now, rows)
	})
	if err != nil {
		return 0, txError(err)
	}
	return n, nil
}

// RemindUnpaid runs 通知還沒付清的人 for an event; see event.Repository.
func (r *EventRepository) RemindUnpaid(ctx context.Context, id string, now time.Time,
	due func(ev *event.Event, regs []*event.Registration) ([]notify.Pending, error),
) (int, error) {
	var n int
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var locked []string
		if err := tx.Raw(`SELECT id FROM events WHERE id = ? FOR NO KEY UPDATE`, id).Scan(&locked).Error; err != nil {
			return err
		}
		if len(locked) == 0 {
			return domainerr.ErrNotFound
		}
		ev, err := getEvent(tx, id)
		if err != nil {
			return err
		}
		var models []*model.Registration
		if err := withRegistrationDetails(tx).Where("event_id = ?", id).Order("id").Find(&models).Error; err != nil {
			return err
		}
		regs, err := registrationsOf(tx, models, map[string]*event.Event{ev.ID: ev})
		if err != nil {
			return err
		}
		rows, err := due(ev, regs)
		if err != nil {
			return err
		}
		if rows, err = mailable(tx, rows); err != nil {
			return err
		}
		n = len(rows)
		return stampAndRecord(tx, "events", id, now, rows)
	})
	if err != nil {
		return 0, txError(err)
	}
	return n, nil
}
