package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/hatsubosi/buygo/api/cmd/internal/settings"
	"github.com/hatsubosi/buygo/api/internal/adapter/db"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/adapter/storage/s3store"
	"github.com/hatsubosi/buygo/api/internal/service"
)

const pruneUsage = "prune-images takes --apply, --last-backup <RFC 3339> and --max-move <N, 1 or more>, each once; " + usage

// parsePruneArgs reads the flags that follow "prune-images".
func parsePruneArgs(args []string) (service.PruneOptions, error) {
	var o service.PruneOptions
	seen := map[string]bool{}
	for i := 0; i < len(args); i++ {
		flag := args[i]
		if seen[flag] {
			return o, errors.New(pruneUsage)
		}
		seen[flag] = true
		if flag == "--apply" {
			o.Apply = true
			continue
		}
		if i+1 == len(args) {
			return o, errors.New(pruneUsage)
		}
		i++
		var err error
		switch flag {
		case "--last-backup":
			if o.LastBackup, err = time.Parse(time.RFC3339, args[i]); err != nil || o.LastBackup.IsZero() {
				return o, fmt.Errorf("%w: --last-backup is not an RFC 3339 time", service.ErrPruneRefused)
			}
		case "--max-move":
			if o.MaxMove, err = strconv.Atoi(args[i]); err != nil || o.MaxMove < 1 {
				return o, errors.New(pruneUsage)
			}
		default:
			return o, errors.New(pruneUsage)
		}
	}
	return o, nil
}

// reportSettings prints the problems of the settings, one per line.
func reportSettings(errs []error, stderr io.Writer) error {
	for _, e := range errs {
		if _, werr := fmt.Fprintln(stderr, e); werr != nil {
			return werr
		}
	}
	return &settingsError{count: len(errs)}
}

// openPruneDB connects for prune-images and make-previews. Its report is all the command says,
// so GORM logs nothing: the default logger writes to standard output, and a
// failed connection's words hold the connection's settings.
func openPruneDB(cfg db.Config) (*gorm.DB, error) {
	cfg.LogLevel = logger.Silent
	database, err := db.Connect(cfg)
	if err != nil {
		var state interface{ SQLState() string }
		if errors.As(err, &state) {
			return nil, fmt.Errorf("connect to the database: it answered SQLSTATE %s", state.SQLState())
		}
		return nil, errors.New("connect to the database: it did not answer")
	}
	return database, nil
}

// pruneImages is admin prune-images (UP-05 to UP-07): it reports on standard
// error what it found and, with --apply, did. The storage is the one the
// server uses (cmd/internal/settings).
func pruneImages(ctx context.Context, database *gorm.DB, getenv func(string) string, now func() time.Time,
	args []string, stderr io.Writer,
) error {
	opts, err := parsePruneArgs(args[1:])
	if err != nil {
		return err
	}
	s, errs := settings.Load(getenv)
	if len(errs) > 0 {
		return reportSettings(errs, stderr)
	}
	var store service.PictureStore // stays nil when uploads are off
	if s.UploadsOn {
		store = s3store.New(s.S3)
	}
	return runPrune(ctx, service.NewImagePruner(store, postgres.NewPictureRefRepository(database), now), opts, stderr)
}

// runPrune runs the pruner and prints its report, when there is one.
func runPrune(ctx context.Context, pruner *service.ImagePruner, opts service.PruneOptions, stderr io.Writer) error {
	report, runErr := pruner.Prune(ctx, opts)
	if report != nil {
		if _, err := io.WriteString(stderr, report.Text()); err != nil {
			return errors.Join(runErr, err)
		}
	}
	return runErr
}
