package migrations_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

// TestMigrations_EventTimeZone checks that an event inserted without a zone
// is in Asia/Taipei, and that the table refuses an empty or missing one
// (EV-06).
func TestMigrations_EventTimeZone(t *testing.T) {
	db := pgtest.New(t)

	owner := testid.ID("u")
	mustExec(t, db, `INSERT INTO users (id, display_name, role, created_at) VALUES (?, 'A', 'organizer', now())`, owner)
	mustExec(t, db, `INSERT INTO events (id, creator_id, title, start_time, end_time, status, updated_at)
		VALUES (?, ?, 'ev', now(), now(), 'draft', now())`, testid.ID("e"), owner)

	var zone string
	require.NoError(t, db.Raw(`SELECT time_zone FROM events WHERE id = ?`, testid.ID("e")).Scan(&zone).Error)
	assert.Equal(t, "Asia/Taipei", zone, "the default")

	assert.NoError(t, db.Exec(`UPDATE events SET time_zone = 'America/New_York' WHERE id = ?`, testid.ID("e")).Error)
	assert.Error(t, db.Exec(`UPDATE events SET time_zone = '' WHERE id = ?`, testid.ID("e")).Error, "empty")
	assert.Error(t, db.Exec(`UPDATE events SET time_zone = NULL WHERE id = ?`, testid.ID("e")).Error, "null")
}
