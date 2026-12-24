package migrations_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

// TestMigrations_GroupBuyTables checks the group buy tables
// have the shape from docs/schema.sql.
func TestMigrations_GroupBuyTables(t *testing.T) {
	db := pgtest.New(t)

	want := map[string][]string{
		"group_buys": {"id", "creator_id", "title", "description", "cover_image_key", "status", "deadline",
			"source_currency", "exchange_rate", "actual_exchange_rate", "rounding_method", "rounding_digit",
			"pricing_mode", "notice_text", "expected_arrival_text", "pickup_timing", "payment_timing",
			"payment_timing_changed_at", "payment_cash_enabled", "payment_transfer_enabled",
			"transfer_instructions", "created_at", "updated_at", "archived_at",
			"organizer_contacts", "organizer_contact_visibility", "visibility", "vip_exchange_rate", "unpaid_reminded_at",
			"discord_webhook_url", "discord_webhook_failed_at", "deadline_reminded_for", "deadline_closed_posted_for",
			"proposals_open", "proposal_pending_limit", "proxy_fee_kind", "proxy_fee_amount", "proxy_fee_percent"},
		"group_buy_managers": {"group_buy_id", "user_id", "created_at"},
		"favorite_managers":  {"owner_id", "user_id", "created_at"},
		"group_buy_vips":     {"group_buy_id", "user_id", "created_at"},
		"favorite_vips":      {"owner_id", "user_id", "created_at"},
		"pickup_options":     {"id", "group_buy_id", "type", "fee", "info_mode", "external_url", "note"},
		"products": {"id", "group_buy_id", "name", "description", "image_key", "external_image_url",
			"price_original", "exchange_rate", "rounding_method", "rounding_digit", "price_final",
			"source_url", "sort_order", "created_at", "vip_price_final", "proposed_by",
			"bundle_opening", "bundle_max"},
		"product_specs": {"id", "product_id", "name", "is_default", "max_quantity", "per_person_limit",
			"image_key", "external_image_url", "source_url", "sort_order",
			"price_original", "price_final", // the last two from 00005 (PR-13)
			"vip_price_final", "proxy_fee_final", "vip_proxy_fee_final",
			"bundle_quantity"},
		"proposers": {"group_buy_id", "user_id", "contact_platform", "contact_handle", "notice_agreed_at", "created_at", "updated_at"},
		"proposals": {"id", "group_buy_id", "user_id", "url", "name", "spec_name", "price_original", "source_currency",
			"quantity", "note", "status", "version", "reject_reason", "product_id", "decided_by", "decided_at", "created_at", "updated_at"},
		"manager_invites": {"id", "token_hash", "group_buy_id", "event_id", "created_by", "expires_at",
			"revoked_at", "used_at", "used_by", "created_at"},
	}
	for table, columns := range want {
		var got []string
		require.NoError(t, db.Raw(`
			SELECT column_name FROM information_schema.columns
			WHERE table_schema = 'public' AND table_name = ?
			ORDER BY ordinal_position`, table).Scan(&got).Error)
		assert.ElementsMatch(t, columns, got, table)
	}

	var oldJoin int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM information_schema.tables
		WHERE table_schema = 'public' AND table_name = 'project_managers'`).Scan(&oldJoin).Error)
	assert.Zero(t, oldJoin, "project_managers is replaced by group_buy_managers")

	types := map[string]string{
		"group_buys.exchange_rate":             "numeric(12,6)",
		"group_buys.actual_exchange_rate":      "numeric(12,6)",
		"group_buys.status":                    "text",
		"group_buys.rounding_method":           "text",
		"products.price_original":              "numeric(12,2)",
		"products.exchange_rate":               "numeric(12,6)",
		"products.price_final":                 "bigint",
		"group_buys.vip_exchange_rate":         "numeric(12,6)",
		"products.vip_price_final":             "bigint",
		"product_specs.vip_price_final":        "bigint",
		"product_specs.max_quantity":           "integer",
		"pickup_options.fee":                   "bigint",
		"manager_invites.token_hash":           "bytea",
		"group_buys.proposal_pending_limit":    "integer",
		"products.proposed_by":                 "uuid",
		"products.bundle_max":                  "integer",
		"product_specs.bundle_quantity":        "integer",
		"manager_invites.event_id":             "uuid",
		"group_buy_managers.group_buy_id":      "uuid",
		"favorite_managers.owner_id":           "uuid",
		"group_buys.payment_cash_enabled":      "boolean",
		"group_buys.payment_timing_changed_at": "timestamp with time zone",
	}
	for col, typ := range types {
		var got string
		require.NoError(t, db.Raw(`
			SELECT format_type(a.atttypid, a.atttypmod)
			FROM pg_attribute a JOIN pg_class c ON c.oid = a.attrelid
			WHERE c.relname = split_part(?, '.', 1) AND a.attname = split_part(?, '.', 2)`, col, col).Scan(&got).Error)
		assert.Equal(t, typ, got, col)
	}
}

// TestMigrations_GroupBuyConstraints checks the constraints of the group buy tables
// that the program relies on.
func TestMigrations_GroupBuyConstraints(t *testing.T) {
	db := pgtest.New(t)
	u1, u2 := testid.ID("u-1"), testid.ID("u-2")
	gb := testid.ID("gb-1")
	ev := testid.ID("ev-1")
	p := testid.ID("p-1")

	mustExec(t, db, `INSERT INTO users (id, display_name) VALUES (?, 'A'), (?, 'B')`, u1, u2)
	mustExec(t, db, `INSERT INTO group_buys (id, creator_id, title, source_currency, exchange_rate)
		VALUES (?, ?, 'Snacks', 'JPY', 0.23)`, gb, u1)
	mustExec(t, db, `INSERT INTO events (id, creator_id, title, start_time, end_time) VALUES (?, ?, 'E', now(), now())`, ev, u1)

	var status, method string
	var digit int
	require.NoError(t, db.Raw(`SELECT status, rounding_method, rounding_digit FROM group_buys WHERE id = ?`, gb).
		Row().Scan(&status, &method, &digit))
	assert.Equal(t, "draft", status)
	assert.Equal(t, "ceil", method)
	assert.Zero(t, digit)

	rejected := []struct {
		name string
		sql  string
		args []any
	}{
		{"unknown status", `UPDATE group_buys SET status = 'active' WHERE id = ?`, []any{gb}},
		{"lower-case currency", `UPDATE group_buys SET source_currency = 'jpy' WHERE id = ?`, []any{gb}},
		{"zero exchange rate", `UPDATE group_buys SET exchange_rate = 0 WHERE id = ?`, []any{gb}},
		{"rounding digit 5", `UPDATE group_buys SET rounding_digit = 5 WHERE id = ?`, []any{gb}},
		{"empty title", `UPDATE group_buys SET title = '' WHERE id = ?`, []any{gb}},
		{"favorite of oneself", `INSERT INTO favorite_managers (owner_id, user_id) VALUES (?, ?)`, []any{u1, u1}},
		{"unknown pickup type", `INSERT INTO pickup_options (id, group_buy_id, type) VALUES (?, ?, 'ship')`, []any{testid.ID("po-x"), gb}},
		{"external link for self pickup", `INSERT INTO pickup_options (id, group_buy_id, type, info_mode) VALUES (?, ?, 'self', 'external_link')`, []any{testid.ID("po-y"), gb}},
		{"pickup note over 30 characters", `INSERT INTO pickup_options (id, group_buy_id, type, note) VALUES (?, ?, 'home', repeat('a', 31))`, []any{testid.ID("po-z"), gb}},
		{"invite for both a group buy and an event", `INSERT INTO manager_invites (id, token_hash, group_buy_id, event_id, created_by, expires_at)
			VALUES (?, '\x01', ?, ?, ?, now())`, []any{testid.ID("inv-x"), gb, ev, u1}},
		{"invite used without a user", `INSERT INTO manager_invites (id, token_hash, group_buy_id, created_by, expires_at, used_at)
			VALUES (?, '\x02', ?, ?, now(), now())`, []any{testid.ID("inv-y"), gb, u1}},
		{"invite for a missing event", `INSERT INTO manager_invites (id, token_hash, event_id, created_by, expires_at)
			VALUES (?, '\x03', ?, ?, now())`, []any{testid.ID("inv-z"), testid.ID("no-event"), u1}},
		{"product rounding override with only the method", `INSERT INTO products (id, group_buy_id, name, price_original, price_final, rounding_method)
			VALUES (?, ?, 'X', 1, 1, 'floor')`, []any{testid.ID("p-x"), gb}},
	}
	for _, r := range rejected {
		assert.Error(t, db.Exec(r.sql, r.args...).Error, r.name)
	}

	mustExec(t, db, `INSERT INTO group_buy_managers (group_buy_id, user_id) VALUES (?, ?)`, gb, u2)
	mustExec(t, db, `INSERT INTO favorite_managers (owner_id, user_id) VALUES (?, ?)`, u1, u2)
	mustExec(t, db, `INSERT INTO pickup_options (id, group_buy_id, type, fee) VALUES (?, ?, 'home', 60)`, testid.ID("po-1"), gb)
	mustExec(t, db, `INSERT INTO pickup_options (id, group_buy_id, type, info_mode, external_url) VALUES (?, ?, 'store', 'external_link', 'https://example.test')`, testid.ID("po-2"), gb)
	assert.Error(t, db.Exec(`INSERT INTO pickup_options (id, group_buy_id, type) VALUES (?, ?, 'home')`, testid.ID("po-3"), gb).Error,
		"one pickup option per type")
	mustExec(t, db, `INSERT INTO manager_invites (id, token_hash, event_id, created_by, expires_at) VALUES (?, '\x04', ?, ?, now())`,
		testid.ID("inv-1"), ev, u1)

	mustExec(t, db, `INSERT INTO products (id, group_buy_id, name, price_original, price_final) VALUES (?, ?, 'Pocky', 300.50, 70)`, p, gb)
	mustExec(t, db, `INSERT INTO product_specs (id, product_id, name, is_default, max_quantity, price_final) VALUES (?, ?, '', true, 10, 70)`, testid.ID("ps-0"), p)
	assert.Error(t, db.Exec(`INSERT INTO product_specs (id, product_id, name, is_default, price_final) VALUES (?, ?, 'Red', true, 70)`, testid.ID("ps-x"), p).Error,
		"a named spec is not the default spec")
	assert.Error(t, db.Exec(`INSERT INTO product_specs (id, product_id, name, price_final) VALUES (?, ?, '', 70)`, testid.ID("ps-y"), p).Error,
		"an unnamed spec must be the default spec")

	// Two specs can swap names inside one transaction (the unique check is deferred).
	mustExec(t, db, `INSERT INTO product_specs (id, product_id, name, price_final) VALUES (?, ?, 'Red', 70), (?, ?, 'Blue', 70)`,
		testid.ID("ps-1"), p, testid.ID("ps-2"), p)
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`UPDATE product_specs SET name = 'Blue' WHERE id = ?`, testid.ID("ps-1")).Error; err != nil {
			return err
		}
		return tx.Exec(`UPDATE product_specs SET name = 'Red' WHERE id = ?`, testid.ID("ps-2")).Error
	}))
	assert.Error(t, db.Exec(`UPDATE product_specs SET name = 'Blue' WHERE id = ?`, testid.ID("ps-2")).Error,
		"spec names stay unique per product")

	// Deleting the group buy removes its managers, pickup options, products, specs and invites.
	mustExec(t, db, `INSERT INTO manager_invites (id, token_hash, group_buy_id, created_by, expires_at) VALUES (?, '\x05', ?, ?, now())`,
		testid.ID("inv-2"), gb, u1)
	mustExec(t, db, `DELETE FROM group_buys WHERE id = ?`, gb)
	for _, table := range []string{"group_buy_managers", "pickup_options", "products", "product_specs"} {
		var n int64
		require.NoError(t, db.Table(table).Count(&n).Error)
		assert.Zero(t, n, table)
	}
	var invites int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM manager_invites WHERE group_buy_id IS NOT NULL`).Scan(&invites).Error)
	assert.Zero(t, invites)
}

func mustExec(t *testing.T, db *gorm.DB, sql string, args ...any) {
	t.Helper()
	require.NoError(t, db.Exec(sql, args...).Error, sql)
}
