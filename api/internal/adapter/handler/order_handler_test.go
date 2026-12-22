package handler

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// Each reason goes with one code (A-17), and the detail carries spec_id
// and remaining.
func TestMapError_ReasonsKeepTheirCode(t *testing.T) {
	cases := []struct {
		sentinel error
		reason   string
		code     connect.Code
	}{
		{domainerr.ErrResourceExhausted, domainerr.ReasonQuantityExceeded, connect.CodeResourceExhausted},
		{domainerr.ErrResourceExhausted, domainerr.ReasonPerPersonLimit, connect.CodeResourceExhausted},
		{domainerr.ErrFailedPrecondition, domainerr.ReasonBelowLocked, connect.CodeFailedPrecondition},
		{domainerr.ErrFailedPrecondition, domainerr.ReasonNotOpen, connect.CodeFailedPrecondition},
		{domainerr.ErrFailedPrecondition, domainerr.ReasonHasConfirmedPayment, connect.CodeFailedPrecondition},
		{domainerr.ErrFailedPrecondition, domainerr.ReasonInviteUnusable, connect.CodeFailedPrecondition},
		{domainerr.ErrInvalidArgument, domainerr.ReasonNoticeRequired, connect.CodeInvalidArgument},
		{domainerr.ErrInvalidArgument, domainerr.ReasonPickupRequired, connect.CodeInvalidArgument},
		{domainerr.ErrAborted, domainerr.ReasonConflict, connect.CodeAborted},
	}
	for _, c := range cases {
		t.Run(c.reason, func(t *testing.T) {
			err := domainerr.WithDetail(c.sentinel, domainerr.Detail{Reason: c.reason, SpecID: "spec-1", Remaining: 2}, "訊息")
			var cerr *connect.Error
			require.True(t, errors.As(mapError(fmt.Errorf("wrapped: %w", err)), &cerr))
			assert.Equal(t, c.code, cerr.Code())
			d := errorDetail(t, cerr)
			assert.Equal(t, c.reason, d.Reason)
			assert.Equal(t, "spec-1", d.SpecId)
			assert.Equal(t, int32(2), d.Remaining)
		})
	}
}

func errorDetail(t *testing.T, cerr *connect.Error) *v1.ErrorDetail {
	t.Helper()
	for _, d := range cerr.Details() {
		v, err := d.Value()
		require.NoError(t, err)
		if ed, ok := v.(*v1.ErrorDetail); ok {
			return ed
		}
	}
	t.Fatalf("no ErrorDetail on %v", cerr)
	return nil
}

func TestOrderHandler_MyOrderRPCs(t *testing.T) {
	db, h, orgCtx := newGBHandler(t)
	svc := service.NewGroupBuyService(postgres.NewGroupBuyRepository(db), clock.New(handlerT0).Now)
	created, err := svc.CreateGroupBuy(orgCtx, service.GroupBuySettingsInput{
		Title: "東京代購", SourceCurrency: "JPY", ExchangeRate: "0.25",
		Rounding:    &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodRound},
		PricingMode: groupbuy.PricingModePerItem, PickupTiming: groupbuy.PickupTimingAtOrder, PaymentTiming: groupbuy.PaymentTimingAtOrder,
		Payment:       &service.PaymentSettingsInput{CashEnabled: true},
		PickupOptions: []service.PickupOptionInput{{Type: groupbuy.PickupTypeHome, Fee: 80, Note: "週末出貨"}},
	})
	require.NoError(t, err)
	gbID := created.GroupBuy.ID
	two := 2
	p, err := svc.AddProduct(orgCtx, gbID, service.ProductInput{Name: "餅乾", PriceOriginal: "100",
		Specs: []service.SpecInput{{Name: "原味", MaxQuantity: &two}}})
	require.NoError(t, err)
	spec := p.Specs[0]
	_, err = svc.UpdateGroupBuyStatus(orgCtx, gbID, groupbuy.GroupBuyStatusActive, nil, false)
	require.NoError(t, err)

	buyer := fixtures.User(t, db, "buyer", user.RoleUser)
	ctx := fixtures.AuthContext(buyer)
	home := &v1.Pickup{Type: v1.PickupType_PICKUP_TYPE_HOME, Address: "台北市", RecipientName: "王", RecipientPhone: "0912"}
	contact := &v1.Contact{Platform: v1.ContactPlatform_CONTACT_PLATFORM_LINE, Handle: "@wang", Note: "晚上"}
	save := func(qty int32) (*v1.SaveMyOrderResponse, error) {
		resp, err := h.SaveMyOrder(ctx, connect.NewRequest(&v1.SaveMyOrderRequest{
			GroupBuyId: gbID, Items: []*v1.DesiredQuantity{{SpecId: spec.ID, Quantity: qty}}, Contact: contact, Pickup: home,
		}))
		if err != nil {
			return nil, err
		}
		return resp.Msg, nil
	}

	// Over the cap: ResourceExhausted with the spec and what is left.
	_, err = save(3)
	var cerr *connect.Error
	require.True(t, errors.As(err, &cerr))
	assert.Equal(t, connect.CodeResourceExhausted, cerr.Code())
	d := errorDetail(t, cerr)
	assert.Equal(t, domainerr.ReasonQuantityExceeded, d.Reason)
	assert.Equal(t, spec.ID, d.SpecId)
	assert.Equal(t, int32(2), d.Remaining)

	resp, err := save(2)
	require.NoError(t, err)
	o := resp.Order
	require.NotNil(t, o)
	assert.False(t, resp.Cancelled)
	assert.Equal(t, "東京代購", o.GroupBuyTitle)
	assert.Equal(t, buyer.ID, o.User.Id)
	assert.Equal(t, v1.ContactPlatform_CONTACT_PLATFORM_LINE, o.Contact.Platform)
	assert.Equal(t, "晚上", o.Contact.Note)
	assert.Equal(t, v1.PickupType_PICKUP_TYPE_HOME, o.Pickup.Type)
	assert.Equal(t, "台北市", o.Pickup.Address)
	assert.Equal(t, "週末出貨", o.PickupNote)
	assert.Equal(t, int64(80), o.ShippingFee)
	require.Len(t, o.Items, 1)
	assert.Equal(t, "餅乾", o.Items[0].ProductName)
	assert.Equal(t, "原味", o.Items[0].SpecName)
	assert.Equal(t, v1.OrderItemStatus_ORDER_ITEM_STATUS_UNORDERED, o.Items[0].Status)
	require.NotNil(t, o.Items[0].UnitPrice)
	assert.Equal(t, int64(25), *o.Items[0].UnitPrice)
	assert.Equal(t, int64(50), o.GoodsAmount)
	assert.Equal(t, &v1.PaymentSummary{Payable: 130, Difference: 130, Status: v1.PaymentStatus_PAYMENT_STATUS_UNPAID}, o.Summary)
	assert.True(t, o.CanEditItems)
	assert.True(t, o.CanCancel)
	assert.False(t, o.NeedsPickupChoice)
	assert.Equal(t, v1.PaymentTiming_PAYMENT_TIMING_AT_ORDER, o.PaymentTiming)

	fixtures.Payment(t, db, "pay", fixtures.PaymentRow{OrderID: o.Id, Method: "transfer", AccountLast5: "12345", Amount: 50, RecordedBy: buyer.ID})
	fixtures.Payment(t, db, "refund", fixtures.PaymentRow{OrderID: o.Id, Status: "confirmed", Amount: -1, RecordedBy: fixtures.ID("creator-1")})
	got, err := h.GetMyGroupBuyOrder(ctx, connect.NewRequest(&v1.GetMyGroupBuyOrderRequest{GroupBuyId: gbID}))
	require.NoError(t, err)
	require.Len(t, got.Msg.Order.Payments, 2)
	// Same created_at, so the order between the two falls to their ids.
	pay, refund := got.Msg.Order.Payments[0], got.Msg.Order.Payments[1]
	if pay.Amount < 0 {
		pay, refund = refund, pay
	}
	assert.Equal(t, v1.PaymentMethod_PAYMENT_METHOD_TRANSFER, pay.Method)
	assert.Equal(t, "12345", pay.AccountLast5)
	assert.Equal(t, v1.PaymentRecordStatus_PAYMENT_RECORD_STATUS_PENDING, pay.Status)
	assert.False(t, pay.RecordedByManager)
	assert.Equal(t, int64(-1), refund.Amount)
	assert.True(t, refund.RecordedByManager)
	assert.NotNil(t, refund.ConfirmedAt)
	assert.Equal(t, int64(50), got.Msg.Order.Summary.PendingAmount)

	list, err := h.GetMyOrders(ctx, connect.NewRequest(&v1.GetMyOrdersRequest{}))
	require.NoError(t, err)
	require.Len(t, list.Msg.Orders, 1)
	assert.Equal(t, int32(1), list.Msg.PageInfo.Total)

	// Removing the last item cancels: the confirmed refund blocks it.
	_, err = save(0)
	require.True(t, errors.As(err, &cerr))
	assert.Equal(t, connect.CodeFailedPrecondition, cerr.Code())
	assert.Equal(t, domainerr.ReasonHasConfirmedPayment, errorDetail(t, cerr).Reason)
	require.NoError(t, db.Exec(`DELETE FROM payments WHERE order_id = ?`, o.Id).Error)
	resp, err = save(0)
	require.NoError(t, err)
	assert.True(t, resp.Cancelled)
	assert.Nil(t, resp.Order)
	got, err = h.GetMyGroupBuyOrder(ctx, connect.NewRequest(&v1.GetMyGroupBuyOrderRequest{GroupBuyId: gbID}))
	require.NoError(t, err)
	assert.Nil(t, got.Msg.Order)

	// IDs that are not uuids are NotFound before the service.
	for _, req := range []*v1.SaveMyOrderRequest{
		{GroupBuyId: "nope"},
		{GroupBuyId: gbID, Items: []*v1.DesiredQuantity{{SpecId: "nope", Quantity: 1}}},
	} {
		_, err = h.SaveMyOrder(ctx, connect.NewRequest(req))
		assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	}
	_, err = h.GetMyGroupBuyOrder(ctx, connect.NewRequest(&v1.GetMyGroupBuyOrderRequest{GroupBuyId: "nope"}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = h.GetMyOrders(t.Context(), connect.NewRequest(&v1.GetMyOrdersRequest{}))
	assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
}

func TestOrderHandler_UpdateMyPickup(t *testing.T) {
	db, h, orgCtx := newGBHandler(t)
	svc := service.NewGroupBuyService(postgres.NewGroupBuyRepository(db), clock.New(handlerT0).Now)
	created, err := svc.CreateGroupBuy(orgCtx, service.GroupBuySettingsInput{
		Title: "東京代購", SourceCurrency: "JPY", ExchangeRate: "0.25",
		Rounding:    &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodRound},
		PricingMode: groupbuy.PricingModePerItem, PickupTiming: groupbuy.PickupTimingAtArrival, PaymentTiming: groupbuy.PaymentTimingAtOrder,
		Payment: &service.PaymentSettingsInput{CashEnabled: true},
		PickupOptions: []service.PickupOptionInput{
			{Type: groupbuy.PickupTypeHome, Fee: 80, Note: "週末出貨"},
			{Type: groupbuy.PickupTypeStore, Fee: 60, InfoMode: groupbuy.PickupInfoModeExternalLink, ExternalURL: "https://store.example/fill"},
		},
	})
	require.NoError(t, err)
	gbID := created.GroupBuy.ID
	p, err := svc.AddProduct(orgCtx, gbID, service.ProductInput{Name: "餅乾", PriceOriginal: "100", Specs: []service.SpecInput{{Name: "原味"}}})
	require.NoError(t, err)
	_, err = svc.UpdateGroupBuyStatus(orgCtx, gbID, groupbuy.GroupBuyStatusActive, nil, false)
	require.NoError(t, err)

	buyer := fixtures.User(t, db, "buyer", user.RoleUser)
	ctx := fixtures.AuthContext(buyer)
	saved, err := h.SaveMyOrder(ctx, connect.NewRequest(&v1.SaveMyOrderRequest{
		GroupBuyId: gbID, Items: []*v1.DesiredQuantity{{SpecId: p.Specs[0].ID, Quantity: 1}},
		Contact: &v1.Contact{Platform: v1.ContactPlatform_CONTACT_PLATFORM_LINE, Handle: "@wang"},
	}))
	require.NoError(t, err)
	orderID := saved.Msg.Order.Id
	assert.False(t, saved.Msg.Order.NeedsPickupChoice)

	resp, err := h.UpdateMyPickup(ctx, connect.NewRequest(&v1.UpdateMyPickupRequest{
		OrderId: orderID,
		Pickup:  &v1.Pickup{Type: v1.PickupType_PICKUP_TYPE_HOME, Address: "台北市", RecipientName: "王", RecipientPhone: "0912"},
	}))
	require.NoError(t, err)
	o := resp.Msg.Order
	assert.Equal(t, v1.PickupType_PICKUP_TYPE_HOME, o.Pickup.Type)
	assert.Equal(t, "台北市", o.Pickup.Address)
	assert.Equal(t, int64(80), o.ShippingFee)
	assert.Equal(t, "週末出貨", o.PickupNote)
	assert.Equal(t, int64(25+80), o.Summary.Payable)

	resp, err = h.UpdateMyPickup(ctx, connect.NewRequest(&v1.UpdateMyPickupRequest{
		OrderId: orderID, Pickup: &v1.Pickup{Type: v1.PickupType_PICKUP_TYPE_STORE, StoreBrand: "7"}, ExternalDone: true,
	}))
	require.NoError(t, err)
	o = resp.Msg.Order
	assert.Equal(t, v1.PickupType_PICKUP_TYPE_STORE, o.Pickup.Type)
	assert.Empty(t, o.Pickup.StoreBrand)
	assert.Equal(t, "https://store.example/fill", o.PickupExternalUrl)
	assert.NotNil(t, o.PickupExternalDoneAt)
	assert.Empty(t, o.PickupNote)

	// Another user's order is NotFound; so is an ID that is not a uuid.
	other := fixtures.AuthContext(fixtures.User(t, db, "other", user.RoleUser))
	_, err = h.UpdateMyPickup(other, connect.NewRequest(&v1.UpdateMyPickupRequest{OrderId: orderID, ExternalDone: true}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = h.UpdateMyPickup(ctx, connect.NewRequest(&v1.UpdateMyPickupRequest{OrderId: "nope", ExternalDone: true}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = h.UpdateMyPickup(t.Context(), connect.NewRequest(&v1.UpdateMyPickupRequest{OrderId: orderID, ExternalDone: true}))
	assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
}

func TestOrderHandler_MyPaymentsAndCancel(t *testing.T) {
	db, h, orgCtx := newGBHandler(t)
	svc := service.NewGroupBuyService(postgres.NewGroupBuyRepository(db), clock.New(handlerT0).Now)
	created, err := svc.CreateGroupBuy(orgCtx, service.GroupBuySettingsInput{
		Title: "東京代購", SourceCurrency: "JPY", ExchangeRate: "0.25",
		Rounding:    &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodRound},
		PricingMode: groupbuy.PricingModePerItem, PickupTiming: groupbuy.PickupTimingAtArrival, PaymentTiming: groupbuy.PaymentTimingAtOrder,
		Payment:       &service.PaymentSettingsInput{CashEnabled: true, TransferEnabled: true, TransferInstructions: "郵局"},
		PickupOptions: []service.PickupOptionInput{{Type: groupbuy.PickupTypeSelf}},
	})
	require.NoError(t, err)
	gbID := created.GroupBuy.ID
	p, err := svc.AddProduct(orgCtx, gbID, service.ProductInput{Name: "餅乾", PriceOriginal: "100", Specs: []service.SpecInput{{Name: "原味"}}})
	require.NoError(t, err)
	_, err = svc.UpdateGroupBuyStatus(orgCtx, gbID, groupbuy.GroupBuyStatusActive, nil, false)
	require.NoError(t, err)

	buyer := fixtures.User(t, db, "buyer", user.RoleUser)
	ctx := fixtures.AuthContext(buyer)
	saved, err := h.SaveMyOrder(ctx, connect.NewRequest(&v1.SaveMyOrderRequest{
		GroupBuyId: gbID, Items: []*v1.DesiredQuantity{{SpecId: p.Specs[0].ID, Quantity: 1}},
		Contact: &v1.Contact{Platform: v1.ContactPlatform_CONTACT_PLATFORM_LINE, Handle: "@wang"},
	}))
	require.NoError(t, err)
	orderID := saved.Msg.Order.Id

	paidAt := timestamppb.New(handlerT0.Add(-time.Hour))
	added, err := h.AddMyPayment(ctx, connect.NewRequest(&v1.AddMyPaymentRequest{OrderId: orderID, Payment: &v1.PaymentInput{
		Method: v1.PaymentMethod_PAYMENT_METHOD_TRANSFER, AccountLast5: "54321", Amount: 25, PaidAt: paidAt,
	}}))
	require.NoError(t, err)
	require.Len(t, added.Msg.Order.Payments, 1)
	pay := added.Msg.Order.Payments[0]
	assert.Equal(t, v1.PaymentMethod_PAYMENT_METHOD_TRANSFER, pay.Method)
	assert.Equal(t, "54321", pay.AccountLast5)
	assert.Equal(t, int64(25), pay.Amount)
	assert.Equal(t, paidAt.AsTime(), pay.PaidAt.AsTime())
	assert.Equal(t, v1.PaymentRecordStatus_PAYMENT_RECORD_STATUS_PENDING, pay.Status)
	assert.Equal(t, int64(25), added.Msg.Order.Summary.PendingAmount)

	managed, err := h.ListManagerGroupBuys(orgCtx, connect.NewRequest(&v1.ListManagerGroupBuysRequest{}))
	require.NoError(t, err)
	require.Len(t, managed.Msg.GroupBuys, 1)
	assert.Equal(t, int32(1), managed.Msg.GroupBuys[0].PendingPaymentCount)

	updated, err := h.UpdateMyPayment(ctx, connect.NewRequest(&v1.UpdateMyPaymentRequest{PaymentId: pay.Id, Payment: &v1.PaymentInput{
		Method: v1.PaymentMethod_PAYMENT_METHOD_CASH, AccountLast5: "54321", Amount: 30, PaidAt: paidAt,
	}}))
	require.NoError(t, err)
	assert.Equal(t, v1.PaymentMethod_PAYMENT_METHOD_CASH, updated.Msg.Order.Payments[0].Method)
	assert.Empty(t, updated.Msg.Order.Payments[0].AccountLast5)
	assert.Equal(t, int64(30), updated.Msg.Order.Payments[0].Amount)

	// A missing paid_at is InvalidArgument.
	_, err = h.AddMyPayment(ctx, connect.NewRequest(&v1.AddMyPaymentRequest{OrderId: orderID, Payment: &v1.PaymentInput{
		Method: v1.PaymentMethod_PAYMENT_METHOD_CASH, Amount: 1,
	}}))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	deleted, err := h.DeleteMyPayment(ctx, connect.NewRequest(&v1.DeleteMyPaymentRequest{PaymentId: pay.Id}))
	require.NoError(t, err)
	assert.Empty(t, deleted.Msg.Order.Payments)

	_, err = h.CancelOrder(ctx, connect.NewRequest(&v1.CancelOrderRequest{OrderId: orderID}))
	require.NoError(t, err)
	got, err := h.GetMyGroupBuyOrder(ctx, connect.NewRequest(&v1.GetMyGroupBuyOrderRequest{GroupBuyId: gbID}))
	require.NoError(t, err)
	assert.Nil(t, got.Msg.Order)
	_, err = h.CancelOrder(ctx, connect.NewRequest(&v1.CancelOrderRequest{OrderId: orderID}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

	// IDs that are not uuids are NotFound before the service.
	_, err = h.CancelOrder(ctx, connect.NewRequest(&v1.CancelOrderRequest{OrderId: "nope"}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = h.AddMyPayment(ctx, connect.NewRequest(&v1.AddMyPaymentRequest{OrderId: "nope"}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = h.UpdateMyPayment(ctx, connect.NewRequest(&v1.UpdateMyPaymentRequest{PaymentId: "nope"}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = h.DeleteMyPayment(ctx, connect.NewRequest(&v1.DeleteMyPaymentRequest{PaymentId: "nope"}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
}

// An order carries its group buy's status and deadline (OR-19); no deadline
// stays unset rather than becoming the zero time.
func TestToProtoOrder_GroupBuyStatusAndDeadline(t *testing.T) {
	deadline := handlerT0.Add(48 * time.Hour)
	order := &groupbuy.Order{ID: "o1", GroupBuyID: "g1", CreatedAt: handlerT0}
	view := func(status groupbuy.GroupBuyStatus, d *time.Time) *service.OrderView {
		return &service.OrderView{
			Order:          order,
			GroupBuy:       &groupbuy.GroupBuy{ID: "g1", Title: "東京代購", Deadline: d},
			GroupBuyStatus: status,
		}
	}

	got := toProtoOrder("", view(groupbuy.GroupBuyStatusEnded, &deadline), forOrderOwner)
	assert.Equal(t, v1.LifecycleStatus_LIFECYCLE_STATUS_CLOSED, got.GroupBuyStatus)
	require.NotNil(t, got.GroupBuyDeadline)
	assert.True(t, deadline.Equal(got.GroupBuyDeadline.AsTime()))

	got = toProtoOrder("", view(groupbuy.GroupBuyStatusArchived, nil), forOrderOwner)
	assert.Equal(t, v1.LifecycleStatus_LIFECYCLE_STATUS_ARCHIVED, got.GroupBuyStatus)
	assert.Nil(t, got.GroupBuyDeadline, "no deadline stays unset")

	got = toProtoOrder("", view(groupbuy.GroupBuyStatusActive, nil), forOrderOwner)
	assert.Equal(t, v1.LifecycleStatus_LIFECYCLE_STATUS_OPEN, got.GroupBuyStatus)
}

// OR-22: an order carries the address of its group buy's cover, built the way
// the group-buy page builds it; no cover stays empty.
func TestRule_OR22_OrderCarriesGroupBuyCover(t *testing.T) {
	view := func(key string) *service.OrderView {
		return &service.OrderView{
			Order:    &groupbuy.Order{ID: "o1", GroupBuyID: "g1", CreatedAt: handlerT0},
			GroupBuy: &groupbuy.GroupBuy{ID: "g1", Title: "東京代購", CoverImageKey: key},
		}
	}
	const base = image.PublicBase("https://img.example.com")
	got := toProtoOrder(base, view("covers/g1.webp"), forOrderOwner)
	assert.Equal(t, base.URL("covers/g1.webp", ""), got.GroupBuyCoverImageUrl)
	assert.Equal(t, "https://img.example.com/covers/g1.webp", got.GroupBuyCoverImageUrl)

	assert.Empty(t, toProtoOrder(base, view(""), forOrderOwner).GroupBuyCoverImageUrl, "no cover stays empty")
}
