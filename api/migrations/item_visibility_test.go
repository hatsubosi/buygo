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

// TestMigrations_ItemVisibility checks that a group buy and an event that
// existed before the migration read as everyone after it, that a new row
// without a value is everyone, that the tables refuse any other text, and
// that the down step removes the column and the up step brings it back
// (GB-25, EV-07).
func TestMigrations_ItemVisibility(t *testing.T) {
	db := pgtest.New(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	p, err := migrations.NewProvider(sqlDB)
	require.NoError(t, err)
	ctx := context.Background()
	t.Cleanup(func() { _, _ = p.Up(ctx) }) // leave the schema as the other tests expect it

	// Back to the schema before the migration, and rows as they were then.
	_, err = p.DownTo(ctx, 14)
	require.NoError(t, err)
	for _, table := range []string{"group_buys", "events"} {
		var n int
		require.NoError(t, db.Raw(`SELECT count(*) FROM information_schema.columns WHERE table_name = ? AND column_name = 'visibility'`, table).Scan(&n).Error)
		assert.Zero(t, n, "%s has no visibility column after the down step", table)
	}
	owner := testid.ID("u")
	mustExec(t, db, `INSERT INTO users (id, display_name, role, created_at) VALUES (?, 'A', 'organizer', now())`, owner)
	mustExec(t, db, `INSERT INTO group_buys (id, creator_id, title, source_currency, exchange_rate, status, updated_at)
		VALUES (?, ?, 'gb', 'JPY', 0.2, 'open', now())`, testid.ID("g"), owner)
	mustExec(t, db, `INSERT INTO events (id, creator_id, title, start_time, end_time, status, updated_at)
		VALUES (?, ?, 'ev', now(), now(), 'open', now())`, testid.ID("e"), owner)

	_, err = p.Up(ctx)
	require.NoError(t, err)

	for table, id := range map[string]string{"group_buys": testid.ID("g"), "events": testid.ID("e")} {
		var v string
		require.NoError(t, db.Raw(`SELECT visibility FROM `+table+` WHERE id = ?`, id).Scan(&v).Error)
		assert.Equal(t, "everyone", v, "%s: the row that existed before", table)

		assert.NoError(t, db.Exec(`UPDATE `+table+` SET visibility = 'signed_in' WHERE id = ?`, id).Error, table)
		assert.NoError(t, db.Exec(`UPDATE `+table+` SET visibility = 'everyone' WHERE id = ?`, id).Error, table)
		for _, bad := range []string{"", "nobody", "Everyone", "signed-in"} {
			assert.Error(t, db.Exec(`UPDATE `+table+` SET visibility = ? WHERE id = ?`, bad, id).Error, "%s refuses %q", table, bad)
		}
		assert.Error(t, db.Exec(`UPDATE `+table+` SET visibility = NULL WHERE id = ?`, id).Error, "%s refuses null", table)
	}

	mustExec(t, db, `INSERT INTO group_buys (id, creator_id, title, source_currency, exchange_rate, status, updated_at)
		VALUES (?, ?, 'gb2', 'JPY', 0.2, 'draft', now())`, testid.ID("g2"), owner)
	var v string
	require.NoError(t, db.Raw(`SELECT visibility FROM group_buys WHERE id = ?`, testid.ID("g2")).Scan(&v).Error)
	assert.Equal(t, "everyone", v, "a new row that does not say")
}
