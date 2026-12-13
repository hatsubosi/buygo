package handler

import (
	"strings"
	"testing"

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

func TestGroupBuyHandler_Costs(t *testing.T) {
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
	p, err := svc.AddProduct(orgCtx, gbID, service.ProductInput{Name: "餅乾", PriceOriginal: "400"})
	require.NoError(t, err)
	_, err = svc.UpdateGroupBuyStatus(orgCtx, gbID, groupbuy.GroupBuyStatusActive, nil, false)
	require.NoError(t, err)
	member := fixtures.User(t, db, "王", user.RoleUser)
	adj, _, err := svc.AdjustOrder(orgCtx, service.AdjustOrderInput{GroupBuyID: gbID, UserID: member.ID,
		Items:   []service.DesiredQuantity{{SpecID: p.Specs[0].ID, Quantity: 2}},
		Contact: &service.ContactInput{Platform: "line", Handle: "@wang"}})
	require.NoError(t, err)
	orderID := adj.Order.ID

	// AddCost with uppercase IDs; the amount comes back as entered.
	added, err := h.AddCost(orgCtx, connect.NewRequest(&v1.AddCostRequest{GroupBuyId: strings.ToUpper(gbID), Cost: &v1.CostInput{
		Kind: v1.CostKind_COST_KIND_CUSTOMS, Name: "關稅", Amount: "1001.5", Currency: "JPY", Shared: true,
		SplitMethod: v1.SplitMethod_SPLIT_METHOD_PER_HEAD,
	}}))
	require.NoError(t, err)
	c := added.Msg.Cost
	assert.Equal(t, v1.CostKind_COST_KIND_CUSTOMS, c.Kind)
	assert.Equal(t, "關稅", c.Name)
	assert.Equal(t, "1001.5", c.Amount)
	assert.Equal(t, "JPY", c.Currency)
	assert.True(t, c.Shared)
	assert.Equal(t, v1.SplitMethod_SPLIT_METHOD_PER_HEAD, c.SplitMethod)
	assert.Equal(t, int64(250), c.AmountTwd, "1001.5 x 0.25 = 250.375")
	assert.Nil(t, c.ShareConfirmedAt)
	assert.Empty(t, c.ConfirmedShares)
	assert.Zero(t, c.ConfirmedSharesTotal)

	// No kind is InvalidArgument; no split method means by amount.
	_, err = h.AddCost(orgCtx, connect.NewRequest(&v1.AddCostRequest{GroupBuyId: gbID, Cost: &v1.CostInput{Name: "x", Amount: "1", Currency: "TWD"}}))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	_, err = h.AddCost(orgCtx, connect.NewRequest(&v1.AddCostRequest{GroupBuyId: gbID}))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "no cost at all")
	_, err = h.AddCost(orgCtx, connect.NewRequest(&v1.AddCostRequest{GroupBuyId: gbID, Cost: &v1.CostInput{
		Kind: v1.CostKind_COST_KIND_OTHER, Name: "x", Amount: "1", Currency: "TWD", SplitMethod: v1.SplitMethod(99)}}))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "an unknown split method")

	upd, err := h.UpdateCost(orgCtx, connect.NewRequest(&v1.UpdateCostRequest{CostId: strings.ToUpper(c.Id), Cost: &v1.CostInput{
		Kind: v1.CostKind_COST_KIND_OVERSEAS_SHIPPING, Name: "日本運費", Amount: "300", Currency: "TWD", Shared: true,
	}}))
	require.NoError(t, err)
	assert.Equal(t, v1.CostKind_COST_KIND_OVERSEAS_SHIPPING, upd.Msg.Cost.Kind)
	assert.Equal(t, v1.SplitMethod_SPLIT_METHOD_BY_AMOUNT, upd.Msg.Cost.SplitMethod)
	assert.Equal(t, int64(300), upd.Msg.Cost.AmountTwd)

	prev, err := h.PreviewCostShare(orgCtx, connect.NewRequest(&v1.PreviewCostShareRequest{CostId: strings.ToUpper(c.Id)}))
	require.NoError(t, err)
	assert.Equal(t, int64(300), prev.Msg.AmountTwd)
	assert.Equal(t, int64(300), prev.Msg.SharesTotal)
	require.Len(t, prev.Msg.Shares, 1)
	assert.Equal(t, orderID, prev.Msg.Shares[0].OrderId)
	assert.Equal(t, member.ID, prev.Msg.Shares[0].User.Id)
	assert.Equal(t, member.DisplayName, prev.Msg.Shares[0].User.DisplayName)

	conf, err := h.ConfirmCostShare(orgCtx, connect.NewRequest(&v1.ConfirmCostShareRequest{CostId: strings.ToUpper(c.Id)}))
	require.NoError(t, err)
	assert.True(t, conf.Msg.Cost.ShareConfirmedAt.AsTime().Equal(handlerT0))
	require.Len(t, conf.Msg.Shares, 1)
	assert.Equal(t, int64(300), conf.Msg.Shares[0].Amount)
	assert.Equal(t, conf.Msg.Shares, conf.Msg.Cost.ConfirmedShares)
	assert.Equal(t, int64(300), conf.Msg.Cost.ConfirmedSharesTotal)

	list, err := h.ListCosts(orgCtx, connect.NewRequest(&v1.ListCostsRequest{GroupBuyId: strings.ToUpper(gbID)}))
	require.NoError(t, err)
	require.Len(t, list.Msg.Costs, 1)
	assert.Equal(t, int64(300), list.Msg.Costs[0].ConfirmedSharesTotal)
	require.Len(t, list.Msg.Costs[0].ConfirmedShares, 1)

	// Paged, each row still carries its own confirmed shares, and the total
	// counts every cost (PG-01).
	_, err = h.AddCost(orgCtx, connect.NewRequest(&v1.AddCostRequest{GroupBuyId: gbID, Cost: &v1.CostInput{
		Kind: v1.CostKind_COST_KIND_OTHER, Name: "別的", Amount: "50", Currency: "TWD",
	}}))
	require.NoError(t, err)
	seenConfirmed := 0
	for offset := int32(0); offset < 2; offset++ {
		page, err := h.ListCosts(orgCtx, connect.NewRequest(&v1.ListCostsRequest{GroupBuyId: gbID, Page: &v1.Page{Limit: 1, Offset: offset}}))
		require.NoError(t, err)
		require.Len(t, page.Msg.Costs, 1)
		assert.Equal(t, int32(2), page.Msg.PageInfo.Total)
		if got := page.Msg.Costs[0]; got.Id == c.Id {
			seenConfirmed++
			assert.Equal(t, int64(300), got.ConfirmedSharesTotal)
			assert.Len(t, got.ConfirmedShares, 1)
		} else {
			assert.Empty(t, got.ConfirmedShares)
		}
	}
	assert.Equal(t, 1, seenConfirmed)

	// The member's order shows the share and owes it.
	mine, err := h.GetMyGroupBuyOrder(fixtures.AuthContext(member), connect.NewRequest(&v1.GetMyGroupBuyOrderRequest{GroupBuyId: gbID}))
	require.NoError(t, err)
	require.Len(t, mine.Msg.Order.CostShares, 1)
	assert.Equal(t, &v1.OrderCostShare{CostId: c.Id, CostName: "日本運費", Amount: 300}, mine.Msg.Order.CostShares[0])
	assert.Equal(t, int64(200+300), mine.Msg.Order.Summary.Payable)
	_, err = h.CancelOrder(fixtures.AuthContext(member), connect.NewRequest(&v1.CancelOrderRequest{OrderId: orderID}))
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	var cerr *connect.Error
	require.ErrorAs(t, err, &cerr)
	assert.Equal(t, "HAS_CONFIRMED_SHARE", errorDetail(t, cerr).Reason)

	_, err = h.DeleteCost(orgCtx, connect.NewRequest(&v1.DeleteCostRequest{CostId: c.Id}))
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	un, err := h.UnconfirmCostShare(orgCtx, connect.NewRequest(&v1.UnconfirmCostShareRequest{CostId: strings.ToUpper(c.Id)}))
	require.NoError(t, err)
	assert.Nil(t, un.Msg.Cost.ShareConfirmedAt)
	_, err = h.DeleteCost(orgCtx, connect.NewRequest(&v1.DeleteCostRequest{CostId: strings.ToUpper(c.Id)}))
	require.NoError(t, err)

	// A member cannot read costs; IDs that are not uuids are NotFound.
	_, err = h.ListCosts(fixtures.AuthContext(member), connect.NewRequest(&v1.ListCostsRequest{GroupBuyId: gbID}))
	assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	for name, call := range map[string]func() error{
		"ListCosts": func() error {
			_, err := h.ListCosts(orgCtx, connect.NewRequest(&v1.ListCostsRequest{GroupBuyId: "x"}))
			return err
		},
		"AddCost": func() error {
			_, err := h.AddCost(orgCtx, connect.NewRequest(&v1.AddCostRequest{GroupBuyId: "x"}))
			return err
		},
		"UpdateCost": func() error {
			_, err := h.UpdateCost(orgCtx, connect.NewRequest(&v1.UpdateCostRequest{CostId: "x"}))
			return err
		},
		"DeleteCost": func() error {
			_, err := h.DeleteCost(orgCtx, connect.NewRequest(&v1.DeleteCostRequest{CostId: "x"}))
			return err
		},
		"PreviewCostShare": func() error {
			_, err := h.PreviewCostShare(orgCtx, connect.NewRequest(&v1.PreviewCostShareRequest{CostId: "x"}))
			return err
		},
		"ConfirmCostShare": func() error {
			_, err := h.ConfirmCostShare(orgCtx, connect.NewRequest(&v1.ConfirmCostShareRequest{CostId: "x"}))
			return err
		},
		"UnconfirmCostShare": func() error {
			_, err := h.UnconfirmCostShare(orgCtx, connect.NewRequest(&v1.UnconfirmCostShareRequest{CostId: "x"}))
			return err
		},
	} {
		assert.Equal(t, connect.CodeNotFound, connect.CodeOf(call()), name)
	}
}
