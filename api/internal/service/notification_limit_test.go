package service_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

func (e *mailEnv) counted(t *testing.T) int {
	t.Helper()
	var n int
	require.NoError(t, e.db.Raw(`SELECT count(*) FROM mail_sends`).Scan(&n).Error)
	return n
}

// identity gives a user a login at provider.
func (e *mailEnv) identity(t *testing.T, userID, provider, subject string) {
	t.Helper()
	e.exec(t, `INSERT INTO user_identities (id, user_id, provider, subject) VALUES (gen_random_uuid(), ?, ?, ?)`,
		userID, provider, subject)
}

// A server that cannot be reached, or says later, for a while costs nobody
// their confirmation letter: the tries are not letters.
func TestRule_NT10_FailedTriesUseUpNothing(t *testing.T) {
	for name, c := range map[string]struct {
		failure notify.Failure
		tries   int
		wait    time.Duration
	}{
		"unreachable for 15 minutes": {notify.FailureConnection, 3, 5*time.Minute + time.Second},
		"told later four times":      {notify.FailureTemporary, 4, 3 * time.Hour},
	} {
		t.Run(name, func(t *testing.T) {
			e := newAddrEnv(t)
			require.NoError(t, e.addr.RequestConfirmation(e.ctx, ""))
			e.mailer.on = failing(c.failure)
			for range c.tries {
				e.send(t)
				e.clk.Advance(c.wait)
			}
			require.Len(t, e.mailer.calls, c.tries)
			assert.Zero(t, e.counted(t))
			e.mailer.on = nil
			assert.Equal(t, 1, e.send(t))
			assert.Equal(t, "sent", outbox(t, e.db)[0].Outcome)
			assert.Equal(t, 1, e.counted(t))
			assert.NoError(t, e.addr.RequestConfirmation(e.ctx, ""), "a new request is not refused")
		})
	}
}

// An outage does not eat the day's limit.
func TestRule_NT13_OnlyLettersCount(t *testing.T) {
	sh, e := mailShop(t, 20)
	for range 6 {
		confirmedPayment(t, sh, e)
	}
	e.mailer.on = failing(notify.FailureConnection)
	for range 15 {
		e.send(t)
		sh.clk.Advance(time.Minute)
	}
	require.Len(t, e.mailer.calls, 15)
	assert.Zero(t, e.counted(t))
	e.mailer.on = nil
	sh.clk.Advance(6 * time.Minute)
	assert.Equal(t, 6, e.send(t))
	assert.Equal(t, 6, e.counted(t))
}

// A reservation is given back unless the server may have the letter.
func TestRule_NT13_OnlyWhatTheServerMayHaveIsCounted(t *testing.T) {
	for failure, kept := range map[notify.Failure]int{
		notify.FailureConnection: 0, notify.FailureTemporary: 0, notify.FailureRecipient: 0,
		notify.FailureMessage: 0, notify.FailureUnanswered: 1,
	} {
		sh, e := mailShop(t, 0)
		confirmedPayment(t, sh, e)
		e.mailer.on = failing(failure)
		e.send(t)
		assert.Equal(t, kept, e.counted(t), "failure %d", failure)
	}
}

// A shutdown in the middle of a try still gives the reservation back.
func TestRule_NT13_GivenBackWhileShuttingDown(t *testing.T) {
	sh, e := mailShop(t, 0)
	confirmedPayment(t, sh, e)
	ctx, cancel := context.WithCancel(context.Background())
	e.mailer.on = func(c context.Context, m notify.Message) error {
		cancel()
		return failing(notify.FailureConnection)(c, m)
	}
	_, err := e.svc.SendDue(ctx)
	require.NoError(t, err)
	assert.Zero(t, e.counted(t))
}

// A plus tag names the same mailbox.
func TestRule_NT10_PlusTagsAreOneAddress(t *testing.T) {
	assert.Equal(t, notify.AddressHash("victim@example.com"), notify.AddressHash("Victim+anything+more@Example.com"))
	assert.NotEqual(t, notify.AddressHash("victim@example.com"), notify.AddressHash("victim2@example.com"))
	assert.NotEqual(t, notify.AddressHash("+a@example.com"), notify.AddressHash("+b@example.com"))
}

// One person gets five letters out in 24 hours, to whatever addresses, and
// deleting themselves to sign in again does not start over.
func TestRule_NT10_FiveLettersPerRequester(t *testing.T) {
	e := newAddrEnv(t)
	e.identity(t, e.u.ID, "line", "zz-subject")
	e.identity(t, e.u.ID, "discord", "aa-subject")
	ask := func(i int) error {
		e.clk.Advance(2 * time.Minute)
		return e.addr.RequestConfirmation(e.ctx, fmt.Sprintf("victim%d@example.com", i))
	}
	for i := range 5 {
		require.NoError(t, ask(i))
		require.Equal(t, 1, e.send(t))
	}
	assert.ErrorIs(t, ask(5), service.ErrResourceExhausted)

	require.NoError(t, service.NewAccountService(postgres.NewAccountRepository(e.db), e.clk.Now).DeleteMe(e.ctx, e.u.DisplayName))
	again := fixtures.User(t, e.db, "signed-in-again", user.RoleUser)
	e.identity(t, again.ID, "discord", "aa-subject")
	ctx := fixtures.AuthContext(again)
	assert.ErrorIs(t, e.addr.RequestConfirmation(ctx, "victim6@example.com"), service.ErrResourceExhausted)

	// Queued by another way, it is not sent either.
	late := e.confirmationRow(t, "other", "late@example.com")
	e.identity(t, late.ID, "google", "other-subject")
	assert.Equal(t, 1, e.send(t), "somebody else is not affected")

	e.clk.Advance(24 * time.Hour)
	assert.NoError(t, e.addr.RequestConfirmation(ctx, "victim6@example.com"))
}

// The limit is looked at again when the letter is about to go.
func TestRule_NT10_RequesterLimitWhenSent(t *testing.T) {
	sh, e := mailShop(t, 0)
	u := e.confirmationRow(t, "eager", "a@example.com")
	e.identity(t, u.ID, "line", "eager")
	for range 5 {
		_, err := e.repo.RecordSend(context.Background(), notify.ClassConfirm, notify.AddressHash("x@example.com"),
			[][]byte{notify.RequesterHash("line:eager")}, sh.clk.Now())
		require.NoError(t, err)
	}
	assert.Equal(t, 0, e.send(t))
	assert.Empty(t, e.mailer.calls)
	assert.Equal(t, "skipped", outbox(t, sh.db)[0].Outcome)
}

// Without a daily limit the confirmation letters of the whole site still have
// one.
func TestRule_NT13_ConfirmationsAreCappedWithoutALimit(t *testing.T) {
	sh, e := mailShop(t, 0)
	e.sends(t, "confirm", 99)
	e.confirmationRow(t, "hundredth", "h@example.com")
	assert.Equal(t, 1, e.send(t))
	e.confirmationRow(t, "over", "o@example.com")
	assert.Equal(t, 0, e.send(t))
	confirmedPayment(t, sh, e)
	assert.Equal(t, 1, e.send(t), "other mail has no cap")
}
