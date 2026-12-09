package handler

import (
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

func TestGroupBuyHandler_ManagerOrderWrites(t *testing.T) {
	db, h, orgCtx := newGBHandler(t)
	svc := service.NewGroupBuyService(postgres.NewGroupBuyRepository(db), clock.New(handlerT0).Now)
	created, err := svc.CreateGroupBuy(orgCtx, service.GroupBuySettingsInput{
		Title: "東京代購", SourceCurrency: "JPY", ExchangeRate: "0.25",
		Rounding:    &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodRound},
		PricingMode: groupbuy.PricingModePerItem, PickupTiming: groupbuy.PickupTimingAtOrder, PaymentTiming: groupbuy.PaymentTimingAtOrder,
		Payment: &service.PaymentSettingsInput{CashEnabled: true},
		PickupOptions: []service.PickupOptionInput{{Type: groupbuy.PickupTypeSelf},
			{Type: groupbuy.PickupTypeStore, Fee: 60, InfoMode: groupbuy.PickupInfoModeExternalLink, ExternalURL: "https://store.example/all"}},
	})
	require.NoError(t, err)
	gbID := created.GroupBuy.ID
	p, err := svc.AddProduct(orgCtx, gbID, service.ProductInput{Name: "餅乾", PriceOriginal: "100", Specs: []service.SpecInput{{Name: "原味"}}})
	require.NoError(t, err)
	plain := p.Specs[0]
	_, err = svc.UpdateGroupBuyStatus(orgCtx, gbID, groupbuy.GroupBuyStatusActive, nil, false)
	require.NoError(t, err)
	member := fixtures.User(t, db, "王", user.RoleUser)
	memberCtx := fixtures.AuthContext(member)

	// AdjustOrder creates the member's order; uppercase IDs work.
	adj, err := h.AdjustOrder(orgCtx, connect.NewRequest(&v1.AdjustOrderRequest{
		GroupBuyId: strings.ToUpper(gbID), UserId: strings.ToUpper(member.ID),
		Items:   []*v1.DesiredQuantity{{SpecId: strings.ToUpper(plain.ID), Quantity: 2}},
		Contact: &v1.Contact{Platform: v1.ContactPlatform_CONTACT_PLATFORM_LINE, Handle: "@wang"},
	}))
	require.NoError(t, err)
	o := adj.Msg.Order
	assert.Equal(t, member.ID, o.User.Id)
	assert.Equal(t, "@wang", o.Contact.Handle)
	assert.Equal(t, int64(50), o.GoodsAmount)
	assert.Empty(t, adj.Msg.OverLimitSpecIds)
	assert.Nil(t, o.Pickup, "no pickup asked for")

	// SetOrderPickup: store via the store's system, then an individual link.
	pick, err := h.SetOrderPickup(orgCtx, connect.NewRequest(&v1.SetOrderPickupRequest{OrderId: o.Id,
		Pickup: &v1.Pickup{Type: v1.PickupType_PICKUP_TYPE_STORE, StoreName: "dropped"}}))
	require.NoError(t, err)
	assert.Equal(t, v1.PickupType_PICKUP_TYPE_STORE, pick.Msg.Order.Pickup.Type)
	assert.Empty(t, pick.Msg.Order.Pickup.StoreName)
	assert.Equal(t, "https://store.example/all", pick.Msg.Order.PickupExternalUrl)
	link := "https://store.example/wang"
	pick, err = h.SetOrderPickup(orgCtx, connect.NewRequest(&v1.SetOrderPickupRequest{OrderId: o.Id, PickupExternalUrl: &link}))
	require.NoError(t, err)
	assert.Equal(t, link, pick.Msg.Order.PickupExternalUrl)
	assert.Equal(t, int64(50+60), pick.Msg.Order.Summary.Payable)

	// Adjustments: add, update, delete; each response is the order.
	added, err := h.AddOrderAdjustment(orgCtx, connect.NewRequest(&v1.AddOrderAdjustmentRequest{OrderId: o.Id, Label: "折扣", Amount: -10}))
	require.NoError(t, err)
	require.Len(t, added.Msg.Order.Adjustments, 1)
	a := added.Msg.Order.Adjustments[0]
	assert.Equal(t, "折扣", a.Label)
	assert.Equal(t, int64(-10), a.Amount)
	assert.True(t, a.CreatedAt.AsTime().Equal(handlerT0))
	assert.Equal(t, int64(100), added.Msg.Order.Summary.Payable)
	upd, err := h.UpdateOrderAdjustment(orgCtx, connect.NewRequest(&v1.UpdateOrderAdjustmentRequest{AdjustmentId: strings.ToUpper(a.Id), Label: "運費補差", Amount: 15}))
	require.NoError(t, err)
	assert.Equal(t, int64(125), upd.Msg.Order.Summary.Payable)
	_, err = h.AddOrderAdjustment(orgCtx, connect.NewRequest(&v1.AddOrderAdjustmentRequest{OrderId: o.Id, Label: "x", Amount: 0}))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	del, err := h.DeleteOrderAdjustment(orgCtx, connect.NewRequest(&v1.DeleteOrderAdjustmentRequest{AdjustmentId: a.Id}))
	require.NoError(t, err)
	assert.Empty(t, del.Msg.Order.Adjustments)

	// Payments: the member reports one; the manager confirms, rejects, records a refund.
	paidAt := timestamppb.New(handlerT0.Add(-time.Hour))
	mine, err := h.AddMyPayment(memberCtx, connect.NewRequest(&v1.AddMyPaymentRequest{OrderId: o.Id,
		Payment: &v1.PaymentInput{Method: v1.PaymentMethod_PAYMENT_METHOD_CASH, Amount: 120, PaidAt: paidAt}}))
	require.NoError(t, err)
	payID := mine.Msg.Order.Payments[0].Id
	_, err = h.ConfirmPayment(orgCtx, connect.NewRequest(&v1.ConfirmPaymentRequest{PaymentId: payID, ExpectedAmount: 99}))
	assert.Equal(t, connect.CodeAborted, connect.CodeOf(err), "the amount seen is not the amount stored")
	conf, err := h.ConfirmPayment(orgCtx, connect.NewRequest(&v1.ConfirmPaymentRequest{PaymentId: strings.ToUpper(payID), ExpectedAmount: 120}))
	require.NoError(t, err)
	assert.Equal(t, v1.PaymentRecordStatus_PAYMENT_RECORD_STATUS_CONFIRMED, conf.Msg.Order.Payments[0].Status)
	assert.NotNil(t, conf.Msg.Order.Payments[0].ConfirmedAt)
	assert.Equal(t, v1.PaymentStatus_PAYMENT_STATUS_OVERPAID, conf.Msg.Order.Summary.Status)
	refund, err := h.AddOrderPayment(orgCtx, connect.NewRequest(&v1.AddOrderPaymentRequest{OrderId: o.Id,
		Payment: &v1.PaymentInput{Method: v1.PaymentMethod_PAYMENT_METHOD_CASH, Amount: -10, PaidAt: paidAt}}))
	require.NoError(t, err)
	require.Len(t, refund.Msg.Order.Payments, 2)
	for _, p := range refund.Msg.Order.Payments {
		assert.Equal(t, p.Id != payID, p.RecordedByManager, "only the refund is the manager's")
	}
	assert.Equal(t, v1.PaymentStatus_PAYMENT_STATUS_PAID, refund.Msg.Order.Summary.Status)
	rej, err := h.RejectPayment(orgCtx, connect.NewRequest(&v1.RejectPaymentRequest{PaymentId: payID, Reason: "沒收到"}))
	require.NoError(t, err)
	for _, p := range rej.Msg.Order.Payments {
		if p.Id == payID {
			assert.Equal(t, v1.PaymentRecordStatus_PAYMENT_RECORD_STATUS_REJECTED, p.Status)
			assert.Equal(t, "沒收到", p.RejectReason)
			assert.Nil(t, p.ConfirmedAt)
		}
	}

	// A member is no manager; IDs that are not uuids are NotFound.
	_, err = h.AddOrderAdjustment(memberCtx, connect.NewRequest(&v1.AddOrderAdjustmentRequest{OrderId: o.Id, Label: "x", Amount: 1}))
	assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	for name, call := range map[string]func() error{
		"AdjustOrder": func() error {
			_, err := h.AdjustOrder(orgCtx, connect.NewRequest(&v1.AdjustOrderRequest{GroupBuyId: gbID, UserId: "nope"}))
			return err
		},
		"AdjustOrder spec": func() error {
			_, err := h.AdjustOrder(orgCtx, connect.NewRequest(&v1.AdjustOrderRequest{GroupBuyId: gbID, UserId: member.ID,
				Items: []*v1.DesiredQuantity{{SpecId: "nope", Quantity: 1}}}))
			return err
		},
		"SetOrderPickup": func() error {
			_, err := h.SetOrderPickup(orgCtx, connect.NewRequest(&v1.SetOrderPickupRequest{OrderId: "nope"}))
			return err
		},
		"AddOrderAdjustment": func() error {
			_, err := h.AddOrderAdjustment(orgCtx, connect.NewRequest(&v1.AddOrderAdjustmentRequest{OrderId: "nope"}))
			return err
		},
		"UpdateOrderAdjustment": func() error {
			_, err := h.UpdateOrderAdjustment(orgCtx, connect.NewRequest(&v1.UpdateOrderAdjustmentRequest{AdjustmentId: "nope"}))
			return err
		},
		"DeleteOrderAdjustment": func() error {
			_, err := h.DeleteOrderAdjustment(orgCtx, connect.NewRequest(&v1.DeleteOrderAdjustmentRequest{AdjustmentId: "nope"}))
			return err
		},
		"AddOrderPayment": func() error {
			_, err := h.AddOrderPayment(orgCtx, connect.NewRequest(&v1.AddOrderPaymentRequest{OrderId: "nope"}))
			return err
		},
		"ConfirmPayment": func() error {
			_, err := h.ConfirmPayment(orgCtx, connect.NewRequest(&v1.ConfirmPaymentRequest{PaymentId: "nope"}))
			return err
		},
		"RejectPayment": func() error {
			_, err := h.RejectPayment(orgCtx, connect.NewRequest(&v1.RejectPaymentRequest{PaymentId: "nope"}))
			return err
		},
	} {
		assert.Equal(t, connect.CodeNotFound, connect.CodeOf(call()), name)
	}
}
