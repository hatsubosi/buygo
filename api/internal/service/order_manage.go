package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
)

// ListOrdersInput is a ListGroupBuyOrders request. Query matches the
// member's display name or contact handle, ignoring case.
type ListOrdersInput struct {
	GroupBuyID string
	Filter     groupbuy.OrderFilter
	Query      string
	Limit      int
	Offset     int
}

// OrderList is a page of the manager's order list (A-18).
type OrderList struct {
	Orders []*OrderView
	// Total counts the orders matching the filter and the query.
	Total int
	// FilterCounts has a key for every filter, 0 being all orders; it
	// covers the whole group buy, ignoring the query and the paging.
	FilterCounts map[groupbuy.OrderFilter]int
	// PaymentTotals is the money of every order of the group buy, ignoring
	// the query, the filter and the paging (PY-15).
	PaymentTotals payment.Tally
}

// ListGroupBuyOrders lists the orders of a group buy for its managers,
// oldest created first (A-18). Everything is read in one snapshot in a
// fixed number of statements: the amounts of all orders come from one
// aggregate query.
func (s *GroupBuyService) ListGroupBuyOrders(ctx context.Context, in ListOrdersInput) (*OrderList, error) {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return nil, err
	}
	c := caller{id: userID, role: role, ok: true}
	limit, offset := pageBounds(in.Limit, in.Offset)
	gb, orders, totals, err := s.repo.ListOrdersForManager(ctx, in.GroupBuyID,
		func(gb *groupbuy.GroupBuy) error { return checkFulfillmentRead(c, gb) })
	if err != nil {
		return nil, err
	}
	pricing := gb.Pricing()
	out := &OrderList{FilterCounts: make(map[groupbuy.OrderFilter]int, len(groupbuy.OrderFilters))}
	for _, f := range groupbuy.OrderFilters {
		out.FilterCounts[f] = 0
	}
	query := strings.ToLower(strings.TrimSpace(in.Query))
	var matched []*OrderView
	for _, o := range orders {
		amounts := pricing.Amounts(totals[o.ID])
		out.PaymentTotals.Add(amounts.Summary, o.Payments)
		for _, f := range groupbuy.OrderFilters {
			if gb.MatchesOrderFilter(f, o, amounts) {
				out.FilterCounts[f]++
			}
		}
		if !gb.MatchesOrderFilter(in.Filter, o, amounts) || !matchesQuery(o, query) {
			continue
		}
		v, err := s.orderViewWith(gb, o, amounts)
		if err != nil {
			return nil, err
		}
		matched = append(matched, v)
	}
	out.Total = len(matched)
	start := min(offset, len(matched))
	out.Orders = slices.Clone(matched[start:min(start+limit, len(matched))])
	return out, nil
}

// matchesQuery: the lower-cased query is part of the member's display name
// or contact handle, or of the last five digits of any of the order's
// payment records, whatever their status (PY-16); % and _ are ordinary
// characters. Empty matches all.
func matchesQuery(o *groupbuy.Order, query string) bool {
	if query == "" {
		return true
	}
	name := ""
	if o.User != nil {
		name = o.User.DisplayName
	}
	return strings.Contains(strings.ToLower(name), query) || strings.Contains(strings.ToLower(o.ContactHandle), query) ||
		paidWithLast5(o.Payments, query)
}

// paidWithLast5: some payment record's last five digits contain the query.
// A record with none (cash) never matches.
func paidWithLast5(records []*payment.Record, query string) bool {
	return slices.ContainsFunc(records, func(p *payment.Record) bool {
		return p.AccountLast5 != "" && strings.Contains(p.AccountLast5, query)
	})
}

// GetOrder returns one order in full for the managers of its group buy
// (OR-14, AZ-01): contact, pickup fields, payments and amounts.
func (s *GroupBuyService) GetOrder(ctx context.Context, orderID string) (*OrderView, error) {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return nil, err
	}
	c := caller{id: userID, role: role, ok: true}
	o, gb, err := s.repo.GetOrderForAmounts(ctx, orderID)
	if err != nil {
		return nil, err
	}
	if err := checkFulfillmentRead(c, gb); err != nil {
		return nil, err
	}
	return s.orderView(gb, o)
}

// GetOrderByPickupCode finds the order a scanned pickup code belongs to
// (A-14c, QR-04), for the people who run its group buy. An unknown code and a
// caller who does not run that group buy get the same error value, so a code
// tells a guesser nothing. An archived group buy still answers.
func (s *GroupBuyService) GetOrderByPickupCode(ctx context.Context, code string) (groupBuyID, orderID string, err error) {
	c := callerOf(ctx)
	if !c.ok {
		return "", "", ErrUnauthorized
	}
	orderID, gb, err := s.repo.GetOrderByPickupCode(ctx, code)
	if errors.Is(err, ErrNotFound) {
		return "", "", errPickupNotFound
	}
	if err != nil {
		return "", "", err
	}
	if !c.canManage(gb) {
		return "", "", errPickupNotFound
	}
	return gb.ID, orderID, nil
}

// errPickupNotFound is the one answer to an unknown code and to a caller who
// does not run the group buy (QR-04).
var errPickupNotFound = fmt.Errorf("%w: 找不到這筆訂單", ErrNotFound)

// MarkOrderDelivered hands goods to one member: the listed items of the
// order, or all its items that arrived domestically (A-8b, IT-11, IT-16).
// The permission is checked on the order's own group buy (AZ-01).
func (s *GroupBuyService) MarkOrderDelivered(ctx context.Context, orderID string, itemIDs []string) (*OrderView, error) {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return nil, err
	}
	c := caller{id: userID, role: role, ok: true}
	o, gb, err := s.repo.MarkDelivered(ctx, orderID, itemIDs,
		func(gb *groupbuy.GroupBuy) error { return checkFulfillmentWrite(c, gb) })
	if err != nil {
		return nil, err
	}
	return s.orderView(gb, o)
}
