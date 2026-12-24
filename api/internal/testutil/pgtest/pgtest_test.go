package pgtest_test

import (
	"fmt"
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

// recorder is a test that keeps its failures and cleanups to itself.
type recorder struct {
	testing.TB
	failures []string
	cleanups []func()
}

func (r *recorder) Helper()          {}
func (r *recorder) Cleanup(f func()) { r.cleanups = append(r.cleanups, f) }
func (r *recorder) Errorf(format string, args ...any) {
	r.failures = append(r.failures, fmt.Sprintf(format, args...))
}
func (r *recorder) end() {
	for _, f := range r.cleanups {
		f()
	}
}

func TestFailOnDeadlock(t *testing.T) {
	db := pgtest.New(t)
	require.NoError(t, db.Exec(`INSERT INTO users (id, display_name) VALUES (?, 'a'), (?, 'b')`,
		testid.ID("d-1"), testid.ID("d-2")).Error)
	lock := `SELECT id FROM users WHERE id = ? FOR UPDATE`

	quiet := &recorder{TB: t}
	pgtest.FailOnDeadlock(quiet, db)
	quiet.end()
	assert.Empty(t, quiet.failures)

	seen := &recorder{TB: t}
	pgtest.FailOnDeadlock(seen, db)
	one, two := db.Begin(), db.Begin()
	require.NoError(t, one.Exec(lock, testid.ID("d-1")).Error)
	require.NoError(t, two.Exec(lock, testid.ID("d-2")).Error)
	done := make(chan error, 1)
	go func() {
		err := one.Exec(lock, testid.ID("d-2")).Error
		one.Rollback()
		done <- err
	}()
	errTwo := two.Exec(lock, testid.ID("d-1")).Error
	two.Rollback()
	errOne := <-done
	require.True(t, (errOne == nil) != (errTwo == nil), "one is aborted: %v / %v", errOne, errTwo)
	seen.end()
	assert.Equal(t, []string{"PostgreSQL detected 1 deadlock(s) during the test"}, seen.failures)
}
