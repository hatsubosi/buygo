package pgtest

import (
	"context"
	"testing"
	"time"

	"gorm.io/gorm"
)

// FailOnDeadlock fails t if PostgreSQL detects a deadlock between this call
// and the end of the test. It reads the server's own counter, because a write
// answers a deadlock with a plain conflict that no error can be told by. Call
// it before the concurrent calls; whatever they open must be closed by the
// time the test ends.
func FailOnDeadlock(t testing.TB, db *gorm.DB) {
	t.Helper()
	before := Deadlocks(t, db)
	t.Cleanup(func() {
		t.Helper()
		if n := Deadlocks(t, db) - before; n != 0 {
			t.Errorf("PostgreSQL detected %d deadlock(s) during the test", n)
		}
	})
}

// Deadlocks is how many deadlocks PostgreSQL has detected in db's database.
// A backend reports its own at some later moment, up to ten seconds on, but
// for certain before it exits: so the pool's idle connections are closed and
// the count is read once no other backend is left.
func Deadlocks(t testing.TB, db *gorm.DB) int64 {
	t.Helper()
	sqlDB, err := db.DB()
	if err != nil {
		t.Errorf("pgtest: %v", err)
		return 0
	}
	sqlDB.SetMaxIdleConns(0)
	defer sqlDB.SetMaxIdleConns(maxOpenConns)

	// Not t's context, which is already cancelled in a cleanup.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	conn, err := sqlDB.Conn(ctx)
	if err != nil {
		t.Errorf("pgtest: %v", err)
		return 0
	}
	defer conn.Close()
	for {
		var others int
		if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND backend_type = 'client backend' AND pid <> pg_backend_pid()`).Scan(&others); err != nil {
			t.Errorf("pgtest: waiting for the other backends to report their deadlocks: %v", err)
			return 0
		}
		if others == 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	var n int64
	if err := conn.QueryRowContext(ctx, `SELECT deadlocks FROM pg_stat_database WHERE datname = current_database()`).Scan(&n); err != nil {
		t.Errorf("pgtest: reading the deadlock count: %v", err)
	}
	return n
}
