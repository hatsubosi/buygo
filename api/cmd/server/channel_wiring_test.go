package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/cmd/internal/settings"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/adapter/smtpmail"
)

// NT-31: with the feature off there is no loop and no service records or
// shows a channel.
func TestRule_NT31_ChannelWiring(t *testing.T) {
	for name, on := range map[string]bool{"off": false, "on": true} {
		t.Run(name, func(t *testing.T) {
			cfg := &settings.Settings{SiteOrigin: "https://buygo.example", Discord: on}
			loop, gb, ev, err := channelWiring(cfg, postgres.NewNotificationRepository(nil))
			require.NoError(t, err)
			assert.Equal(t, on, loop != nil)
			assert.Equal(t, on, len(gb) == 1 && len(ev) == 1)
		})
	}
}

// NT-28: the scan runs while there is somebody to tell.
func TestRule_NT28_ScanWiring(t *testing.T) {
	for name, c := range map[string]struct {
		cfg  settings.Settings
		want bool
	}{
		"nothing on": {settings.Settings{}, false},
		"mail":       {settings.Settings{Mail: &smtpmail.Config{}}, true},
		"channels":   {settings.Settings{Discord: true}, true},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, c.want, deadlineWiring(&c.cfg, postgres.NewNotificationRepository(nil)) != nil)
		})
	}
}
