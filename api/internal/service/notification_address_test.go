package service_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

type addrEnv struct {
	*mailEnv
	addr *service.AddressService
	// u signed up with LINE: an address nobody confirmed.
	u   *user.User
	ctx context.Context
}

func newAddrEnv(t *testing.T) *addrEnv {
	t.Helper()
	db := pgtest.New(t)
	e := &addrEnv{mailEnv: newMailEnv(t, db, clock.New(userT0), 0)}
	e.addr = service.NewAddressService(e.repo, e.clk.Now, true)
	e.u = fixtures.User(t, db, "line-person", user.RoleUser)
	e.exec(t, `UPDATE users SET email = 'line@example.com' WHERE id = ?`, e.u.ID)
	e.ctx = fixtures.AuthContext(e.u)
	return e
}

type stored struct {
	Email, Token string
	ExpiresAt    time.Time
}

func (e *addrEnv) change(t *testing.T) stored {
	t.Helper()
	var s stored
	require.NoError(t, e.db.Raw(`SELECT email, token, expires_at FROM email_changes WHERE user_id = ?`, e.u.ID).Scan(&s).Error)
	return s
}

func (e *addrEnv) address(t *testing.T) (email string, confirmed bool) {
	t.Helper()
	u, err := postgres.NewUserRepository(e.db).GetByID(context.Background(), e.u.ID)
	require.NoError(t, err)
	return u.Email, u.EmailConfirmedAt != nil
}

func tokenContext(u *user.User) context.Context {
	return auth.NewContext(context.Background(), auth.Identity{UserID: u.ID, Role: u.Role, ViaToken: true})
}

func TestRule_NT10_RequestingAConfirmation(t *testing.T) {
	e := newAddrEnv(t)
	assert.ErrorIs(t, e.addr.RequestConfirmation(context.Background(), ""), service.ErrUnauthorized)
	assert.ErrorIs(t, e.addr.RequestConfirmation(tokenContext(e.u), "a@example.com"), service.ErrPermissionDenied)
	assert.ErrorIs(t, service.NewAddressService(e.repo, e.clk.Now, false).RequestConfirmation(e.ctx, ""), service.ErrFailedPrecondition)
	for _, bad := range []string{"no-at-sign", "a b@example.com", "Name <a@example.com>", "<a@example.com>",
		"a@example.com,b@example.com", "a@example.com\r\nBcc: b@example.com", "a\x00@example.com", strings.Repeat("a", 250) + "@x.tw",
		"a\u202e@example.com", "a@exa\u2066mple.com", "a\u200f@example.com", "a\u061c@example.com",
		"a@b", "a@localhost", "a@[127.0.0.1]", "a@[IPv6:::1]"} {
		assert.ErrorIs(t, e.addr.RequestConfirmation(e.ctx, bad), service.ErrInvalidArgument, "%q", bad)
	}
	assert.Empty(t, outbox(t, e.db))

	// "" is the address LINE gave.
	require.NoError(t, e.addr.RequestConfirmation(e.ctx, ""))
	first := e.change(t)
	assert.Equal(t, "line@example.com", first.Email)
	assert.Len(t, first.Token, 43)
	assert.True(t, first.ExpiresAt.Equal(e.clk.Now().Add(48*time.Hour)))
	rows := outbox(t, e.db)
	require.Len(t, rows, 1)
	assert.Equal(t, []string{"confirm_email", e.u.ID, e.u.ID, e.u.ID}, []string{rows[0].Kind, rows[0].UserID, rows[0].ContextID, rows[0].SubjectID})
	assert.True(t, rows[0].NotBefore.Equal(e.clk.Now()), "a confirmation goes at once")

	e.clk.Advance(2*time.Minute - time.Second)
	assert.ErrorIs(t, e.addr.RequestConfirmation(e.ctx, "other@example.com"), service.ErrResourceExhausted)
	e.clk.Advance(time.Second)
	require.NoError(t, e.addr.RequestConfirmation(e.ctx, ""))
	again := e.change(t)
	assert.Equal(t, first.Token, again.Token, "the letter already sent keeps working")
	assert.True(t, again.ExpiresAt.After(first.ExpiresAt))

	e.clk.Advance(2 * time.Minute)
	require.NoError(t, e.addr.RequestConfirmation(e.ctx, "other@example.com"))
	assert.NotEqual(t, first.Token, e.change(t).Token, "another address, another link")
	assert.ErrorIs(t, e.addr.Confirm(e.ctx, first.Token), service.ErrNotFound)

	e.confirm(t, e.u.ID, "done@example.com")
	e.clk.Advance(2 * time.Minute)
	assert.ErrorIs(t, e.addr.RequestConfirmation(e.ctx, "done@example.com"), service.ErrInvalidArgument)
}

// One address gets three letters in 24 hours, whoever asks, when asked and
// when sent.
func TestRule_NT10_ThreeLettersPerAddress(t *testing.T) {
	e := newAddrEnv(t)
	for i := range 3 {
		_, err := e.repo.RecordSend(context.Background(), notify.ClassConfirm, notify.AddressHash("Victim@example.com"), nil, e.clk.Now())
		require.NoError(t, err, i)
	}
	assert.ErrorIs(t, e.addr.RequestConfirmation(e.ctx, "victim@example.com"), service.ErrResourceExhausted)
	e.confirmationRow(t, "late", "victim@example.com")
	assert.Equal(t, 0, e.send(t))
	assert.Empty(t, e.mailer.calls)
	e.clk.Advance(24*time.Hour + time.Second)
	assert.NoError(t, e.addr.RequestConfirmation(e.ctx, "victim@example.com"))
}

func TestRule_NT11_ConfirmationLetterAndLink(t *testing.T) {
	e := newAddrEnv(t)
	e.confirm(t, e.u.ID, "old@example.com")
	require.NoError(t, e.addr.RequestConfirmation(e.ctx, "new@example.com"))
	c := e.change(t)

	require.Equal(t, 1, e.send(t))
	m := e.mailer.calls[0]
	assert.Equal(t, "new@example.com", m.To)
	assert.Equal(t, "請確認你的信箱", m.Subject)
	assert.Contains(t, m.Body, siteOrigin+"/email/confirm/"+c.Token+"\n")
	assert.Empty(t, m.ListUnsubscribe)
	assert.NotContains(t, m.Body, "notifications/off")
	for _, personal := range []string{e.u.DisplayName, "old@example.com"} {
		assert.NotContains(t, m.Body+m.Subject, personal)
	}
	email, confirmed := e.address(t)
	assert.Equal(t, []any{"old@example.com", true}, []any{email, confirmed}, "until confirmed mail goes to the old one")

	other := fixtures.User(t, e.db, "someone-else", user.RoleSysAdmin)
	assert.ErrorIs(t, e.addr.Confirm(fixtures.AuthContext(other), c.Token), service.ErrNotFound)
	assert.ErrorIs(t, e.addr.Confirm(e.ctx, "unknown"), service.ErrNotFound)
	assert.ErrorIs(t, e.addr.Confirm(e.ctx, ""), service.ErrNotFound)
	assert.ErrorIs(t, e.addr.Confirm(context.Background(), c.Token), service.ErrUnauthorized)
	assert.ErrorIs(t, e.addr.Confirm(tokenContext(e.u), c.Token), service.ErrPermissionDenied)

	e.clk.Advance(48 * time.Hour)
	assert.ErrorIs(t, e.addr.Confirm(e.ctx, c.Token), service.ErrNotFound, "expired")
	e.clk.Advance(-time.Second)
	require.NoError(t, e.addr.Confirm(e.ctx, c.Token))
	email, confirmed = e.address(t)
	assert.Equal(t, []any{"new@example.com", true}, []any{email, confirmed})
	assert.Empty(t, e.change(t).Token)
	assert.ErrorIs(t, e.addr.Confirm(e.ctx, c.Token), service.ErrNotFound, "once")
}

func TestRule_NT11_SuspendedOrExpiredGetsNoLetter(t *testing.T) {
	e := newAddrEnv(t)
	require.NoError(t, e.addr.RequestConfirmation(e.ctx, ""))
	e.exec(t, `UPDATE users SET suspended_at = now() WHERE id = ?`, e.u.ID)
	assert.Equal(t, 0, e.send(t))
	assert.Equal(t, "skipped", outbox(t, e.db)[0].Outcome)

	e.exec(t, `UPDATE users SET suspended_at = NULL WHERE id = ?`, e.u.ID)
	e.clk.Advance(2 * time.Minute)
	require.NoError(t, e.addr.RequestConfirmation(e.ctx, ""))
	e.clk.Advance(48 * time.Hour)
	assert.Equal(t, 0, e.send(t))
	assert.Empty(t, e.mailer.calls)
}

func TestRule_NT12_SwitchesAndTurningOff(t *testing.T) {
	e := newAddrEnv(t)
	switches := func() []bool {
		u, err := postgres.NewUserRepository(e.db).GetByID(context.Background(), e.u.ID)
		require.NoError(t, err)
		return []bool{u.NotifyActivity, u.NotifyDeadline}
	}
	assert.Equal(t, []bool{true, false}, switches(), "the defaults")
	assert.ErrorIs(t, e.addr.SetSwitches(context.Background(), nil, nil), service.ErrUnauthorized)
	yes := true
	assert.ErrorIs(t, e.addr.SetSwitches(tokenContext(e.u), &yes, nil), service.ErrPermissionDenied)
	require.NoError(t, e.addr.SetSwitches(e.ctx, &yes, &yes))
	assert.Equal(t, []bool{true, true}, switches())
	require.NoError(t, e.addr.SetSwitches(e.ctx, nil, &yes))
	assert.Equal(t, []bool{true, true}, switches(), "activity, not sent, stays on")
	require.NoError(t, e.addr.SetSwitches(e.ctx, &yes, nil))
	assert.Equal(t, []bool{true, true}, switches(), "deadline, not sent, stays on")

	token, err := e.repo.UnsubscribeToken(context.Background(), e.u.ID, "link-token")
	require.NoError(t, err)
	same, err := e.repo.UnsubscribeToken(context.Background(), e.u.ID, "another")
	require.NoError(t, err)
	assert.Equal(t, token, same)

	nobody := context.Background()
	assert.ErrorIs(t, e.addr.TurnOff(nobody, "wrong", notify.ClassActivity), service.ErrNotFound)
	assert.ErrorIs(t, e.addr.TurnOff(nobody, "", notify.ClassActivity), service.ErrNotFound)
	assert.ErrorIs(t, e.addr.TurnOff(nobody, token, notify.ClassConfirm), service.ErrInvalidArgument)
	require.NoError(t, e.addr.TurnOff(nobody, token, notify.ClassActivity))
	assert.Equal(t, []bool{false, true}, switches())

	// A page opened before the link was used sends only what was toggled.
	no := false
	require.NoError(t, e.addr.SetSwitches(e.ctx, nil, &no))
	assert.Equal(t, []bool{false, false}, switches(), "the other switch stays off")
	require.NoError(t, e.addr.SetSwitches(e.ctx, nil, &yes))
	assert.Equal(t, []bool{false, true}, switches())
	require.NoError(t, e.addr.SetSwitches(e.ctx, &yes, nil))
	assert.Equal(t, []bool{true, true}, switches())
	require.NoError(t, e.addr.TurnOff(nobody, token, notify.ClassActivity))
	require.NoError(t, e.addr.TurnOff(nobody, token, notify.ClassDeadline))
	assert.Equal(t, []bool{false, false}, switches())
}

// Deleting oneself removes the pending address, the confirmation, the link
// and the unsent rows; the record of sends stays, so the limits hold.
func TestRule_NT14_DeletingOneself(t *testing.T) {
	e := newAddrEnv(t)
	require.NoError(t, e.addr.RequestConfirmation(e.ctx, ""))
	_, err := e.repo.UnsubscribeToken(context.Background(), e.u.ID, "link-token")
	require.NoError(t, err)
	e.sends(t, "confirm", 1)
	other := e.confirmationRow(t, "keeps", "keeps@example.com")

	require.NoError(t, service.NewAccountService(postgres.NewAccountRepository(e.db), e.clk.Now).DeleteMe(e.ctx, e.u.DisplayName))
	var left struct{ Changes, Rows, Sends, Kept int }
	require.NoError(t, e.db.Raw(`SELECT (SELECT count(*) FROM email_changes WHERE user_id = @u) AS changes,
		(SELECT count(*) FROM notifications WHERE user_id = @u) AS rows,
		(SELECT count(*) FROM mail_sends) AS sends,
		(SELECT count(*) FROM notifications WHERE user_id = @o) AS kept`,
		map[string]any{"u": e.u.ID, "o": other.ID}).Scan(&left).Error)
	assert.Equal(t, []int{0, 0, 1, 1}, []int{left.Changes, left.Rows, left.Sends, left.Kept})
	assert.ErrorIs(t, e.addr.TurnOff(context.Background(), "link-token", notify.ClassActivity), service.ErrNotFound)
	assert.ErrorIs(t, e.addr.RequestConfirmation(e.ctx, "back@example.com"), service.ErrNotFound)
	yes := true
	assert.ErrorIs(t, e.addr.SetSwitches(e.ctx, &yes, &yes), service.ErrNotFound)
}

func TestRule_NT14_DailyPurge(t *testing.T) {
	e := newAddrEnv(t)
	now := e.clk.Now()
	day := 24 * time.Hour
	for i, age := range []time.Duration{31 * day, 29 * day} {
		e.confirmationRow(t, []string{"old-row", "new-row"}[i], "p@example.com")
		e.exec(t, `UPDATE notifications SET done_at = ?, outcome = 'sent' WHERE done_at IS NULL`, now.Add(-age))
	}
	e.confirmationRow(t, "unsent", "p@example.com")
	e.exec(t, `UPDATE email_changes SET expires_at = ? WHERE token = 'tok-old-row'`, now)
	for _, age := range []time.Duration{49 * time.Hour, 47 * time.Hour} {
		_, err := e.repo.RecordSend(context.Background(), notify.ClassActivity, notify.AddressHash("p@example.com"), nil, now.Add(-age))
		require.NoError(t, err)
	}
	n, err := e.repo.Purge(context.Background(), now)
	require.NoError(t, err)
	assert.EqualValues(t, 3, n)
	var left struct{ Rows, Changes, Sends int }
	require.NoError(t, e.db.Raw(`SELECT (SELECT count(*) FROM notifications) AS rows,
		(SELECT count(*) FROM email_changes) AS changes, (SELECT count(*) FROM mail_sends) AS sends`).Scan(&left).Error)
	assert.Equal(t, []int{2, 2, 1}, []int{left.Rows, left.Changes, left.Sends})
}
