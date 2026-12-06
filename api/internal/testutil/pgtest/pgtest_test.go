package pgtest_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

func TestMain(m *testing.M) {
	pgtest.Main(m)
}

func TestNew_InsertsAndReadsBackUser(t *testing.T) {
	db := pgtest.New(t)

	in := model.User{ID: "u-1", Name: "Alice", Email: "alice@example.com", Role: 1}
	require.NoError(t, db.Create(&in).Error)

	var out model.User
	require.NoError(t, db.First(&out, "id = ?", "u-1").Error)
	assert.Equal(t, "Alice", out.Name)
	assert.Equal(t, "alice@example.com", out.Email)
	assert.Equal(t, 1, out.Role)
}

func TestNew_StartsEachTestWithEmptyTables(t *testing.T) {
	db := pgtest.New(t)
	require.NoError(t, db.Create(&model.User{ID: "u-2", Email: "b@example.com"}).Error)

	db = pgtest.New(t)

	var n int64
	require.NoError(t, db.Model(&model.User{}).Count(&n).Error)
	assert.Zero(t, n)
}

func TestNew_KeepsGooseVersionTable(t *testing.T) {
	db := pgtest.New(t)
	require.NoError(t, db.Exec(`CREATE TABLE IF NOT EXISTS goose_db_version (
		id serial PRIMARY KEY, version_id bigint NOT NULL, is_applied boolean NOT NULL)`).Error)
	require.NoError(t, db.Exec(`INSERT INTO goose_db_version (version_id, is_applied) VALUES (1, true)`).Error)

	db = pgtest.New(t)

	var n int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM goose_db_version`).Scan(&n).Error)
	assert.Equal(t, int64(1), n)
	require.NoError(t, db.Exec(`DROP TABLE goose_db_version`).Error)
}

func TestNew_PoolAllowsAtLeast20Connections(t *testing.T) {
	db := pgtest.New(t)

	sqlDB, err := db.DB()
	require.NoError(t, err)
	assert.GreaterOrEqual(t, sqlDB.Stats().MaxOpenConnections, 20)
}

func TestNew_ServesPostgres18(t *testing.T) {
	db := pgtest.New(t)

	var version string
	require.NoError(t, db.Raw(`SHOW server_version`).Scan(&version).Error)
	assert.Regexp(t, `^18\.`, version)
}
