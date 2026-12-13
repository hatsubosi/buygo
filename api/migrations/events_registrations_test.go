package migrations_test

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
	"github.com/hatsubosi/buygo/api/migrations"
)

// TestMigrations_EventsRegistrations checks work item 5-1: the event tables
// have the shape from docs/wayfinder/impl/schema.sql, reject bad rows,
// cascade the way the schema says, and roll back and forth with migration 8.
func TestMigrations_EventsRegistrations(t *testing.T) {
	db := pgtest.New(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	ctx := context.Background()
	p, err := migrations.NewProvider(sqlDB)
	require.NoError(t, err)
	// Whatever happens, leave the shared database fully migrated.
	t.Cleanup(func() { _, _ = p.Up(ctx) })

	assert.Equal(t, []string{"id", "creator_id", "title", "description", "cover_image_key", "status", "start_time", "end_time",
		"location", "registration_deadline", "allow_modification", "notice_text", "payment_cash_enabled",
		"payment_transfer_enabled", "transfer_instructions", "created_at", "updated_at", "archived_at",
		"organizer_contacts", "organizer_contact_visibility", "time_zone"}, tableColumns(t, db, "events"))
	assert.Equal(t, []string{"event_id", "user_id", "created_at"}, tableColumns(t, db, "event_managers"))
	assert.Equal(t, []string{"id", "event_id", "name", "price", "start_time", "end_time", "min_participants",
		"max_participants", "allow_multiple", "sort_order"}, tableColumns(t, db, "event_items"))
	assert.Equal(t, []string{"id", "event_id", "min_distinct_items", "discount_amount"}, tableColumns(t, db, "event_discounts"))
	assert.Equal(t, []string{"id", "event_id", "user_id", "contact_platform", "contact_handle", "note", "discount_amount",
		"notice_agreed_at", "checkin_code", "created_at", "updated_at"}, tableColumns(t, db, "registrations"))
	assert.Equal(t, []string{"registration_id", "event_item_id", "quantity", "unit_price", "attended_quantity",
		"attended_at", "attended_by"}, tableColumns(t, db, "registration_items"))
	assert.Empty(t, tableColumns(t, db, "discount_rules"), "replaced by event_discounts")

	assert.Equal(t, "text", columnType(t, db, "events.status"))
	assert.Equal(t, "uuid", columnType(t, db, "registration_items.event_item_id"))
	assert.Equal(t, "integer", columnType(t, db, "registration_items.quantity"))
	assert.Equal(t, "bigint", columnType(t, db, "registration_items.unit_price"))
	assert.Equal(t, "bigint", columnType(t, db, "registrations.discount_amount"))
	assert.Equal(t, "bigint", columnType(t, db, "event_items.price"))

	usr, other := testid.ID("ev-user"), testid.ID("ev-other")
	ev, item, reg := testid.ID("ev-1"), testid.ID("ev-item-1"), testid.ID("ev-reg-1")
	mustExec(t, db, `INSERT INTO users (id, display_name) VALUES (?, 'u'), (?, 'o')`, usr, other)
	mustExec(t, db, `INSERT INTO events (id, creator_id, title, start_time, end_time) VALUES (?, ?, 'e', now(), now())`, ev, usr)
	mustExec(t, db, `INSERT INTO event_managers (event_id, user_id) VALUES (?, ?)`, ev, other)
	mustExec(t, db, `INSERT INTO event_items (id, event_id, name, price) VALUES (?, ?, 'seat', 500)`, item, ev)
	mustExec(t, db, `INSERT INTO event_discounts (id, event_id, min_distinct_items, discount_amount) VALUES (?, ?, 2, 100)`, testid.ID("ev-d-1"), ev)
	mustExec(t, db, `INSERT INTO registrations (id, event_id, user_id, contact_platform, contact_handle, checkin_code)
		VALUES (?, ?, ?, 'line', '@u', repeat('a', 22))`, reg, ev, usr)
	mustExec(t, db, `INSERT INTO registration_items (registration_id, event_item_id, quantity, unit_price, attended_quantity)
		VALUES (?, ?, 2, 500, 2)`, reg, item)
	mustExec(t, db, `INSERT INTO payments (id, registration_id, method, amount, paid_at, recorded_by)
		VALUES (?, ?, 'cash', 1000, now(), ?)`, testid.ID("ev-pay-1"), reg, usr)

	var status string
	var cash, transfer, modification bool
	require.NoError(t, db.Raw(`SELECT status, payment_cash_enabled, payment_transfer_enabled, allow_modification FROM events WHERE id = ?`, ev).
		Row().Scan(&status, &cash, &transfer, &modification))
	assert.Equal(t, "draft", status)
	assert.True(t, cash)
	assert.False(t, transfer)
	assert.True(t, modification)

	q := func(format string, args ...string) string {
		s := format
		for _, a := range args {
			s = strings.Replace(s, "%s", "'"+a+"'", 1)
		}
		return s
	}
	rejected := map[string]string{
		"event status unknown":           q(`INSERT INTO events (id, creator_id, title, start_time, end_time, status) VALUES (%s, %s, 'e', now(), now(), 'live')`, testid.ID("x-1"), usr),
		"event empty title":              q(`INSERT INTO events (id, creator_id, title, start_time, end_time) VALUES (%s, %s, '', now(), now())`, testid.ID("x-2"), usr),
		"event ends before start":        q(`INSERT INTO events (id, creator_id, title, start_time, end_time) VALUES (%s, %s, 'e', now(), now() - interval '1 day')`, testid.ID("x-3"), usr),
		"event location over 200":        q(`INSERT INTO events (id, creator_id, title, start_time, end_time, location) VALUES (%s, %s, 'e', now(), now(), repeat('a', 201))`, testid.ID("x-4"), usr),
		"event without creator":          q(`INSERT INTO events (id, creator_id, title, start_time, end_time) VALUES (%s, %s, 'e', now(), now())`, testid.ID("x-5"), testid.ID("nobody")),
		"manager listed twice":           q(`INSERT INTO event_managers (event_id, user_id) VALUES (%s, %s)`, ev, other),
		"item negative price":            q(`INSERT INTO event_items (id, event_id, name, price) VALUES (%s, %s, 'i', -1)`, testid.ID("x-6"), ev),
		"item min participants 0":        q(`INSERT INTO event_items (id, event_id, name, price, min_participants) VALUES (%s, %s, 'i', 1, 0)`, testid.ID("x-7"), ev),
		"item negative max":              q(`INSERT INTO event_items (id, event_id, name, price, max_participants) VALUES (%s, %s, 'i', 1, -1)`, testid.ID("x-8"), ev),
		"discount needs 2 items":         q(`INSERT INTO event_discounts (id, event_id, min_distinct_items, discount_amount) VALUES (%s, %s, 1, 10)`, testid.ID("x-9"), ev),
		"discount amount 0":              q(`INSERT INTO event_discounts (id, event_id, min_distinct_items, discount_amount) VALUES (%s, %s, 3, 0)`, testid.ID("x-10"), ev),
		"discount same threshold":        q(`INSERT INTO event_discounts (id, event_id, min_distinct_items, discount_amount) VALUES (%s, %s, 2, 50)`, testid.ID("x-11"), ev),
		"second registration by user":    q(`INSERT INTO registrations (id, event_id, user_id, contact_platform, contact_handle, checkin_code) VALUES (%s, %s, %s, 'line', '@u', repeat('b', 22))`, testid.ID("x-12"), ev, usr),
		"duplicate checkin code":         q(`INSERT INTO registrations (id, event_id, user_id, contact_platform, contact_handle, checkin_code) VALUES (%s, %s, %s, 'line', '@o', repeat('a', 22))`, testid.ID("x-13"), ev, other),
		"short checkin code":             q(`INSERT INTO registrations (id, event_id, user_id, contact_platform, contact_handle, checkin_code) VALUES (%s, %s, %s, 'line', '@o', repeat('c', 21))`, testid.ID("x-14"), ev, other),
		"unknown contact platform":       q(`INSERT INTO registrations (id, event_id, user_id, contact_platform, contact_handle, checkin_code) VALUES (%s, %s, %s, 'sms', '@o', repeat('d', 22))`, testid.ID("x-15"), ev, other),
		"empty contact handle":           q(`INSERT INTO registrations (id, event_id, user_id, contact_platform, contact_handle, checkin_code) VALUES (%s, %s, %s, 'line', '', repeat('e', 22))`, testid.ID("x-16"), ev, other),
		"negative registration discount": q(`INSERT INTO registrations (id, event_id, user_id, contact_platform, contact_handle, checkin_code, discount_amount) VALUES (%s, %s, %s, 'line', '@o', repeat('f', 22), -1)`, testid.ID("x-17"), ev, other),
		"registration note over 500":     q(`INSERT INTO registrations (id, event_id, user_id, contact_platform, contact_handle, checkin_code, note) VALUES (%s, %s, %s, 'line', '@o', repeat('g', 22), repeat('n', 501))`, testid.ID("x-18"), ev, other),
		"registration item quantity 0":   q(`INSERT INTO registration_items (registration_id, event_item_id, quantity, unit_price) VALUES (%s, %s, 0, 1)`, reg, testid.ID("x-19")),
		"item listed twice":              q(`INSERT INTO registration_items (registration_id, event_item_id, quantity, unit_price) VALUES (%s, %s, 1, 1)`, reg, item),
		"negative unit price":            q(`UPDATE registration_items SET unit_price = -1 WHERE registration_id = %s`, reg),
		"attended more than quantity":    q(`UPDATE registration_items SET attended_quantity = 3 WHERE registration_id = %s`, reg),
		"negative attended":              q(`UPDATE registration_items SET attended_quantity = -1 WHERE registration_id = %s`, reg),
		"attended by nobody":             q(`UPDATE registration_items SET attended_by = %s WHERE registration_id = %s`, testid.ID("nobody"), reg),
		"payment on neither":             q(`INSERT INTO payments (id, method, amount, paid_at, recorded_by) VALUES (%s, 'cash', 1, now(), %s)`, testid.ID("x-20"), usr),
		"invite on neither":              q(`INSERT INTO manager_invites (id, token_hash, created_by, expires_at) VALUES (%s, '\x01', %s, now())`, testid.ID("x-21"), usr),
	}
	for name, sql := range rejected {
		assert.Error(t, db.Exec(sql).Error, name)
	}

	// Items that people registered for, and events with registrations, cannot be deleted.
	assert.Error(t, db.Exec(`DELETE FROM event_items WHERE id = ?`, item).Error, "registered item stays")
	assert.Error(t, db.Exec(`DELETE FROM events WHERE id = ?`, ev).Error, "event with registrations stays")

	// A manager invite for the event uses event_id and goes with the event.
	mustExec(t, db, `INSERT INTO manager_invites (id, token_hash, event_id, created_by, expires_at)
		VALUES (?, '\x02', ?, ?, now())`, testid.ID("ev-inv-1"), ev, usr)

	// Deleting the registration removes its items and its payment; the event keeps its items.
	mustExec(t, db, `DELETE FROM registrations WHERE id = ?`, reg)
	assert.Zero(t, count(t, db, `SELECT count(*) FROM registration_items`), "registration items cascade")
	assert.Zero(t, count(t, db, `SELECT count(*) FROM payments WHERE registration_id IS NOT NULL`), "payment cascades")
	assert.EqualValues(t, 1, count(t, db, `SELECT count(*) FROM event_items WHERE id = '`+item+`'`))

	// Deleting the event removes its managers, items, discounts and invites.
	mustExec(t, db, `DELETE FROM events WHERE id = ?`, ev)
	assert.Zero(t, count(t, db, `SELECT count(*) FROM event_managers WHERE event_id = '`+ev+`'`))
	assert.Zero(t, count(t, db, `SELECT count(*) FROM event_items WHERE event_id = '`+ev+`'`))
	assert.Zero(t, count(t, db, `SELECT count(*) FROM event_discounts WHERE event_id = '`+ev+`'`))
	assert.Zero(t, count(t, db, `SELECT count(*) FROM manager_invites WHERE event_id = '`+ev+`'`))

	before := publicTables(t, db)
	_, err = p.DownTo(ctx, 7)
	require.NoError(t, err, "down")
	down := publicTables(t, db)
	assert.ElementsMatch(t, []string{"announcements", "event_discounts"}, minus(before, down))
	assert.ElementsMatch(t, []string{"discount_rules"}, minus(down, before))
	assert.Contains(t, tableColumns(t, db, "registrations"), "total_amount", "old shape is back")

	_, err = p.Up(ctx)
	require.NoError(t, err, "up again")
	assert.Equal(t, before, publicTables(t, db), "up again: the same tables as before down")
	assert.Contains(t, tableColumns(t, db, "registrations"), "checkin_code")
}

func count(t *testing.T, db *gorm.DB, sql string) int64 {
	t.Helper()
	var n int64
	require.NoError(t, db.Raw(sql).Scan(&n).Error)
	return n
}
