package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
)

// payable is what the member's order comes to, the same in their order, their
// order list and the managers' order.
func (sh *shop) memberOwes(t *testing.T, ctx context.Context) int64 {
	t.Helper()
	mine, err := sh.svc.GetMyGroupBuyOrder(ctx, sh.gb.ID)
	require.NoError(t, err)
	got := mine.Amounts.Summary.Payable
	list, _, err := sh.svc.GetMyOrders(ctx, 100, 0)
	require.NoError(t, err)
	require.Equal(t, got, orderOf(t, list, sh).Amounts.Summary.Payable, "my orders")
	seen, err := sh.svc.GetOrder(sh.orgCtx, mine.Order.ID)
	require.NoError(t, err)
	require.Equal(t, got, seen.Amounts.Summary.Payable, "the manager's order")
	return got
}

// ownedBy is the figures' box read as one that userID owns, for owed.
func (f *figures) ownedBy(userID string, ctx context.Context) *figures {
	c := *f
	c.owner, c.ownerC = userID, ctx
	return &c
}

// preview asks what making userID the figures' box's owner would do.
func (sh *shop) previewOwner(t *testing.T, bundle, userID string) *service.BundlePreview {
	t.Helper()
	p, err := sh.svc.PreviewBundleChange(sh.orgCtx, service.BundleChangeInput{ChangeBundleID: bundle, UserID: userID})
	require.NoError(t, err)
	return p
}

// asPreviewed is the change the manager confirms after that preview.
func asPreviewed(p *service.BundlePreview, userID string) service.ChangeBundleOwnerInput {
	return service.ChangeBundleOwnerInput{BundleID: p.Seen.BundleID, UserID: userID, Contact: &lineContact,
		Seen: p.Seen, ExpectedReceiverAmount: p.ReceiverAmount, ExpectedConfirmedShare: p.HasConfirmedShare}
}

func (sh *shop) changeOwner(in service.ChangeBundleOwnerInput) (*service.BundleView, error) {
	return sh.svc.ChangeBundleOwner(sh.orgCtx, in)
}

func (sh *shop) changeCall(in service.ChangeBundleOwnerInput) func() error {
	return func() error { _, err := sh.changeOwner(in); return err }
}

// ownerChange is the change of the figures' box to userID, seen as it is
// before or after settling.
func (f *figures) ownerChange(userID string, settled bool) service.ChangeBundleOwnerInput {
	in := service.ChangeBundleOwnerInput{BundleID: f.id, UserID: userID, Contact: &lineContact, Seen: f.seen()}
	if settled {
		in.Seen, in.ExpectedReceiverAmount = f.settledSeen(), 660
	}
	return in
}

// Before settling only who the unclaimed pieces fall to changes; the claims
// stay where they are.
func TestRule_BD23_ChangeOwnerBeforeSettle(t *testing.T) {
	f := newFigures(t, nil)
	lines := f.linesOf(t, f.id)

	_, err := f.changeOwner(f.ownerChange(f.owner, false))
	require.ErrorIs(t, err, service.ErrInvalidArgument, "the same person")
	none := f.ownerChange(f.other, false)
	none.Seen = nil
	_, err = f.changeOwner(none)
	require.ErrorIs(t, err, service.ErrInvalidArgument, "nothing seen")
	_, err = f.changeOwner(f.ownerChange(uuid.NewString(), false))
	require.ErrorIs(t, err, service.ErrNotFound)

	// An amount is not compared before settling: nothing moves.
	in := f.ownerChange(f.other, false)
	in.Seen.FallAmount, in.Seen.Fallen, in.ExpectedReceiverAmount = 1, nil, 12345
	v, err := f.changeOwner(in)
	require.NoError(t, err)
	assert.Equal(t, f.other, v.Owner.UserID)
	assert.False(t, v.Bundle.SelfOpened)
	assert.EqualValues(t, 660, v.FallAmount)
	assert.Equal(t, lines, f.linesOf(t, f.id))
	assert.EqualValues(t, 440, f.memberOwes(t, f.ownerC))
	assert.Equal(t, amounts{1540, 1540, 660, 2200}, f.ownedBy(f.other, f.otherC).owed(t))

	f.passDeadline(t)
	require.Equal(t, 1, f.job(t))
	assert.EqualValues(t, 2200, f.memberOwes(t, f.otherC))
	assert.EqualValues(t, 440, f.memberOwes(t, f.ownerC))
}

// The new owner of a settled box takes over the fallen lines at their own
// price; the old owner keeps what they claimed.
func TestRule_BD24_ChangeOwnerMovesFallen(t *testing.T) {
	type money struct{ old, new int64 }
	for name, c := range map[string]struct {
		opts          []shopOption
		vip           string // who is a VIP: "old", "new" or nobody
		before, after money
		line          string
	}{
		"12 x NT$220":         {nil, "", money{1100, 1540}, money{440, 2200}, "220"},
		"a VIP new owner":     {nil, "new", money{1100, 1400}, money{440, 2000}, "200"},
		"a VIP old owner":     {nil, "old", money{1000, 1540}, money{400, 2200}, "220"},
		"whole-order pricing": {[]shopOption{withPricing(groupbuy.PricingModeWholeOrder)}, "", money{1100, 1540}, money{440, 2200}, "-"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFigures(t, func(f *figures) {
				if c.vip != "" {
					f.vipRate(t, "0.2")
					f.addVip(t, map[string]string{"old": f.owner, "new": f.other}[c.vip])
				}
			}, c.opts...)
			f.passDeadline(t)
			require.Equal(t, 1, f.job(t))
			assert.Equal(t, c.before, money{f.memberOwes(t, f.ownerC), f.memberOwes(t, f.otherC)})
			var at []string
			const times = `SELECT concat(spec_id, ' ', ordered_at) FROM order_items WHERE bundle_fallback ORDER BY 1`
			require.NoError(t, f.db.Raw(times).Scan(&at).Error)

			p := f.previewOwner(t, f.id, f.other)
			assert.Equal(t, c.after.new-c.before.new, p.ReceiverAmount)
			assert.Equal(t, c.before.old-c.after.old, p.GiverAmount)
			assert.True(t, p.ReceiverHasOrder)
			v, err := f.changeOwner(asPreviewed(p, f.other))
			require.NoError(t, err)

			assert.Equal(t, c.after, money{f.memberOwes(t, f.ownerC), f.memberOwes(t, f.otherC)})
			assert.Equal(t, []string{"J " + c.line + "×1", "K " + c.line + "×1", "L " + c.line + "×1"}, f.fallen(t, f.id))
			assert.Equal(t, 3, f.count2(t, `SELECT count(*) FROM order_items WHERE bundle_fallback AND order_id = ?`, f.orderOfUser(t, f.other)))
			var after []string
			require.NoError(t, f.db.Raw(times).Scan(&after).Error)
			assert.Equal(t, at, after)
			assert.Equal(t, f.other, v.Owner.UserID)
			assert.Equal(t, c.after.new, f.ownedBy(f.other, f.otherC).owed(t).Payable)
			assert.Empty(t, f.broken(t))
		})
	}
}

// A new owner without an order gets one from the contact, and needs one.
func TestRule_BD24_ChangeOwnerMovesFallen_NewOrder(t *testing.T) {
	f, _ := settledWithCost(t)
	u, ctx := f.buyer(t)
	p := f.previewOwner(t, f.id, u.ID)
	assert.False(t, p.ReceiverHasOrder)
	assert.EqualValues(t, 660, p.ReceiverAmount)
	in := asPreviewed(p, u.ID)
	in.Contact = nil
	_, err := f.changeOwner(in)
	require.ErrorIs(t, err, service.ErrInvalidArgument)
	in.Contact = &lineContact
	_, err = f.changeOwner(in)
	require.NoError(t, err)
	assert.EqualValues(t, 660, f.memberOwes(t, ctx))
	assert.EqualValues(t, 440, f.memberOwes(t, f.ownerC))
}

func TestRule_BD24_NotOnceOrdered(t *testing.T) {
	f := newFigures(t, nil)
	failedBox := f.open(t)
	_, err := f.early(f.seen())
	require.NoError(t, err)
	_, err = f.failBundle(failedBox, false)
	require.NoError(t, err)
	before := f.snapshotAll(t)

	_, err = f.changeOwner(f.ownerChange(f.other, true))
	require.ErrorIs(t, err, service.ErrFailedPrecondition, "ordered")
	in := f.ownerChange(f.other, false)
	in.BundleID, in.Seen.BundleID = failedBox, failedBox
	_, err = f.changeOwner(in)
	require.ErrorIs(t, err, service.ErrFailedPrecondition, "failed")
	_, err = f.svc.PreviewBundleChange(f.orgCtx, service.BundleChangeInput{ChangeBundleID: f.id, UserID: f.other})
	require.ErrorIs(t, err, service.ErrFailedPrecondition, "the preview of an ordered box")
	f.to(t, groupbuy.GroupBuyStatusArchived)
	_, err = f.changeOwner(f.ownerChange(f.other, true))
	require.ErrorIs(t, err, service.ErrFailedPrecondition, "archived")
	assert.Equal(t, before, f.snapshotAll(t))
}

// A suspended or deleted member does not become an owner.
func TestRule_BD24_ChangeOwnerRefusesSuspended(t *testing.T) {
	f := newFigures(t, nil)
	require.NoError(t, f.db.Model(&user.User{}).Where("id = ?", f.other).Update("suspended_at", f.clk.Now()).Error)
	before := f.snapshotAll(t)
	_, err := f.changeOwner(f.ownerChange(f.other, false))
	require.ErrorIs(t, err, service.ErrFailedPrecondition)
	assert.Equal(t, before, f.snapshotAll(t))

	gone, ctx := f.buyer(t)
	accounts := service.NewAccountService(postgres.NewAccountRepository(f.db), f.clk.Now)
	require.NoError(t, accounts.DeleteMe(ctx, gone.DisplayName))
	in := f.ownerChange(gone.ID, false)
	_, err = f.changeOwner(in)
	require.ErrorIs(t, err, service.ErrNotFound, "deleted")
	// Without a contact too: it is not their order that is missing.
	in.Contact = nil
	_, err = f.changeOwner(in)
	require.ErrorIs(t, err, service.ErrNotFound)
	assert.Equal(t, before, f.snapshotAll(t))
}

// Cost shares stay confirmed through a reopening (CO-04), so an unsettled
// bundle can have them: the manager is asked about them too.
func TestRule_BD23_ConfirmedShareBeforeSettle(t *testing.T) {
	f := newFigures(t, nil)
	cost := f.cost(t)
	f.to(t, groupbuy.GroupBuyStatusEnded)
	require.NoError(t, f.confirm(cost)())
	f.reopen(t)
	before := f.snapshotAll(t)
	shares := f.shares(t)
	require.NotEmpty(t, shares)

	assert.True(t, f.previewOwner(t, f.id, f.other).HasConfirmedShare)
	in := f.ownerChange(f.other, false)
	_, err := f.changeOwner(in)
	requireSeen(t, err, f.seen())
	assert.Equal(t, before, f.snapshotAll(t))
	in.ExpectedConfirmedShare = true
	_, err = f.changeOwner(in)
	require.NoError(t, err)
	assert.Equal(t, shares, f.shares(t))
}

func TestRule_BD24_OwnerChangedMeanwhile(t *testing.T) {
	f := newFigures(t, nil)
	third, _ := f.buyer(t)
	in := f.ownerChange(third.ID, false)
	_, err := f.changeOwner(f.ownerChange(f.other, false))
	require.NoError(t, err)
	before := f.snapshotAll(t)
	_, err = f.changeOwner(in)
	requireSeen(t, err, seenBundle(f.id, f.other, 660, f.seen().Fallen))
	assert.Equal(t, before, f.snapshotAll(t), "no order was made for them")
}

func TestRule_BD24_SettledMeanwhile(t *testing.T) {
	t.Run("settled", func(t *testing.T) {
		f := newFigures(t, nil)
		in := f.ownerChange(f.other, false)
		f.passDeadline(t)
		require.Equal(t, 1, f.job(t))
		_, err := f.changeOwner(in)
		requireSeen(t, err, f.settledSeen())
	})
	t.Run("taken back", func(t *testing.T) {
		f := newFigures(t, nil)
		f.to(t, groupbuy.GroupBuyStatusEnded)
		f.reopen(t)
		_, err := f.changeOwner(f.ownerChange(f.other, true))
		requireSeen(t, err, f.seen())
	})
	for name, c := range map[string]func(*service.ChangeBundleOwnerInput){
		"another amount":          func(in *service.ChangeBundleOwnerInput) { in.Seen.FallAmount = 659 },
		"other pieces":            func(in *service.ChangeBundleOwnerInput) { in.Seen.Fallen = in.Seen.Fallen[:2] },
		"another receiver amount": func(in *service.ChangeBundleOwnerInput) { in.ExpectedReceiverAmount = 600 },
	} {
		t.Run(name, func(t *testing.T) {
			f, _ := settledWithCost(t)
			in := f.ownerChange(f.other, true)
			c(&in)
			before := f.snapshotAll(t)
			_, err := f.changeOwner(in)
			requireSeen(t, err, f.settledSeen())
			assert.Equal(t, before, f.snapshotAll(t))
		})
	}
}

// What is confirmed stays on whoever it was confirmed on.
func TestRule_BD24_ConfirmedShareStays(t *testing.T) {
	f, cost := settledWithCost(t)
	require.NoError(t, f.confirm(cost)())
	shares := f.shares(t)
	in := f.ownerChange(f.other, true)
	_, err := f.changeOwner(in)
	requireSeen(t, err, f.settledSeen())
	assert.True(t, f.previewOwner(t, f.id, f.other).HasConfirmedShare, "the preview says so first")
	in.ExpectedConfirmedShare = true
	_, err = f.changeOwner(in)
	require.NoError(t, err)
	assert.Equal(t, shares, f.shares(t))
}

// P24: the share confirmed while the dialog was open.
func TestRule_BD24_ShareConfirmedMeanwhile(t *testing.T) {
	setup := func(t *testing.T) (f *figures, in service.ChangeBundleOwnerInput, confirm func() error) {
		f, cost := settledWithCost(t)
		pgtest.FailOnDeadlock(t, f.db)
		u, _ := f.buyer(t)
		return f, f.ownerChange(u.ID, true), f.confirm(cost)
	}
	t.Run("the share first", func(t *testing.T) {
		f, in, confirm := setup(t)
		confirmErr, changeErr := f.inTurn(t, "orders", f.orderOfUser(t, f.owner), confirm, f.changeCall(in))
		require.NoError(t, confirmErr)
		requireSeen(t, changeErr, f.settledSeen())
		shares := f.shares(t)
		in.ExpectedConfirmedShare = true
		_, err := f.changeOwner(in)
		require.NoError(t, err)
		assert.Equal(t, 1, f.count2(t, `SELECT count(*) FROM bundles WHERE owner_id = ?`, in.UserID))
		var amounts []int64
		require.NoError(t, f.db.Raw(`SELECT amount FROM cost_shares ORDER BY 1`).Scan(&amounts).Error)
		assert.Len(t, amounts, len(shares))
	})
	t.Run("the change first", func(t *testing.T) {
		f, in, confirm := setup(t)
		changeErr, confirmErr := f.inTurn(t, "orders", f.orderOfUser(t, f.owner), f.changeCall(in), confirm)
		require.NoError(t, changeErr)
		requireReason(t, confirmErr, domainerr.ErrAborted, domainerr.ReasonConflict)
		assert.Empty(t, f.shares(t))
	})
	t.Run("racing", func(t *testing.T) {
		// The shares of a confirmation that saw the write.
		after, in, confirm := setup(t)
		require.NoError(t, after.changeCall(in)())
		require.NoError(t, confirm())
		want := after.shares(t)
		for round := range raceRounds {
			f, in, confirm := setup(t)
			write := f.changeCall(in)
			errs := released(2, func(i int) error {
				if i == 0 {
					return confirm()
				}
				// The write starts 0 to 9 ms late, so that the confirmation
				// gets to commit first in some rounds.
				time.Sleep(time.Duration(round%10) * time.Millisecond)
				return write()
			})
			// Either the confirmation came first and the change is asked
			// about it, or the change did and the confirmation may have been
			// computed from before it.
			if errs[1] != nil {
				require.NoError(t, errs[0], "round %d", round)
				requireSeen(t, errs[1], f.settledSeen())
				assert.Equal(t, 1, f.count2(t, `SELECT count(*) FROM bundles WHERE owner_id = ?`, f.owner), "round %d", round)
			} else if errs[0] != nil {
				requireReason(t, errs[0], domainerr.ErrAborted, domainerr.ReasonConflict)
				assert.Empty(t, f.shares(t), "round %d", round)
			} else {
				// Both: the write was committed before the shares were computed.
				assert.Equal(t, want, f.shares(t), "round %d", round)
			}
			require.Empty(t, f.broken(t), "round %d", round)
		}
	})
}

func TestRule_BD28_LateWritersSettleFirst_ChangeOwner(t *testing.T) {
	f := newFigures(t, nil)
	other := f.open(t)
	f.passDeadline(t)

	_, outsider := f.buyer(t)
	for name, ctx := range map[string]context.Context{"a member": outsider, "a guest": context.Background()} {
		_, err := f.svc.ChangeBundleOwner(ctx, f.ownerChange(f.other, true))
		require.Error(t, err, name)
		assert.Empty(t, f.marks(t, f.id), name)
	}
	// The preview writes nothing and says to wait.
	_, err := f.svc.PreviewBundleChange(f.orgCtx, service.BundleChangeInput{ChangeBundleID: f.id, UserID: f.other})
	require.ErrorIs(t, err, domainerr.ErrAborted)
	assert.Empty(t, f.marks(t, f.id))

	_, err = f.changeOwner(f.ownerChange(f.other, true))
	require.NoError(t, err)
	assert.Equal(t, "settled", f.marks(t, f.id))
	assert.Equal(t, "settled", f.marks(t, other))
	assert.Empty(t, f.wrongPieces(t))
}

// A new owner's order is held to the cap with the whole box, what they have
// claimed in it taken off (BD-14).
func TestRule_BD14_NewOwnerOfSettledBundle(t *testing.T) {
	f, _ := settledWithCost(t)
	// The claimer's seven pieces are 1540; with the 660 that fell to another
	// it would be 2200. Their worst is the five they do not hold, 1100: 2640.
	require.NoError(t, f.db.Exec(`UPDATE product_specs SET price_final = 100000000 WHERE id IN ?`, []string{f.s[0].ID, f.s[1].ID}).Error)
	require.NoError(t, f.previewOwnerErr(t, f.id, f.other))
	require.NoError(t, f.db.Exec(`UPDATE product_specs SET price_final = 600000000 WHERE id IN ?`, []string{f.s[0].ID, f.s[1].ID}).Error)
	before := f.snapshotAll(t)
	require.ErrorIs(t, f.previewOwnerErr(t, f.id, f.other), service.ErrInvalidArgument)
	_, err := f.changeOwner(f.ownerChange(f.other, true))
	require.ErrorIs(t, err, service.ErrInvalidArgument)
	assert.Equal(t, before, f.snapshotAll(t))
}

func (sh *shop) previewOwnerErr(t *testing.T, bundle, userID string) error {
	t.Helper()
	_, err := sh.svc.PreviewBundleChange(sh.orgCtx, service.BundleChangeInput{ChangeBundleID: bundle, UserID: userID})
	return err
}

// The numbers a preview gave, sent as they are, are what the write does: with
// a price of their own per person, a VIP with no order yet, and after a price
// change.
func TestRule_BD53_PreviewMatchesTheWrite(t *testing.T) {
	for name, mode := range map[string]groupbuy.PricingMode{"per item": groupbuy.PricingModePerItem, "whole order": groupbuy.PricingModeWholeOrder} {
		t.Run(name, func(t *testing.T) {
			f := newFigures(t, func(f *figures) { f.vipRate(t, "0.2") }, withPricing(mode))
			vip, _ := f.buyer(t)
			f.addVip(t, vip.ID)
			f.settings(t, withPricing(mode), func(in *service.GroupBuySettingsInput) { in.ExchangeRate = "0.3" })

			// Appointing: nothing is owed at once; the worst is the box.
			p, err := f.svc.PreviewBundleChange(f.orgCtx, service.BundleChangeInput{OpenProductID: f.p.ID, UserID: vip.ID})
			require.NoError(t, err)
			assert.Equal(t, service.BundlePreview{WorstCaseAmount: p.WorstCaseAmount}, *p)
			box := p.WorstCaseAmount
			id := uuid.NewString()
			v, err := f.svc.OpenBundle(f.orgCtx, service.OpenBundleInput{ID: id, ProductID: f.p.ID, UserID: vip.ID, Contact: &lineContact})
			require.NoError(t, err)
			assert.Equal(t, p.WorstCaseAmount, v.FallAmount)

			// Before settling.
			third, thirdC := f.buyer(t)
			f.addVip(t, third.ID)
			p = f.previewOwner(t, f.id, third.ID)
			assert.False(t, p.ReceiverHasOrder)
			assert.Zero(t, p.ReceiverAmount)
			assert.Zero(t, p.GiverAmount)
			assert.Equal(t, f.owner, p.Seen.OwnerUserID)
			assert.NotEmpty(t, p.Seen.OwnerName)
			_, err = f.changeOwner(asPreviewed(p, third.ID))
			require.NoError(t, err)
			assert.Equal(t, box, p.WorstCaseAmount, "a VIP holding none of the twelve")

			// Settled: to a VIP without an order, then back.
			f.passDeadline(t)
			require.Equal(t, 2, f.job(t))
			fourth, fourthC := f.buyer(t)
			f.addVip(t, fourth.ID)
			p = f.previewOwner(t, f.id, fourth.ID)
			assert.False(t, p.ReceiverHasOrder)
			assert.False(t, p.HasConfirmedShare)
			giver := f.memberOwes(t, thirdC)
			_, err = f.changeOwner(asPreviewed(p, fourth.ID))
			require.NoError(t, err)
			assert.Equal(t, p.ReceiverAmount, f.memberOwes(t, fourthC))
			// The third one's order has nothing but what fell from this box.
			assert.Equal(t, p.GiverAmount, giver-f.memberOwes(t, thirdC))

			before := f.memberOwes(t, f.ownerC)
			p = f.previewOwner(t, f.id, f.owner)
			_, err = f.changeOwner(asPreviewed(p, f.owner))
			require.NoError(t, err)
			assert.Equal(t, p.ReceiverAmount, f.memberOwes(t, f.ownerC)-before)
		})
	}
	t.Run("nothing chosen, or two", func(t *testing.T) {
		f := newFigures(t, nil)
		for _, in := range []service.BundleChangeInput{{UserID: f.other}, {OpenProductID: f.p.ID, ChangeBundleID: f.id, UserID: f.other}} {
			_, err := f.svc.PreviewBundleChange(f.orgCtx, in)
			require.ErrorIs(t, err, service.ErrInvalidArgument)
		}
	})
}
