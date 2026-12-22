package db

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"os"
	"strconv"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type Config struct {
	Host     string
	Port     string
	User     string
	Password string // #nosec G117 -- DB config field name, not a hardcoded credential.
	DBName   string
	SSLMode  string
	// MaxOpenConns bounds the connections this process opens to PostgreSQL.
	// The zero value means DefaultMaxOpenConns.
	MaxOpenConns int
	// LogLevel is the gorm log level. The zero value means Warn.
	LogLevel logger.LogLevel
}

// The pool. Every request takes at most one connection (a transaction holds
// one from its first statement to its commit, and the transactions here are
// short: row locks, then a few statements), and nothing holds one between
// requests (no LISTEN, no background job, and no session lock: the one there
// is belongs to admin prune-images, a process of its own), so 20 serve far
// more requests per second than a 2 GB host can run. Without a bound one API
// process could open as many connections as PostgreSQL allows, each with its
// own working memory. The deployment sets PostgreSQL's max_connections to 40:
// every API instance counts DB_MAX_OPEN_CONNS of them, and cmd/migrate, the
// backup and a psql session need a few more.
const (
	// DefaultMaxOpenConns is the limit when DB_MAX_OPEN_CONNS is not set.
	DefaultMaxOpenConns = 20
	// MaxOpenConnsLimit is the largest DB_MAX_OPEN_CONNS accepted: PostgreSQL's
	// own default max_connections.
	MaxOpenConnsLimit = 100

	// maxIdleConns connections are kept open between bursts, so a quiet site
	// does not pay a new login and backend start per request.
	maxIdleConns = 10
	// connMaxLifetime recycles a connection now and then, so a backend that
	// grew its caches does not live for ever and a PostgreSQL restart or
	// failover is forgotten within the half hour at the latest.
	connMaxLifetime = 30 * time.Minute
	// connMaxIdleTime lets the idle ones go after a quiet spell.
	connMaxIdleTime = 5 * time.Minute
)

// ParseMaxOpenConns reads DB_MAX_OPEN_CONNS (raw): empty means
// DefaultMaxOpenConns, otherwise a whole number from 1 to MaxOpenConnsLimit.
func ParseMaxOpenConns(raw string) (int, error) {
	if raw == "" {
		return DefaultMaxOpenConns, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > MaxOpenConnsLimit {
		return 0, fmt.Errorf("invalid DB_MAX_OPEN_CONNS %q: want a whole number from 1 to %d", raw, MaxOpenConnsLimit)
	}
	return n, nil
}

// MaxOpenConnsFromEnv reads DB_MAX_OPEN_CONNS from the process environment.
func MaxOpenConnsFromEnv() (int, error) {
	return ParseMaxOpenConns(os.Getenv("DB_MAX_OPEN_CONNS"))
}

// setPool bounds the pool; maxOpen 0 means DefaultMaxOpenConns.
func setPool(sqlDB *sql.DB, maxOpen int) {
	if maxOpen <= 0 {
		maxOpen = DefaultMaxOpenConns
	}
	sqlDB.SetMaxOpenConns(maxOpen)
	sqlDB.SetMaxIdleConns(min(maxIdleConns, maxOpen))
	sqlDB.SetConnMaxLifetime(connMaxLifetime)
	sqlDB.SetConnMaxIdleTime(connMaxIdleTime)
}

// SlowQueryThreshold is how long a query may take before the warn level logs it.
const SlowQueryThreshold = 200 * time.Millisecond

// ParseLogLevel picks the gorm log level from BUYGO_DB_LOG_LEVEL (explicit)
// and APP_ENV (appEnv), both passed raw. An empty explicit value means info
// when appEnv is exactly "development" and warn otherwise, including when
// APP_ENV is unset.
func ParseLogLevel(explicit, appEnv string) (logger.LogLevel, error) {
	switch explicit {
	case "error":
		return logger.Error, nil
	case "warn":
		return logger.Warn, nil
	case "info":
		return logger.Info, nil
	case "":
		if appEnv == "development" {
			return logger.Info, nil
		}
		return logger.Warn, nil
	}
	return 0, fmt.Errorf("invalid BUYGO_DB_LOG_LEVEL %q: want error, warn or info", explicit)
}

// LogLevelFromEnv reads BUYGO_DB_LOG_LEVEL and APP_ENV from the process
// environment and applies ParseLogLevel.
func LogLevelFromEnv() (logger.LogLevel, error) {
	return ParseLogLevel(os.Getenv("BUYGO_DB_LOG_LEVEL"), os.Getenv("APP_ENV"))
}

// gorm's db.Scan records its SQL through the package-level logger.Recorder
// before handing it to the configured logger, and that path ignores
// ParameterizedQueries: the recorded SQL already has the values inlined.
// Dropping the values at the recorder keeps them out of the log for Scan too.
func init() {
	logger.RecorderParamsFilter = func(_ context.Context, sql string, _ ...interface{}) (string, []interface{}) {
		return sql, nil
	}
}

// newLogger builds the gorm logger Connect uses. Parameter values are never
// printed: the SQL is logged with its placeholders. A lookup that finds no
// row is not logged: callers treat it as an answer.
func newLogger(level logger.LogLevel, w logger.Writer) logger.Interface {
	return logger.New(w, logger.Config{
		SlowThreshold:             SlowQueryThreshold,
		LogLevel:                  level,
		IgnoreRecordNotFoundError: true,
		ParameterizedQueries:      true,
		Colorful:                  false,
	})
}

func Connect(cfg Config) (*gorm.DB, error) {
	dsn := fmt.Sprintf("host=%s user=%s password=%s dbname=%s port=%s sslmode=%s",
		cfg.Host, cfg.User, cfg.Password, cfg.DBName, cfg.Port, cfg.SSLMode)

	level := cfg.LogLevel
	if level == 0 {
		level = logger.Warn
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: newLogger(level, log.New(os.Stdout, "\r\n", log.LstdFlags)),
	})
	if err != nil {
		return nil, err
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	setPool(sqlDB, cfg.MaxOpenConns)

	log.Println("Connected to PostgreSQL database")
	return db, nil
}
