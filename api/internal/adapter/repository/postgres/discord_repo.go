package postgres

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
)

// The webhook address is a secret (NT-25): it is in no GORM model and no
// domain object. The statements in this file store it and read it. Statements
// in account_repo.go, archive_clear.go and notification_outbox.go set its
// column to NULL or test whether it is NULL.

// webhookFlags adds to the columns of table whether the row has a webhook
// address and whether it stopped working, in the statement that loads it.
func webhookFlags(table string) string {
	return table + `.*, ` + table + `.discord_webhook_url IS NOT NULL AS discord_set, ` +
		table + `.discord_webhook_failed_at IS NOT NULL AS discord_failed`
}

// unlogged is for the statements whose values hold an address: at the info
// level, and for a slow or failed statement, the log writes the values.
func unlogged(db *gorm.DB) *gorm.DB {
	return db.Session(&gorm.Session{Logger: db.Logger.LogMode(logger.Silent)})
}

// setWebhook stores the address, NULL for "", and forgets that the one before
// did not work. The caller holds the row's lock.
func setWebhook(tx *gorm.DB, table, id, url string) error {
	return unlogged(tx).Exec(`UPDATE `+table+` SET discord_webhook_url = nullif(?, ''), discord_webhook_failed_at = NULL
		WHERE id = ?`, url, id).Error
}

// ClaimPost takes one due channel message; see notify.ChannelStore.
func (r *NotificationRepository) ClaimPost(ctx context.Context, now, leaseBefore time.Time) ([]notify.Row, error) {
	var found []struct {
		ID, Kind, ContextID, SubjectID string
		CreatedAt, ClaimedAt           time.Time
		Attempts, Deferrals            int
	}
	// One statement, so it commits on its own and holds nothing while the
	// message is posted.
	err := r.db.WithContext(ctx).Raw(`WITH head AS MATERIALIZED (
			SELECT id FROM notifications WHERE `+claimable+` AND not_before <= @now AND kind = ANY(@kinds)
			ORDER BY not_before, id LIMIT 1 FOR UPDATE SKIP LOCKED)
		UPDATE notifications SET claimed_at = @now, attempts = attempts + 1
		WHERE id IN (SELECT id FROM head)
		RETURNING id, kind, context_id, subject_id, created_at, claimed_at, attempts, deferrals`,
		map[string]any{"now": now, "stale": leaseBefore, "kinds": kindArray(notify.ChannelKinds)}).Scan(&found).Error
	if err != nil {
		return nil, txError(err)
	}
	rows := make([]notify.Row, len(found))
	for i, f := range found {
		rows[i] = notify.Row{ID: f.ID, Kind: notify.Kind(f.Kind), ContextID: f.ContextID, SubjectID: f.SubjectID,
			CreatedAt: f.CreatedAt, ClaimedAt: f.ClaimedAt, Attempts: f.Attempts, Deferrals: f.Deferrals}
	}
	return rows, nil
}

// Channel reads what a channel message is about; see notify.ChannelStore.
func (r *NotificationRepository) Channel(ctx context.Context, id string) (*notify.Channel, error) {
	var found []struct {
		IsEvent  bool
		Title    string
		Status   string
		Deadline *time.Time
		Reminded *time.Time
		Webhook  string
		Failed   bool
	}
	err := r.db.WithContext(ctx).Raw(`SELECT false AS is_event, title, status, deadline, deadline_reminded_for AS reminded,
			coalesce(discord_webhook_url, '') AS webhook, discord_webhook_failed_at IS NOT NULL AS failed
			FROM group_buys WHERE id = @id
		UNION ALL SELECT true, title, status, registration_deadline, deadline_reminded_for,
			coalesce(discord_webhook_url, ''), discord_webhook_failed_at IS NOT NULL
			FROM events WHERE id = @id`, map[string]any{"id": id}).Scan(&found).Error
	if err != nil || len(found) == 0 {
		return nil, err
	}
	f := found[0]
	return &notify.Channel{IsEvent: f.IsEvent, Title: f.Title, Status: lifecycle.FromText(f.Status),
		Deadline: f.Deadline, RemindedFor: f.Reminded, Webhook: f.Webhook, Failed: f.Failed}, nil
}

// MarkWebhookFailed marks the address that was just used; see
// notify.ChannelStore.
func (r *NotificationRepository) MarkWebhookFailed(ctx context.Context, id, webhook string, now time.Time) error {
	for _, table := range []string{"group_buys", "events"} {
		err := unlogged(r.db.WithContext(ctx)).Exec(`UPDATE `+table+` SET discord_webhook_failed_at = ?
			WHERE id = ? AND discord_webhook_url = ?`, now, id, webhook).Error
		if err != nil {
			return txError(err)
		}
	}
	return nil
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

// Notify is LifecycleTx's: letters, written with what was announced.
func (a *announcements) Notify(rows []notify.Pending) {
	for _, row := range rows {
		a.Announce(row, false)
	}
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
