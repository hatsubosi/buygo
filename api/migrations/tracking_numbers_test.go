package migrations_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
	"github.com/hatsubosi/buygo/api/migrations"
)

// TestMigrations_TrackingNumbers checks that the rows that existed before
// 00016 survive it, that its down step removes only its own table, and that
// the table has the shape of docs/schema.sql, refuses bad rows and goes with
// its group buy or order (TN-01 to TN-03).
func TestMigrations_TrackingNumbers(t *testing.T) {
	db := pgtest.New(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	p, err := migrations.NewProvider(sqlDB)
	require.NoError(t, err)
	ctx := context.Background()
	t.Cleanup(func() { _, _ = p.Up(ctx) }) // leave the schema as the other tests expect it

	exists := func() int {
		var n int
		require.NoError(t, db.Raw(`SELECT count(*) FROM information_schema.tables WHERE table_name = 'tracking_numbers'`).Scan(&n).Error)
		return n
	}
	usr, gb, ord := testid.ID("tn-user"), testid.ID("tn-gb"), testid.ID("tn-order")
	_, err = p.DownTo(ctx, 15)
	require.NoError(t, err)
	assert.Zero(t, exists(), "no table after the down step")
	mustExec(t, db, `INSERT INTO users (id, display_name) VALUES (?, 'org')`, usr)
	mustExec(t, db, `INSERT INTO group_buys (id, title, creator_id, source_currency, exchange_rate) VALUES (?, 'gb', ?, 'JPY', 0.2)`, gb, usr)
	mustExec(t, db, `INSERT INTO orders (id, group_buy_id, user_id, contact_platform, contact_handle, created_at)
		VALUES (?, ?, ?, 'line', '@buyer', now())`, ord, gb, usr)

	_, err = p.Up(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, exists())
	var kept int
	require.NoError(t, db.Raw(`SELECT (SELECT count(*) FROM group_buys WHERE id = ?) + (SELECT count(*) FROM orders WHERE id = ?)`, gb, ord).Scan(&kept).Error)
	assert.Equal(t, 2, kept, "the rows that existed survive the up step")

	assert.Equal(t, []string{"id", "group_buy_id", "order_id", "number", "note", "created_by", "created_at", "updated_at"},
		tableColumns(t, db, "tracking_numbers"))

	// ins records a number: overseas when order is empty (the group buy owns
	// it), else domestic (the order owns it, and no group buy is named).
	ins := func(id, order, number, note string) error {
		return db.Exec(`INSERT INTO tracking_numbers (id, group_buy_id, order_id, number, note, created_by)
			VALUES (?, CASE WHEN ? = '' THEN ?::uuid END, NULLIF(?, '')::uuid, ?, ?, ?)`, id, order, gb, order, number, note, usr).Error
	}
	require.NoError(t, ins(testid.ID("tn-1"), "", "OS-1", ""))
	require.NoError(t, ins(testid.ID("tn-2"), ord, "TW-1", "黑貓"))
	// The same number twice is fine; 40 characters of Chinese or emoji, and a
	// 30-character note, are within the CHECKs.
	assert.NoError(t, ins(testid.ID("tn-3"), ord, "TW-1", ""))
	assert.NoError(t, ins(testid.ID("tn-4"), ord, strings.Repeat("號", 40), strings.Repeat("註", 30)))
	assert.NoError(t, ins(testid.ID("tn-5"), ord, strings.Repeat("😀", 40), strings.Repeat("😀", 30)))
	assert.Error(t, ins(testid.ID("tn-6"), ord, "", ""), "empty number")
	assert.Error(t, ins(testid.ID("tn-7"), ord, strings.Repeat("號", 41), ""), "41 characters")
	assert.Error(t, ins(testid.ID("tn-8"), ord, strings.Repeat("😀", 41), ""), "41 emoji")
	assert.Error(t, ins(testid.ID("tn-9"), ord, "x", strings.Repeat("註", 31)), "note over 30")
	assert.Error(t, db.Exec(`INSERT INTO tracking_numbers (id, group_buy_id, number, created_by)
		VALUES (?, ?, NULL, ?)`, testid.ID("tn-10"), gb, usr).Error, "null number")
	// Exactly one owner.
	assert.Error(t, db.Exec(`INSERT INTO tracking_numbers (id, number, created_by) VALUES (?, 'x', ?)`, testid.ID("tn-11"), usr).Error, "no owner")
	assert.Error(t, db.Exec(`INSERT INTO tracking_numbers (id, group_buy_id, order_id, number, created_by) VALUES (?, ?, ?, 'x', ?)`,
		testid.ID("tn-12"), gb, ord, usr).Error, "two owners")
	assert.Error(t, db.Exec(`UPDATE tracking_numbers SET group_buy_id = ? WHERE id = ?`, gb, testid.ID("tn-2")).Error, "a domestic number cannot gain a group buy")
	var note string
	require.NoError(t, db.Raw(`SELECT note FROM tracking_numbers WHERE id = ?`, testid.ID("tn-1")).Scan(&note).Error)
	assert.Empty(t, note, "the note defaults to empty")

	count := func() (all, domestic int) {
		require.NoError(t, db.Raw(`SELECT count(*), count(order_id) FROM tracking_numbers`).Row().Scan(&all, &domestic))
		return
	}
	all, domestic := count()
	assert.Equal(t, 5, all)
	assert.Equal(t, 4, domestic)

	// Deleting the order removes its numbers, not the group buy's.
	mustExec(t, db, `DELETE FROM orders WHERE id = ?`, ord)
	all, domestic = count()
	assert.Equal(t, 1, all)
	assert.Zero(t, domestic)
	// Deleting the group buy removes the rest.
	mustExec(t, db, `DELETE FROM group_buys WHERE id = ?`, gb)
	all, _ = count()
	assert.Zero(t, all)

	// Up, down to 15, up again: the table is dropped and comes back, and
	// nothing else is touched.
	mustExec(t, db, `INSERT INTO group_buys (id, title, creator_id, source_currency, exchange_rate) VALUES (?, 'gb2', ?, 'JPY', 0.2)`, testid.ID("tn-gb2"), usr)
	_, err = p.DownTo(ctx, 15)
	require.NoError(t, err)
	assert.Zero(t, exists())
	var gbs int
	require.NoError(t, db.Raw(`SELECT count(*) FROM group_buys`).Scan(&gbs).Error)
	assert.Equal(t, 1, gbs, "the down step removes only its own table")
	_, err = p.Up(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, exists())
}
