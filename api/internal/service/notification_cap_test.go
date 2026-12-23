package service_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// reportLetters counts the 付款待確認 letters to each address.
func (e *mailEnv) reportLetters() map[string]int {
	out := map[string]int{}
	for _, m := range e.mailer.calls {
		if strings.Contains(m.Subject, "有付款待確認") {
			out[m.To]++
		}
	}
	return out
}

// lastReport is the newest payment_reported row for a user.
func lastReport(t *testing.T, sh *shop, userID string) (found outboxRow) {
	t.Helper()
	for _, r := range outbox(t, sh.db) {
		if r.Kind == "payment_reported" && r.UserID == userID {
			found = r
		}
	}
	require.NotEmpty(t, found.Kind)
	return found
}

// Reporting and withdrawing all day gets each person who runs it one letter
// every six hours, and leaves the site's quota for the member's own.
func TestRule_NT24_OneLetterInSixHours(t *testing.T) {
	sh, e := mailShop(t, 100)
	e.confirm(t, sh.org.ID, "org@example.com")
	for i := range 3 {
		h, _ := sh.helper(t, fmt.Sprint("helper", i))
		e.confirm(t, h.ID, fmt.Sprintf("h%d@example.com", i))
	}
	ctx, o := sh.ordered(t)
	e.confirm(t, o.UserID, "member@example.com")
	for range 48 {
		v := sh.addPayment(t, ctx, o.ID, cash(1))
		sh.clk.Advance(15 * time.Minute)
		e.send(t)
		_, err := sh.svc.DeleteMyPayment(ctx, v.Order.Payments[len(v.Order.Payments)-1].ID)
		require.NoError(t, err)
	}
	got := e.reportLetters()
	assert.Equal(t, map[string]int{"org@example.com": 2, "h0@example.com": 2, "h1@example.com": 2, "h2@example.com": 2}, got)

	e.mailer.calls = nil
	_, err := sh.svc.AddOrderAdjustment(sh.orgCtx, o.ID, "x", 50)
	require.NoError(t, err)
	sh.clk.Advance(notify.Delay)
	e.send(t)
	assert.Contains(t, e.addresses(), "member@example.com")
}

// The wait is counted from the letter that went and is applied when the mail
// is sent: a report is recorded with only the usual delay, goes six hours
// after that letter, and somebody new to it waits for nothing.
func TestRule_NT24_SixHoursFromTheLetter(t *testing.T) {
	sh, e := mailShop(t, 0)
	e.confirm(t, sh.org.ID, "org@example.com")
	ctx, o := sh.ordered(t)
	sh.addPayment(t, ctx, o.ID, cash(1))
	sh.clk.Advance(notify.Delay)
	require.Equal(t, 1, e.send(t))
	sent := sh.clk.Now()

	sh.clk.Advance(time.Hour)
	helper, _ := sh.helper(t, "late")
	e.confirm(t, helper.ID, "late@example.com")
	sh.addPayment(t, ctx, o.ID, cash(1))
	assert.Equal(t, sh.clk.Now().Add(notify.Delay).Unix(), lastReport(t, sh, sh.org.ID).NotBefore.Unix())
	sh.clk.Advance(notify.Delay)
	require.Equal(t, 1, e.send(t))
	assert.Equal(t, map[string]int{"org@example.com": 1, "late@example.com": 1}, e.reportLetters())

	sh.clk.Advance(sent.Add(6*time.Hour - time.Second).Sub(sh.clk.Now()))
	sh.addPayment(t, ctx, o.ID, cash(1))
	assert.Equal(t, 0, e.send(t))
	sh.clk.Advance(time.Second)
	require.Equal(t, 1, e.send(t))
	assert.Equal(t, 2, e.reportLetters()["org@example.com"])
	assert.Contains(t, e.mailer.calls[len(e.mailer.calls)-1].Body, "有 3 筆付款待確認")
}

// A report made while the last letter is being sent waits for it too.
func TestRule_NT24_ReportedWhileSending(t *testing.T) {
	sh, e := mailShop(t, 0)
	e.confirm(t, sh.org.ID, "org@example.com")
	ctx, o := sh.ordered(t)
	sh.addPayment(t, ctx, o.ID, cash(1))
	sh.clk.Advance(notify.Delay)
	claimed := sh.clk.Now()
	e.mailer.on = func(context.Context, notify.Message) error {
		e.mailer.on = nil
		sh.addPayment(t, ctx, o.ID, cash(1))
		return nil
	}
	require.Equal(t, 1, e.send(t))
	sh.clk.Advance(claimed.Add(6*time.Hour - time.Second).Sub(sh.clk.Now()))
	assert.Equal(t, 0, e.send(t))
	sh.clk.Advance(time.Second)
	assert.Equal(t, 1, e.send(t))
}

// minutes runs the mail loop once a minute and notes when a report letter was
// handed over.
func (e *mailEnv) minutes(t *testing.T, n int, at *[]time.Time) {
	t.Helper()
	for range n {
		e.clk.Advance(time.Minute)
		before := e.reportLetters()["org@example.com"]
		sent := e.send(t)
		if sent > 0 && e.reportLetters()["org@example.com"] > before {
			*at = append(*at, e.clk.Now())
		}
	}
}

// A letter that does not go at its first try is still one letter, and the six
// hours run from when it was handed over.
func TestRule_NT24_GapAfterARetry(t *testing.T) {
	for name, c := range map[string]struct {
		failure notify.Failure
		outage  int // minutes
	}{
		"server unreachable for 5½ hours": {notify.FailureConnection, 330},
		"asked to try later":              {notify.FailureTemporary, 330},
		"one deferral":                    {notify.FailureTemporary, 1},
		"message refused":                 {notify.FailureMessage, 30},
		"recipient refused once":          {notify.FailureRecipient, 1},
	} {
		t.Run(name, func(t *testing.T) {
			sh, e := mailShop(t, 0)
			e.confirm(t, sh.org.ID, "org@example.com")
			ctx, o := sh.ordered(t)
			var at []time.Time
			var down bool
			e.mailer.on = func(ctx context.Context, m notify.Message) error {
				if down {
					return failing(c.failure)(ctx, m)
				}
				return nil
			}
			sh.addPayment(t, ctx, o.ID, cash(1))
			down = true
			sh.clk.Advance(notify.Delay)
			e.send(t)
			sh.clk.Advance(time.Minute)
			sh.addPayment(t, ctx, o.ID, cash(1)) // while the first waits to be retried
			for range c.outage {
				sh.clk.Advance(time.Minute)
				e.send(t)
			}
			down = false
			e.mailer.calls = nil
			e.minutes(t, 5*60, &at)
			require.Len(t, at, 1, "both reports in one letter")
			sh.addPayment(t, ctx, o.ID, cash(1))
			e.minutes(t, 3*60, &at)
			require.Len(t, at, 2)
			assert.GreaterOrEqual(t, at[1].Sub(at[0]), notify.PaymentReportedEvery)
		})
	}
}

// reportRow queues a payment_reported row directly, due now.
func (e *mailEnv) reportRow(t *testing.T, userID, runID string) string {
	t.Helper()
	id := uuid.NewString()
	e.exec(t, `INSERT INTO notifications (id, kind, user_id, context_id, subject_id, created_at, not_before)
		VALUES (?, 'payment_reported', ?, ?, ?, ?, ?)`, id, userID, runID, runID, e.clk.Now(), e.clk.Now())
	return id
}

func (e *mailEnv) claim(t *testing.T) []string {
	t.Helper()
	rows, err := e.repo.Claim(context.Background(), notify.MailKinds, e.clk.Now(), e.clk.Now().Add(-5*time.Minute))
	require.NoError(t, err)
	var ids []string
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	return ids
}

// A row another round holds keeps the next report back; once the lease ran
// out both are one letter, and that letter starts the six hours.
func TestRule_NT24_GapAfterALostLease(t *testing.T) {
	sh, e := mailShop(t, 0)
	e.confirm(t, sh.org.ID, "org@example.com")
	ctx, o := sh.ordered(t)
	sh.addPayment(t, ctx, o.ID, cash(1))
	sh.clk.Advance(notify.Delay)
	require.Len(t, e.claim(t), 1) // and the process dies
	second := e.reportRow(t, sh.org.ID, sh.gb.ID)
	sh.clk.Advance(5 * time.Minute)
	assert.Empty(t, e.claim(t), "the lease is live for five minutes")
	sh.clk.Advance(time.Second)
	require.Equal(t, 1, e.send(t))
	assert.Equal(t, 1, e.reportLetters()["org@example.com"])
	var outcome string
	require.NoError(t, sh.db.Raw(`SELECT outcome FROM notifications WHERE id = ?`, second).Scan(&outcome).Error)
	assert.Equal(t, "sent", outcome)
	e.reportRow(t, sh.org.ID, sh.gb.ID)
	sh.clk.Advance(6*time.Hour - time.Second)
	assert.Empty(t, e.claim(t))
	sh.clk.Advance(time.Second)
	assert.Len(t, e.claim(t), 1)
}

// A report that ended without a letter holds nothing back.
func TestRule_NT24_NothingSentHoldsNothing(t *testing.T) {
	for _, outcome := range []notify.Outcome{notify.OutcomeSkipped, notify.OutcomeGaveUp} {
		sh, e := mailShop(t, 0)
		first := e.reportRow(t, sh.org.ID, sh.gb.ID)
		require.Len(t, e.claim(t), 1)
		require.NoError(t, e.repo.Finish(context.Background(), []string{first}, sh.clk.Now(), outcome, sh.clk.Now()))
		next := e.reportRow(t, sh.org.ID, sh.gb.ID)
		assert.Equal(t, []string{next}, e.claim(t), outcome)
	}
}

// The wait is one person's about one group buy or event.
func TestRule_NT24_GapIsPerPersonAndSubject(t *testing.T) {
	sh, e := mailShop(t, 0)
	helper, _ := sh.helper(t, "helper")
	first := e.reportRow(t, sh.org.ID, sh.gb.ID)
	require.Len(t, e.claim(t), 1)
	require.NoError(t, e.repo.Finish(context.Background(), []string{first}, sh.clk.Now(), notify.OutcomeSent, sh.clk.Now()))
	e.reportRow(t, sh.org.ID, sh.gb.ID)
	assert.Empty(t, e.claim(t))
	other := e.reportRow(t, sh.org.ID, fixtures.ID("another-gb"))
	assert.Equal(t, []string{other}, e.claim(t))
	theirs := e.reportRow(t, helper.ID, sh.gb.ID)
	assert.Equal(t, []string{theirs}, e.claim(t))
}

// The six hours are the report's: a letter of another kind does not make a
// report wait, and another kind does not wait after one of its own.
func TestRule_NT24_OnlyReportsAreSpaced(t *testing.T) {
	sh, e := mailShop(t, 0)
	first := e.creatorRow(t, sh.org.ID, sh.gb.ID)
	require.Len(t, e.claim(t), 1)
	require.NoError(t, e.repo.Finish(context.Background(), []string{first}, sh.clk.Now(), notify.OutcomeSent, sh.clk.Now()))
	report := e.reportRow(t, sh.org.ID, sh.gb.ID)
	assert.Equal(t, []string{report}, e.claim(t))
	require.NoError(t, e.repo.Finish(context.Background(), []string{report}, sh.clk.Now(), notify.OutcomeSent, sh.clk.Now()))
	again := e.creatorRow(t, sh.org.ID, sh.gb.ID)
	assert.Equal(t, []string{again}, e.claim(t))
}

// While a report is being sent, the next one does not ride along with a
// letter of another kind that starts meanwhile.
func TestRule_NT24_NothingRidesPastAReportBeingSent(t *testing.T) {
	sh, e := mailShop(t, 0)
	e.reportRow(t, sh.org.ID, sh.gb.ID)
	require.Len(t, e.claim(t), 1)
	sh.clk.Advance(time.Minute)
	e.reportRow(t, sh.org.ID, sh.gb.ID)
	other := e.creatorRow(t, sh.org.ID, sh.gb.ID)
	assert.Equal(t, []string{other}, e.claim(t))
}

// Only the recipient's own row about the same group buy makes a new report
// wait: somebody else's retry does not, nor one about another group buy.
func TestRule_NT24_OtherPeoplesRetriesHoldNothing(t *testing.T) {
	sh, e := mailShop(t, 0)
	helper, _ := sh.helper(t, "helper")
	for _, row := range []struct{ userID, about string }{{helper.ID, sh.gb.ID}, {sh.org.ID, fixtures.ID("another-gb")}} {
		id := e.creatorRow(t, row.userID, row.about)
		require.Equal(t, []string{id}, e.claim(t))
		claimed := sh.clk.Now()
		require.NoError(t, e.repo.Postpone(context.Background(), []string{id}, claimed, claimed.Add(time.Hour)))
		sh.clk.Advance(time.Second)
	}
	report := e.reportRow(t, sh.org.ID, sh.gb.ID)
	assert.Equal(t, []string{report}, e.claim(t))
}

// A deadline reminder goes in a letter of its own class, so one that waits
// for its retry makes no report wait.
func TestRule_NT24_ARemindersRetryHoldsNothing(t *testing.T) {
	sh, e := mailShop(t, 0)
	reminder := e.creatorRow(t, sh.org.ID, sh.gb.ID)
	e.exec(t, `UPDATE notifications SET kind = 'deadline_soon' WHERE id = ?`, reminder)
	require.Equal(t, []string{reminder}, e.claim(t))
	claimed := sh.clk.Now()
	require.NoError(t, e.repo.Postpone(context.Background(), []string{reminder}, claimed, claimed.Add(time.Hour)))
	sh.clk.Advance(time.Second)
	report := e.reportRow(t, sh.org.ID, sh.gb.ID)
	assert.Equal(t, []string{report}, e.claim(t))
}

// Rows due together are one letter.
func TestRule_NT24_DueTogetherOneLetter(t *testing.T) {
	sh, e := mailShop(t, 0)
	a := e.reportRow(t, sh.org.ID, sh.gb.ID)
	require.Len(t, e.claim(t), 1)
	sh.clk.Advance(5*time.Minute + time.Second)
	b := e.reportRow(t, sh.org.ID, sh.gb.ID)
	assert.ElementsMatch(t, []string{a, b}, e.claim(t))
}

// A report that is waiting does not go early with another letter about the
// same group buy.
func TestRule_NT24_WaitingReportStaysBehind(t *testing.T) {
	sh, e := mailShop(t, 0)
	e.confirm(t, sh.org.ID, "org@example.com")
	ctx, o := sh.ordered(t)
	sh.addPayment(t, ctx, o.ID, cash(1))
	sh.clk.Advance(notify.Delay)
	require.Equal(t, 1, e.send(t))

	sh.addPayment(t, ctx, o.ID, cash(1))
	e.exec(t, `INSERT INTO notifications (id, kind, user_id, context_id, subject_id, created_at, not_before)
		VALUES (gen_random_uuid(), 'made_creator', ?, ?, ?, ?, ?)`, sh.org.ID, sh.gb.ID, sh.gb.ID, sh.clk.Now(), sh.clk.Now())
	require.Equal(t, 1, e.send(t), "the other kind is sent on time")
	assert.Equal(t, map[string]int{"org@example.com": 1}, e.reportLetters())
	assert.Empty(t, lastReport(t, sh, sh.org.ID).Outcome)
	assert.Zero(t, lastReport(t, sh, sh.org.ID).Attempts)
}

// A member who keeps reporting while every letter fails does not make the
// retries come any sooner: the tries, the quota they take, the letters'
// identities and the other kind's row keep the schedule they have with the
// one report.
func TestRule_NT24_ReportsDoNotBreakTheBackoff(t *testing.T) {
	for name, failure := range map[string]notify.Failure{
		"no answer": notify.FailureUnanswered, "message refused": notify.FailureMessage,
		"asked to try later": notify.FailureTemporary, "recipient refused": notify.FailureRecipient,
		"unreachable": notify.FailureConnection,
	} {
		t.Run(name, func(t *testing.T) {
			// sixHours is the tries, the letters counted and when the other
			// kind's row was given up (0: it was not).
			sixHours := func(reports bool) (tries, counted, letters int, gaveUp time.Duration) {
				sh, e := mailShop(t, 0)
				e.confirm(t, sh.org.ID, "org@example.com")
				ctx, o := sh.ordered(t)
				e.exec(t, `INSERT INTO notifications (id, kind, user_id, context_id, subject_id, created_at, not_before)
					VALUES (gen_random_uuid(), 'made_creator', ?, ?, ?, ?, ?)`, sh.org.ID, sh.gb.ID, sh.gb.ID, sh.clk.Now(), sh.clk.Now())
				sh.addPayment(t, ctx, o.ID, cash(1))
				e.mailer.on = failing(failure)
				start := sh.clk.Now()
				for m := 1; m <= 360; m++ {
					sh.clk.Advance(time.Minute)
					if reports && m%11 == 0 {
						e.exec(t, `DELETE FROM payments`) // withdrawn
						sh.addPayment(t, ctx, o.ID, cash(1))
					}
					e.send(t)
					var n int
					require.NoError(t, e.db.Raw(`SELECT count(*) FROM notifications
						WHERE kind = 'made_creator' AND outcome = 'gave_up'`).Scan(&n).Error)
					if gaveUp == 0 && n == 1 {
						gaveUp = sh.clk.Now().Sub(start)
					}
				}
				require.NoError(t, e.db.Raw(`SELECT count(*) FROM mail_sends`).Scan(&counted).Error)
				return len(e.mailer.calls), counted, e.identities(), gaveUp
			}
			tries, counted, letters, gaveUp := sixHours(false)
			withTries, withCounted, withLetters, withGaveUp := sixHours(true)
			if failure == notify.FailureConnection {
				// Never handed over: tried each time the claim is stale, in one
				// letter, whatever is reported.
				assert.Equal(t, []int{tries, 0, 1}, []int{withTries, withCounted, withLetters})
				assert.Equal(t, 1, letters)
			} else {
				// The reports make one letter of their own once the first has
				// ended.
				require.LessOrEqual(t, tries, 6)
				assert.LessOrEqual(t, withTries, 6)
				assert.LessOrEqual(t, withCounted, max(counted, 6))
				assert.LessOrEqual(t, withLetters, 2)
			}
			assert.Equal(t, gaveUp, withGaveUp, "the other row is given up no sooner")
		})
	}
}

// While a row waits for its retry nothing of its key is claimed. When the
// wait ends it takes the newer ones with it, the ones not yet due too, as
// one letter.
func TestRule_NT24_WaitingForARetryHoldsTheKey(t *testing.T) {
	sh, e := mailShop(t, 0)
	old := e.reportRow(t, sh.org.ID, sh.gb.ID)
	require.Len(t, e.claim(t), 1)
	claimed := sh.clk.Now()
	require.NoError(t, e.repo.Defer(context.Background(), []string{old}, claimed, claimed.Add(time.Hour)))
	sh.clk.Advance(30 * time.Minute)
	newer := e.reportRow(t, sh.org.ID, sh.gb.ID)
	assert.Empty(t, e.claim(t))
	sh.clk.Advance(30*time.Minute - time.Second)
	assert.Empty(t, e.claim(t))
	// One not yet due goes along too.
	e.exec(t, `UPDATE notifications SET not_before = ? WHERE id = ?`, claimed.Add(2*time.Hour), newer)
	sh.clk.Advance(time.Second)
	assert.ElementsMatch(t, []string{old, newer}, e.claim(t))
}

// identities counts the Message-IDs the server was offered.
func (e *mailEnv) identities() int {
	seen := map[string]bool{}
	for _, m := range e.mailer.calls {
		seen[m.MessageID] = true
	}
	return len(seen)
}

// creatorRow queues a made_creator row about the same group buy, due now.
func (e *mailEnv) creatorRow(t *testing.T, userID, runID string) string {
	t.Helper()
	id := uuid.NewString()
	e.exec(t, `INSERT INTO notifications (id, kind, user_id, context_id, subject_id, created_at, not_before)
		VALUES (?, 'made_creator', ?, ?, ?, ?, ?)`, id, userID, runID, runID, e.clk.Now(), e.clk.Now())
	return id
}

// A new report does not start a letter while a row of another kind about the
// same group buy waits for its retry: it would take that row along before its
// time, and a member who reports and withdraws would use up its five tries.
func TestRule_NT24_ReportsLeaveOtherRetriesAlone(t *testing.T) {
	sh, e := mailShop(t, 0)
	other := e.creatorRow(t, sh.org.ID, sh.gb.ID)
	require.Equal(t, []string{other}, e.claim(t))
	claimed := sh.clk.Now()
	require.NoError(t, e.repo.Postpone(context.Background(), []string{other}, claimed, claimed.Add(time.Hour)))
	sh.clk.Advance(30 * time.Minute)
	report := e.reportRow(t, sh.org.ID, sh.gb.ID)
	assert.Empty(t, e.claim(t))
	sh.clk.Advance(30 * time.Minute)
	assert.ElementsMatch(t, []string{other, report}, e.claim(t))
}

// A report that went along before it was due, in a letter that was taken
// back, goes along again: claimed and not yet due does not mean it failed.
func TestRule_NT24_ReleasedPairStaysOneLetter(t *testing.T) {
	sh, e := mailShop(t, 0)
	other := e.creatorRow(t, sh.org.ID, sh.gb.ID)
	report := e.reportRow(t, sh.org.ID, sh.gb.ID)
	e.exec(t, `UPDATE notifications SET not_before = ? WHERE id = ?`, sh.clk.Now().Add(notify.Delay), report)
	require.ElementsMatch(t, []string{other, report}, e.claim(t))
	require.NoError(t, e.repo.Release(context.Background(), []string{other, report}, sh.clk.Now()))
	sh.clk.Advance(5*time.Minute + time.Second)
	assert.ElementsMatch(t, []string{other, report}, e.claim(t))
}

// The same through the loop: one letter, every row ends sent, and nothing
// follows six hours later.
func TestRule_NT24_BackoffEndsInOneLetter(t *testing.T) {
	sh, e := mailShop(t, 0)
	e.confirm(t, sh.org.ID, "org@example.com")
	ctx, o := sh.ordered(t)
	sh.addPayment(t, ctx, o.ID, cash(1))
	sh.clk.Advance(notify.Delay)
	e.mailer.on = failing(notify.FailureTemporary)
	require.Zero(t, e.send(t))
	e.mailer.on = nil
	sh.clk.Advance(4 * time.Minute)
	sh.addPayment(t, ctx, o.ID, cash(1)) // due in ten minutes
	sh.clk.Advance(time.Minute + time.Second)
	e.mailer.calls = nil
	require.Equal(t, 1, e.send(t))
	assert.Contains(t, e.mailer.calls[0].Body, "有 2 筆付款待確認")
	for _, r := range outbox(t, sh.db) {
		assert.Equal(t, "sent", r.Outcome, "%+v", r)
	}
	sh.clk.Advance(7 * time.Hour)
	assert.Zero(t, e.send(t))
}

// A letter that never reached the server is taken back whole: it is tried
// again the next round, and holds nothing.
func TestRule_NT24_AReleasedRowGoesNextRound(t *testing.T) {
	sh, e := mailShop(t, 0)
	old := e.reportRow(t, sh.org.ID, sh.gb.ID)
	require.Len(t, e.claim(t), 1)
	require.NoError(t, e.repo.Release(context.Background(), []string{old}, sh.clk.Now()))
	sh.clk.Advance(5*time.Minute + time.Second)
	newer := e.reportRow(t, sh.org.ID, sh.gb.ID)
	assert.ElementsMatch(t, []string{old, newer}, e.claim(t))
}

// After a report that came to nothing, skipped or given up, the next one goes
// as soon as any report does: ten minutes after it was made.
func TestRule_NT24_NextReportAfterNothingSent(t *testing.T) {
	for _, outcome := range []notify.Outcome{notify.OutcomeSkipped, notify.OutcomeGaveUp} {
		sh, e := mailShop(t, 0)
		e.confirm(t, sh.org.ID, "org@example.com")
		ctx, o := sh.ordered(t)
		sh.addPayment(t, ctx, o.ID, cash(1))
		if outcome == notify.OutcomeSkipped {
			e.exec(t, `DELETE FROM payments`)
		} else {
			e.mailer.on = failing(notify.FailureMessage)
		}
		for range 6 * 60 {
			if lastReport(t, sh, sh.org.ID).Outcome != "" {
				break
			}
			sh.clk.Advance(time.Minute)
			e.send(t)
		}
		require.Equal(t, string(outcome), lastReport(t, sh, sh.org.ID).Outcome)
		e.mailer.on = nil
		e.mailer.calls = nil
		sh.addPayment(t, ctx, o.ID, cash(1))
		sh.clk.Advance(notify.Delay - time.Second)
		require.Zero(t, e.send(t), outcome)
		sh.clk.Advance(time.Second)
		assert.Equal(t, 1, e.send(t), outcome)
	}
}

// A report that went along in a retry is not yet due, and was claimed: the
// row it went with is still tried again as soon as its claim is stale.
func TestRule_NT24_ARideAlongDoesNotDelayTheRetry(t *testing.T) {
	sh, e := mailShop(t, 0)
	e.confirm(t, sh.org.ID, "org@example.com")
	ctx, o := sh.ordered(t)
	sh.addPayment(t, ctx, o.ID, cash(1))
	e.mailer.on = failing(notify.FailureConnection)
	sh.clk.Advance(notify.Delay)
	e.send(t)
	sh.clk.Advance(5*time.Minute - time.Second)
	sh.addPayment(t, ctx, o.ID, cash(1)) // due in ten minutes
	sh.clk.Advance(2 * time.Second)
	e.send(t) // both, and the server is still unreachable
	require.Len(t, e.mailer.calls, 2)
	e.mailer.on = nil
	sh.clk.Advance(5 * time.Minute)
	require.Zero(t, e.send(t))
	sh.clk.Advance(time.Second)
	require.Equal(t, 1, e.send(t))
	assert.Contains(t, e.mailer.calls[2].Body, "有 2 筆付款待確認")
}

// Reports withdrawn before they are due, one every 11 minutes, do not bring
// another kind's retries forward or use up its tries.
func TestRule_NT24_WithdrawnReportsLeaveARetryItsSchedule(t *testing.T) {
	for name, failure := range map[string]notify.Failure{
		"no answer": notify.FailureUnanswered, "message refused": notify.FailureMessage,
		"asked to try later": notify.FailureTemporary, "recipient refused": notify.FailureRecipient,
		"unreachable": notify.FailureConnection,
	} {
		t.Run(name, func(t *testing.T) {
			sixHours := func(reports bool) (tries int, gaveUp time.Duration) {
				sh, e := mailShop(t, 0)
				e.confirm(t, sh.org.ID, "org@example.com")
				ctx, o := sh.ordered(t)
				e.creatorRow(t, sh.org.ID, sh.gb.ID)
				e.mailer.on = failing(failure)
				for m := 1; m <= 360; m++ {
					sh.clk.Advance(time.Minute)
					if reports && m%11 == 2 {
						sh.addPayment(t, ctx, o.ID, cash(1))
						e.exec(t, `DELETE FROM payments`)
					}
					e.send(t)
					var n int
					require.NoError(t, e.db.Raw(`SELECT count(*) FROM notifications
						WHERE kind = 'made_creator' AND outcome = 'gave_up'`).Scan(&n).Error)
					if gaveUp == 0 && n == 1 {
						gaveUp = time.Duration(m) * time.Minute
					}
				}
				return len(e.mailer.calls), gaveUp
			}
			tries, gaveUp := sixHours(false)
			if failure == notify.FailureTemporary {
				assert.Equal(t, 5, tries)
			}
			withTries, withGaveUp := sixHours(true)
			assert.LessOrEqual(t, withTries, tries)
			assert.Equal(t, gaveUp, withGaveUp)
		})
	}
}
