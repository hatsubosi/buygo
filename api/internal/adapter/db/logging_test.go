package db

import (
	"bytes"
	"errors"
	"log"
	"strings"
	"testing"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

func TestParseLogLevel(t *testing.T) {
	tests := []struct {
		name, explicit, appEnv string
		want                   logger.LogLevel
		wantErr                bool
	}{
		{"explicit error", "error", "development", logger.Error, false},
		{"explicit warn", "warn", "development", logger.Warn, false},
		{"explicit info", "info", "production", logger.Info, false},
		{"unset + development", "", "development", logger.Info, false},
		{"unset + production", "", "production", logger.Warn, false},
		{"unset + APP_ENV unset", "", "", logger.Warn, false},
		{"unset + other env", "", "staging", logger.Warn, false},
		{"explicit wins over development", "error", "development", logger.Error, false},
		{"unrecognized", "debug", "development", 0, true},
		{"wrong case is unrecognized", "INFO", "", 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseLogLevel(tt.explicit, tt.appEnv)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if err == nil && got != tt.want {
				t.Fatalf("level = %v, want %v", got, tt.want)
			}
			if err != nil && !strings.Contains(err.Error(), "BUYGO_DB_LOG_LEVEL") {
				t.Fatalf("error should name the variable: %v", err)
			}
		})
	}
}

func sessionWithLogger(t *testing.T, level logger.LogLevel) (*gorm.DB, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	l := newLogger(level, log.New(&buf, "", 0))
	return pgtest.New(t).Session(&gorm.Session{Logger: l}), &buf
}

func TestLogger_NeverPrintsParameterValues(t *testing.T) {
	const secret = "alice.secret@example.com"
	for _, lvl := range []logger.LogLevel{logger.Info, logger.Warn, logger.Error} {
		db, buf := sessionWithLogger(t, lvl)
		var n int
		db.Raw("SELECT count(*) FROM (SELECT 1 AS x) s WHERE 'a' = ?", secret).Scan(&n)
		// A failing statement also carries the value to the log at every level.
		db.Exec("SELECT no_such_column FROM (SELECT 1) s WHERE 'a' = ?", secret)
		if strings.Contains(buf.String(), secret) {
			t.Fatalf("level %v leaked a parameter value:\n%s", lvl, buf.String())
		}
		if lvl == logger.Info && !strings.Contains(buf.String(), "SELECT count(*)") {
			t.Fatalf("info level did not log the SQL:\n%s", buf.String())
		}
	}
}

func TestLogger_WarnSkipsFastQueryButLogsError(t *testing.T) {
	db, buf := sessionWithLogger(t, logger.Warn)
	var n int
	if err := db.Raw("SELECT 1").Scan(&n).Error; err != nil {
		t.Fatal(err)
	}
	if buf.Len() != 0 {
		t.Fatalf("warn logged a fast successful query:\n%s", buf.String())
	}
	if err := db.Exec("SELECT no_such_column FROM (SELECT 1) s").Error; err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(buf.String(), "no_such_column") {
		t.Fatalf("warn did not log the error:\n%s", buf.String())
	}
}

func TestLogger_WarnLogsSlowQuery(t *testing.T) {
	db, buf := sessionWithLogger(t, logger.Warn)
	if err := db.Exec("SELECT pg_sleep(0.3)").Error; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "SLOW SQL") {
		t.Fatalf("warn did not log a query slower than %v:\n%s", SlowQueryThreshold, buf.String())
	}
}

func TestLogger_ErrorLevelSkipsSlowQuery(t *testing.T) {
	db, buf := sessionWithLogger(t, logger.Error)
	if err := db.Exec("SELECT pg_sleep(0.3)").Error; err != nil {
		t.Fatal(err)
	}
	if buf.Len() != 0 {
		t.Fatalf("error level logged a slow query:\n%s", buf.String())
	}
}

// A lookup that finds nothing is an answer (a stale session cookie, a first
// login), not a problem: it logs nothing, while a real error still does.
func TestLogger_NotFoundIsNotLoggedButRealErrorsAre(t *testing.T) {
	for _, lvl := range []logger.LogLevel{logger.Warn, logger.Error} {
		db, buf := sessionWithLogger(t, lvl)
		var row struct{ Relname string }
		err := db.Table("pg_class").Where("relname = ?", "no_such_relation").Take(&row).Error
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Fatalf("level %v: err = %v, want not found", lvl, err)
		}
		if buf.Len() != 0 {
			t.Fatalf("level %v logged a row that is not there:\n%s", lvl, buf.String())
		}
		if err := db.Table("no_such_table").Take(&row).Error; err == nil || errors.Is(err, gorm.ErrRecordNotFound) {
			t.Fatalf("level %v: expected a real error, got %v", lvl, err)
		}
		if !strings.Contains(buf.String(), "no_such_table") {
			t.Fatalf("level %v did not log the real error:\n%s", lvl, buf.String())
		}
	}
}
