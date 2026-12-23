package service_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// A write committed between two reads of one letter does not show in it: the
// letter is read at one moment, so it cannot put an old payment beside a new
// charge.
func TestRule_NT05_ALetterIsOneMoment(t *testing.T) {
	sh, e := mailShop(t, 0)
	ctx, o := sh.ordered(t)
	e.confirm(t, o.UserID, "member@example.com")
	sh.addPayment(t, ctx, o.ID, cash(sh.payable(t, o.ID)))
	sh.arrive(t, service.SpecLine{SpecID: sh.s.ID, Quantity: 1})
	sh.clk.Advance(notify.Delay)

	var fired atomic.Bool
	require.NoError(t, sh.db.Callback().Query().After("gorm:query").Register("test:mid_letter", func(tx *gorm.DB) {
		if strings.Contains(tx.Statement.SQL.String(), `"payments"`) && fired.CompareAndSwap(false, true) {
			_, err := sh.svc.AddOrderAdjustment(sh.orgCtx, o.ID, "late", 30)
			assert.NoError(t, err)
		}
	}))
	t.Cleanup(func() { _ = sh.db.Callback().Query().Remove("test:mid_letter") })

	require.Equal(t, 1, e.send(t))
	require.True(t, fired.Load(), "the write did not come in the middle")
	assert.NotContains(t, e.mailer.calls[0].Body, "應補")
}

// countedStore counts the reads of an order.
type countedStore struct {
	*postgres.NotificationRepository
	orders atomic.Int32
}

func (c *countedStore) OrderSubject(ctx context.Context, id string) (*groupbuy.GroupBuy, *groupbuy.Order, error) {
	c.orders.Add(1)
	return c.NotificationRepository.OrderSubject(ctx, id)
}

// Two things about one order are told from one reading of it.
func TestRule_NT05_EachSubjectReadOnce(t *testing.T) {
	sh, e := mailShop(t, 0)
	_, o := sh.ordered(t)
	e.confirm(t, o.UserID, "member@example.com")
	_, err := sh.svc.AddOrderAdjustment(sh.orgCtx, o.ID, "包材", 20)
	require.NoError(t, err)
	sh.arrive(t, service.SpecLine{SpecID: sh.s.ID, Quantity: 1})
	sh.clk.Advance(notify.Delay)
	store := &countedStore{NotificationRepository: e.repo}
	svc, err := service.NewMailService(store, e.mailer, sh.clk.Now, siteOrigin, 0)
	require.NoError(t, err)
	n, err := svc.SendDue(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, n)
	assert.EqualValues(t, 1, store.orders.Load())
}

// brokenStore cannot read one order.
type brokenStore struct {
	*postgres.NotificationRepository
	order string
}

func (b brokenStore) OrderSubject(ctx context.Context, id string) (*groupbuy.GroupBuy, *groupbuy.Order, error) {
	if id == b.order {
		return nil, nil, errors.New("scripted")
	}
	return b.NotificationRepository.OrderSubject(ctx, id)
}

// A letter that cannot be written counts once, waits longer each time, is
// given up at the fifth try, and never stops the next one.
func TestRule_NT07_UnwritableLetter(t *testing.T) {
	sh, e := mailShop(t, 0)
	_, o := sh.ordered(t)
	e.confirm(t, o.UserID, "member@example.com")
	sh.arrive(t, service.SpecLine{SpecID: sh.s.ID, Quantity: 1})
	sh.clk.Advance(time.Minute)
	other, _, _ := confirmedPayment(t, sh, e)
	svc, err := service.NewMailService(brokenStore{e.repo, o.ID}, e.mailer, sh.clk.Now, siteOrigin, 0)
	require.NoError(t, err)
	send := func() int {
		t.Helper()
		n, err := svc.SendDue(context.Background())
		require.NoError(t, err)
		return n
	}

	require.Equal(t, 1, send(), "the next letter goes in the same round")
	assert.Equal(t, "sent", rowFor(t, sh, other).Outcome)
	for i, wait := range []time.Duration{5 * time.Minute, 15 * time.Minute, time.Hour, 3 * time.Hour} {
		r := rowFor(t, sh, o.UserID)
		require.Equal(t, []any{"", i + 1}, []any{r.Outcome, r.Attempts})
		assert.Equal(t, sh.clk.Now().Add(wait).Unix(), r.NotBefore.Unix())
		sh.clk.Advance(wait + time.Second) // past the lease too
		require.Zero(t, send())
	}
	r := rowFor(t, sh, o.UserID)
	assert.Equal(t, []any{"gave_up", 5}, []any{r.Outcome, r.Attempts})
}

// A letter reads a payment first and then its order: a charge committed in
// between must not show.
func TestRule_NT05_PaymentsReadInTheSnapshot(t *testing.T) {
	sh, e := mailShop(t, 0)
	ctx, o := sh.ordered(t)
	e.confirm(t, o.UserID, "member@example.com")
	due := sh.payable(t, o.ID)
	v := sh.addPayment(t, ctx, o.ID, cash(1))
	payment := v.Order.Payments[0].ID
	require.NoError(t, sh.db.Exec(`UPDATE payments SET status = 'confirmed', confirmed_at = now()`).Error)
	require.NoError(t, sh.db.Exec(`DELETE FROM notifications`).Error)
	for _, r := range []struct {
		kind    notify.Kind
		subject string
	}{{notify.KindPaymentConfirmed, payment}, {notify.KindAmountDueReminder, o.ID}} {
		id, err := uuid.NewV7()
		require.NoError(t, err)
		e.exec(t, `INSERT INTO notifications (id, kind, user_id, context_id, subject_id, created_at, not_before)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, id.String(), string(r.kind), o.UserID, o.ID, r.subject, sh.clk.Now(), sh.clk.Now())
	}

	var fired atomic.Bool
	require.NoError(t, sh.db.Callback().Row().After("gorm:row").Register("test:between", func(tx *gorm.DB) {
		if strings.Contains(tx.Statement.SQL.String(), "coalesce(o.user_id, r.user_id)") && fired.CompareAndSwap(false, true) {
			_, err := sh.svc.AddOrderAdjustment(sh.orgCtx, o.ID, "late", 30)
			assert.NoError(t, err)
		}
	}))
	t.Cleanup(func() { _ = sh.db.Callback().Row().Remove("test:between") })

	require.Equal(t, 1, e.send(t))
	require.True(t, fired.Load(), "the write did not come in the middle")
	body := e.mailer.calls[0].Body
	t.Log(body)
	assert.Contains(t, body, "付款已確認")
	assert.Contains(t, body, fmt.Sprintf("目前應補 %s。", twdOf(due-1)))
	assert.NotContains(t, body, twdOf(due+29))
}

// runStore changes something once the run of a letter has been read.
type runStore struct {
	*postgres.NotificationRepository
	after func()
}

func (s *runStore) RunSubject(ctx context.Context, id string) (*groupbuy.GroupBuy, *event.Event, error) {
	gb, ev, err := s.NotificationRepository.RunSubject(ctx, id)
	if f := s.after; f != nil {
		s.after = nil
		f()
	}
	return gb, ev, err
}

// The number of waiting payments is of the same moment as the rest.
func TestRule_NT05_PendingCountReadInTheSnapshot(t *testing.T) {
	sh, e := mailShop(t, 0)
	e.confirm(t, sh.org.ID, "org@example.com")
	ctx, o := sh.ordered(t)
	sh.addPayment(t, ctx, o.ID, cash(1))
	require.NoError(t, sh.db.Exec(`DELETE FROM notifications`).Error)
	for _, kind := range []notify.Kind{notify.KindMadeCreator, notify.KindPaymentReported} {
		id, err := uuid.NewV7() // read in this order
		require.NoError(t, err)
		e.exec(t, `INSERT INTO notifications (id, kind, user_id, context_id, subject_id, created_at, not_before)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, id.String(), string(kind), sh.org.ID, sh.gb.ID, sh.gb.ID, sh.clk.Now(), sh.clk.Now())
	}
	st := &runStore{NotificationRepository: e.repo, after: func() { sh.addPayment(t, ctx, o.ID, cash(1)) }}
	svc, err := service.NewMailService(st, e.mailer, sh.clk.Now, siteOrigin, 0)
	require.NoError(t, err)
	_, err = svc.SendDue(context.Background())
	require.NoError(t, err)
	require.Nil(t, st.after, "the report did not come in the middle")
	assert.Contains(t, e.mailer.calls[0].Body, "有 1 筆付款待確認")
}

// countedRegistrations counts the reads of a registration.
type countedRegistrations struct {
	*postgres.NotificationRepository
	n int
}

func (c *countedRegistrations) RegistrationSubject(ctx context.Context, id string) (*event.Event, *event.Registration, error) {
	c.n++
	return c.NotificationRepository.RegistrationSubject(ctx, id)
}

func TestRule_NT05_RegistrationReadOnce(t *testing.T) {
	ev := newRegEnv(t, nil).mailing()
	e := newMailEnv(t, ev.db, ev.clk, 0)
	u, ctx := ev.member(t)
	e.confirm(t, u.ID, "member@example.com")
	reg := ev.register(t, ctx, seat(ev.items[0], 1)).Registration.ID
	for _, kind := range []notify.Kind{notify.KindAmountDue, notify.KindAmountDueReminder} {
		e.exec(t, `INSERT INTO notifications (id, kind, user_id, context_id, subject_id, created_at, not_before)
			VALUES (?, ?, ?, ?, ?, ?, ?)`, uuid.NewString(), string(kind), u.ID, reg, reg, ev.clk.Now(), ev.clk.Now())
	}
	st := &countedRegistrations{NotificationRepository: e.repo}
	svc, err := service.NewMailService(st, e.mailer, ev.clk.Now, siteOrigin, 0)
	require.NoError(t, err)
	n, err := svc.SendDue(context.Background())
	require.NoError(t, err)
	require.Equal(t, 1, n)
	assert.Equal(t, 1, st.n)
}
