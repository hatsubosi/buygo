package groupbuy

import (
	"fmt"
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// itemStatusStep is the place of each status on the way to the buyer
// (IT-01); failed is off the line.
var itemStatusStep = map[OrderItemStatus]int{
	OrderItemStatusUnordered:       0,
	OrderItemStatusOrdered:         1,
	OrderItemStatusArrivedOverseas: 2,
	OrderItemStatusShippedOverseas: 3,
	OrderItemStatusArrivedDomestic: 4,
	OrderItemStatusDelivered:       5,
}

// CheckAdvance applies A-7's limits on an advance: from is unordered,
// ordered, arrived overseas or shipped overseas; to is ordered, arrived
// overseas, shipped overseas or arrived domestic, and later than from.
// Steps may be skipped (IT-01); delivered is only reached by handing goods
// to a member (IT-13). Anything else is domainerr.ErrInvalidArgument.
func CheckAdvance(from, to OrderItemStatus) error {
	f, okFrom := itemStatusStep[from]
	t, okTo := itemStatusStep[to]
	switch {
	case !okFrom || f > itemStatusStep[OrderItemStatusShippedOverseas]:
		return fmt.Errorf("%w: 不能從這個狀態整批推進", domainerr.ErrInvalidArgument)
	case to == OrderItemStatusDelivered:
		return fmt.Errorf("%w: 發送完成要在出貨頁逐人交付，不能整批推進", domainerr.ErrInvalidArgument)
	case !okTo || t < itemStatusStep[OrderItemStatusOrdered] || t > itemStatusStep[OrderItemStatusArrivedDomestic]:
		return fmt.Errorf("%w: 不能整批推進到這個狀態", domainerr.ErrInvalidArgument)
	case t <= f:
		return fmt.Errorf("%w: 狀態只能往後推進", domainerr.ErrInvalidArgument)
	}
	return nil
}

// CheckFailFrom applies A-8's limit on the source status of marking items
// failed: anything but delivered and failed.
func CheckFailFrom(from OrderItemStatus) error {
	if _, ok := itemStatusStep[from]; !ok || from == OrderItemStatusDelivered {
		return fmt.Errorf("%w: 發送完成或失敗的商品不能標記失敗", domainerr.ErrInvalidArgument)
	}
	return nil
}

// ErrBundleLine refuses a per-spec or per-line action on a piece of a bundle
// (BD-37): a bundle moves and fails as a whole.
var ErrBundleLine = fmt.Errorf("%w: 套組要整套處理，請到這項商品的各套操作", domainerr.ErrFailedPrecondition)

// CheckFailItem applies A-8's rules on marking one item failed: the item is
// not delivered or failed (domainerr.ErrFailedPrecondition), and quantity,
// when given, is between 1 and the item's quantity
// (domainerr.ErrInvalidArgument). It returns how many units fail: the
// whole item when quantity is nil.
func CheckFailItem(it *OrderItem, quantity *int) (int, error) {
	if it.BundleID != "" {
		return 0, ErrBundleLine
	}
	if it.Status == OrderItemStatusDelivered || it.Status == OrderItemStatusFailed {
		return 0, fmt.Errorf("%w: 發送完成或失敗的商品不能標記失敗", domainerr.ErrFailedPrecondition)
	}
	if quantity == nil {
		return it.Quantity, nil
	}
	if *quantity < 1 || *quantity > it.Quantity {
		return 0, fmt.Errorf("%w: 數量必須在 1 到 %d 之間", domainerr.ErrInvalidArgument, it.Quantity)
	}
	return *quantity, nil
}

// SpecLine asks for Quantity units of one spec (A-7's lines).
type SpecLine struct {
	SpecID   string
	Quantity int
}

// CheckSpecLines applies A-7's rules on the lines of a request: at least
// one, each naming a spec with a quantity above 0, no spec twice.
func CheckSpecLines(lines []SpecLine) error {
	if len(lines) == 0 {
		return fmt.Errorf("%w: 至少要有一個規格", domainerr.ErrInvalidArgument)
	}
	seen := make(map[string]bool, len(lines))
	for i, l := range lines {
		switch {
		case l.SpecID == "":
			return fmt.Errorf("%w: lines[%d] 沒有規格", domainerr.ErrInvalidArgument, i)
		case l.Quantity <= 0:
			return fmt.Errorf("%w: lines[%d] 的數量必須大於 0", domainerr.ErrInvalidArgument, i)
		case seen[l.SpecID]:
			return fmt.Errorf("%w: 同一個規格出現了兩次", domainerr.ErrInvalidArgument)
		}
		seen[l.SpecID] = true
	}
	return nil
}

// AllocItem is an order item that an allocation may take from, with what
// a preview shows about it.
type AllocItem struct {
	ID        string
	OrderID   string
	SpecID    string
	User      *user.User
	Quantity  int
	OrderedAt time.Time
}

// Allocation is one item's part of an allocation (groupbuy.proto
// Allocation): Quantity of its ItemQuantity units move; Split when only part
// of it does, LeftBehind = ItemQuantity - Quantity. Quantity 0 is an item
// not reached.
type Allocation struct {
	SpecID       string
	OrderID      string
	User         *user.User
	Quantity     int
	Split        bool
	LeftBehind   int
	OrderedAt    time.Time
	ItemQuantity int
}

// Allocate gives want units of specID to items, in the order given (the
// caller sorts them: earliest order first for an advance, latest first for
// marking failed), and returns one allocation per item. An item that fits
// in what is left moves whole; the first one that does not is split; the
// rest get 0. When the items hold fewer than want units it is
// domainerr.ErrResourceExhausted with QUANTITY_EXCEEDED, the spec and what
// the items hold.
func Allocate(specID string, items []*AllocItem, want int) ([]*Allocation, error) {
	have := 0
	for _, it := range items {
		have += it.Quantity
	}
	if have < want {
		return nil, domainerr.WithDetail(domainerr.ErrResourceExhausted,
			domainerr.Detail{Reason: domainerr.ReasonQuantityExceeded, SpecID: specID, Remaining: have},
			fmt.Sprintf("數量不足：這個規格在來源狀態只有 %d 個", have))
	}
	out := make([]*Allocation, 0, len(items))
	remain := want
	for _, it := range items {
		take := min(it.Quantity, remain)
		remain -= take
		out = append(out, &Allocation{
			SpecID:       specID,
			OrderID:      it.OrderID,
			User:         it.User,
			Quantity:     take,
			Split:        take > 0 && take < it.Quantity,
			LeftBehind:   it.Quantity - take,
			OrderedAt:    it.OrderedAt,
			ItemQuantity: it.Quantity,
		})
	}
	return out, nil
}

// AllocateRequest is one batch allocation over a group buy's specs
// (algorithms.md A-7, A-8). The repository reads the group buy and calls
// check with it, then requires every spec of Lines to belong to it
// (domainerr.ErrNotFound for the whole request otherwise, AZ-01). For each
// line, by spec ID, it reads the spec's items in From, earliest order
// first (latest first when LatestFirst), with their members, and
// allocates with Allocate; one line short fails the whole request.
//
// Without Write it reads one snapshot, takes no locks and returns every
// item of the listed specs in From (a preview). With Write it runs one
// transaction in the lock order of algorithms.md: the group buy row FOR
// SHARE, the specs FOR UPDATE by ID, the orders of the items in From FOR
// KEY SHARE by ID, then the items FOR UPDATE; an item that moves whole
// gets status To, one that moves in part keeps the rest in From and a new
// item with NewID(), the same order, product, spec, unit price and order
// time takes the moved part in To. Every write is conditional on the item
// still being in From with its quantity; one that touches no row rolls
// back with domainerr.ErrAborted and CONFLICT. It returns only the
// allocations that moved something.
type AllocateRequest struct {
	GroupBuyID  string
	From, To    OrderItemStatus
	Lines       []SpecLine
	LatestFirst bool
	Write       bool
	NewID       func() string
	// Notices, when set, names the letters the moved items call for.
	Notices func(moved []*Allocation) []notify.Pending
}

// SpecSummaryRow is one spec of a group buy with its quantity in each item
// status that has any (A-18: every spec, ordered or not).
type SpecSummaryRow struct {
	ProductID        string
	ProductName      string
	SpecID           string
	SpecName         string
	MaxQuantity      *int
	IsDefault        bool
	ProductSortOrder int
	SpecSortOrder    int
	Quantities       map[OrderItemStatus]int
	MemberProposed   bool // the product is a proposed one
	Bundle           bool // a piece of a bundle product (BD-37)
}

// SpecSummary is the batch screen's overview (GetSpecSummary): the rows by
// product, then spec; the orders with at least one non-failed item; and
// the pending payment records.
type SpecSummary struct {
	Rows                []*SpecSummaryRow
	BuyerCount          int
	PendingPaymentCount int
	// PendingProposalCount counts the proposals waiting for review (PX-36).
	PendingProposalCount int
	// OverseasTrackingNumbers are the group buy's overseas tracking numbers,
	// oldest first (TN-05: only the people who run the group buy read them).
	OverseasTrackingNumbers []*TrackingNumber
}

// OrderFilter is a filter of the manager's order list (A-18). The numbers
// are the API's OrderFilter; 0 is "all".
type OrderFilter int

const (
	OrderFilterAll OrderFilter = iota
	// OrderFilterDeliverable: some item arrived domestically.
	OrderFilterDeliverable
	// OrderFilterNotFullyPaid: payment status unpaid or partial.
	OrderFilterNotFullyPaid
	// OrderFilterNoPickupChosen: pickup type empty.
	OrderFilterNoPickupChosen
	// OrderFilterStoreSystemPending: store pickup through the store's own
	// system, not yet reported as filled in (the link need not exist).
	OrderFilterStoreSystemPending
	// OrderFilterPaymentPending: some payment record is pending.
	OrderFilterPaymentPending
	// OrderFilterOverpaid: payment status overpaid.
	OrderFilterOverpaid
)

// OrderFilters lists the filters, "all" first.
var OrderFilters = []OrderFilter{
	OrderFilterAll, OrderFilterDeliverable, OrderFilterNotFullyPaid, OrderFilterNoPickupChosen,
	OrderFilterStoreSystemPending, OrderFilterPaymentPending, OrderFilterOverpaid,
}

// MatchesOrderFilter reports whether o, with its amounts a, passes f.
// o must be loaded with its items and payments.
func (g *GroupBuy) MatchesOrderFilter(f OrderFilter, o *Order, a OrderAmounts) bool {
	switch f {
	case OrderFilterAll:
		return true
	case OrderFilterDeliverable:
		return o.hasItemIn(OrderItemStatusArrivedDomestic)
	case OrderFilterNotFullyPaid:
		return a.Summary.Status == payment.StatusUnpaid || a.Summary.Status == payment.StatusPartial
	case OrderFilterNoPickupChosen:
		return o.PickupType == PickupTypeUnspecified
	case OrderFilterStoreSystemPending:
		opt := g.PickupOption(PickupTypeStore)
		return o.PickupType == PickupTypeStore && opt != nil &&
			opt.InfoMode == PickupInfoModeExternalLink && o.PickupExternalDoneAt == nil
	case OrderFilterPaymentPending:
		for _, p := range o.Payments {
			if p.Status == payment.RecordPending {
				return true
			}
		}
		return false
	case OrderFilterOverpaid:
		return a.Summary.Status == payment.StatusOverpaid
	}
	return false
}

// PlanDelivery picks the items MarkOrderDelivered hands over (A-8b, IT-11,
// IT-12): the listed ones, each of which must belong to o (else
// domainerr.ErrNotFound for the whole request; a repeated ID is
// domainerr.ErrInvalidArgument), or every item in arrived_domestic when none
// is listed. No target, or one that is not ordered, arrived overseas,
// shipped overseas or arrived domestically, is domainerr.ErrFailedPrecondition.
func PlanDelivery(o *Order, itemIDs []string) ([]*OrderItem, error) {
	var targets []*OrderItem
	if len(itemIDs) == 0 {
		for _, it := range o.Items {
			if it.Status == OrderItemStatusArrivedDomestic {
				targets = append(targets, it)
			}
		}
		if len(targets) == 0 {
			return nil, fmt.Errorf("%w: 這張訂單沒有可出貨的商品", domainerr.ErrFailedPrecondition)
		}
		return targets, nil
	}
	seen := make(map[string]bool, len(itemIDs))
	for _, id := range itemIDs {
		if seen[id] {
			return nil, fmt.Errorf("%w: 同一筆商品重複出現", domainerr.ErrInvalidArgument)
		}
		seen[id] = true
	}
	byID := make(map[string]*OrderItem, len(o.Items))
	for _, it := range o.Items {
		byID[it.ID] = it
	}
	for _, id := range itemIDs {
		it := byID[id]
		if it == nil {
			return nil, domainerr.ErrNotFound
		}
		targets = append(targets, it)
	}
	for _, it := range targets {
		switch it.Status {
		case OrderItemStatusOrdered, OrderItemStatusArrivedOverseas, OrderItemStatusShippedOverseas, OrderItemStatusArrivedDomestic:
		default:
			return nil, fmt.Errorf("%w: 未下單、已失敗或已發送完成的商品不能出貨", domainerr.ErrFailedPrecondition)
		}
	}
	return targets, nil
}
