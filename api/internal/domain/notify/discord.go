package notify

import "regexp"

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
