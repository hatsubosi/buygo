// Command migrate applies the embedded database migrations.
//
//	migrate up      apply every pending migration
//	migrate down    roll back the most recent migration (refused for the baseline)
//	migrate status  list migrations and whether each is applied
//
// It reads the same DB_* environment variables as cmd/server. The server
// does not migrate on start: deployments run `migrate up` first.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/joho/godotenv"
	"github.com/pressly/goose/v3"

	"github.com/hatsubosi/buygo/api/internal/adapter/db"
	"github.com/hatsubosi/buygo/api/migrations"
)

const usage = "usage: migrate up|down|status"

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err := run(context.Background(), os.Args[1:]); err != nil {
		slog.Error("migrate failed", "error", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New(usage)
	}
	cmd := args[0]
	if cmd != "up" && cmd != "down" && cmd != "status" {
		return fmt.Errorf("unknown command %q; %s", cmd, usage)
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

	p, err := migrations.NewProvider(sqlDB)
	if err != nil {
		return err
	}

	switch cmd {
	case "up":
		results, err := p.Up(ctx)
		if err != nil {
			return err
		}
		for _, r := range results {
			fmt.Printf("applied %s (%s)\n", r.Source.Path, r.Duration)
		}
		if len(results) == 0 {
			fmt.Println("no pending migrations")
		}
	case "down":
		r, err := p.Down(ctx)
		if err != nil {
			return err
		}
		fmt.Printf("rolled back %s (%s)\n", r.Source.Path, r.Duration)
	case "status":
		statuses, err := p.Status(ctx)
		if err != nil {
			return err
		}
		pending := 0
		for _, s := range statuses {
			state := "pending"
			if s.State == goose.StateApplied {
				state = "applied " + s.AppliedAt.Format("2006-01-02 15:04:05")
			} else {
				pending++
			}
			fmt.Printf("%-40s %s\n", s.Source.Path, state)
		}
		fmt.Printf("%d pending\n", pending)
	}
	return nil
}

// dbConfigFromEnv reads the same DB_* variables as cmd/server, with the same
// defaults, except that DB_PASSWORD has no built-in fallback: set it in the
// environment or in .env.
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
