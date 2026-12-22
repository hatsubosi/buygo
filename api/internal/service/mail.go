package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
)

// Mailer hands one letter to the mail server. A failure is a
// *notify.SendError.
type Mailer interface {
	Send(ctx context.Context, m notify.Message) error
}

// Times of the sending loop (A-20).
const (
	mailRound     = 50 * time.Second // a round claims no letter after this
	mailLease     = 5 * time.Minute  // an older claim is abandoned
	mailDeadline  = 60 * time.Second // one conversation with the server
	mailResult    = 5 * time.Second  // writing the result, also while stopping
	mailExpiry    = 3 * 24 * time.Hour
	messageTries  = 5
	minReserve    = 5 // letters kept for confirmations
	reservedShare = 10
)

// mailBackoff is how long a temporary refusal waits, by how often it
// happened before.
var mailBackoff = []time.Duration{5 * time.Minute, 15 * time.Minute, time.Hour, 3 * time.Hour}

// MailService is the sending loop of the outbox (A-20, NT-05 to NT-09).
type MailService struct {
	outbox notify.Outbox
	mailer Mailer
	now    func() time.Time
	origin *url.URL
	limit  int // letters in 24 hours; 0 is no limit
}

// NewMailService creates the loop. origin is the site's public origin, which
// the links in the letters start with.
func NewMailService(outbox notify.Outbox, mailer Mailer, now func() time.Time, origin string, dailyLimit int) (*MailService, error) {
	u, err := url.Parse(strings.TrimSuffix(origin, "/"))
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("mail: site origin %q is not an address", origin)
	}
	return &MailService{outbox: outbox, mailer: mailer, now: now, origin: u, limit: dailyLimit}, nil
}

// SendDue sends the letters that are due, one at a time, until there is none,
// the round's time is up, the daily limit is reached or the server cannot be
// reached. It returns how many it sent.
func (s *MailService) SendDue(ctx context.Context) (int, error) {
	start := s.now()
	expired, err := s.outbox.Expire(ctx, notify.MailKinds, start.Add(-mailExpiry), start.Add(-mailLease), start)
	if err != nil {
		return 0, err
	}
	if expired > 0 {
		slog.Warn("Gave up on mail older than 3 days; check the mail server and BUYGO_MAIL_DAILY_LIMIT", "count", expired)
	}
	sent := 0
	for ctx.Err() == nil && s.now().Sub(start) < mailRound {
		kinds, err := s.kindsWithQuota(ctx)
		if err != nil || len(kinds) == 0 {
			return sent, err
		}
		now := s.now()
		rows, err := s.outbox.Claim(ctx, kinds, now, now.Add(-mailLease))
		if err != nil || len(rows) == 0 {
			return sent, err
		}
		ok, stop, err := s.deliver(ctx, rows)
		if ok {
			sent++
		}
		if err != nil || stop {
			return sent, err
		}
	}
	return sent, nil
}

// kindsWithQuota returns the kinds that may still be sent today. It is asked
// before claiming, so that a kind without quota costs no attempt and does not
// stand in front of the others.
func (s *MailService) kindsWithQuota(ctx context.Context) ([]notify.Kind, error) {
	if s.limit == 0 {
		return notify.MailKinds, nil
	}
	used, err := s.outbox.Sent(ctx, s.now().Add(-24*time.Hour))
	if err != nil {
		return nil, err
	}
	reserve := max(minReserve, (s.limit+reservedShare-1)/reservedShare)
	return slices.DeleteFunc(slices.Clone(notify.MailKinds), func(k notify.Kind) bool {
		switch k.Class() {
		case notify.ClassConfirm:
			return used.Total >= s.limit || used.Confirm >= max(1, s.limit/2)
		case notify.ClassDeadline:
			return used.Total >= s.limit-reserve || used.Deadline >= s.limit/2
		default:
			return used.Total >= s.limit-reserve
		}
	}), nil
}

// write records a result for rows, under a context that outlives a shutdown.
func write(ctx context.Context, f func(ctx context.Context) error) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), mailResult)
	defer cancel()
	return f(ctx)
}

func rowIDs(rows []notify.Row) []string {
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	return ids
}

func (s *MailService) finish(ctx context.Context, rows []notify.Row, outcome notify.Outcome) error {
	if len(rows) == 0 {
		return nil
	}
	return write(ctx, func(ctx context.Context) error {
		return s.outbox.Finish(ctx, rowIDs(rows), rows[0].ClaimedAt, outcome, s.now())
	})
}

// letter is a composed message with the rows it tells about.
type letter struct {
	msg   notify.Message
	class notify.Class
	rows  []notify.Row
}

// deliver sends one claimed letter. stop is set when the server could not be
// reached: the next letter would fare no better.
func (s *MailService) deliver(ctx context.Context, rows []notify.Row) (sent, stop bool, err error) {
	l, err := s.compose(ctx, rows)
	if err != nil {
		return false, false, err // the claim lapses; the rows are tried again
	}
	held := map[string]bool{}
	if l != nil {
		for _, r := range l.rows {
			held[r.ID] = true
		}
	}
	// What no longer holds (or may no longer be told) is not sent.
	if err := s.finish(ctx, slices.DeleteFunc(slices.Clone(rows), func(r notify.Row) bool { return held[r.ID] }), notify.OutcomeSkipped); err != nil {
		return false, false, err
	}
	if l == nil {
		return false, false, nil
	}

	// Counted before connecting: a crash after the server took the letter
	// must still count.
	if err := s.outbox.RecordSend(ctx, l.class, notify.AddressHash(l.msg.To), s.now()); err != nil {
		return false, false, err
	}
	sendCtx, cancel := context.WithTimeout(ctx, mailDeadline)
	defer cancel()
	sendErr := s.mailer.Send(sendCtx, l.msg)
	if sendErr == nil {
		return true, false, s.finish(ctx, l.rows, notify.OutcomeSent)
	}

	failure := notify.FailureConnection
	var se *notify.SendError
	if errors.As(sendErr, &se) {
		failure = se.Failure
	}
	ids, claimed := rowIDs(l.rows), l.rows[0].ClaimedAt
	switch failure {
	case notify.FailureTemporary:
		slog.Warn("The mail server asked to try later", "error", sendErr)
		n := 0
		for _, r := range l.rows {
			n = max(n, r.Deferrals)
		}
		at := s.now().Add(mailBackoff[min(n, len(mailBackoff)-1)])
		return false, false, write(ctx, func(ctx context.Context) error { return s.outbox.Defer(ctx, ids, claimed, at) })
	case notify.FailureRecipient:
		slog.Warn("The mail server refused the address; giving up", "error", sendErr)
		return false, false, s.finish(ctx, l.rows, notify.OutcomeGaveUp)
	case notify.FailureMessage:
		slog.Warn("A letter could not be sent", "error", sendErr)
		spent := slices.DeleteFunc(slices.Clone(l.rows), func(r notify.Row) bool { return r.Attempts < messageTries })
		return false, false, s.finish(ctx, spent, notify.OutcomeGaveUp) // the rest wait for the claim to lapse
	default:
		slog.Warn("Mail could not be sent; stopping this round", "error", sendErr)
		return false, true, write(ctx, func(ctx context.Context) error { return s.outbox.Release(ctx, ids, claimed) })
	}
}

// compose reads the recipient and what the rows are about, as they are now,
// and writes the letter; nil when none of the rows may be sent.
func (s *MailService) compose(ctx context.Context, rows []notify.Row) (*letter, error) {
	to, err := s.outbox.Recipient(ctx, rows[0].UserID)
	if err != nil || to == nil || to.Deleted || to.Suspended {
		return nil, err
	}
	if rows[0].Kind == notify.KindConfirmEmail {
		return s.composeConfirmation(ctx, rows)
	}
	// Everything else goes to a confirmed address of someone who wants it.
	if to.Email == "" || !to.Confirmed || !to.Activity {
		return nil, nil
	}
	return s.composePayments(ctx, to.Email, rows)
}

// composeConfirmation writes to the address waiting to be confirmed. It says
// nothing anyone typed: the address may be a stranger's.
func (s *MailService) composeConfirmation(ctx context.Context, rows []notify.Row) (*letter, error) {
	now := s.now()
	change, err := s.outbox.PendingChange(ctx, rows[0].UserID, now)
	if err != nil || change == nil {
		return nil, err
	}
	n, err := s.outbox.SentTo(ctx, notify.AddressHash(change.Email), now.Add(-notify.MaxPerAddressWindow))
	if err != nil || n >= notify.MaxPerAddress {
		return nil, err
	}
	body := "有人在 BuyGo 要求用這個信箱收通知。\n\n" +
		"如果是你，請打開下面的連結，登入後按「確認信箱」。連結 48 小時內有效：\n" +
		s.link("email", "confirm", change.Token) + "\n\n" +
		"如果不是你，不用做任何事。\n"
	return &letter{class: notify.ClassConfirm, rows: rows,
		msg: s.message(rows, change.Email, "請確認你的信箱", body, "")}, nil
}

func (s *MailService) composePayments(ctx context.Context, email string, rows []notify.Row) (*letter, error) {
	ids := make([]string, len(rows))
	for i, r := range rows {
		ids[i] = r.SubjectID
	}
	facts, err := s.outbox.Payments(ctx, ids)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(rows, func(a, b notify.Row) int { return strings.Compare(a.ID, b.ID) })
	var held []notify.Row
	var lines []string
	var fact notify.PaymentFact
	said := map[notify.Kind]bool{}
	for _, r := range rows {
		f, ok := facts[r.SubjectID]
		if !ok || f.OwnerID != r.UserID {
			continue
		}
		var line string
		switch {
		case r.Kind == notify.KindPaymentConfirmed && f.Status == string(payment.RecordConfirmed):
			line = fmt.Sprintf("你回報的 NT$ %d 付款已確認。", f.Amount)
		case r.Kind == notify.KindPaymentRejected && f.Status == string(payment.RecordRejected):
			line = fmt.Sprintf("你回報的 NT$ %d 付款被退回，請到網站查看原因。", f.Amount)
		default:
			continue // the record changed again since
		}
		held, lines, fact = append(held, r), append(lines, line), f
		said[r.Kind] = true
	}
	if len(held) == 0 {
		return nil, nil
	}
	what := "付款有更新"
	switch {
	case !said[notify.KindPaymentRejected]:
		what = "付款已確認"
	case !said[notify.KindPaymentConfirmed]:
		what = "付款被退回"
	}
	title := oneLine(fact.Title)
	link := s.link("g", fact.GroupBuyID, "order")
	if fact.EventID != "" {
		link = s.link("e", fact.EventID)
	}
	token, _, err := auth.NewSecret()
	if err != nil {
		return nil, err
	}
	token, err = s.outbox.UnsubscribeToken(ctx, held[0].UserID, token)
	if err != nil {
		return nil, err
	}
	off := s.link("notifications", "off", token, string(notify.ClassActivity))
	body := "「" + title + "」\n\n" + strings.Join(lines, "\n") + "\n\n" + link + "\n\n" +
		"--\n不想再收到訂單與管理的通知信，請打開：\n" + off + "\n"
	header := ""
	if s.origin.Scheme == "https" {
		header = off
	}
	return &letter{class: notify.ClassActivity, rows: held,
		msg: s.message(held, email, "「"+title+"」"+what, body, header)}, nil
}

// link is an address of the site.
func (s *MailService) link(parts ...string) string {
	return s.origin.JoinPath(parts...).String()
}

// message fills in what every letter carries. The Message-ID comes from the
// letter's smallest row, so a resend is the same letter to the reader.
func (s *MailService) message(rows []notify.Row, to, subject, body, unsubscribe string) notify.Message {
	first := slices.MinFunc(rows, func(a, b notify.Row) int { return strings.Compare(a.ID, b.ID) })
	return notify.Message{To: to, Subject: subject, Body: body, ListUnsubscribe: unsubscribe,
		MessageID: "<" + first.ID + "@" + s.origin.Hostname() + ">", Date: s.now()}
}

// oneLine keeps a title from breaking a header or the shape of a letter.
func oneLine(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
}
