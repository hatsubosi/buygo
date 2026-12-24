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

// TestMigrations_VipRate checks 00019 (VP-01): the rows that existed stay as
// they were with the new columns NULL, the CHECKs refuse a VIP rate that is
// not above 0, a negative VIP price and oneself as a favourite VIP, and the
// down step removes what the up step added and can be run again.
func TestMigrations_VipRate(t *testing.T) {
	db := pgtest.New(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	p, err := migrations.NewProvider(sqlDB)
	require.NoError(t, err)
	ctx := context.Background()
	t.Cleanup(func() { _, _ = p.Up(ctx) }) // leave the schema as the other tests expect it

	_, err = p.DownTo(ctx, 18)
	require.NoError(t, err)
	usr, gb, prod, spec, order := testid.ID("vr-user"), testid.ID("vr-gb"), testid.ID("vr-prod"), testid.ID("vr-spec"), testid.ID("vr-order")
	mustExec(t, db, `INSERT INTO users (id, display_name) VALUES (?, 'u')`, usr)
	mustExec(t, db, `INSERT INTO group_buys (id, creator_id, title, source_currency, exchange_rate) VALUES (?, ?, 'g', 'JPY', 0.215)`, gb, usr)
	mustExec(t, db, `INSERT INTO products (id, group_buy_id, name, price_original, price_final, sort_order) VALUES (?, ?, 'p', 1000, 215, 0)`, prod, gb)
	mustExec(t, db, `INSERT INTO product_specs (id, product_id, name, price_final, sort_order) VALUES (?, ?, 's', 215, 0)`, spec, prod)
	mustExec(t, db, `INSERT INTO orders (id, group_buy_id, user_id, contact_platform, contact_handle, pickup_code, created_at)
		VALUES (?, ?, ?, 'line', '@u', repeat('a', 22), now())`, order, gb, usr)

	rows := func() []string {
		var out []string
		for _, table := range []string{"group_buys", "products", "product_specs", "orders"} {
			var s string
			require.NoError(t, db.Raw(`SELECT (to_jsonb(r) - 'vip_exchange_rate' - 'vip_price_final' - 'unpaid_reminded_at'
				- 'discord_webhook_url' - 'discord_webhook_failed_at' - 'deadline_reminded_for' - 'deadline_closed_posted_for'
				- 'proposals_open' - 'proposal_pending_limit' - 'proposed_by'
				- 'proxy_fee_kind' - 'proxy_fee_amount' - 'proxy_fee_percent' - 'proxy_fee_final' - 'vip_proxy_fee_final'
				- 'bundle_opening' - 'bundle_max' - 'bundle_quantity')::text FROM `+table+` r`).Scan(&s).Error)
			out = append(out, s)
		}
		return out
	}
	nulls := func() {
		assert.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM group_buys WHERE vip_exchange_rate IS NULL`))
		assert.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM products WHERE vip_price_final IS NULL`))
		assert.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM product_specs WHERE vip_price_final IS NULL`))
	}
	before := rows()
	_, err = p.Up(ctx)
	require.NoError(t, err)
	assert.Equal(t, before, rows(), "the up step leaves existing rows as they are")
	nulls()

	for _, sql := range []string{
		`UPDATE group_buys SET vip_exchange_rate = 0`,
		`UPDATE group_buys SET vip_exchange_rate = -0.2`,
		`UPDATE products SET vip_price_final = -1`,
		`UPDATE product_specs SET vip_price_final = -1`,
	} {
		assert.Error(t, db.Exec(sql).Error, sql)
	}
	mustExec(t, db, `UPDATE group_buys SET vip_exchange_rate = 0.000001`)
	mustExec(t, db, `UPDATE products SET vip_price_final = 0`)
	mustExec(t, db, `UPDATE product_specs SET vip_price_final = 0`)
	mustExec(t, db, `INSERT INTO group_buy_vips (group_buy_id, user_id) VALUES (?, ?)`, gb, usr)
	other := testid.ID("vr-other")
	mustExec(t, db, `INSERT INTO users (id, display_name) VALUES (?, 'o')`, other)
	assert.Error(t, db.Exec(`INSERT INTO favorite_vips (owner_id, user_id) VALUES (?, ?)`, usr, usr).Error,
		"nobody is their own favourite VIP")
	mustExec(t, db, `INSERT INTO favorite_vips (owner_id, user_id) VALUES (?, ?)`, usr, other)

	_, err = p.DownTo(ctx, 18)
	require.NoError(t, err)
	assert.Equal(t, before, rows())
	assert.EqualValues(t, 0, count(t, db, `SELECT count(*) FROM information_schema.columns
		WHERE table_schema = current_schema() AND column_name IN ('vip_exchange_rate', 'vip_price_final')`))
	assert.EqualValues(t, 0, count(t, db, `SELECT count(*) FROM information_schema.tables
		WHERE table_schema = current_schema() AND table_name IN ('group_buy_vips', 'favorite_vips')`))

	_, err = p.Up(ctx)
	require.NoError(t, err, "and up again")
	nulls()
}
