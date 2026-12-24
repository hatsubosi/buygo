package model

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

// A new line's row keeps its bundle and its fallback flag, and reads back
// with them; an ordinary line stores NULL (BD-41).
func TestOrderItemCopiesBundleColumns(t *testing.T) {
	in := &groupbuy.OrderItem{ID: "i", OrderID: "o", BundleID: "b", BundleFallback: true}
	row := FromDomainOrderItem(in)
	if assert.NotNil(t, row.BundleID) {
		assert.Equal(t, "b", *row.BundleID)
	}
	assert.True(t, row.BundleFallback)
	back := (&Order{Items: []*OrderItem{row}}).ToDomain().Items[0]
	assert.Equal(t, []any{"b", true}, []any{back.BundleID, back.BundleFallback})

	assert.Nil(t, FromDomainOrderItem(&groupbuy.OrderItem{}).BundleID)
}
