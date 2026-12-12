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

// TestMigrations_Announcements checks work item 6-1: the table has the shape
// from docs/wayfinder/impl/schema.sql (columns, CHECKs, the window index).
func TestMigrations_Announcements(t *testing.T) {
	db := pgtest.New(t)

	assert.Equal(t, []string{"id", "title", "body", "pinned", "starts_at", "ends_at", "created_by", "created_at", "updated_at"},
		tableColumns(t, db, "announcements"))
	for col, typ := range map[string]string{
		"announcements.id": "uuid", "announcements.title": "text", "announcements.body": "text", "announcements.pinned": "boolean",
		"announcements.starts_at": "timestamp with time zone", "announcements.ends_at": "timestamp with time zone",
		"announcements.created_by": "uuid",
	} {
		assert.Equal(t, typ, columnType(t, db, col), col)
	}
	var idx string
	require.NoError(t, db.Raw(`SELECT indexdef FROM pg_indexes WHERE tablename = 'announcements' AND indexname = 'announcements_window_idx'`).Scan(&idx).Error)
	assert.Contains(t, idx, "(starts_at, ends_at)")

	mustExec(t, db, `INSERT INTO users (id, display_name, role, created_at) VALUES (?, 'A', 'sysadmin', now())`, testid.ID("u"))
	mustExec(t, db, `INSERT INTO announcements (id, title, starts_at, created_by) VALUES (?, 'ok', now(), ?)`, testid.ID("a-1"), testid.ID("u"))
	var body string
	var pinned bool
	require.NoError(t, db.Raw(`SELECT body FROM announcements`).Scan(&body).Error)
	require.NoError(t, db.Raw(`SELECT pinned FROM announcements`).Scan(&pinned).Error)
	assert.Equal(t, "", body, "body defaults to empty")
	assert.False(t, pinned, "pinned defaults to false")

	rejected := map[string]string{
		"empty title":        `UPDATE announcements SET title = ''`,
		"title over 100":     `UPDATE announcements SET title = repeat('字', 101)`,
		"body over 5000":     `UPDATE announcements SET body = repeat('字', 5001)`,
		"end equals start":   `UPDATE announcements SET ends_at = starts_at`,
		"end before start":   `UPDATE announcements SET ends_at = starts_at - interval '1 second'`,
		"null starts_at":     `UPDATE announcements SET starts_at = NULL`,
		"null created_by":    `UPDATE announcements SET created_by = NULL`,
		"unknown created_by": `UPDATE announcements SET created_by = '` + testid.ID("nobody") + `'`,
	}
	for name, sql := range rejected {
		assert.Error(t, db.Exec(sql).Error, name)
	}
	assert.NoError(t, db.Exec(`UPDATE announcements SET title = repeat('字', 100), body = repeat('字', 5000)`).Error, "the limits themselves pass")
	assert.NoError(t, db.Exec(`UPDATE announcements SET ends_at = NULL`).Error, "no end is fine")
}

// TestMigrations_AnnouncementsDownUp rolls 00009 back and applies it again.
func TestMigrations_AnnouncementsDownUp(t *testing.T) {
	db := pgtest.New(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	ctx := context.Background()
	p, err := migrations.NewProvider(sqlDB)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = p.Up(ctx) })

	before := publicTables(t, db)
	require.Contains(t, before, "announcements")
	_, err = p.DownTo(ctx, 8)
	require.NoError(t, err, "down")
	assert.Equal(t, []string{"announcements"}, minus(before, publicTables(t, db)), "down drops only the announcements table")
	assert.Empty(t, tableColumns(t, db, "announcements"))

	_, err = p.Up(ctx)
	require.NoError(t, err, "up again")
	assert.Equal(t, before, publicTables(t, db), "the same tables as before down")
	assert.Len(t, tableColumns(t, db, "announcements"), 9)
}
