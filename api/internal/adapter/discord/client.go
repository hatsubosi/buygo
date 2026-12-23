// Package discord posts messages to Discord channel webhooks (NT-27). A
// webhook address holds the secret that lets anyone write to the channel, so
// nothing this package returns or logs contains it.
package discord

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/notify"
)

const (
	origin       = "https://discord.com"
	timeout      = 10 * time.Second
	maxReply     = 64 << 10
	longestAsked = 24 * time.Hour // a longer Retry-After is read as this
)

// Client posts to webhooks.
type Client struct {
	base string
	// HTTP follows no redirect; tests replace its transport.
	HTTP *http.Client
}

// New returns a client. base replaces https://discord.com in the address
// posted to, for a stand-in receiver; "" is Discord itself.
func New(base string) *Client {
	if base == "" {
		base = origin
	}
	return &Client{base: base, HTTP: &http.Client{
		Timeout:       timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Post writes content to the channel of webhook. It mentions nobody. A
// failure is a *notify.PostError.
func (c *Client) Post(ctx context.Context, webhook, content string) error {
	canonical, ok := notify.ParseWebhook(webhook)
	if !ok {
		return &notify.PostError{Failure: notify.PostRefused, Cause: "the stored address is not a webhook"}
	}
	path := strings.TrimPrefix(canonical, origin)
	body, err := json.Marshal(map[string]any{"content": content, "allowed_mentions": map[string]any{"parse": []string{}}})
	if err != nil {
		return unavailable(path, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, bytes.NewReader(body))
	if err != nil {
		return unavailable(path, err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return unavailable(path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	// Read and dropped, so that the connection can be used again.
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, maxReply))

	e := &notify.PostError{Status: resp.StatusCode, Cause: "status " + strconv.Itoa(resp.StatusCode)}
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return nil
	case resp.StatusCode == http.StatusTooManyRequests:
		e.Failure = notify.PostLater
		e.RetryAfter = retryAfter(resp.Header.Get("Retry-After"))
	// A 403 may be the whole server's address that is blocked, not this one
	// webhook: it does not say the address stopped working.
	case resp.StatusCode == http.StatusForbidden || resp.StatusCode >= 500:
		e.Failure = notify.PostUnavailable
	default:
		e.Failure = notify.PostRefused
	}
	return e
}

// retryAfter reads a number of seconds; 0 for anything else.
func retryAfter(value string) time.Duration {
	seconds, err := strconv.ParseFloat(value, 64)
	if err != nil || !(seconds > 0) {
		return 0
	}
	if seconds >= longestAsked.Seconds() {
		return longestAsked
	}
	return time.Duration(seconds * float64(time.Second))
}

// unavailable keeps the cause of a transport error without the address: a
// *url.Error quotes it whole, and another error might.
func unavailable(path string, err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	cause := err.Error()
	if i := strings.LastIndexByte(path, '/'); strings.Contains(cause, path[i+1:]) || strings.Contains(cause, "/api/webhooks/") {
		cause = "the request failed"
	}
	return &notify.PostError{Failure: notify.PostUnavailable, Cause: cause}
}
