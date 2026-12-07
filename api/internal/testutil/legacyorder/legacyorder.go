// Package legacyorder inserts orders in the pre-stage-3 shape of the orders
// and order_items tables, straight in SQL. The order code was removed in
// work item 2-0 and is rebuilt in stage 3; until then this is the only way
// tests get "an order already exists", and the one place to change when
// work item 3-1 reshapes the tables.
//
// Tests normally call fixtures.Order. This package exists for the postgres
// repository tests, which cannot import fixtures without an import cycle.
package legacyorder

import (
	"fmt"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

// Line is one order item. A zero Status means unordered; an empty SpecID
// stores NULL.
type Line struct {
	ProductID string
	SpecID    string
	Quantity  int
	Status    groupbuy.OrderItemStatus
}

// Insert writes the order orderID placed by userID in groupBuyID, with one
// order item per line. The item IDs are derived from orderID.
func Insert(t testing.TB, db *gorm.DB, orderID, groupBuyID, userID string, lines ...Line) {
	t.Helper()
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(
			`INSERT INTO orders (id, group_buy_id, user_id, total_amount, payment_status, created_at)
			 VALUES (?, ?, ?, 0, ?, ?)`,
			orderID, groupBuyID, userID, int(groupbuy.PaymentStatusUnset),
			time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		).Error; err != nil {
			return err
		}
		for i, l := range lines {
			status := l.Status
			if status == groupbuy.OrderItemStatusUnspecified {
				status = groupbuy.OrderItemStatusUnordered
			}
			var specID any
			if l.SpecID != "" {
				specID = l.SpecID
			}
			if err := tx.Exec(
				`INSERT INTO order_items (id, order_id, product_id, spec_id, quantity, status, price)
				 VALUES (?, ?, ?, ?, ?, ?, 0)`,
				testid.ID(fmt.Sprintf("%s/item-%d", orderID, i)), orderID, l.ProductID, specID, l.Quantity, int(status),
			).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("legacyorder.Insert(%s): %v", orderID, err)
	}
}

// ChoosePickup records that the order chose the pickup option
// pickupOptionID. Until work item 3-1 adds orders.pickup_type, an order's
// pickup choice is its shipping_method_id pointing at the group buy's
// pickup_options row.
func ChoosePickup(t testing.TB, db *gorm.DB, orderID, pickupOptionID string) {
	t.Helper()
	if err := db.Exec(`UPDATE orders SET shipping_method_id = ? WHERE id = ?`, pickupOptionID, orderID).Error; err != nil {
		t.Fatalf("legacyorder.ChoosePickup(%s): %v", orderID, err)
	}
}
