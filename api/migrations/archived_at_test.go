package migrations_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

// TestMigrations_ArchivedAt checks that the archived status and its time
// stay together (GB-22, EV-04): neither is stored without the other.
func TestMigrations_ArchivedAt(t *testing.T) {
	db := pgtest.New(t)

	owner := testid.ID("u")
	mustExec(t, db, `INSERT INTO users (id, display_name, role, created_at) VALUES (?, 'A', 'organizer', now())`, owner)
	mustExec(t, db, `INSERT INTO group_buys (id, creator_id, title, source_currency, exchange_rate, status, updated_at)
		VALUES (?, ?, 'gb', 'JPY', 0.2, 'closed', now())`, testid.ID("g"), owner)
	mustExec(t, db, `INSERT INTO events (id, creator_id, title, start_time, end_time, status, updated_at)
		VALUES (?, ?, 'ev', now(), now(), 'closed', now())`, testid.ID("e"), owner)

	for _, table := range []string{"group_buys", "events"} {
		assert.Error(t, db.Exec(`UPDATE `+table+` SET status = 'archived'`).Error, "%s archived without a time", table)
		assert.Error(t, db.Exec(`UPDATE `+table+` SET archived_at = now()`).Error, "%s with a time but not archived", table)
		assert.NoError(t, db.Exec(`UPDATE `+table+` SET status = 'archived', archived_at = now()`).Error, table)
		assert.Error(t, db.Exec(`UPDATE `+table+` SET status = 'closed'`).Error, "%s restored with the time kept", table)
		assert.NoError(t, db.Exec(`UPDATE `+table+` SET status = 'closed', archived_at = NULL`).Error, table)
	}
}
