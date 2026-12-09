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

func TestGroupBuyHandler_RepriceAndProfit(t *testing.T) {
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
	p, err := svc.AddProduct(orgCtx, gbID, service.ProductInput{Name: "餅乾", PriceOriginal: "400"}) // 100 TWD
	require.NoError(t, err)
	_, err = svc.UpdateGroupBuyStatus(orgCtx, gbID, groupbuy.GroupBuyStatusActive, nil, false)
	require.NoError(t, err)
	member := fixtures.User(t, db, "王", user.RoleUser)
	adj, _, err := svc.AdjustOrder(orgCtx, service.AdjustOrderInput{GroupBuyID: gbID, UserID: member.ID,
		Items:   []service.DesiredQuantity{{SpecID: p.Specs[0].ID, Quantity: 2}},
		Contact: &service.ContactInput{Platform: "line", Handle: "@wang"}})
	require.NoError(t, err)
	require.NoError(t, db.Exec(`UPDATE product_specs SET price_final = 120 WHERE id = ?`, p.Specs[0].ID).Error)

	want := &v1.RepriceRow{OrderId: adj.Order.ID, User: &v1.UserRef{Id: member.ID, DisplayName: member.DisplayName, AvatarUrl: member.AvatarURL},
		OldPayable: 200, NewPayable: 240, PayableChange: 40, ConfirmedAmount: 0, NewDifference: 240, PendingAmount: 0}
	dry, err := h.RepriceOrders(orgCtx, connect.NewRequest(&v1.RepriceOrdersRequest{GroupBuyId: strings.ToUpper(gbID), DryRun: true}))
	require.NoError(t, err)
	assert.False(t, dry.Msg.Written)
	assert.Equal(t, int64(200), dry.Msg.OldGoodsTotal)
	assert.Equal(t, int64(240), dry.Msg.NewGoodsTotal)
	require.Len(t, dry.Msg.Rows, 1)
	assert.Equal(t, want.String(), dry.Msg.Rows[0].String())

	applied, err := h.RepriceOrders(orgCtx, connect.NewRequest(&v1.RepriceOrdersRequest{GroupBuyId: gbID}))
	require.NoError(t, err)
	assert.True(t, applied.Msg.Written)
	require.Len(t, applied.Msg.Rows, 1)
	assert.Equal(t, want.String(), applied.Msg.Rows[0].String())

	_, err = h.AddCost(orgCtx, connect.NewRequest(&v1.AddCostRequest{GroupBuyId: gbID, Cost: &v1.CostInput{
		Kind: v1.CostKind_COST_KIND_CUSTOMS, Name: "關稅", Amount: "1001.5", Currency: "JPY"}}))
	require.NoError(t, err)
	got, err := h.GetProfitSummary(orgCtx, connect.NewRequest(&v1.GetProfitSummaryRequest{GroupBuyId: strings.ToUpper(gbID)}))
	require.NoError(t, err)
	m := got.Msg
	// Revenue 2 x 120; cost 800 x 0.25 = 200 plus 1001.5 x 0.25 = 250.375 -> 250.
	assert.Equal(t, int64(240), m.GoodsRevenue)
	assert.Equal(t, int64(240), m.Revenue)
	assert.Equal(t, int64(200), m.GoodsCost)
	assert.Equal(t, int64(250), m.OtherCosts)
	assert.Equal(t, int64(450), m.Cost)
	assert.Equal(t, int64(-210), m.Profit)
	assert.Equal(t, "0.25", m.RateUsed)
	assert.True(t, m.UsedQuoteRate)
	require.Len(t, m.Costs, 1)
	assert.Equal(t, "關稅", m.Costs[0].Name)
	assert.Equal(t, int64(250), m.Costs[0].AmountTwd)

	_, err = h.RepriceOrders(orgCtx, connect.NewRequest(&v1.RepriceOrdersRequest{GroupBuyId: "not-a-uuid", DryRun: true}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = h.GetProfitSummary(orgCtx, connect.NewRequest(&v1.GetProfitSummaryRequest{GroupBuyId: "not-a-uuid"}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
}
