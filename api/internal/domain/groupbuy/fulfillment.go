package groupbuy

import (
	"fmt"
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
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

// CheckFailItem applies A-8's rules on marking one item failed: the item is
// not delivered or failed (domainerr.ErrFailedPrecondition), and quantity,
// when given, is between 1 and the item's quantity
// (domainerr.ErrInvalidArgument). It returns how many units fail: the
// whole item when quantity is nil.
func CheckFailItem(it *OrderItem, quantity *int) (int, error) {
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
// SHARE, the specs FOR UPDATE by ID, then the items FOR UPDATE; an item
// that moves whole gets status To, one that moves in part keeps the rest
// in From and a new item with NewID(), the same order, product, spec,
// unit price and order time takes the moved part in To. Every write is
// conditional on the item still being in From with its quantity; one that
// touches no row rolls back with domainerr.ErrAborted and CONFLICT. It
// returns only the allocations that moved something.
type AllocateRequest struct {
	GroupBuyID  string
	From, To    OrderItemStatus
	Lines       []SpecLine
	LatestFirst bool
	Write       bool
	NewID       func() string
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
}

// SpecSummary is the batch screen's overview (GetSpecSummary): the rows by
// product, then spec; the orders with at least one non-failed item; and
// the pending payment records.
type SpecSummary struct {
	Rows                []*SpecSummaryRow
	BuyerCount          int
	PendingPaymentCount int
}
