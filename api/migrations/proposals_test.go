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

// TestMigrations_Proposals checks 00026 (PX-04, PX-34, PX-37): it goes up on
// a database with rows, its CHECKs hold, a deleted product leaves its
// proposal accepted, a deleted group buy takes both tables' rows, and the
// down step refuses while either table has a row: what is pending and how to
// reach its proposer must not be gone before 00025 refuses to go down.
func TestMigrations_Proposals(t *testing.T) {
	db := pgtest.New(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	p, err := migrations.NewProvider(sqlDB)
	require.NoError(t, err)
	ctx := context.Background()
	t.Cleanup(func() { _, _ = p.Up(ctx) }) // leave the schema as the other tests expect it

	_, err = p.DownTo(ctx, 25)
	require.NoError(t, err)
	usr, gb, prod := testid.ID("pr-user"), testid.ID("pr-gb"), testid.ID("pr-prod")
	mustExec(t, db, `INSERT INTO users (id, display_name) VALUES (?, 'u')`, usr)
	mustExec(t, db, `INSERT INTO group_buys (id, creator_id, title, source_currency, exchange_rate) VALUES (?, ?, 'g', 'JPY', 0.215)`, gb, usr)
	mustExec(t, db, `INSERT INTO products (id, group_buy_id, name, price_original, price_final, sort_order, proposed_by) VALUES (?, ?, 'p', 1000, 215, 0, ?)`, prod, gb, usr)

	_, err = p.Up(ctx)
	require.NoError(t, err)

	proposer := `INSERT INTO proposers (group_buy_id, user_id, contact_platform, contact_handle, created_at, updated_at) VALUES (?, ?, ?, ?, now(), now())`
	assert.Error(t, db.Exec(proposer, gb, usr, "fax", "x").Error, "unknown platform")
	assert.Error(t, db.Exec(proposer, gb, usr, "line", "").Error, "no handle")
	mustExec(t, db, proposer, gb, usr, "line", "@u")
	assert.Error(t, db.Exec(proposer, gb, usr, "line", "@u").Error, "one row per person and group buy")

	insert := func(id, status, decided, reason, product string) error {
		return db.Exec(`INSERT INTO proposals (id, group_buy_id, user_id, name, price_original, source_currency, quantity,
				status, decided_at, decided_by, reject_reason, product_id, created_at, updated_at)
			VALUES (?, ?, ?, 'n', 1, 'JPY', 1, ?, CASE WHEN ? <> '' THEN now() END, NULLIF(?, '')::uuid,
				NULLIF(?, ''), NULLIF(?, '')::uuid, now(), now())`,
			testid.ID(id), gb, usr, status, decided, decided, reason, product).Error
	}
	require.ErrorContains(t, insert("a", "pending", usr, "", ""), "proposals_decided_check")
	require.ErrorContains(t, insert("b", "pending", "", "no", ""), "proposals_reason_check")
	require.ErrorContains(t, insert("c", "rejected", usr, "", prod), "proposals_product_check")
	require.NoError(t, insert("accepted", "accepted", usr, "", prod))
	require.Error(t, insert("twice", "accepted", usr, "", prod), "one proposal per product")

	_, err = p.DownTo(ctx, 25)
	require.ErrorContains(t, err, "still has rows")
	mustExec(t, db, `DELETE FROM proposals`)
	_, err = p.DownTo(ctx, 25)
	require.ErrorContains(t, err, "still has rows", "the proposers row alone")
	mustExec(t, db, `DELETE FROM proposers`)
	require.NoError(t, insert("pending", "pending", "", "", ""))
	_, err = p.DownTo(ctx, 25)
	require.ErrorContains(t, err, "still has rows", "a proposal alone")

	mustExec(t, db, `DELETE FROM proposals`)
	_, err = p.DownTo(ctx, 25)
	require.NoError(t, err)
	assert.EqualValues(t, 0, count(t, db, `SELECT count(*) FROM information_schema.tables
		WHERE table_schema = current_schema() AND table_name IN ('proposals', 'proposers')`))
	_, err = p.Up(ctx)
	require.NoError(t, err, "and up again")
	mustExec(t, db, proposer, gb, usr, "line", "@u")
	require.NoError(t, insert("accepted", "accepted", usr, "", prod))

	mustExec(t, db, `DELETE FROM products WHERE id = ?`, prod)
	assert.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM proposals WHERE product_id IS NULL AND status = 'accepted'`))
	mustExec(t, db, `DELETE FROM group_buys WHERE id = ?`, gb)
	assert.EqualValues(t, 0, count(t, db, `SELECT (SELECT count(*) FROM proposals) + (SELECT count(*) FROM proposers)`))
}
