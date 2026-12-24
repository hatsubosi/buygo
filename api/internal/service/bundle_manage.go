package service

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
)

// The writes a manager makes to opened bundles (A-23). Each reads the group
// buy and checks the caller on it, settles what is due (BD-28), and then, in
// one transaction, locks the specs of the products, then the orders it
// touches, and checks again what it reads under those locks.

// checkBundleManage is who may write the group buy's bundles: creator,
// managers and sysadmins, and not once it is archived (AZ-01, A-7).
func checkBundleManage(c caller, gb *groupbuy.GroupBuy) error {
	return checkItemsWrite(c, gb, "團購已封存，不能改套組")
}

// checkSettledOrOpen, under the locks, is a conflict when a bundle that is
// due to be settled is not: the group buy was reopened and closed again since
// ensureSettled (BD-28).
func checkSettledOrOpen(gb *groupbuy.GroupBuy, b *groupbuy.Bundle, open bool) error {
	if b.SettledAt == nil && !open {
		return domainerr.WithReason(domainerr.ErrAborted, domainerr.ReasonConflict, domainerr.ConflictMessage)
	}
	return nil
}

// bundleChanged is the CONFLICT of a write whose account of these bundles no
// longer holds, carrying them as they are now with their owners' names.
func bundleChanged(tx groupbuy.BundleTx, now []domainerr.BundleSeen) error {
	owners := make([]string, len(now))
	for i, s := range now {
		owners[i] = s.OwnerUserID
	}
	names, err := tx.UserNames(owners)
	if err != nil {
		return err
	}
	for i := range now {
		now[i].OwnerName = names[now[i].OwnerUserID]
	}
	return domainerr.WithDetail(domainerr.ErrAborted,
		domainerr.Detail{Reason: domainerr.ReasonConflict, Bundles: now}, domainerr.ConflictMessage)
}

// orderOfMember is the member's order among these, nil when there is none.
func orderOfMember(orders []*groupbuy.Order, userID string) *groupbuy.Order {
	i := slices.IndexFunc(orders, func(o *groupbuy.Order) bool { return o.UserID == userID })
	if i < 0 {
		return nil
	}
	return orders[i]
}

// bundleRef is a bundle of a group buy with its product.
type bundleRef struct {
	p *groupbuy.Product
	b *groupbuy.Bundle
}

// findBundles resolves the IDs among gb's bundles; ErrNotFound for one that
// is not there, so that another group buy's looks like none (BD-46).
func findBundles(gb *groupbuy.GroupBuy, ids []string) ([]bundleRef, error) {
	out := make([]bundleRef, 0, len(ids))
	for _, id := range ids {
		var found bundleRef
		for _, p := range gb.Products {
			if b := p.Bundle(id); b != nil {
				found = bundleRef{p, b}
			}
		}
		if found.b == nil {
			return nil, ErrNotFound
		}
		out = append(out, found)
	}
	return out, nil
}

// AdvanceBundlesInput is an AdvanceBundles request.
type AdvanceBundlesInput struct {
	GroupBuyID string
	From, To   groupbuy.OrderItemStatus
	Bundles    []BundleAdvance
}

// BundleAdvance is one bundle of an advance: every piece, or the named ones.
// Seen is what the manager saw, nil when not sent.
type BundleAdvance struct {
	BundleID string
	SpecIDs  []string
	Seen     *domainerr.BundleSeen
}

// AdvanceBundlesResult is what an advance did: the lines that moved, the
// pieces that fell in this step and the bundles it settled.
type AdvanceBundlesResult struct {
	Moved   []*groupbuy.Allocation
	Fallen  int
	Settled []groupbuy.SettledBundle
}

// checkAdvanceBundles validates the fields of an advance and returns the
// bundles with their IDs in lower case.
func checkAdvanceBundles(in AdvanceBundlesInput) ([]BundleAdvance, error) {
	if err := groupbuy.CheckAdvance(in.From, in.To); err != nil {
		return nil, err
	}
	if len(in.Bundles) < 1 || len(in.Bundles) > groupbuy.MaxBundleAdvance {
		return nil, invalid("一次要選 1 到 %d 套", groupbuy.MaxBundleAdvance)
	}
	out := slices.Clone(in.Bundles)
	named := map[string]bool{}
	for i := range out {
		a := &out[i]
		a.BundleID = strings.ToLower(a.BundleID)
		if named[a.BundleID] {
			return nil, invalid("同一套出現兩次")
		}
		named[a.BundleID] = true
		a.SpecIDs = slices.Clone(a.SpecIDs)
		pieces := map[string]bool{}
		for j := range a.SpecIDs {
			a.SpecIDs[j] = strings.ToLower(a.SpecIDs[j])
			if pieces[a.SpecIDs[j]] {
				return nil, invalid("同一個子項目出現兩次")
			}
			pieces[a.SpecIDs[j]] = true
		}
		if in.From != groupbuy.OrderItemStatusUnordered {
			continue
		}
		if len(a.SpecIDs) > 0 {
			return nil, invalid("離開未下單要整套一起，不能只選子項目")
		}
		if a.Seen != nil {
			seen := *a.Seen
			a.Seen = &seen
		}
		if err := groupbuy.CheckSeen(a.BundleID, a.Seen); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// AdvanceBundles moves whole bundles, or some of their pieces, to a later
// status, all or nothing (BD-36). Leaving "unordered" takes a whole bundle:
// what the manager saw of each must still hold (BD-33), those not yet settled
// are settled first, at that moment (BD-32), and they are recorded as ordered.
func (s *GroupBuyService) AdvanceBundles(ctx context.Context, in AdvanceBundlesInput) (*AdvanceBundlesResult, error) {
	c, err := managerCaller(ctx)
	if err != nil {
		return nil, err
	}
	gb, err := s.repo.GetByID(ctx, in.GroupBuyID)
	if err != nil {
		return nil, err
	}
	if err := checkBundleManage(c, gb); err != nil {
		return nil, err
	}
	advance, err := checkAdvanceBundles(in)
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(advance))
	for i, a := range advance {
		ids[i] = a.BundleID
	}
	refs, err := findBundles(gb, ids)
	if err != nil {
		return nil, err
	}
	if err := s.ensureSettled(ctx, gb); err != nil {
		return nil, err
	}
	now := s.now()
	leaving := in.From == groupbuy.OrderItemStatusUnordered
	res := &AdvanceBundlesResult{}
	err = s.repo.WriteBundles(ctx, gb.ID, func(tx groupbuy.BundleTx) error {
		var products []string
		for _, r := range refs {
			if !slices.Contains(products, r.p.ID) {
				products = append(products, r.p.ID)
			}
		}
		if err := tx.LockProducts(products); err != nil {
			return err
		}
		gb, err := tx.GroupBuy()
		if err != nil {
			return err
		}
		if err := checkBundleManage(c, gb); err != nil {
			return err
		}
		refs, err := findBundles(gb, ids)
		if err != nil {
			return err
		}
		open := gb.EffectiveStatus(now) == groupbuy.GroupBuyStatusActive
		var owners, unsettled []string
		for _, r := range refs {
			if r.b.FailedAt != nil {
				return failed("第 " + strconv.Itoa(r.b.Number) + " 套已經失敗")
			}
			if err := checkSettledOrOpen(gb, r.b, open); err != nil {
				return err
			}
			owners = append(owners, r.b.OwnerID)
			if leaving && r.b.SettledAt == nil {
				unsettled = append(unsettled, r.b.ID)
			}
		}
		orders, err := tx.LockOrders(owners, ids)
		if err != nil {
			return err
		}
		if leaving {
			// The orders are read: so are the prices and the owners' VIP
			// standing that the amounts seen are compared with.
			if gb, err = tx.GroupBuy(); err != nil {
				return err
			}
			var changed []domainerr.BundleSeen
			for i, r := range refs {
				r = bundleRef{gb.ProductByID(r.p.ID), gb.ProductByID(r.p.ID).Bundle(r.b.ID)}
				owner := orderOfMember(orders, r.b.OwnerID)
				if owner == nil {
					return fmt.Errorf("bundle %s: its owner has no order", r.b.ID)
				}
				seen, err := gb.SeenBundle(owner, r.p, r.b)
				if err != nil {
					return err
				}
				if was := advance[i].Seen; was.OwnerUserID != seen.OwnerUserID || !groupbuy.SameFall(*was, seen) {
					changed = append(changed, seen)
				}
			}
			if len(changed) > 0 {
				return bundleChanged(tx, changed)
			}
		}
		if len(unsettled) > 0 {
			if res.Settled, err = tx.Settle(unsettled, now, now); err != nil {
				return err
			}
			if !settledAll(res.Settled, unsettled) {
				return domainerr.WithReason(domainerr.ErrAborted, domainerr.ReasonConflict, domainerr.ConflictMessage)
			}
			for _, x := range res.Settled {
				res.Fallen += x.Pieces
			}
			if orders, err = tx.Orders(owners, ids); err != nil {
				return err
			}
		}
		var lines []string
		for i, r := range refs {
			items, err := groupbuy.AdvanceItems(orders, r.p, r.b, advance[i].SpecIDs, in.From)
			if err != nil {
				return err
			}
			for _, it := range items {
				lines = append(lines, it.ID)
				o := orders[slices.IndexFunc(orders, func(o *groupbuy.Order) bool { return o.ID == it.OrderID })]
				res.Moved = append(res.Moved, &groupbuy.Allocation{SpecID: it.SpecID, OrderID: o.ID, User: o.User,
					Quantity: it.Quantity, ItemQuantity: it.Quantity, OrderedAt: it.OrderedAt})
			}
		}
		if err := tx.AdvanceLines(lines, in.From, in.To); err != nil {
			return err
		}
		if leaving {
			if err := tx.MarkOrdered(ids, now); err != nil {
				return err
			}
		}
		// The outbox is the last lock layer.
		return tx.Notify(append(s.fallenNotices(c.id, res.Settled), s.arrivedNotices(c.id, gb.ID, in.To, res.Moved)...))
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}

// settledAll says whether exactly the asked bundles were settled.
func settledAll(settled []groupbuy.SettledBundle, asked []string) bool {
	if len(settled) != len(asked) {
		return false
	}
	for _, x := range settled {
		if !slices.Contains(asked, x.BundleID) {
			return false
		}
	}
	return true
}

// arrivedNotices is what moving these lines to status to records: nothing
// unless the goods are here (NT-17, NT-26).
func (s *GroupBuyService) arrivedNotices(actorID, groupBuyID string, to groupbuy.OrderItemStatus, moved []*groupbuy.Allocation) []notify.Pending {
	if to != groupbuy.OrderItemStatusArrivedDomestic {
		return nil
	}
	var rows []notify.Pending
	if s.mailOn {
		rows = s.arrivals(actorID, moved)
	}
	if s.discordOn && len(moved) > 0 {
		rows = append(rows, notify.Post(notify.KindDiscordArrived, groupBuyID, s.now()))
	}
	return rows
}

// locatedBundle is a bundle a manager's request names, with the group buy as
// read before any lock.
type locatedBundle struct {
	id, productID string
	gb            *groupbuy.GroupBuy
}

// locateBundle finds the bundle's group buy and checks that the caller may
// write it, before anything is written for them.
func (s *GroupBuyService) locateBundle(ctx context.Context, c caller, bundleID string) (locatedBundle, error) {
	productID, gbID, err := s.repo.LocateBundle(ctx, bundleID)
	if err != nil {
		return locatedBundle{}, err
	}
	gb, err := s.repo.GetByID(ctx, gbID)
	if err != nil {
		return locatedBundle{}, err
	}
	if err := checkBundleManage(c, gb); err != nil {
		return locatedBundle{}, err
	}
	return locatedBundle{strings.ToLower(bundleID), productID, gb}, nil
}

// lockBundle locks the specs of the bundle's product and reads the group buy
// and the bundle again under them.
func lockBundle(tx groupbuy.BundleTx, c caller, at locatedBundle) (*groupbuy.GroupBuy, bundleRef, error) {
	if err := tx.LockProducts([]string{at.productID}); err != nil {
		return nil, bundleRef{}, err
	}
	gb, err := tx.GroupBuy()
	if err != nil {
		return nil, bundleRef{}, err
	}
	if err := checkBundleManage(c, gb); err != nil {
		return nil, bundleRef{}, err
	}
	refs, err := findBundles(gb, []string{at.id})
	if err != nil {
		return nil, bundleRef{}, err
	}
	if refs[0].b.FailedAt != nil {
		return nil, bundleRef{}, failed("第 " + strconv.Itoa(refs[0].b.Number) + " 套已經失敗")
	}
	return gb, refs[0], nil
}

// bundleLines are the lines in the bundle among these orders.
func bundleLines(orders []*groupbuy.Order, bundleID string) []*groupbuy.OrderItem {
	var out []*groupbuy.OrderItem
	for _, o := range orders {
		for _, it := range o.Items {
			if it.BundleID == bundleID {
				out = append(out, it)
			}
		}
	}
	return out
}

// FailBundle fails a whole bundle: every line in it and the bundle itself, in
// one transaction (BD-38). Nothing of it may be delivered. With a cost share
// confirmed in the group buy the caller has to say they know (BD-24). It
// settles nothing: a failed bundle is not settled.
func (s *GroupBuyService) FailBundle(ctx context.Context, bundleID string, expectedConfirmedShare bool) (*BundleView, error) {
	c, err := managerCaller(ctx)
	if err != nil {
		return nil, err
	}
	at, err := s.locateBundle(ctx, c, bundleID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	err = s.repo.WriteBundles(ctx, at.gb.ID, func(tx groupbuy.BundleTx) error {
		_, ref, err := lockBundle(tx, c, at)
		if err != nil {
			return err
		}
		orders, err := tx.ShareOrders([]string{ref.b.OwnerID}, []string{at.id})
		if err != nil {
			return err
		}
		var lines []string
		for _, it := range bundleLines(orders, at.id) {
			switch it.Status {
			case groupbuy.OrderItemStatusDelivered:
				return failed("這一套已經有子項目交給人了，不能整套失敗")
			case groupbuy.OrderItemStatusFailed:
			default:
				lines = append(lines, it.ID)
			}
		}
		confirmed, err := tx.HasConfirmedShare()
		if err != nil {
			return err
		}
		if confirmed && !expectedConfirmedShare {
			// The orders are read: so are the prices the amount is of.
			gb, err := tx.GroupBuy()
			if err != nil {
				return err
			}
			owner := orderOfMember(orders, ref.b.OwnerID)
			if owner == nil {
				return fmt.Errorf("bundle %s: its owner has no order", at.id)
			}
			p := gb.ProductByID(at.productID)
			seen, err := gb.SeenBundle(owner, p, p.Bundle(at.id))
			if err != nil {
				return err
			}
			return bundleChanged(tx, []domainerr.BundleSeen{seen})
		}
		return tx.Fail(at.id, lines, now)
	})
	if err != nil {
		return nil, err
	}
	return s.oneBundle(ctx, c, at.gb.ID, at.productID, at.id)
}
