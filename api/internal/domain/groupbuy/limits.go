package groupbuy

import (
	"github.com/shopspring/decimal"

	"github.com/hatsubosi/buygo/api/internal/domain/money"
)

// MaxLineQuantity is the most pieces one line of an order (one spec) may
// hold (OR-20); an event registration's item has the same limit (RG-16).
const MaxLineQuantity = 100_000

// CheckLineQuantity rejects a wanted quantity above MaxLineQuantity (OR-20).
func CheckLineQuantity(quantity int) error {
	if quantity > MaxLineQuantity {
		return invalid("一個規格最多 100,000 個")
	}
	return nil
}

// CheckOrderGoods rejects a write that would leave the order's goods and
// proxy fee together above money.MaxAmount (OR-21, PX-29). o is the order before the write, with g's
// products loaded; the check sums the items as w leaves them: the changed
// ones, the inserted ones, the rest as they are. A write that adds nothing
// is not checked, so that an order already above the limit (a re-pricing
// can do that) can still be reduced.
func (g *GroupBuy) CheckOrderGoods(o *Order, w *OrderWrite) error {
	if len(w.Insert) == 0 {
		return nil
	}
	return g.CheckWorstCaseGoods(o, w)
}

// CheckWorstCaseGoods is CheckOrderGoods whether or not w adds a line, for
// becoming a bundle's owner. An owner's order is checked at its worst (BD-14):
// with every piece they do not hold, of every bundle of theirs that is alive
// and not yet ordered, settled or not.
func (g *GroupBuy) CheckWorstCaseGoods(o *Order, w *OrderWrite) error {
	changed := make(map[string]int, len(w.Changes))
	for _, ch := range w.Changes {
		changed[ch.ID] = ch.Quantity
	}
	after := &Order{ID: o.ID, VIP: o.VIP}
	for _, it := range o.Items {
		if q, ok := changed[it.ID]; ok {
			if q == 0 {
				continue
			}
			c := *it
			c.Quantity = q
			it = &c
		}
		after.Items = append(after.Items, it)
	}
	after.Items = append(after.Items, w.Insert...)
	var worst []*OrderItem
	for _, owned := range o.OwnedBundles {
		p := g.ProductByID(owned.ProductID)
		if p == nil || owned.OrderedAt != nil || owned.FailedAt != nil {
			continue
		}
		held := map[string]int{}
		for _, it := range after.Items {
			if it.BundleID == owned.ID && it.Status != OrderItemStatusFailed {
				held[it.SpecID] += it.Quantity
			}
		}
		worst = append(worst, g.unclaimedLines(o, p, held)...)
	}
	after.Items = append(after.Items, worst...)
	t, err := g.OrderTotals(after)
	if err != nil {
		return err
	}
	// A converted total this far over would not even fit an int64 after the
	// rate; the rounding moves it by far less than the margin.
	if g.PricingMode == PricingModeWholeOrder &&
		t.ItemsAtOriginal.Mul(g.Pricing().RateFor(t)).GreaterThan(decimal.NewFromInt(2*money.MaxAmount)) {
		return invalid("一張訂單的商品金額與代購費不能超過 1,000,000,000 元")
	}
	p := g.Pricing()
	return money.CheckAmount("一張訂單的商品金額與代購費", p.Goods(t)+p.ProxyFee(t))
}
