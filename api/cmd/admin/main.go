// Command admin runs maintenance tasks on the host, straight against the
// database.
//
//	admin promote <user ID>   make the user a sysadmin
//
// The first sysadmin has to come from here: the API only lets an existing
// sysadmin change roles, and no HTTP route does this (AU-10). The user ID is
// shown on the user's own profile page. The command reads the same DB_*
// environment variables as cmd/migrate.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/google/uuid"
	"github.com/joho/godotenv"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/db"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

const usage = "usage: admin promote <user ID>"

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err := runWithEnv(context.Background(), os.Args[1:], os.Stdout); err != nil {
		slog.Error("admin failed", "error", err)
		os.Exit(1)
	}
}

// runWithEnv checks the arguments before it touches the database, then
// connects with the DB_* variables.
func runWithEnv(ctx context.Context, args []string, stdout io.Writer) error {
	if err := checkArgs(args); err != nil {
		return err
	}
	_ = godotenv.Load()
	cfg, err := dbConfigFromEnv()
	if err != nil {
		return err
	}
	cfg.LogLevel, err = db.LogLevelFromEnv()
	if err != nil {
		return err
	}
	gormDB, err := db.Connect(cfg)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	sqlDB, err := gormDB.DB()
	if err != nil {
		return err
	}
	defer sqlDB.Close()
	return run(ctx, gormDB, args, stdout)
}

func checkArgs(args []string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	if args[0] != "promote" {
		return fmt.Errorf("unknown command %q; %s", args[0], usage)
	}
	if len(args) != 2 {
		return errors.New(usage)
	}
	if _, err := uuid.Parse(args[1]); err != nil || len(args[1]) != 36 {
		return fmt.Errorf("%q is not a user ID (a uuid)", args[1])
	}
	return nil
}

// run executes one command against database. It prints only after the change
// is written, and prints no secrets: the ID and display name of the user.
func run(ctx context.Context, database *gorm.DB, args []string, stdout io.Writer) error {
	if err := checkArgs(args); err != nil {
		return err
	}
	id := strings.ToLower(args[1])
	repo := postgres.NewUserRepository(database)
	u, err := repo.GetByID(ctx, id)
	if errors.Is(err, user.ErrNotFound) {
		return fmt.Errorf("no user with ID %s", id)
	}
	if err != nil {
		return err
	}
	if err := repo.SetRole(ctx, id, user.RoleSysAdmin); err != nil {
		if errors.Is(err, user.ErrNotFound) {
			return fmt.Errorf("no user with ID %s", id)
		}
		return err
	}
	// %q: the display name is user-chosen text, and must not carry control
	// characters into the operator's terminal.
	_, err = fmt.Fprintf(stdout, "promoted %s (%q) to sysadmin\n", id, u.DisplayName)
	return err
}

// dbConfigFromEnv reads the same DB_* variables as cmd/server and cmd/migrate,
// with the same defaults; DB_PASSWORD has no fallback.
func dbConfigFromEnv() (db.Config, error) {
	password := os.Getenv("DB_PASSWORD")
	if password == "" {
		return db.Config{}, errors.New("DB_PASSWORD is not set")
	}
	return db.Config{
		Host:     envOrDefault("DB_HOST", "localhost"),
		Port:     envOrDefault("DB_PORT", "5432"),
		User:     envOrDefault("DB_USER", "buygo"),
		Password: password,
		DBName:   envOrDefault("DB_NAME", "buygo"),
		SSLMode:  envOrDefault("DB_SSLMODE", "disable"),
	}, nil
}

func envOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
