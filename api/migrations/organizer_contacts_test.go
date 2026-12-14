package migrations_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

// TestMigrations_OrganizerContacts checks that rows inserted without contacts
// have none and the participants-only default, and that the tables refuse a
// sixth contact, a non-array and an unknown
// visibility (GB-23, EV-05).
func TestMigrations_OrganizerContacts(t *testing.T) {
	db := pgtest.New(t)

	owner := testid.ID("u")
	mustExec(t, db, `INSERT INTO users (id, display_name, role, created_at) VALUES (?, 'A', 'organizer', now())`, owner)
	mustExec(t, db, `INSERT INTO group_buys (id, creator_id, title, source_currency, exchange_rate, status, updated_at)
		VALUES (?, ?, 'gb', 'JPY', 0.2, 'draft', now())`, testid.ID("g"), owner)
	mustExec(t, db, `INSERT INTO events (id, creator_id, title, start_time, end_time, status, updated_at)
		VALUES (?, ?, 'ev', now(), now(), 'draft', now())`, testid.ID("e"), owner)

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
