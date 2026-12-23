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
	isEvent  bool
}

var scannedKinds = []scanned{
	{ownerKind: groupBuyKind, deadline: "deadline"},
	{ownerKind: eventKind, deadline: "registration_deadline", isEvent: true},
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
func (r *NotificationRepository) RecordDeadline(ctx context.Context, d notify.Due, now time.Time, messages bool) (bool, error) {
	k := scannedKinds[0]
	if d.IsEvent {
		k = scannedKinds[1]
	}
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
		rows, err := deadlineNotices(tx, d, now, messages)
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
func deadlineNotices(tx *gorm.DB, d notify.Due, now time.Time, messages bool) ([]notify.Pending, error) {
	if !messages {
		return nil, nil
	}
	if d.Closed {
		return []notify.Pending{notify.Post(notify.KindDiscordClosed, d.ID, now)}, nil
	}
	var justOpened bool
	err := tx.Raw(`SELECT EXISTS (SELECT 1 FROM notifications WHERE kind = ? AND subject_id = ? AND user_id IS NULL
		AND created_at > ?)`, string(notify.KindDiscordOpened), d.ID, now.Add(-time.Hour)).Scan(&justOpened).Error
	if err != nil || justOpened {
		return nil, err
	}
	return []notify.Pending{notify.Post(notify.KindDiscordDeadlineSoon, d.ID, now)}, nil
}
