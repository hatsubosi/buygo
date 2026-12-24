package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"
)

// archiveClear is the SQL that clears one kind (group buys or events) of
// its personal data (A-13b). due finds those with something left to clear;
// lock takes the row again under the same condition, so one restored in the
// meantime is skipped; lockChildren keeps the lock order (orders or
// registrations by ID, then payments); clear writes only rows that still
// hold something. updated_at stays: nobody edited the order.
type archiveClear struct {
	noun         string
	due          string
	lock         string
	lockChildren string
	clear        []string
}

// noPendingProposal holds for a proposers row (pr) whose contact has no use
// left: it is only for making the order when a proposal is accepted.
const noPendingProposal = `NOT EXISTS (SELECT 1 FROM proposals p
	WHERE p.group_buy_id = pr.group_buy_id AND p.user_id = pr.user_id AND p.status = 'pending')`

var archiveClears = []archiveClear{
	{
		noun: "group buy",
		due: `SELECT g.id FROM group_buys g WHERE g.archived_at <= ? AND (
			g.discord_webhook_url IS NOT NULL OR g.discord_webhook_failed_at IS NOT NULL
			OR EXISTS (SELECT 1 FROM orders o WHERE o.group_buy_id = g.id
				AND (o.recipient_name IS NOT NULL OR o.recipient_phone IS NOT NULL OR o.address IS NOT NULL))
			OR EXISTS (SELECT 1 FROM orders o JOIN payments p ON p.order_id = o.id
				WHERE o.group_buy_id = g.id AND p.account_last5 IS NOT NULL)
			OR EXISTS (SELECT 1 FROM tracking_numbers t JOIN orders o ON o.id = t.order_id
				WHERE o.group_buy_id = g.id)
			OR EXISTS (SELECT 1 FROM proposals pl WHERE pl.group_buy_id = g.id
				AND (pl.url IS NOT NULL OR pl.note IS NOT NULL))
			OR EXISTS (SELECT 1 FROM products pd WHERE pd.group_buy_id = g.id AND pd.proposed_by IS NOT NULL
				AND (pd.source_url IS NOT NULL OR EXISTS (SELECT 1 FROM product_specs s
					WHERE s.product_id = pd.id AND s.source_url IS NOT NULL)))
			OR EXISTS (SELECT 1 FROM proposers pr WHERE pr.group_buy_id = g.id AND ` + noPendingProposal + `))
			ORDER BY g.id`,
		lock:         `SELECT id FROM group_buys WHERE id = ? AND archived_at <= ? FOR UPDATE`,
		lockChildren: `SELECT id FROM orders WHERE group_buy_id = ? ORDER BY id FOR UPDATE`,
		clear: []string{
			// The channel's address goes with the personal data (NT-30).
			`UPDATE group_buys SET discord_webhook_url = NULL, discord_webhook_failed_at = NULL WHERE id = ?
				AND (discord_webhook_url IS NOT NULL OR discord_webhook_failed_at IS NOT NULL)`,
			`UPDATE orders SET recipient_name = NULL, recipient_phone = NULL, address = NULL WHERE group_buy_id = ?
				AND (recipient_name IS NOT NULL OR recipient_phone IS NOT NULL OR address IS NOT NULL)`,
			`UPDATE payments SET account_last5 = NULL WHERE account_last5 IS NOT NULL
				AND order_id IN (SELECT id FROM orders WHERE group_buy_id = ?)`,
			// Domestic tracking numbers follow the recipient data (TN-07); an overseas one has no order.
			`DELETE FROM tracking_numbers WHERE order_id IN (SELECT id FROM orders WHERE group_buy_id = ?)`,
			// PX-37. A listed product's links are part of the group buy. No
			// proposal can be written meanwhile: that takes the group buy
			// FOR SHARE.
			`UPDATE proposals SET url = NULL, note = NULL WHERE group_buy_id = ? AND (url IS NOT NULL OR note IS NOT NULL)`,
			`UPDATE products SET source_url = NULL WHERE group_buy_id = ? AND proposed_by IS NOT NULL AND source_url IS NOT NULL`,
			`UPDATE product_specs SET source_url = NULL WHERE source_url IS NOT NULL
				AND product_id IN (SELECT id FROM products WHERE group_buy_id = ? AND proposed_by IS NOT NULL)`,
			`DELETE FROM proposers pr WHERE pr.group_buy_id = ? AND ` + noPendingProposal,
		},
	},
	{
		noun: "event",
		due: `SELECT e.id FROM events e WHERE e.archived_at <= ? AND (
			e.discord_webhook_url IS NOT NULL OR e.discord_webhook_failed_at IS NOT NULL
			OR EXISTS (SELECT 1 FROM registrations r JOIN payments p ON p.registration_id = r.id
				WHERE r.event_id = e.id AND p.account_last5 IS NOT NULL)
			OR EXISTS (SELECT 1 FROM registrations r WHERE r.event_id = e.id AND r.user_id IS NULL
				AND (r.walk_in_name <> '' OR r.note <> '')))
			ORDER BY e.id`,
		lock:         `SELECT id FROM events WHERE id = ? AND archived_at <= ? FOR UPDATE`,
		lockChildren: `SELECT id FROM registrations WHERE event_id = ? ORDER BY id FOR UPDATE`,
		clear: []string{
			// The channel's address goes with the personal data (NT-30).
			`UPDATE events SET discord_webhook_url = NULL, discord_webhook_failed_at = NULL WHERE id = ?
				AND (discord_webhook_url IS NOT NULL OR discord_webhook_failed_at IS NOT NULL)`,
			// A walk-in has no account to delete: what was typed about them goes
			// here. '' keeps the row a walk-in (RG-21).
			`UPDATE registrations SET walk_in_name = '', note = NULL WHERE event_id = ? AND user_id IS NULL
				AND (walk_in_name <> '' OR note <> '')`,
			`UPDATE payments SET account_last5 = NULL WHERE account_last5 IS NOT NULL
				AND registration_id IN (SELECT id FROM registrations WHERE event_id = ?)`,
		},
	},
}

// ClearArchivedPersonalData clears what A-13b lists of the group buys and
// events archived at before or earlier.
func (r *GroupBuyRepository) ClearArchivedPersonalData(ctx context.Context, before time.Time) (int64, error) {
	db := r.db.WithContext(ctx)
	var cleared int64
	var failed []error
	for _, kind := range archiveClears {
		var ids []string
		if err := db.Raw(kind.due, before).Scan(&ids).Error; err != nil {
			failed = append(failed, fmt.Errorf("finding archived %ss: %w", kind.noun, err))
			continue
		}
		for _, id := range ids {
			changed, err := clearArchived(db, kind, id, before)
			if err != nil {
				failed = append(failed, fmt.Errorf("clearing %s %s: %w", kind.noun, id, err))
				continue
			}
			if changed {
				cleared++
			}
		}
	}
	return cleared, errors.Join(failed...)
}

// clearArchived clears one group buy or event; false when there was nothing
// left to clear or it is no longer archived.
func clearArchived(db *gorm.DB, kind archiveClear, id string, before time.Time) (bool, error) {
	var rows int64
	err := db.Transaction(func(tx *gorm.DB) error {
		var locked, children []string
		if err := tx.Raw(kind.lock, id, before).Scan(&locked).Error; err != nil || len(locked) == 0 {
			return err
		}
		if err := tx.Raw(kind.lockChildren, id).Scan(&children).Error; err != nil {
			return err
		}
		for _, sql := range kind.clear {
			res := tx.Exec(sql, id)
			if res.Error != nil {
				return res.Error
			}
			rows += res.RowsAffected
		}
		return nil
	})
	return err == nil && rows > 0, err
}
