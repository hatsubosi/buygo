// Package settings reads and checks every environment setting the API server
// needs before it listens. The server and `admin check-config` both call Load,
// so the command can never say "ok" for a set of settings the server refuses.
// Nothing here opens a connection: the database is not asked, the image
// storage is not asked, and no value is checked against the service it is
// for (a well-formed but wrong secret passes).
package settings

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"

	"github.com/hatsubosi/buygo/api/internal/adapter/db"
	"github.com/hatsubosi/buygo/api/internal/adapter/oauth"
	"github.com/hatsubosi/buygo/api/internal/adapter/smtpmail"
	"github.com/hatsubosi/buygo/api/internal/adapter/storage/s3store"
	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// OwnStorageEndpoint is the endpoint that means the images are kept on the
// production host itself (deploy/lib.sh, own_storage, compares the same text).
const OwnStorageEndpoint = "http://storage:8333"

// Settings is everything the server reads from the environment.
type Settings struct {
	AppEnv          string
	Port            string
	SiteOrigin      string
	DefaultTimeZone string
	ContactURL      string
	DevLogin        bool
	CookieKey       []byte
	// CookieKeyGenerated is true when development had no key and made one.
	CookieKeyGenerated bool
	Providers          map[user.Provider]oauth.Provider
	ProviderOrder      []string
	S3                 s3store.Config
	ImageBase          image.PublicBase
	UploadsOn          bool
	DB                 db.Config
	RateRPS            float64
	RateBurst          int
	TrustedProxy       bool
	// Mail is the server letters are handed to; nil while the site sends no
	// mail. MailDailyLimit is the most letters in 24 hours, 0 for no limit.
	Mail           *smtpmail.Config
	MailDailyLimit int
	// Discord turns the channel messages on (NT-31). DiscordBase stands in
	// for https://discord.com, in development only; "" is Discord itself.
	Discord     bool
	DiscordBase string
}

// Load reads and checks every setting. It reports every fault it finds, one
// error each, not only the first; the Settings it returns is only meant to be
// used when there are none. Each error names its setting and never prints the
// value of a secret.
func Load(getenv func(string) string) (*Settings, []error) {
	var errs []error
	fail := func(err error) {
		errs = append(errs, flatten(err)...)
	}
	s := &Settings{AppEnv: getenv("APP_ENV")}

	var err error
	if s.Port, err = portFromEnv(getenv("PORT")); err != nil {
		fail(err)
	}
	if s.SiteOrigin, err = siteOriginFromEnv(s.AppEnv, s.Port, getenv("BUYGO_SITE_ORIGIN")); err != nil {
		fail(err)
	}
	if s.DefaultTimeZone, err = defaultTimeZoneFromEnv(getenv("BUYGO_DEFAULT_TIME_ZONE")); err != nil {
		fail(err)
	}
	if s.ContactURL, err = contactURLFromEnv(s.AppEnv, getenv("BUYGO_CONTACT_URL")); err != nil {
		fail(err)
	}
	if s.DevLogin, err = DevLoginFromEnv(s.AppEnv, getenv("BUYGO_DEV_LOGIN")); err != nil {
		fail(err)
	}
	if s.CookieKey, err = cookieKeyFromEnv(s.AppEnv, getenv("BUYGO_COOKIE_KEY")); err != nil {
		fail(err)
	}
	s.CookieKeyGenerated = getenv("BUYGO_COOKIE_KEY") == ""
	if s.Providers, s.ProviderOrder, err = providersFromEnv(getenv); err != nil {
		fail(err)
	}
	if s.S3, s.ImageBase, s.UploadsOn, err = imageStorageFromEnv(s.AppEnv, getenv); err != nil {
		fail(err)
	}

	s.DB = db.Config{
		Host:     envOrDefault(getenv, "DB_HOST", "localhost"),
		Port:     envOrDefault(getenv, "DB_PORT", "5432"),
		User:     envOrDefault(getenv, "DB_USER", "buygo"),
		Password: getenv("DB_PASSWORD"),
		DBName:   envOrDefault(getenv, "DB_NAME", "buygo"),
		SSLMode:  envOrDefault(getenv, "DB_SSLMODE", "disable"),
	}
	if s.DB.Password == "" {
		if !IsDevelopment(s.AppEnv) {
			fail(errors.New("DB_PASSWORD is required outside development"))
		} else {
			s.DB.Password = "password"
		}
	}
	if s.DB.LogLevel, err = db.ParseLogLevel(getenv("BUYGO_DB_LOG_LEVEL"), s.AppEnv); err != nil {
		fail(err)
	}
	if s.DB.MaxOpenConns, err = db.ParseMaxOpenConns(getenv("DB_MAX_OPEN_CONNS")); err != nil {
		fail(err)
	}

	if s.RateRPS, s.RateBurst, err = rateLimitFromEnv(getenv("RATE_LIMIT_RPS"), getenv("RATE_LIMIT_BURST")); err != nil {
		fail(err)
	}
	s.TrustedProxy = getenv("BUYGO_TRUSTED_PROXY") == "true"
	if s.Mail, s.MailDailyLimit, err = mailFromEnv(s.AppEnv, getenv); err != nil {
		fail(err)
	}
	s.Discord = getenv("BUYGO_DISCORD_WEBHOOKS") == "true"
	if s.DiscordBase, err = discordBaseFromEnv(s.AppEnv, getenv("BUYGO_DISCORD_WEBHOOK_BASE")); err != nil {
		fail(err)
	}
	return s, errs
}

// Summary says in a few lines what the settings turn on. It prints no secret
// and no address that could hold one.
func (s *Settings) Summary() []string {
	env := s.AppEnv
	switch env {
	case "":
		env = "production (APP_ENV is not set)"
	case "development", "production":
	default:
		env = "production (APP_ENV is " + strconv.Quote(env) + ")"
	}
	providers := "none (nobody can log in)"
	if len(s.ProviderOrder) > 0 {
		providers = strings.Join(s.ProviderOrder, ", ")
	}
	storage := "off (uploads refused)"
	switch {
	case s.UploadsOn && s.S3.Endpoint == OwnStorageEndpoint:
		storage = "on, kept on this host"
	case s.UploadsOn:
		storage = "on, in R2 or another service"
	}
	proxy := "off"
	if s.TrustedProxy {
		proxy = "on"
	}
	letters := "off"
	switch {
	case s.Mail != nil && s.MailDailyLimit > 0:
		letters = fmt.Sprintf("on, at most %d letters in 24 hours", s.MailDailyLimit)
	case s.Mail != nil:
		letters = "on, no daily limit"
	}
	channels := "off"
	if s.Discord {
		channels = "on"
	}
	return []string{
		"environment: " + env,
		"site origin: " + s.SiteOrigin,
		"login providers: " + providers,
		"image storage: " + storage,
		fmt.Sprintf("database pool: %d connections", s.DB.MaxOpenConns),
		"trusted proxy: " + proxy,
		"mail: " + letters,
		"discord channels: " + channels,
	}
}

// flatten returns the errors an errors.Join holds, or err itself.
func flatten(err error) []error {
	if err == nil {
		return nil
	}
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		var out []error
		for _, e := range j.Unwrap() {
			out = append(out, flatten(e)...)
		}
		return out
	}
	return []error{err}
}

// IsDevelopment reports whether APP_ENV selects the development setup. Any
// other value, including unset, gets the production checks (A-13).
func IsDevelopment(appEnv string) bool {
	return appEnv == "development"
}

func envOrDefault(getenv func(string) string, key, fallback string) string {
	if v := getenv(key); v != "" {
		return v
	}
	return fallback
}

// shown is a setting that holds an address, as it may be printed: one with a
// user name or password inside it is not.
func shown(value string) string {
	if strings.Contains(value, "@") {
		return "(not shown: it holds a user name or password)"
	}
	return strconv.Quote(value)
}

// portFromEnv returns PORT, 8080 when unset; a set value must be a whole
// number from 1 to 65535.
func portFromEnv(value string) (string, error) {
	if value == "" {
		return "8080", nil
	}
	if n, err := strconv.Atoi(value); err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != value {
		return "", fmt.Errorf("PORT %q is not a whole number from 1 to 65535", value)
	}
	return value, nil
}

// rateLimitFromEnv reads RATE_LIMIT_RPS and RATE_LIMIT_BURST (A-13): unset
// is 100 and 200; a value that is set must be a number above zero (the burst
// a whole number), or the server must not start. Both are checked, so both
// faults are reported.
func rateLimitFromEnv(rpsValue, burstValue string) (rps float64, burst int, err error) {
	rps, burst = 100, 200
	var errs []error
	if rpsValue != "" {
		f, perr := strconv.ParseFloat(rpsValue, 64)
		if perr != nil || !(f > 0) || math.IsInf(f, 0) {
			errs = append(errs, fmt.Errorf("RATE_LIMIT_RPS %q is not a number above zero", rpsValue))
		} else {
			rps = f
		}
	}
	if burstValue != "" {
		n, perr := strconv.Atoi(burstValue)
		if perr != nil || n < 1 {
			errs = append(errs, fmt.Errorf("RATE_LIMIT_BURST %q is not a whole number above zero", burstValue))
		} else {
			burst = n
		}
	}
	return rps, burst, errors.Join(errs...)
}

// siteOriginFromEnv returns the site origin from BUYGO_SITE_ORIGIN (A-13).
// Unset, it is http://localhost:<port> in development and an error
// otherwise. A set value must be a bare origin: http or https, a host, and
// nothing after it, not even a trailing slash, because it is compared with
// the Origin header byte for byte.
func siteOriginFromEnv(appEnv, port, value string) (string, error) {
	if value == "" {
		if IsDevelopment(appEnv) {
			return "http://localhost:" + port, nil
		}
		return "", errors.New("BUYGO_SITE_ORIGIN is required outside development")
	}
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" ||
		value != u.Scheme+"://"+u.Host {
		return "", fmt.Errorf("BUYGO_SITE_ORIGIN %s is not an origin such as https://example.com", shown(value))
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
		if IsDevelopment(appEnv) {
			return "", nil
		}
		return "", errors.New("BUYGO_CONTACT_URL is required outside development")
	}
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return "", fmt.Errorf("BUYGO_CONTACT_URL %s is not an https address", shown(value))
	}
	return value, nil
}

// DevLoginFromEnv reports whether the fake login is on (AU-11). It needs
// BUYGO_DEV_LOGIN=true and APP_ENV=development; the flag with any other
// APP_ENV, including unset, is an error: the server must not start.
func DevLoginFromEnv(appEnv, value string) (bool, error) {
	if value != "true" {
		return false, nil
	}
	if !IsDevelopment(appEnv) {
		return false, errors.New("BUYGO_DEV_LOGIN=true is only allowed with APP_ENV=development")
	}
	return true, nil
}

// discordBaseFromEnv returns BUYGO_DISCORD_WEBHOOK_BASE, an http or https
// origin that channel messages are posted to instead of Discord, so that a
// test stack can receive them. Outside development it must not be set.
func discordBaseFromEnv(appEnv, value string) (string, error) {
	if value == "" {
		return "", nil
	}
	if !IsDevelopment(appEnv) {
		return "", errors.New("BUYGO_DISCORD_WEBHOOK_BASE is only allowed with APP_ENV=development")
	}
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Scheme+"://"+u.Host != value {
		return "", fmt.Errorf("BUYGO_DISCORD_WEBHOOK_BASE %s is not an http or https origin without a path", shown(value))
	}
	return value, nil
}

// cookieKeyFromEnv returns the key that signs buygo_oauth (A-13). Outside
// development a missing or short key refuses to start. In development a
// missing key is replaced by a random one, so flows do not survive a
// restart; a key that is set must still be valid.
func cookieKeyFromEnv(appEnv, value string) ([]byte, error) {
	if value == "" {
		if !IsDevelopment(appEnv) {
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
// provider is enabled by its client ID, and needs its secret with it: an ID
// without its secret, or a secret without its ID, is an error and the server
// must not start (A-13). Every provider that is wrong is reported. No
// provider at all is not an error.
func providersFromEnv(getenv func(string) string) (map[user.Provider]oauth.Provider, []string, error) {
	enabled := map[user.Provider]oauth.Provider{}
	order := []string{}
	var errs []error
	for _, s := range providerSettings {
		id := getenv(s.prefix + "_CLIENT_ID")
		secret := getenv(s.prefix + "_CLIENT_SECRET")
		switch {
		case id == "" && secret == "":
			continue
		case secret == "":
			errs = append(errs, fmt.Errorf("%s_CLIENT_ID is set but %s_CLIENT_SECRET is not", s.prefix, s.prefix))
			continue
		case id == "":
			errs = append(errs, fmt.Errorf("%s_CLIENT_SECRET is set but %s_CLIENT_ID is not", s.prefix, s.prefix))
			continue
		}
		endpoints := map[user.Provider]oauth.Endpoints{
			user.ProviderDiscord: oauth.DiscordEndpoints,
			user.ProviderLine:    oauth.LineEndpoints,
			user.ProviderGoogle:  oauth.GoogleEndpoints,
		}[s.name]
		enabled[s.name] = s.newFn(oauth.Config{ClientID: id, ClientSecret: secret, Endpoints: endpoints})
		order = append(order, string(s.name))
	}
	if len(errs) > 0 {
		return nil, nil, errors.Join(errs...)
	}
	return enabled, order, nil
}

// imageSettings are the storage settings of A-13; every one is needed for
// uploads. BUYGO_S3_REGION is optional.
var imageSettings = []string{
	"BUYGO_S3_ENDPOINT", "BUYGO_S3_BUCKET", "BUYGO_S3_ACCESS_KEY_ID", "BUYGO_S3_SECRET_ACCESS_KEY", "BUYGO_IMAGE_PUBLIC_BASE_URL",
}

// imageStorageFromEnv returns the image storage settings and whether
// uploads are on. With none of the five set, development turns uploads off
// (the caller warns; UploadImage then answers FailedPrecondition); with some
// but not all set, or in any other environment with any missing, it fails
// and names the missing ones (A-13). The endpoint and the
// public base must be absolute http(s) URLs, the base https outside
// development (images on an https site).
func imageStorageFromEnv(appEnv string, getenv func(string) string) (cfg s3store.Config, base image.PublicBase, enabled bool, err error) {
	var missing []string
	for _, name := range imageSettings {
		if getenv(name) == "" {
			missing = append(missing, name)
		}
	}
	switch {
	case len(missing) == len(imageSettings) && IsDevelopment(appEnv):
		return s3store.Config{}, "", false, nil
	case len(missing) > 0 && IsDevelopment(appEnv):
		return s3store.Config{}, "", false, fmt.Errorf("image storage settings are half filled; missing: %s (set all or none)", strings.Join(missing, ", "))
	case len(missing) > 0:
		return s3store.Config{}, "", false, fmt.Errorf("image storage settings missing outside development: %s", strings.Join(missing, ", "))
	}
	var faults []error
	for _, name := range []string{"BUYGO_S3_ENDPOINT", "BUYGO_IMAGE_PUBLIC_BASE_URL"} {
		u, perr := url.Parse(getenv(name))
		if perr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
			faults = append(faults, fmt.Errorf("%s must be an absolute http(s) URL without query", name))
		}
	}
	// Images on an https site must come from https too (mixed content).
	if len(faults) == 0 && !IsDevelopment(appEnv) && !strings.HasPrefix(getenv("BUYGO_IMAGE_PUBLIC_BASE_URL"), "https://") {
		faults = append(faults, errors.New("BUYGO_IMAGE_PUBLIC_BASE_URL must be https outside development"))
	}
	if len(faults) > 0 {
		return s3store.Config{}, "", false, errors.Join(faults...)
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

// mailSettings are the mail settings of A-13; every one is needed to send
// mail. BUYGO_MAIL_DAILY_LIMIT is optional.
var mailSettings = []string{
	"BUYGO_SMTP_HOST", "BUYGO_SMTP_PORT", "BUYGO_SMTP_USERNAME", "BUYGO_SMTP_PASSWORD", "BUYGO_MAIL_FROM",
}

// mailFromEnv returns the mail server, nil when none of its settings is set,
// and the daily limit (0: none). Some but not all set, or a value that cannot
// work, fails; no value is printed but the names (A-13).
func mailFromEnv(appEnv string, getenv func(string) string) (*smtpmail.Config, int, error) {
	var errs []error
	limit := 0
	if v := getenv("BUYGO_MAIL_DAILY_LIMIT"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			errs = append(errs, fmt.Errorf("BUYGO_MAIL_DAILY_LIMIT %q is not a whole number of 0 or more", v))
		}
		limit = n
	}
	var missing []string
	for _, name := range mailSettings {
		if getenv(name) == "" {
			missing = append(missing, name)
		}
	}
	switch {
	case len(missing) == len(mailSettings):
		return nil, limit, errors.Join(errs...)
	case len(missing) > 0:
		errs = append(errs, fmt.Errorf("mail settings are half filled; missing: %s (set all or none)", strings.Join(missing, ", ")))
		return nil, limit, errors.Join(errs...)
	}
	cfg := &smtpmail.Config{
		Host: getenv("BUYGO_SMTP_HOST"), Port: getenv("BUYGO_SMTP_PORT"),
		Username: getenv("BUYGO_SMTP_USERNAME"), Password: getenv("BUYGO_SMTP_PASSWORD"),
		From: getenv("BUYGO_MAIL_FROM"), Development: IsDevelopment(appEnv),
	}
	if n, err := strconv.Atoi(cfg.Port); err != nil || n < 1 || n > 65535 {
		errs = append(errs, fmt.Errorf("BUYGO_SMTP_PORT %q is not a whole number from 1 to 65535", cfg.Port))
	}
	if strings.ContainsAny(cfg.Host, " /:@") {
		errs = append(errs, errors.New("BUYGO_SMTP_HOST must be a host name, without scheme or port"))
	}
	if _, err := smtpmail.New(*cfg); err != nil {
		errs = append(errs, errors.New("BUYGO_MAIL_FROM is not a mail address such as BuyGo <no-reply@example.com>"))
	}
	if len(errs) > 0 {
		return nil, limit, errors.Join(errs...)
	}
	return cfg, limit, nil
}
