package migrations_test

import (
	"context"
	"testing"

	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/migrations"
)

// TestMigrations_BaselineDownIsRefused: `migrate down` takes back the newest
// migration, and while that is the baseline it would be the whole database.
// The migrations after the baseline go back first, and a table one of them
// made goes with it (00016), so the tables are compared from the baseline on.
func TestMigrations_BaselineDownIsRefused(t *testing.T) {
	db := pgtest.New(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	ctx := context.Background()
	p, err := migrations.NewProvider(sqlDB)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = p.Up(ctx) })

	_, err = p.DownTo(ctx, 13)
	require.NoError(t, err)
	before := publicTables(t, db)
	require.NotEmpty(t, before)
	_, err = p.DownTo(ctx, 12)
	require.ErrorContains(t, err, "cannot be rolled back")
	assert.Equal(t, before, publicTables(t, db))
	pending, err := p.HasPending(ctx)
	require.NoError(t, err)
	assert.True(t, pending, "the migrations after the baseline were taken back")
	version, err := p.GetDBVersion(ctx)
	require.NoError(t, err)
	assert.Equal(t, int64(13), version, "the baseline is still recorded as applied")
}

// TestMigrations_OldDatabaseFails: a database built from the files the
// baseline replaced (goose versions 1 to 12) must not pass as up to date.
func TestMigrations_OldDatabaseFails(t *testing.T) {
	db := pgtest.New(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	ctx := context.Background()
	var applied []int64
	require.NoError(t, db.Raw(`SELECT version_id FROM goose_db_version WHERE version_id > 0 AND is_applied ORDER BY version_id`).Scan(&applied).Error)
	restore := func() { // the versions the database really has, whatever migrations come after the baseline
		mustExec(t, db, `DELETE FROM goose_db_version WHERE version_id > 0`)
		mustExec(t, db, `INSERT INTO goose_db_version (version_id, is_applied) SELECT v, true FROM unnest(?::bigint[]) v`, pq.Array(applied))
	}
	t.Cleanup(restore)

	mustExec(t, db, `DELETE FROM goose_db_version WHERE version_id > 0`)
	mustExec(t, db, `INSERT INTO goose_db_version (version_id, is_applied) SELECT v, true FROM generate_series(1, 12) v`)
	require.ErrorContains(t, migrations.Up(ctx, sqlDB), "already exists")
}
