package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"
)

// siteOriginFromEnv returns the site origin from BUYGO_SITE_ORIGIN (A-13).
// Unset, it is http://localhost:<port> in development and an error
// otherwise. A set value must be a bare origin: http or https, a host, and
// nothing after it, not even a trailing slash, because it is compared with
// the Origin header byte for byte.
func siteOriginFromEnv(appEnv, port, value string) (string, error) {
	if value == "" {
		if isDevelopment(appEnv) {
			return "http://localhost:" + port, nil
		}
		return "", errors.New("BUYGO_SITE_ORIGIN is required outside development")
	}
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" ||
		value != u.Scheme+"://"+u.Host {
		return "", fmt.Errorf("BUYGO_SITE_ORIGIN %q is not an origin such as https://example.com", value)
	}
	return value, nil
}

// devLoginFromEnv reports whether the fake login is on (AU-11). It needs
// BUYGO_DEV_LOGIN=true and APP_ENV=development; the flag with any other
// APP_ENV, including unset, is an error: the server must not start.
func devLoginFromEnv(appEnv, value string) (bool, error) {
	if value != "true" {
		return false, nil
	}
	if !isDevelopment(appEnv) {
		return false, errors.New("BUYGO_DEV_LOGIN=true is only allowed with APP_ENV=development")
	}
	return true, nil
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
