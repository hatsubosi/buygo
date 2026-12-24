package groupbuy

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
)

// MaxBundleAdvance is the most bundles one advance names (BD-36).
const MaxBundleAdvance = 100

// SeenBundle is b of p as a manager sees it now, given its owner's order
// (BD-33): who pays, the pieces that fall or fell to them and what those come
// to. The owner's name is left empty.
func (g *GroupBuy) SeenBundle(owner *Order, p *Product, b *Bundle) (domainerr.BundleSeen, error) {
	seen := domainerr.BundleSeen{BundleID: b.ID, OwnerUserID: b.OwnerID, Settled: b.SettledAt != nil}
	fallen := map[string]int{}
	if b.SettledAt == nil && b.FailedAt == nil {
		for _, it := range g.unclaimedLines(owner, p, b.Claimed) {
			fallen[it.SpecID] += it.Quantity
		}
	} else {
		for _, it := range owner.Items {
			if it.BundleID == b.ID && it.BundleFallback && it.Status != OrderItemStatusFailed {
				fallen[it.SpecID] += it.Quantity
			}
		}
	}
	for _, s := range p.Specs {
		if n := fallen[s.ID]; n > 0 {
			seen.Fallen = append(seen.Fallen, domainerr.FallenPiece{SpecID: s.ID, Quantity: n})
		}
	}
	var err error
	_, seen.FallAmount, _, err = g.OwnerAmounts(owner, p, b)
	return seen, err
}

// FallenIn is what fell to the holder of o in these bundles: the pieces, and
// what those lines add to the goods of the whole order, so that several
// bundles round as one sum.
func (g *GroupBuy) FallenIn(o *Order, bundleIDs []string) (pieces int, amount int64, err error) {
	all, err := g.OrderTotals(o)
	if err != nil {
		return 0, 0, err
	}
	rest := *o
	rest.Items = nil
	for _, it := range o.Items {
		if !it.BundleFallback || !slices.Contains(bundleIDs, it.BundleID) {
			rest.Items = append(rest.Items, it)
		} else if it.Status != OrderItemStatusFailed {
			pieces += it.Quantity
		}
	}
	without, err := g.OrderTotals(&rest)
	if err != nil {
		return 0, 0, err
	}
	pricing := g.Pricing()
	return pieces, pricing.Goods(all) - pricing.Goods(without), nil
}

// CheckSeen rejects a request's account of a bundle that cannot be compared:
// of another bundle, a piece twice, or a piece with less than 1. It lowers
// the IDs' case.
func CheckSeen(bundleID string, seen *domainerr.BundleSeen) error {
	if seen == nil {
		return invalid("要帶上你看到的那一套")
	}
	seen.BundleID, seen.OwnerUserID = strings.ToLower(seen.BundleID), strings.ToLower(seen.OwnerUserID)
	if seen.BundleID != bundleID {
		return invalid("看到的不是同一套")
	}
	seen.Fallen = slices.Clone(seen.Fallen)
	named := map[string]bool{}
	for i := range seen.Fallen {
		f := &seen.Fallen[i]
		f.SpecID = strings.ToLower(f.SpecID)
		if named[f.SpecID] || f.Quantity < 1 {
			return invalid("看到的子項目重複，或數量小於 1")
		}
		named[f.SpecID] = true
	}
	return nil
}

// SameFall says whether the two name the same pieces at the same amount; the
// order of the pieces does not matter.
func SameFall(a, b domainerr.BundleSeen) bool {
	pieces := func(s domainerr.BundleSeen) map[string]int {
		out := map[string]int{}
		for _, f := range s.Fallen {
			out[f.SpecID] += f.Quantity
		}
		return out
	}
	return a.FallAmount == b.FallAmount && maps.Equal(pieces(a), pieces(b))
}

// AdvanceItems are the lines of the bundle in status from, of the named
// pieces or, with none named, of all. A named spec that is not a piece of p is
// ErrNotFound; a bundle, or a named piece, with no line there is
// FailedPrecondition (BD-36).
func AdvanceItems(orders []*Order, p *Product, b *Bundle, specIDs []string, from OrderItemStatus) ([]*OrderItem, error) {
	named := map[string]bool{}
	for _, id := range specIDs {
		if !slices.ContainsFunc(p.Specs, func(s *ProductSpec) bool { return s.ID == id }) {
			return nil, domainerr.ErrNotFound
		}
		named[id] = true
	}
	var out []*OrderItem
	there := map[string]bool{}
	for _, o := range orders {
		for _, it := range o.Items {
			if it.BundleID == b.ID && it.Status == from && (len(named) == 0 || named[it.SpecID]) {
				out = append(out, it)
				there[it.SpecID] = true
			}
		}
	}
	for _, s := range p.Specs {
		if named[s.ID] && !there[s.ID] {
			return nil, fmt.Errorf("%w: 第 %d 套的「%s」沒有這個狀態的商品", domainerr.ErrFailedPrecondition, b.Number, s.Name)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: 第 %d 套沒有這個狀態的商品", domainerr.ErrFailedPrecondition, b.Number)
	}
	return out, nil
}

// WorstOfBundle is how much o's goods could go up in all, were its member the
// owner of p's bundle b: every piece of it they do not hold (BD-14, BD-53).
func (g *GroupBuy) WorstOfBundle(o *Order, p *Product, b *Bundle) (int64, error) {
	held := map[string]int{}
	for _, it := range o.Items {
		if it.BundleID == b.ID && it.Status != OrderItemStatusFailed {
			held[it.SpecID] += it.Quantity
		}
	}
	return g.goodsAdded(o, g.unclaimedLines(o, p, held))
}

// goodsAdded is how much these lines would add to o's goods.
func (g *GroupBuy) goodsAdded(o *Order, lines []*OrderItem) (int64, error) {
	without, err := g.GoodsOf(o, o.Items)
	if err != nil {
		return 0, err
	}
	with, err := g.GoodsOf(o, append(slices.Clip(o.Items), lines...))
	return with - without, err
}

// CheckNewOwner holds to's order to its cap as the owner of b as well
// (BD-14).
func (g *GroupBuy) CheckNewOwner(to *Order, b *Bundle) error {
	after := *to
	after.OwnedBundles = append(slices.Clip(to.OwnedBundles), b)
	return g.CheckWorstCaseGoods(&after, &OrderWrite{Order: &after})
}

// OwnerChange is what making another member a bundle's owner does.
type OwnerChange struct {
	// Move are the fallen lines that go to the new owner, at their price;
	// none before the bundle is settled.
	Move []*OrderItem
	// Receiver and Giver are how much the new owner's goods go up and the old
	// owner's down at once; Worst is WorstOfBundle of the new owner.
	Receiver, Giver, Worst int64
}

// PlanOwnerChange computes the change of p's bundle b from the owner's order
// to another member's (BD-23, BD-24), for the write and its preview.
func (g *GroupBuy) PlanOwnerChange(p *Product, b *Bundle, from, to *Order) (*OwnerChange, error) {
	out := &OwnerChange{}
	var kept []*OrderItem
	for _, it := range from.Items {
		if it.BundleID != b.ID || !it.BundleFallback || it.Status != OrderItemStatusUnordered {
			kept = append(kept, it)
			continue
		}
		moved := *it
		moved.UnitPrice = g.newUnitPrice(to, p, it.SpecID)
		out.Move = append(out.Move, &moved)
	}
	var err error
	if out.Receiver, err = g.goodsAdded(to, out.Move); err != nil {
		return nil, err
	}
	before, err := g.GoodsOf(from, from.Items)
	if err != nil {
		return nil, err
	}
	after, err := g.GoodsOf(from, kept)
	if err != nil {
		return nil, err
	}
	out.Giver = before - after
	out.Worst, err = g.WorstOfBundle(to, p, b)
	return out, err
}

// newUnitPrice is the unit price a new line of o's member takes now; nil for
// a whole order's, which the order's totals price.
func (g *GroupBuy) newUnitPrice(o *Order, p *Product, specID string) *int64 {
	if g.PricingMode == PricingModeWholeOrder {
		return nil
	}
	for _, s := range p.Specs {
		if s.ID == specID {
			price := PriceFor(o.VIP, s.PriceFinal, s.VIPPriceFinal)
			return &price
		}
	}
	return nil
}

// Move is what moving a piece to another member does.
type Move struct {
	// Line is the new line on the receiver's order, without an ID.
	Line *OrderItem
	// Receiver and Giver are how much the receiver's goods go up and the
	// giver's down.
	Receiver, Giver int64
}

// PlanMove computes the move of quantity of the line it, in p's bundle b,
// from the giver's order to the receiver's (BD-39): a new line at the
// receiver's price with the old order time, fallen when the receiver owns the
// bundle and their claim otherwise.
func (g *GroupBuy) PlanMove(p *Product, b *Bundle, giver, receiver *Order, it *OrderItem, quantity int) (*Move, error) {
	line := *it
	line.ID, line.OrderID, line.Quantity = "", receiver.ID, quantity
	line.UnitPrice, line.UnitFee = g.newUnitPrice(receiver, p, it.SpecID), 0
	line.BundleFallback = receiver.UserID == b.OwnerID
	out := &Move{Line: &line}
	var err error
	if out.Receiver, err = g.goodsAdded(receiver, []*OrderItem{&line}); err != nil {
		return nil, err
	}
	var kept []*OrderItem
	for _, x := range giver.Items {
		if x.ID == it.ID {
			if x.Quantity == quantity {
				continue
			}
			left := *x
			left.Quantity -= quantity
			x = &left
		}
		kept = append(kept, x)
	}
	before, err := g.GoodsOf(giver, giver.Items)
	if err != nil {
		return nil, err
	}
	after, err := g.GoodsOf(giver, kept)
	out.Giver = before - after
	return out, err
}
