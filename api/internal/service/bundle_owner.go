package service

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

// Changing a bundle's owner (BD-23, BD-24), and what a change would do
// (BD-53).

// ChangeBundleOwnerInput is a ChangeBundleOwner request.
type ChangeBundleOwnerInput struct {
	BundleID, UserID string
	Contact          *ContactInput
	// Seen is what the manager saw, nil when not sent.
	Seen                   *domainerr.BundleSeen
	ExpectedReceiverAmount int64
	ExpectedConfirmedShare bool
}

// notOrdered refuses a write of who holds what once the bundle is ordered.
func notOrdered(b *groupbuy.Bundle) error {
	if b.OrderedAt != nil {
		return failed("第 " + strconv.Itoa(b.Number) + " 套已經下單，不能再換人")
	}
	return nil
}

// newOwner loads the member who would own a bundle; a suspended one cannot
// (BD-12).
func newOwner(tx groupbuy.BundleTx, userID string) error {
	member, err := tx.User(userID)
	if err != nil {
		return err
	}
	if member == nil {
		return ErrNotFound
	}
	if member.SuspendedAt != nil {
		return failed("這位使用者已被停權，不能讓他當主人")
	}
	return nil
}

// newOrder is the empty order a member gets for a manager's write of bundles.
func newOrder(groupBuyID, userID string, contact ContactInput, now time.Time) (*groupbuy.Order, error) {
	code, _, err := auth.NewSecret()
	if err != nil {
		return nil, err
	}
	return &groupbuy.Order{PickupCode: code, ID: uuid.NewString(), GroupBuyID: groupBuyID, UserID: userID,
		ContactPlatform: contact.Platform, ContactHandle: contact.Handle, Note: contact.Note,
		CreatedAt: now, UpdatedAt: now}, nil
}

// ChangeBundleOwner makes another member a bundle's owner. Before settling it
// changes who the unclaimed pieces will fall to; after, the fallen lines move
// to the new owner at their price, still fallen. Claims stay where they are.
func (s *GroupBuyService) ChangeBundleOwner(ctx context.Context, in ChangeBundleOwnerInput) (*BundleView, error) {
	c, err := managerCaller(ctx)
	if err != nil {
		return nil, err
	}
	at, err := s.locateBundle(ctx, c, in.BundleID)
	if err != nil {
		return nil, err
	}
	var seen *domainerr.BundleSeen
	if in.Seen != nil {
		x := *in.Seen
		seen = &x
	}
	if err := groupbuy.CheckSeen(at.id, seen); err != nil {
		return nil, err
	}
	userID := strings.ToLower(in.UserID)
	var contact ContactInput
	var contactErr error
	if in.Contact != nil {
		contact, contactErr = checkContact(*in.Contact)
	}
	if err := s.ensureSettled(ctx, at.gb); err != nil {
		return nil, err
	}
	now := s.now()
	err = s.repo.WriteBundles(ctx, at.gb.ID, func(tx groupbuy.BundleTx) error {
		gb, ref, err := lockBundle(tx, c, at)
		if err != nil {
			return err
		}
		if err := notOrdered(ref.b); err != nil {
			return err
		}
		if err := checkSettledOrOpen(gb, ref.b, gb.EffectiveStatus(now) == groupbuy.GroupBuyStatusActive); err != nil {
			return err
		}
		from := ref.b.OwnerID
		if from != seen.OwnerUserID || (ref.b.SettledAt != nil) != seen.Settled {
			orders, err := tx.Orders([]string{from}, nil)
			if err != nil {
				return err
			}
			return seenChanged(tx, gb, at, orders)
		}
		if from == userID {
			return invalid("他已經是這一套的主人")
		}
		if err := newOwner(tx, userID); err != nil {
			return err
		}
		if in.Contact != nil {
			if contactErr != nil {
				return contactErr
			}
			o, err := newOrder(gb.ID, userID, contact, now)
			if err != nil {
				return err
			}
			if err := tx.InsertOrder(o); err != nil {
				return err
			}
		}
		orders, err := tx.LockOrders([]string{from, userID}, nil)
		if err != nil {
			return err
		}
		fromOrder, toOrder := orderOfMember(orders, from), orderOfMember(orders, userID)
		if toOrder == nil {
			return invalid("這位成員還沒有訂單，要填聯絡方式")
		}
		if toOrder.User.Deleted() {
			return ErrNotFound // deleted while the insert waited for their row
		}
		if fromOrder == nil {
			return fmt.Errorf("bundle %s: its owner has no order", at.id)
		}
		// The orders are read: so are the prices and VIP standing the amounts
		// are of.
		if gb, err = tx.GroupBuy(); err != nil {
			return err
		}
		p := gb.ProductByID(at.productID)
		b := p.Bundle(at.id)
		if err := gb.CheckNewOwner(toOrder, b); err != nil {
			return err
		}
		plan, err := gb.PlanOwnerChange(p, b, fromOrder, toOrder)
		if err != nil {
			return err
		}
		if b.SettledAt != nil {
			current, err := gb.SeenBundle(fromOrder, p, b)
			if err != nil {
				return err
			}
			if !groupbuy.SameFall(*seen, current) || plan.Receiver != in.ExpectedReceiverAmount {
				return bundleChanged(tx, []domainerr.BundleSeen{current})
			}
		}
		confirmed, err := tx.HasConfirmedShare()
		if err != nil {
			return err
		}
		if confirmed && !in.ExpectedConfirmedShare {
			return seenChanged(tx, gb, at, orders)
		}
		if len(plan.Move) > 0 {
			if err := tx.MoveFallen(plan.Move, fromOrder.ID, toOrder.ID); err != nil {
				return err
			}
			if err := tx.TouchOrders([]string{fromOrder.ID, toOrder.ID}, now); err != nil {
				return err
			}
		}
		if err := tx.ChangeOwner(at.id, from, userID); err != nil {
			return err
		}
		// The outbox is the last lock layer.
		return tx.Notify(s.ownerNotices(c.id, toOrder.ID, at.id, userID))
	})
	if err != nil {
		return nil, err
	}
	return s.oneBundle(ctx, c, at.gb.ID, at.productID, at.id)
}

// seenChanged is the CONFLICT carrying the located bundle as it is now; orders
// hold its owner's.
func seenChanged(tx groupbuy.BundleTx, gb *groupbuy.GroupBuy, at locatedBundle, orders []*groupbuy.Order) error {
	p := gb.ProductByID(at.productID)
	b := p.Bundle(at.id)
	owner := orderOfMember(orders, b.OwnerID)
	if owner == nil {
		return fmt.Errorf("bundle %s: its owner has no order", at.id)
	}
	seen, err := gb.SeenBundle(owner, p, b)
	if err != nil {
		return err
	}
	return bundleChanged(tx, []domainerr.BundleSeen{seen})
}

// BundleChangeInput names one change to preview; just one of the three IDs is
// set, and Quantity goes with a move.
type BundleChangeInput struct {
	OpenProductID, ChangeBundleID string
	UserID                        string
	MoveItemID                    string
	Quantity                      int
}

// BundlePreview is what a change would do (BD-53): the bundle now (nil for a
// new one), how much the receiver's goods go up and the giver's down at once,
// how much the receiver's could go up in all, and for a move whose line it is
// and how many are on it.
type BundlePreview struct {
	Seen                                         *domainerr.BundleSeen
	ReceiverAmount, GiverAmount, WorstCaseAmount int64
	ReceiverHasOrder, HasConfirmedShare          bool
	GiverUserID                                  string
	LineQuantity                                 int
}

// receiver is the member's order in the group buy, or, for one without, an
// order with no lines of their VIP standing, as a first write would read it.
func receiver(tx groupbuy.BundleTx, userID string) (*groupbuy.Order, bool, error) {
	orders, err := tx.Orders([]string{userID}, nil)
	if err != nil {
		return nil, false, err
	}
	if o := orderOfMember(orders, userID); o != nil {
		return o, true, nil
	}
	vip, err := tx.VIP(userID)
	return &groupbuy.Order{UserID: userID, VIP: vip}, false, err
}

// PreviewBundleChange computes, in one snapshot and writing nothing, what
// appointing an owner or changing one would do, with the checks of the write.
func (s *GroupBuyService) PreviewBundleChange(ctx context.Context, in BundleChangeInput) (*BundlePreview, error) {
	c, err := managerCaller(ctx)
	if err != nil {
		return nil, err
	}
	userID := strings.ToLower(in.UserID)
	named := 0
	for _, id := range []string{in.OpenProductID, in.ChangeBundleID, in.MoveItemID} {
		if id != "" {
			named++
		}
	}
	switch {
	case named != 1:
		return nil, invalid("要選一種要預覽的動作")
	case in.OpenProductID != "":
		return s.previewOpening(ctx, c, strings.ToLower(in.OpenProductID), userID)
	case in.ChangeBundleID != "":
		return s.previewOwner(ctx, c, in.ChangeBundleID, userID)
	}
	return s.previewMove(ctx, c, strings.ToLower(in.MoveItemID), userID, in.Quantity)
}

func (s *GroupBuyService) previewOpening(ctx context.Context, c caller, productID, userID string) (*BundlePreview, error) {
	gbID, err := s.repo.LocateProduct(ctx, productID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	out := &BundlePreview{}
	err = s.repo.ReadBundleChange(ctx, gbID, func(tx groupbuy.BundleTx) error {
		gb, err := tx.GroupBuy()
		if err != nil {
			return err
		}
		if err := manageCheck(c, gb); err != nil {
			return err
		}
		if gb.EffectiveStatus(now) != groupbuy.GroupBuyStatusActive {
			return domainerr.WithReason(ErrFailedPrecondition, domainerr.ReasonNotOpen, "團購沒有開放，不能開新的一套")
		}
		p := gb.ProductByID(productID)
		if p == nil {
			return ErrNotFound
		}
		if !p.IsBundle() {
			return invalid("這項商品不是套組")
		}
		if err := newOwner(tx, userID); err != nil {
			return err
		}
		if err := checkBundleRoom(p); err != nil {
			return err
		}
		to, has, err := receiver(tx, userID)
		if err != nil {
			return err
		}
		b := &groupbuy.Bundle{ID: uuid.NewString(), ProductID: p.ID, OwnerID: userID, Claimed: map[string]int{}}
		p.Bundles = append(p.Bundles, b)
		if err := gb.CheckNewOwner(to, b); err != nil {
			return err
		}
		out.ReceiverHasOrder = has
		if out.WorstCaseAmount, err = gb.WorstOfBundle(to, p, b); err != nil {
			return err
		}
		out.HasConfirmedShare, err = tx.HasConfirmedShare()
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *GroupBuyService) previewOwner(ctx context.Context, c caller, bundleID, userID string) (*BundlePreview, error) {
	at, err := s.locateBundle(ctx, c, bundleID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	out := &BundlePreview{}
	err = s.repo.ReadBundleChange(ctx, at.gb.ID, func(tx groupbuy.BundleTx) error {
		gb, err := tx.GroupBuy()
		if err != nil {
			return err
		}
		if err := checkBundleManage(c, gb); err != nil {
			return err
		}
		refs, err := findBundles(gb, []string{at.id})
		if err != nil {
			return err
		}
		p, b := refs[0].p, refs[0].b
		if b.FailedAt != nil {
			return failed("第 " + strconv.Itoa(b.Number) + " 套已經失敗")
		}
		if err := notOrdered(b); err != nil {
			return err
		}
		if err := checkSettledOrOpen(gb, b, gb.EffectiveStatus(now) == groupbuy.GroupBuyStatusActive); err != nil {
			return err
		}
		if b.OwnerID == userID {
			return invalid("他已經是這一套的主人")
		}
		if err := newOwner(tx, userID); err != nil {
			return err
		}
		orders, err := tx.Orders([]string{b.OwnerID}, nil)
		if err != nil {
			return err
		}
		from := orderOfMember(orders, b.OwnerID)
		if from == nil {
			return fmt.Errorf("bundle %s: its owner has no order", at.id)
		}
		to, has, err := receiver(tx, userID)
		if err != nil {
			return err
		}
		if err := gb.CheckNewOwner(to, b); err != nil {
			return err
		}
		plan, err := gb.PlanOwnerChange(p, b, from, to)
		if err != nil {
			return err
		}
		seen, err := gb.SeenBundle(from, p, b)
		if err != nil {
			return err
		}
		names, err := tx.UserNames([]string{seen.OwnerUserID})
		if err != nil {
			return err
		}
		seen.OwnerName = names[seen.OwnerUserID]
		out.Seen, out.ReceiverHasOrder = &seen, has
		out.ReceiverAmount, out.GiverAmount, out.WorstCaseAmount = plan.Receiver, plan.Giver, plan.Worst
		out.HasConfirmedShare, err = tx.HasConfirmedShare()
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
