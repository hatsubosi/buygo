package handler

import (
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

func TestFulfillmentHandler_ManagerOrders(t *testing.T) {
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
	p, err := svc.AddProduct(orgCtx, gbID, service.ProductInput{Name: "餅乾", PriceOriginal: "100", Specs: []service.SpecInput{{Name: "原味"}}})
	require.NoError(t, err)
	plain := p.Specs[0]
	_, err = svc.UpdateGroupBuyStatus(orgCtx, gbID, groupbuy.GroupBuyStatusActive, nil, false)
	require.NoError(t, err)
	var orderIDs []string
	for _, name := range []string{"王", "林"} {
		clk.Advance(time.Minute)
		u := fixtures.User(t, db, name, user.RoleUser)
		v, _, err := svc.SaveMyOrder(fixtures.AuthContext(u), service.SaveMyOrderInput{
			GroupBuyID: gbID, Items: []service.DesiredQuantity{{SpecID: plain.ID, Quantity: 2}},
			Contact: service.ContactInput{Platform: "line", Handle: "@" + name}, Pickup: &service.PickupInput{Type: groupbuy.PickupTypeSelf},
		})
		require.NoError(t, err)
		orderIDs = append(orderIDs, v.Order.ID)
	}
	_, err = svc.AdvanceStatus(orgCtx, service.AdvanceInput{GroupBuyID: gbID, From: groupbuy.OrderItemStatusUnordered,
		To: groupbuy.OrderItemStatusArrivedDomestic, Lines: []service.SpecLine{{SpecID: plain.ID, Quantity: 2}}})
	require.NoError(t, err)

	// The list: filter, query, paging and the counts map.
	deliverable := v1.OrderFilter_ORDER_FILTER_DELIVERABLE
	list, err := h.ListGroupBuyOrders(orgCtx, connect.NewRequest(&v1.ListGroupBuyOrdersRequest{GroupBuyId: gbID, Filter: deliverable}))
	require.NoError(t, err)
	require.Len(t, list.Msg.Orders, 1)
	assert.Equal(t, orderIDs[0], list.Msg.Orders[0].Id)
	assert.Equal(t, "User 王", list.Msg.Orders[0].User.DisplayName)
	assert.Equal(t, "@王", list.Msg.Orders[0].Contact.Handle)
	assert.Equal(t, int32(1), list.Msg.PageInfo.Total)
	assert.Equal(t, map[int32]int32{0: 2, 1: 1, 2: 2, 3: 0, 4: 0, 5: 0, 6: 0}, list.Msg.FilterCounts)
	// PY-15: the totals cover both orders although the filter keeps one.
	totals := list.Msg.PaymentTotals
	assert.Equal(t, [8]int64{0, 0, 0, 2, 100, 0, 0, 100}, [8]int64{int64(totals.GetPendingCount()), totals.GetPendingAmount(),
		totals.GetConfirmedAmount(), int64(totals.GetUnpaidCount()), totals.GetUnpaidAmount(), int64(totals.GetOverpaidCount()),
		totals.GetOverpaidAmount(), totals.GetPayableTotal()})

	page, err := h.ListGroupBuyOrders(orgCtx, connect.NewRequest(&v1.ListGroupBuyOrdersRequest{GroupBuyId: gbID,
		Page: &v1.Page{Limit: 1, Offset: 1}, Query: "User 林"}))
	require.NoError(t, err)
	assert.Empty(t, page.Msg.Orders, "offset past the one match")
	assert.Equal(t, int32(1), page.Msg.PageInfo.Total)
	assert.Equal(t, int32(2), page.Msg.FilterCounts[0])

	// GetOrder.
	got, err := h.GetOrder(orgCtx, connect.NewRequest(&v1.GetOrderRequest{OrderId: orderIDs[1]}))
	require.NoError(t, err)
	assert.Equal(t, orderIDs[1], got.Msg.Order.Id)
	assert.Equal(t, int64(50), got.Msg.Order.GoodsAmount)

	// MarkOrderDelivered: by default the domestic items; the response is the order.
	done, err := h.MarkOrderDelivered(orgCtx, connect.NewRequest(&v1.MarkOrderDeliveredRequest{OrderId: orderIDs[0]}))
	require.NoError(t, err)
	require.Len(t, done.Msg.Order.Items, 1)
	assert.Equal(t, v1.OrderItemStatus_ORDER_ITEM_STATUS_DELIVERED, done.Msg.Order.Items[0].Status)
	_, err = h.MarkOrderDelivered(orgCtx, connect.NewRequest(&v1.MarkOrderDeliveredRequest{OrderId: orderIDs[0]}))
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))

	// The managed list counts what is left to hand over (nothing now).
	managed, err := h.ListManagerGroupBuys(orgCtx, connect.NewRequest(&v1.ListManagerGroupBuysRequest{}))
	require.NoError(t, err)
	assert.Zero(t, managed.Msg.GroupBuys[0].DeliverableOrderCount)

	// IDs that are not uuids are NotFound before the service.
	_, err = h.ListGroupBuyOrders(orgCtx, connect.NewRequest(&v1.ListGroupBuyOrdersRequest{GroupBuyId: "nope"}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = h.GetOrder(orgCtx, connect.NewRequest(&v1.GetOrderRequest{OrderId: "nope"}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = h.MarkOrderDelivered(orgCtx, connect.NewRequest(&v1.MarkOrderDeliveredRequest{OrderId: "nope"}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = h.MarkOrderDelivered(orgCtx, connect.NewRequest(&v1.MarkOrderDeliveredRequest{OrderId: orderIDs[1], OrderItemIds: []string{"nope"}}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
}
