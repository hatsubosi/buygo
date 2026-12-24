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

// TestMigrations_Bundles checks 00030 (BD-09): the orders and lines that
// existed stay as they were and belong to no bundle, the constraints keep a
// line in a bundle of its own product, and the down step refuses while an
// opened bundle exists (who holds which piece would be lost).
func TestMigrations_Bundles(t *testing.T) {
	db := pgtest.New(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	p, err := migrations.NewProvider(sqlDB)
	require.NoError(t, err)
	ctx := context.Background()
	t.Cleanup(func() { _, _ = p.Up(ctx) }) // leave the schema as the other tests expect it

	_, err = p.DownTo(ctx, 29)
	require.NoError(t, err)
	usr, gb, order, item := testid.ID("bn-user"), testid.ID("bn-gb"), testid.ID("bn-order"), testid.ID("bn-item")
	prod, spec := testid.ID("bn-prod"), testid.ID("bn-spec")
	other, otherSpec := testid.ID("bn-other"), testid.ID("bn-other-spec")
	mustExec(t, db, `INSERT INTO users (id, display_name) VALUES (?, 'u')`, usr)
	mustExec(t, db, `INSERT INTO group_buys (id, creator_id, title, source_currency, exchange_rate) VALUES (?, ?, 'g', 'JPY', 0.22)`, gb, usr)
	for _, x := range [][2]string{{prod, spec}, {other, otherSpec}} {
		mustExec(t, db, `INSERT INTO products (id, group_buy_id, name, price_original, price_final, bundle_opening, bundle_max)
			VALUES (?, ?, 'p', 1000, 220, 'members', 4)`, x[0], gb)
		mustExec(t, db, `INSERT INTO product_specs (id, product_id, name, is_default, price_original, price_final, bundle_quantity)
			VALUES (?, ?, 'A', false, 1000, 220, 1)`, x[1], x[0])
	}
	mustExec(t, db, `INSERT INTO orders (id, group_buy_id, user_id, contact_platform, contact_handle, pickup_code, created_at)
		VALUES (?, ?, ?, 'line', '@u', repeat('a', 22), '2026-01-01Z')`, order, gb, usr)
	mustExec(t, db, `INSERT INTO order_items (id, order_id, product_id, spec_id, quantity, unit_price, status, ordered_at)
		VALUES (?, ?, ?, ?, 2, 220, 'ordered', '2026-01-02Z')`, item, order, prod, spec)

	rows := func() []string {
		var out []string
		require.NoError(t, db.Raw(`SELECT concat_ws(' ', o.id, o.user_id, o.contact_handle, o.pickup_code, o.created_at, o.updated_at,
				i.id, i.product_id, i.spec_id, i.quantity, i.unit_price, i.unit_fee, i.status, i.ordered_at)
			FROM orders o JOIN order_items i ON i.order_id = o.id ORDER BY i.id`).Scan(&out).Error)
		return out
	}
	before := rows()
	require.Len(t, before, 1)

	_, err = p.Up(ctx)
	require.NoError(t, err)
	assert.Equal(t, before, rows())
	assert.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM order_items WHERE bundle_id IS NULL AND NOT bundle_fallback`))

	_, err = p.DownTo(ctx, 29)
	require.NoError(t, err, "no bundle yet: down works")
	assert.EqualValues(t, 0, count(t, db, `SELECT count(*) FROM information_schema.columns
		WHERE table_schema = current_schema() AND column_name IN ('bundle_id', 'bundle_fallback')`))
	assert.EqualValues(t, 0, count(t, db, `SELECT count(*) FROM information_schema.tables
		WHERE table_schema = current_schema() AND table_name = 'bundles'`))
	assert.Equal(t, before, rows())
	_, err = p.Up(ctx)
	require.NoError(t, err, "and up again")
	assert.Equal(t, before, rows())

	bundle := testid.ID("bn-bundle")
	insert := `INSERT INTO bundles (id, product_id, number, owner_id, self_opened, created_at) VALUES (?, ?, ?, ?, true, now())`
	mustExec(t, db, insert, bundle, prod, 1, usr)
	assert.Error(t, db.Exec(insert, testid.ID("bn-second"), prod, 1, usr).Error, "a number twice for one product")
	assert.Error(t, db.Exec(insert, testid.ID("bn-zero"), prod, 0, usr).Error, "number 0")
	assert.Error(t, db.Exec(`UPDATE bundles SET ordered_at = now() WHERE id = ?`, bundle).Error, "ordered before settled")
	mustExec(t, db, `UPDATE order_items SET bundle_id = ?, bundle_fallback = true WHERE id = ?`, bundle, item)
	assert.Error(t, db.Exec(`UPDATE order_items SET product_id = ?, spec_id = ? WHERE id = ?`, other, otherSpec, item).Error, "a line in another product's bundle")
	assert.Error(t, db.Exec(`UPDATE order_items SET bundle_id = NULL WHERE id = ?`, item).Error, "fallen but in no bundle")
	assert.Error(t, db.Exec(`DELETE FROM bundles WHERE id = ?`, bundle).Error, "a bundle with lines")
	assert.Error(t, db.Exec(`DELETE FROM products WHERE id = ?`, prod).Error, "a product with a bundle")

	held := rows()
	_, err = p.DownTo(ctx, 29)
	require.ErrorContains(t, err, "opened bundles exist")
	assert.Equal(t, held, rows())
	assert.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM order_items WHERE bundle_fallback AND bundle_id IS NOT NULL`), "nothing was dropped")
	assert.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM bundles`))

	mustExec(t, db, `UPDATE order_items SET bundle_id = NULL, bundle_fallback = false`)
	mustExec(t, db, `DELETE FROM bundles`)
}
