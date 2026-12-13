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

// TestMigrations_OrganizerContacts rolls 00011 back and applies it again
// over existing rows: they get no contacts and the participants-only default,
// and the table refuses a sixth contact, a non-array and an unknown
// visibility (GB-23, EV-05).
func TestMigrations_OrganizerContacts(t *testing.T) {
	db := pgtest.New(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	ctx := context.Background()
	p, err := migrations.NewProvider(sqlDB)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = p.Up(ctx) })

	_, err = p.DownTo(ctx, 10)
	require.NoError(t, err, "down")
	for _, table := range []string{"group_buys", "events"} {
		cols := tableColumns(t, db, table)
		assert.NotContains(t, cols, "organizer_contacts", table)
		assert.NotContains(t, cols, "organizer_contact_visibility", table)
	}

	owner := testid.ID("u")
	mustExec(t, db, `INSERT INTO users (id, display_name, role, created_at) VALUES (?, 'A', 'organizer', now())`, owner)
	mustExec(t, db, `INSERT INTO group_buys (id, creator_id, title, source_currency, exchange_rate, status, updated_at)
		VALUES (?, ?, 'gb', 'JPY', 0.2, 'draft', now())`, testid.ID("g"), owner)
	mustExec(t, db, `INSERT INTO events (id, creator_id, title, start_time, end_time, status, updated_at)
		VALUES (?, ?, 'ev', now(), now(), 'draft', now())`, testid.ID("e"), owner)

	_, err = p.Up(ctx)
	require.NoError(t, err, "up again")
	for table, id := range map[string]string{"group_buys": testid.ID("g"), "events": testid.ID("e")} {
		var row struct {
			Contacts   string
			Visibility string
		}
		require.NoError(t, db.Raw(`SELECT organizer_contacts::text AS contacts, organizer_contact_visibility AS visibility FROM `+table+` WHERE id = ?`, id).Scan(&row).Error)
		assert.Equal(t, "[]", row.Contacts, table)
		assert.Equal(t, "participants", row.Visibility, table)

		set := func(contacts, visibility string) error {
			return db.Exec(`UPDATE `+table+` SET organizer_contacts = ?::jsonb, organizer_contact_visibility = ? WHERE id = ?`, contacts, visibility, id).Error
		}
		item := `{"label":"a","platform":"line","handle":"b"}`
		assert.NoError(t, set("["+item+","+item+","+item+","+item+","+item+"]", "everyone"), "%s five", table)
		assert.Error(t, set("["+item+","+item+","+item+","+item+","+item+","+item+"]", "everyone"), "%s six", table)
		assert.Error(t, set(`{"label":"a"}`, "everyone"), "%s not an array", table)
		assert.Error(t, set(`[]`, "nobody"), "%s unknown visibility", table)
		assert.Error(t, db.Exec(`UPDATE `+table+` SET organizer_contacts = NULL WHERE id = ?`, id).Error, "%s null", table)
	}
}
