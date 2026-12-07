package pgtest_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres/model"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

func TestMain(m *testing.M) {
	pgtest.Main(m)
}

func TestNew_InsertsAndReadsBackUser(t *testing.T) {
	db := pgtest.New(t)

	email := "alice@example.com"
	in := model.User{ID: testid.ID("u-1"), DisplayName: "Alice", Email: &email, Role: "user"}
	require.NoError(t, db.Create(&in).Error)

	var out model.User
	require.NoError(t, db.First(&out, "id = ?", testid.ID("u-1")).Error)
	assert.Equal(t, "Alice", out.DisplayName)
	require.NotNil(t, out.Email)
	assert.Equal(t, email, *out.Email)
	assert.Equal(t, "user", out.Role)
}

func TestNew_StartsEachTestWithEmptyTables(t *testing.T) {
	db := pgtest.New(t)
	require.NoError(t, db.Create(&model.User{ID: testid.ID("u-2"), DisplayName: "B", Role: "user"}).Error)

	db = pgtest.New(t)

	var n int64
	require.NoError(t, db.Model(&model.User{}).Count(&n).Error)
	assert.Zero(t, n)
}

func TestNew_KeepsGooseVersionTable(t *testing.T) {
	db := pgtest.New(t)
	var before int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM goose_db_version`).Scan(&before).Error)
	require.Positive(t, before, "migrations should have recorded their versions")

	db = pgtest.New(t)

	var after int64
	require.NoError(t, db.Raw(`SELECT count(*) FROM goose_db_version`).Scan(&after).Error)
	assert.Equal(t, before, after)
}

func TestNew_PoolAllowsAtLeast20Connections(t *testing.T) {
	db := pgtest.New(t)

	sqlDB, err := db.DB()
	require.NoError(t, err)
	assert.GreaterOrEqual(t, sqlDB.Stats().MaxOpenConnections, 20)
}

func TestNew_ServesPostgres19(t *testing.T) {
	db := pgtest.New(t)

	var version string
	require.NoError(t, db.Raw(`SHOW server_version`).Scan(&version).Error)
	assert.Regexp(t, `^19\.`, version)
}
