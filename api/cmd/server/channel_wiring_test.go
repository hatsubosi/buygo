package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/cmd/internal/settings"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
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
