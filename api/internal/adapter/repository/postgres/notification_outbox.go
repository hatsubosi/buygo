package postgres

import (
	"cmp"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"gorm.io/gorm"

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
	return tx.Exec(`INSERT INTO notifications (id, kind, user_id, context_id, subject_id, created_at, not_before)
		SELECT * FROM unnest(?::uuid[], ?::text[], ?::uuid[], ?::uuid[], ?::uuid[], ?::timestamptz[], ?::timestamptz[])
		ON CONFLICT (kind, subject_id, user_id) WHERE claimed_at IS NULL AND done_at IS NULL
		DO UPDATE SET not_before = notifications.not_before, created_at = excluded.created_at`,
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
