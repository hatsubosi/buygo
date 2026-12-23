package notify_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/hatsubosi/buygo/api/internal/domain/notify"
)

func TestRule_NT25_WebhookURL(t *testing.T) {
	token := strings.Repeat("aB3_-x", 8)
	id := "123456789012345678"
	want := "https://discord.com/api/webhooks/" + id + "/" + token
	for _, in := range []string{want, "https://discordapp.com/api/webhooks/" + id + "/" + token} {
		got, ok := notify.ParseWebhook(in)
		assert.True(t, ok, in)
		assert.Equal(t, want, got)
	}
	for _, in := range []string{
		"", " " + want, want + " ", want + "\n", want + "/", want + "?wait=true", want + "#x",
		"http://discord.com/api/webhooks/" + id + "/" + token,
		"https://DISCORD.com/api/webhooks/" + id + "/" + token,
		"https://discord.com.example.org/api/webhooks/" + id + "/" + token,
		"https://ptb.discord.com/api/webhooks/" + id + "/" + token,
		"https://discord.com:443/api/webhooks/" + id + "/" + token,
		"https://user@discord.com/api/webhooks/" + id + "/" + token,
		"https://discordXcom/api/webhooks/" + id + "/" + token,
		"https://discord.com/api/v10/webhooks/" + id + "/" + token,
		"https://discord.com/api/webhooks/" + id[:16] + "/" + token,
		"https://discord.com/api/webhooks/" + id + "123/" + token,
		"https://discord.com/api/webhooks/" + id + "/" + token[:39],
		"https://discord.com/api/webhooks/" + id + "/" + strings.Repeat("a", 101),
		"https://discord.com/api/webhooks/" + id + "/" + token + ".",
		"https://example.org/https://discord.com/api/webhooks/" + id + "/" + token,
	} {
		got, ok := notify.ParseWebhook(in)
		assert.False(t, ok, "%q", in)
		assert.Empty(t, got)
	}
	for _, n := range []int{40, 100} {
		_, ok := notify.ParseWebhook("https://discord.com/api/webhooks/" + strings.Repeat("1", 17) + "/" + strings.Repeat("a", n))
		assert.True(t, ok, n)
	}
}
