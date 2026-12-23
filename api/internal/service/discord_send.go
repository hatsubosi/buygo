package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
)

// Poster writes to one channel. A failure is a *notify.PostError.
type Poster interface {
	Post(ctx context.Context, webhook, content string) error
}

// The channel loop's waits (NT-27).
const (
	postWaitLeast = 5 * time.Minute
	postWaitMost  = time.Hour
)

// ChannelService is the loop that posts the channel messages of the outbox
// (A-20, NT-27). It has its own rounds, so that neither it nor the mail loop
// holds the other up.
type ChannelService struct {
	store  notify.ChannelStore
	poster Poster
	now    func() time.Time
	origin *url.URL
}

// NewChannelService creates the loop; origin is the site's public origin.
func NewChannelService(store notify.ChannelStore, poster Poster, now func() time.Time, origin string) (*ChannelService, error) {
	u, err := url.Parse(strings.TrimSuffix(origin, "/"))
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("channels: site origin %q is not an address", origin)
	}
	return &ChannelService{store: store, poster: poster, now: now, origin: u}, nil
}

// SendDue posts the messages that are due, one at a time, until there is
// none, the round's time is up, or three in a row were turned away for now:
// asked to wait, forbidden or unavailable. Any other reply starts the count
// over. It returns how many it posted.
func (s *ChannelService) SendDue(ctx context.Context) (int, error) {
	start := s.now()
	expired, err := s.store.Expire(ctx, start.Add(-mailExpiry), start.Add(-mailLease), start)
	if err != nil {
		return 0, err
	}
	if expired > 0 {
		slog.Warn("Gave up on notifications older than 3 days", "count", expired)
	}
	sent, turnedAway := 0, 0
	for ctx.Err() == nil && s.now().Sub(start) < mailRound && turnedAway < maxInARow {
		now := s.now()
		rows, err := s.store.ClaimPost(ctx, now, now.Add(-mailLease))
		if err != nil || len(rows) == 0 {
			return sent, err
		}
		failure, err := s.post(ctx, rows[0])
		if err != nil {
			return sent, err
		}
		switch failure {
		case notify.PostLater, notify.PostUnavailable:
			turnedAway++
		case posted:
			sent++
			turnedAway = 0
		case notify.PostRefused: // it did answer this one on its merits
			turnedAway = 0
		}
	}
	return sent, nil
}

// What post reports beside the failures.
const (
	posted  notify.PostFailure = -1
	skipped notify.PostFailure = 0
)

// post sends one claimed message and writes what came of it.
func (s *ChannelService) post(ctx context.Context, row notify.Row) (notify.PostFailure, error) {
	ids := []string{row.ID}
	finish := func(outcome notify.Outcome) error {
		return write(ctx, func(ctx context.Context) error {
			return s.store.Finish(ctx, ids, row.ClaimedAt, outcome, s.now())
		})
	}
	ch, err := s.store.Channel(ctx, row.ContextID)
	if err != nil {
		return skipped, err
	}
	content := ""
	if ch != nil && ch.Webhook != "" && !ch.Failed {
		content = s.words(row, ch)
	}
	if content == "" {
		return skipped, finish(notify.OutcomeSkipped)
	}

	err = s.poster.Post(ctx, ch.Webhook, content)
	if err == nil {
		return posted, finish(notify.OutcomeSent)
	}
	if ctx.Err() != nil { // stopping: not the message's fault
		return skipped, write(ctx, func(ctx context.Context) error { return s.store.Release(ctx, ids, row.ClaimedAt) })
	}
	var pe *notify.PostError
	if !errors.As(err, &pe) {
		pe = &notify.PostError{Failure: notify.PostUnavailable, Cause: "unknown"}
	}
	slog.Warn("A channel message was not posted", "id", row.ContextID, "kind", row.Kind, "status", pe.Status)
	wait := s.now().Add(min(max(pe.RetryAfter, postWaitLeast), postWaitMost))
	switch pe.Failure {
	case notify.PostLater:
		return pe.Failure, write(ctx, func(ctx context.Context) error { return s.store.Defer(ctx, ids, row.ClaimedAt, wait) })
	case notify.PostUnavailable:
		return pe.Failure, write(ctx, func(ctx context.Context) error { return s.store.Postpone(ctx, ids, row.ClaimedAt, wait) })
	}
	// Any other reply: the address does not work. It is marked first, so that
	// a crash in between leaves the message to be tried once more.
	if err := write(ctx, func(ctx context.Context) error {
		return s.store.MarkWebhookFailed(ctx, row.ContextID, ch.Webhook, s.now())
	}); err != nil {
		return pe.Failure, err
	}
	return pe.Failure, finish(notify.OutcomeGaveUp)
}

// words is the message, "" when what it would say is not so any more: one
// fixed sentence, the name and the page's address. No person's name and no
// amount (NT-27).
func (s *ChannelService) words(row notify.Row, ch *notify.Channel) string {
	state := lifecycle.Effective(ch.Status, ch.Deadline, s.now())
	var groupBuy, event string
	holds := false
	switch row.Kind {
	case notify.KindDiscordOpened:
		holds, groupBuy, event = state == lifecycle.Open, "開放下單了：", "活動開放報名了："
	case notify.KindDiscordDeadlineSoon:
		// Only for the deadline the scan saw: one moved or removed since is
		// not about to pass, and a new one gets a message of its own.
		marked := ch.Deadline != nil && ch.RemindedFor != nil && ch.Deadline.Equal(*ch.RemindedFor)
		holds, groupBuy, event = state == lifecycle.Open && marked, "快截止了：", "活動報名快截止了："
	case notify.KindDiscordClosed:
		holds, groupBuy, event = state == lifecycle.Closed, "團購已截止：", "活動報名已截止："
	case notify.KindDiscordArrived:
		holds, groupBuy = state != lifecycle.Draft && !ch.IsEvent, "有商品到國內了："
	}
	if !holds {
		return ""
	}
	sentence, path := groupBuy, "g"
	if ch.IsEvent {
		sentence, path = event, "e"
	}
	return sentence + plainText(ch.Title) + "\n" + s.origin.JoinPath(path, row.ContextID).String()
}

// plainText keeps a name from being read as Discord's markup: it goes on one
// line as in a letter, with every character that starts some of it escaped.
func plainText(name string) string {
	var b strings.Builder
	for _, r := range oneLine(name) {
		if strings.ContainsRune("\\*_~`|>#-[]()<", r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}
