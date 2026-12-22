package settings

import (
	"strings"
	"testing"
)

// A-13: BUYGO_SITE_ORIGIN unset → http://localhost:<port> in development,
// refuse to start otherwise; a set value must be a bare origin.
func TestSiteOriginFromEnv(t *testing.T) {
	ok := []struct{ appEnv, port, value, want string }{
		{"development", "8080", "", "http://localhost:8080"},
		{"development", "9000", "", "http://localhost:9000"},
		{"development", "8080", "http://localhost:4200", "http://localhost:4200"},
		{"production", "8080", "https://buygo.example", "https://buygo.example"},
		{"", "8080", "https://buygo.example:8443", "https://buygo.example:8443"},
	}
	for _, c := range ok {
		got, err := siteOriginFromEnv(c.appEnv, c.port, c.value)
		if err != nil || got != c.want {
			t.Errorf("siteOriginFromEnv(%q, %q, %q) = %q, %v; want %q", c.appEnv, c.port, c.value, got, err, c.want)
		}
	}

	bad := []struct{ appEnv, value string }{
		{"", ""},
		{"production", ""},
		{"production", "https://buygo.example/"},
		{"production", "https://buygo.example/app"},
		{"production", "buygo.example"},
		{"production", "ftp://buygo.example"},
		{"production", "https://buygo.example?x=1"},
		{"production", "https://user@buygo.example"},
		{"development", "localhost:4200"},
	}
	for _, c := range bad {
		if got, err := siteOriginFromEnv(c.appEnv, "8080", c.value); err == nil {
			t.Errorf("siteOriginFromEnv(%q, %q) = %q, want an error", c.appEnv, c.value, got)
		}
	}
}

func TestDefaultTimeZoneFromEnv(t *testing.T) {
	for value, want := range map[string]string{
		"": "Asia/Taipei", "Asia/Taipei": "Asia/Taipei", "America/New_York": "America/New_York", "UTC": "UTC",
	} {
		if got, err := defaultTimeZoneFromEnv(value); err != nil || got != want {
			t.Errorf("defaultTimeZoneFromEnv(%q) = %q, %v; want %q", value, got, err, want)
		}
	}
	for _, value := range []string{"Local", "Mars/Base", " Asia/Tokyo", "taipei time"} {
		if got, err := defaultTimeZoneFromEnv(value); err == nil {
			t.Errorf("defaultTimeZoneFromEnv(%q) = %q, want an error", value, got)
		}
	}
}

func TestContactURLFromEnv(t *testing.T) {
	const form = "https://forms.example/d/abc?usp=x#top"
	for _, appEnv := range []string{"development", "production", ""} {
		if got, err := contactURLFromEnv(appEnv, form); err != nil || got != form {
			t.Errorf("contactURLFromEnv(%q, form) = %q, %v", appEnv, got, err)
		}
		for _, value := range []string{"http://forms.example/a", "javascript:alert(1)", "mailto:a@b.example", "forms.example/a", "https://", "https://user@forms.example/"} {
			if got, err := contactURLFromEnv(appEnv, value); err == nil {
				t.Errorf("contactURLFromEnv(%q, %q) = %q, want an error", appEnv, value, got)
			}
		}
	}
	if got, err := contactURLFromEnv("development", ""); err != nil || got != "" {
		t.Errorf("unset in development = %q, %v; want empty", got, err)
	}
	for _, appEnv := range []string{"production", ""} {
		if _, err := contactURLFromEnv(appEnv, ""); err == nil {
			t.Errorf("unset with APP_ENV=%q must be an error", appEnv)
		}
	}
}

func TestDevLoginFromEnv(t *testing.T) {
	for _, c := range []struct {
		appEnv, value string
		want          bool
		wantErr       bool
	}{
		{"development", "true", true, false},
		{"development", "", false, false},
		{"development", "false", false, false},
		{"production", "", false, false},
		{"", "", false, false},
		{"production", "true", false, true},
		{"", "true", false, true},
		{"staging", "true", false, true},
	} {
		got, err := DevLoginFromEnv(c.appEnv, c.value)
		if got != c.want || (err != nil) != c.wantErr {
			t.Errorf("DevLoginFromEnv(%q, %q) = %v, %v; want %v, error %v", c.appEnv, c.value, got, err, c.want, c.wantErr)
		}
	}
}

// A-13: BUYGO_COOKIE_KEY must be at least 32 bytes of base64 outside
// development; in development a missing key gets a random one per start.
func TestCookieKeyFromEnv(t *testing.T) {
	good := strings.Repeat("A", 43)
	for _, env := range []string{"", "production", "development"} {
		key, err := cookieKeyFromEnv(env, good)
		if err != nil || len(key) != 32 {
			t.Errorf("cookieKeyFromEnv(%q, good) = %d bytes, %v", env, len(key), err)
		}
	}
	for _, env := range []string{"", "production"} {
		for _, bad := range []string{"", strings.Repeat("A", 40), "not base64!"} {
			if _, err := cookieKeyFromEnv(env, bad); err == nil {
				t.Errorf("cookieKeyFromEnv(%q, %q): want an error (refuse to start)", env, bad)
			}
		}
	}
	k1, err1 := cookieKeyFromEnv("development", "")
	k2, err2 := cookieKeyFromEnv("development", "")
	if err1 != nil || err2 != nil || len(k1) != 32 || string(k1) == string(k2) {
		t.Errorf("development without a key: want a fresh random 32-byte key, got %d bytes (%v, %v)", len(k1), err1, err2)
	}
	if _, err := cookieKeyFromEnv("development", "short"); err == nil {
		t.Error("a key that is set but invalid is refused in development too")
	}
}

// A-13: a provider is enabled by its client ID; an ID without its secret
// refuses to start.
func TestProvidersFromEnv(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

	got, order, err := providersFromEnv(env(map[string]string{
		"BUYGO_GOOGLE_CLIENT_ID": "g-id", "BUYGO_GOOGLE_CLIENT_SECRET": "g-secret",
		"BUYGO_DISCORD_CLIENT_ID": "d-id", "BUYGO_DISCORD_CLIENT_SECRET": "d-secret",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got["discord"] == nil || got["google"] == nil || got["line"] != nil {
		t.Errorf("enabled providers = %v", got)
	}
	if strings.Join(order, ",") != "discord,google" {
		t.Errorf("order = %v, want discord,google", order)
	}

	got, order, err = providersFromEnv(env(nil))
	if err != nil || len(got) != 0 || len(order) != 0 {
		t.Errorf("no settings: %v %v %v", got, order, err)
	}

	for _, p := range []string{"DISCORD", "LINE", "GOOGLE"} {
		if _, _, err := providersFromEnv(env(map[string]string{"BUYGO_" + p + "_CLIENT_ID": "id"})); err == nil {
			t.Errorf("%s: an ID without a secret must refuse to start", p)
		}
	}
}

func TestImageStorageFromEnv(t *testing.T) {
	full := map[string]string{
		"BUYGO_S3_ENDPOINT":           "https://acct.r2.cloudflarestorage.com",
		"BUYGO_S3_BUCKET":             "images",
		"BUYGO_S3_ACCESS_KEY_ID":      "id",
		"BUYGO_S3_SECRET_ACCESS_KEY":  "secret",
		"BUYGO_IMAGE_PUBLIC_BASE_URL": "https://img.example.com/",
	}
	env := func(m map[string]string, drop string, set map[string]string) func(string) string {
		return func(k string) string {
			if k == drop {
				return ""
			}
			if v, ok := set[k]; ok {
				return v
			}
			return m[k]
		}
	}

	cfg, base, on, err := imageStorageFromEnv("production", env(full, "", nil))
	if err != nil || !on {
		t.Fatalf("all set: on=%v err=%v", on, err)
	}
	if cfg.Endpoint != full["BUYGO_S3_ENDPOINT"] || cfg.Bucket != "images" || cfg.AccessKeyID != "id" || cfg.SecretAccessKey != "secret" || cfg.Region != "" {
		t.Fatalf("cfg = %+v", cfg)
	}
	if base != "https://img.example.com" {
		t.Fatalf("base = %q, want the trailing slash trimmed", base)
	}
	cfg, _, _, _ = imageStorageFromEnv("production", env(full, "", map[string]string{"BUYGO_S3_REGION": "us-east-1"}))
	if cfg.Region != "us-east-1" {
		t.Fatalf("region = %q", cfg.Region)
	}

	for _, name := range imageSettings {
		if _, _, _, err := imageStorageFromEnv("production", env(full, name, nil)); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("production without %s: err = %v, want it named", name, err)
		}
		if _, _, _, err := imageStorageFromEnv("", env(full, name, nil)); err == nil {
			t.Errorf("unset APP_ENV counts as production: without %s no error", name)
		}
		// A half-filled set is a fault in development too: uploads must not
		// switch off silently.
		_, base, on, err := imageStorageFromEnv("development", env(full, name, nil))
		if err == nil || !strings.Contains(err.Error(), name) || on || base != "" {
			t.Errorf("development without %s: on=%v base=%q err=%v, want a fault naming it", name, on, base, err)
		}
	}

	// All five empty in development: uploads off, no fault.
	none := func(string) string { return "" }
	if _, base, on, err := imageStorageFromEnv("development", none); err != nil || on || base != "" {
		t.Errorf("development with nothing set: on=%v base=%q err=%v, want uploads off", on, base, err)
	}

	// The fault lists exactly the missing names, and no value.
	part := map[string]string{"BUYGO_S3_ENDPOINT": "https://s3.example", "BUYGO_S3_ACCESS_KEY_ID": "id-visible-value"}
	_, _, _, err = imageStorageFromEnv("development", func(k string) string { return part[k] })
	if err == nil {
		t.Fatal("development with two of five set: no error")
	}
	for _, name := range imageSettings {
		_, isSet := part[name]
		if got := strings.Contains(err.Error(), name); got == isSet {
			t.Errorf("fault %q: mentions %s = %v, want %v", err, name, got, !isSet)
		}
	}
	if strings.Contains(err.Error(), "id-visible-value") || strings.Contains(err.Error(), "s3.example") {
		t.Errorf("fault prints a value: %v", err)
	}

	if _, _, _, err := imageStorageFromEnv("production", env(full, "", map[string]string{"BUYGO_IMAGE_PUBLIC_BASE_URL": "http://img.example.com"})); err == nil {
		t.Error("production with an http image base: no error")
	}
	if _, _, on, err := imageStorageFromEnv("development", env(full, "", map[string]string{"BUYGO_IMAGE_PUBLIC_BASE_URL": "http://storage.localhost:8333/b"})); err != nil || !on {
		t.Errorf("development with an http image base: on=%v err=%v", on, err)
	}

	for _, bad := range []map[string]string{
		{"BUYGO_S3_ENDPOINT": "acct.r2.cloudflarestorage.com"},
		{"BUYGO_S3_ENDPOINT": "ftp://x"},
		{"BUYGO_IMAGE_PUBLIC_BASE_URL": "/images"},
		{"BUYGO_IMAGE_PUBLIC_BASE_URL": "https://img.example.com/?a=1"},
	} {
		if _, _, _, err := imageStorageFromEnv("development", env(full, "", bad)); err == nil {
			t.Errorf("%v: no error", bad)
		}
	}
}

func TestEnvOrDefault(t *testing.T) {
	get := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if got := envOrDefault(get(nil), "K", "fallback"); got != "fallback" {
		t.Fatalf("unset = %q, want the fallback", got)
	}
	if got := envOrDefault(get(map[string]string{"K": ""}), "K", "fallback"); got != "fallback" {
		t.Fatalf("empty = %q, want the fallback", got)
	}
	if got := envOrDefault(get(map[string]string{"K": "configured"}), "K", "fallback"); got != "configured" {
		t.Fatalf("set = %q, want the value", got)
	}
}

// A-13: APP_ENV unset counts as production; only "development" is development.
func TestIsDevelopment(t *testing.T) {
	for env, want := range map[string]bool{
		"":            false,
		"production":  false,
		"staging":     false,
		"development": true,
	} {
		if got := IsDevelopment(env); got != want {
			t.Errorf("IsDevelopment(%q) = %v, want %v", env, got, want)
		}
	}
}

// A-13: RATE_LIMIT_RPS and RATE_LIMIT_BURST: unset is 100 and 200; a value
// that is set must be a number above zero, or the server must not start.
func TestRateLimitFromEnv(t *testing.T) {
	for _, c := range []struct {
		rps, burst string
		wantRPS    float64
		wantBurst  int
	}{
		{"", "", 100, 200},
		{"5", "", 5, 200},
		{"0.5", "10", 0.5, 10},
		{"", "1", 100, 1},
	} {
		rps, burst, err := rateLimitFromEnv(c.rps, c.burst)
		if err != nil || rps != c.wantRPS || burst != c.wantBurst {
			t.Errorf("rateLimitFromEnv(%q, %q) = %v, %v, %v; want %v, %v", c.rps, c.burst, rps, burst, err, c.wantRPS, c.wantBurst)
		}
	}
	for _, c := range []struct{ rps, burst, named string }{
		{"fast", "", "RATE_LIMIT_RPS"},
		{"0", "", "RATE_LIMIT_RPS"},
		{"-1", "", "RATE_LIMIT_RPS"},
		{"NaN", "", "RATE_LIMIT_RPS"},
		{"Inf", "", "RATE_LIMIT_RPS"},
		{" 5", "", "RATE_LIMIT_RPS"},
		{"", "lots", "RATE_LIMIT_BURST"},
		{"", "0", "RATE_LIMIT_BURST"},
		{"", "-3", "RATE_LIMIT_BURST"},
		{"", "2.5", "RATE_LIMIT_BURST"},
	} {
		if _, _, err := rateLimitFromEnv(c.rps, c.burst); err == nil || !strings.Contains(err.Error(), c.named) {
			t.Errorf("rateLimitFromEnv(%q, %q): err = %v, want one naming %s", c.rps, c.burst, err, c.named)
		}
	}
	_, _, err := rateLimitFromEnv("x", "y")
	if err == nil || !strings.Contains(err.Error(), "RATE_LIMIT_RPS") || !strings.Contains(err.Error(), "RATE_LIMIT_BURST") {
		t.Errorf("both bad: err = %v, want both named", err)
	}
}

func TestPortFromEnv(t *testing.T) {
	for _, ok := range []string{"", "8080", "1", "65535"} {
		if _, err := portFromEnv(ok); err != nil {
			t.Errorf("portFromEnv(%q): %v", ok, err)
		}
	}
	if got, _ := portFromEnv(""); got != "8080" {
		t.Errorf("unset port = %q, want 8080", got)
	}
	for _, bad := range []string{"0", "65536", "-1", "http", "80 80", ":8080", "8080/tcp"} {
		if _, err := portFromEnv(bad); err == nil || !strings.Contains(err.Error(), "PORT") {
			t.Errorf("portFromEnv(%q): err = %v, want one naming PORT", bad, err)
		}
	}
}

// A-13: a login provider needs its client ID and its secret together. A
// secret without its ID is as much a mistake as an ID without its secret.
func TestProvidersFromEnv_SecretWithoutID(t *testing.T) {
	for _, p := range []string{"DISCORD", "LINE", "GOOGLE"} {
		env := map[string]string{"BUYGO_" + p + "_CLIENT_SECRET": "s"}
		_, _, err := providersFromEnv(func(k string) string { return env[k] })
		if err == nil || !strings.Contains(err.Error(), "BUYGO_"+p+"_CLIENT_ID") {
			t.Errorf("%s: a secret without an ID must refuse to start, naming the ID; err = %v", p, err)
		}
	}
	// Two providers wrong at once: both are reported.
	env := map[string]string{"BUYGO_LINE_CLIENT_ID": "id", "BUYGO_GOOGLE_CLIENT_SECRET": "s"}
	_, _, err := providersFromEnv(func(k string) string { return env[k] })
	if got := flatten(err); len(got) != 2 {
		t.Errorf("two faults gave %d errors: %v", len(got), err)
	}
}

// goodProduction is a complete, valid production environment.
func goodProduction() map[string]string {
	return map[string]string{
		"APP_ENV":                     "production",
		"BUYGO_SITE_ORIGIN":           "https://buygo.example",
		"BUYGO_CONTACT_URL":           "https://forms.example/contact",
		"BUYGO_COOKIE_KEY":            strings.Repeat("A", 43),
		"BUYGO_DISCORD_CLIENT_ID":     "d-id",
		"BUYGO_DISCORD_CLIENT_SECRET": "d-secret",
		"BUYGO_S3_ENDPOINT":           "https://acct.r2.cloudflarestorage.com",
		"BUYGO_S3_BUCKET":             "images",
		"BUYGO_S3_ACCESS_KEY_ID":      "key-id",
		"BUYGO_S3_SECRET_ACCESS_KEY":  "key-secret",
		"BUYGO_IMAGE_PUBLIC_BASE_URL": "https://img.buygo.example",
		"DB_USER":                     "buygo",
		"DB_NAME":                     "buygo",
		"DB_PASSWORD":                 "db-secret",
		"BUYGO_TRUSTED_PROXY":         "true",
	}
}

func getter(m map[string]string, set map[string]string) func(string) string {
	return func(k string) string {
		if v, ok := set[k]; ok {
			return v
		}
		return m[k]
	}
}

func TestLoad_GoodProduction(t *testing.T) {
	s, errs := Load(getter(goodProduction(), nil))
	if len(errs) != 0 {
		t.Fatalf("errors: %v", errs)
	}
	if s.SiteOrigin != "https://buygo.example" || s.Port != "8080" || s.DefaultTimeZone != "Asia/Taipei" ||
		!s.UploadsOn || s.DB.Host != "localhost" || s.DB.Password != "db-secret" || s.DB.MaxOpenConns != 20 ||
		s.RateRPS != 100 || s.RateBurst != 200 || !s.TrustedProxy || len(s.ProviderOrder) != 1 || len(s.CookieKey) != 32 || s.DevLogin {
		t.Errorf("settings = %+v", s)
	}
	want := []string{
		"environment: production",
		"site origin: https://buygo.example",
		"login providers: discord",
		"image storage: on, in R2 or another service",
		"database pool: 20 connections",
		"trusted proxy: on",
	}
	got := strings.Join(s.Summary(), "\n")
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("summary lacks %q:\n%s", w, got)
		}
	}
}

func TestLoad_OwnStorageAndNoProviders(t *testing.T) {
	env := goodProduction()
	delete(env, "BUYGO_DISCORD_CLIENT_ID")
	delete(env, "BUYGO_DISCORD_CLIENT_SECRET")
	s, errs := Load(getter(env, map[string]string{"BUYGO_S3_ENDPOINT": "http://storage:8333", "BUYGO_IMAGE_PUBLIC_BASE_URL": "https://buygo.example/images"}))
	if len(errs) != 0 {
		t.Fatalf("errors: %v", errs)
	}
	got := strings.Join(s.Summary(), "\n")
	for _, w := range []string{"login providers: none", "image storage: on, kept on this host"} {
		if !strings.Contains(got, w) {
			t.Errorf("summary lacks %q:\n%s", w, got)
		}
	}
}

func TestLoad_Development(t *testing.T) {
	s, errs := Load(getter(map[string]string{"APP_ENV": "development", "BUYGO_DEV_LOGIN": "true"}, nil))
	if len(errs) != 0 {
		t.Fatalf("errors: %v", errs)
	}
	if !s.DevLogin || s.UploadsOn || s.SiteOrigin != "http://localhost:8080" || s.DB.Password != "password" {
		t.Errorf("settings = %+v", s)
	}
	if got := strings.Join(s.Summary(), "\n"); !strings.Contains(got, "image storage: off") {
		t.Errorf("summary: %s", got)
	}
}

// Each single fault in an otherwise good production set gives its message,
// and nothing else.
func TestLoad_SingleFaults(t *testing.T) {
	for _, c := range []struct {
		name string
		set  map[string]string
		want string
	}{
		{"origin without https scheme", map[string]string{"BUYGO_SITE_ORIGIN": "buygo.example"}, "BUYGO_SITE_ORIGIN"},
		{"origin with a slash", map[string]string{"BUYGO_SITE_ORIGIN": "https://buygo.example/"}, "BUYGO_SITE_ORIGIN"},
		{"origin missing", map[string]string{"BUYGO_SITE_ORIGIN": ""}, "BUYGO_SITE_ORIGIN"},
		{"time zone", map[string]string{"BUYGO_DEFAULT_TIME_ZONE": "Mars/Base"}, "BUYGO_DEFAULT_TIME_ZONE"},
		{"contact over http", map[string]string{"BUYGO_CONTACT_URL": "http://forms.example"}, "BUYGO_CONTACT_URL"},
		{"contact missing", map[string]string{"BUYGO_CONTACT_URL": ""}, "BUYGO_CONTACT_URL"},
		{"dev login in production", map[string]string{"BUYGO_DEV_LOGIN": "true"}, "BUYGO_DEV_LOGIN"},
		{"cookie key too short", map[string]string{"BUYGO_COOKIE_KEY": "AAAA"}, "BUYGO_COOKIE_KEY"},
		{"cookie key missing", map[string]string{"BUYGO_COOKIE_KEY": ""}, "BUYGO_COOKIE_KEY"},
		{"cookie key not base64", map[string]string{"BUYGO_COOKIE_KEY": "not base64!"}, "BUYGO_COOKIE_KEY"},
		{"provider id without secret", map[string]string{"BUYGO_DISCORD_CLIENT_SECRET": ""}, "BUYGO_DISCORD_CLIENT_SECRET"},
		{"provider secret without id", map[string]string{"BUYGO_DISCORD_CLIENT_ID": ""}, "BUYGO_DISCORD_CLIENT_ID"},
		{"s3 bucket missing", map[string]string{"BUYGO_S3_BUCKET": ""}, "BUYGO_S3_BUCKET"},
		{"s3 endpoint not a url", map[string]string{"BUYGO_S3_ENDPOINT": "acct.r2"}, "BUYGO_S3_ENDPOINT"},
		{"image base over http", map[string]string{"BUYGO_IMAGE_PUBLIC_BASE_URL": "http://img.buygo.example"}, "BUYGO_IMAGE_PUBLIC_BASE_URL"},
		{"database password missing", map[string]string{"DB_PASSWORD": ""}, "DB_PASSWORD"},
		{"db log level", map[string]string{"BUYGO_DB_LOG_LEVEL": "loud"}, "BUYGO_DB_LOG_LEVEL"},
		{"pool not a number", map[string]string{"DB_MAX_OPEN_CONNS": "abc"}, "DB_MAX_OPEN_CONNS"},
		{"pool too large", map[string]string{"DB_MAX_OPEN_CONNS": "101"}, "DB_MAX_OPEN_CONNS"},
		{"rate limit not a number", map[string]string{"RATE_LIMIT_RPS": "fast"}, "RATE_LIMIT_RPS"},
		{"rate limit burst zero", map[string]string{"RATE_LIMIT_BURST": "0"}, "RATE_LIMIT_BURST"},
		{"port", map[string]string{"PORT": "eighty"}, "PORT"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, errs := Load(getter(goodProduction(), c.set))
			if len(errs) != 1 || !strings.Contains(errs[0].Error(), c.want) {
				t.Fatalf("errors = %v; want exactly one naming %s", errs, c.want)
			}
		})
	}
}

// Several faults at once give all their messages, so that one run of the
// check finds everything.
func TestLoad_SeveralFaults(t *testing.T) {
	_, errs := Load(getter(goodProduction(), map[string]string{
		"BUYGO_SITE_ORIGIN":           "buygo.example",
		"BUYGO_COOKIE_KEY":            "AAAA",
		"DB_MAX_OPEN_CONNS":           "abc",
		"BUYGO_DISCORD_CLIENT_SECRET": "",
		"BUYGO_LINE_CLIENT_SECRET":    "only-secret",
		"RATE_LIMIT_RPS":              "fast",
		"BUYGO_S3_BUCKET":             "",
		"DB_PASSWORD":                 "",
	}))
	all := ""
	for _, e := range errs {
		all += e.Error() + "\n"
	}
	for _, name := range []string{"BUYGO_SITE_ORIGIN", "BUYGO_COOKIE_KEY", "DB_MAX_OPEN_CONNS", "BUYGO_DISCORD_CLIENT_SECRET",
		"BUYGO_LINE_CLIENT_ID", "RATE_LIMIT_RPS", "BUYGO_S3_BUCKET", "DB_PASSWORD"} {
		if !strings.Contains(all, name) {
			t.Errorf("no message names %s:\n%s", name, all)
		}
	}
	if len(errs) != 8 {
		t.Errorf("got %d errors, want 8:\n%s", len(errs), all)
	}
}

// A message names the setting and never a secret's value, not even a part of
// it: the check's output goes to a terminal and, through the deployment key, to
// a GitHub job's log.
func TestLoad_NeverPrintsSecrets(t *testing.T) {
	secretVars := []string{
		"BUYGO_COOKIE_KEY", "DB_PASSWORD",
		"BUYGO_DISCORD_CLIENT_SECRET", "BUYGO_LINE_CLIENT_SECRET", "BUYGO_GOOGLE_CLIENT_SECRET",
		"BUYGO_S3_ACCESS_KEY_ID", "BUYGO_S3_SECRET_ACCESS_KEY",
		"BUYGO_DISCORD_CLIENT_ID", "BUYGO_LINE_CLIENT_ID", "BUYGO_GOOGLE_CLIENT_ID",
	}
	fake := func(name string) string { return "FAKE-" + strings.ReplaceAll(name, "_", "-") + "-VALUE" }
	collect := func(s *Settings, errs []error) string {
		var b strings.Builder
		for _, e := range errs {
			b.WriteString(e.Error() + "\n")
		}
		if s != nil {
			b.WriteString(strings.Join(s.Summary(), "\n"))
		}
		return b.String()
	}
	check := func(label, out string) {
		for _, name := range secretVars {
			for _, part := range []string{fake(name), fake(name)[:12]} {
				if strings.Contains(out, part) {
					t.Errorf("%s: output contains %q (from %s):\n%s", label, part, name, out)
				}
			}
		}
	}

	// A good set whose secrets are all fakes: the summary shows none.
	good := goodProduction()
	for _, name := range secretVars {
		good[name] = fake(name)
	}
	good["BUYGO_COOKIE_KEY"] = strings.Repeat("A", 43)
	good["BUYGO_LINE_CLIENT_ID"], good["BUYGO_LINE_CLIENT_SECRET"] = fake("BUYGO_LINE_CLIENT_ID"), fake("BUYGO_LINE_CLIENT_SECRET")
	s, errs := Load(getter(good, nil))
	if len(errs) != 0 {
		t.Fatalf("errors: %v", errs)
	}
	check("good set", collect(s, errs))

	// Every secret in a place that gives an error.
	bad := map[string]string{"APP_ENV": "production"}
	for _, name := range secretVars {
		bad[name] = fake(name)
	}
	bad["BUYGO_S3_ENDPOINT"] = "not a url"
	bad["BUYGO_IMAGE_PUBLIC_BASE_URL"] = "http://img.example"
	bad["BUYGO_S3_BUCKET"] = "images"
	bad["DB_MAX_OPEN_CONNS"] = "abc"
	// The two settings that hold an address: a password inside it is not echoed.
	bad["BUYGO_SITE_ORIGIN"] = "https://user:" + fake("ORIGIN") + "@buygo.example"
	bad["BUYGO_CONTACT_URL"] = "http://user:" + fake("CONTACT") + "@forms.example"
	secretVars = append(secretVars, "ORIGIN", "CONTACT")
	for _, c := range []struct{ drop, label string }{
		{"", "everything wrong"},
		{"BUYGO_DISCORD_CLIENT_ID", "secret without ID"},
		{"BUYGO_DISCORD_CLIENT_SECRET", "ID without secret"},
	} {
		env := map[string]string{}
		for k, v := range bad {
			env[k] = v
		}
		delete(env, c.drop)
		s, errs := Load(getter(env, nil))
		if len(errs) == 0 {
			t.Fatalf("%s: no errors", c.label)
		}
		check(c.label, collect(s, errs))
	}
}
