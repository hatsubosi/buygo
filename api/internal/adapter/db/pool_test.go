package db

import (
	"database/sql"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" driver gorm's PostgreSQL driver uses
)

func TestParseMaxOpenConns(t *testing.T) {
	tests := []struct {
		raw     string
		want    int
		wantErr bool
	}{
		{"", DefaultMaxOpenConns, false},
		{"1", 1, false},
		{"20", 20, false},
		{"100", 100, false},
		{"0", 0, true},
		{"-3", 0, true},
		{"101", 0, true},
		{"many", 0, true},
		{"2.5", 0, true},
		{" 20", 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			got, err := ParseMaxOpenConns(tt.raw)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil && got != tt.want {
				t.Fatalf("limit = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestDefaultMaxOpenConnsIs20(t *testing.T) {
	if DefaultMaxOpenConns != 20 {
		t.Fatalf("DefaultMaxOpenConns = %d, want 20", DefaultMaxOpenConns)
	}
}

// poolOf opens a pool without dialling: sql.Open is lazy.
func poolOf(t *testing.T) *sql.DB {
	t.Helper()
	sqlDB, err := sql.Open("pgx", "host=127.0.0.1 port=1 user=x dbname=x sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return sqlDB
}

func TestSetPool_AppliesTheLimit(t *testing.T) {
	for _, tt := range []struct {
		name       string
		configured int
		want       int
	}{
		{"unset means the default", 0, 20},
		{"explicit", 8, 8},
		{"one", 1, 1},
		{"the largest allowed", MaxOpenConnsLimit, MaxOpenConnsLimit},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sqlDB := poolOf(t)
			setPool(sqlDB, tt.configured)
			if got := sqlDB.Stats().MaxOpenConnections; got != tt.want {
				t.Fatalf("MaxOpenConnections = %d, want %d", got, tt.want)
			}
		})
	}
}
