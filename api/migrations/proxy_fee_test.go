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

// TestMigrations_ProxyFee checks 00027 (PX-24, PX-25): existing group buys
// charge nothing and existing specs and lines carry no fee, the CHECKs keep
// the kind and its field together, and the down step refuses while a fee is
// set or pinned (dropping the columns would change what members owe).
func TestMigrations_ProxyFee(t *testing.T) {
	db := pgtest.New(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	p, err := migrations.NewProvider(sqlDB)
	require.NoError(t, err)
	ctx := context.Background()
	t.Cleanup(func() { _, _ = p.Up(ctx) }) // leave the schema as the other tests expect it

	_, err = p.DownTo(ctx, 26)
	require.NoError(t, err)
	usr, gb, prod, spec, order := testid.ID("pf-user"), testid.ID("pf-gb"), testid.ID("pf-prod"), testid.ID("pf-spec"), testid.ID("pf-order")
	mustExec(t, db, `INSERT INTO users (id, display_name) VALUES (?, 'u')`, usr)
	mustExec(t, db, `INSERT INTO group_buys (id, creator_id, title, source_currency, exchange_rate) VALUES (?, ?, 'g', 'JPY', 0.215)`, gb, usr)
	mustExec(t, db, `INSERT INTO products (id, group_buy_id, name, price_original, price_final, sort_order) VALUES (?, ?, 'p', 1000, 215, 0)`, prod, gb)
	mustExec(t, db, `INSERT INTO product_specs (id, product_id, name, is_default, price_final) VALUES (?, ?, '', true, 215)`, spec, prod)
	mustExec(t, db, `INSERT INTO orders (id, group_buy_id, user_id, contact_platform, contact_handle, pickup_code, created_at, updated_at)
		VALUES (?, ?, ?, 'line', 'h', 'aaaaaaaaaaaaaaaaaaaaaa', now(), now())`, order, gb, usr)
	mustExec(t, db, `INSERT INTO order_items (id, order_id, product_id, spec_id, quantity, unit_price, ordered_at)
		VALUES (?, ?, ?, ?, 2, 215, now())`, testid.ID("pf-item"), order, prod, spec)

	_, err = p.Up(ctx)
	require.NoError(t, err)
	assert.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM group_buys WHERE proxy_fee_kind = 'none' AND proxy_fee_amount IS NULL AND proxy_fee_percent IS NULL`))
	assert.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM product_specs WHERE proxy_fee_final = 0 AND vip_proxy_fee_final IS NULL`))
	assert.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM order_items WHERE unit_fee = 0`))

	set := `UPDATE group_buys SET proxy_fee_kind = ?, proxy_fee_amount = ?, proxy_fee_percent = ?`
	for name, args := range map[string][]any{
		"percent without a percent":    {"percent", nil, nil},
		"fixed without an amount":      {"fixed", nil, nil},
		"none with an amount":          {"none", 1, nil},
		"none with a percent":          {"none", nil, "3"},
		"fixed with a percent too":     {"fixed", 1, "3"},
		"amount 0":                     {"fixed", 0, nil},
		"amount above the money limit": {"fixed", 1_000_000_001, nil},
		"percent 0":                    {"percent", nil, "0"},
		"percent above 100":            {"percent", nil, "100.01"},
		"a kind that does not exist":   {"other", nil, nil},
	} {
		assert.Error(t, db.Exec(set, args...).Error, name)
	}
	for _, args := range [][]any{{"fixed", 1, nil}, {"fixed", 1_000_000_000, nil}, {"percent", nil, "0.01"}, {"percent", nil, "100"}} {
		mustExec(t, db, set, args...)
	}
	assert.Error(t, db.Exec(`UPDATE product_specs SET proxy_fee_final = -1`).Error)
	assert.Error(t, db.Exec(`UPDATE product_specs SET vip_proxy_fee_final = -1`).Error)
	assert.Error(t, db.Exec(`UPDATE order_items SET unit_fee = -1`).Error)

	_, err = p.DownTo(ctx, 26)
	require.ErrorContains(t, err, "proxy fees are in use", "a group buy charges a fee")
	mustExec(t, db, set, "none", nil, nil)
	mustExec(t, db, `UPDATE order_items SET unit_fee = 7`)
	_, err = p.DownTo(ctx, 26)
	require.ErrorContains(t, err, "proxy fees are in use", "a line has a fee")
	assert.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM order_items WHERE unit_fee = 7`), "nothing was dropped")

	mustExec(t, db, `UPDATE order_items SET unit_fee = 0`)
	_, err = p.DownTo(ctx, 26)
	require.NoError(t, err)
	assert.EqualValues(t, 0, count(t, db, `SELECT count(*) FROM information_schema.columns
		WHERE table_schema = current_schema() AND column_name IN
		('proxy_fee_kind', 'proxy_fee_amount', 'proxy_fee_percent', 'proxy_fee_final', 'vip_proxy_fee_final', 'unit_fee')`))

	_, err = p.Up(ctx)
	require.NoError(t, err, "and up again")
}
