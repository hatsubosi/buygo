package migrations_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
	"github.com/hatsubosi/buygo/api/migrations"
)

// The statement deploy/restore.sh runs after an import marks every unfinished
// notification skipped, and does nothing on a database from before them.
func TestRule_NT15_RestoreSkipsUnsent(t *testing.T) {
	script, err := os.ReadFile("../../deploy/restore.sh")
	require.NoError(t, err)
	_, rest, ok := strings.Cut(string(script), "<<'SQL'\n")
	require.True(t, ok)
	sql, _, ok := strings.Cut(rest, "\nSQL\n")
	require.True(t, ok)

	db := pgtest.New(t)
	for i, state := range []string{"NULL, NULL, NULL", "now(), NULL, NULL", "now(), now(), 'sent'"} {
		id := testid.ID("nt15-" + string(rune('a'+i)))
		mustExec(t, db, `INSERT INTO notifications (id, kind, user_id, context_id, subject_id, created_at, not_before, claimed_at, done_at, outcome)
			VALUES (?, 'payment_confirmed', ?, ?, ?, now(), now(), `+state+`)`, id, id, id, id)
	}
	// Deadlines: what closes within a day or closed within the last one was
	// perhaps told between the backup and now, so it counts as told.
	const hour = time.Hour
	cases := []struct {
		name, status string
		in           time.Duration
		soon, closed bool
	}{
		{"soon", "open", 2 * hour, true, false},
		{"almost a day", "open", 23 * hour, true, false},
		{"later", "open", 25 * hour, false, false},
		{"just passed", "open", -2 * hour, false, true},
		{"long passed", "open", -25 * hour, false, false},
		{"closed by hand", "closed", 2 * hour, false, false},
		{"draft", "draft", -2 * hour, false, false},
	}
	owner := testid.ID("nt15-owner")
	mustExec(t, db, `INSERT INTO users (id, display_name) VALUES (?, 'o')`, owner)
	for i, c := range cases {
		id, at := testid.ID("nt15-gb-"+c.name), time.Now().Add(c.in)
		mustExec(t, db, `INSERT INTO group_buys (id, creator_id, title, source_currency, exchange_rate, status, deadline)
			VALUES (?, ?, ?, 'TWD', 1, ?, ?)`, id, owner, c.name, c.status, at)
		mustExec(t, db, `INSERT INTO events (id, creator_id, title, start_time, end_time, status, registration_deadline)
			VALUES (?, ?, ?, now(), now(), ?, ?)`, testid.ID(fmt.Sprint("nt15-ev-", i)), owner, c.name, c.status, at)
	}

	require.NoError(t, db.Exec(sql).Error)
	for _, c := range cases {
		for table, deadline := range map[string]string{"group_buys": "deadline", "events": "registration_deadline"} {
			where := `SELECT count(*) FROM ` + table + ` WHERE title = '` + c.name + `' AND `
			assert.Equal(t, c.soon, count(t, db, where+`deadline_reminded_for = `+deadline) == 1, "%s %s soon", table, c.name)
			assert.Equal(t, c.closed, count(t, db, where+`deadline_closed_posted_for = `+deadline) == 1, "%s %s closed", table, c.name)
		}
	}
	assert.EqualValues(t, 2, count(t, db, `SELECT count(*) FROM notifications WHERE outcome = 'skipped'`))
	assert.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM notifications WHERE outcome = 'sent'`))
	assert.EqualValues(t, 0, count(t, db, `SELECT count(*) FROM notifications WHERE done_at IS NULL`))

	sqlDB, err := db.DB()
	require.NoError(t, err)
	p, err := migrations.NewProvider(sqlDB)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = p.Up(context.Background()) })
	_, err = p.DownTo(context.Background(), 23)
	require.NoError(t, err)
	assert.NoError(t, db.Exec(sql).Error, "no columns for the marks, the rows are still skipped")
	_, err = p.DownTo(context.Background(), 19)
	require.NoError(t, err)
	assert.NoError(t, db.Exec(sql).Error, "no table, nothing to do")
}
