package db

import (
	"context"
	"fmt"
	"log"
	"os"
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
	// LogLevel is the gorm log level. The zero value means Warn.
	LogLevel logger.LogLevel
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
// printed: the SQL is logged with its placeholders.
func newLogger(level logger.LogLevel, w logger.Writer) logger.Interface {
	return logger.New(w, logger.Config{
		SlowThreshold:             SlowQueryThreshold,
		LogLevel:                  level,
		IgnoreRecordNotFoundError: false,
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

	log.Println("Connected to PostgreSQL database")
	return db, nil
}
