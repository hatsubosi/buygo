package postgres

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
	"github.com/hatsubosi/buygo/api/internal/testutil/orderrow"
	"github.com/hatsubosi/buygo/api/internal/testutil/pgtest"
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

// The amounts are tested in the service package against GetOrder; this is
// what the repository adds: the order of rows, the payment fields, and the
// sums of the list query.
func TestGroupBuyRepository_OrderAmountReads(t *testing.T) {
	db := pgtest.New(t)
	repo := NewGroupBuyRepository(db)
	ctx := context.Background()
	seedUser(t, db, testid.ID("u1"), "User 1", "u1@test.com")
	seedUser(t, db, testid.ID("u2"), "User 2", "u2@test.com")
	seedGroupBuy(t, repo, ctx, "gb1", testid.ID("u1"))
	seedGroupBuy(t, repo, ctx, "gb2", testid.ID("u1"))
	gbID := testid.ID("gb1")
	plain := testid.ID("gb1-spec") // the seeded product, 100

	// A second product whose "gold" spec has its own price.
	p, err := repo.CreateProduct(ctx, gbID, func(*groupbuy.GroupBuy) (*groupbuy.Product, error) {
		own := decimal.RequireFromString("1458.5")
		return &groupbuy.Product{ID: testid.ID("colors"), GroupBuyID: gbID, Name: "colors",
			PriceOriginal: decimal.RequireFromString("20.25"), Specs: []*groupbuy.ProductSpec{
				{ID: testid.ID("red"), ProductID: testid.ID("colors"), Name: "red"},
				{ID: testid.ID("gold"), ProductID: testid.ID("colors"), Name: "gold", PriceOriginal: &own, SortOrder: 1},
			}}, nil
	})
	require.NoError(t, err)
	red, gold := testid.ID("red"), testid.ID("gold")
	t0 := orderrow.DefaultTime

	_, err = repo.GetOrder(ctx, testid.ID("no-such-order"))
	require.ErrorIs(t, err, domainerr.ErrNotFound)
	_, _, err = repo.GetOrderForAmounts(ctx, testid.ID("no-such-order"))
	require.ErrorIs(t, err, domainerr.ErrNotFound)
	_, _, err = repo.ListOrderTotals(ctx, testid.ID("no-such-gb"))
	require.ErrorIs(t, err, domainerr.ErrNotFound)
	pricing, totals, err := repo.ListOrderTotals(ctx, gbID)
	require.NoError(t, err)
	assert.Empty(t, totals, "no orders yet")
	assert.True(t, decimal.RequireFromString("0.23").Equal(pricing.Rate))

	o1 := testid.ID("o1")
	orderrow.InsertAt(t, db, o1, gbID, testid.ID("u1"), t0,
		orderrow.Line{ProductID: p.ID, SpecID: gold, Quantity: 1, UnitPrice: ptrTo[int64](336), OrderedAt: t0.Add(2 * time.Hour)},
		orderrow.Line{ProductID: testid.ID("gb1-prod"), SpecID: plain, Quantity: 3, UnitPrice: ptrTo[int64](23), OrderedAt: t0},
		orderrow.Line{ProductID: p.ID, SpecID: red, Quantity: 2, UnitPrice: ptrTo[int64](5), OrderedAt: t0.Add(time.Hour)},
		orderrow.Line{ProductID: p.ID, SpecID: red, Quantity: 7, UnitPrice: ptrTo[int64](5), OrderedAt: t0.Add(30 * time.Minute), Status: groupbuy.OrderItemStatusFailed},
		orderrow.Line{ProductID: p.ID, SpecID: red, Quantity: 1, OrderedAt: t0.Add(3 * time.Hour)}) // no unit price
	require.NoError(t, db.Exec(`UPDATE orders SET shipping_fee = 60 WHERE id = ?`, o1).Error)
	orderrow.InsertPayment(t, db, orderrow.Payment{ID: testid.ID("pay-b"), OrderID: o1, Status: orderrow.PaymentConfirmed,
		Method: orderrow.MethodTransfer, AccountLast5: "12345", Amount: 300, PaidAt: t0.Add(2 * time.Hour), RecordedBy: testid.ID("u1")})
	orderrow.InsertPayment(t, db, orderrow.Payment{ID: testid.ID("pay-a"), OrderID: o1, Amount: 100, PaidAt: t0.Add(time.Hour), RecordedBy: testid.ID("u1")})
	orderrow.InsertPayment(t, db, orderrow.Payment{ID: testid.ID("pay-c"), OrderID: o1, Status: orderrow.PaymentRejected,
		Amount: 50, PaidAt: t0.Add(3 * time.Hour), RecordedBy: testid.ID("u1"), RejectReason: "wrong account"})
	orderrow.InsertPayment(t, db, orderrow.Payment{ID: testid.ID("pay-d"), OrderID: o1, Status: orderrow.PaymentConfirmed,
		Amount: -20, PaidAt: t0.Add(4 * time.Hour), RecordedBy: testid.ID("u2")})
	o2 := testid.ID("o2") // no items, no payments
	orderrow.Insert(t, db, o2, gbID, testid.ID("u2"))
	// An order of another group buy.
	orderrow.Insert(t, db, testid.ID("o3"), testid.ID("gb2"), testid.ID("u2"),
		orderrow.Line{ProductID: testid.ID("gb2-prod"), SpecID: testid.ID("gb2-spec"), Quantity: 1, UnitPrice: ptrTo[int64](23)})

	got, err := repo.GetOrder(ctx, o1)
	require.NoError(t, err)
	assert.Equal(t, int64(60), got.ShippingFee)
	var specs []string
	for _, it := range got.Items {
		specs = append(specs, it.SpecID)
	}
	assert.Equal(t, []string{plain, red, red, gold, red}, specs, "by ordered_at")
	require.Len(t, got.Payments, 4)
	assert.Equal(t, testid.ID("pay-a"), got.Payments[0].ID, "by created_at")
	b := got.Payments[1]
	assert.Equal(t, testid.ID("pay-b"), b.ID)
	assert.Equal(t, o1, b.OrderID)
	assert.Empty(t, b.RegistrationID)
	assert.Equal(t, payment.MethodTransfer, b.Method)
	assert.Equal(t, "12345", b.AccountLast5)
	assert.Equal(t, int64(300), b.Amount)
	assert.Equal(t, payment.RecordConfirmed, b.Status)
	require.NotNil(t, b.ConfirmedAt)
	assert.Equal(t, testid.ID("u1"), b.ConfirmedBy)
	assert.Equal(t, "wrong account", got.Payments[2].RejectReason)
	assert.Equal(t, int64(-20), got.Payments[3].Amount)

	_, totals, err = repo.ListOrderTotals(ctx, gbID)
	require.NoError(t, err)
	require.Len(t, totals, 2)
	t1 := totals[o1]
	assert.Equal(t, int64(336+3*23+2*5), t1.ItemsAtUnitPrice)
	// 1458.5 + 3 × 100 + 2 × 20.25 + 1 × 20.25; the failed 7 red skipped.
	assert.True(t, decimal.RequireFromString("1819.25").Equal(t1.ItemsAtOriginal), "got %s", t1.ItemsAtOriginal)
	assert.Equal(t, int64(60), t1.ShippingFee)
	assert.Equal(t, int64(280), t1.Confirmed)
	assert.Equal(t, int64(100), t1.Pending)
	assert.True(t, totals[o2].ItemsAtOriginal.IsZero())
	assert.Equal(t, groupbuy.OrderTotals{ItemsAtOriginal: totals[o2].ItemsAtOriginal}, totals[o2])

	// The list sums equal the Go sums of the loaded order.
	gotOrder, gb, err := repo.GetOrderForAmounts(ctx, o1)
	require.NoError(t, err)
	assert.Equal(t, got, gotOrder)
	assert.Equal(t, gbID, gb.ID)
	assert.Equal(t, gb.Pricing(), pricing)
	single, err := gb.OrderTotals(got)
	require.NoError(t, err)
	assert.True(t, single.ItemsAtOriginal.Equal(t1.ItemsAtOriginal))
	single.ItemsAtOriginal = t1.ItemsAtOriginal
	assert.Equal(t, single, t1)
}

func ptrTo[T any](v T) *T { return &v }

// A change aimed at an item that is no longer unordered (a manager moved it
// between the read and the write) touches no row: the save is Aborted with
// CONFLICT and nothing is written.
func TestGroupBuyRepository_SaveOrderChangeOnLockedItemConflicts(t *testing.T) {
	db := pgtest.New(t)
	repo := NewGroupBuyRepository(db)
	ctx := context.Background()
	seedUser(t, db, testid.ID("u1"), "User 1", "u1@test.com")
	seedGroupBuy(t, repo, ctx, "gb1", testid.ID("u1"))
	gbID, spec := testid.ID("gb1"), testid.ID("gb1-spec")
	orderrow.Insert(t, db, testid.ID("o1"), gbID, testid.ID("u1"),
		orderrow.Line{ProductID: testid.ID("gb1-prod"), SpecID: spec, Quantity: 2, Status: groupbuy.OrderItemStatusOrdered})

	for _, qty := range []int{0, 1} {
		_, _, err := repo.SaveOrder(ctx, gbID, testid.ID("u1"), []string{spec}, nil,
			func(groupbuy.OrderTx, *groupbuy.GroupBuy) (*groupbuy.Order, error) {
				// CHECK constraints apply before ON CONFLICT DO NOTHING does.
				return &groupbuy.Order{ID: testid.ID("o-new"), GroupBuyID: gbID, UserID: testid.ID("u1"),
					ContactPlatform: "line", ContactHandle: "h", PickupCode: "o-new-pickup-code-0123456789",
					CreatedAt: orderrow.DefaultTime, UpdatedAt: orderrow.DefaultTime}, nil
			},
			func(_ groupbuy.OrderTx, _ *groupbuy.GroupBuy, _ map[string]*groupbuy.LockedSpec, o *groupbuy.Order, isNew bool) (*groupbuy.OrderWrite, error) {
				require.False(t, isNew)
				require.Len(t, o.Items, 1)
				o.Note = "changed"
				return &groupbuy.OrderWrite{Order: o, Changes: []groupbuy.ItemChange{{ID: o.Items[0].ID, Quantity: qty}}}, nil
			})
		require.ErrorIs(t, err, domainerr.ErrAborted, "quantity %d", qty)
		reason, _ := domainerr.ReasonOf(err)
		assert.Equal(t, domainerr.ReasonConflict, reason)
	}
	var note string
	var qty int
	require.NoError(t, db.Raw(`SELECT COALESCE(note, '') FROM orders WHERE id = ?`, testid.ID("o1")).Scan(&note).Error)
	require.NoError(t, db.Raw(`SELECT quantity FROM order_items WHERE order_id = ?`, testid.ID("o1")).Scan(&qty).Error)
	assert.Empty(t, note, "the order write rolled back")
	assert.Equal(t, 2, qty)
}

// A member's edit or delete names only pending records: a write aimed at
// one that is no longer pending touches no row and is Aborted with
// CONFLICT, leaving the record as it was.
func TestGroupBuyRepository_WriteOrderPaymentOnlyTouchesPending(t *testing.T) {
	db := pgtest.New(t)
	repo := NewGroupBuyRepository(db)
	ctx := context.Background()
	seedUser(t, db, testid.ID("u1"), "User 1", "u1@test.com")
	seedGroupBuy(t, repo, ctx, "gb1", testid.ID("u1"))
	orderrow.Insert(t, db, testid.ID("o1"), testid.ID("gb1"), testid.ID("u1"),
		orderrow.Line{ProductID: testid.ID("gb1-prod"), SpecID: testid.ID("gb1-spec"), Quantity: 1})
	payID := testid.ID("pay")
	orderrow.InsertPayment(t, db, orderrow.Payment{ID: payID, OrderID: testid.ID("o1"), Status: orderrow.PaymentConfirmed,
		Method: orderrow.MethodTransfer, AccountLast5: "12345", Amount: 50, PaidAt: orderrow.DefaultTime, RecordedBy: testid.ID("u1")})

	writes := map[string]func(o *groupbuy.Order) *payment.Write{
		"update": func(o *groupbuy.Order) *payment.Write {
			p := *o.Payments[0]
			p.Amount = 1
			return &payment.Write{Update: &p}
		},
		"delete": func(*groupbuy.Order) *payment.Write { return &payment.Write{DeleteID: payID} },
	}
	for name, write := range writes {
		_, _, err := repo.WriteOrderPayment(ctx, "", payID, func(_ *groupbuy.GroupBuy, o *groupbuy.Order) (*payment.Write, error) {
			require.Len(t, o.Payments, 1)
			return write(o), nil
		})
		require.ErrorIs(t, err, domainerr.ErrAborted, name)
		reason, _ := domainerr.ReasonOf(err)
		assert.Equal(t, domainerr.ReasonConflict, reason, name)
	}
	var amount int64
	require.NoError(t, db.Raw(`SELECT amount FROM payments WHERE id = ?`, payID).Scan(&amount).Error)
	assert.Equal(t, int64(50), amount)
}
