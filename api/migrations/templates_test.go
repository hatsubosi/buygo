package migrations_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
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
// the shape from docs/wayfinder/impl/schema.sql.
func TestMigrations_Templates(t *testing.T) {
	db := pgtest.New(t)

	assert.ElementsMatch(t, []string{"id", "name", "source_currency", "exchange_rate", "rounding_method", "rounding_digit", "created_at"},
		tableColumns(t, db, "rate_rounding_templates"))
	assert.ElementsMatch(t, []string{"id", "name", "spec_names", "created_at"}, tableColumns(t, db, "spec_templates"))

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

// TestMigrations_SpecPrices checks the PR-13 columns: a spec's own price may
// be left out but not on the default spec, and the final price is required.
func TestMigrations_SpecPrices(t *testing.T) {
	db := pgtest.New(t)

	assert.Equal(t, "numeric(12,2)", columnType(t, db, "product_specs.price_original"))
	assert.Equal(t, "bigint", columnType(t, db, "product_specs.price_final"))

	org, gb, prod := testid.ID("sp-org"), testid.ID("sp-gb"), testid.ID("sp-product")
	mustExec(t, db, `INSERT INTO users (id, display_name) VALUES (?, 'org')`, org)
	mustExec(t, db, `INSERT INTO group_buys (id, title, creator_id, source_currency, exchange_rate) VALUES (?, 'gb', ?, 'JPY', 0.2)`, gb, org)
	mustExec(t, db, `INSERT INTO products (id, group_buy_id, name, price_original, price_final) VALUES (?, ?, 'p', 1000, 200)`, prod, gb)
	mustExec(t, db, `INSERT INTO product_specs (id, product_id, name, is_default, price_final) VALUES (?, ?, 'a', false, 200)`, testid.ID("sp-a"), prod)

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
