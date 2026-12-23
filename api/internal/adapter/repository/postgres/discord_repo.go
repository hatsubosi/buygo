package postgres

import (
	"context"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
)

// The webhook address is a secret that is only written and sent to (NT-25):
// it is in no GORM model and no domain object, and these statements are the
// only ones that name its column.

// webhookFlags adds to the columns of table whether the row has a webhook
// address and whether it stopped working, in the statement that loads it.
func webhookFlags(table string) string {
	return table + `.*, ` + table + `.discord_webhook_url IS NOT NULL AS discord_set, ` +
		table + `.discord_webhook_failed_at IS NOT NULL AS discord_failed`
}

// setWebhook stores the address, NULL for "", and forgets that the one before
// did not work. The caller holds the row's lock.
func setWebhook(tx *gorm.DB, table, id, url string) error {
	return tx.Exec(`UPDATE `+table+` SET discord_webhook_url = nullif(?, ''), discord_webhook_failed_at = NULL
		WHERE id = ?`, url, id).Error
}

// announcements collects what a status change says, to be recorded after it.
type announcements struct {
	rows []struct {
		row  notify.Pending
		once bool
	}
}

// Announce is LifecycleTx's.
func (a *announcements) Announce(row notify.Pending, oncePerDeadline bool) {
	a.rows = append(a.rows, struct {
		row  notify.Pending
		once bool
	}{row, oncePerDeadline})
}

// record writes what was announced about the row id of table, whose deadline
// is in the column deadline. The outbox is the last lock layer, and the
// caller already holds the row.
func (a *announcements) record(tx *gorm.DB, table, deadline, id string) error {
	var rows []notify.Pending
	for _, n := range a.rows {
		if n.once {
			// updated_at stays: nothing anyone edits has changed.
			res := tx.Exec(`UPDATE `+table+` SET deadline_closed_posted_for = `+deadline+`
				WHERE id = ? AND `+deadline+` IS NOT NULL AND deadline_closed_posted_for IS DISTINCT FROM `+deadline, id)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				continue
			}
		}
		rows = append(rows, n.row)
	}
	return writeNotifications(tx, rows)
}

// SetDiscordWebhook locks the group buy row, lets check decide, and stores
// the webhook address.
func (r *GroupBuyRepository) SetDiscordWebhook(ctx context.Context, id, url string, check func(current *groupbuy.GroupBuy) error) (*groupbuy.GroupBuy, error) {
	if id == "" {
		return nil, domainerr.ErrNotFound
	}
	var updated *groupbuy.GroupBuy
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		current, err := lockGroupBuy(tx, id)
		if err != nil {
			return err
		}
		if err := check(current); err != nil {
			return err
		}
		if err := setWebhook(tx, "group_buys", id, url); err != nil {
			return err
		}
		updated, err = getGroupBuy(tx, id)
		return err
	})
	if err != nil {
		return nil, txError(err)
	}
	return updated, nil
}

// SetDiscordWebhook locks the event row, lets check decide, and stores the
// webhook address.
func (r *EventRepository) SetDiscordWebhook(ctx context.Context, id, url string, check func(current *event.Event) error) (*event.Event, error) {
	if id == "" {
		return nil, domainerr.ErrNotFound
	}
	var updated *event.Event
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		current, err := lockEvent(tx, id)
		if err != nil {
			return err
		}
		if err := check(current); err != nil {
			return err
		}
		if err := setWebhook(tx, "events", id, url); err != nil {
			return err
		}
		updated, err = getEvent(tx, id)
		return err
	})
	if err != nil {
		return nil, txError(err)
	}
	return updated, nil
}
