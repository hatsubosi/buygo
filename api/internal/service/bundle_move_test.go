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

// lineOf is the member's line of the spec in the bundle.
func (sh *shop) lineOf(t *testing.T, userID, bundle string, spec *groupbuy.ProductSpec) string {
	t.Helper()
	var ids []string
	require.NoError(t, sh.db.Raw(`SELECT i.id FROM order_items i JOIN orders o ON o.id = i.order_id
		WHERE o.user_id = ? AND i.bundle_id = ? AND i.spec_id = ?`, userID, bundle, spec.ID).Scan(&ids).Error)
	require.Len(t, ids, 1)
	return ids[0]
}

// move is what the manager confirms after the preview of moving quantity of
// the line to userID.
func (sh *shop) previewedMove(t *testing.T, itemID, userID string, quantity int) service.MoveBundleItemInput {
	t.Helper()
	p, err := sh.svc.PreviewBundleChange(sh.orgCtx,
		service.BundleChangeInput{MoveItemID: itemID, UserID: userID, Quantity: quantity})
	require.NoError(t, err)
	return service.MoveBundleItemInput{ItemID: itemID, Quantity: quantity, ToUserID: userID, Contact: &lineContact,
		ExpectedFromUserID: p.GiverUserID, ExpectedOwnerUserID: p.Seen.OwnerUserID, ExpectedLineQuantity: p.LineQuantity,
		ExpectedReceiverAmount: p.ReceiverAmount, ExpectedGiverAmount: p.GiverAmount, ExpectedConfirmedShare: p.HasConfirmedShare}
}

func (sh *shop) moveItem(in service.MoveBundleItemInput) (*service.BundleView, error) {
	return sh.svc.MoveBundleItem(sh.orgCtx, in)
}

func (sh *shop) moveCall(in service.MoveBundleItemInput) func() error {
	return func() error { _, err := sh.moveItem(in); return err }
}

// A fallen piece moved to another member becomes their claim at their price;
// one moved to the owner is fallen.
func TestRule_BD39_MovePieceBetweenMembers(t *testing.T) {
	type money struct{ owner, other int64 }
	for name, c := range map[string]struct {
		opts                []shopOption
		vip                 string
		before, moved, back money
		price, backPrice    string
	}{
		"12 x NT$220":         {nil, "", money{1100, 1540}, money{880, 1760}, money{1100, 1540}, "220", "220"},
		"a VIP receiver":      {nil, "other", money{1100, 1400}, money{880, 1600}, money{1100, 1400}, "200", "220"},
		"a VIP owner":         {nil, "owner", money{1000, 1540}, money{800, 1760}, money{1000, 1540}, "220", "200"},
		"whole-order pricing": {[]shopOption{withPricing(groupbuy.PricingModeWholeOrder)}, "", money{1100, 1540}, money{880, 1760}, money{1100, 1540}, "-", "-"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFigures(t, func(f *figures) {
				if c.vip != "" {
					f.vipRate(t, "0.2")
					f.addVip(t, map[string]string{"owner": f.owner, "other": f.other}[c.vip])
				}
			}, c.opts...)
			f.passDeadline(t)
			require.Equal(t, 1, f.job(t))
			owed := func() money { return money{f.memberOwes(t, f.ownerC), f.memberOwes(t, f.otherC)} }
			require.Equal(t, c.before, owed())
			j := f.lineOf(t, f.owner, f.id, f.s[9])
			var at string
			require.NoError(t, f.db.Raw(`SELECT ordered_at::text FROM order_items WHERE id = ?`, j).Scan(&at).Error)

			in := f.previewedMove(t, j, f.other, 1)
			assert.Equal(t, c.moved.other-c.before.other, in.ExpectedReceiverAmount)
			assert.Equal(t, c.before.owner-c.moved.owner, in.ExpectedGiverAmount)
			v, err := f.moveItem(in)
			require.NoError(t, err)
			assert.Equal(t, c.moved, owed())
			assert.Equal(t, f.owner, v.Owner.UserID)
			moved := f.lineOf(t, f.other, f.id, f.s[9])
			var line string
			require.NoError(t, f.db.Raw(`SELECT concat(COALESCE(unit_price::text, '-'), ' ', bundle_fallback, ' ', status, ' ', ordered_at = ?::timestamptz)
				FROM order_items WHERE id = ?`, at, moved).Scan(&line).Error)
			assert.Equal(t, c.price+" f unordered t", line)
			assert.Equal(t, []string{"K " + c.backPrice + "×1", "L " + c.backPrice + "×1"}, f.fallen(t, f.id))

			_, err = f.moveItem(f.previewedMove(t, moved, f.owner, 1))
			require.NoError(t, err)
			assert.Equal(t, c.back, owed())
			assert.Equal(t, []string{"J " + c.backPrice + "×1", "K " + c.backPrice + "×1", "L " + c.backPrice + "×1"}, f.fallen(t, f.id))
			assert.Empty(t, f.broken(t))
		})
	}
}

// Part of a line, to a member without an order: what stays keeps its price,
// what moves costs theirs. Moved back to an owner who holds one fallen, it is
// a second fallen line.
func TestRule_BD39_MovePieceBetweenMembers_PartOfALine(t *testing.T) {
	sh := newBoxShop(t)
	owner, ownerC := sh.buyer(t)
	id := sh.openBy(t, ownerC, want(sh.b, 1))
	sh.passDeadline(t)
	require.Equal(t, 1, sh.job(t))
	require.EqualValues(t, 625, sh.memberOwes(t, ownerC))
	friend, friendC := sh.buyer(t)
	two := sh.lineOf(t, owner.ID, id, sh.a)

	in := sh.previewedMove(t, two, friend.ID, 1)
	assert.EqualValues(t, 250, in.ExpectedReceiverAmount)
	assert.EqualValues(t, 250, in.ExpectedGiverAmount)
	assert.Equal(t, 2, in.ExpectedLineQuantity)
	none := in
	none.Contact = nil
	_, err := sh.moveItem(none)
	require.ErrorIs(t, err, service.ErrInvalidArgument)
	_, err = sh.moveItem(in)
	require.NoError(t, err)
	assert.EqualValues(t, 375, sh.memberOwes(t, ownerC))
	assert.EqualValues(t, 250, sh.memberOwes(t, friendC))
	assert.Equal(t, []string{"A unordered×1", "A unordered×1 fallen", "B unordered×1"}, sh.linesOf(t, id))

	_, err = sh.moveItem(sh.previewedMove(t, sh.lineOf(t, friend.ID, id, sh.a), owner.ID, 1))
	require.NoError(t, err)
	assert.EqualValues(t, 625, sh.memberOwes(t, ownerC))
	assert.EqualValues(t, 0, sh.memberOwes(t, friendC), "the emptied order stays")
	assert.Equal(t, []string{"A unordered×1 fallen", "A unordered×1 fallen", "B unordered×1"}, sh.linesOf(t, id))
	assert.Empty(t, sh.wrongPieces(t))

	// Both go with the owner.
	p := sh.previewOwner(t, id, friend.ID)
	assert.EqualValues(t, 500, p.ReceiverAmount)
	assert.Equal(t, pieceOnce(sh.a)[0].SpecID, p.Seen.Fallen[0].SpecID)
	assert.Equal(t, 2, p.Seen.Fallen[0].Quantity)
	_, err = sh.changeOwner(asPreviewed(p, friend.ID))
	require.NoError(t, err)
	assert.EqualValues(t, 500, sh.memberOwes(t, friendC))
	assert.EqualValues(t, 125, sh.memberOwes(t, ownerC))
}

func TestRule_BD39_MovePieceBetweenMembers_Refused(t *testing.T) {
	f := newFigures(t, nil)
	j := func() string { return f.lineOf(t, f.owner, f.id, f.s[9]) }
	claimed := f.lineOf(t, f.other, f.id, f.s[2])
	ordinary := f.save(t, f.otherC, f.order(want(f.snack, 1), claim(f.id, f.s[2], 1), claim(f.id, f.s[3], 1))).Order.ID
	var snack string
	require.NoError(t, f.db.Raw(`SELECT id FROM order_items WHERE order_id = ? AND bundle_id IS NULL`, ordinary).Scan(&snack).Error)
	claimed = f.lineOf(t, f.other, f.id, f.s[2])

	try := func(itemID, to string, quantity int) error {
		_, err := f.moveItem(service.MoveBundleItemInput{ItemID: itemID, Quantity: quantity, ToUserID: to, Contact: &lineContact,
			ExpectedFromUserID: f.other, ExpectedOwnerUserID: f.owner, ExpectedLineQuantity: 1})
		return err
	}
	require.ErrorIs(t, try(claimed, f.owner, 1), service.ErrFailedPrecondition, "before the deadline, open")
	_, err := f.svc.PreviewBundleChange(f.orgCtx, service.BundleChangeInput{MoveItemID: claimed, UserID: f.owner, Quantity: 1})
	require.ErrorIs(t, err, service.ErrFailedPrecondition)
	require.ErrorIs(t, try(snack, f.owner, 1), service.ErrInvalidArgument, "not a piece")
	require.ErrorIs(t, try(uuid.NewString(), f.owner, 1), service.ErrNotFound)

	f.passDeadline(t)
	require.Equal(t, 1, f.job(t))
	require.NoError(t, f.db.Model(&user.User{}).Where("id = ?", f.owner).Update("suspended_at", f.clk.Now()).Error)
	before := f.snapshotAll(t)
	require.ErrorIs(t, try(claimed, f.other, 1), service.ErrInvalidArgument, "the same person")
	require.ErrorIs(t, try(claimed, f.owner, 2), service.ErrInvalidArgument, "more than the line")
	require.ErrorIs(t, try(claimed, f.owner, 0), service.ErrInvalidArgument)
	require.ErrorIs(t, try(claimed, uuid.NewString(), 1), service.ErrNotFound)
	require.ErrorIs(t, try(claimed, "", 1), service.ErrInvalidArgument)
	assert.Equal(t, before, f.snapshotAll(t))
	// Suspended: taken only by one who has an order.
	nobody, _ := f.buyer(t)
	require.NoError(t, f.db.Model(&user.User{}).Where("id = ?", nobody.ID).Update("suspended_at", f.clk.Now()).Error)
	require.ErrorIs(t, try(claimed, nobody.ID, 1), service.ErrFailedPrecondition)
	_, err = f.moveItem(f.previewedMove(t, claimed, f.owner, 1))
	require.NoError(t, err, "the suspended owner has an order")

	require.NoError(t, f.db.Exec(`UPDATE order_items SET status = 'ordered' WHERE id = ?`, j()).Error)
	_, err = f.svc.PreviewBundleChange(f.orgCtx, service.BundleChangeInput{MoveItemID: j(), UserID: f.other, Quantity: 1})
	require.ErrorIs(t, err, service.ErrFailedPrecondition, "a line that has moved on")
	require.NoError(t, f.db.Exec(`UPDATE bundles SET ordered_at = settled_at`).Error)
	_, err = f.moveItem(service.MoveBundleItemInput{ItemID: f.lineOf(t, f.owner, f.id, f.s[10]), Quantity: 1, ToUserID: f.other,
		ExpectedFromUserID: f.owner, ExpectedOwnerUserID: f.owner, ExpectedLineQuantity: 1})
	require.ErrorIs(t, err, service.ErrFailedPrecondition, "ordered")
	f.to(t, groupbuy.GroupBuyStatusArchived)
	require.ErrorIs(t, try(claimed, f.owner, 1), service.ErrNotFound, "that line went with the move")
}

// Each case starts from a move that would go through: the line is there and
// every expectation is right.
func TestRule_BD39_MovePieceBetweenMembers_RefusedState(t *testing.T) {
	for name, spoil := range map[string]func(t *testing.T, f *figures, line string){
		"a failed bundle": func(t *testing.T, f *figures, _ string) {
			// The mark alone, so that the lines do not refuse for it.
			f.exec(t, `UPDATE bundles SET failed_at = now() WHERE id = ?`, f.id)
		},
		"a failed line": func(t *testing.T, f *figures, line string) {
			f.exec(t, `UPDATE order_items SET status = 'failed' WHERE id = ?`, line)
		},
		"a delivered line": func(t *testing.T, f *figures, line string) {
			f.exec(t, `UPDATE order_items SET status = 'delivered' WHERE id = ?`, line)
		},
		"an archived group buy": func(t *testing.T, f *figures, _ string) { f.to(t, groupbuy.GroupBuyStatusArchived) },
	} {
		t.Run(name, func(t *testing.T) {
			f, _, in := settledMove(t)
			spoil(t, f, in.ItemID)
			before := f.snapshotAll(t)
			_, err := f.moveItem(in)
			require.ErrorIs(t, err, service.ErrFailedPrecondition)
			assert.Equal(t, before, f.snapshotAll(t))
		})
	}
}

// settledMove is the settled figures' box and the move of the owner's J to
// the claimer as previewed.
func settledMove(t *testing.T) (*figures, string, service.MoveBundleItemInput) {
	t.Helper()
	f, cost := settledWithCost(t)
	return f, cost, f.previewedMove(t, f.lineOf(t, f.owner, f.id, f.s[9]), f.other, 1)
}

func TestRule_BD39_ChangedMeanwhile(t *testing.T) {
	for name, change := range map[string]func(f *figures, in *service.MoveBundleItemInput){
		"another holder":          func(f *figures, in *service.MoveBundleItemInput) { in.ExpectedFromUserID = f.other },
		"another owner":           func(f *figures, in *service.MoveBundleItemInput) { in.ExpectedOwnerUserID = f.other },
		"another quantity":        func(f *figures, in *service.MoveBundleItemInput) { in.ExpectedLineQuantity = 2 },
		"another receiver amount": func(f *figures, in *service.MoveBundleItemInput) { in.ExpectedReceiverAmount = 200 },
		"another giver amount":    func(f *figures, in *service.MoveBundleItemInput) { in.ExpectedGiverAmount = 200 },
	} {
		t.Run(name, func(t *testing.T) {
			f, _, in := settledMove(t)
			change(f, &in)
			before := f.snapshotAll(t)
			_, err := f.moveItem(in)
			requireSeen(t, err, f.settledSeen())
			assert.Equal(t, before, f.snapshotAll(t))
		})
	}
}

func TestRule_BD39_ConfirmedShareStays(t *testing.T) {
	f, cost, in := settledMove(t)
	require.NoError(t, f.confirm(cost)())
	shares := f.shares(t)
	_, err := f.moveItem(in)
	requireSeen(t, err, f.settledSeen())
	in.ExpectedConfirmedShare = true
	_, err = f.moveItem(in)
	require.NoError(t, err)
	assert.Equal(t, shares, f.shares(t))
}

// P31: the share confirmed while the dialog was open, the receiver getting
// their order by this move.
func TestRule_BD39_ShareConfirmedMeanwhile(t *testing.T) {
	setup := func(t *testing.T) (f *figures, in service.MoveBundleItemInput, confirm func() error) {
		f, cost := settledWithCost(t)
		pgtest.FailOnDeadlock(t, f.db)
		u, _ := f.buyer(t)
		return f, f.previewedMove(t, f.lineOf(t, f.owner, f.id, f.s[9]), u.ID, 1), f.confirm(cost)
	}
	t.Run("the share first", func(t *testing.T) {
		f, in, confirm := setup(t)
		confirmErr, moveErr := f.inTurn(t, "orders", f.orderOfUser(t, f.owner), confirm, f.moveCall(in))
		require.NoError(t, confirmErr)
		requireSeen(t, moveErr, f.settledSeen())
		shares := f.shares(t)
		in.ExpectedConfirmedShare = true
		_, err := f.moveItem(in)
		require.NoError(t, err)
		assert.Equal(t, shares, f.shares(t))
	})
	t.Run("the move first", func(t *testing.T) {
		f, in, confirm := setup(t)
		moveErr, confirmErr := f.inTurn(t, "orders", f.orderOfUser(t, f.owner), f.moveCall(in), confirm)
		require.NoError(t, moveErr)
		requireReason(t, confirmErr, domainerr.ErrAborted, domainerr.ReasonConflict)
		assert.Empty(t, f.shares(t))
	})
	t.Run("racing", func(t *testing.T) {
		// The shares of a confirmation that saw the write.
		after, in, confirm := setup(t)
		require.NoError(t, after.moveCall(in)())
		require.NoError(t, confirm())
		want := after.shares(t)
		for round := range raceRounds {
			f, in, confirm := setup(t)
			write := f.moveCall(in)
			errs := released(2, func(i int) error {
				if i == 0 {
					return confirm()
				}
				// The write starts 0 to 9 ms late, so that the confirmation
				// gets to commit first in some rounds.
				time.Sleep(time.Duration(round%10) * time.Millisecond)
				return write()
			})
			if errs[1] != nil {
				require.NoError(t, errs[0], "round %d", round)
				requireSeen(t, errs[1], f.settledSeen())
				assert.Zero(t, f.count2(t, `SELECT count(*) FROM order_items i JOIN orders o ON o.id = i.order_id
					WHERE o.user_id = ?`, in.ToUserID), "round %d", round)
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

// The owner's order already counts the pieces at its worst, so a price gone
// up since does not stop one moving to them.
func TestRule_BD14_MoveToOwnerIsNotChecked(t *testing.T) {
	f := newFigures(t, nil)
	f.passDeadline(t)
	require.Equal(t, 1, f.job(t))
	require.NoError(t, f.db.Exec(`UPDATE product_specs SET price_final = 1000000000 WHERE id = ?`, f.s[2].ID).Error)
	require.NoError(t, f.db.Exec(`UPDATE order_items SET unit_price = 1000000000 WHERE spec_id = ?`, f.s[9].ID).Error)
	_, err := f.moveItem(f.previewedMove(t, f.lineOf(t, f.other, f.id, f.s[2]), f.owner, 1))
	require.NoError(t, err)

	// To anybody else it is.
	third, _ := f.buyer(t)
	require.NoError(t, f.db.Exec(`UPDATE product_specs SET price_final = 1000000001 WHERE id = ?`, f.s[3].ID).Error)
	_, err = f.svc.PreviewBundleChange(f.orgCtx, service.BundleChangeInput{
		MoveItemID: f.lineOf(t, f.other, f.id, f.s[3]), UserID: third.ID, Quantity: 1})
	require.ErrorIs(t, err, service.ErrInvalidArgument)
	before := f.snapshotAll(t)
	_, err = f.moveItem(service.MoveBundleItemInput{ItemID: f.lineOf(t, f.other, f.id, f.s[3]), Quantity: 1, ToUserID: third.ID,
		Contact: &lineContact, ExpectedFromUserID: f.other, ExpectedOwnerUserID: f.owner, ExpectedLineQuantity: 1})
	require.ErrorIs(t, err, service.ErrInvalidArgument)
	assert.Equal(t, before, f.snapshotAll(t))
}

// A move that raises what somebody owes records amount_due for them; a changed
// owner records bundle_owner for the new one (BD-48) and nothing for the old;
// the one who owes less, a failed box, a claim, its withdrawal, an opening of
// one's own and its cancelling record nothing.
func TestRule_BD49_NoOtherLetters(t *testing.T) {
	t.Run("opening, claiming, withdrawing and cancelling", func(t *testing.T) {
		sh := newBoxShop(t)
		sh.mailing()
		_, ownerC := sh.buyer(t)
		_, otherC := sh.buyer(t)
		id := sh.openBy(t, ownerC, want(sh.a, 1))
		sh.save(t, otherC, sh.order(claim(id, sh.b, 1)))
		sh.save(t, otherC, sh.order(claim(id, sh.b, 0), want(sh.s, 1)))
		_, _, err := sh.svc.CancelMyBundle(ownerC, id)
		require.NoError(t, err)
		var left int
		require.NoError(t, sh.db.Raw(`SELECT count(*) FROM bundles`).Scan(&left).Error)
		require.Zero(t, left, "the box is cancelled")
		assert.Empty(t, outbox(t, sh.db))
	})
	t.Run("a changed owner, a failed box and a move", func(t *testing.T) {
		f := newFigures(t, nil)
		other := f.open(t)
		f.passDeadline(t)
		require.Equal(t, 2, f.job(t))
		mail := service.NewGroupBuyService(postgres.NewGroupBuyRepository(f.db), f.clk.Now, service.WithMail(), service.WithDiscord())
		queued := func() []string {
			var out []string
			require.NoError(t, f.db.Raw(`SELECT concat(kind, ' ', user_id) FROM notifications ORDER BY 1`).Scan(&out).Error)
			return out
		}
		before := queued()
		p := f.previewOwner(t, other, f.other)
		_, err := mail.ChangeBundleOwner(f.orgCtx, asPreviewed(p, f.other))
		require.NoError(t, err)
		_, err = mail.FailBundle(f.orgCtx, other, false)
		require.NoError(t, err)
		assert.ElementsMatch(t, append(before, "bundle_owner "+f.other), queued())
		before = queued()

		_, err = mail.MoveBundleItem(f.orgCtx, f.previewedMove(t, f.lineOf(t, f.owner, f.id, f.s[9]), f.other, 1))
		require.NoError(t, err)
		assert.ElementsMatch(t, append(before, "amount_due "+f.other), queued())
	})
	t.Run("fallen lines taken back", func(t *testing.T) {
		f, _ := mailedFigures(t)
		f.passDeadline(t)
		require.Equal(t, 1, f.job(t))
		require.NotEmpty(t, f.fallen(t, f.id))
		forgetRows(t, f.shop)

		f.reopen(t)
		require.Empty(t, f.fallen(t, f.id), "taken back")
		assert.Empty(t, outbox(t, f.db))
	})
}

func TestRule_BD28_LateWritersSettleFirst_Move(t *testing.T) {
	f := newFigures(t, nil)
	f.passDeadline(t)
	claimed := f.lineOf(t, f.other, f.id, f.s[2])
	in := service.MoveBundleItemInput{ItemID: claimed, Quantity: 1, ToUserID: f.owner, ExpectedFromUserID: f.other,
		ExpectedOwnerUserID: f.owner, ExpectedLineQuantity: 1, ExpectedReceiverAmount: 220, ExpectedGiverAmount: 220}

	_, outsider := f.buyer(t)
	for name, ctx := range map[string]context.Context{"a member": outsider, "a guest": context.Background()} {
		_, err := f.svc.MoveBundleItem(ctx, in)
		require.Error(t, err, name)
		assert.Empty(t, f.marks(t, f.id), name)
	}
	_, err := f.svc.PreviewBundleChange(f.orgCtx, service.BundleChangeInput{MoveItemID: claimed, UserID: f.owner, Quantity: 1})
	require.ErrorIs(t, err, domainerr.ErrAborted)
	assert.Empty(t, f.marks(t, f.id))

	_, err = f.moveItem(in)
	require.NoError(t, err)
	assert.Equal(t, "settled", f.marks(t, f.id))
	assert.Empty(t, f.wrongPieces(t))
}

// beforePreview runs before the snapshot a preview reads, after the line has
// been located.
type beforePreview struct {
	*postgres.GroupBuyRepository
	before func()
}

func (r beforePreview) ReadBundleChange(ctx context.Context, id string, read func(tx groupbuy.BundleTx) error) error {
	r.before()
	return r.GroupBuyRepository.ReadBundleChange(ctx, id, read)
}

// A line that another manager moved between the preview's two reads is gone,
// not a fault of the server.
func TestRule_BD53_PreviewOfALineMovedMeanwhile(t *testing.T) {
	f := newFigures(t, nil)
	f.to(t, groupbuy.GroupBuyStatusEnded)
	line := f.lineOf(t, f.owner, f.id, f.s[9])
	move := f.moveCall(f.previewedMove(t, line, f.other, 1))
	svc := service.NewGroupBuyService(beforePreview{postgres.NewGroupBuyRepository(f.db), func() { require.NoError(t, move()) }}, f.clk.Now)

	_, err := svc.PreviewBundleChange(f.orgCtx, service.BundleChangeInput{MoveItemID: line, UserID: f.other, Quantity: 1})
	require.ErrorIs(t, err, service.ErrNotFound)
}

// The numbers a preview of a move gave are what the write does.
func TestRule_BD53_PreviewOfAMoveMatchesTheWrite(t *testing.T) {
	for name, mode := range map[string]groupbuy.PricingMode{"per item": groupbuy.PricingModePerItem, "whole order": groupbuy.PricingModeWholeOrder} {
		for kind, c := range map[string]struct {
			// claimed moves the claimer's C, else the owner's fallen J.
			claimed, toOwner, vip bool
		}{
			"a claim to another member":      {claimed: true},
			"a claim to a VIP":               {claimed: true, vip: true},
			"a claim to the owner":           {claimed: true, toOwner: true},
			"a fallen piece to a member":     {},
			"a fallen piece to a VIP member": {vip: true},
		} {
			t.Run(name+", "+kind, func(t *testing.T) {
				f := newFigures(t, func(f *figures) { f.vipRate(t, "0.2") }, withPricing(mode))
				third, thirdC := f.buyer(t)
				f.save(t, thirdC, f.order(want(f.snack, 1)))
				if c.vip {
					f.addVip(t, third.ID)
				}
				cost := f.cost(t)
				f.to(t, groupbuy.GroupBuyStatusEnded)

				from, fromC, spec := f.owner, f.ownerC, f.s[9]
				if c.claimed {
					from, fromC, spec = f.other, f.otherC, f.s[2]
				}
				to, toC, seen := third.ID, thirdC, f.settledSeen()
				if c.toOwner {
					to, toC = f.owner, f.ownerC
				}
				line := f.lineOf(t, from, f.id, spec)
				preview := func() *service.BundlePreview {
					p, err := f.svc.PreviewBundleChange(f.orgCtx, service.BundleChangeInput{MoveItemID: line, UserID: to, Quantity: 1})
					require.NoError(t, err)
					return p
				}
				p := preview()
				assert.False(t, p.HasConfirmedShare)
				require.NoError(t, f.confirm(cost)())
				p = preview()
				assert.True(t, p.HasConfirmedShare)
				assert.True(t, p.ReceiverHasOrder)
				assert.Equal(t, from, p.GiverUserID)
				assert.Equal(t, 1, p.LineQuantity)
				assert.Equal(t, f.owner, p.Seen.OwnerUserID)
				assert.True(t, p.Seen.Settled)
				assert.Equal(t, seen.FallAmount, p.Seen.FallAmount)
				assert.ElementsMatch(t, seen.Fallen, p.Seen.Fallen)
				assert.Equal(t, p.ReceiverAmount, p.WorstCaseAmount)

				had, has := f.memberOwes(t, fromC), f.memberOwes(t, toC)
				in := f.previewedMove(t, line, to, 1)
				in.ExpectedConfirmedShare = true
				_, err := f.moveItem(in)
				require.NoError(t, err)
				assert.Equal(t, p.ReceiverAmount, f.memberOwes(t, toC)-has, "the receiver")
				assert.Equal(t, p.GiverAmount, had-f.memberOwes(t, fromC), "the giver")
				assert.Positive(t, p.ReceiverAmount)
				var fallen bool
				require.NoError(t, f.db.Raw(`SELECT i.bundle_fallback FROM order_items i JOIN orders o ON o.id = i.order_id
					WHERE o.user_id = ? AND i.bundle_id = ? AND i.spec_id = ?`, to, f.id, spec.ID).Scan(&fallen).Error)
				assert.Equal(t, c.toOwner, fallen)
			})
		}
	}
}

// A move dates both orders it writes, the giver's and the receiver's, and no
// other.
func TestRule_BD39_MoveDatesBothOrders(t *testing.T) {
	f := newFigures(t, nil)
	third, thirdC := f.buyer(t)
	f.save(t, thirdC, f.order(want(f.snack, 1)))
	f.to(t, groupbuy.GroupBuyStatusEnded)
	in := f.previewedMove(t, f.lineOf(t, f.other, f.id, f.s[2]), third.ID, 1)
	updated := func(userID string) time.Time {
		var at time.Time
		require.NoError(t, f.db.Raw(`SELECT updated_at FROM orders WHERE group_buy_id = ? AND user_id = ?`, f.gb.ID, userID).Row().Scan(&at))
		return at.UTC()
	}
	owner := updated(f.owner)
	f.clk.Advance(time.Hour)
	_, err := f.moveItem(in)
	require.NoError(t, err)
	now := f.clk.Now().UTC().Truncate(time.Microsecond)
	assert.Equal(t, now, updated(f.other), "the giver")
	assert.Equal(t, now, updated(third.ID), "the receiver")
	assert.Equal(t, owner, updated(f.owner), "the owner, whose lines did not change")
}
