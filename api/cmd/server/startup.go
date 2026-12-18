package main

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/hatsubosi/buygo/api/cmd/internal/settings"
)

// loadSettings reads and checks every setting the server needs, the same
// function `admin check-config` runs. Each fault is logged on its own line,
// and any fault is an error: main exits before it opens anything. Settings
// that are only worth a warning are logged here too.
func loadSettings(getenv func(string) string) (*settings.Settings, error) {
	s, errs := settings.Load(getenv)
	if len(errs) > 0 {
		for _, err := range errs {
			slog.Error("Invalid setting", "error", err)
		}
		return nil, errors.New("invalid settings")
	}
	if s.CookieKeyGenerated {
		slog.Warn("BUYGO_COOKIE_KEY is not set; using a random key, so logins in progress fail after a restart")
	}
	if !s.UploadsOn {
		slog.Warn("Image uploads are disabled: set every BUYGO_S3_* setting and BUYGO_IMAGE_PUBLIC_BASE_URL to enable them")
	}
	return s, nil
}

// runPeriodic calls fn once now and then every interval until ctx is done.
func runPeriodic(ctx context.Context, interval time.Duration, fn func(context.Context)) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		fn(ctx)
		if ctx.Err() != nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
