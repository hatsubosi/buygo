package migrations_test

import (
	"context"
	"os"
	"strings"
	"testing"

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
	require.NoError(t, db.Exec(sql).Error)
	assert.EqualValues(t, 2, count(t, db, `SELECT count(*) FROM notifications WHERE outcome = 'skipped'`))
	assert.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM notifications WHERE outcome = 'sent'`))
	assert.EqualValues(t, 0, count(t, db, `SELECT count(*) FROM notifications WHERE done_at IS NULL`))

	sqlDB, err := db.DB()
	require.NoError(t, err)
	p, err := migrations.NewProvider(sqlDB)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = p.Up(context.Background()) })
	_, err = p.DownTo(context.Background(), 19)
	require.NoError(t, err)
	assert.NoError(t, db.Exec(sql).Error, "no table, nothing to do")
}
