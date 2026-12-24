package groupbuy

import (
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
