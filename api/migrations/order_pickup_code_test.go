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

// TestMigrations_OrderPickupCode checks that the orders that existed before
// 00017 survive it with a code of their own each, that the column has the
// constraints of docs/schema.sql (QR-03), and that the down step removes
// only the column.
func TestMigrations_OrderPickupCode(t *testing.T) {
	db := pgtest.New(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	p, err := migrations.NewProvider(sqlDB)
	require.NoError(t, err)
	ctx := context.Background()
	t.Cleanup(func() { _, _ = p.Up(ctx) }) // leave the schema as the other tests expect it

	columns := func() int {
		var n int
		require.NoError(t, db.Raw(`SELECT count(*) FROM information_schema.columns WHERE table_name = 'orders' AND column_name = 'pickup_code'`).Scan(&n).Error)
		return n
	}
	gb := testid.ID("pc-gb")
	_, err = p.DownTo(ctx, 16)
	require.NoError(t, err)
	assert.Zero(t, columns(), "no column after the down step")
	mustExec(t, db, `INSERT INTO users (id, display_name) VALUES (?, 'org')`, testid.ID("pc-org"))
	mustExec(t, db, `INSERT INTO group_buys (id, title, creator_id, source_currency, exchange_rate) VALUES (?, 'gb', ?, 'JPY', 0.2)`, gb, testid.ID("pc-org"))
	insert := `INSERT INTO orders (id, group_buy_id, user_id, contact_platform, contact_handle, created_at) VALUES (?, ?, ?, 'line', '@buyer', now())`
	for _, name := range []string{"pc-a", "pc-b", "pc-c"} {
		mustExec(t, db, `INSERT INTO users (id, display_name) VALUES (?, 'buyer')`, testid.ID(name))
		mustExec(t, db, insert, testid.ID(name+"-order"), gb, testid.ID(name))
	}

	codes := func() []string {
		var out []string
		require.NoError(t, db.Raw(`SELECT pickup_code FROM orders ORDER BY id`).Scan(&out).Error)
		return out
	}
	_, err = p.Up(ctx)
	require.NoError(t, err)
	got := codes()
	require.Len(t, got, 3, "the orders that existed survive the up step")
	seen := map[string]bool{}
	for _, c := range got {
		assert.GreaterOrEqual(t, len(c), 22)
		assert.False(t, seen[c], "each order has its own code")
		seen[c] = true
	}

	mustExec(t, db, `INSERT INTO users (id, display_name) VALUES (?, 'buyer')`, testid.ID("pc-d"))
	with := `INSERT INTO orders (id, group_buy_id, user_id, contact_platform, contact_handle, pickup_code, created_at) VALUES (?, ?, ?, 'line', '@buyer', ?, now())`
	assert.Error(t, db.Exec(insert, testid.ID("pc-d-order"), gb, testid.ID("pc-d")).Error, "no default: a code is required")
	assert.Error(t, db.Exec(with, testid.ID("pc-d-order"), gb, testid.ID("pc-d"), "short").Error, "shorter than 22")
	assert.Error(t, db.Exec(with, testid.ID("pc-d-order"), gb, testid.ID("pc-d"), got[0]).Error, "unique")
	assert.NoError(t, db.Exec(with, testid.ID("pc-d-order"), gb, testid.ID("pc-d"), "0123456789012345678901").Error)

	// Down and up again: the column goes and comes back, the rows stay.
	_, err = p.DownTo(ctx, 16)
	require.NoError(t, err)
	assert.Zero(t, columns())
	var orders int
	require.NoError(t, db.Raw(`SELECT count(*) FROM orders`).Scan(&orders).Error)
	assert.Equal(t, 4, orders)
	_, err = p.Up(ctx)
	require.NoError(t, err)
	assert.Len(t, codes(), 4)
}
