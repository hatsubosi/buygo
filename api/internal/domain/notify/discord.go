package notify

import (
	"regexp"
	"slices"
	"time"
)

// The channel messages (NT-26). Their rows have no recipient; ContextID and
// SubjectID are both the group buy or event.
const (
	KindDiscordOpened       Kind = "discord_opened"
	KindDiscordDeadlineSoon Kind = "discord_deadline_soon"
	KindDiscordClosed       Kind = "discord_closed"
	KindDiscordArrived      Kind = "discord_arrived"
)

// ChannelKinds are the kinds the channel loop sends.
var ChannelKinds = []Kind{KindDiscordOpened, KindDiscordDeadlineSoon, KindDiscordClosed, KindDiscordArrived}

// Channel reports whether a kind is a channel message.
func (k Kind) Channel() bool { return slices.Contains(ChannelKinds, k) }

// Post is a channel message about the group buy or event id. It waits like
// the other rows a manager's action records, but that it closed is said at
// once.
func Post(kind Kind, id string, now time.Time) Pending {
	p := Pending{Kind: kind, ContextID: id, SubjectID: id, CreatedAt: now, NotBefore: now.Add(Delay)}
	if kind == KindDiscordClosed {
		p.NotBefore = now
	}
	return p
}

// webhookPattern is a whole Discord webhook address: the webhook's ID and its
// secret token. Nothing may come before or after.
var webhookPattern = regexp.MustCompile(`^https://(?:discord|discordapp)\.com(/api/webhooks/[0-9]{17,20}/[A-Za-z0-9_-]{40,100})$`)

// ParseWebhook checks an address a channel is written to and returns it on
// discord.com, the only form that is stored or posted to (NT-25).
func ParseWebhook(s string) (string, bool) {
	m := webhookPattern.FindStringSubmatch(s)
	if m == nil {
		return "", false
	}
	return "https://discord.com" + m[1], true
}
