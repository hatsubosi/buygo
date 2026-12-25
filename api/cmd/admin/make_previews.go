package main

import (
	"context"
	"errors"
	"io"
	"runtime/debug"
	"time"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/cmd/internal/settings"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/adapter/storage/s3store"
	"github.com/hatsubosi/buygo/api/internal/adapter/webpconv"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// previewsMemory is the soft limit of make-previews, which runs beside the
// server inside its container's memory limit.
const previewsMemory = 128 << 20

// parsePreviewArgs reads the flags that follow "make-previews".
func parsePreviewArgs(args []string) (apply bool, err error) {
	switch {
	case len(args) == 0:
		return false, nil
	case len(args) == 1 && args[0] == "--apply":
		return true, nil
	}
	return false, errors.New("make-previews takes --apply only; " + usage)
}

// makePreviews is admin make-previews (PV-10): it reports on standard error
// which covers have no JPEG copy and, with --apply, makes them.
func makePreviews(ctx context.Context, database *gorm.DB, getenv func(string) string, now func() time.Time,
	args []string, stderr io.Writer,
) error {
	defer debug.SetMemoryLimit(debug.SetMemoryLimit(previewsMemory))
	apply, err := parsePreviewArgs(args[1:])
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
	copies := service.NewCoverCopies(store, postgres.NewPictureRefRepository(database), webpconv.New(), now)
	return runMakePreviews(ctx, copies, apply, stderr)
}

// runMakePreviews runs it and prints its report, when there is one.
func runMakePreviews(ctx context.Context, copies *service.CoverCopies, apply bool, stderr io.Writer) error {
	report, runErr := copies.Run(ctx, apply)
	if report != nil {
		if _, err := io.WriteString(stderr, report.Text()); err != nil {
			return errors.Join(runErr, err)
		}
	}
	return runErr
}
