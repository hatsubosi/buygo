package service_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// letterShop is a mailing shop that takes proposals, its sending loop, and a
// buyer with a confirmed address.
func letterShop(t *testing.T) (*shop, *mailEnv) {
	t.Helper()
	sh := proxyOpen(t).mailing()
	return sh, newMailEnv(t, sh.db, sh.clk, 0)
}

func (e *mailEnv) proposer(t *testing.T, sh *shop) (string, context.Context) {
	t.Helper()
	u, ctx := sh.buyer(t)
	e.confirm(t, u.ID, "p"+u.ID+"@example.com")
	return u.ID, ctx
}

// secretThing is proposed for 500 each; nothing of its text may be mailed.
func (sh *shop) secretThing(t *testing.T, ctx context.Context) *groupbuy.Proposal {
	t.Helper()
	return sh.mustPropose(t, ctx, func(in *service.ProposeInput) {
		in.Proposal.Name, in.Proposal.URL = "SecretName", "https://example.com/secret"
		in.Proposal.Note, in.Proposal.PriceOriginal, in.Proposal.Quantity = "secret note", "2000", 2
	})
}

func (sh *shop) reject(t *testing.T, p *groupbuy.Proposal) {
	t.Helper()
	_, err := sh.svc.RejectProposal(sh.orgCtx, p.ID, p.Version, "SecretReason")
	require.NoError(t, err)
}

// dropLine takes the buyer's only line off, which cancels the order.
func (sh *shop) dropLine(t *testing.T, ctx context.Context, specID string) {
	t.Helper()
	_, cancelled, err := sh.svc.SaveMyOrder(ctx, sh.order(service.DesiredQuantity{SpecID: specID, Quantity: 0}))
	require.NoError(t, err)
	require.True(t, cancelled)
}

func (e *mailEnv) footer(t *testing.T, userID string) string {
	t.Helper()
	var token string
	require.NoError(t, e.db.Raw(`SELECT unsubscribe_token FROM users WHERE id = ?`, userID).Scan(&token).Error)
	require.NotEmpty(t, token)
	return "--\n不想再收到訂單、報名與經營的通知信，請打開：\n" + siteOrigin + "/notifications/off/" + token + "/activity\n"
}

// letters is what was sent, by subject.
func (e *mailEnv) letters() map[string]notify.Message {
	e.mailer.mu.Lock()
	defer e.mailer.mu.Unlock()
	out := map[string]notify.Message{}
	for _, m := range e.mailer.calls {
		out[m.Subject] = m
	}
	return out
}

const (
	acceptedSubject = "「shop」提出的商品已接受"
	acceptedLine    = "主辦人接受了你提出的商品，已經加進你的訂單。"
	rejectedSubject = "「shop」提出的商品沒有被接受"
	rejectedLine    = "你提出的商品有沒被接受的，詳情請到網站查看。"
)

func TestRule_PX35_LettersForDecisions(t *testing.T) {
	t.Run("accept and reject", func(t *testing.T) {
		sh, e := letterShop(t)
		u, ctx := e.proposer(t, sh)
		p, q := sh.secretThing(t, ctx), sh.secretThing(t, ctx)
		assert.Empty(t, outbox(t, sh.db), "proposing tells nobody")
		_, err := sh.svc.UpdateMyProposal(ctx, p.ID, edited())
		require.NoError(t, err)
		gone := sh.secretThing(t, ctx)
		require.NoError(t, sh.svc.WithdrawMyProposal(ctx, gone.ID))
		assert.Empty(t, outbox(t, sh.db), "nor editing and withdrawing")

		p.Version++
		_, v := sh.accept(t, p)
		sh.reject(t, q)
		now := sh.clk.Now()
		rows := outbox(t, sh.db)
		require.Len(t, rows, 2, "no amount_due beside them")
		for i, want := range []outboxRow{
			{Kind: "proposal_accepted", UserID: u, ContextID: v.Order.ID, SubjectID: p.ID},
			{Kind: "proposal_rejected", UserID: u, ContextID: sh.gb.ID, SubjectID: q.ID},
		} {
			assert.True(t, rows[i].CreatedAt.Equal(now) && rows[i].NotBefore.Equal(now.Add(notify.Delay)), "%+v", rows[i])
			rows[i].CreatedAt, rows[i].NotBefore = want.CreatedAt, want.NotBefore
			assert.Equal(t, want, rows[i])
		}
	})
	t.Run("one's own", func(t *testing.T) {
		sh, _ := letterShop(t)
		sh.accept(t, sh.secretThing(t, sh.orgCtx))
		sh.reject(t, sh.secretThing(t, sh.orgCtx))
		assert.Empty(t, outbox(t, sh.db))
	})
	t.Run("mail off", func(t *testing.T) {
		sh := proxyOpen(t)
		_, ctx := sh.buyer(t)
		sh.accept(t, sh.secretThing(t, ctx))
		sh.reject(t, sh.secretThing(t, ctx))
		assert.Empty(t, outbox(t, sh.db))
	})
	t.Run("what does not commit tells nobody", func(t *testing.T) {
		sh, e := letterShop(t)
		_, ctx := e.proposer(t, sh)
		p := sh.secretThing(t, ctx)
		sh.exec(t, `CREATE FUNCTION refuse_commit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'no'; END $$`)
		sh.exec(t, `CREATE CONSTRAINT TRIGGER refuse_commit AFTER UPDATE ON proposals DEFERRABLE INITIALLY DEFERRED
			FOR EACH ROW EXECUTE FUNCTION refuse_commit()`)
		t.Cleanup(func() {
			_ = sh.db.Exec(`DROP TRIGGER refuse_commit ON proposals`).Error
			_ = sh.db.Exec(`DROP FUNCTION refuse_commit()`).Error
		})
		_, _, err := sh.svc.AcceptProposal(sh.orgCtx, accepting(p))
		require.Error(t, err)
		_, err = sh.svc.RejectProposal(sh.orgCtx, p.ID, p.Version, "")
		require.Error(t, err)
		assert.Empty(t, outbox(t, sh.db))
	})
	// The letter is written with the decision, not after it: refusing the row
	// refuses the decision.
	t.Run("the row is part of the decision", func(t *testing.T) {
		sh, e := letterShop(t)
		_, ctx := e.proposer(t, sh)
		p := sh.secretThing(t, ctx)
		sh.exec(t, `ALTER TABLE notifications ADD CONSTRAINT refuse CHECK (kind NOT LIKE 'proposal%') NOT VALID`)
		t.Cleanup(func() { _ = sh.db.Exec(`ALTER TABLE notifications DROP CONSTRAINT refuse`).Error })
		_, _, err := sh.svc.AcceptProposal(sh.orgCtx, accepting(p))
		require.Error(t, err)
		_, err = sh.svc.RejectProposal(sh.orgCtx, p.ID, p.Version, "")
		require.Error(t, err)
		var pending int
		require.NoError(t, sh.db.Raw(`SELECT count(*) FROM proposals WHERE status = 'pending'`).Scan(&pending).Error)
		assert.Equal(t, 1, pending)
	})
}

func TestRule_PX35_OneLetterPerDecisionWhenAcceptedTwiceAtOnce(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	sh, e := letterShop(t)
	_, ctx := e.proposer(t, sh)
	for i := range 50 {
		p := sh.secretThing(t, ctx)
		var errs [2]error
		var wg sync.WaitGroup
		for j := range errs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, _, errs[j] = sh.svc.AcceptProposal(sh.orgCtx, accepting(p))
			}()
		}
		wg.Wait()
		require.True(t, (errs[0] == nil) != (errs[1] == nil), "round %d: %v / %v", i, errs[0], errs[1])
		var n int
		require.NoError(t, sh.db.Raw(`SELECT count(*) FROM notifications WHERE subject_id = ?`, p.ID).Scan(&n).Error)
		require.Equal(t, 1, n, "round %d", i)
		sh.exec(t, `UPDATE proposals SET status = 'rejected', product_id = NULL WHERE id = ?`, p.ID)
	}
}

func TestRule_PX35_LetterTexts(t *testing.T) {
	t.Run("two accepted make one letter", func(t *testing.T) {
		sh, e := letterShop(t)
		u, ctx := e.proposer(t, sh)
		_, v := sh.accept(t, sh.secretThing(t, ctx))
		sh.accept(t, sh.secretThing(t, ctx))
		sh.clk.Advance(notify.Delay)
		require.Equal(t, 1, e.send(t))
		m := e.letters()[acceptedSubject]
		assert.Equal(t, "「shop」\n\n"+acceptedLine+"\n目前應補 NT$2,000。付完請到網站回報。\n\n"+
			siteOrigin+"/g/"+sh.gb.ID+"/order\n\n"+e.footer(t, u), m.Body, "order %s", v.Order.ID)
		assert.Contains(t, m.ListUnsubscribe, "/activity")
	})
	t.Run("two rejected make one letter", func(t *testing.T) {
		sh, e := letterShop(t)
		u, ctx := e.proposer(t, sh)
		sh.reject(t, sh.secretThing(t, ctx))
		sh.reject(t, sh.secretThing(t, ctx))
		sh.clk.Advance(notify.Delay)
		require.Equal(t, 1, e.send(t))
		assert.Equal(t, "「shop」\n\n"+rejectedLine+"\n\n"+siteOrigin+"/g/"+sh.gb.ID+"/proposals\n\n"+e.footer(t, u),
			e.letters()[rejectedSubject].Body)
	})
	// An accepted one is told with the order, a rejected one with the group
	// buy (PX-35).
	t.Run("one of each makes two", func(t *testing.T) {
		sh, e := letterShop(t)
		_, ctx := e.proposer(t, sh)
		sh.accept(t, sh.secretThing(t, ctx))
		sh.reject(t, sh.secretThing(t, ctx))
		sh.clk.Advance(notify.Delay)
		require.Equal(t, 2, e.send(t))
		assert.Len(t, e.letters(), 2)
		assert.Contains(t, e.letters(), acceptedSubject)
		assert.Contains(t, e.letters(), rejectedSubject)
	})
	// Money is asked for only when the home page asks for it.
	t.Run("paid at delivery", func(t *testing.T) {
		sh, e := letterShop(t)
		u, ctx := e.proposer(t, sh)
		sh.exec(t, `UPDATE group_buys SET payment_timing = 'at_delivery' WHERE id = ?`, sh.gb.ID)
		sh.accept(t, sh.secretThing(t, ctx))
		sh.clk.Advance(notify.Delay)
		require.Equal(t, 1, e.send(t))
		assert.Equal(t, "「shop」\n\n"+acceptedLine+"\n\n"+siteOrigin+"/g/"+sh.gb.ID+"/order\n\n"+e.footer(t, u),
			e.letters()[acceptedSubject].Body)
	})
}

// The letter about a rejection is under the same switch as the one about an
// acceptance: its unsubscribe link is the activity one.
func TestRule_PX35_RejectedLetterIsAnActivityLetter(t *testing.T) {
	sh, e := letterShop(t)
	_, ctx := e.proposer(t, sh)
	sh.reject(t, sh.secretThing(t, ctx))
	sh.clk.Advance(notify.Delay)
	require.Equal(t, 1, e.send(t))
	assert.Contains(t, e.letters()[rejectedSubject].ListUnsubscribe, "/activity")
}

func TestRule_PX35_LetterRechecks(t *testing.T) {
	// decided is one decision waiting to be mailed.
	type decided struct {
		sh   *shop
		e    *mailEnv
		u    string
		ctx  context.Context
		p    *groupbuy.Proposal
		spec string
	}
	setup := func(t *testing.T, accept bool) decided {
		sh, e := letterShop(t)
		u, ctx := e.proposer(t, sh)
		d := decided{sh: sh, e: e, u: u, ctx: ctx, p: sh.secretThing(t, ctx)}
		if accept {
			_, v := sh.accept(t, d.p)
			d.spec = v.Order.Items[0].SpecID
		} else {
			sh.reject(t, d.p)
		}
		sh.clk.Advance(notify.Delay)
		return d
	}
	sent := func(t *testing.T, d decided, want int) {
		t.Helper()
		assert.Equal(t, want, d.e.send(t))
		var outcome string
		require.NoError(t, d.sh.db.Raw(`SELECT coalesce(outcome, '') FROM notifications`).Scan(&outcome).Error)
		assert.Equal(t, []string{"skipped", "sent"}[want], outcome)
	}
	type change struct {
		name string
		do   func(t *testing.T, d decided)
	}
	exec := func(sql string, id func(d decided) string) func(*testing.T, decided) {
		return func(t *testing.T, d decided) { d.sh.exec(t, sql, id(d)) }
	}
	gbID := func(d decided) string { return d.sh.gb.ID }
	proposalID := func(d decided) string { return d.p.ID }
	userID := func(d decided) string { return d.u }
	common := []change{
		{"the group buy is a draft", exec(`UPDATE group_buys SET status = 'draft' WHERE id = ?`, gbID)},
		{"the group buy is archived", exec(`UPDATE group_buys SET status = 'archived', archived_at = now() WHERE id = ?`, gbID)},
		{"the proposal is gone", exec(`DELETE FROM proposals WHERE id = ?`, proposalID)},
		{"the proposal is someone else's", func(t *testing.T, d decided) {
			other, _ := d.sh.buyer(t)
			d.sh.exec(t, `UPDATE proposals SET user_id = ? WHERE id = ?`, other.ID, d.p.ID)
		}},
		{"the proposal waits again", exec(`UPDATE proposals SET status = 'pending', reject_reason = NULL,
			product_id = NULL, decided_by = NULL, decided_at = NULL WHERE id = ?`, proposalID)},
		{"the recipient is deleted", exec(`UPDATE users SET deleted_at = now(), email = NULL, email_confirmed_at = NULL,
			notify_activity = false, notify_deadline = false, unsubscribe_token = NULL WHERE id = ?`, userID)},
		{"the recipient is suspended", exec(`UPDATE users SET suspended_at = now() WHERE id = ?`, userID)},
		{"the address is not confirmed", exec(`UPDATE users SET email_confirmed_at = NULL WHERE id = ?`, userID)},
		{"the switch is off", exec(`UPDATE users SET notify_activity = false WHERE id = ?`, userID)},
	}
	accepted := append([]change{
		{"the line is gone, the order stays", func(t *testing.T, d decided) {
			d.sh.save(t, d.ctx, d.sh.order(want(d.sh.s, 1)))
			d.sh.save(t, d.ctx, d.sh.order(service.DesiredQuantity{SpecID: d.spec, Quantity: 0}))
		}},
		{"the line is gone", func(t *testing.T, d decided) {
			d.sh.dropLine(t, d.ctx, d.spec)
		}},
		{"the order was made again without it", func(t *testing.T, d decided) {
			d.sh.dropLine(t, d.ctx, d.spec)
			d.sh.save(t, d.ctx, d.sh.order(want(d.sh.s, 1)))
		}},
	}, common...)
	for name, kind := range map[string]struct {
		accept  bool
		changes []change
	}{"accepted": {true, accepted}, "rejected": {false, common}} {
		t.Run(name, func(t *testing.T) {
			t.Run("unchanged", func(t *testing.T) { sent(t, setup(t, kind.accept), 1) })
			t.Run("the group buy closed", func(t *testing.T) {
				d := setup(t, kind.accept)
				d.sh.exec(t, `UPDATE group_buys SET status = 'closed' WHERE id = ?`, d.sh.gb.ID)
				sent(t, d, 1)
			})
			t.Run("the deadline switch is off", func(t *testing.T) {
				d := setup(t, kind.accept)
				d.sh.exec(t, `UPDATE users SET notify_deadline = false WHERE id = ?`, d.u)
				sent(t, d, 1)
			})
			for _, c := range kind.changes {
				t.Run(c.name, func(t *testing.T) {
					d := setup(t, kind.accept)
					c.do(t, d)
					sent(t, d, 0)
				})
			}
		})
	}
}

// Clearing and deletion take rows of the new kinds as they take any other.
func TestRule_PX35_LettersAreClearedLikeTheOthers(t *testing.T) {
	count := func(t *testing.T, sh *shop) int {
		return sh.scalar(t, `SELECT count(*) FROM notifications WHERE kind LIKE 'proposal%'`)
	}
	t.Run("the 90 days and the 30 days", func(t *testing.T) {
		sh, e := letterShop(t)
		_, ctx := e.proposer(t, sh)
		sh.accept(t, sh.secretThing(t, ctx))
		sh.reject(t, sh.secretThing(t, ctx))
		sh.to(t, groupbuy.GroupBuyStatusEnded)
		sh.to(t, groupbuy.GroupBuyStatusArchived)
		sh.clk.Advance(keepFor)
		assert.EqualValues(t, 1, sh.clear(t))
		assert.Equal(t, 2, count(t, sh), "unfinished rows are the loop's to end")
		assert.Zero(t, e.send(t))
		sh.clk.Advance(31 * 24 * time.Hour)
		_, err := e.repo.Purge(context.Background(), sh.clk.Now())
		require.NoError(t, err)
		assert.Zero(t, count(t, sh))
	})
	t.Run("delete me", func(t *testing.T) {
		e := newAccEnv(t)
		e.exec(t, `UPDATE group_buys SET proposals_open = true WHERE id = ?`, e.gb.ID)
		e.mailing()
		me, ctx := e.buyer(t)
		other, otherCtx := e.buyer(t)
		e.reject(t, e.secretThing(t, ctx))
		e.reject(t, e.secretThing(t, otherCtx))
		require.Equal(t, 2, count(t, e.shop))
		require.NoError(t, e.accounts.DeleteMe(ctx, me.DisplayName))
		assert.Equal(t, []string{other.ID}, told(t, e.db, notify.KindProposalRejected))
	})
}
