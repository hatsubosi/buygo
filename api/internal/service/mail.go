package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strconv"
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
	maxInARow     = 3 // refusals in a row that end a round
	minReserve    = 5 // letters kept for confirmations
	reservedShare = 10
)

// mailBackoff is how long a failed letter waits, by how often it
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
	if limit := dailyLimit; limit > 0 && limit <= minReserve {
		slog.Warn("BUYGO_MAIL_DAILY_LIMIT leaves no room beside the letters kept for confirmations: no other mail will be sent", "limit", limit)
	}
	return &MailService{outbox: outbox, mailer: mailer, now: now, origin: u, limit: dailyLimit}, nil
}

// SendDue sends the letters that are due, one at a time, until there is none,
// the round's time is up, the daily limit is reached, or the server cannot be
// reached or keeps refusing. It returns how many it sent.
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
	var run refusals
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
		ok, stop, err := s.deliver(ctx, rows, &run)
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
	used, err := s.outbox.Sent(ctx, s.now().Add(-24*time.Hour))
	if err != nil {
		return nil, err
	}
	if s.limit == 0 { // only the confirmations have a cap of their own
		return slices.DeleteFunc(slices.Clone(notify.MailKinds), func(k notify.Kind) bool {
			return k == notify.KindConfirmEmail && used.Confirm >= notify.MaxConfirmationsADay
		}), nil
	}
	reserve := max(minReserve, (s.limit+reservedShare-1)/reservedShare)
	return slices.DeleteFunc(slices.Clone(notify.MailKinds), func(k notify.Kind) bool {
		class, _ := k.Class() // every mail kind has one
		switch class {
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
	// requester is who asked for a confirmation; nil for every other letter.
	requester []byte
}

// refusals counts the letters of a round refused one after another: the
// provider may be refusing the account, and then every letter would be.
type refusals struct{ later, address int }

// backoff is when rows that failed are tried again.
func (s *MailService) backoff(rows []notify.Row) time.Time {
	n := 0
	for _, r := range rows {
		n = max(n, r.Deferrals)
	}
	return s.now().Add(mailBackoff[min(n, len(mailBackoff)-1)])
}

// countFailure keeps the attempt of rows: they wait, or end at the last one.
func (s *MailService) countFailure(ctx context.Context, rows []notify.Row) error {
	spent := slices.DeleteFunc(slices.Clone(rows), func(r notify.Row) bool { return r.Attempts < messageTries })
	if err := s.finish(ctx, spent, notify.OutcomeGaveUp); err != nil {
		return err
	}
	left := slices.DeleteFunc(slices.Clone(rows), func(r notify.Row) bool { return r.Attempts >= messageTries })
	if len(left) == 0 {
		return nil
	}
	at := s.backoff(left)
	return write(ctx, func(ctx context.Context) error {
		return s.outbox.Postpone(ctx, rowIDs(left), left[0].ClaimedAt, at)
	})
}

// deliver sends one claimed letter. stop is set when the next letter would
// fare no better.
func (s *MailService) deliver(ctx context.Context, rows []notify.Row, run *refusals) (sent, stop bool, err error) {
	release := func(rows []notify.Row) error {
		return write(ctx, func(ctx context.Context) error {
			return s.outbox.Release(ctx, rowIDs(rows), rows[0].ClaimedAt)
		})
	}
	l, err := s.compose(ctx, rows)
	if err != nil {
		if ctx.Err() != nil { // stopping, not a fault of the letter
			return false, true, release(rows)
		}
		slog.Warn("A letter could not be written", "error", err)
		return false, false, s.countFailure(ctx, rows)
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

	// Reserved before connecting: a crash after the server took the letter
	// must still count.
	reserved, err := s.outbox.RecordSend(ctx, l.class, notify.AddressHash(l.msg.To), l.requester, s.now())
	if err != nil {
		return false, false, err
	}
	sendCtx, cancel := context.WithTimeout(ctx, mailDeadline)
	defer cancel()
	sendErr := s.mailer.Send(sendCtx, l.msg)
	if sendErr == nil {
		*run = refusals{}
		return true, false, s.finish(ctx, l.rows, notify.OutcomeSent)
	}

	failure := notify.FailureConnection
	var se *notify.SendError
	if errors.As(sendErr, &se) {
		failure = se.Failure
	}
	// Nothing was handed over, so the try is no letter: the limits count the
	// letters the server may have.
	if failure != notify.FailureUnanswered {
		if err := write(ctx, func(ctx context.Context) error { return s.outbox.Unsend(ctx, reserved) }); err != nil {
			return false, false, err
		}
	}
	// The error holds the reply's code, none of the server's words.
	switch failure {
	case notify.FailureTemporary:
		slog.Warn("The mail server asked to try later", "error", sendErr)
		*run = refusals{later: run.later + 1}
		at := s.backoff(l.rows)
		return false, run.later >= maxInARow, write(ctx, func(ctx context.Context) error {
			return s.outbox.Defer(ctx, rowIDs(l.rows), l.rows[0].ClaimedAt, at)
		})
	case notify.FailureRecipient:
		slog.Warn("The mail server refused the address", "error", sendErr)
		*run = refusals{address: run.address + 1}
		return false, run.address >= maxInARow, s.countFailure(ctx, l.rows)
	case notify.FailureMessage, notify.FailureUnanswered:
		slog.Warn("A letter could not be sent", "error", sendErr)
		*run = refusals{}
		return false, false, s.countFailure(ctx, l.rows)
	default:
		slog.Warn("Mail could not be sent; stopping this round", "error", sendErr)
		return false, true, release(l.rows)
	}
}

// compose reads the recipient and what the rows are about, as they are now,
// and writes the letter; nil when none of the rows may be sent. A row whose
// kind has no words is an error, whoever the recipient is.
func (s *MailService) compose(ctx context.Context, rows []notify.Row) (*letter, error) {
	var class notify.Class
	for _, r := range rows {
		if _, ok := paymentLines[r.Kind]; !ok && r.Kind != notify.KindConfirmEmail {
			return nil, fmt.Errorf("mail: no words for kind %q", r.Kind)
		}
		c, err := r.Kind.Class()
		if err != nil {
			return nil, err
		}
		if class != "" && c != class {
			return nil, fmt.Errorf("mail: one letter of two classes, %q and %q", class, c)
		}
		class = c
	}
	to, err := s.outbox.Recipient(ctx, rows[0].UserID)
	if err != nil || to == nil || to.Deleted || to.Suspended {
		return nil, err
	}
	switch class {
	case notify.ClassConfirm:
		return s.composeConfirmation(ctx, rows)
	case notify.ClassActivity:
		// To a confirmed address of someone who wants it.
		if to.Email == "" || !to.Confirmed || !to.Activity {
			return nil, nil
		}
		return s.composePayments(ctx, to.Email, rows)
	}
	return nil, fmt.Errorf("mail: no letter of class %q", class)
}

// composeConfirmation writes to the address waiting to be confirmed. It says
// nothing anyone typed: the address may be a stranger's.
func (s *MailService) composeConfirmation(ctx context.Context, rows []notify.Row) (*letter, error) {
	now := s.now()
	change, err := s.outbox.PendingChange(ctx, rows[0].UserID, now)
	if err != nil || change == nil {
		return nil, err
	}
	since := now.Add(-notify.MaxPerAddressWindow)
	n, err := s.outbox.SentTo(ctx, notify.AddressHash(change.Email), since)
	if err != nil || n >= notify.MaxPerAddress {
		return nil, err
	}
	who, err := s.outbox.Requester(ctx, rows[0].UserID)
	if err != nil {
		return nil, err
	}
	if n, err = s.outbox.SentBy(ctx, who, since); err != nil || n >= notify.MaxPerRequester {
		return nil, err
	}
	body := "有人在 BuyGo 要求用這個信箱收通知。\n\n" +
		"如果是你，請打開下面的連結，登入後按「確認信箱」。連結 48 小時內有效：\n" +
		s.link("email", "confirm", change.Token) + "\n\n" +
		"如果不是你，不用做任何事。\n"
	return &letter{class: notify.ClassConfirm, rows: rows, requester: who,
		msg: s.message(rows, change.Email, "請確認你的信箱", body, "")}, nil
}

// paymentLines is the line of each kind about a payment record, told while the
// record still has that status.
var paymentLines = map[notify.Kind]struct {
	status        payment.RecordStatus
	subject, line string
}{
	notify.KindPaymentConfirmed: {payment.RecordConfirmed, "付款已確認", "你回報的 %s 付款已確認。"},
	notify.KindPaymentRejected:  {payment.RecordRejected, "付款被退回", "你回報的 %s 付款被退回，詳情請到網站查看。"},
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
	what := ""
	for _, r := range rows {
		f, ok := facts[r.SubjectID]
		words := paymentLines[r.Kind]
		if !ok || f.OwnerID != r.UserID || f.Status != string(words.status) {
			continue // gone, or changed again since
		}
		held, lines, fact = append(held, r), append(lines, fmt.Sprintf(words.line, twd(f.Amount))), f
		switch what {
		case "", words.subject:
			what = words.subject
		default:
			what = "付款有更新"
		}
	}
	if len(held) == 0 {
		return nil, nil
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
		"--\n不想再收到訂單、報名與經營的通知信，請打開：\n" + off + "\n"
	header := ""
	if s.origin.Scheme == "https" {
		header = off
	}
	return &letter{class: notify.ClassActivity, rows: held,
		msg: s.message(held, email, "「"+title+"」"+what, body, header)}, nil
}

// twd writes an amount as the site does: NT$1,200.
func twd(amount int64) string {
	s, sign := strconv.FormatInt(amount, 10), ""
	if s[0] == '-' {
		sign, s = "-", s[1:]
	}
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return sign + "NT$" + s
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

// oneLine keeps a title from breaking a header or the shape of a letter, or
// from turning the text after it around.
func oneLine(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Bidi_Control, r) {
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
}
