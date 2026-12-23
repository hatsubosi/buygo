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

// TestMigrations_ProposedProducts checks 00025 (PX-01, PX-18): the group buys
// that existed take proposals off with a limit of 20 and their products are
// proposed by nobody, the CHECK keeps the limit at 1 to 50, and the down step
// refuses while a proposed product exists (dropping the column would show it
// to everyone).
func TestMigrations_ProposedProducts(t *testing.T) {
	db := pgtest.New(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	p, err := migrations.NewProvider(sqlDB)
	require.NoError(t, err)
	ctx := context.Background()
	t.Cleanup(func() { _, _ = p.Up(ctx) }) // leave the schema as the other tests expect it

	_, err = p.DownTo(ctx, 24)
	require.NoError(t, err)
	usr, gb, prod := testid.ID("pp-user"), testid.ID("pp-gb"), testid.ID("pp-prod")
	mustExec(t, db, `INSERT INTO users (id, display_name) VALUES (?, 'u')`, usr)
	mustExec(t, db, `INSERT INTO group_buys (id, creator_id, title, source_currency, exchange_rate) VALUES (?, ?, 'g', 'JPY', 0.215)`, gb, usr)
	mustExec(t, db, `INSERT INTO products (id, group_buy_id, name, price_original, price_final, sort_order) VALUES (?, ?, 'p', 1000, 215, 0)`, prod, gb)

	_, err = p.Up(ctx)
	require.NoError(t, err)
	assert.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM group_buys WHERE NOT proposals_open AND proposal_pending_limit = 20`))
	assert.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM products WHERE proposed_by IS NULL`))

	for _, limit := range []int{0, 51} {
		assert.Error(t, db.Exec(`UPDATE group_buys SET proposal_pending_limit = ?`, limit).Error, "limit %d", limit)
	}
	for _, limit := range []int{1, 50} {
		mustExec(t, db, `UPDATE group_buys SET proposal_pending_limit = ?`, limit)
	}
	assert.Error(t, db.Exec(`UPDATE products SET proposed_by = ?`, testid.ID("pp-nobody")).Error, "no such user")

	mustExec(t, db, `UPDATE products SET proposed_by = ?`, usr)
	_, err = p.DownTo(ctx, 24)
	require.ErrorContains(t, err, "proposed products")
	assert.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM products WHERE proposed_by IS NOT NULL`), "nothing was dropped")

	mustExec(t, db, `UPDATE products SET proposed_by = NULL`)
	_, err = p.DownTo(ctx, 24)
	require.NoError(t, err)
	assert.EqualValues(t, 0, count(t, db, `SELECT count(*) FROM information_schema.columns
		WHERE table_schema = current_schema() AND column_name IN ('proposals_open', 'proposal_pending_limit', 'proposed_by')`))

	_, err = p.Up(ctx)
	require.NoError(t, err, "and up again")
}
