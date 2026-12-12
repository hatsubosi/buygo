package migrations_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
	"github.com/hatsubosi/buygo/api/migrations"
)

// publicTables lists the application's tables, without goose's own.
func publicTables(t *testing.T, db *gorm.DB) []string {
	t.Helper()
	var got []string
	require.NoError(t, db.Raw(`
		SELECT table_name FROM information_schema.tables
		WHERE table_schema = 'public' AND table_type = 'BASE TABLE' AND table_name <> 'goose_db_version'
		ORDER BY table_name`).Scan(&got).Error)
	return got
}

// minus is what a has and b does not.
func minus(a, b []string) []string {
	in := map[string]bool{}
	for _, x := range b {
		in[x] = true
	}
	var out []string
	for _, x := range a {
		if !in[x] {
			out = append(out, x)
		}
	}
	return out
}

func tableColumns(t *testing.T, db *gorm.DB, table string) []string {
	t.Helper()
	var got []string
	require.NoError(t, db.Raw(`
		SELECT column_name FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = ?
		ORDER BY ordinal_position`, table).Scan(&got).Error)
	return got
}

func columnType(t *testing.T, db *gorm.DB, col string) string {
	t.Helper()
	var got string
	require.NoError(t, db.Raw(`
		SELECT format_type(a.atttypid, a.atttypmod)
		FROM pg_attribute a JOIN pg_class c ON c.oid = a.attrelid
		WHERE c.relname = split_part(?, '.', 1) AND a.attname = split_part(?, '.', 2)`, col, col).Scan(&got).Error)
	return got
}

// TestMigrations_Templates checks work item 2-8: the two template tables have
// the shape from docs/wayfinder/impl/schema.sql and the old product-grouping table is gone.
func TestMigrations_Templates(t *testing.T) {
	db := pgtest.New(t)

	assert.ElementsMatch(t, []string{"id", "name", "source_currency", "exchange_rate", "rounding_method", "rounding_digit", "created_at"},
		tableColumns(t, db, "rate_rounding_templates"))
	assert.ElementsMatch(t, []string{"id", "name", "spec_names", "created_at"}, tableColumns(t, db, "spec_templates"))
	assert.Empty(t, tableColumns(t, db, "price_templates"), "renamed")

	for col, typ := range map[string]string{
		"rate_rounding_templates.id":              "uuid",
		"rate_rounding_templates.exchange_rate":   "numeric(12,6)",
		"rate_rounding_templates.rounding_method": "text",
		"rate_rounding_templates.rounding_digit":  "integer",
		"spec_templates.spec_names":               "text[]",
	} {
		assert.Equal(t, typ, columnType(t, db, col), col)
	}

	id := testid.ID("rt-1")
	mustExec(t, db, `INSERT INTO rate_rounding_templates (id, name, source_currency, exchange_rate, rounding_method, rounding_digit)
		VALUES (?, 'JPY', 'JPY', 0.23, 'ceil', 0)`, id)
	mustExec(t, db, `INSERT INTO spec_templates (id, name, spec_names) VALUES (?, 'Shoes', '{39,40}')`, testid.ID("st-1"))
	var createdAt int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM rate_rounding_templates WHERE created_at IS NOT NULL`).Scan(&createdAt).Error)
	assert.EqualValues(t, 1, createdAt, "created_at defaults to now()")

	rejected := map[string]string{
		"empty name":           `UPDATE rate_rounding_templates SET name = ''`,
		"name over 50":         `UPDATE rate_rounding_templates SET name = repeat('a', 51)`,
		"lower-case currency":  `UPDATE rate_rounding_templates SET source_currency = 'jpy'`,
		"zero rate":            `UPDATE rate_rounding_templates SET exchange_rate = 0`,
		"unknown method":       `UPDATE rate_rounding_templates SET rounding_method = 'down'`,
		"digit 5":              `UPDATE rate_rounding_templates SET rounding_digit = 5`,
		"null method":          `UPDATE rate_rounding_templates SET rounding_method = NULL`,
		"empty spec name":      `UPDATE spec_templates SET name = ''`,
		"spec name over 50":    `UPDATE spec_templates SET name = repeat('a', 51)`,
		"null spec names list": `UPDATE spec_templates SET spec_names = NULL`,
	}
	for name, sql := range rejected {
		assert.Error(t, db.Exec(sql).Error, name)
	}
}

// TestMigrations_TemplatesDownUp rolls the 2-8 migration back and applies it
// again: Down restores the dropped table and the old price_templates shape (found by comparing the table lists), and Up
// brings the new ones back.
func TestMigrations_TemplatesDownUp(t *testing.T) {
	db := pgtest.New(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	ctx := context.Background()
	p, err := migrations.NewProvider(sqlDB)
	require.NoError(t, err)
	// Whatever happens, leave the shared database fully migrated.
	t.Cleanup(func() { _, _ = p.Up(ctx) })

	mustExec(t, db, `INSERT INTO rate_rounding_templates (id, name, source_currency, exchange_rate, rounding_method, rounding_digit)
		VALUES (?, 'JPY', 'JPY', 0.23, 'ceil', 0)`, testid.ID("rt-1"))

	before := publicTables(t, db)
	_, err = p.DownTo(ctx, 3)
	require.NoError(t, err, "down")
	// Down takes away the two template tables (and the tables 3-1, 4-1 and 5-1
	// added after them, and the announcements of 6-1) and brings back price_templates and the dropped table of
	// spec-name groups (id, name, spec_names).
	down := publicTables(t, db)
	assert.ElementsMatch(t, []string{"announcements", "cost_shares", "event_discounts", "group_buy_costs", "order_adjustments", "payments", "rate_rounding_templates", "spec_templates"}, minus(before, down))
	restored := minus(down, before)
	restored = minus(restored, []string{"discount_rules"}) // brought back by rolling back 5-1
	require.Len(t, restored, 2)
	require.Contains(t, restored, "price_templates")
	dropped := minus(restored, []string{"price_templates"})[0]
	assert.ElementsMatch(t, []string{"id", "name", "spec_names"}, tableColumns(t, db, dropped))
	assert.ElementsMatch(t, []string{"id", "name", "source_currency", "exchange_rate", "rounding_method", "rounding_digit", "created_at", "updated_at"},
		tableColumns(t, db, "price_templates"))
	assert.Empty(t, tableColumns(t, db, "spec_templates"))
	assert.Empty(t, tableColumns(t, db, "rate_rounding_templates"))
	assert.Equal(t, "bigint", columnType(t, db, "price_templates.rounding_method"))
	assert.Equal(t, "numeric", columnType(t, db, "price_templates.exchange_rate"))
	mustExec(t, db, `INSERT INTO price_templates (id, name, rounding_method) VALUES (?, 'old', 1)`, testid.ID("pt-1"))
	mustExec(t, db, `INSERT INTO `+dropped+` (id, name) VALUES (?, 'old')`, testid.ID("c-1"))

	_, err = p.Up(ctx)
	require.NoError(t, err, "up again")
	assert.ElementsMatch(t, []string{"id", "name", "source_currency", "exchange_rate", "rounding_method", "rounding_digit", "created_at"},
		tableColumns(t, db, "rate_rounding_templates"))
	assert.Equal(t, before, publicTables(t, db), "up again: the same tables as before down")
	var rows int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM rate_rounding_templates`).Scan(&rows).Error)
	assert.Zero(t, rows, "the old rows are not carried over")
	mustExec(t, db, `INSERT INTO spec_templates (id, name, spec_names) VALUES (?, 'x', '{a}')`, testid.ID("st-2"))
}

// TestMigrations_SpecPrices checks the PR-13 columns: a spec's own price may
// be left out but not on the default spec, and existing specs take their
// product's price_final when the migration runs.
func TestMigrations_SpecPrices(t *testing.T) {
	db := pgtest.New(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	ctx := context.Background()
	p, err := migrations.NewProvider(sqlDB)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = p.Up(ctx) })

	assert.Equal(t, "numeric(12,2)", columnType(t, db, "product_specs.price_original"))
	assert.Equal(t, "bigint", columnType(t, db, "product_specs.price_final"))

	_, err = p.DownTo(ctx, 4)
	require.NoError(t, err, "down")
	assert.NotContains(t, tableColumns(t, db, "product_specs"), "price_final")

	org, gb, prod := testid.ID("sp-org"), testid.ID("sp-gb"), testid.ID("sp-product")
	mustExec(t, db, `INSERT INTO users (id, display_name) VALUES (?, 'org')`, org)
	mustExec(t, db, `INSERT INTO group_buys (id, title, creator_id, source_currency, exchange_rate) VALUES (?, 'gb', ?, 'JPY', 0.2)`, gb, org)
	mustExec(t, db, `INSERT INTO products (id, group_buy_id, name, price_original, price_final) VALUES (?, ?, 'p', 1000, 200)`, prod, gb)
	mustExec(t, db, `INSERT INTO product_specs (id, product_id, name, is_default) VALUES (?, ?, 'a', false)`, testid.ID("sp-a"), prod)

	_, err = p.Up(ctx)
	require.NoError(t, err, "up again")
	var final int64
	require.NoError(t, db.Raw(`SELECT price_final FROM product_specs WHERE id = ?`, testid.ID("sp-a")).Scan(&final).Error)
	assert.EqualValues(t, 200, final, "an existing spec takes its product's price")

	mustExec(t, db, `UPDATE product_specs SET price_original = 1500 WHERE id = ?`, testid.ID("sp-a"))
	mustExec(t, db, `INSERT INTO product_specs (id, product_id, name, is_default, price_final) VALUES (?, ?, '', true, 200)`, testid.ID("sp-def"), prod)
	rejected := map[string]string{
		"default spec with its own price": `UPDATE product_specs SET price_original = 1 WHERE is_default`,
		"negative price":                  `UPDATE product_specs SET price_original = -1 WHERE NOT is_default`,
		"null price_final":                `UPDATE product_specs SET price_final = NULL`,
	}
	for name, sql := range rejected {
		assert.Error(t, db.Exec(sql).Error, name)
	}
}
