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

// TestMigrations_CostsAdjustments checks work item 4-1: order_adjustments,
// group_buy_costs and cost_shares have the shape from
// docs/wayfinder/impl/schema.sql, reject bad rows, cascade from orders, and
// roll back and forth with migration 7.
func TestMigrations_CostsAdjustments(t *testing.T) {
	db := pgtest.New(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	ctx := context.Background()
	p, err := migrations.NewProvider(sqlDB)
	require.NoError(t, err)
	// Whatever happens, leave the shared database fully migrated.
	t.Cleanup(func() { _, _ = p.Up(ctx) })

	assert.Equal(t, []string{"id", "order_id", "label", "amount", "created_by", "created_at", "updated_at"},
		tableColumns(t, db, "order_adjustments"))
	assert.Equal(t, []string{"id", "group_buy_id", "kind", "name", "amount", "currency", "shared", "split_method",
		"share_confirmed_at", "created_at", "updated_at"}, tableColumns(t, db, "group_buy_costs"))
	assert.Equal(t, []string{"cost_id", "order_id", "amount"}, tableColumns(t, db, "cost_shares"))

	assert.Equal(t, "numeric(12,2)", columnType(t, db, "group_buy_costs.amount"))
	assert.Equal(t, "bigint", columnType(t, db, "order_adjustments.amount"))
	assert.Equal(t, "bigint", columnType(t, db, "cost_shares.amount"))

	usr, gb, ord := testid.ID("cost-user"), testid.ID("cost-gb"), testid.ID("cost-order")
	adj, cost := testid.ID("cost-adj-1"), testid.ID("cost-1")
	mustExec(t, db, `INSERT INTO users (id, display_name) VALUES (?, 'org')`, usr)
	mustExec(t, db, `INSERT INTO group_buys (id, title, creator_id, source_currency, exchange_rate) VALUES (?, 'gb', ?, 'JPY', 0.2)`, gb, usr)
	mustExec(t, db, `INSERT INTO orders (id, group_buy_id, user_id, contact_platform, contact_handle, created_at)
		VALUES (?, ?, ?, 'line', '@buyer', now())`, ord, gb, usr)
	mustExec(t, db, `INSERT INTO order_adjustments (id, order_id, label, amount, created_by)
		VALUES (?, ?, 'discount', -100, ?)`, adj, ord, usr)
	mustExec(t, db, `INSERT INTO group_buy_costs (id, group_buy_id, kind, name, amount, currency, shared)
		VALUES (?, ?, 'customs', 'duty', 1200.50, 'JPY', true)`, cost, gb)
	mustExec(t, db, `INSERT INTO cost_shares (cost_id, order_id, amount) VALUES (?, ?, 300)`, cost, ord)

	rejected := map[string]string{
		"adjustment amount 0":            `INSERT INTO order_adjustments (id, order_id, label, amount, created_by) VALUES ('` + testid.ID("r-1") + `', '` + ord + `', 'x', 0, '` + usr + `')`,
		"adjustment empty label":         `INSERT INTO order_adjustments (id, order_id, label, amount, created_by) VALUES ('` + testid.ID("r-2") + `', '` + ord + `', '', 5, '` + usr + `')`,
		"adjustment label over 100":      `INSERT INTO order_adjustments (id, order_id, label, amount, created_by) VALUES ('` + testid.ID("r-3") + `', '` + ord + `', repeat('a', 101), 5, '` + usr + `')`,
		"cost amount 0":                  `INSERT INTO group_buy_costs (id, group_buy_id, kind, name, amount, currency) VALUES ('` + testid.ID("r-4") + `', '` + gb + `', 'other', 'x', 0, 'JPY')`,
		"unknown kind":                   `INSERT INTO group_buy_costs (id, group_buy_id, kind, name, amount, currency) VALUES ('` + testid.ID("r-5") + `', '` + gb + `', 'tax', 'x', 1, 'JPY')`,
		"unknown split_method":           `INSERT INTO group_buy_costs (id, group_buy_id, kind, name, amount, currency, split_method) VALUES ('` + testid.ID("r-6") + `', '` + gb + `', 'other', 'x', 1, 'JPY', 'random')`,
		"confirmed share while unshared": `INSERT INTO group_buy_costs (id, group_buy_id, kind, name, amount, currency, shared, share_confirmed_at) VALUES ('` + testid.ID("r-7") + `', '` + gb + `', 'other', 'x', 1, 'JPY', false, now())`,
		"cost share amount -1":           `INSERT INTO cost_shares (cost_id, order_id, amount) VALUES ('` + cost + `', '` + ord + `', -1)`,
		"duplicate cost share":           `INSERT INTO cost_shares (cost_id, order_id, amount) VALUES ('` + cost + `', '` + ord + `', 1)`,
	}
	for name, sql := range rejected {
		assert.Error(t, db.Exec(sql).Error, name)
	}

	// Deleting the order removes its adjustment and its cost share; the cost itself stays.
	mustExec(t, db, `DELETE FROM orders WHERE id = ?`, ord)
	var adjLeft, shareLeft, costLeft int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM order_adjustments`).Scan(&adjLeft).Error)
	require.NoError(t, db.Raw(`SELECT count(*) FROM cost_shares`).Scan(&shareLeft).Error)
	require.NoError(t, db.Raw(`SELECT count(*) FROM group_buy_costs WHERE id = ?`, cost).Scan(&costLeft).Error)
	assert.Zero(t, adjLeft, "adjustment cascades")
	assert.Zero(t, shareLeft, "cost share cascades")
	assert.EqualValues(t, 1, costLeft, "cost stays")

	before := publicTables(t, db)
	_, err = p.DownTo(ctx, 6)
	require.NoError(t, err, "down")
	down := publicTables(t, db)
	// Rolling back to 6 also rolls back 5-1, which renames discount_rules to event_discounts, and 6-1 (announcements).
	assert.ElementsMatch(t, []string{"announcements", "cost_shares", "event_discounts", "group_buy_costs", "order_adjustments"}, minus(before, down))
	assert.ElementsMatch(t, []string{"discount_rules"}, minus(down, before))

	_, err = p.Up(ctx)
	require.NoError(t, err, "up again")
	assert.Equal(t, before, publicTables(t, db), "up again: the same tables as before down")
}
