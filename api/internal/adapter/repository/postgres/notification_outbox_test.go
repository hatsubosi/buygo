package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

var outboxT0 = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

func pendingRow(kind notify.Kind, userID, subject string) notify.Pending {
	p := notify.Pending{Kind: kind, ContextID: testid.ID("context"), SubjectID: testid.ID(subject),
		CreatedAt: outboxT0, NotBefore: outboxT0.Add(notify.Delay)}
	if userID != "" {
		p.UserID = testid.ID(userID)
	}
	return p
}

func writeRows(t *testing.T, db *gorm.DB, rows ...notify.Pending) {
	t.Helper()
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error { return writeNotifications(tx, rows) }))
}

func outboxCount(t *testing.T, db *gorm.DB, where string) int {
	t.Helper()
	var n int
	require.NoError(t, db.Raw(`SELECT count(*) FROM notifications WHERE `+where).Scan(&n).Error)
	return n
}

// The write infers the partial NULLS NOT DISTINCT index: the same thing
// recorded twice while nothing has claimed it is one row, also for rows
// without a recipient; once claimed, it is recorded again (NT-01).
func TestRule_NT01_OutboxKeepsOneUnclaimedRowPerThing(t *testing.T) {
	db := pgtest.New(t)
	mine := pendingRow(notify.KindPaymentConfirmed, "user", "payment")

	writeRows(t, db, mine)
	later := mine
	later.NotBefore = mine.NotBefore.Add(time.Hour)
	writeRows(t, db, later)
	assert.Equal(t, 1, outboxCount(t, db, `true`))
	var notBefore time.Time
	require.NoError(t, db.Raw(`SELECT not_before FROM notifications`).Scan(&notBefore).Error)
	assert.True(t, notBefore.Equal(mine.NotBefore), "the first row keeps its time: %v", notBefore)

	// One statement may name the same thing twice.
	writeRows(t, db, mine, mine, pendingRow(notify.KindPaymentRejected, "user", "payment"))
	assert.Equal(t, 2, outboxCount(t, db, `true`))

	channel := pendingRow(notify.KindPaymentConfirmed, "", "payment")
	writeRows(t, db, channel)
	writeRows(t, db, channel)
	assert.Equal(t, 1, outboxCount(t, db, `user_id IS NULL`), "two rows without a recipient conflict")

	require.NoError(t, db.Exec(`UPDATE notifications SET claimed_at = ?`, outboxT0).Error)
	writeRows(t, db, mine)
	assert.Equal(t, 2, outboxCount(t, db, `kind = 'payment_confirmed' AND user_id IS NOT NULL`),
		"a claimed row is not the one a new event joins")
}

// A writer that finds its row already recorded holds it until it commits, so
// the sending loop cannot claim it and read the state from before the change
// (NT-01).
func TestRule_NT01_ARecordedRowIsNotClaimedBeforeItsWriterCommits(t *testing.T) {
	db := pgtest.New(t)
	row := pendingRow(notify.KindPaymentConfirmed, "user", "payment")
	writeRows(t, db, row)
	repo := NewNotificationRepository(db)
	claim := func() []notify.Row {
		rows, err := repo.Claim(context.Background(), notify.MailKinds, row.NotBefore, row.NotBefore.Add(-time.Minute))
		require.NoError(t, err)
		return rows
	}

	tx := db.Begin()
	require.NoError(t, tx.Error)
	defer tx.Rollback()
	require.NoError(t, writeNotifications(tx, []notify.Pending{row}))
	assert.Empty(t, claim(), "the writer has not committed")
	require.NoError(t, tx.Commit().Error)
	assert.Len(t, claim(), 1)
}
