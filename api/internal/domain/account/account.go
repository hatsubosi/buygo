// Package account holds the rules for a user deleting themselves (AU-15 to
// AU-19, algorithms.md A-13c). They look across orders, registrations, group
// buys and events, which the user package cannot import.
package account

import (
	"context"
	"slices"
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// BlockerKind is why a user cannot delete themselves yet. The values match
// user.proto's DeletionBlockerKind, and blockers are listed in this order.
type BlockerKind int

const (
	Sysadmin             BlockerKind = 1
	OrderNotReceived     BlockerKind = 2
	OrderNotPaid         BlockerKind = 3
	RegistrationNotEnded BlockerKind = 4
	GroupBuyNotArchived  BlockerKind = 5
	EventNotArchived     BlockerKind = 6
	BundleOwner          BlockerKind = 7
)

// Blocker is one thing in the way. GroupBuyID or EventID, and Title, say
// where; none is set for Sysadmin.
type Blocker struct {
	Kind       BlockerKind
	GroupBuyID string
	EventID    string
	Title      string
}

// Owned is a group buy or event the user created.
type Owned struct {
	ID     string
	Title  string
	Status lifecycle.Status
}

// Holdings is everything of a user that the rules look at.
type Holdings struct {
	User          *user.User
	Orders        []*groupbuy.Order // with items, payments, adjustments and cost shares
	GroupBuys     map[string]*groupbuy.GroupBuy
	Registrations []*event.Registration
	Events        map[string]*event.Event
	OwnGroupBuys  []Owned
	OwnEvents     []Owned
	// ProposedGroupBuys are the group buys they have a proposal or a
	// proposer's contact in.
	ProposedGroupBuys []string
}

// Blockers lists what keeps the user from deleting themselves at now
// (AU-16, AU-17), by kind and within a kind in the order of Holdings.
// What is archived never blocks: its organizer has settled it, and nobody
// else could ever clear an order there.
func (h *Holdings) Blockers(now time.Time) ([]Blocker, error) {
	var out []Blocker
	if h.User.Role == user.RoleSysAdmin {
		out = append(out, Blocker{Kind: Sysadmin})
	}
	for _, o := range h.Orders {
		gb := h.GroupBuys[o.GroupBuyID]
		if gb.Status == lifecycle.Archived {
			continue
		}
		at := Blocker{GroupBuyID: gb.ID, Title: gb.Title}
		if slices.ContainsFunc(o.Items, func(it *groupbuy.OrderItem) bool {
			return it.Status != groupbuy.OrderItemStatusDelivered && it.Status != groupbuy.OrderItemStatusFailed
		}) {
			at.Kind = OrderNotReceived
			out = append(out, at)
		}
		totals, err := gb.OrderTotals(o)
		if err != nil {
			return nil, err
		}
		if gb.Pricing().Amounts(totals).Summary.Difference > 0 {
			at.Kind = OrderNotPaid
			out = append(out, at)
		}
		// BD-51: the unclaimed pieces of a bundle still fall to its owner
		// until it is ordered.
		if slices.ContainsFunc(o.OwnedBundles, func(b *groupbuy.Bundle) bool { return b.OrderedAt == nil }) {
			at.Kind = BundleOwner
			out = append(out, at)
		}
	}
	for _, r := range h.Registrations {
		if ev := h.Events[r.EventID]; ev.Status != lifecycle.Archived && ev.EndTime.After(now) {
			out = append(out, Blocker{Kind: RegistrationNotEnded, EventID: ev.ID, Title: ev.Title})
		}
	}
	for _, g := range h.OwnGroupBuys {
		if g.Status != lifecycle.Archived {
			out = append(out, Blocker{Kind: GroupBuyNotArchived, GroupBuyID: g.ID, Title: g.Title})
		}
	}
	for _, e := range h.OwnEvents {
		if e.Status != lifecycle.Archived {
			out = append(out, Blocker{Kind: EventNotArchived, EventID: e.ID, Title: e.Title})
		}
	}
	slices.SortStableFunc(out, func(a, b Blocker) int { return int(a.Kind - b.Kind) })
	return out, nil
}

// Repository Port. In both, domainerr.ErrNotFound means there is no such
// user, or no longer.
type Repository interface {
	// Load reads the user's holdings from one snapshot.
	Load(ctx context.Context, userID string) (*Holdings, error)
	// Delete removes the user's personal data (AU-15) at now, in one
	// transaction that holds everything check looks at; an error from check
	// leaves all as it was. domainerr.ErrAborted when an order,
	// registration, group buy or event of theirs appeared meanwhile.
	Delete(ctx context.Context, userID string, now time.Time, check func(*Holdings) error) error
	// IsDeleted reports whether the user exists and has been deleted: what
	// tells "no longer" from "never" after Load or Delete said NotFound.
	IsDeleted(ctx context.Context, userID string) (bool, error)
}
