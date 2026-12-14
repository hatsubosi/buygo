package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/hatsubosi/buygo/api/internal/adapter/oauth"
	"github.com/hatsubosi/buygo/api/internal/adapter/storage/s3store"
	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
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

// defaultTimeZoneFromEnv returns the deployment's default time zone from
// BUYGO_DEFAULT_TIME_ZONE (EV-06): unset is Asia/Taipei; a set value must be
// an IANA name, or the server must not start.
func defaultTimeZoneFromEnv(value string) (string, error) {
	if value == "" {
		return event.FallbackTimeZone, nil
	}
	if err := event.CheckTimeZone(value); err != nil {
		return "", fmt.Errorf("BUYGO_DEFAULT_TIME_ZONE: %w", err)
	}
	return value, nil
}

// contactURLFromEnv returns where visitors reach whoever runs the site, from
// BUYGO_CONTACT_URL (A-13): an https address, shown on the privacy and terms
// pages. Those pages promise a way to ask, so outside development a missing
// one refuses to start.
func contactURLFromEnv(appEnv, value string) (string, error) {
	if value == "" {
		if isDevelopment(appEnv) {
			return "", nil
		}
		return "", errors.New("BUYGO_CONTACT_URL is required outside development")
	}
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return "", fmt.Errorf("BUYGO_CONTACT_URL %q is not an https address", value)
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

// cookieKeyFromEnv returns the key that signs buygo_oauth (A-13). Outside
// development a missing or short key refuses to start. In development a
// missing key is replaced by a random one, so flows do not survive a
// restart; a key that is set must still be valid.
func cookieKeyFromEnv(appEnv, value string) ([]byte, error) {
	if value == "" {
		if !isDevelopment(appEnv) {
			return nil, errors.New("BUYGO_COOKIE_KEY is required outside development")
		}
		key := make([]byte, oauth.MinCookieKeyBytes)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		return key, nil
	}
	return oauth.ParseCookieKey(value)
}

// providerSettings lists the login providers in display order with the
// environment prefix of their settings and their constructor.
var providerSettings = []struct {
	name   user.Provider
	prefix string
	newFn  func(oauth.Config) oauth.Provider
}{
	{user.ProviderDiscord, "BUYGO_DISCORD", func(c oauth.Config) oauth.Provider { return oauth.NewDiscord(c) }},
	{user.ProviderLine, "BUYGO_LINE", func(c oauth.Config) oauth.Provider { return oauth.NewLine(c) }},
	{user.ProviderGoogle, "BUYGO_GOOGLE", func(c oauth.Config) oauth.Provider { return oauth.NewGoogle(c) }},
}

// providersFromEnv returns the enabled providers and their display order. A
// provider is enabled by its client ID; an ID without its secret is an
// error, and the server must not start (A-13).
func providersFromEnv(getenv func(string) string) (map[user.Provider]oauth.Provider, []string, error) {
	enabled := map[user.Provider]oauth.Provider{}
	order := []string{}
	for _, s := range providerSettings {
		id := getenv(s.prefix + "_CLIENT_ID")
		if id == "" {
			continue
		}
		secret := getenv(s.prefix + "_CLIENT_SECRET")
		if secret == "" {
			return nil, nil, fmt.Errorf("%s_CLIENT_ID is set but %s_CLIENT_SECRET is not", s.prefix, s.prefix)
		}
		endpoints := map[user.Provider]oauth.Endpoints{
			user.ProviderDiscord: oauth.DiscordEndpoints,
			user.ProviderLine:    oauth.LineEndpoints,
			user.ProviderGoogle:  oauth.GoogleEndpoints,
		}[s.name]
		enabled[s.name] = s.newFn(oauth.Config{ClientID: id, ClientSecret: secret, Endpoints: endpoints})
		order = append(order, string(s.name))
	}
	return enabled, order, nil
}

// imageSettings are the storage settings of A-13; every one is needed for
// uploads. BUYGO_S3_REGION is optional.
var imageSettings = []string{
	"BUYGO_S3_ENDPOINT", "BUYGO_S3_BUCKET", "BUYGO_S3_ACCESS_KEY_ID", "BUYGO_S3_SECRET_ACCESS_KEY", "BUYGO_IMAGE_PUBLIC_BASE_URL",
}

// imageStorageFromEnv returns the image storage settings and whether
// uploads are on. With any setting missing, development turns uploads off
// (the caller warns; CreateImageUpload then answers FailedPrecondition)
// and any other environment refuses to start (A-13). The endpoint and the
// public base must be absolute http(s) URLs, the base https outside
// development (images on an https site).
func imageStorageFromEnv(appEnv string, getenv func(string) string) (cfg s3store.Config, base image.PublicBase, enabled bool, err error) {
	var missing []string
	for _, name := range imageSettings {
		if getenv(name) == "" {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		if isDevelopment(appEnv) {
			return s3store.Config{}, "", false, nil
		}
		return s3store.Config{}, "", false, fmt.Errorf("image storage settings missing outside development: %s", strings.Join(missing, ", "))
	}
	for _, name := range []string{"BUYGO_S3_ENDPOINT", "BUYGO_IMAGE_PUBLIC_BASE_URL"} {
		u, perr := url.Parse(getenv(name))
		if perr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
			return s3store.Config{}, "", false, fmt.Errorf("%s must be an absolute http(s) URL without query", name)
		}
	}
	// Images on an https site must come from https too (mixed content).
	if !isDevelopment(appEnv) && !strings.HasPrefix(getenv("BUYGO_IMAGE_PUBLIC_BASE_URL"), "https://") {
		return s3store.Config{}, "", false, errors.New("BUYGO_IMAGE_PUBLIC_BASE_URL must be https outside development")
	}
	cfg = s3store.Config{
		Endpoint:        getenv("BUYGO_S3_ENDPOINT"),
		Region:          getenv("BUYGO_S3_REGION"),
		Bucket:          getenv("BUYGO_S3_BUCKET"),
		AccessKeyID:     getenv("BUYGO_S3_ACCESS_KEY_ID"),
		SecretAccessKey: getenv("BUYGO_S3_SECRET_ACCESS_KEY"),
	}
	return cfg, image.PublicBase(strings.TrimRight(getenv("BUYGO_IMAGE_PUBLIC_BASE_URL"), "/")), true, nil
}
