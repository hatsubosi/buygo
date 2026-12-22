package service_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/notify"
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

// The wait is counted from the letter that went: the first report has only
// the usual delay, the next one is six hours after that letter, and somebody
// new to it waits for nothing.
func TestRule_NT24_SixHoursFromTheLetter(t *testing.T) {
	sh, e := mailShop(t, 0)
	e.confirm(t, sh.org.ID, "org@example.com")
	ctx, o := sh.ordered(t)
	sh.addPayment(t, ctx, o.ID, cash(1))
	assert.Equal(t, sh.clk.Now().Add(notify.Delay).Unix(), lastReport(t, sh, sh.org.ID).NotBefore.Unix())
	sh.clk.Advance(notify.Delay)
	require.Equal(t, 1, e.send(t))
	sent := sh.clk.Now()

	sh.clk.Advance(time.Hour)
	helper, _ := sh.helper(t, "late")
	sh.addPayment(t, ctx, o.ID, cash(1))
	assert.Equal(t, sent.Add(6*time.Hour).Unix(), lastReport(t, sh, sh.org.ID).NotBefore.Unix())
	assert.Equal(t, sh.clk.Now().Add(notify.Delay).Unix(), lastReport(t, sh, helper.ID).NotBefore.Unix())

	sh.clk.Advance(6 * time.Hour)
	sh.addPayment(t, ctx, o.ID, cash(1))
	e.send(t)
	assert.Equal(t, map[string]int{"org@example.com": 2}, e.reportLetters())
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
	assert.Equal(t, claimed.Add(6*time.Hour).Unix(), lastReport(t, sh, sh.org.ID).NotBefore.Unix())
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
	require.Equal(t, 1, e.send(t))
	assert.Equal(t, map[string]int{"org@example.com": 1}, e.reportLetters())
	assert.Empty(t, lastReport(t, sh, sh.org.ID).Outcome)
}
