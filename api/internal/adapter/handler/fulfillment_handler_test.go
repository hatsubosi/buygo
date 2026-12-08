package handler

import (
	"errors"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

func TestFulfillmentHandler_SummaryPreviewAdvance(t *testing.T) {
	db, h, orgCtx := newGBHandler(t)
	clk := clock.New(handlerT0)
	svc := service.NewGroupBuyService(postgres.NewGroupBuyRepository(db), clk.Now)
	created, err := svc.CreateGroupBuy(orgCtx, service.GroupBuySettingsInput{
		Title: "東京代購", SourceCurrency: "JPY", ExchangeRate: "0.25",
		Rounding:    &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodRound},
		PricingMode: groupbuy.PricingModePerItem, PickupTiming: groupbuy.PickupTimingAtOrder, PaymentTiming: groupbuy.PaymentTimingAtOrder,
		Payment:       &service.PaymentSettingsInput{CashEnabled: true},
		PickupOptions: []service.PickupOptionInput{{Type: groupbuy.PickupTypeSelf}},
	})
	require.NoError(t, err)
	gbID := created.GroupBuy.ID
	five := 5
	p, err := svc.AddProduct(orgCtx, gbID, service.ProductInput{Name: "餅乾", PriceOriginal: "100",
		Specs: []service.SpecInput{{Name: "原味", MaxQuantity: &five}, {Name: "抹茶"}}})
	require.NoError(t, err)
	plain, matcha := p.Specs[0], p.Specs[1]
	_, err = svc.UpdateGroupBuyStatus(orgCtx, gbID, groupbuy.GroupBuyStatusActive, nil, false)
	require.NoError(t, err)

	var buyers []*user.User
	for _, name := range []string{"王", "林"} {
		clk.Advance(time.Minute)
		u := fixtures.User(t, db, name, user.RoleUser)
		buyers = append(buyers, u)
		_, _, err := svc.SaveMyOrder(fixtures.AuthContext(u), service.SaveMyOrderInput{
			GroupBuyID: gbID, Items: []service.DesiredQuantity{{SpecID: plain.ID, Quantity: 2}},
			Contact: service.ContactInput{Platform: "line", Handle: "@x"}, Pickup: &service.PickupInput{Type: groupbuy.PickupTypeSelf},
		})
		require.NoError(t, err)
	}

	sum, err := h.GetSpecSummary(orgCtx, connect.NewRequest(&v1.GetSpecSummaryRequest{GroupBuyId: gbID}))
	require.NoError(t, err)
	require.Len(t, sum.Msg.Rows, 2)
	r0 := sum.Msg.Rows[0]
	assert.Equal(t, plain.ID, r0.SpecId)
	assert.Equal(t, "原味", r0.SpecName)
	assert.Equal(t, "餅乾", r0.ProductName)
	require.NotNil(t, r0.MaxQuantity)
	assert.Equal(t, int32(5), *r0.MaxQuantity)
	assert.Equal(t, []*v1.StatusQuantity{{Status: v1.OrderItemStatus_ORDER_ITEM_STATUS_UNORDERED, Quantity: 4}}, r0.Quantities)
	assert.Equal(t, matcha.ID, sum.Msg.Rows[1].SpecId)
	assert.Empty(t, sum.Msg.Rows[1].Quantities)
	assert.Nil(t, sum.Msg.Rows[1].MaxQuantity)
	assert.Equal(t, int32(2), sum.Msg.BuyerCount)

	lines := []*v1.SpecQuantity{{SpecId: plain.ID, Quantity: 3}}
	preview, err := h.PreviewAdvance(orgCtx, connect.NewRequest(&v1.PreviewAdvanceRequest{GroupBuyId: gbID,
		FromStatus: v1.OrderItemStatus_ORDER_ITEM_STATUS_UNORDERED, ToStatus: v1.OrderItemStatus_ORDER_ITEM_STATUS_ARRIVED_DOMESTIC, Lines: lines}))
	require.NoError(t, err)
	require.Len(t, preview.Msg.Allocations, 2)
	first, second := preview.Msg.Allocations[0], preview.Msg.Allocations[1]
	assert.Equal(t, buyers[0].ID, first.User.Id)
	assert.Equal(t, buyers[0].DisplayName, first.User.DisplayName)
	assert.Equal(t, int32(2), first.Quantity)
	assert.Equal(t, int32(2), first.ItemQuantity)
	assert.False(t, first.Split)
	assert.Equal(t, handlerT0.Add(time.Minute), first.OrderedAt.AsTime())
	assert.Equal(t, plain.ID, first.SpecId)
	assert.Equal(t, int32(1), second.Quantity)
	assert.True(t, second.Split)
	assert.Equal(t, int32(1), second.LeftBehind)

	adv, err := h.AdvanceStatus(orgCtx, connect.NewRequest(&v1.AdvanceStatusRequest{GroupBuyId: gbID,
		FromStatus: v1.OrderItemStatus_ORDER_ITEM_STATUS_UNORDERED, ToStatus: v1.OrderItemStatus_ORDER_ITEM_STATUS_ARRIVED_DOMESTIC, Lines: lines}))
	require.NoError(t, err)
	assert.Equal(t, preview.Msg.Allocations, adv.Msg.Allocations)

	// Not enough left: ResourceExhausted with the spec and what is left.
	_, err = h.AdvanceStatus(orgCtx, connect.NewRequest(&v1.AdvanceStatusRequest{GroupBuyId: gbID,
		FromStatus: v1.OrderItemStatus_ORDER_ITEM_STATUS_UNORDERED, ToStatus: v1.OrderItemStatus_ORDER_ITEM_STATUS_ORDERED, Lines: lines}))
	var cerr *connect.Error
	require.True(t, errors.As(err, &cerr))
	assert.Equal(t, connect.CodeResourceExhausted, cerr.Code())
	d := errorDetail(t, cerr)
	assert.Equal(t, domainerr.ReasonQuantityExceeded, d.Reason)
	assert.Equal(t, plain.ID, d.SpecId)
	assert.Equal(t, int32(1), d.Remaining)

	// Unspecified or delivered targets are InvalidArgument.
	for _, to := range []v1.OrderItemStatus{v1.OrderItemStatus_ORDER_ITEM_STATUS_UNSPECIFIED, v1.OrderItemStatus_ORDER_ITEM_STATUS_DELIVERED} {
		_, err = h.AdvanceStatus(orgCtx, connect.NewRequest(&v1.AdvanceStatusRequest{GroupBuyId: gbID,
			FromStatus: v1.OrderItemStatus_ORDER_ITEM_STATUS_UNORDERED, ToStatus: to, Lines: lines}))
		assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), to.String())
	}

	// IDs that are not uuids are NotFound before the service.
	_, err = h.GetSpecSummary(orgCtx, connect.NewRequest(&v1.GetSpecSummaryRequest{GroupBuyId: "nope"}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	for _, req := range []*v1.PreviewAdvanceRequest{
		{GroupBuyId: "nope", Lines: lines},
		{GroupBuyId: gbID, Lines: []*v1.SpecQuantity{{SpecId: "nope", Quantity: 1}}},
	} {
		_, err = h.PreviewAdvance(orgCtx, connect.NewRequest(req))
		assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
		_, err = h.AdvanceStatus(orgCtx, connect.NewRequest(&v1.AdvanceStatusRequest{GroupBuyId: req.GroupBuyId, Lines: req.Lines}))
		assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	}

	// The same spec in two casings is one spec named twice.
	_, err = h.PreviewAdvance(orgCtx, connect.NewRequest(&v1.PreviewAdvanceRequest{GroupBuyId: gbID,
		FromStatus: v1.OrderItemStatus_ORDER_ITEM_STATUS_UNORDERED, ToStatus: v1.OrderItemStatus_ORDER_ITEM_STATUS_ORDERED,
		Lines: []*v1.SpecQuantity{{SpecId: plain.ID, Quantity: 1}, {SpecId: strings.ToUpper(plain.ID), Quantity: 1}}}))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	// Failing: by spec (latest first) and one item in part.
	failed, err := h.FailSpecItems(orgCtx, connect.NewRequest(&v1.FailSpecItemsRequest{GroupBuyId: gbID,
		FromStatus: v1.OrderItemStatus_ORDER_ITEM_STATUS_UNORDERED, Lines: []*v1.SpecQuantity{{SpecId: plain.ID, Quantity: 1}}}))
	require.NoError(t, err)
	require.Len(t, failed.Msg.Allocations, 1)
	assert.Equal(t, buyers[1].ID, failed.Msg.Allocations[0].User.Id, "the latest order first")
	var itemID string
	require.NoError(t, db.Raw(`SELECT oi.id FROM order_items oi JOIN orders o ON o.id = oi.order_id
		WHERE o.user_id = ? AND oi.status = 'arrived_domestic'`, buyers[0].ID).Scan(&itemID).Error)
	one := int32(1)
	fo, err := h.FailOrderItem(orgCtx, connect.NewRequest(&v1.FailOrderItemRequest{OrderItemId: itemID, Quantity: &one}))
	require.NoError(t, err)
	statuses := map[v1.OrderItemStatus]int32{}
	for _, it := range fo.Msg.Order.Items {
		statuses[it.Status] += it.Quantity
	}
	assert.Equal(t, map[v1.OrderItemStatus]int32{
		v1.OrderItemStatus_ORDER_ITEM_STATUS_ARRIVED_DOMESTIC: 1,
		v1.OrderItemStatus_ORDER_ITEM_STATUS_FAILED:           1,
	}, statuses)
	_, err = h.FailOrderItem(orgCtx, connect.NewRequest(&v1.FailOrderItemRequest{OrderItemId: "nope"}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = h.FailSpecItems(orgCtx, connect.NewRequest(&v1.FailSpecItemsRequest{GroupBuyId: gbID,
		FromStatus: v1.OrderItemStatus_ORDER_ITEM_STATUS_DELIVERED, Lines: []*v1.SpecQuantity{{SpecId: plain.ID, Quantity: 1}}}))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	// A buyer is no manager.
	_, err = h.GetSpecSummary(fixtures.AuthContext(buyers[0]), connect.NewRequest(&v1.GetSpecSummaryRequest{GroupBuyId: gbID}))
	assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
}
