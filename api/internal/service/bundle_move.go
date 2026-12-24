package service

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

// Moving a piece of a settled bundle to another member (BD-39), and its
// preview.

// MoveBundleItemInput is a MoveBundleItem request.
type MoveBundleItemInput struct {
	ItemID   string
	Quantity int
	ToUserID string
	Contact  *ContactInput
	// What the manager saw.
	ExpectedFromUserID, ExpectedOwnerUserID     string
	ExpectedLineQuantity                        int
	ExpectedReceiverAmount, ExpectedGiverAmount int64
	ExpectedConfirmedShare                      bool
}

// locateLine finds the bundle an order line is in and checks that the caller
// may write it.
func (s *GroupBuyService) locateLine(ctx context.Context, c caller, itemID string) (locatedBundle, error) {
	gbID, productID, bundleID, err := s.repo.LocateItem(ctx, itemID)
	if err != nil {
		return locatedBundle{}, err
	}
	gb, err := s.repo.GetByID(ctx, gbID)
	if err != nil {
		return locatedBundle{}, err
	}
	if err := checkFulfillmentRead(c, gb); err != nil {
		return locatedBundle{}, err
	}
	if bundleID == "" {
		return locatedBundle{}, invalid("這不是套組的子項目")
	}
	if err := checkBundleManage(c, gb); err != nil {
		return locatedBundle{}, err
	}
	return locatedBundle{bundleID, productID, gb}, nil
}

// checkMovable is that pieces of the bundle may be moved: it is settled and
// not yet ordered. An unsettled one is open to its members' own saves, or due
// to be settled.
func checkMovable(gb *groupbuy.GroupBuy, b *groupbuy.Bundle, open bool) error {
	if err := notOrdered(b); err != nil {
		return err
	}
	if b.SettledAt == nil && open {
		return failed("截止前請直接調整訂單")
	}
	return checkSettledOrOpen(gb, b, open)
}

// lineByID is the line among these orders with its order; both nil when none
// has it.
func lineByID(orders []*groupbuy.Order, itemID string) (*groupbuy.Order, *groupbuy.OrderItem) {
	for _, o := range orders {
		if i := slices.IndexFunc(o.Items, func(it *groupbuy.OrderItem) bool { return it.ID == itemID }); i >= 0 {
			return o, o.Items[i]
		}
	}
	return nil, nil
}

// checkLine validates a move of quantity of the line to the user.
func checkLine(holder *groupbuy.Order, it *groupbuy.OrderItem, toUserID string, quantity int) error {
	if it.Status != groupbuy.OrderItemStatusUnordered {
		return failed("這筆子項目已經不是未下單，不能移")
	}
	if toUserID == holder.UserID {
		return invalid("他已經拿著這個子項目")
	}
	if quantity < 1 || quantity > it.Quantity {
		return invalid("數量要在 1 到 %d 之間", it.Quantity)
	}
	return nil
}

// receiverMember loads who a piece would go to. A suspended member takes one
// only onto an order they have.
func receiverMember(tx groupbuy.BundleTx, userID string, hasOrder bool) error {
	member, err := tx.User(userID)
	if err != nil {
		return err
	}
	if member == nil {
		return ErrNotFound
	}
	if member.SuspendedAt != nil && !hasOrder {
		return failed("這位使用者已被停權，不能幫他開訂單")
	}
	return nil
}

// MoveBundleItem moves all or part of a line in a settled, not yet ordered
// bundle to another member: theirs as a claim, or fallen when they own the
// bundle. Who owes more for it is told (NT-17).
func (s *GroupBuyService) MoveBundleItem(ctx context.Context, in MoveBundleItemInput) (*BundleView, error) {
	c, err := managerCaller(ctx)
	if err != nil {
		return nil, err
	}
	itemID := strings.ToLower(in.ItemID)
	at, err := s.locateLine(ctx, c, itemID)
	if err != nil {
		return nil, err
	}
	to, from, owner := strings.ToLower(in.ToUserID), strings.ToLower(in.ExpectedFromUserID), strings.ToLower(in.ExpectedOwnerUserID)
	if to == "" || from == "" || owner == "" {
		return nil, invalid("要指定給誰，並帶上你看到的持有人與主人")
	}
	if in.Quantity < 1 {
		return nil, invalid("數量至少是 1")
	}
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
		if err := checkMovable(gb, ref.b, gb.EffectiveStatus(now) == groupbuy.GroupBuyStatusActive); err != nil {
			return err
		}
		if ref.b.OwnerID != owner {
			orders, err := tx.Orders([]string{ref.b.OwnerID}, nil)
			if err != nil {
				return err
			}
			return seenChanged(tx, gb, at, orders)
		}
		had, err := tx.Orders([]string{to}, nil)
		if err != nil {
			return err
		}
		if err := receiverMember(tx, to, len(had) > 0); err != nil {
			return err
		}
		if in.Contact != nil && len(had) == 0 {
			if contactErr != nil {
				return contactErr
			}
			o, err := newOrder(gb.ID, to, contact, now)
			if err != nil {
				return err
			}
			if err := tx.InsertOrder(o); err != nil {
				return err
			}
		}
		orders, err := tx.LockOrders([]string{from, to, owner}, nil)
		if err != nil {
			return err
		}
		toOrder := orderOfMember(orders, to)
		if toOrder == nil {
			return invalid("這位成員還沒有訂單，要填聯絡方式")
		}
		if toOrder.User.Deleted() {
			return ErrNotFound // deleted while the insert waited for their row
		}
		// The orders are read: so are the prices and VIP standing the amounts
		// are of.
		if gb, err = tx.GroupBuy(); err != nil {
			return err
		}
		holder, it := lineByID(orders, itemID)
		if it == nil || holder.UserID != from || it.Quantity != in.ExpectedLineQuantity {
			return seenChanged(tx, gb, at, orders)
		}
		if err := checkLine(holder, it, to, in.Quantity); err != nil {
			return err
		}
		p := gb.ProductByID(at.productID)
		b := p.Bundle(at.id)
		plan, err := gb.PlanMove(p, b, holder, toOrder, it, in.Quantity)
		if err != nil {
			return err
		}
		plan.Line.ID = uuid.NewString()
		// The owner's order already counts these pieces at its worst.
		if to != b.OwnerID {
			w := &groupbuy.OrderWrite{Order: toOrder, Insert: []*groupbuy.OrderItem{plan.Line}}
			if err := gb.CheckWorstCaseGoods(toOrder, w); err != nil {
				return err
			}
		}
		confirmed, err := tx.HasConfirmedShare()
		if err != nil {
			return err
		}
		if confirmed && !in.ExpectedConfirmedShare ||
			plan.Receiver != in.ExpectedReceiverAmount || plan.Giver != in.ExpectedGiverAmount {
			return seenChanged(tx, gb, at, orders)
		}
		notices, err := s.amountRose(c.id, gb, toOrder)
		if err != nil {
			return err
		}
		if err := tx.MoveItem(it, plan.Line); err != nil {
			return err
		}
		if err := tx.TouchOrders([]string{holder.ID, toOrder.ID}, now); err != nil {
			return err
		}
		if notices == nil {
			return nil
		}
		after, err := tx.Orders([]string{to}, nil)
		if err != nil {
			return err
		}
		rows, err := notices(gb, orderOfMember(after, to))
		if err != nil {
			return err
		}
		return tx.Notify(rows)
	})
	if err != nil {
		return nil, err
	}
	return s.oneBundle(ctx, c, at.gb.ID, at.productID, at.id)
}

func (s *GroupBuyService) previewMove(ctx context.Context, c caller, itemID, userID string, quantity int) (*BundlePreview, error) {
	at, err := s.locateLine(ctx, c, itemID)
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
		if err := checkMovable(gb, b, gb.EffectiveStatus(now) == groupbuy.GroupBuyStatusActive); err != nil {
			return err
		}
		// The owner's order and every holder's.
		orders, err := tx.Orders([]string{b.OwnerID}, []string{b.ID})
		if err != nil {
			return err
		}
		holder, it := lineByID(orders, itemID)
		ownerOrder := orderOfMember(orders, b.OwnerID)
		if it == nil {
			return ErrNotFound // moved or taken back since it was located
		}
		if ownerOrder == nil {
			return fmt.Errorf("bundle %s: its owner has no order", b.ID)
		}
		if err := checkLine(holder, it, userID, quantity); err != nil {
			return err
		}
		to, has, err := receiver(tx, userID)
		if err != nil {
			return err
		}
		if err := receiverMember(tx, userID, has); err != nil {
			return err
		}
		plan, err := gb.PlanMove(p, b, holder, to, it, quantity)
		if err != nil {
			return err
		}
		if userID != b.OwnerID {
			w := &groupbuy.OrderWrite{Order: to, Insert: []*groupbuy.OrderItem{plan.Line}}
			if err := gb.CheckWorstCaseGoods(to, w); err != nil {
				return err
			}
		}
		seen, err := gb.SeenBundle(ownerOrder, p, b)
		if err != nil {
			return err
		}
		names, err := tx.UserNames([]string{seen.OwnerUserID})
		if err != nil {
			return err
		}
		seen.OwnerName = names[seen.OwnerUserID]
		*out = BundlePreview{Seen: &seen, ReceiverAmount: plan.Receiver, GiverAmount: plan.Giver,
			WorstCaseAmount: plan.Receiver, ReceiverHasOrder: has, GiverUserID: holder.UserID, LineQuantity: it.Quantity}
		out.HasConfirmedShare, err = tx.HasConfirmedShare()
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
