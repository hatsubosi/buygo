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

// TestMigrations_BundleProducts checks 00029 (BD-01): the products and specs
// that existed stay as they were and are no bundles, the CHECKs keep the
// bundle columns together, and the down step refuses while a bundle product
// exists (without the columns anyone could order it by the piece).
func TestMigrations_BundleProducts(t *testing.T) {
	db := pgtest.New(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	p, err := migrations.NewProvider(sqlDB)
	require.NoError(t, err)
	ctx := context.Background()
	t.Cleanup(func() { _, _ = p.Up(ctx) }) // leave the schema as the other tests expect it

	_, err = p.DownTo(ctx, 28)
	require.NoError(t, err)
	usr, gb, prod, spec, def := testid.ID("bp-user"), testid.ID("bp-gb"), testid.ID("bp-prod"), testid.ID("bp-spec"), testid.ID("bp-def")
	mustExec(t, db, `INSERT INTO users (id, display_name) VALUES (?, 'u')`, usr)
	mustExec(t, db, `INSERT INTO group_buys (id, creator_id, title, source_currency, exchange_rate) VALUES (?, ?, 'g', 'JPY', 0.215)`, gb, usr)
	mustExec(t, db, `INSERT INTO products (id, group_buy_id, name, price_original, price_final, sort_order) VALUES (?, ?, 'p', 1000, 215, 0)`, prod, gb)
	mustExec(t, db, `INSERT INTO product_specs (id, product_id, name, is_default, price_final, max_quantity) VALUES (?, ?, 'S', false, 215, 5)`, spec, prod)
	other := testid.ID("bp-other")
	mustExec(t, db, `INSERT INTO products (id, group_buy_id, name, price_original, price_final, sort_order) VALUES (?, ?, 'o', 100, 22, 1)`, other, gb)
	mustExec(t, db, `INSERT INTO product_specs (id, product_id, name, is_default, price_final) VALUES (?, ?, '', true, 22)`, def, other)

	rows := func() []string {
		var out []string
		require.NoError(t, db.Raw(`SELECT concat_ws(' ', p.id, p.name, p.price_original, p.price_final, s.id, s.name, s.price_final, s.max_quantity)
			FROM products p JOIN product_specs s ON s.product_id = p.id ORDER BY p.id, s.id`).Scan(&out).Error)
		return out
	}
	before := rows()

	_, err = p.Up(ctx)
	require.NoError(t, err)
	assert.Equal(t, before, rows())
	assert.EqualValues(t, 2, count(t, db, `SELECT count(*) FROM products WHERE bundle_opening IS NULL AND bundle_max IS NULL`))
	assert.EqualValues(t, 2, count(t, db, `SELECT count(*) FROM product_specs WHERE bundle_quantity IS NULL`))

	set := `UPDATE products SET bundle_opening = ?, bundle_max = ? WHERE id = ?`
	for name, args := range map[string][]any{
		"an opening without a maximum":   {"members", nil},
		"a maximum without an opening":   {nil, 3},
		"maximum 0":                      {"members", 0},
		"maximum 101":                    {"managers", 101},
		"an opening that does not exist": {"all", 3},
	} {
		assert.Error(t, db.Exec(set, append(args, prod)...).Error, name)
	}
	for _, args := range [][]any{{"managers", 1}, {"members", 100}} {
		mustExec(t, db, set, append(args, prod)...)
	}
	assert.Error(t, db.Exec(`UPDATE products SET proposed_by = ? WHERE id = ?`, usr, prod).Error, "a proposed product is never a bundle")

	quantity := `UPDATE product_specs SET bundle_quantity = ?, price_original = ?, max_quantity = ? WHERE id = ?`
	for name, args := range map[string][]any{
		"quantity 0":                {0, "100", nil, spec},
		"quantity 1001":             {1001, "100", nil, spec},
		"without an original price": {1, nil, nil, spec},
		"with a cap":                {1, "100", 5, spec},
		"the default spec":          {1, nil, nil, def},
	} {
		assert.Error(t, db.Exec(quantity, args...).Error, name)
	}
	// The baseline already forbids a default spec an original price, so the
	// check's own "not the default spec" shows only with that one set aside.
	tx := db.Begin()
	require.NoError(t, tx.Error)
	require.NoError(t, tx.Exec(`ALTER TABLE product_specs DROP CONSTRAINT product_specs_default_price_check`).Error)
	assert.ErrorContains(t, tx.Exec(quantity, 1, "100", nil, def).Error, "product_specs_bundle_check")
	require.NoError(t, tx.Rollback().Error)
	mustExec(t, db, quantity, 1, "100", nil, spec)
	mustExec(t, db, quantity, 1000, "100", nil, spec)

	_, err = p.DownTo(ctx, 28)
	require.ErrorContains(t, err, "bundle products exist")
	assert.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM products WHERE bundle_opening = 'members' AND bundle_max = 100`), "nothing was dropped")
	assert.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM product_specs WHERE bundle_quantity = 1000`), "nothing was dropped")

	mustExec(t, db, `UPDATE product_specs SET bundle_quantity = NULL, price_original = NULL, max_quantity = 5 WHERE id = ?`, spec)
	mustExec(t, db, set, nil, nil, prod)
	_, err = p.DownTo(ctx, 28)
	require.NoError(t, err)
	assert.EqualValues(t, 0, count(t, db, `SELECT count(*) FROM information_schema.columns
		WHERE table_schema = current_schema() AND column_name IN ('bundle_opening', 'bundle_max', 'bundle_quantity')`))
	assert.Equal(t, before, rows())

	_, err = p.Up(ctx)
	require.NoError(t, err, "and up again")
	assert.Equal(t, before, rows())
}
