package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// remindShop is a group buy about to close and an earlier one of the same
// creator, whose members are the ones to remind.
type remindShop struct {
	*shop
	past *shop
	mail *mailEnv
}

func newRemindShop(t *testing.T) *remindShop {
	t.Helper()
	sh, e := mailShop(t, 0)
	past := newShopIn(t, sh.db, "past")
	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET creator_id = ? WHERE id = ?`, sh.org.ID, past.gb.ID).Error)
	sh.deadlineIn(t, 2*time.Hour)
	return &remindShop{shop: sh, past: past, mail: e}
}

// wants turns the reminder on for a user with a confirmed address.
func (r *remindShop) wants(t *testing.T, userID string) {
	t.Helper()
	r.mail.confirm(t, userID, "u"+userID+"@example.com")
	r.mail.exec(t, `UPDATE users SET notify_deadline = true WHERE id = ?`, userID)
}

// regular is somebody who ordered from the earlier group buy and wants the
// reminder.
func (r *remindShop) regular(t *testing.T) (*user.User, context.Context) {
	t.Helper()
	u, ctx := r.past.buyer(t)
	r.past.save(t, ctx, r.past.order(want(r.past.s, 1)))
	r.wants(t, u.ID)
	r.mail.exec(t, `DELETE FROM notifications`)
	return u, ctx
}

func (r *remindShop) scan(t *testing.T) {
	t.Helper()
	scan(t, service.NewDeadlineService(postgres.NewNotificationRepository(r.db), r.clk.Now, false, service.ScanForLetters()))
}

// reminded lists who has a reminder recorded, sent or not.
func (r *remindShop) reminded(t *testing.T) []string {
	t.Helper()
	ids := []string{}
	require.NoError(t, r.db.Raw(`SELECT user_id FROM notifications WHERE kind = 'deadline_soon' ORDER BY user_id`).Scan(&ids).Error)
	return ids
}

func TestRule_NT29_WhoIsReminded(t *testing.T) {
	r := newRemindShop(t)
	yes, _ := r.regular(t)

	off, _ := r.regular(t)
	r.mail.exec(t, `UPDATE users SET notify_deadline = false WHERE id = ?`, off.ID)
	unconfirmed, _ := r.regular(t)
	r.mail.exec(t, `UPDATE users SET email_confirmed_at = NULL WHERE id = ?`, unconfirmed.ID)
	noAddress, _ := r.regular(t)
	r.mail.exec(t, `UPDATE users SET email = NULL, email_confirmed_at = NULL WHERE id = ?`, noAddress.ID)
	suspended, _ := r.regular(t)
	r.mail.exec(t, `UPDATE users SET suspended_at = now() WHERE id = ?`, suspended.ID)
	manager, _ := r.regular(t)
	fixtures.GroupBuyManager(t, r.db, r.gb.ID, manager.ID)
	_, ctx := r.regular(t)
	r.save(t, ctx, r.order(want(r.s, 1)))
	// The creator ordered from the earlier one too.
	r.past.save(t, r.orgCtx, r.past.order(want(r.past.s, 1)))
	r.wants(t, r.org.ID)
	// Somebody who never ordered, and somebody of another creator.
	stranger := fixtures.User(t, r.db, "stranger", user.RoleUser)
	r.wants(t, stranger.ID)
	elsewhere := newShopIn(t, r.db, "elsewhere")
	other, octx := elsewhere.buyer(t)
	elsewhere.save(t, octx, elsewhere.order(want(elsewhere.s, 1)))
	r.wants(t, other.ID)
	r.mail.exec(t, `DELETE FROM notifications`)

	r.scan(t)
	assert.Equal(t, []string{yes.ID}, r.reminded(t))
	var row outboxRow
	require.NoError(t, r.db.Raw(`SELECT * FROM notifications`).Scan(&row).Error)
	assert.Equal(t, r.clk.Now().Add(notify.Delay).Unix(), row.NotBefore.Unix())
}

func TestRule_NT29_OnceInADay(t *testing.T) {
	r := newRemindShop(t)
	r.regular(t)
	r.scan(t)
	require.Len(t, r.reminded(t), 1)
	r.mail.exec(t, `UPDATE notifications SET done_at = ?, outcome = 'sent'`, r.clk.Now())
	r.clk.Advance(23 * time.Hour)
	r.deadlineIn(t, 2*time.Hour)
	r.scan(t)
	assert.Len(t, r.reminded(t), 1)
	r.clk.Advance(time.Hour + time.Second)
	r.deadlineIn(t, 2*time.Hour)
	r.scan(t)
	assert.Len(t, r.reminded(t), 2)
}

// A reminder that never went does not count against the day's one: the
// deadline moved before it was sent, or sending was given up.
func TestRule_NT29_AnUnsentReminderDoesNotBlockTheNext(t *testing.T) {
	for _, outcome := range []notify.Outcome{notify.OutcomeSkipped, notify.OutcomeGaveUp} {
		r := newRemindShop(t)
		r.regular(t)
		r.scan(t)
		require.Len(t, r.reminded(t), 1)
		r.mail.exec(t, `UPDATE notifications SET done_at = ?, outcome = ?`, r.clk.Now(), string(outcome))
		r.clk.Advance(12 * time.Hour)
		r.deadlineIn(t, 24*time.Hour)
		r.scan(t)
		assert.Len(t, r.reminded(t), 2, outcome)
	}
}

// One that is still on its way does count: claimed and not yet finished, so
// that nothing but the day's limit keeps a second row away.
func TestRule_NT29_AWaitingReminderCounts(t *testing.T) {
	r := newRemindShop(t)
	r.regular(t)
	r.scan(t)
	r.mail.exec(t, `UPDATE notifications SET claimed_at = ?, attempts = 1`, r.clk.Now())
	r.clk.Advance(5 * time.Minute)
	r.deadlineIn(t, 3*time.Hour)
	r.scan(t)
	assert.Len(t, r.reminded(t), 1)
}

// A group buy only the signed in see reminds nobody.
func TestRule_NT29_OnlyPublicOnes(t *testing.T) {
	r := newRemindShop(t)
	r.regular(t)
	r.mail.exec(t, `UPDATE group_buys SET visibility = 'signed_in' WHERE id = ?`, r.gb.ID)
	r.scan(t)
	assert.Empty(t, r.reminded(t))
}

func TestRule_NT29_MailOffRemindsNobody(t *testing.T) {
	r := newRemindShop(t)
	r.regular(t)
	scan(t, r.scanner(true))
	assert.Empty(t, r.reminded(t))
}

func TestRule_NT29_Letter(t *testing.T) {
	r := newRemindShop(t)
	u, _ := r.regular(t)
	r.scan(t)
	r.clk.Advance(notify.Delay)
	require.Equal(t, 1, r.mail.send(t))
	m := r.mail.mailer.calls[0]
	assert.Equal(t, "u"+u.ID+"@example.com", m.To)
	assert.Equal(t, "「shop」快截止了", m.Subject)
	assert.Contains(t, m.Body, "這個團購快截止了。")
	assert.Contains(t, m.Body, siteOrigin+"/g/"+r.gb.ID+"\n")
	assert.Contains(t, m.Body, "不想再收到快截止提醒信")
	assert.Contains(t, m.Body, "/deadline")
	assert.NotContains(t, m.Body, "NT$")
	assert.NotContains(t, m.Body, r.org.DisplayName)
	assert.Contains(t, m.ListUnsubscribe, "/deadline")
}

// What has changed by the time the letter would go is not told.
func TestRule_NT29_CheckedWhenSent(t *testing.T) {
	for name, change := range map[string]func(t *testing.T, r *remindShop, u *user.User, ctx context.Context){
		"closed": func(t *testing.T, r *remindShop, _ *user.User, _ context.Context) {
			r.mail.exec(t, `UPDATE group_buys SET status = 'closed' WHERE id = ?`, r.gb.ID)
		},
		"deadline passed": func(t *testing.T, r *remindShop, _ *user.User, _ context.Context) {
			r.clk.Advance(2 * time.Hour)
		},
		"deadline moved": func(t *testing.T, r *remindShop, _ *user.User, _ context.Context) {
			r.deadlineIn(t, 72*time.Hour)
		},
		"deadline removed": func(t *testing.T, r *remindShop, _ *user.User, _ context.Context) {
			r.mail.exec(t, `UPDATE group_buys SET deadline = NULL WHERE id = ?`, r.gb.ID)
		},
		"hidden": func(t *testing.T, r *remindShop, _ *user.User, _ context.Context) {
			r.mail.exec(t, `UPDATE group_buys SET visibility = 'signed_in' WHERE id = ?`, r.gb.ID)
		},
		"ordered": func(t *testing.T, r *remindShop, _ *user.User, ctx context.Context) {
			r.save(t, ctx, r.order(want(r.s, 1)))
		},
		"made a manager": func(t *testing.T, r *remindShop, u *user.User, _ context.Context) {
			fixtures.GroupBuyManager(t, r.db, r.gb.ID, u.ID)
		},
		"switched off": func(t *testing.T, r *remindShop, u *user.User, _ context.Context) {
			r.mail.exec(t, `UPDATE users SET notify_deadline = false WHERE id = ?`, u.ID)
		},
		"another creator": func(t *testing.T, r *remindShop, u *user.User, _ context.Context) {
			next := fixtures.User(t, r.db, "next", user.RoleOrganizer)
			// The member ordered from the new creator too.
			own := newShopIn(t, r.db, "own")
			require.NoError(t, r.db.Exec(`UPDATE group_buys SET creator_id = ? WHERE id = ?`, next.ID, own.gb.ID).Error)
			own.save(t, fixtures.AuthContext(u), own.order(want(own.s, 1)))
			r.mail.exec(t, `DELETE FROM notifications WHERE kind <> 'deadline_soon'`)
			_, err := r.svc.TransferGroupBuy(r.orgCtx, r.gb.ID, next.ID)
			require.NoError(t, err)
			r.mail.exec(t, `DELETE FROM notifications WHERE kind <> 'deadline_soon'`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRemindShop(t)
			u, ctx := r.regular(t)
			r.scan(t)
			require.Len(t, r.reminded(t), 1)
			change(t, r, u, ctx)
			r.mail.exec(t, `DELETE FROM notifications WHERE kind <> 'deadline_soon'`)
			r.clk.Advance(notify.Delay)
			r.mail.send(t)
			assert.Empty(t, r.mail.mailer.calls)
			var outcome string
			require.NoError(t, r.db.Raw(`SELECT outcome FROM notifications`).Scan(&outcome).Error)
			assert.Equal(t, "skipped", outcome)
		})
	}
}

// A new creator takes back only what has not gone: a reminder already sent
// stays sent, and still counts for the day.
func TestRule_NT29_ATransferLeavesSentReminders(t *testing.T) {
	r := newRemindShop(t)
	u, _ := r.regular(t)
	next := fixtures.User(t, r.db, "next", user.RoleOrganizer)
	// The member ordered from the new creator too, so only the day's limit
	// keeps a second reminder away.
	own := newShopIn(t, r.db, "own")
	require.NoError(t, r.db.Exec(`UPDATE group_buys SET creator_id = ? WHERE id = ?`, next.ID, own.gb.ID).Error)
	own.save(t, fixtures.AuthContext(u), own.order(want(own.s, 1)))
	r.mail.exec(t, `DELETE FROM notifications`)
	r.scan(t)
	r.clk.Advance(notify.Delay)
	require.Equal(t, 1, r.mail.send(t))

	_, err := r.svc.TransferGroupBuy(r.orgCtx, r.gb.ID, next.ID)
	require.NoError(t, err)
	var outcomes []string
	require.NoError(t, r.db.Raw(`SELECT outcome FROM notifications WHERE kind = 'deadline_soon'`).Scan(&outcomes).Error)
	assert.Equal(t, []string{"sent"}, outcomes)

	r.clk.Advance(time.Hour)
	r.deadlineIn(t, 3*time.Hour)
	r.scan(t)
	assert.Len(t, r.reminded(t), 1)
}

// Reminders stop at half of the day's letters.
func TestRule_NT29_HalfOfTheDailyLimit(t *testing.T) {
	sh, e := mailShop(t, 100)
	e.confirm(t, sh.org.ID, "org@example.com")
	e.sends(t, "deadline", 50)
	e.exec(t, `INSERT INTO notifications (id, kind, user_id, context_id, subject_id, created_at, not_before)
		VALUES (?, 'deadline_soon', ?, ?, ?, ?, ?)`, uuid.NewString(), sh.org.ID, sh.gb.ID, sh.gb.ID, sh.clk.Now(), sh.clk.Now())
	require.Zero(t, e.send(t))
	row := outbox(t, sh.db)[0]
	assert.Equal(t, []any{"", 0}, []any{row.Outcome, row.Attempts}, "not even claimed")
}

func TestRule_NT29_Event(t *testing.T) {
	e := newRegEnv(t, nil)
	past := e.createEvent(t, nil).Event.ID
	e.putEvent(t, past, lifecycle.Open, nil)
	items := e.eventRow(t, past).Items
	exec := func(sql string, args ...any) { require.NoError(t, e.db.Exec(sql, args...).Error) }
	join := func(wanted bool) (*user.User, context.Context) {
		u, ctx := e.member(t)
		_, _, err := e.events.SaveMyRegistration(ctx, service.SaveMyRegistrationInput{EventID: past,
			Items: []service.RegistrationItemInput{seat(items[0], 1)}, Contact: lineContact, NoticeAgreed: true})
		require.NoError(t, err)
		exec(`UPDATE users SET email = ?, email_confirmed_at = now(), notify_deadline = ? WHERE id = ?`,
			"u"+u.ID+"@example.com", wanted, u.ID)
		return u, ctx
	}
	yes, _ := join(true)
	join(false)
	_, ctx := join(true)
	e.register(t, ctx, seat(e.items[0], 1))
	exec(`DELETE FROM notifications`)
	exec(`UPDATE events SET registration_deadline = ? WHERE id = ?`, e.clk.Now().Add(2*time.Hour), e.evID)
	scan(t, service.NewDeadlineService(postgres.NewNotificationRepository(e.db), e.clk.Now, false, service.ScanForLetters()))
	mail := newMailEnv(t, e.db, e.clk, 0)
	e.clk.Advance(notify.Delay)
	require.Equal(t, 1, mail.send(t))
	m := mail.mailer.calls[0]
	assert.Equal(t, "u"+yes.ID+"@example.com", m.To)
	assert.Contains(t, m.Subject, "快截止了")
	assert.Contains(t, m.Body, "這個活動的報名快截止了。")
	assert.Contains(t, m.Body, siteOrigin+"/e/"+e.evID+"\n")
}

// The switch is off until the person turns it on.
func TestRule_NT29_OffForANewAccount(t *testing.T) {
	r := newRemindShop(t)
	fresh, ctx := r.past.buyer(t)
	r.past.save(t, ctx, r.past.order(want(r.past.s, 1)))
	r.mail.confirm(t, fresh.ID, "fresh@example.com")
	r.scan(t)
	assert.Empty(t, r.reminded(t))
}

// A walk-in of the creator's earlier event is nobody to remind: only those
// who registered themselves are.
func TestRule_NT29_WalkInsDoNotCount(t *testing.T) {
	e := newRegEnv(t, nil)
	past := e.createEvent(t, nil).Event.ID
	e.putEvent(t, past, lifecycle.Open, nil)
	items := e.eventRow(t, past).Items
	_, err := e.events.AddWalkInRegistration(e.orgCtx, past, service.WalkInInput{Name: "walk",
		Items: []service.RegistrationItemInput{seat(items[0], 1)}})
	require.NoError(t, err)
	bystander := fixtures.User(t, e.db, "bystander", user.RoleUser)
	require.NoError(t, e.db.Exec(`UPDATE users SET email = 'b@example.com', email_confirmed_at = now(), notify_deadline = true
		WHERE id = ?`, bystander.ID).Error)
	require.NoError(t, e.db.Exec(`UPDATE events SET registration_deadline = ? WHERE id = ?`, e.clk.Now().Add(2*time.Hour), e.evID).Error)
	assert.Equal(t, 1, scan(t, service.NewDeadlineService(postgres.NewNotificationRepository(e.db), e.clk.Now, false, service.ScanForLetters())))
	var rows int64
	require.NoError(t, e.db.Raw(`SELECT count(*) FROM notifications WHERE kind = 'deadline_soon'`).Scan(&rows).Error)
	assert.Zero(t, rows)
}
