package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

// A passed deadline is found, marked once and recorded, and the channel loop's
// statements read it, take its message and mark the address that was used.
func TestRule_NT28_Statements(t *testing.T) {
	db := pgtest.New(t)
	ctx := context.Background()
	now := outboxT0
	creator := testid.ID("creator")
	seedUser(t, db, creator, "creator", "creator@example.com")
	gb := testid.ID("gb")
	const url = "https://discord.com/api/webhooks/1/abc"
	require.NoError(t, db.Exec(`INSERT INTO group_buys (id, creator_id, title, source_currency, exchange_rate,
		status, deadline, discord_webhook_url) VALUES (?, ?, 'title', 'JPY', 1, 'open', ?, ?)`,
		gb, creator, now.Add(-time.Minute), url).Error)
	repo := NewNotificationRepository(db)

	due, err := repo.DueDeadlines(ctx, now, true)
	require.NoError(t, err)
	require.Equal(t, []notify.Due{{ID: gb, Closed: true}}, due)
	for _, want := range []bool{true, false} {
		marked, err := repo.RecordDeadline(ctx, due[0], now, true, true)
		require.NoError(t, err)
		assert.Equal(t, want, marked)
	}

	rows, err := repo.ClaimPost(ctx, now, now.Add(-time.Minute))
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, notify.KindDiscordClosed, rows[0].Kind)
	channel, err := repo.Channel(ctx, gb)
	require.NoError(t, err)
	assert.Equal(t, []any{"title", url, false, lifecycle.Open}, []any{channel.Title, channel.Webhook, channel.Failed, channel.Status})

	require.NoError(t, repo.MarkWebhookFailed(ctx, gb, url+"old", now))
	channel, err = repo.Channel(ctx, gb)
	require.NoError(t, err)
	assert.False(t, channel.Failed, "another address")
	require.NoError(t, repo.MarkWebhookFailed(ctx, gb, url, now))
	channel, err = repo.Channel(ctx, gb)
	require.NoError(t, err)
	assert.True(t, channel.Failed)
}

// A reminder is read while the deadline is the one the scan marked.
func TestRule_NT29_Statements(t *testing.T) {
	db := pgtest.New(t)
	ctx := context.Background()
	now := outboxT0
	creator := testid.ID("creator")
	seedUser(t, db, creator, "creator", "creator@example.com")
	member := testid.ID("member")
	seedUser(t, db, member, "member", "member@example.com")
	require.NoError(t, db.Exec(`UPDATE users SET email_confirmed_at = ?, notify_deadline = true WHERE id = ?`, now, member).Error)
	gb, past := testid.ID("gb"), testid.ID("past")
	for _, id := range []string{gb, past} {
		require.NoError(t, db.Exec(`INSERT INTO group_buys (id, creator_id, title, source_currency, exchange_rate,
			status, deadline) VALUES (?, ?, 'title', 'JPY', 1, 'open', ?)`, id, creator, now.Add(2*time.Hour)).Error)
	}
	require.NoError(t, db.Exec(`UPDATE group_buys SET deadline = NULL WHERE id = ?`, past).Error)
	require.NoError(t, db.Exec(`INSERT INTO orders (id, group_buy_id, user_id, contact_platform, contact_handle, pickup_code, created_at, updated_at)
		VALUES (?, ?, ?, 'line', '@m', repeat('c', 43), now(), now())`, testid.ID("order"), past, member).Error)
	repo := NewNotificationRepository(db)

	marked, err := repo.RecordDeadline(ctx, notify.Due{ID: gb}, now, true, false)
	require.NoError(t, err)
	require.True(t, marked)
	assert.Equal(t, 1, outboxCount(t, db, `kind = 'deadline_soon'`))
	got, err := repo.Reminder(ctx, gb, member, now)
	require.NoError(t, err)
	assert.Equal(t, &notify.Reminder{Title: "title"}, got)
	got, err = repo.Reminder(ctx, gb, creator, now)
	require.NoError(t, err)
	assert.Nil(t, got)
}

// A change of creator ends several outbox rows at once: it locks them by id,
// as every writer of more than one does (A-20), however they lie in the table.
func TestRule_NT29_ForgottenRemindersAreLockedByID(t *testing.T) {
	db := pgtest.New(t)
	subject := testid.ID("gb")
	low, high := "00000000-0000-0000-0000-000000000001", "ffffffff-ffff-ffff-ffff-ffffffffffff"
	for _, id := range []string{high, low} { // stored the other way round
		require.NoError(t, db.Exec(`INSERT INTO notifications (id, kind, user_id, context_id, subject_id, created_at, not_before)
			VALUES (?, 'deadline_soon', ?, ?, ?, ?, ?)`, id, id, subject, subject, outboxT0, outboxT0).Error)
	}
	held := db.Begin()
	defer held.Rollback()
	require.NoError(t, held.Exec(`SELECT 1 FROM notifications WHERE id = ? FOR UPDATE`, low).Error)

	done := make(chan error, 1)
	go func() {
		done <- db.Transaction(func(tx *gorm.DB) error { return forgetReminders(tx, subject, outboxT0) })
	}()
	require.Eventually(t, func() bool {
		var waiting int64
		err := db.Raw(`SELECT count(*) FROM pg_stat_activity WHERE datname = current_database()
			AND wait_event_type = 'Lock'`).Scan(&waiting).Error
		return err == nil && waiting == 1
	}, 10*time.Second, 10*time.Millisecond)

	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		return tx.Exec(`SELECT 1 FROM notifications WHERE id = ? FOR UPDATE NOWAIT`, high).Error
	}), "the later row is not held while waiting for the earlier one")
	require.NoError(t, held.Commit().Error)
	require.NoError(t, <-done)
	assert.EqualValues(t, 2, outboxCount(t, db, `outcome = 'skipped'`))
}
