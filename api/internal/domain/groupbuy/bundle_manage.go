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
