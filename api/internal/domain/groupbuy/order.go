package groupbuy

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/domain/organizer"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
)

// Text limits of an order in characters (OR-18), the same as the table's
// CHECKs. Counted with utf8.RuneCountInString, never len.
const (
	MaxOrderNoteRunes     = 500
	MaxAddressRunes       = 200
	MaxRecipientRunes     = 50 // recipient name, phone, store brand and store name
	MaxContactHandleRunes = 100
)

// ContactPlatforms are the values orders.contact_platform accepts.
var ContactPlatforms = organizer.Platforms

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", domainerr.ErrInvalidArgument, fmt.Sprintf(format, args...))
}

// CheckRunes rejects s when it is longer than max characters (OR-18).
func CheckRunes(field, s string, max int) error {
	if utf8.RuneCountInString(s) > max {
		return invalid("%s最多 %d 個字", field, max)
	}
	return nil
}

// PickupInput is a member's or manager's pickup choice (common Pickup).
type PickupInput struct {
	Type           PickupType
	RecipientName  string
	RecipientPhone string
	Address        string
	StoreBrand     string
	StoreName      string
}

// ApplyPickup sets o's pickup to in (A-3b): the type must be offered
// (PK-01); in external-link store mode the four recipient fields are
// cleared (PK-05), otherwise the type's fields are required (PK-02); a new
// type records the option's current fee, the same type keeps the recorded
// fee; fields of other types are cleared, and a type other than store also
// clears PickupExternalDoneAt. Errors are InvalidArgument.
func (g *GroupBuy) ApplyPickup(o *Order, in PickupInput) error {
	opt := g.PickupOption(in.Type)
	if opt == nil {
		return invalid("這個團購沒有開放這種取貨方式")
	}
	name, phone := strings.TrimSpace(in.RecipientName), strings.TrimSpace(in.RecipientPhone)
	address := strings.TrimSpace(in.Address)
	brand, store := strings.TrimSpace(in.StoreBrand), strings.TrimSpace(in.StoreName)
	switch {
	case in.Type == PickupTypeSelf:
		name, phone, address, brand, store = "", "", "", "", ""
	case in.Type == PickupTypeHome:
		brand, store = "", ""
		if address == "" || name == "" || phone == "" {
			return invalid("宅配要填地址、收件人與電話")
		}
	case in.Type == PickupTypeStore && opt.InfoMode == PickupInfoModeExternalLink:
		name, phone, address, brand, store = "", "", "", "", ""
	default: // store, collected here
		address = ""
		if brand == "" || store == "" || name == "" || phone == "" {
			return invalid("店到店要填超商、門市、收件人與電話")
		}
	}
	for _, c := range []struct {
		field, value string
		max          int
	}{
		{"地址", address, MaxAddressRunes},
		{"收件人", name, MaxRecipientRunes},
		{"電話", phone, MaxRecipientRunes},
		{"超商", brand, MaxRecipientRunes},
		{"門市", store, MaxRecipientRunes},
	} {
		if err := CheckRunes(c.field, c.value, c.max); err != nil {
			return err
		}
	}
	if o.PickupType != in.Type {
		o.PickupType = in.Type
		o.ShippingFee = opt.Fee
	}
	o.RecipientName, o.RecipientPhone, o.Address, o.StoreBrand, o.StoreName = name, phone, address, brand, store
	if in.Type != PickupTypeStore {
		o.PickupExternalDoneAt = nil // only a store pickup has a store system to fill in
	}
	return nil
}

// LiveItems returns o's non-failed items of the spec, in o's order.
func (o *Order) LiveItems(specID string) []*OrderItem {
	var out []*OrderItem
	for _, it := range o.Items {
		if it.SpecID == specID && it.Status != OrderItemStatusFailed {
			out = append(out, it)
		}
	}
	return out
}

// ItemChange is a new quantity for an unordered item; 0 deletes it.
type ItemChange struct {
	ID       string
	Quantity int
}

// PlanReduction takes need units off the unordered items among items, the
// latest ordered_at first and, at equal times, the larger ID first (OR-05).
// Items that are not unordered are left alone. It returns fewer units than
// need only when the unordered items hold fewer.
func PlanReduction(items []*OrderItem, need int) []ItemChange {
	var unordered []*OrderItem
	for _, it := range items {
		if it.Status == OrderItemStatusUnordered {
			unordered = append(unordered, it)
		}
	}
	slices.SortFunc(unordered, func(a, b *OrderItem) int {
		if c := b.OrderedAt.Compare(a.OrderedAt); c != 0 {
			return c
		}
		return strings.Compare(b.ID, a.ID)
	})
	var out []ItemChange
	for _, it := range unordered {
		if need <= 0 {
			break
		}
		if it.Quantity <= need {
			out = append(out, ItemChange{ID: it.ID})
			need -= it.Quantity
			continue
		}
		out = append(out, ItemChange{ID: it.ID, Quantity: it.Quantity - need})
		need = 0
	}
	return out
}

// hasItemIn reports whether any of o's items is in one of the statuses.
func (o *Order) hasItemIn(statuses ...OrderItemStatus) bool {
	for _, it := range o.Items {
		if slices.Contains(statuses, it.Status) {
			return true
		}
	}
	return false
}

// HasDeliveredItem reports whether any item was delivered (PK-06).
func (o *Order) HasDeliveredItem() bool {
	return o.hasItemIn(OrderItemStatusDelivered)
}

// NeedsPickupChoice: no pickup yet, and the group buy asks for it at order
// time or an item arrived domestically (A-18 needs_pickup_choice, the same
// condition as A-15's "choose a pickup").
func (g *GroupBuy) NeedsPickupChoice(o *Order) bool {
	return o.PickupType == PickupTypeUnspecified &&
		(g.PickupTiming == PickupTimingAtOrder || o.hasItemIn(OrderItemStatusArrivedDomestic))
}

// PaymentTimingChanged: the payment timing changed after o was created
// (A-18).
func (g *GroupBuy) PaymentTimingChanged(o *Order) bool {
	return g.PaymentTimingChangedAt != nil && g.PaymentTimingChangedAt.After(o.CreatedAt)
}

// CancelBlocker returns why o cannot be cancelled at now, or nil (A-3c,
// OR-12), checking in A-3c's order: the group buy is effectively open
// (NOT_OPEN), every non-failed item is unordered, no payment record is
// confirmed (HAS_CONFIRMED_PAYMENT), no cost share is confirmed
// (HAS_CONFIRMED_SHARE). o must be loaded with its payments.
func (g *GroupBuy) CancelBlocker(o *Order, now time.Time) error {
	if g.EffectiveStatus(now) != GroupBuyStatusActive {
		return domainerr.WithReason(domainerr.ErrFailedPrecondition, domainerr.ReasonNotOpen, "團購已經不是開放中，不能取消")
	}
	// BD-22: a bundle's owner answers for it; BD-18: nor does a settled
	// bundle's piece go back.
	if len(o.OwnedBundles) > 0 {
		b := o.OwnedBundles[0]
		return domainerr.WithDetail(domainerr.ErrFailedPrecondition,
			domainerr.Detail{Reason: domainerr.ReasonBundleOwner, BundleID: b.ID},
			fmt.Sprintf("你是第 %d 套的主人，請先取消那一套，或請主辦人換主人", b.Number))
	}
	for _, it := range o.Items {
		if it.Status != OrderItemStatusFailed && it.BundleSettled {
			return domainerr.WithDetail(domainerr.ErrFailedPrecondition,
				domainerr.Detail{Reason: domainerr.ReasonBundleSettled, BundleID: it.BundleID},
				"套組已經結算，不能取消，請聯絡主辦人")
		}
	}
	for _, it := range o.Items {
		if it.Status != OrderItemStatusFailed && it.Status != OrderItemStatusUnordered {
			return fmt.Errorf("%w: 已有商品下單完成，不能取消，請聯絡主辦人", domainerr.ErrFailedPrecondition)
		}
	}
	for _, p := range o.Payments {
		if p.Status == payment.RecordConfirmed {
			return domainerr.WithReason(domainerr.ErrFailedPrecondition, domainerr.ReasonHasConfirmedPayment, "已有確認的付款，請聯絡主辦人")
		}
	}
	if o.HasConfirmedShare() {
		return domainerr.WithReason(domainerr.ErrFailedPrecondition, domainerr.ReasonHasConfirmedShare, "已有確定的費用分攤，請聯絡主辦人")
	}
	return nil
}

// HasConfirmedShare: o owes a confirmed cost share (A-3c). A share that
// rounded to 0 owes nothing and does not count.
func (o *Order) HasConfirmedShare() bool {
	for _, s := range o.CostShares {
		if s.Amount > 0 {
			return true
		}
	}
	return false
}

// StoreLink is the convenience-store link that applies to o: its own, else
// the group-wide one of the store option in external-link mode; empty when
// o is not a store pickup in that mode or there is no link yet.
func (g *GroupBuy) StoreLink(o *Order) string {
	if o.PickupType != PickupTypeStore {
		return ""
	}
	opt := g.PickupOption(PickupTypeStore)
	if opt == nil || opt.InfoMode != PickupInfoModeExternalLink {
		return ""
	}
	if o.PickupExternalURL != "" {
		return o.PickupExternalURL
	}
	return opt.ExternalURL
}

// TodoKind is a thing a member must do on an order (A-15, GetMyTodos).
type TodoKind int

const (
	// TodoChoosePickup: choose how to get the order.
	TodoChoosePickup TodoKind = iota + 1
	// TodoPayDifference: pay what is owed and not reported yet (A-15).
	TodoPayDifference
	// TodoFillStoreSystem: fill in the store pickup in the convenience
	// store's own system, through the group buy's link.
	TodoFillStoreSystem
	// TodoConfirmPayments: payments wait for someone who runs the group buy
	// or the event. Not one of Todos: it is not about an order of their own.
	TodoConfirmPayments
	// TodoReviewProposals: proposed products wait for someone who runs the
	// group buy (PX-36). Not one of Todos either.
	TodoReviewProposals
)

// Todos returns which of A-15's three things the owner of o has to do, in
// the order choose pickup, pay, fill in the store system; none for a group
// buy that is archived. Payment is due once it is asked at order time, or an
// item arrived domestically or was delivered; what the member reported and
// nobody has confirmed yet is not asked for again.
func (g *GroupBuy) Todos(o *Order, a OrderAmounts) []TodoKind {
	if g.Status == GroupBuyStatusArchived {
		return nil
	}
	var out []TodoKind
	if g.NeedsPickupChoice(o) {
		out = append(out, TodoChoosePickup)
	}
	if a.Summary.Unreported() > 0 && (g.PaymentTiming == PaymentTimingAtOrder ||
		o.hasItemIn(OrderItemStatusArrivedDomestic, OrderItemStatusDelivered)) {
		out = append(out, TodoPayDifference)
	}
	if g.StoreLink(o) != "" && o.PickupExternalDoneAt == nil {
		out = append(out, TodoFillStoreSystem)
	}
	return out
}

// NeedsAction is whether o has any of A-15's things to do (GetMyOrders sorts
// by it; GetMyTodos lists them with Todos).
func (g *GroupBuy) NeedsAction(o *Order, a OrderAmounts) bool {
	return len(g.Todos(o, a)) > 0
}

// OrderNotices is what a write of one order has to tell people, decided from
// the order as stored; gb is the group buy it was stored under.
type OrderNotices func(gb *GroupBuy, after *Order) ([]notify.Pending, error)

// Payable is what o owes in all, never below zero.
func (g *GroupBuy) Payable(o *Order) (int64, error) {
	t, err := g.OrderTotals(o)
	if err != nil {
		return 0, err
	}
	return g.Pricing().Amounts(t).Summary.Payable, nil
}
