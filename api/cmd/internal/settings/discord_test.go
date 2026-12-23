package settings

import (
	"strings"
	"testing"
)

// TestRule_NT31_DiscordSwitch: the channel feature is on only when
// BUYGO_DISCORD_WEBHOOKS is true, and the summary says which.
func TestRule_NT31_DiscordSwitch(t *testing.T) {
	for value, on := range map[string]bool{"": false, "false": false, "1": false, "true": true} {
		s, errs := Load(getter(map[string]string{"APP_ENV": "development", "BUYGO_DISCORD_WEBHOOKS": value}, nil))
		if len(errs) != 0 {
			t.Fatalf("%q: %v", value, errs)
		}
		want := "discord channels: off"
		if on {
			want = "discord channels: on"
		}
		if got := strings.Join(s.Summary(), "\n"); s.Discord != on || !strings.Contains(got, want) {
			t.Errorf("%q: Discord = %v, summary: %s", value, s.Discord, got)
		}
	}
}

// TestRule_NT31_WebhookBaseOnlyInDevelopment: the stand-in for Discord may
// only be named in development; anywhere else the server does not start.
func TestRule_NT31_WebhookBaseOnlyInDevelopment(t *testing.T) {
	const base = "http://receiver.test:9000"
	s, errs := Load(getter(map[string]string{"APP_ENV": "development", "BUYGO_DISCORD_WEBHOOK_BASE": base}, nil))
	if len(errs) != 0 || s.DiscordBase != base {
		t.Fatalf("development: %q %v", s.DiscordBase, errs)
	}
	for _, env := range []string{"", "production", "staging", "Development"} {
		for _, on := range []string{"", "true"} {
			_, errs := Load(getter(map[string]string{"APP_ENV": env, "BUYGO_DISCORD_WEBHOOKS": on,
				"BUYGO_DISCORD_WEBHOOK_BASE": base}, nil))
			found := false
			for _, err := range errs {
				found = found || strings.Contains(err.Error(), "BUYGO_DISCORD_WEBHOOK_BASE is only allowed")
			}
			if !found {
				t.Errorf("APP_ENV=%q: %v", env, errs)
			}
		}
	}
	for _, bad := range []string{"receiver:9000", "ftp://receiver", "http://", "http://receiver/path", "http://a@receiver", "http://receiver?q=1"} {
		if _, errs := Load(getter(map[string]string{"APP_ENV": "development", "BUYGO_DISCORD_WEBHOOK_BASE": bad}, nil)); len(errs) != 1 {
			t.Errorf("%q: %v", bad, errs)
		}
	}
}
