package migrations_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
	"github.com/hatsubosi/buygo/api/migrations"
)

// TestMigrations_ArchivedAt rolls 00010 back and applies it again over rows
// in every status: those archived before it start counting when it runs
// (GB-22, EV-04), the others have no time, and status and time stay together.
func TestMigrations_ArchivedAt(t *testing.T) {
	db := pgtest.New(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	ctx := context.Background()
	p, err := migrations.NewProvider(sqlDB)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = p.Up(ctx) })

	_, err = p.DownTo(ctx, 9)
	require.NoError(t, err, "down")
	for _, table := range []string{"group_buys", "events"} {
		assert.NotContains(t, tableColumns(t, db, table), "archived_at")
	}

	owner := testid.ID("u")
	mustExec(t, db, `INSERT INTO users (id, display_name, role, created_at) VALUES (?, 'A', 'organizer', now())`, owner)
	for _, st := range []string{"draft", "open", "closed", "archived"} {
		mustExec(t, db, `INSERT INTO group_buys (id, creator_id, title, source_currency, exchange_rate, status, updated_at)
			VALUES (?, ?, 'gb', 'JPY', 0.2, ?, now() - interval '1 year')`, testid.ID("g-"+st), owner, st)
		mustExec(t, db, `INSERT INTO events (id, creator_id, title, start_time, end_time, status, updated_at)
			VALUES (?, ?, 'ev', now(), now(), ?, now() - interval '1 year')`, testid.ID("e-"+st), owner, st)
	}

	_, err = p.Up(ctx)
	require.NoError(t, err, "up again")
	for _, table := range []string{"group_buys", "events"} {
		var rows []struct {
			Status     string
			ArchivedAt *time.Time
		}
		require.NoError(t, db.Raw(`SELECT status, archived_at FROM `+table).Scan(&rows).Error)
		require.Len(t, rows, 4)
		for _, r := range rows {
			if r.Status != "archived" {
				assert.Nil(t, r.ArchivedAt, "%s %s", table, r.Status)
				continue
			}
			require.NotNil(t, r.ArchivedAt, table)
			assert.WithinDuration(t, time.Now(), *r.ArchivedAt, time.Minute, "%s counts from the migration", table)
		}
		assert.Error(t, db.Exec(`UPDATE `+table+` SET status = 'archived' WHERE status = 'closed'`).Error, "%s archived without a time", table)
		assert.Error(t, db.Exec(`UPDATE `+table+` SET status = 'closed' WHERE status = 'archived'`).Error, "%s restored with the time kept", table)
		assert.NoError(t, db.Exec(`UPDATE `+table+` SET status = 'closed', archived_at = NULL WHERE status = 'archived'`).Error, table)
	}
}
