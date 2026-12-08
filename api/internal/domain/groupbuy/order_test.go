package groupbuy_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

// OR-05: the latest ordered_at goes first; at equal times the larger ID
// does, so the result never depends on input order. Items past unordered
// are never touched.
func TestPlanReduction_LatestFirstThenLargerID(t *testing.T) {
	t0 := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	item := func(id string, at time.Time, qty int, st groupbuy.OrderItemStatus) *groupbuy.OrderItem {
		return &groupbuy.OrderItem{ID: id, OrderedAt: at, Quantity: qty, Status: st}
	}
	items := []*groupbuy.OrderItem{
		item("a", t0, 2, groupbuy.OrderItemStatusUnordered),
		item("c", t0.Add(time.Hour), 5, groupbuy.OrderItemStatusOrdered),
		item("b", t0, 2, groupbuy.OrderItemStatusUnordered),
		item("z", t0.Add(-time.Hour), 1, groupbuy.OrderItemStatusUnordered),
	}
	assert.Equal(t, []groupbuy.ItemChange{{ID: "b"}, {ID: "a", Quantity: 1}}, groupbuy.PlanReduction(items, 3))

	reversed := []*groupbuy.OrderItem{items[3], items[2], items[1], items[0]}
	assert.Equal(t, []groupbuy.ItemChange{{ID: "b", Quantity: 1}}, groupbuy.PlanReduction(reversed, 1))

	// More than the unordered items hold: all of them go, nothing else.
	assert.Equal(t, []groupbuy.ItemChange{{ID: "b"}, {ID: "a"}, {ID: "z"}}, groupbuy.PlanReduction(items, 9))
	assert.Empty(t, groupbuy.PlanReduction(items, 0))
}
