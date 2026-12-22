package handler

import (
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// QR-03: the pickup code goes only to the order's owner, from the one converter.
func TestRule_QR03_PickupCodeOnlyToOwner_Converter(t *testing.T) {
	v := &service.OrderView{
		Order:    &groupbuy.Order{ID: "o1", GroupBuyID: "g1", CreatedAt: handlerT0, PickupCode: "code-0123456789abcdefghij"},
		GroupBuy: &groupbuy.GroupBuy{ID: "g1"},
	}
	assert.Equal(t, "code-0123456789abcdefghij", toProtoOrder("", v, forOrderOwner).PickupCode)
	assert.Empty(t, toProtoOrder("", v, forOrderManager).PickupCode)
	assert.Nil(t, toProtoOrder("", nil, forOrderOwner), "nil stays nil")
}

// QR-03 over every RPC that returns an order: the ones only the owner can
// call carry the code; the management ones never do, even here, where the
// organizer is also the order's owner. QR-04 at the handler too.
func TestRule_QR03_PickupCodeOnlyToOwner_RPCs(t *testing.T) {
	db, h, org := newGBHandler(t)
	s := settingsProto()
	s.PickupTiming = v1.PickupTiming_PICKUP_TIMING_AT_ORDER
	gb := createGBProto(t, h, org, s)
	product, err := h.AddProduct(org, connect.NewRequest(&v1.AddProductRequest{GroupBuyId: gb.Id,
		Product: &v1.ProductInput{Name: "snack", PriceOriginal: "1000", Specs: []*v1.SpecInput{{}}}}))
	require.NoError(t, err)
	spec := product.Msg.Product.Specs[0].Id
	setGBStatus(t, db, gb.Id, "open")

	line := &v1.Contact{Platform: v1.ContactPlatform_CONTACT_PLATFORM_LINE, Handle: "@me"}
	self := &v1.Pickup{Type: v1.PickupType_PICKUP_TYPE_SELF}
	items := func(n int32) []*v1.DesiredQuantity { return []*v1.DesiredQuantity{{SpecId: spec, Quantity: n}} }

	saved, err := h.SaveMyOrder(org, connect.NewRequest(&v1.SaveMyOrderRequest{GroupBuyId: gb.Id, Items: items(2), Contact: line, Pickup: self, NoticeAgreed: true}))
	require.NoError(t, err)
	order := saved.Msg.Order
	code := order.PickupCode
	require.GreaterOrEqual(t, len(code), 22, "SaveMyOrder")

	owner := func(name string, o *v1.Order, err error) {
		t.Helper()
		require.NoError(t, err, name)
		assert.Equal(t, code, o.GetPickupCode(), name)
	}
	managed := func(name string, o *v1.Order, err error) {
		t.Helper()
		require.NoError(t, err, name)
		require.Equal(t, order.Id, o.GetId(), name)
		assert.Empty(t, o.PickupCode, name)
	}
	pay := func(amount int64) *v1.PaymentInput {
		return &v1.PaymentInput{Method: v1.PaymentMethod_PAYMENT_METHOD_CASH, Amount: amount, PaidAt: order.CreatedAt}
	}

	mine, err := h.GetMyGroupBuyOrder(org, connect.NewRequest(&v1.GetMyGroupBuyOrderRequest{GroupBuyId: gb.Id}))
	owner("GetMyGroupBuyOrder", mine.Msg.Order, err)
	all, err := h.GetMyOrders(org, connect.NewRequest(&v1.GetMyOrdersRequest{}))
	require.NoError(t, err)
	require.Len(t, all.Msg.Orders, 1)
	owner("GetMyOrders", all.Msg.Orders[0], nil)
	picked, err := h.UpdateMyPickup(org, connect.NewRequest(&v1.UpdateMyPickupRequest{OrderId: order.Id, Pickup: self}))
	require.NoError(t, err)
	owner("UpdateMyPickup", picked.Msg.Order, nil)
	added, err := h.AddMyPayment(org, connect.NewRequest(&v1.AddMyPaymentRequest{OrderId: order.Id, Payment: pay(10)}))
	require.NoError(t, err)
	owner("AddMyPayment", added.Msg.Order, nil)
	paymentID := added.Msg.Order.Payments[0].Id
	edited, err := h.UpdateMyPayment(org, connect.NewRequest(&v1.UpdateMyPaymentRequest{PaymentId: paymentID, Payment: pay(11)}))
	require.NoError(t, err)
	owner("UpdateMyPayment", edited.Msg.Order, nil)
	removed, err := h.DeleteMyPayment(org, connect.NewRequest(&v1.DeleteMyPaymentRequest{PaymentId: paymentID}))
	require.NoError(t, err)
	owner("DeleteMyPayment", removed.Msg.Order, nil)

	userID := order.User.Id
	adjusted, err := h.AdjustOrder(org, connect.NewRequest(&v1.AdjustOrderRequest{GroupBuyId: gb.Id, UserId: userID, Items: items(3), Contact: line}))
	require.NoError(t, err)
	managed("AdjustOrder", adjusted.Msg.Order, nil)
	set, err := h.SetOrderPickup(org, connect.NewRequest(&v1.SetOrderPickupRequest{OrderId: order.Id, Pickup: self}))
	require.NoError(t, err)
	managed("SetOrderPickup", set.Msg.Order, nil)
	extra, err := h.AddOrderAdjustment(org, connect.NewRequest(&v1.AddOrderAdjustmentRequest{OrderId: order.Id, Label: "x", Amount: 5}))
	require.NoError(t, err)
	managed("AddOrderAdjustment", extra.Msg.Order, nil)
	adjustmentID := extra.Msg.Order.Adjustments[0].Id
	changed, err := h.UpdateOrderAdjustment(org, connect.NewRequest(&v1.UpdateOrderAdjustmentRequest{AdjustmentId: adjustmentID, Label: "y", Amount: 6}))
	require.NoError(t, err)
	managed("UpdateOrderAdjustment", changed.Msg.Order, nil)
	dropped, err := h.DeleteOrderAdjustment(org, connect.NewRequest(&v1.DeleteOrderAdjustmentRequest{AdjustmentId: adjustmentID}))
	require.NoError(t, err)
	managed("DeleteOrderAdjustment", dropped.Msg.Order, nil)
	recorded, err := h.AddOrderPayment(org, connect.NewRequest(&v1.AddOrderPaymentRequest{OrderId: order.Id, Payment: pay(20)}))
	require.NoError(t, err)
	managed("AddOrderPayment", recorded.Msg.Order, nil)
	reported, err := h.AddMyPayment(org, connect.NewRequest(&v1.AddMyPaymentRequest{OrderId: order.Id, Payment: pay(30)}))
	require.NoError(t, err)
	pending := func(o *v1.Order) *v1.Payment {
		for _, p := range o.Payments {
			if p.Status == v1.PaymentRecordStatus_PAYMENT_RECORD_STATUS_PENDING {
				return p
			}
		}
		t.Fatal("no pending payment")
		return nil
	}
	confirmed, err := h.ConfirmPayment(org, connect.NewRequest(&v1.ConfirmPaymentRequest{PaymentId: pending(reported.Msg.Order).Id, ExpectedAmount: 30}))
	require.NoError(t, err)
	managed("ConfirmPayment", confirmed.Msg.Order, nil)
	reported, err = h.AddMyPayment(org, connect.NewRequest(&v1.AddMyPaymentRequest{OrderId: order.Id, Payment: pay(40)}))
	require.NoError(t, err)
	rejected, err := h.RejectPayment(org, connect.NewRequest(&v1.RejectPaymentRequest{PaymentId: pending(reported.Msg.Order).Id, Reason: "no"}))
	require.NoError(t, err)
	managed("RejectPayment", rejected.Msg.Order, nil)
	listed, err := h.ListGroupBuyOrders(org, connect.NewRequest(&v1.ListGroupBuyOrdersRequest{GroupBuyId: gb.Id}))
	require.NoError(t, err)
	require.Len(t, listed.Msg.Orders, 1)
	managed("ListGroupBuyOrders", listed.Msg.Orders[0], nil)
	one, err := h.GetOrder(org, connect.NewRequest(&v1.GetOrderRequest{OrderId: order.Id}))
	require.NoError(t, err)
	managed("GetOrder", one.Msg.Order, nil)
	failed, err := h.FailOrderItem(org, connect.NewRequest(&v1.FailOrderItemRequest{OrderItemId: one.Msg.Order.Items[0].Id, Quantity: new(int32(1))}))
	require.NoError(t, err)
	managed("FailOrderItem", failed.Msg.Order, nil)
	require.NoError(t, db.Exec(`UPDATE order_items SET status = 'arrived_domestic' WHERE order_id = ? AND status <> 'failed'`, order.Id).Error)
	delivered, err := h.MarkOrderDelivered(org, connect.NewRequest(&v1.MarkOrderDeliveredRequest{OrderId: order.Id}))
	require.NoError(t, err)
	managed("MarkOrderDelivered", delivered.Msg.Order, nil)

	// QR-04: the lookup answers with the ids only; anyone else gets NotFound.
	got, err := h.GetOrderByPickupCode(org, connect.NewRequest(&v1.GetOrderByPickupCodeRequest{Code: code}))
	require.NoError(t, err)
	assert.Equal(t, gb.Id, got.Msg.GroupBuyId)
	assert.Equal(t, order.Id, got.Msg.OrderId)
	stranger := fixtures.AuthContext(fixtures.User(t, db, "stranger", user.RoleUser))
	var want string
	for name, c := range map[string]struct {
		owner bool
		code  string
	}{"a stranger": {false, code}, "unknown": {true, "AAAAAAAAAAAAAAAAAAAAAA"}, "not a uuid": {true, "bad"}, "empty": {true, ""}} {
		ctx := stranger
		if c.owner {
			ctx = org
		}
		_, err := h.GetOrderByPickupCode(ctx, connect.NewRequest(&v1.GetOrderByPickupCodeRequest{Code: c.code}))
		assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err), name)
		require.Error(t, err, name)
		if want == "" {
			want = err.Error()
		}
		assert.Equal(t, want, err.Error(), name)
	}
}
