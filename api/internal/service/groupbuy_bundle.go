package service

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
)

// ListPastBundles lists the bundle products of the group buys the caller
// created or manages, latest group buy first, to copy from (BD-08). A
// sysadmin gets only their own too. name, when not blank, keeps those of
// that name, compared trimmed; excludeGroupBuyID only narrows the list.
func (s *GroupBuyService) ListPastBundles(ctx context.Context, name, excludeGroupBuyID string, limit, offset int) ([]*groupbuy.PastBundle, int, error) {
	userID, _, err := checkLogin(ctx)
	if err != nil {
		return nil, 0, err
	}
	limit, offset = pageBounds(limit, offset)
	return s.repo.ListPastBundles(ctx, userID, strings.TrimSpace(name), excludeGroupBuyID, limit, offset)
}

// checkOpenings validates the bundles a save opens and adds their pieces to
// its wants; it returns the openings by bundle ID, which is the order they
// are written in, so that two saves naming the same IDs cannot wait for each
// other. The error, if any, is reported as checkWants' is.
func checkOpenings(in []NewBundle, items []DesiredQuantity) ([]NewBundle, []DesiredQuantity, error) {
	if len(in) == 0 {
		return nil, items, nil
	}
	if len(in) > groupbuy.MaxNewBundles {
		return nil, items, fmt.Errorf("%w: 一次最多開 %d 套", ErrInvalidArgument, groupbuy.MaxNewBundles)
	}
	out := slices.Clone(in)
	all := slices.Clone(items)
	seen := map[string]bool{}
	for i := range out {
		nb := &out[i]
		nb.ID, nb.ProductID = strings.ToLower(nb.ID), strings.ToLower(nb.ProductID)
		if nb.ID == "" || seen[nb.ID] {
			return nil, items, fmt.Errorf("%w: 每一套要有自己的 ID", ErrInvalidArgument)
		}
		seen[nb.ID] = true
		pieces := 0
		for _, pc := range nb.Pieces {
			if pc.BundleID != "" {
				return nil, items, fmt.Errorf("%w: 開新的一套時，子項目不用指定哪一套", ErrInvalidArgument)
			}
			pc.BundleID = nb.ID
			pieces += max(pc.Quantity, 0)
			all = append(all, pc)
		}
		if pieces == 0 {
			return nil, items, fmt.Errorf("%w: 開一套至少要認領 1 個子項目", ErrInvalidArgument)
		}
	}
	// Claimed through items as well, the pieces would no longer be all that
	// is claimed in the bundle, and the save could not be sent again (BD-10).
	for _, it := range items {
		if seen[strings.ToLower(it.BundleID)] {
			return nil, items, fmt.Errorf("%w: 開套的那一套，認領要寫在它的子項目裡", ErrInvalidArgument)
		}
	}
	slices.SortFunc(out, func(a, b NewBundle) int { return cmp.Compare(a.ID, b.ID) })
	return out, all, nil
}

// openBundles opens the member's bundles with every spec of their products
// locked (BD-09 to BD-11), and adds them to gb and o as read under those
// locks, so that their pieces are then claimed like any others. A bundle the
// member already opened with the same ID is a retry: it writes nothing, and
// is a conflict when it names other pieces than they hold in it (BD-10).
func openBundles(tx groupbuy.OrderTx, gb *groupbuy.GroupBuy, specs map[string]*groupbuy.LockedSpec, o *groupbuy.Order,
	openings []NewBundle, now time.Time,
) error {
	for _, nb := range openings {
		p := gb.ProductByID(nb.ProductID)
		if p == nil {
			return ErrNotFound
		}
		if !p.IsBundle() {
			return fmt.Errorf("%w: 這項商品不是套組", ErrInvalidArgument)
		}
		for _, pc := range nb.Pieces {
			if s := specs[pc.SpecID]; s == nil || s.ProductID != p.ID {
				return fmt.Errorf("%w: 子項目不是這項商品的", ErrInvalidArgument)
			}
		}
		existing, err := tx.Bundle(nb.ID)
		if err != nil {
			return err
		}
		if existing != nil {
			if existing.OwnerID != o.UserID || existing.ProductID != p.ID {
				return domainerr.WithReason(domainerr.ErrAborted, domainerr.ReasonConflict, domainerr.ConflictMessage)
			}
			// An opening never changes a bundle. A failed one takes no
			// claim at all, which the pieces are refused for below.
			if existing.FailedAt == nil && !holdsExactly(o, nb) {
				return domainerr.WithReason(domainerr.ErrAborted, domainerr.ReasonConflict, domainerr.ConflictMessage)
			}
			continue
		}
		if p.BundleOpening != groupbuy.BundleOpeningMembers {
			return failed("「" + p.Name + "」的套組要由主辦人開")
		}
		if _, err := newBundle(tx, p, &groupbuy.Bundle{ID: nb.ID, OwnerID: o.UserID, SelfOpened: true, CreatedAt: now}, o); err != nil {
			return err
		}
	}
	return nil
}

// holdsExactly says whether o's member has claimed in the bundle just the
// pieces the opening names; zero quantities do not count.
func holdsExactly(o *groupbuy.Order, nb NewBundle) bool {
	named, held := map[string]int{}, map[string]int{}
	for _, pc := range nb.Pieces {
		if pc.Quantity > 0 {
			named[pc.SpecID] += pc.Quantity
		}
	}
	for _, it := range o.Items {
		if it.BundleID == nb.ID && !it.BundleFallback && it.Status != groupbuy.OrderItemStatusFailed {
			held[it.SpecID] += it.Quantity
		}
	}
	return maps.Equal(named, held)
}

// checkBundleRoom refuses one more bundle of p than its count of live ones
// (BD-11).
func checkBundleRoom(p *groupbuy.Product) error {
	live := 0
	for _, x := range p.Bundles {
		if x.FailedAt == nil {
			live++
		}
	}
	if live >= p.BundleMax {
		return domainerr.WithReason(ErrResourceExhausted, domainerr.ReasonBundleLimit,
			fmt.Sprintf("「%s」最多 %d 套，已經開滿了", p.Name, p.BundleMax))
	}
	return nil
}

// newBundle numbers and stores b as the next bundle of p, within p's count
// of live ones (BD-11), and adds it to p and to its owner's order o.
func newBundle(tx groupbuy.OrderTx, p *groupbuy.Product, b *groupbuy.Bundle, o *groupbuy.Order) (*groupbuy.Bundle, error) {
	if err := checkBundleRoom(p); err != nil {
		return nil, err
	}
	for _, x := range p.Bundles {
		b.Number = max(b.Number, x.Number)
	}
	b.Number++
	b.ProductID = p.ID
	b.Claimed = map[string]int{}
	stored, err := tx.InsertBundle(b)
	if err != nil {
		return nil, err
	}
	if !stored {
		return nil, domainerr.WithReason(domainerr.ErrAborted, domainerr.ReasonConflict, domainerr.ConflictMessage)
	}
	p.Bundles = append(p.Bundles, b)
	o.OwnedBundles = append(o.OwnedBundles, b)
	return b, nil
}

// fillOwnedBundles sets what the order's member owns and what it comes to.
func (s *GroupBuyService) fillOwnedBundles(v *OrderView, now time.Time) error {
	gb, o := v.GroupBuy, v.Order
	for _, owned := range o.OwnedBundles {
		p := gb.ProductByID(owned.ProductID)
		if p == nil {
			continue
		}
		b := p.Bundle(owned.ID)
		if b == nil {
			continue
		}
		claimed, fall, total, err := gb.OwnerAmounts(o, p, b)
		if err != nil {
			return err
		}
		view := &OwnedBundle{
			ID: b.ID, ProductID: p.ID, ProductName: p.Name, Number: b.Number,
			SelfOpened: b.SelfOpened, Settled: b.SettledAt != nil, Ordered: b.OrderedAt != nil,
			Unclaimed: p.Unclaimed(b), ClaimedAmount: claimed, FallAmount: fall, OwnerTotal: total,
		}
		own := map[string]int{}
		var rest []*groupbuy.OrderItem
		for _, it := range o.Items {
			if it.BundleID != b.ID {
				rest = append(rest, it)
			} else if it.Status != groupbuy.OrderItemStatusFailed {
				own[it.SpecID] += it.Quantity
			}
		}
		for specID, n := range b.Claimed {
			view.OthersClaimed = view.OthersClaimed || n > own[specID]
		}
		view.CanCancel = v.GroupBuyStatus == groupbuy.GroupBuyStatusActive && !view.Settled && !view.OthersClaimed
		// Cancelling the last thing in the order removes the order (OR-13).
		if view.CanCancel && len(rest) == 0 && len(o.OwnedBundles) == 1 {
			after := *o
			after.Items, after.OwnedBundles = nil, nil
			view.CanCancel = gb.CancelBlocker(&after, now) == nil
		}
		v.Bundles = append(v.Bundles, view)
	}
	fall, err := gb.FallTotal(o)
	v.BundlesFallTotal = fall
	return err
}

// SettleDue settles the bundles of every group buy that is no longer
// effectively open (BD-25, A-23), and returns how many it settled. One group
// buy that fails does not stop the others. It is safe to run in several
// processes at once (BD-26).
func (s *GroupBuyService) SettleDue(ctx context.Context) (int, error) {
	ids, err := s.repo.DueSettlements(ctx, s.now())
	if err != nil {
		return 0, err
	}
	n := 0
	var failed []error
	for _, id := range ids {
		if ctx.Err() != nil {
			break
		}
		settled, err := s.repo.SettleDue(ctx, id, s.now(), s.jobNotices)
		if err != nil {
			failed = append(failed, fmt.Errorf("group buy %s: %w", id, err))
		}
		n += len(settled)
	}
	return n, errors.Join(failed...)
}

// ensureSettled settles gb's bundles, in a transaction of its own, when it
// no longer takes claims and the job has not come by (BD-28): for a write
// that depends on who holds what. The caller must first have found that the
// member may make that write, or anybody could make anybody's group buy
// write.
func (s *GroupBuyService) ensureSettled(ctx context.Context, gb *groupbuy.GroupBuy) error {
	now := s.now()
	if _, due := gb.SettleAt(now); !due || gb.UnsettledBundles() == 0 {
		return nil
	}
	_, err := s.repo.SettleDue(ctx, gb.ID, now, s.jobNotices)
	return err
}

// fallenNotices is bundle_settled for each settled bundle whose owner got
// pieces (BD-47); actorID is who made the write, "" when nobody did.
func (s *GroupBuyService) fallenNotices(actorID string, settled []groupbuy.SettledBundle) []notify.Pending {
	if !s.mailOn {
		return nil
	}
	now := s.now()
	var out []notify.Pending
	for _, x := range settled {
		if x.Pieces > 0 {
			out = append(out, notices(notify.KindBundleSettled, actorID, x.OrderID, x.BundleID, now, x.OwnerID)...)
		}
	}
	return out
}

// jobNotices is fallenNotices of a settlement nobody asked for: the job's, and
// ensureSettled's.
func (s *GroupBuyService) jobNotices(settled []groupbuy.SettledBundle) []notify.Pending {
	return s.fallenNotices("", settled)
}

// ownerNotices is bundle_owner for the person a manager made a bundle's owner
// (BD-48); orderID is their order.
func (s *GroupBuyService) ownerNotices(actorID, orderID, bundleID, ownerID string) []notify.Pending {
	if !s.mailOn {
		return nil
	}
	return notices(notify.KindBundleOwner, actorID, orderID, bundleID, s.now(), ownerID)
}
