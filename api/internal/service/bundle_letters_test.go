package service_test

import (
	"context"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

const (
	settledSubject = "「shop」有子項目歸到你名下"
	ownerSubject   = "「shop」你是一套套組的主人"

	appointedLine = "主辦人請你當第 1 套的主人。"
	willFallLine  = "截止時沒有人認領的子項目會歸你，也由你付這部分的錢。"
	nameShownLine = "登入而且看得到這個團購的人，會看到你是主人。"
	whichLine     = "是哪幾套，登入後在「我的訂單」看得到。"
)

// bundleRows is the outbox's rows of the two bundle letters, without times.
func (sh *shop) bundleRows(t *testing.T) []string {
	t.Helper()
	out := []string{}
	require.NoError(t, sh.db.Raw(`SELECT concat(kind, ' ', user_id, ' ', context_id, ' ', subject_id)
		FROM notifications WHERE kind IN ('bundle_settled', 'bundle_owner') ORDER BY 1`).Scan(&out).Error)
	return out
}

func (sh *shop) orderID(t *testing.T, userID string) string {
	t.Helper()
	var id string
	require.NoError(t, sh.db.Raw(`SELECT id FROM orders WHERE group_buy_id = ? AND user_id = ?`, sh.gb.ID, userID).Scan(&id).Error)
	require.NotEmpty(t, id)
	return id
}

func bundleRow(t *testing.T, sh *shop, kind, userID, bundle string) string {
	t.Helper()
	return kind + " " + userID + " " + sh.orderID(t, userID) + " " + bundle
}

// mailedFigures is the figures in a shop that sends mail, with a sending loop.
func mailedFigures(t *testing.T, opts ...shopOption) (*figures, *mailEnv) {
	t.Helper()
	f := newFigures(t, nil, opts...)
	f.mailing()
	return f, newMailEnv(t, f.db, f.clk, 0)
}

// appoint has the manager open a box of the product for a member.
func (sh *shop) appoint(t *testing.T, productID, userID string) string {
	t.Helper()
	id := uuid.NewString()
	_, err := sh.svc.OpenBundle(sh.orgCtx, service.OpenBundleInput{ID: id, ProductID: productID, UserID: userID, Contact: &lineContact})
	require.NoError(t, err)
	return id
}

// one waits out the delay and returns the one letter of the round.
func (e *mailEnv) one(t *testing.T) notify.Message {
	t.Helper()
	e.clk.Advance(notify.Delay)
	before := len(e.mailer.calls)
	require.Equal(t, 1, e.send(t))
	return e.mailer.calls[before]
}

func (e *mailEnv) body(t *testing.T, sh *shop, userID string, lines ...string) string {
	t.Helper()
	out := "「shop」\n\n"
	for _, l := range lines {
		out += l + "\n"
	}
	return out + "\n" + siteOrigin + "/g/" + sh.gb.ID + "/order\n\n" + e.footer(t, userID)
}

func TestRule_BD47_LetterWhenPiecesFall(t *testing.T) {
	t.Run("the job", func(t *testing.T) {
		f, e := mailedFigures(t)
		e.confirm(t, f.owner, "mei@example.com")
		f.passDeadline(t)
		require.Equal(t, 1, f.job(t))
		assert.Equal(t, []string{bundleRow(t, f.shop, "bundle_settled", f.owner, f.id)}, f.bundleRows(t))
		assert.Len(t, outbox(t, f.db), 1, "no amount_due beside it")

		m := e.one(t)
		assert.Equal(t, settledSubject, m.Subject)
		assert.Equal(t, e.body(t, f.shop, f.owner,
			"你當主人的第 1 套有 3 個子項目沒有人認領，已經歸你，共 NT$660。",
			"目前應補 NT$1,100。付完請到網站回報。"), m.Body)
	})
	t.Run("all claimed", func(t *testing.T) {
		f, _ := mailedFigures(t)
		f.save(t, f.otherC, f.order(claim(f.id, f.s[2], 1), claim(f.id, f.s[3], 1), claim(f.id, f.s[4], 1),
			claim(f.id, f.s[5], 1), claim(f.id, f.s[6], 1), claim(f.id, f.s[7], 1), claim(f.id, f.s[8], 1),
			claim(f.id, f.s[9], 1), claim(f.id, f.s[10], 1), claim(f.id, f.s[11], 1)))
		f.passDeadline(t)
		require.Equal(t, 1, f.job(t))
		assert.Empty(t, f.bundleRows(t))
	})
	t.Run("the manager is the owner", func(t *testing.T) {
		for name, c := range map[string]struct {
			// mine is the box the manager is the owner of.
			settle func(t *testing.T, f *figures, mine string)
			told   bool
		}{
			"archives by hand": {func(t *testing.T, f *figures, _ string) { f.to(t, groupbuy.GroupBuyStatusArchived) }, false},
			"closes by hand":   {func(t *testing.T, f *figures, _ string) { f.to(t, groupbuy.GroupBuyStatusEnded) }, false},
			"the job":          {func(t *testing.T, f *figures, _ string) { f.passDeadline(t); f.job(t) }, true},
			"a late write of theirs": {func(t *testing.T, f *figures, _ string) {
				cost := f.cost(t)
				f.passDeadline(t)
				require.NoError(t, f.confirm(cost)())
			}, true},
			"orders both early": {func(t *testing.T, f *figures, mine string) {
				theirs, own := f.seen(), f.previewOwner(t, mine, f.other).Seen
				_, err := f.svc.AdvanceBundles(f.orgCtx, service.AdvanceBundlesInput{GroupBuyID: f.gb.ID, From: unordered, To: ordered,
					Bundles: []service.BundleAdvance{{BundleID: f.id, Seen: theirs}, {BundleID: mine, Seen: own}}})
				require.NoError(t, err)
				require.NotEmpty(t, f.fallen(t, mine), "pieces fell to the manager")
			}, false},
		} {
			t.Run(name, func(t *testing.T) {
				f, _ := mailedFigures(t)
				mine := f.appoint(t, f.p.ID, f.org.ID)
				c.settle(t, f, mine)
				var want []string
				want = append(want, bundleRow(t, f.shop, "bundle_settled", f.owner, f.id))
				if c.told {
					want = append(want, bundleRow(t, f.shop, "bundle_settled", f.org.ID, mine))
				}
				assert.ElementsMatch(t, want, f.bundleRows(t))
			})
		}
	})
}

// The letter's count, amount and payable are what they are when it is sent,
// not when the row was recorded.
func TestRule_BD47_LetterSaysWhatHasFallenWhenSent(t *testing.T) {
	f, e := mailedFigures(t)
	e.confirm(t, f.owner, "mei@example.com")
	f.passDeadline(t)
	require.Equal(t, 1, f.job(t))
	require.Equal(t, []string{bundleRow(t, f.shop, "bundle_settled", f.owner, f.id)}, f.bundleRows(t))
	_, err := f.moveItem(f.previewedMove(t, f.lineOf(t, f.owner, f.id, f.s[9]), f.other, 1))
	require.NoError(t, err)

	m := e.one(t)
	assert.Equal(t, settledSubject, m.Subject)
	assert.Equal(t, e.body(t, f.shop, f.owner,
		"你當主人的第 1 套有 2 個子項目沒有人認領，已經歸你，共 NT$440。",
		"目前應補 NT$880。付完請到網站回報。"), m.Body)
}

func TestRule_BD47_LetterRechecks(t *testing.T) {
	settle := func(t *testing.T, f *figures) { f.passDeadline(t); f.job(t) }
	appointed := func(t *testing.T, f *figures) {
		f.changeTo(t, f.other, false)
	}
	gone := func(t *testing.T, f *figures) {
		f.exec(t, `DELETE FROM order_items WHERE bundle_id = ?`, f.id)
		f.exec(t, `DELETE FROM bundles WHERE id = ?`, f.id)
	}
	for name, c := range map[string]struct {
		record  func(*testing.T, *figures)
		then    func(*testing.T, *figures)
		to      func(*figures) string
		letters int
	}{
		"settled, unchanged":     {settle, func(*testing.T, *figures) {}, ownerOf, 1},
		"settled, taken back":    {settle, func(t *testing.T, f *figures) { f.reopen(t) }, ownerOf, 0},
		"settled, another owner": {settle, func(t *testing.T, f *figures) { f.changeTo(t, f.other, true) }, ownerOf, 0},
		"settled, failed": {settle, func(t *testing.T, f *figures) {
			_, err := f.failBundle(f.id, false)
			require.NoError(t, err)
		}, ownerOf, 0},
		"settled, archived":  {settle, func(t *testing.T, f *figures) { f.to(t, groupbuy.GroupBuyStatusArchived) }, ownerOf, 0},
		"settled, a draft":   {settle, func(t *testing.T, f *figures) { f.exec(t, `UPDATE group_buys SET status = 'draft'`) }, ownerOf, 0},
		"settled, gone":      {settle, gone, ownerOf, 0},
		"settled, no longer": {settle, func(t *testing.T, f *figures) { f.exec(t, `UPDATE bundles SET settled_at = NULL`) }, ownerOf, 0},
		"settled, nothing fallen left": {settle, func(t *testing.T, f *figures) {
			f.exec(t, `DELETE FROM order_items WHERE bundle_id = ? AND bundle_fallback`, f.id)
		}, ownerOf, 0},
		"appointed, unchanged":     {appointed, func(*testing.T, *figures) {}, otherOf, 1},
		"appointed, another owner": {appointed, func(t *testing.T, f *figures) { f.changeTo(t, f.owner, false) }, otherOf, 0},
		"appointed, failed": {appointed, func(t *testing.T, f *figures) {
			_, err := f.failBundle(f.id, false)
			require.NoError(t, err)
		}, otherOf, 0},
		"appointed, archived": {appointed, func(t *testing.T, f *figures) { f.to(t, groupbuy.GroupBuyStatusArchived) }, otherOf, 0},
		"appointed, a draft":  {appointed, func(t *testing.T, f *figures) { f.exec(t, `UPDATE group_buys SET status = 'draft'`) }, otherOf, 0},
		"appointed, gone":     {appointed, gone, otherOf, 0},
		"appointed, suspended": {appointed, func(t *testing.T, f *figures) {
			f.exec(t, `UPDATE users SET suspended_at = now() WHERE id = ?`, f.other)
		}, otherOf, 0},
	} {
		t.Run(name, func(t *testing.T) {
			f, e := mailedFigures(t)
			e.confirm(t, c.to(f), "one@example.com")
			c.record(t, f)
			require.NotEmpty(t, f.bundleRows(t))
			c.then(t, f)
			e.clk.Advance(notify.Delay)
			assert.Equal(t, c.letters, e.send(t))
		})
	}
}

func ownerOf(f *figures) string { return f.owner }
func otherOf(f *figures) string { return f.other }

func (f *figures) changeTo(t *testing.T, userID string, settled bool) {
	t.Helper()
	p := f.previewOwner(t, f.id, userID)
	require.Equal(t, settled, p.Seen.Settled)
	_, err := f.changeOwner(asPreviewed(p, userID))
	require.NoError(t, err)
}

func TestRule_BD47_TwoFirstBundlesInOneLetter(t *testing.T) {
	f, e := mailedFigures(t)
	e.confirm(t, f.owner, "mei@example.com")
	second, err := f.svc.AddProduct(f.orgCtx, f.gb.ID, figureBox())
	require.NoError(t, err)
	g := &figures{shop: f.shop, p: second, s: second.Specs, owner: f.owner, ownerC: f.ownerC, other: f.other, otherC: f.otherC}
	g.id = g.open(t)
	f.passDeadline(t)
	require.Equal(t, 2, f.job(t))

	m := e.one(t)
	assert.Equal(t, settledSubject, m.Subject)
	assert.Equal(t, e.body(t, f.shop, f.owner,
		"你當主人的套組裡，有 2 套共 6 個子項目沒有人認領，已經歸你，共 NT$1,320。",
		whichLine,
		"目前應補 NT$2,200。付完請到網站回報。"), m.Body)
}

// With the whole order converted once, the amount is what those lines add to
// the whole order, not a sum of bundles converted one by one.
func TestRule_BD47_WholeOrderSettle(t *testing.T) {
	f, e := mailedFigures(t, withPricing(groupbuy.PricingModeWholeOrder))
	f.settings(t, withPricing(groupbuy.PricingModeWholeOrder), func(in *service.GroupBuySettingsInput) { in.ExchangeRate = "0.2139" })
	e.confirm(t, f.owner, "mei@example.com")
	second, err := f.svc.AddProduct(f.orgCtx, f.gb.ID, figureBox())
	require.NoError(t, err)
	g := &figures{shop: f.shop, p: second, s: second.Specs, owner: f.owner, ownerC: f.ownerC, other: f.other, otherC: f.otherC}
	g.id = g.open(t)
	claimed := f.memberOwes(t, f.ownerC)
	f.passDeadline(t)
	require.Equal(t, 2, f.job(t))
	all := f.memberOwes(t, f.ownerC)

	// Each box's three pieces alone convert to another sum.
	m := e.one(t)
	assert.Contains(t, m.Body, "有 2 套共 6 個子項目沒有人認領，已經歸你，共 "+twdOf(all-claimed)+"。\n")
	assert.Contains(t, m.Body, "目前應補 "+twdOf(all)+"。")
}

func TestRule_BD47_OwnerAndSettledSayItOnce(t *testing.T) {
	f, e := mailedFigures(t)
	u, _ := f.buyer(t)
	e.confirm(t, u.ID, "new@example.com")
	mine := f.appoint(t, f.p.ID, u.ID)
	f.passDeadline(t)
	require.Equal(t, 2, f.job(t))
	require.Contains(t, f.bundleRows(t), bundleRow(t, f.shop, "bundle_owner", u.ID, mine))
	require.Contains(t, f.bundleRows(t), bundleRow(t, f.shop, "bundle_settled", u.ID, mine))

	m := e.one(t)
	assert.Equal(t, settledSubject, m.Subject)
	assert.Equal(t, e.body(t, f.shop, u.ID,
		"主辦人請你當第 2 套的主人。這一套有 12 個子項目沒有人認領，已經歸你，共 NT$2,640。",
		nameShownLine,
		"目前應補 NT$2,640。付完請到網站回報。"), m.Body)
	var open int
	require.NoError(t, f.db.Raw(`SELECT count(*) FROM notifications WHERE user_id = ? AND done_at IS NULL`, u.ID).Scan(&open).Error)
	assert.Zero(t, open, "both rows end with the letter")
}

// Each product numbers its bundles from 1, so two bundles are counted, not
// numbered.
func TestRule_BD47_OneAppointedOneSettled(t *testing.T) {
	f, e := mailedFigures(t)
	e.confirm(t, f.owner, "mei@example.com")
	_, err := f.early(f.seen())
	require.NoError(t, err)
	second, err := f.svc.AddProduct(f.orgCtx, f.gb.ID, figureBox())
	require.NoError(t, err)
	f.appoint(t, second.ID, f.owner)

	m := e.one(t)
	assert.Equal(t, settledSubject, m.Subject)
	assert.Equal(t, e.body(t, f.shop, f.owner,
		"主辦人請你當 1 套套組的主人。還沒結算的，截止時沒有人認領的子項目會歸你，也由你付這部分的錢。",
		nameShownLine,
		"你當主人的套組裡，有 1 套共 3 個子項目沒有人認領，已經歸你，共 NT$660。",
		whichLine,
		"目前應補 NT$1,100。付完請到網站回報。"), m.Body)
	assert.NotContains(t, m.Body, "第 1 套")
}

func TestRule_BD48_LetterToNewOwner(t *testing.T) {
	t.Run("appointed by opening", func(t *testing.T) {
		f, e := mailedFigures(t)
		u, _ := f.buyer(t)
		e.confirm(t, u.ID, "new@example.com")
		id := uuid.NewString()
		in := service.OpenBundleInput{ID: id, ProductID: f.p.ID, UserID: u.ID, Contact: &lineContact}
		_, err := f.svc.OpenBundle(f.orgCtx, in)
		require.NoError(t, err)
		assert.Equal(t, []string{bundleRow(t, f.shop, "bundle_owner", u.ID, id)}, f.bundleRows(t))
		assert.Len(t, outbox(t, f.db), 1, "no amount_due")

		m := e.one(t)
		assert.Equal(t, ownerSubject, m.Subject)
		assert.Equal(t, e.body(t, f.shop, u.ID,
			"主辦人請你當第 2 套的主人。"+willFallLine, nameShownLine), m.Body)

		_, err = f.svc.OpenBundle(f.orgCtx, in)
		require.NoError(t, err)
		var unsent int
		require.NoError(t, f.db.Raw(`SELECT count(*) FROM notifications WHERE done_at IS NULL`).Scan(&unsent).Error)
		assert.Zero(t, unsent, "a retry appoints nobody")
	})
	t.Run("changed before and after settling", func(t *testing.T) {
		f, e := mailedFigures(t)
		e.confirm(t, f.other, "aze@example.com")
		f.changeTo(t, f.other, false)
		assert.Equal(t, []string{bundleRow(t, f.shop, "bundle_owner", f.other, f.id)}, f.bundleRows(t))
		m := e.one(t)
		assert.Equal(t, ownerSubject, m.Subject)
		assert.Contains(t, m.Body, "\n"+appointedLine+willFallLine+"\n"+nameShownLine+"\n")

		u, _ := f.buyer(t)
		e.confirm(t, u.ID, "new@example.com")
		f.passDeadline(t)
		require.Equal(t, 1, f.job(t))
		forgetRows(t, f.shop)
		f.changeTo(t, u.ID, true)
		assert.Equal(t, []string{bundleRow(t, f.shop, "bundle_owner", u.ID, f.id)}, f.bundleRows(t))
		assert.Len(t, outbox(t, f.db), 1, "no amount_due, and the old owner is not told")
		m = e.one(t)
		assert.Equal(t, settledSubject, m.Subject)
		assert.Equal(t, e.body(t, f.shop, u.ID,
			appointedLine+"這一套有 3 個子項目沒有人認領，已經歸你，共 NT$660。",
			nameShownLine,
			"目前應補 NT$660。付完請到網站回報。"), m.Body)
	})
	t.Run("oneself", func(t *testing.T) {
		f, _ := mailedFigures(t)
		f.appoint(t, f.p.ID, f.org.ID)
		f.changeTo(t, f.org.ID, false)
		assert.Empty(t, f.bundleRows(t))
	})
	t.Run("a member's own opening", func(t *testing.T) {
		f, _ := mailedFigures(t)
		f.open(t)
		assert.Empty(t, f.bundleRows(t))
	})
}

// A member appointed, taken off, cancelling the empty order and appointed
// again within the delay has one unsent row, about the order they have now.
func TestRule_NT01_RecordedAgainAboutANewOrder(t *testing.T) {
	f, e := mailedFigures(t)
	u, ctx := f.buyer(t)
	e.confirm(t, u.ID, "new@example.com")
	f.changeTo(t, u.ID, false)
	first := f.orderID(t, u.ID)
	f.changeTo(t, f.other, false)
	require.NoError(t, f.svc.CancelOrder(ctx, first))
	f.changeTo(t, u.ID, false)
	require.NotEqual(t, first, f.orderID(t, u.ID))
	assert.Contains(t, f.bundleRows(t), bundleRow(t, f.shop, "bundle_owner", u.ID, f.id))

	m := e.one(t)
	assert.Equal(t, ownerSubject, m.Subject)
	assert.Contains(t, m.Body, "\n"+appointedLine+willFallLine+"\n"+nameShownLine+"\n")
}

func forgetRows(t *testing.T, sh *shop) {
	t.Helper()
	require.NoError(t, sh.db.Exec(`DELETE FROM notifications`).Error)
}

// Deleting oneself takes the unsent letters with it (NT-14).
func TestRule_NT14_DeleteMeDropsBundleLetters(t *testing.T) {
	f, _ := mailedFigures(t)
	u, ctx := f.buyer(t)
	id := f.appoint(t, f.p.ID, u.ID)
	p := f.previewOwner(t, id, f.other)
	_, err := f.changeOwner(asPreviewed(p, f.other))
	require.NoError(t, err)
	require.Len(t, f.bundleRows(t), 2)
	accounts := service.NewAccountService(postgres.NewAccountRepository(f.db), f.clk.Now)
	require.NoError(t, accounts.DeleteMe(ctx, u.DisplayName))
	assert.Equal(t, []string{bundleRow(t, f.shop, "bundle_owner", f.other, id)}, f.bundleRows(t))
}

// Every place that records one of the two letters writes it with its change:
// neither is there without the other, and a refused write records nothing.
func TestRule_BD47_LettersAreWrittenWithTheWrite(t *testing.T) {
	status := func(to groupbuy.GroupBuyStatus) func(*figures, context.Context) error {
		return func(f *figures, ctx context.Context) error {
			_, err := f.svc.UpdateGroupBuyStatus(ctx, f.gb.ID, to, nil, false)
			return err
		}
	}
	for name, c := range map[string]struct {
		before func(*testing.T, *figures)
		call   func(*figures, context.Context) error
		kind   string
	}{
		"OpenBundle": {nil, func(f *figures, ctx context.Context) error {
			_, err := f.svc.OpenBundle(ctx, service.OpenBundleInput{ID: "7b0f3f0e-0000-4000-8000-000000000001",
				ProductID: f.p.ID, UserID: f.other, Contact: &lineContact})
			return err
		}, "bundle_owner"},
		"ChangeBundleOwner": {nil, func(f *figures, ctx context.Context) error {
			_, err := f.svc.ChangeBundleOwner(ctx, f.ownerChange(f.other, false))
			return err
		}, "bundle_owner"},
		"AdvanceBundles": {nil, func(f *figures, ctx context.Context) error {
			s := f.seen()
			_, err := f.svc.AdvanceBundles(ctx, service.AdvanceBundlesInput{GroupBuyID: f.gb.ID, From: unordered, To: ordered,
				Bundles: []service.BundleAdvance{{BundleID: s.BundleID, Seen: s}}})
			return err
		}, "bundle_settled"},
		"a late write": {func(t *testing.T, f *figures) { f.passDeadline(t) }, func(f *figures, ctx context.Context) error {
			_, err := f.svc.AdvanceBundles(ctx, service.AdvanceBundlesInput{GroupBuyID: f.gb.ID, From: ordered,
				To: groupbuy.OrderItemStatusArrivedDomestic, Bundles: []service.BundleAdvance{{BundleID: f.id}}})
			return err
		}, "bundle_settled"},
		"the job": {func(t *testing.T, f *figures) { f.passDeadline(t) }, func(f *figures, ctx context.Context) error {
			_, err := f.svc.SettleDue(ctx)
			return err
		}, "bundle_settled"},
		"closing":   {nil, status(groupbuy.GroupBuyStatusEnded), "bundle_settled"},
		"archiving": {nil, status(groupbuy.GroupBuyStatusArchived), "bundle_settled"},
	} {
		t.Run(name, func(t *testing.T) {
			f, _ := mailedFigures(t)
			if c.before != nil {
				c.before(t, f)
			}
			state := func() []string {
				var out []string
				require.NoError(t, f.db.Raw(`SELECT concat(b.id, ' ', b.owner_id, ' ', b.settled_at IS NULL, ' ',
					(SELECT count(*) FROM order_items i WHERE i.bundle_id = b.id)) FROM bundles b ORDER BY 1`).Scan(&out).Error)
				return out
			}
			before := state()

			// The row is refused: so is the write.
			f.exec(t, `ALTER TABLE notifications ADD CONSTRAINT refuse CHECK (kind NOT LIKE 'bundle%') NOT VALID`)
			t.Cleanup(func() { _ = f.db.Exec(`ALTER TABLE notifications DROP CONSTRAINT IF EXISTS refuse`).Error })
			_ = c.call(f, f.orgCtx)
			assert.Equal(t, before, state())
			assert.Empty(t, f.bundleRows(t))
			f.exec(t, `ALTER TABLE notifications DROP CONSTRAINT refuse`)

			// The write fails at its commit: the row goes with it.
			f.exec(t, `CREATE FUNCTION refuse_commit() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'no'; END $$`)
			f.exec(t, `CREATE CONSTRAINT TRIGGER refuse_commit AFTER INSERT OR UPDATE ON bundles DEFERRABLE INITIALLY DEFERRED
				FOR EACH ROW EXECUTE FUNCTION refuse_commit()`)
			drop := func() {
				_ = f.db.Exec(`DROP TRIGGER IF EXISTS refuse_commit ON bundles`).Error
				_ = f.db.Exec(`DROP FUNCTION IF EXISTS refuse_commit()`).Error
			}
			t.Cleanup(drop)
			_ = c.call(f, f.orgCtx)
			assert.Equal(t, before, state())
			assert.Empty(t, f.bundleRows(t))
			drop()

			// A caller who may not make the write. The job has no caller.
			if name != "the job" {
				_, outsider := f.buyer(t)
				require.Error(t, c.call(f, outsider))
				assert.Equal(t, before, state())
				assert.Empty(t, f.bundleRows(t))
			}

			_ = c.call(f, f.orgCtx)
			rows := f.bundleRows(t)
			require.Len(t, rows, 1)
			assert.Contains(t, rows[0], c.kind+" ")
		})
	}
	t.Run("not due", func(t *testing.T) {
		f, _ := mailedFigures(t)
		require.Zero(t, f.job(t))
		assert.Empty(t, f.bundleRows(t))
	})
}

// Two instances settling at once write one bundle_settled between them.
func TestRule_BD47_OneRowWhenTwoSettleAtOnce(t *testing.T) {
	pgtest.FailOnDeadlock(t, pgtest.New(t))
	f, _ := mailedFigures(t)
	second := service.NewGroupBuyService(postgres.NewGroupBuyRepository(f.db), f.clk.Now, service.WithMail())
	// Every insert or update of a row, so that a second write is seen although
	// the outbox would keep one row.
	f.exec(t, `CREATE TABLE written (subject uuid)`)
	f.exec(t, `CREATE FUNCTION note() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN INSERT INTO written VALUES (NEW.subject_id); RETURN NEW; END $$`)
	f.exec(t, `CREATE TRIGGER note BEFORE INSERT ON notifications FOR EACH ROW EXECUTE FUNCTION note()`)
	t.Cleanup(func() {
		_ = f.db.Exec(`DROP TRIGGER note ON notifications`).Error
		_ = f.db.Exec(`DROP FUNCTION note()`).Error
		_ = f.db.Exec(`DROP TABLE written`).Error
	})
	for i := range 20 {
		f.passDeadline(t)
		var wg sync.WaitGroup
		var errs [2]error
		for j, svc := range []*service.GroupBuyService{f.svc, second} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, errs[j] = svc.SettleDue(context.Background())
			}()
		}
		wg.Wait()
		require.NoError(t, errs[0], "round %d", i)
		require.NoError(t, errs[1], "round %d", i)
		var n int
		require.NoError(t, f.db.Raw(`SELECT count(*) FROM written WHERE subject = ?`, f.id).Scan(&n).Error)
		require.Equal(t, 1, n, "round %d", i)
		f.reopen(t)
		f.exec(t, `DELETE FROM written`)
		forgetRows(t, f.shop)
	}
}
