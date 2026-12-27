package postgres

import (
	"context"
	"time"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/domain/notify"
)

// scanned is what the deadline scan needs to know of group buys or events.
type scanned struct {
	ownerKind
	deadline string
	// joined holds what people do with one: their orders or registrations.
	joined  string
	isEvent bool
}

var scannedKinds = []scanned{
	{ownerKind: groupBuyKind, deadline: "deadline", joined: "orders"},
	{ownerKind: eventKind, deadline: "registration_deadline", joined: "registrations", isEvent: true},
}

func scannedOf(isEvent bool) scanned {
	if isEvent {
		return scannedKinds[1]
	}
	return scannedKinds[0]
}

// remindees selects who a reminder about the group buy or event @id of
// @creator is for (NT-29): people who joined another of the creator's, have
// not joined this one, do not run it and want the reminder. It is read both
// when the reminder is recorded and when it is sent.
func (k scanned) remindees() string {
	return `SELECT DISTINCT j.user_id FROM ` + k.table + ` g
		JOIN ` + k.joined + ` j ON j.` + k.inviteColumn + ` = g.id
		JOIN users u ON u.id = j.user_id
		WHERE g.creator_id = @creator AND g.id <> @id AND u.id <> @creator
		AND u.notify_deadline AND coalesce(u.email, '') <> '' AND u.email_confirmed_at IS NOT NULL
		AND u.deleted_at IS NULL AND u.suspended_at IS NULL
		AND NOT EXISTS (SELECT 1 FROM ` + k.managersTable + ` m WHERE m.` + k.inviteColumn + ` = @id AND m.user_id = u.id)
		AND NOT EXISTS (SELECT 1 FROM ` + k.joined + ` x WHERE x.` + k.inviteColumn + ` = @id AND x.user_id = u.id)`
}

// due is the condition of NT-28 for the rows of one window.
func (k scanned) due(closed bool, now time.Time) (string, map[string]any) {
	mark, from, to := "deadline_reminded_for", now.Add(notify.DeadlineSoonLeast), now.Add(notify.DeadlineSoonMost)
	if closed {
		mark, from, to = "deadline_closed_posted_for", now.Add(-notify.ClosedPostedWithin), now
	}
	return `status = 'open' AND ` + k.deadline + ` BETWEEN @from AND @to AND ` + mark + ` IS DISTINCT FROM ` + k.deadline,
		map[string]any{"from": from, "to": to}
}

// DueDeadlines lists what the scan has to act on; see notify.DeadlineStore.
func (r *NotificationRepository) DueDeadlines(ctx context.Context, now time.Time, closed bool) ([]notify.Due, error) {
	var out []notify.Due
	for _, k := range scannedKinds {
		windows := []bool{false}
		if closed {
			windows = append(windows, true)
		}
		for _, passed := range windows {
			where, args := k.due(passed, now)
			var ids []string
			err := r.db.WithContext(ctx).Raw(`SELECT id FROM `+k.table+` WHERE `+where+` ORDER BY `+k.deadline+`, id`, args).
				Scan(&ids).Error
			if err != nil {
				return nil, txError(err)
			}
			for _, id := range ids {
				out = append(out, notify.Due{ID: id, IsEvent: k.isEvent, Closed: passed})
			}
		}
	}
	return out, nil
}

// RecordDeadline marks one deadline and records what there is to tell; see
// notify.DeadlineStore. The row is locked first and the outbox written last,
// the order every writer takes; a row somebody holds is skipped.
func (r *NotificationRepository) RecordDeadline(ctx context.Context, d notify.Due, now time.Time, letters, messages bool) (bool, error) {
	k := scannedOf(d.IsEvent)
	marked := false
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		where, args := k.due(d.Closed, now)
		args["id"] = d.ID
		var found []string
		err := tx.Raw(`SELECT id FROM `+k.table+` WHERE id = @id AND `+where+` FOR NO KEY UPDATE SKIP LOCKED`, args).
			Scan(&found).Error
		if err != nil || len(found) == 0 {
			return err
		}
		mark := "deadline_reminded_for"
		if d.Closed {
			mark = "deadline_closed_posted_for"
		}
		// updated_at stays: nothing anyone edits has changed.
		if err := tx.Exec(`UPDATE `+k.table+` SET `+mark+` = `+k.deadline+` WHERE id = ?`, d.ID).Error; err != nil {
			return err
		}
		marked = true
		rows, err := deadlineNotices(tx, d, now, letters, messages)
		if err != nil {
			return err
		}
		return writeNotifications(tx, rows)
	})
	if err != nil {
		return false, txError(err)
	}
	return marked, nil
}

// deadlineNotices is what a marked deadline has to tell. writeNotifications
// drops the channel message of a group buy or event without a webhook.
func deadlineNotices(tx *gorm.DB, d notify.Due, now time.Time, letters, messages bool) ([]notify.Pending, error) {
	if d.Closed {
		if !messages {
			return nil, nil
		}
		return []notify.Pending{notify.Post(notify.KindDiscordClosed, d.ID, now)}, nil
	}
	var rows []notify.Pending
	if messages {
		// No channel row is written when the subject has a discord_opened row
		// created within the last hour, or a discord_deadline_soon row
		// created within the last 24 hours that is unfinished or has the
		// outcome sent (NT-28).
		var heard bool
		err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM notifications WHERE subject_id = @id AND user_id IS NULL
			AND (kind = @opened AND created_at > @hour
				OR kind = @soon AND created_at > @day AND (done_at IS NULL OR outcome = @sent)))`,
			map[string]any{"id": d.ID, "opened": string(notify.KindDiscordOpened), "hour": now.Add(-time.Hour),
				"soon": string(notify.KindDiscordDeadlineSoon), "day": now.Add(-24 * time.Hour),
				"sent": string(notify.OutcomeSent)}).Scan(&heard).Error
		if err != nil {
			return nil, err
		}
		if !heard {
			rows = append(rows, notify.Post(notify.KindDiscordDeadlineSoon, d.ID, now))
		}
	}
	if !letters {
		return rows, nil
	}
	k := scannedOf(d.IsEvent)
	var creator []string
	err := tx.Raw(`SELECT creator_id FROM `+k.table+` WHERE id = ? AND visibility = 'everyone'`, d.ID).Scan(&creator).Error
	if err != nil || len(creator) == 0 {
		return rows, err
	}
	var users []string
	// One reminder a day to a person about one, however often its deadline
	// is changed. A row that was skipped or given up told them nothing.
	err = tx.Raw(k.remindees()+` AND NOT EXISTS (SELECT 1 FROM notifications n WHERE n.kind = @kind
		AND n.subject_id = @id AND n.user_id = u.id AND n.created_at > @day
		AND (n.done_at IS NULL OR n.outcome = @sent)) ORDER BY j.user_id`,
		map[string]any{"creator": creator[0], "id": d.ID, "kind": string(notify.KindDeadlineSoon),
			"day": now.Add(-24 * time.Hour), "sent": string(notify.OutcomeSent)}).Scan(&users).Error
	if err != nil {
		return nil, err
	}
	for _, u := range users {
		rows = append(rows, notify.Pending{Kind: notify.KindDeadlineSoon, UserID: u, ContextID: d.ID, SubjectID: d.ID,
			CreatedAt: now, NotBefore: now.Add(notify.Delay)})
	}
	return rows, nil
}

// Reminder reads what a deadline reminder to userID is about, nil once it may
// no longer be told: the group buy or event is not open to everyone with the
// deadline the scan saw, or the person is no longer one to remind.
func (r *NotificationRepository) Reminder(ctx context.Context, id, userID string, now time.Time) (*notify.Reminder, error) {
	db := r.reader(ctx)
	for _, k := range scannedKinds {
		var found []struct{ Title, CreatorID string }
		err := db.Raw(`SELECT title, creator_id FROM `+k.table+` WHERE id = ? AND status = 'open'
			AND visibility = 'everyone' AND `+k.deadline+` > ? AND `+k.deadline+` = deadline_reminded_for`, id, now).
			Scan(&found).Error
		if err != nil {
			return nil, err
		}
		if len(found) == 0 {
			continue
		}
		var users []string
		err = db.Raw(k.remindees()+` AND u.id = @user`,
			map[string]any{"creator": found[0].CreatorID, "id": id, "user": userID}).Scan(&users).Error
		if err != nil || len(users) == 0 {
			return nil, err
		}
		return &notify.Reminder{Title: found[0].Title, IsEvent: k.isEvent}, nil
	}
	return nil, nil
}

// forgetReminders ends the unsent reminders about a group buy or event whose
// creator changes: they were for the members of the one before. The outbox
// is the last lock layer, and more than one row of it is locked by id (A-20).
func forgetReminders(tx *gorm.DB, id string, now time.Time) error {
	return tx.Exec(`UPDATE notifications SET done_at = ?, outcome = ? WHERE id IN (SELECT id FROM notifications
		WHERE kind = ? AND subject_id = ? AND done_at IS NULL ORDER BY id FOR UPDATE)`,
		now, string(notify.OutcomeSkipped), string(notify.KindDeadlineSoon), id).Error
}
