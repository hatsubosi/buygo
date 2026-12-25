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

// TestMigrations_ImagePreviews checks that rows that existed before 00032
// survive it, that its down step removes only its own table, and that the
// table has the shape of docs/schema.sql and refuses bad rows (PV-07).
func TestMigrations_ImagePreviews(t *testing.T) {
	db := pgtest.New(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	p, err := migrations.NewProvider(sqlDB)
	require.NoError(t, err)
	ctx := context.Background()
	t.Cleanup(func() { _, _ = p.Up(ctx) }) // leave the schema as the other tests expect it

	exists := func() int {
		var n int
		require.NoError(t, db.Raw(`SELECT count(*) FROM information_schema.tables WHERE table_name = 'image_previews'`).Scan(&n).Error)
		return n
	}
	usr := testid.ID("ip-user")
	_, err = p.DownTo(ctx, 31)
	require.NoError(t, err)
	assert.Zero(t, exists(), "no table after the down step")
	mustExec(t, db, `INSERT INTO users (id, display_name) VALUES (?, 'org')`, usr)

	_, err = p.Up(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, exists())
	var kept int
	require.NoError(t, db.Raw(`SELECT count(*) FROM users WHERE id = ?`, usr).Scan(&kept).Error)
	assert.Equal(t, 1, kept, "the rows that existed survive the up step")

	assert.Equal(t, []string{"file_id", "width", "height", "created_at"}, tableColumns(t, db, "image_previews"))
	var kind string
	require.NoError(t, db.Raw(`SELECT udt_name FROM information_schema.columns
		WHERE table_name = 'image_previews' AND column_name = 'file_id'`).Scan(&kind).Error)
	assert.Equal(t, "uuid", kind, "any text column would count as a reference to the picture")

	ins := func(id string, width, height int) error {
		return db.Exec(`INSERT INTO image_previews (file_id, width, height, created_at) VALUES (?, ?, ?, now())`, id, width, height).Error
	}
	// No foreign key: a row needs nothing else to exist.
	require.NoError(t, ins(testid.ID("ip-1"), 1200, 1200))
	require.NoError(t, ins(testid.ID("ip-2"), 1, 1))
	assert.Error(t, ins(testid.ID("ip-1"), 10, 10), "one row per file")
	assert.Error(t, ins(testid.ID("ip-3"), 1201, 10), "too wide")
	assert.Error(t, ins(testid.ID("ip-4"), 10, 1201), "too tall")
	assert.Error(t, ins(testid.ID("ip-5"), 0, 10), "no width")
	assert.Error(t, ins(testid.ID("ip-6"), 10, 0), "no height")
	assert.Error(t, db.Exec(`INSERT INTO image_previews (file_id, width, height) VALUES (?, 1, 1)`, testid.ID("ip-7")).Error, "no time")
}
