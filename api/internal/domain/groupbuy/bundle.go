package groupbuy

import (
	"slices"
	"time"

	"github.com/shopspring/decimal"
)

// A bundle product is bought whole and split into its specs, the pieces
// (BD-01).

// BundleOpening says who may open a bundle of a bundle product; empty is no
// bundle product.
type BundleOpening string

const (
	BundleOpeningManagers BundleOpening = "managers"
	BundleOpeningMembers  BundleOpening = "members"
)

// Limits of a bundle product (BD-01).
const (
	MaxBundles        = 100
	MaxBundlePieces   = 100
	MaxBundleQuantity = 1000
)

// Bundle is one opened bundle of a bundle product (BD-09). Its owner pays
// for what nobody claims.
type Bundle struct {
	ID        string
	ProductID string
	OwnerID   string
	Number    int
	// SelfOpened: the owner opened it and keeps a piece in it (BD-20).
	SelfOpened                     bool
	CreatedAt                      time.Time
	SettledAt, OrderedAt, FailedAt *time.Time
	// Claimed is how many of each spec are held in it, failed lines left
	// out; loaded with a group buy.
	Claimed map[string]int
}

// MaxNewBundles is the most bundles one save may open.
const MaxNewBundles = 10

// PastBundle is a bundle product of an earlier group buy, to copy from: no
// more than its names, counts and original prices (BD-08).
type PastBundle struct {
	ProductID      string
	GroupBuyTitle  string
	Name           string
	SourceCurrency string
	PriceOriginal  decimal.Decimal
	Pieces         []PastPiece
	CreatedAt      time.Time // the group buy's
}

// PastPiece is one spec of a PastBundle.
type PastPiece struct {
	Name           string
	BundleQuantity int
	PriceOriginal  decimal.Decimal
}

// IsBundle says whether p is a bundle product.
func (p *Product) IsBundle() bool { return p.BundleOpening != "" }

// PiecesTotal is what the pieces of one bundle add up to in the source
// currency, their original price times their count; it must equal the
// product's price (BD-02).
func PiecesTotal(specs []*ProductSpec) decimal.Decimal {
	var total decimal.Decimal
	for _, s := range specs {
		if s.BundleQuantity == nil || s.PriceOriginal == nil {
			continue // no constraint rules such a row out
		}
		total = total.Add(s.PriceOriginal.Mul(decimal.NewFromInt(int64(*s.BundleQuantity))))
	}
	return total
}

// BundlePrice is what one bundle costs in TWD, the pieces' converted prices
// times their counts, and the same at the VIP prices; the latter is nil
// unless every piece has one (BD-07). It is computed from the specs, so
// blanking their VIP prices for a viewer blanks it too (VP-08).
func (p *Product) BundlePrice() (total int64, vip *int64) {
	var vipTotal int64
	allVIP := true
	for _, s := range p.Specs {
		if s.BundleQuantity == nil {
			continue // as PiecesTotal
		}
		n := int64(*s.BundleQuantity)
		total += s.PriceFinal * n
		if s.VIPPriceFinal == nil {
			allVIP = false
			continue
		}
		vipTotal += *s.VIPPriceFinal * n
	}
	if allVIP {
		vip = &vipTotal
	}
	return total, vip
}

// Bundle returns p's opened bundle with the ID, nil when it has none.
func (p *Product) Bundle(id string) *Bundle {
	for _, b := range p.Bundles {
		if b.ID == id {
			return b
		}
	}
	return nil
}

// ProductByID returns g's product with the ID, nil when it has none.
func (g *GroupBuy) ProductByID(id string) *Product {
	for _, p := range g.Products {
		if p.ID == id {
			return p
		}
	}
	return nil
}

// Unclaimed is how many pieces of p's bundle b nobody holds, over all specs;
// 0 once it is settled or has failed.
func (p *Product) Unclaimed(b *Bundle) int {
	if b.SettledAt != nil || b.FailedAt != nil {
		return 0
	}
	n := 0
	for _, s := range p.Specs {
		if s.BundleQuantity != nil {
			n += max(*s.BundleQuantity-b.Claimed[s.ID], 0)
		}
	}
	return n
}

// unclaimedLines are the lines of o's member that would fall to them if they
// held each spec of the bundle up to held: one per spec, at the price a new
// line of theirs takes now.
func (g *GroupBuy) unclaimedLines(o *Order, p *Product, held map[string]int) []*OrderItem {
	var out []*OrderItem
	for _, s := range p.Specs {
		if s.BundleQuantity == nil {
			continue
		}
		n := *s.BundleQuantity - held[s.ID]
		if n <= 0 {
			continue
		}
		it := &OrderItem{ProductID: p.ID, SpecID: s.ID, Quantity: n, Status: OrderItemStatusUnordered}
		if g.PricingMode != PricingModeWholeOrder {
			price := s.PriceFinal
			if o.VIP && s.VIPPriceFinal != nil {
				price = *s.VIPPriceFinal
			}
			it.UnitPrice = &price
		}
		out = append(out, it)
	}
	return out
}

// GoodsOf is the goods amount of an order of o's member with just these
// lines.
func (g *GroupBuy) GoodsOf(o *Order, lines []*OrderItem) (int64, error) {
	t, err := g.OrderTotals(&Order{ID: o.ID, VIP: o.VIP, Items: lines})
	if err != nil {
		return 0, err
	}
	return g.Pricing().Goods(t), nil
}

// OwnerAmounts is what one bundle comes to for its owner o: what their own
// claims in it add to the order's goods, what the pieces that fall to them add
// on top (the real lines once settled, until then what would fall as claims
// stand), and both, which is always their sum.
func (g *GroupBuy) OwnerAmounts(o *Order, p *Product, b *Bundle) (claimed, fall, total int64, err error) {
	var rest, own, fallen []*OrderItem
	for _, it := range o.Items {
		switch {
		case it.BundleID != b.ID:
			rest = append(rest, it)
		case it.BundleFallback:
			fallen = append(fallen, it)
		default:
			own = append(own, it)
		}
	}
	if b.SettledAt == nil && b.FailedAt == nil {
		fallen = g.unclaimedLines(o, p, b.Claimed)
	}
	var sums [3]int64
	lines := rest
	for i, add := range [][]*OrderItem{nil, own, fallen} {
		lines = append(slices.Clip(lines), add...)
		if sums[i], err = g.GoodsOf(o, lines); err != nil {
			return 0, 0, 0, err
		}
	}
	return sums[1] - sums[0], sums[2] - sums[1], sums[2] - sums[0], nil
}

// FallTotal is what the unclaimed pieces of all of o's unsettled bundles would
// add to the goods together, as claims stand: rounding the whole order can
// differ by a dollar from the sum over the bundles.
func (g *GroupBuy) FallTotal(o *Order) (int64, error) {
	lines := slices.Clip(o.Items)
	for _, owned := range o.OwnedBundles {
		p := g.ProductByID(owned.ProductID)
		if p == nil {
			continue
		}
		if b := p.Bundle(owned.ID); b != nil && b.SettledAt == nil {
			lines = append(lines, g.unclaimedLines(o, p, b.Claimed)...)
		}
	}
	with, err := g.GoodsOf(o, lines)
	if err != nil {
		return 0, err
	}
	without, err := g.GoodsOf(o, o.Items)
	return with - without, err
}
