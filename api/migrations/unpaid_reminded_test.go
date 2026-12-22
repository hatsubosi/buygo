package migrations_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
	"github.com/hatsubosi/buygo/api/migrations"
)

// TestRule_NT19_MigrationAddsUnpaidReminded checks 00022: the rows stay, with
// the button never used, and the down step can be run again.
func TestRule_NT19_MigrationAddsUnpaidReminded(t *testing.T) {
	db := pgtest.New(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	p, err := migrations.NewProvider(sqlDB)
	require.NoError(t, err)
	ctx := context.Background()
	t.Cleanup(func() { _, _ = p.Up(ctx) }) // leave the schema as the other tests expect it
	_, err = p.DownTo(ctx, 21)
	require.NoError(t, err)

	creator := testid.ID("nt19-creator")
	mustExec(t, db, `INSERT INTO users (id, display_name, created_at) VALUES (?, 'c', now())`, creator)
	mustExec(t, db, `INSERT INTO group_buys (id, creator_id, title, source_currency, exchange_rate, status, updated_at)
		VALUES (?, ?, 'g', 'JPY', 0.2, 'draft', now())`, testid.ID("nt19-gb"), creator)
	mustExec(t, db, `INSERT INTO events (id, creator_id, title, start_time, end_time, status, updated_at)
		VALUES (?, ?, 'e', now(), now(), 'draft', now())`, testid.ID("nt19-ev"), creator)

	for range 2 {
		_, err = p.Up(ctx)
		require.NoError(t, err)
		for _, table := range []string{"group_buys", "events"} {
			var n int
			require.NoError(t, db.Raw(`SELECT count(*) FROM `+table+` WHERE unpaid_reminded_at IS NULL`).Scan(&n).Error)
			assert.Equal(t, 1, n, table)
		}
		_, err = p.DownTo(ctx, 21)
		require.NoError(t, err)
	}
}
