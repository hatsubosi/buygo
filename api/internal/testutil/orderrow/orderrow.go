// Package orderrow inserts orders, their items and payments straight in SQL.
// For tests that need "an order in this exact state", this is how
// a test gets one, and the one place to change when the tables change.
//
// Every time the rules compare with "now" is written explicitly, as the
// tables have no default for orders.created_at and order_items.ordered_at.
//
// Tests normally call the fixtures package (fixtures.Order, fixtures.Payment,
// fixtures.OrderPickup). This package exists for the postgres repository
// tests, which cannot import fixtures without an import cycle.
package orderrow

import (
	"fmt"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

// DefaultTime is the created_at of orders and the ordered_at of items (and
// the paid_at of payments) when the test gives none.
var DefaultTime = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// Line is one order item. A zero Status means unordered; a zero OrderedAt
// means the order's created_at; an empty SpecID means the product's default
// spec; a nil UnitPrice stores NULL.
type Line struct {
	ProductID string
	SpecID    string
	Quantity  int
	Status    groupbuy.OrderItemStatus
	OrderedAt time.Time
	UnitPrice *int64
	UnitFee   int64  // the pinned proxy fee of one unit
	BundleID  string // the opened bundle of a piece; empty stores NULL
	Fallback  bool   // the piece fell to the bundle's owner
}

// Insert writes the order orderID placed by userID in groupBuyID at
// DefaultTime, with one order item per line. The item IDs are derived from
// orderID. The contact is a valid LINE handle.
func Insert(t testing.TB, db *gorm.DB, orderID, groupBuyID, userID string, lines ...Line) {
	t.Helper()
	InsertAt(t, db, orderID, groupBuyID, userID, DefaultTime, lines...)
}

// InsertAt is Insert with the order's created_at given.
func InsertAt(t testing.TB, db *gorm.DB, orderID, groupBuyID, userID string, createdAt time.Time, lines ...Line) {
	t.Helper()
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(
			`INSERT INTO orders (id, group_buy_id, user_id, contact_platform, contact_handle, pickup_code, created_at, updated_at)
			 VALUES (?, ?, ?, 'line', 'test-handle', ?, ?, ?)`,
			orderID, groupBuyID, userID, "pickup-"+orderID, createdAt, createdAt,
		).Error; err != nil {
			return err
		}
		for i, l := range lines {
			status := l.Status
			if status == "" {
				status = groupbuy.OrderItemStatusUnordered
			}
			orderedAt := l.OrderedAt
			if orderedAt.IsZero() {
				orderedAt = createdAt
			}
			specID := l.SpecID
			if specID == "" {
				var defaults []string
				if err := tx.Raw(`SELECT id FROM product_specs WHERE product_id = ? AND is_default`, l.ProductID).Scan(&defaults).Error; err != nil {
					return err
				}
				if len(defaults) != 1 {
					return fmt.Errorf("line %d has no SpecID and product %s has no default spec", i, l.ProductID)
				}
				specID = defaults[0]
			}
			var bundleID any
			if l.BundleID != "" {
				bundleID = l.BundleID
			}
			if err := tx.Exec(
				`INSERT INTO order_items (id, order_id, product_id, spec_id, quantity, unit_price, unit_fee, status, ordered_at, bundle_id, bundle_fallback)
				 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				testid.ID(fmt.Sprintf("%s/item-%d", orderID, i)), orderID, l.ProductID, specID, l.Quantity, l.UnitPrice, l.UnitFee, string(status), orderedAt,
				bundleID, l.Fallback,
			).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("orderrow.Insert(%s): %v", orderID, err)
	}
}

// ChoosePickup records that the order chose pickup type t.
func ChoosePickup(t testing.TB, db *gorm.DB, orderID string, pickupType groupbuy.PickupType) {
	t.Helper()
	text := map[groupbuy.PickupType]string{
		groupbuy.PickupTypeSelf: "self", groupbuy.PickupTypeHome: "home", groupbuy.PickupTypeStore: "store",
	}[pickupType]
	if text == "" {
		t.Fatalf("orderrow.ChoosePickup(%s): unknown pickup type %v", orderID, pickupType)
	}
	if err := db.Exec(`UPDATE orders SET pickup_type = ? WHERE id = ?`, text, orderID).Error; err != nil {
		t.Fatalf("orderrow.ChoosePickup(%s): %v", orderID, err)
	}
}

// Payment statuses and methods, the values payments accepts.
const (
	PaymentPending   = "pending"
	PaymentConfirmed = "confirmed"
	PaymentRejected  = "rejected"

	MethodCash     = "cash"
	MethodTransfer = "transfer"
)

// Payment is one payments row for an order. Zero values: Status pending,
// Method cash, PaidAt DefaultTime. ID, OrderID, Amount (not 0) and
// RecordedBy (an existing user) are required. A confirmed payment gets
// confirmed_at = PaidAt and confirmed_by = ConfirmedBy, or RecordedBy when
// that is empty; a rejected one gets RejectReason.
type Payment struct {
	ID             string
	OrderID        string
	RegistrationID string // set instead of OrderID for a registration's payment
	Status         string
	Method         string
	AccountLast5   string
	Amount         int64
	PaidAt         time.Time
	RecordedBy     string
	ConfirmedBy    string
	RejectReason   string
}

// InsertPayment writes the payment row.
func InsertPayment(t testing.TB, db *gorm.DB, p Payment) {
	t.Helper()
	if p.Status == "" {
		p.Status = PaymentPending
	}
	if p.Method == "" {
		p.Method = MethodCash
	}
	if p.PaidAt.IsZero() {
		p.PaidAt = DefaultTime
	}
	var last5, rejectReason, confirmedBy, orderID, registrationID any
	var confirmedAt any
	if p.OrderID != "" {
		orderID = p.OrderID
	}
	if p.RegistrationID != "" {
		registrationID = p.RegistrationID
	}
	if p.AccountLast5 != "" {
		last5 = p.AccountLast5
	}
	switch p.Status {
	case PaymentConfirmed:
		confirmedAt = p.PaidAt
		confirmedBy = p.ConfirmedBy
		if p.ConfirmedBy == "" {
			confirmedBy = p.RecordedBy
		}
	case PaymentRejected:
		rejectReason = p.RejectReason
		if p.RejectReason == "" {
			rejectReason = "rejected in a test"
		}
	}
	err := db.Exec(
		`INSERT INTO payments (id, order_id, registration_id, method, account_last5, amount, paid_at, status, reject_reason,
			confirmed_at, confirmed_by, recorded_by, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, orderID, registrationID, p.Method, last5, p.Amount, p.PaidAt, p.Status, rejectReason,
		confirmedAt, confirmedBy, p.RecordedBy, p.PaidAt,
	).Error
	if err != nil {
		t.Fatalf("orderrow.InsertPayment(%s): %v", p.ID, err)
	}
}
