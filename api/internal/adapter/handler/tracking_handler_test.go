package handler

import (
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

func TestGroupBuyHandler_TrackingNumbers(t *testing.T) {
	db, h, orgCtx := newGBHandler(t)
	svc := service.NewGroupBuyService(postgres.NewGroupBuyRepository(db), clock.New(handlerT0).Now)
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
	_, err = svc.UpdateGroupBuyStatus(orgCtx, gbID, groupbuy.GroupBuyStatusActive, nil, false)
	require.NoError(t, err)
	member := fixtures.User(t, db, "王", user.RoleUser)
	memberCtx := fixtures.AuthContext(member)
	adj, err := h.AdjustOrder(orgCtx, connect.NewRequest(&v1.AdjustOrderRequest{
		GroupBuyId: gbID, UserId: member.ID,
		Items:   []*v1.DesiredQuantity{{SpecId: p.Specs[0].ID, Quantity: 1}},
		Contact: &v1.Contact{Platform: v1.ContactPlatform_CONTACT_PLATFORM_LINE, Handle: "@wang"},
	}))
	require.NoError(t, err)
	orderID := adj.Msg.Order.Id

	// Both targets; uppercase IDs work; each response is the owner's list.
	os1, err := h.AddTrackingNumber(orgCtx, connect.NewRequest(&v1.AddTrackingNumberRequest{
		Target: &v1.AddTrackingNumberRequest_GroupBuyId{GroupBuyId: strings.ToUpper(gbID)}, Number: " OVERSEAS-7 ", Note: "空運"}))
	require.NoError(t, err)
	require.Len(t, os1.Msg.TrackingNumbers, 1)
	assert.Equal(t, "OVERSEAS-7", os1.Msg.TrackingNumbers[0].Number)
	assert.Equal(t, "空運", os1.Msg.TrackingNumbers[0].Note)
	assert.True(t, os1.Msg.TrackingNumbers[0].CreatedAt.AsTime().Equal(handlerT0))
	dom, err := h.AddTrackingNumber(orgCtx, connect.NewRequest(&v1.AddTrackingNumberRequest{
		Target: &v1.AddTrackingNumberRequest_OrderId{OrderId: strings.ToUpper(orderID)}, Number: "DOMESTIC-9"}))
	require.NoError(t, err)
	require.Len(t, dom.Msg.TrackingNumbers, 1, "the order's list, not the group buy's")
	assert.Equal(t, "DOMESTIC-9", dom.Msg.TrackingNumbers[0].Number)

	// Every Order response carries the domestic numbers (OR-22).
	got, err := h.GetOrder(orgCtx, connect.NewRequest(&v1.GetOrderRequest{OrderId: orderID}))
	require.NoError(t, err)
	require.Len(t, got.Msg.Order.TrackingNumbers, 1)
	assert.Equal(t, "DOMESTIC-9", got.Msg.Order.TrackingNumbers[0].Number)

	upd, err := h.UpdateTrackingNumber(orgCtx, connect.NewRequest(&v1.UpdateTrackingNumberRequest{
		TrackingNumberId: strings.ToUpper(dom.Msg.TrackingNumbers[0].Id), Number: "DOMESTIC-10", Note: "黑貓"}))
	require.NoError(t, err)
	assert.Equal(t, "DOMESTIC-10", upd.Msg.TrackingNumbers[0].Number)

	// The overseas number is in GetSpecSummary for the manager only.
	sum, err := h.GetSpecSummary(orgCtx, connect.NewRequest(&v1.GetSpecSummaryRequest{GroupBuyId: gbID}))
	require.NoError(t, err)
	require.Len(t, sum.Msg.OverseasTrackingNumbers, 1)
	assert.Equal(t, "OVERSEAS-7", sum.Msg.OverseasTrackingNumbers[0].Number)
	_, err = h.GetSpecSummary(memberCtx, connect.NewRequest(&v1.GetSpecSummaryRequest{GroupBuyId: gbID}))
	assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	// What a member gets: their own domestic number, never the overseas one.
	mine, err := h.GetMyGroupBuyOrder(memberCtx, connect.NewRequest(&v1.GetMyGroupBuyOrderRequest{GroupBuyId: gbID}))
	require.NoError(t, err)
	assert.Equal(t, "DOMESTIC-10", mine.Msg.Order.TrackingNumbers[0].Number)
	gbResp, err := h.GetGroupBuy(memberCtx, connect.NewRequest(&v1.GetGroupBuyRequest{Id: gbID}))
	require.NoError(t, err)
	mineList, err := h.GetMyOrders(memberCtx, connect.NewRequest(&v1.GetMyOrdersRequest{}))
	require.NoError(t, err)
	for what, text := range map[string]string{
		"GetMyGroupBuyOrder": protojson.Format(mine.Msg),
		"GetMyOrders":        protojson.Format(mineList.Msg),
		"GetGroupBuy":        protojson.Format(gbResp.Msg),
	} {
		assert.NotContains(t, text, "OVERSEAS-7", what)
	}
	anon, err := h.GetGroupBuy(t.Context(), connect.NewRequest(&v1.GetGroupBuyRequest{Id: gbID}))
	require.NoError(t, err)
	assert.NotContains(t, protojson.Format(anon.Msg), "OVERSEAS-7")

	// A member is no manager.
	_, err = h.AddTrackingNumber(memberCtx, connect.NewRequest(&v1.AddTrackingNumberRequest{
		Target: &v1.AddTrackingNumberRequest_OrderId{OrderId: orderID}, Number: "x"}))
	assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))

	// No target, ids that are not uuids, invalid text, then deletion.
	_, err = h.AddTrackingNumber(orgCtx, connect.NewRequest(&v1.AddTrackingNumberRequest{Number: "x"}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err), "neither target")
	_, err = h.AddTrackingNumber(orgCtx, connect.NewRequest(&v1.AddTrackingNumberRequest{
		Target: &v1.AddTrackingNumberRequest_OrderId{OrderId: "nope"}, Number: "x"}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = h.AddTrackingNumber(orgCtx, connect.NewRequest(&v1.AddTrackingNumberRequest{
		Target: &v1.AddTrackingNumberRequest_GroupBuyId{GroupBuyId: "nope"}, Number: "x"}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = h.UpdateTrackingNumber(orgCtx, connect.NewRequest(&v1.UpdateTrackingNumberRequest{TrackingNumberId: "nope"}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = h.DeleteTrackingNumber(orgCtx, connect.NewRequest(&v1.DeleteTrackingNumberRequest{TrackingNumberId: "nope"}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = h.AddTrackingNumber(orgCtx, connect.NewRequest(&v1.AddTrackingNumberRequest{
		Target: &v1.AddTrackingNumberRequest_GroupBuyId{GroupBuyId: gbID}, Number: "  "}))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	for i := range 19 {
		_, err = h.AddTrackingNumber(orgCtx, connect.NewRequest(&v1.AddTrackingNumberRequest{
			Target: &v1.AddTrackingNumberRequest_GroupBuyId{GroupBuyId: gbID}, Number: strings.Repeat("a", i+1)}))
		require.NoError(t, err)
	}
	_, err = h.AddTrackingNumber(orgCtx, connect.NewRequest(&v1.AddTrackingNumberRequest{
		Target: &v1.AddTrackingNumberRequest_GroupBuyId{GroupBuyId: gbID}, Number: "21st"}))
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err), "the 21st overseas number")

	del, err := h.DeleteTrackingNumber(orgCtx, connect.NewRequest(&v1.DeleteTrackingNumberRequest{TrackingNumberId: dom.Msg.TrackingNumbers[0].Id}))
	require.NoError(t, err)
	assert.Empty(t, del.Msg.TrackingNumbers)
}

// OR-22: the one converter puts the order's domestic numbers on the Order.
func TestRule_OR22_OrderCarriesTrackingNumbers(t *testing.T) {
	order := &groupbuy.Order{ID: "o1", GroupBuyID: "g1", CreatedAt: handlerT0, TrackingNumbers: []*groupbuy.TrackingNumber{
		{ID: "t1", Number: "A-1", Note: "黑貓", CreatedAt: handlerT0}, {ID: "t2", Number: "A-2", CreatedAt: handlerT0},
	}}
	got := toProtoOrder("", &service.OrderView{Order: order, GroupBuy: &groupbuy.GroupBuy{ID: "g1"}}, forOrderOwner)
	require.Len(t, got.TrackingNumbers, 2)
	assert.Equal(t, "t1", got.TrackingNumbers[0].Id)
	assert.Equal(t, "A-1", got.TrackingNumbers[0].Number)
	assert.Equal(t, "黑貓", got.TrackingNumbers[0].Note)
	assert.True(t, got.TrackingNumbers[0].CreatedAt.AsTime().Equal(handlerT0))
	assert.Equal(t, "A-2", got.TrackingNumbers[1].Number)

	order.TrackingNumbers = nil
	assert.Empty(t, toProtoOrder("", &service.OrderView{Order: order, GroupBuy: &groupbuy.GroupBuy{ID: "g1"}}, forOrderOwner).TrackingNumbers)
}
