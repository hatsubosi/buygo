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

// TestMigrations_EventTimeZone rolls 00012 back and applies it again over an
// existing event: it becomes Asia/Taipei, and the table refuses an empty or
// missing zone (EV-06).
func TestMigrations_EventTimeZone(t *testing.T) {
	db := pgtest.New(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	ctx := context.Background()
	p, err := migrations.NewProvider(sqlDB)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = p.Up(ctx) })

	_, err = p.DownTo(ctx, 11)
	require.NoError(t, err, "down")
	assert.NotContains(t, tableColumns(t, db, "events"), "time_zone")

	owner := testid.ID("u")
	mustExec(t, db, `INSERT INTO users (id, display_name, role, created_at) VALUES (?, 'A', 'organizer', now())`, owner)
	mustExec(t, db, `INSERT INTO events (id, creator_id, title, start_time, end_time, status, updated_at)
		VALUES (?, ?, 'ev', now(), now(), 'draft', now())`, testid.ID("e"), owner)

	_, err = p.Up(ctx)
	require.NoError(t, err, "up again")
	var zone string
	require.NoError(t, db.Raw(`SELECT time_zone FROM events WHERE id = ?`, testid.ID("e")).Scan(&zone).Error)
	assert.Equal(t, "Asia/Taipei", zone, "existing events are Taipei")

	assert.NoError(t, db.Exec(`UPDATE events SET time_zone = 'America/New_York' WHERE id = ?`, testid.ID("e")).Error)
	assert.Error(t, db.Exec(`UPDATE events SET time_zone = '' WHERE id = ?`, testid.ID("e")).Error, "empty")
	assert.Error(t, db.Exec(`UPDATE events SET time_zone = NULL WHERE id = ?`, testid.ID("e")).Error, "null")
}
