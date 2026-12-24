package service_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/service"
)

const (
	unordered = groupbuy.OrderItemStatusUnordered
	ordered   = groupbuy.OrderItemStatusOrdered
	overseas  = groupbuy.OrderItemStatusArrivedOverseas
)

// pieceOnce is one of each of these pieces.
func pieceOnce(specs ...*groupbuy.ProductSpec) []domainerr.FallenPiece {
	out := []domainerr.FallenPiece{}
	for _, s := range specs {
		out = append(out, domainerr.FallenPiece{SpecID: s.ID, Quantity: 1})
	}
	return out
}

// seenBundle is what a manager saw of a bundle.
func seenBundle(bundle, owner string, amount int64, fallen []domainerr.FallenPiece) *domainerr.BundleSeen {
	return &domainerr.BundleSeen{BundleID: bundle, OwnerUserID: owner, FallAmount: amount, Fallen: fallen}
}

// seen is the figures' box as it stands after the claims: J, K and L fall to
// the owner, NT$660.
func (f *figures) seen() *domainerr.BundleSeen {
	return seenBundle(f.id, f.owner, 660, pieceOnce(f.s[9], f.s[10], f.s[11]))
}

func (sh *shop) advanceBoxes(from, to groupbuy.OrderItemStatus, bundles ...service.BundleAdvance) (*service.AdvanceBundlesResult, error) {
	return sh.svc.AdvanceBundles(sh.orgCtx, service.AdvanceBundlesInput{GroupBuyID: sh.gb.ID, From: from, To: to, Bundles: bundles})
}

// early orders these bundles, each as seen.
func (sh *shop) early(seen ...*domainerr.BundleSeen) (*service.AdvanceBundlesResult, error) {
	var in []service.BundleAdvance
	for _, s := range seen {
		in = append(in, service.BundleAdvance{BundleID: s.BundleID, Seen: s})
	}
	return sh.advanceBoxes(unordered, ordered, in...)
}

func (sh *shop) earlyCall(seen ...*domainerr.BundleSeen) func() error {
	return func() error { _, err := sh.early(seen...); return err }
}

// lines is every line of the bundle as "spec status×quantity", fallen ones
// marked.
func (sh *shop) linesOf(t *testing.T, bundle string) []string {
	t.Helper()
	out := []string{}
	require.NoError(t, sh.db.Raw(`SELECT concat(s.name, ' ', oi.status, '×', oi.quantity,
			CASE WHEN oi.bundle_fallback THEN ' fallen' ELSE '' END)
		FROM order_items oi JOIN product_specs s ON s.id = oi.spec_id WHERE oi.bundle_id = ? ORDER BY 1`, bundle).Scan(&out).Error)
	return out
}

// marks says which of the bundle's three moments are set.
func (sh *shop) marks(t *testing.T, bundle string) string {
	t.Helper()
	var out string
	require.NoError(t, sh.db.Raw(`SELECT concat_ws(' ', CASE WHEN settled_at IS NOT NULL THEN 'settled' END,
		CASE WHEN ordered_at IS NOT NULL THEN 'ordered' END, CASE WHEN failed_at IS NOT NULL THEN 'failed' END)
		FROM bundles WHERE id = ?`, bundle).Scan(&out).Error)
	return out
}

// requireSeen is a CONFLICT that carries just these bundles as they are now.
func requireSeen(t *testing.T, err error, want ...*domainerr.BundleSeen) {
	t.Helper()
	requireReason(t, err, domainerr.ErrAborted, domainerr.ReasonConflict)
	d, _ := domainerr.DetailOf(err)
	require.Len(t, d.Bundles, len(want))
	for i, w := range want {
		got := d.Bundles[i]
		assert.NotEmpty(t, got.OwnerName)
		got.OwnerName = w.OwnerName
		assert.ElementsMatch(t, w.Fallen, got.Fallen)
		got.Fallen = w.Fallen
		assert.Equal(t, *w, got)
	}
}

// The design's example: a box nine of twelve claimed is bought while the
// group buy is open. It settles, takes no more claims and stays ordered; the
// other box is left alone.
func TestRule_BD32_OrderAPartlyClaimedBundleEarly(t *testing.T) {
	f := newFigures(t, nil)
	other := f.open(t)

	res, err := f.early(f.seen())
	require.NoError(t, err)
	assert.Equal(t, 3, res.Fallen)
	require.Len(t, res.Settled, 1)
	assert.Equal(t, service.AdvanceBundlesResult{}.Fallen+3, res.Settled[0].Pieces)
	assert.Equal(t, f.id, res.Settled[0].BundleID)
	assert.Equal(t, f.orderOfUser(t, f.owner), res.Settled[0].OrderID)
	assert.Len(t, res.Moved, 12, "two claimed, seven claimed, three fallen")
	for _, a := range res.Moved {
		assert.NotNil(t, a.User)
		assert.Equal(t, a.Quantity, a.ItemQuantity)
		assert.False(t, a.Split)
	}
	assert.Equal(t, "settled ordered", f.marks(t, f.id))
	assert.Empty(t, f.marks(t, other))
	assert.Equal(t, []string{"J 220×1", "K 220×1", "L 220×1"}, f.fallen(t, f.id))
	assert.Empty(t, f.fallen(t, other))
	assert.Equal(t, 12, f.count2(t, `SELECT count(*) FROM order_items WHERE bundle_id = ? AND status = 'ordered'`, f.id))
	assert.Zero(t, f.count2(t, `SELECT count(*) FROM order_items WHERE bundle_id = ? AND status <> 'unordered'`, other))
	assert.Empty(t, f.wrongPieces(t))

	_, _, err = f.svc.SaveMyOrder(f.otherC, f.order(claim(f.id, f.s[2], 0)))
	requireReason(t, err, domainerr.ErrFailedPrecondition, domainerr.ReasonBundleSettled)
	_, _, err = f.svc.SaveMyOrder(f.otherC, f.order(claim(other, f.s[2], 0)))
	require.NoError(t, err)

	// Closed and reopened: an ordered box keeps what fell.
	f.to(t, groupbuy.GroupBuyStatusEnded)
	f.reopen(t)
	assert.Equal(t, "settled ordered", f.marks(t, f.id))
	assert.Len(t, f.fallen(t, f.id), 3)
}

func TestRule_BD33_EarlyOrderChecksWhatWasSeen(t *testing.T) {
	f := newFigures(t, nil)
	before := f.snapshotAll(t)

	_, err := f.advanceBoxes(unordered, ordered, service.BundleAdvance{BundleID: f.id})
	require.ErrorIs(t, err, service.ErrInvalidArgument, "nothing seen")

	for name, seen := range map[string]*domainerr.BundleSeen{
		"another amount": seenBundle(f.id, f.owner, 659, f.seen().Fallen),
		"another owner":  seenBundle(f.id, f.other, 660, f.seen().Fallen),
		"one piece less": seenBundle(f.id, f.owner, 660, pieceOnce(f.s[9], f.s[10])),
		"two of one":     seenBundle(f.id, f.owner, 660, append(pieceOnce(f.s[9], f.s[10]), domainerr.FallenPiece{SpecID: f.s[11].ID, Quantity: 2})),
	} {
		_, err := f.early(seen)
		requireSeen(t, err, f.seen())
		assert.Equal(t, before, f.snapshotAll(t), name)
	}
}

// The count is the same and the amount is the same: the pieces are not.
func TestRule_BD33_SameCountOtherPieces(t *testing.T) {
	f := newFigures(t, nil)
	seen := f.seen()
	f.save(t, f.otherC, f.order(claim(f.id, f.s[2], 0), claim(f.id, f.s[9], 1)))
	_, err := f.early(seen)
	requireSeen(t, err, seenBundle(f.id, f.owner, 660, pieceOnce(f.s[2], f.s[10], f.s[11])))
	assert.Empty(t, f.marks(t, f.id))
}

func TestRule_BD33_OwnerChangedMeanwhile(t *testing.T) {
	f := newFigures(t, nil)
	seen := f.seen()
	aze := f.orderOfUser(t, f.other)
	require.NotEmpty(t, aze)
	require.NoError(t, f.db.Exec(`UPDATE bundles SET owner_id = ? WHERE id = ?`, f.other, f.id).Error)
	_, err := f.early(seen)
	requireSeen(t, err, seenBundle(f.id, f.other, 660, seen.Fallen))
	assert.Empty(t, f.marks(t, f.id))
}

// Settled by the job while the dialog was open: the same content goes
// through, another is refused.
func TestRule_BD33_SettledMeanwhile(t *testing.T) {
	t.Run("as seen", func(t *testing.T) {
		f := newFigures(t, nil)
		seen := f.seen()
		f.passDeadline(t)
		require.Equal(t, 1, f.job(t))
		res, err := f.early(seen)
		require.NoError(t, err)
		assert.Zero(t, res.Fallen)
		assert.Empty(t, res.Settled)
		assert.Equal(t, "settled ordered", f.marks(t, f.id))
		assert.Empty(t, f.wrongPieces(t))
	})
	t.Run("claimed since", func(t *testing.T) {
		f := newFigures(t, nil)
		seen := f.seen()
		f.save(t, f.otherC, f.order(claim(f.id, f.s[9], 1)))
		f.passDeadline(t)
		require.Equal(t, 1, f.job(t))
		_, err := f.early(seen)
		now := seenBundle(f.id, f.owner, 440, pieceOnce(f.s[10], f.s[11]))
		now.Settled = true
		requireSeen(t, err, now)
		assert.Equal(t, "settled", f.marks(t, f.id))
	})
}

func TestRule_BD33_PriceChangedMeanwhile(t *testing.T) {
	f := newFigures(t, nil)
	seen := f.seen()
	f.settings(t, func(in *service.GroupBuySettingsInput) { in.ExchangeRate = "0.3" })
	_, err := f.early(seen)
	requireSeen(t, err, seenBundle(f.id, f.owner, 900, seen.Fallen))
	assert.Empty(t, f.marks(t, f.id))
}

func TestRule_BD33_PieceOrderDoesNotMatter(t *testing.T) {
	f := newFigures(t, nil)
	before := f.snapshotAll(t)
	for name, seen := range map[string]*domainerr.BundleSeen{
		"a piece twice":  seenBundle(f.id, f.owner, 660, pieceOnce(f.s[9], f.s[9], f.s[10])),
		"a piece with 0": seenBundle(f.id, f.owner, 660, []domainerr.FallenPiece{{SpecID: f.s[9].ID}}),
		"another bundle": seenBundle(uuid.NewString(), f.owner, 660, f.seen().Fallen),
	} {
		_, err := f.advanceBoxes(unordered, ordered, service.BundleAdvance{BundleID: f.id, Seen: seen})
		require.ErrorIs(t, err, service.ErrInvalidArgument, name)
		assert.Equal(t, before, f.snapshotAll(t), name)
	}
	_, err := f.early(seenBundle(f.id, f.owner, 660, pieceOnce(f.s[11], f.s[9], f.s[10])))
	require.NoError(t, err)
}

// Boxes move as named, all or none; after leaving "unordered" the pieces can
// go on their own, each with all its lines.
func TestRule_BD36_AdvanceByBundle(t *testing.T) {
	sh := newBoxShop(t)
	_, one := sh.buyer(t)
	first := sh.openBy(t, one, want(sh.a, 1))
	_, two := sh.buyer(t)
	require.NoError(t, sh.member(two, claim(first, sh.a, 1)))
	second := sh.openBy(t, two, want(sh.b, 1))
	// The first: A one each, B falls to its owner, NT$125. The second: both
	// A fall to its owner, NT$500.
	owner := func(bundle string) string {
		var id string
		require.NoError(t, sh.db.Raw(`SELECT owner_id FROM bundles WHERE id = ?`, bundle).Scan(&id).Error)
		return id
	}
	seenFirst := seenBundle(first, owner(first), 125, pieceOnce(sh.b))
	seenSecond := seenBundle(second, owner(second), 500, []domainerr.FallenPiece{{SpecID: sh.a.ID, Quantity: 2}})
	before := sh.snapshot(t)

	mail := service.NewGroupBuyService(postgres.NewGroupBuyRepository(sh.db), sh.clk.Now, service.WithMail(), service.WithDiscord())
	move := func(from, to groupbuy.OrderItemStatus, bundles ...service.BundleAdvance) error {
		_, err := mail.AdvanceBundles(sh.orgCtx, service.AdvanceBundlesInput{GroupBuyID: sh.gb.ID, From: from, To: to, Bundles: bundles})
		return err
	}
	leave := func(b *domainerr.BundleSeen) service.BundleAdvance {
		return service.BundleAdvance{BundleID: b.BundleID, Seen: b}
	}
	named := leave(seenFirst)
	named.SpecIDs = []string{sh.a.ID}
	require.ErrorIs(t, move(unordered, ordered, named), service.ErrInvalidArgument, "part of a box cannot leave unordered")
	require.ErrorIs(t, move(unordered, ordered), service.ErrInvalidArgument, "no box")
	require.ErrorIs(t, move(unordered, ordered, leave(seenFirst), leave(seenFirst)), service.ErrInvalidArgument, "twice")
	require.ErrorIs(t, move(unordered, ordered, make([]service.BundleAdvance, 101)...), service.ErrInvalidArgument)
	require.ErrorIs(t, move(ordered, unordered, leave(seenFirst)), service.ErrInvalidArgument, "backwards")
	require.ErrorIs(t, move(unordered, ordered, leave(seenFirst), leave(seenBundle(second, owner(second), 1, seenSecond.Fallen))),
		service.ErrAborted, "one differs")
	require.ErrorIs(t, move(ordered, overseas, service.BundleAdvance{BundleID: first}), service.ErrFailedPrecondition, "nothing ordered yet")
	assert.Equal(t, before, sh.snapshot(t))

	require.NoError(t, move(unordered, ordered, leave(seenFirst)))
	// One of the two is not there: neither moves.
	require.ErrorIs(t, move(ordered, overseas, service.BundleAdvance{BundleID: first}, service.BundleAdvance{BundleID: second}),
		service.ErrFailedPrecondition)
	require.NoError(t, move(unordered, ordered, leave(seenSecond)))
	require.ErrorIs(t, move(ordered, overseas, service.BundleAdvance{BundleID: first, SpecIDs: []string{sh.a.ID, sh.a.ID}}),
		service.ErrInvalidArgument, "a piece twice")
	require.ErrorIs(t, move(ordered, overseas, service.BundleAdvance{BundleID: first, SpecIDs: []string{sh.snack.ID}}),
		service.ErrNotFound, "not a piece of the box")

	require.NoError(t, move(ordered, overseas, service.BundleAdvance{BundleID: first, SpecIDs: []string{sh.a.ID}},
		service.BundleAdvance{BundleID: second}))
	assert.Equal(t, []string{"A arrived_overseas×1", "A arrived_overseas×1", "B ordered×1 fallen"}, sh.linesOf(t, first))
	assert.Equal(t, []string{"A arrived_overseas×2 fallen", "B arrived_overseas×1"}, sh.linesOf(t, second))
	require.ErrorIs(t, move(ordered, overseas, service.BundleAdvance{BundleID: first, SpecIDs: []string{sh.a.ID}}),
		service.ErrFailedPrecondition, "A has gone")
	assert.Zero(t, sh.count(t, `SELECT count(*) FROM notifications WHERE kind <> 'bundle_settled'`),
		"nothing but what fell before the goods are here")
	assert.Equal(t, 2, sh.count(t, `SELECT count(*) FROM notifications`), "each box's owner, once (BD-47)")

	require.NoError(t, sh.db.Exec(`UPDATE group_buys SET discord_webhook_url = 'https://discord.com/api/webhooks/1/x'`).Error)
	require.NoError(t, move(overseas, groupbuy.OrderItemStatusArrivedDomestic, service.BundleAdvance{BundleID: second}))
	assert.Equal(t, 1, sh.count(t, `SELECT count(*) FROM notifications WHERE kind = 'arrived'`))
	assert.Equal(t, 1, sh.count(t, `SELECT count(*) FROM notifications WHERE kind = 'discord_arrived'`))

	sh.to(t, groupbuy.GroupBuyStatusArchived)
	require.ErrorIs(t, move(ordered, overseas, service.BundleAdvance{BundleID: first}), service.ErrFailedPrecondition, "archived")
}

// Past the deadline and before the job came by, an advance settles first; a
// caller who may not advance settles nothing.
func TestRule_BD28_LateWritersSettleFirst_Advance(t *testing.T) {
	f := newFigures(t, nil)
	other := f.open(t)
	f.passDeadline(t)

	_, outsider := f.buyer(t)
	in := service.AdvanceBundlesInput{GroupBuyID: f.gb.ID, From: unordered, To: ordered,
		Bundles: []service.BundleAdvance{{BundleID: f.id, Seen: f.seen()}}}
	for name, ctx := range map[string]context.Context{"a member": outsider, "a guest": context.Background()} {
		_, err := f.svc.AdvanceBundles(ctx, in)
		require.Error(t, err, name)
		assert.Empty(t, f.marks(t, f.id), name)
	}

	res, err := f.svc.AdvanceBundles(f.orgCtx, in)
	require.NoError(t, err)
	assert.Zero(t, res.Fallen, "they fell at the deadline, not in this step")
	assert.Equal(t, "settled ordered", f.marks(t, f.id))
	assert.Equal(t, "settled", f.marks(t, other))
	assert.Empty(t, f.wrongPieces(t))
}
