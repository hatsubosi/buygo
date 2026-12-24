package service

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

// BundleView is one opened bundle as a reader may see it: what only the
// people who run the group buy see is left empty for everyone else, and the
// owner's amounts are unset for all but them and the owner (BD-43, BD-45).
type BundleView struct {
	Bundle    *groupbuy.Bundle
	Owner     BundlePerson
	Pieces    []BundlePiece
	Unclaimed int
	// Money says whether the three amounts are set.
	Money                                 bool
	ClaimedAmount, FallAmount, OwnerTotal int64
}

// BundlePerson is a bundle's owner or the holder of a share. UserID and
// OrderID are for managers only.
type BundlePerson struct {
	DisplayName     string
	Me              bool
	UserID, OrderID string
}

// BundlePiece is one piece of a bundle and who holds how many of it.
type BundlePiece struct {
	SpecID           string
	Total, Unclaimed int
	Shares           []BundleShare
}

// BundleShare is one order line in a bundle. ItemID, Status, UnitPrice and
// Amount are for managers only.
type BundleShare struct {
	Person            BundlePerson
	Quantity          int
	Fallback          bool
	ItemID            string
	Status            groupbuy.OrderItemStatus
	UnitPrice, Amount *int64
}

// ListBundlesInput is a ListBundles request; an empty ProductID is every
// bundle product of the group buy.
type ListBundlesInput struct {
	GroupBuyID, ProductID string
	Limit, Offset         int
}

// ListBundles lists the opened bundles of a group buy the caller can read,
// by the product's place and then number, with the names of their owners and
// claimers (BD-43).
func (s *GroupBuyService) ListBundles(ctx context.Context, in ListBundlesInput) ([]*BundleView, int, error) {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return nil, 0, err
	}
	c := caller{id: userID, role: role, ok: true}
	var gb *groupbuy.GroupBuy
	var page []*groupbuy.Bundle
	total := 0
	orders, names, err := s.repo.ReadBundles(ctx, in.GroupBuyID, c.id,
		func(read *groupbuy.GroupBuy, ordered bool) ([]*groupbuy.Bundle, error) {
			gb = read
			if !c.readable(gb, ordered) {
				return nil, ErrNotFound
			}
			if in.ProductID != "" {
				if p := gb.ProductByID(in.ProductID); p == nil || !p.IsBundle() {
					return nil, ErrNotFound
				}
			}
			var all []*groupbuy.Bundle
			for _, p := range gb.Products {
				if in.ProductID == "" || in.ProductID == p.ID {
					all = append(all, p.Bundles...)
				}
			}
			limit, offset := pageBounds(in.Limit, in.Offset)
			start := min(offset, len(all))
			page, total = all[start:min(start+limit, len(all))], len(all)
			return page, nil
		})
	if err != nil {
		return nil, 0, err
	}
	views, err := bundleViews(c, gb, page, orders, names)
	if err != nil {
		return nil, 0, err
	}
	return views, total, nil
}

// bundleViews builds the views of these bundles of gb for the reader c, from
// the orders and owners' names read with gb in one snapshot.
func bundleViews(c caller, gb *groupbuy.GroupBuy, bundles []*groupbuy.Bundle, orders []*groupbuy.Order, names map[string]string) ([]*BundleView, error) {
	manages := c.canManage(gb)
	byUser := map[string]*groupbuy.Order{}
	type line struct {
		order *groupbuy.Order
		item  *groupbuy.OrderItem
	}
	lines := map[[2]string][]line{} // by bundle and spec
	for _, o := range orders {
		byUser[o.UserID] = o
		for _, it := range o.Items {
			if it.BundleID != "" {
				key := [2]string{it.BundleID, it.SpecID}
				lines[key] = append(lines[key], line{o, it})
			}
		}
	}
	person := func(userID, name string) BundlePerson {
		p := BundlePerson{DisplayName: name, Me: userID == c.id}
		if manages {
			p.UserID = userID
			if o := byUser[userID]; o != nil {
				p.OrderID = o.ID
			}
		}
		return p
	}
	views := make([]*BundleView, 0, len(bundles))
	for _, b := range bundles {
		p := gb.ProductByID(b.ProductID)
		v := &BundleView{Bundle: b, Owner: person(b.OwnerID, names[b.OwnerID]), Unclaimed: p.Unclaimed(b)}
		for _, spec := range p.Specs {
			if spec.BundleQuantity == nil {
				continue
			}
			piece := BundlePiece{SpecID: spec.ID, Total: *spec.BundleQuantity}
			if b.SettledAt == nil && b.FailedAt == nil {
				piece.Unclaimed = max(piece.Total-b.Claimed[spec.ID], 0)
			}
			held := lines[[2]string{b.ID, spec.ID}]
			slices.SortFunc(held, func(x, y line) int {
				return cmp.Or(x.item.OrderedAt.Compare(y.item.OrderedAt), cmp.Compare(x.item.ID, y.item.ID))
			})
			for _, l := range held {
				it := l.item
				// A failed bundle shows what was claimed before it failed.
				if it.Status == groupbuy.OrderItemStatusFailed && b.FailedAt == nil {
					continue
				}
				name := ""
				if l.order.User != nil {
					name = l.order.User.DisplayName
				}
				share := BundleShare{Person: person(l.order.UserID, name), Quantity: it.Quantity, Fallback: it.BundleFallback}
				if manages {
					share.ItemID, share.Status = it.ID, it.Status
					if it.UnitPrice != nil {
						amount := *it.UnitPrice * int64(it.Quantity)
						share.UnitPrice, share.Amount = it.UnitPrice, &amount
					}
				}
				piece.Shares = append(piece.Shares, share)
			}
			v.Pieces = append(v.Pieces, piece)
		}
		if o := byUser[b.OwnerID]; o != nil && (manages || b.OwnerID == c.id) {
			var err error
			if v.ClaimedAmount, v.FallAmount, v.OwnerTotal, err = gb.OwnerAmounts(o, p, b); err != nil {
				return nil, err
			}
			v.Money = true
		}
		views = append(views, v)
	}
	return views, nil
}

// CancelMyBundle gives up a bundle of the caller's that nobody else has
// claimed from (BD-21), with their claims in it; an order left with nothing
// is cancelled, under CancelOrder's conditions. The view is nil then.
func (s *GroupBuyService) CancelMyBundle(ctx context.Context, bundleID string) (*OrderView, bool, error) {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return nil, false, err
	}
	c := caller{id: userID, role: role, ok: true}
	productID, gbID, err := s.repo.LocateBundle(ctx, bundleID)
	if err != nil {
		return nil, false, err
	}
	bundleID, now := strings.ToLower(bundleID), s.now()
	cancelled := false
	stored, gb, err := s.repo.SaveOrder(ctx, gbID, c.id, nil, []string{productID},
		func(tx groupbuy.OrderTx, gb *groupbuy.GroupBuy) (*groupbuy.Order, error) {
			b, err := tx.Bundle(bundleID)
			switch {
			case err != nil:
				return nil, err
			case b == nil || b.OwnerID != c.id && !c.visible(gb):
				return nil, ErrNotFound
			case b.OwnerID != c.id:
				return nil, ErrPermissionDenied
			case gb.EffectiveStatus(now) != groupbuy.GroupBuyStatusActive:
				return nil, domainerr.WithReason(ErrFailedPrecondition, domainerr.ReasonNotOpen, "團購沒有開放，不能取消這一套")
			}
			return nil, nil
		},
		func(tx groupbuy.OrderTx, gb *groupbuy.GroupBuy, _ map[string]*groupbuy.LockedSpec, o *groupbuy.Order, _ bool) (*groupbuy.OrderWrite, error) {
			b, err := tx.Bundle(bundleID) // again, under the locks
			switch {
			case err != nil:
				return nil, err
			case b == nil || o == nil:
				return nil, ErrNotFound
			case b.OwnerID != c.id:
				return nil, domainerr.WithReason(domainerr.ErrAborted, domainerr.ReasonConflict, domainerr.ConflictMessage)
			}
			if err := checkClaimChange(gb, b, now, true); err != nil {
				return nil, err
			}
			w := &groupbuy.OrderWrite{Order: o, DeleteBundleID: b.ID}
			mine := map[string]int{}
			var rest []*groupbuy.OrderItem
			for _, it := range o.Items {
				if it.BundleID != b.ID {
					rest = append(rest, it)
					continue
				}
				mine[it.SpecID] += it.Quantity
				w.Changes = append(w.Changes, groupbuy.ItemChange{ID: it.ID})
			}
			for specID, n := range gb.ProductByID(productID).Bundle(b.ID).Claimed {
				if n > mine[specID] {
					return nil, domainerr.WithDetail(ErrFailedPrecondition,
						domainerr.Detail{Reason: domainerr.ReasonBundleOwner, BundleID: b.ID},
						"這一套已經有別人認領，不能取消，請聯絡主辦人")
				}
			}
			owns := slices.DeleteFunc(slices.Clone(o.OwnedBundles), func(x *groupbuy.Bundle) bool { return x.ID == b.ID })
			if len(rest) == 0 && len(owns) == 0 {
				after := *o
				after.Items, after.OwnedBundles = nil, nil
				if err := gb.CancelBlocker(&after, now); err != nil {
					return nil, err
				}
				w.Delete, cancelled = true, true
			}
			o.UpdatedAt = now
			return w, nil
		})
	if err != nil {
		return nil, false, err
	}
	if cancelled {
		return nil, true, nil
	}
	v, err := s.orderView(gb, stored)
	return v, false, err
}

// OpenBundleInput is an OpenBundle request; ID is made by the client.
// Contact nil means not sent.
type OpenBundleInput struct {
	ID, ProductID, UserID string
	Contact               *ContactInput
}

// OpenBundle opens a bundle for the person who will own it, whoever may open
// one otherwise and whether or not they have claimed anything (BD-12). They
// get an order when they have none, with the contact given (BD-13).
func (s *GroupBuyService) OpenBundle(ctx context.Context, in OpenBundleInput) (*BundleView, error) {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return nil, err
	}
	c := caller{id: userID, role: role, ok: true}
	var contact ContactInput
	var contactErr error
	if in.Contact != nil {
		contact, contactErr = checkContact(*in.Contact)
	}
	gbID, err := s.repo.LocateProduct(ctx, in.ProductID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	_, gb, err := s.repo.SaveOrder(ctx, gbID, in.UserID, nil, []string{in.ProductID},
		func(tx groupbuy.OrderTx, gb *groupbuy.GroupBuy) (*groupbuy.Order, error) {
			if err := manageCheck(c, gb); err != nil {
				return nil, err
			}
			if gb.EffectiveStatus(now) != groupbuy.GroupBuyStatusActive {
				return nil, domainerr.WithReason(ErrFailedPrecondition, domainerr.ReasonNotOpen, "團購沒有開放，不能開新的一套")
			}
			if contactErr != nil {
				return nil, contactErr
			}
			member, err := tx.User(in.UserID)
			if err != nil {
				return nil, err
			}
			if member == nil {
				return nil, ErrNotFound
			}
			if in.Contact == nil {
				return nil, nil // only an existing order can own it without a contact
			}
			code, _, err := auth.NewSecret()
			if err != nil {
				return nil, err
			}
			return &groupbuy.Order{
				PickupCode: code,
				ID:         uuid.NewString(), GroupBuyID: gb.ID, UserID: in.UserID,
				ContactPlatform: contact.Platform, ContactHandle: contact.Handle, Note: contact.Note,
				CreatedAt: now, UpdatedAt: now,
			}, nil
		},
		func(tx groupbuy.OrderTx, gb *groupbuy.GroupBuy, _ map[string]*groupbuy.LockedSpec, o *groupbuy.Order, _ bool) (*groupbuy.OrderWrite, error) {
			if o == nil {
				return nil, invalid("這位成員還沒有訂單，要填聯絡方式")
			}
			member, err := tx.User(o.UserID)
			if err != nil {
				return nil, err
			}
			if member == nil {
				return nil, ErrNotFound
			}
			if member.SuspendedAt != nil {
				return nil, failed("這位使用者已被停權，不能讓他當主人")
			}
			p := gb.ProductByID(in.ProductID)
			if p == nil || !p.IsBundle() {
				return nil, invalid("這項商品不是套組")
			}
			w := &groupbuy.OrderWrite{Order: o}
			existing, err := tx.Bundle(in.ID)
			if err != nil {
				return nil, err
			}
			if existing != nil {
				if existing.OwnerID != o.UserID || existing.ProductID != p.ID {
					return nil, domainerr.WithReason(domainerr.ErrAborted, domainerr.ReasonConflict, domainerr.ConflictMessage)
				}
				return w, nil // a retry
			}
			if _, err = newBundle(tx, p, &groupbuy.Bundle{ID: in.ID, OwnerID: o.UserID, CreatedAt: now}, o); err != nil {
				return nil, err
			}
			return w, gb.CheckWorstCaseGoods(o, w)
		})
	if err != nil {
		return nil, err
	}
	// Read again after the write, so that what a retry finds held is in it.
	return s.oneBundle(ctx, c, gb.ID, in.ProductID, in.ID)
}

// oneBundle reads a bundle's view in one snapshot, so that its amounts are of
// one moment; ErrNotFound when it is gone.
func (s *GroupBuyService) oneBundle(ctx context.Context, c caller, groupBuyID, productID, bundleID string) (*BundleView, error) {
	var read *groupbuy.GroupBuy
	var picked []*groupbuy.Bundle
	orders, names, err := s.repo.ReadBundles(ctx, groupBuyID, c.id,
		func(now *groupbuy.GroupBuy, _ bool) ([]*groupbuy.Bundle, error) {
			read = now
			p := now.ProductByID(productID)
			if p == nil || p.Bundle(bundleID) == nil {
				return nil, ErrNotFound // cancelled by its owner meanwhile
			}
			picked = []*groupbuy.Bundle{p.Bundle(bundleID)}
			return picked, nil
		})
	if err != nil {
		return nil, err
	}
	views, err := bundleViews(c, read, picked, orders, names)
	if err != nil {
		return nil, err
	}
	return views[0], nil
}
