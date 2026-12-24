package handler

import (
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// The fee setting and every fee a response carries cross the API.
func TestRule_PX28_HandlerCarriesFee(t *testing.T) {
	db, h, org := newGBHandler(t)
	settings := settingsProto()
	settings.PickupTiming = v1.PickupTiming_PICKUP_TIMING_AT_ORDER
	settings.Proxy = &v1.ProxySettings{ProposalsOpen: true, FeeKind: v1.ProxyFeeKind_PROXY_FEE_KIND_PERCENT, FeePercent: "10"}
	gb := createGBProto(t, h, org, settings)
	assert.Equal(t, []any{v1.ProxyFeeKind_PROXY_FEE_KIND_PERCENT, int64(0), "10"},
		[]any{gb.Settings.Proxy.FeeKind, gb.Settings.Proxy.FeeAmount, gb.Settings.Proxy.FeePercent})
	setGBStatus(t, db, gb.Id, "open")
	alice := fixtures.AuthContext(fixtures.User(t, db, "alice", user.RoleUser))

	accept := func() *v1.Order {
		t.Helper()
		p, err := h.ProposeProduct(alice, connect.NewRequest(&v1.ProposeProductRequest{GroupBuyId: gb.Id, NoticeAgreed: true,
			Proposal: &v1.ProposalInput{Url: "https://shop.example/a", Name: "玩偶", PriceOriginal: "800", Quantity: 3},
			Contact:  &v1.Contact{Platform: v1.ContactPlatform_CONTACT_PLATFORM_LINE, Handle: "@alice"}}))
		require.NoError(t, err)
		res, err := h.AcceptProposal(org, connect.NewRequest(&v1.AcceptProposalRequest{ProposalId: p.Msg.Proposal.Id, ExpectedVersion: 1,
			Name: "玩偶", PriceOriginal: "800", Quantity: 3}))
		require.NoError(t, err)
		return res.Msg.Order
	}
	// 800 × 0.23 = 184, down to tens 180; 10% of it = 18, down to tens 10.
	order := accept()
	assert.Equal(t, int64(10), order.Items[0].GetUnitProxyFee())
	require.NotNil(t, order.Items[0].UnitProxyFee)
	assert.Equal(t, []int64{540, 30}, []int64{order.GoodsAmount, order.ProxyFee})
	assert.Equal(t, int64(570), order.Summary.Payable)

	_, err := h.SetGroupBuyVipRate(org, connect.NewRequest(&v1.SetGroupBuyVipRateRequest{GroupBuyId: gb.Id, VipExchangeRate: "0.2"}))
	require.NoError(t, err)
	spec := func() *v1.ProductSpec {
		t.Helper()
		res, err := h.GetGroupBuy(org, connect.NewRequest(&v1.GetGroupBuyRequest{Id: gb.Id}))
		require.NoError(t, err)
		require.Len(t, res.Msg.ProposedProducts, 1)
		return res.Msg.ProposedProducts[0].Specs[0]
	}()
	assert.Equal(t, int64(10), spec.ProxyFeeFinal)
	require.NotNil(t, spec.VipProxyFeeFinal)
	assert.Equal(t, int64(10), *spec.VipProxyFeeFinal)

	reprice, err := h.RepriceOrders(org, connect.NewRequest(&v1.RepriceOrdersRequest{GroupBuyId: gb.Id, DryRun: true}))
	require.NoError(t, err)
	assert.Equal(t, []int64{30, 30}, []int64{reprice.Msg.OldProxyFeeTotal, reprice.Msg.NewProxyFeeTotal})
	profit, err := h.GetProfitSummary(org, connect.NewRequest(&v1.GetProfitSummaryRequest{GroupBuyId: gb.Id}))
	require.NoError(t, err)
	assert.Equal(t, int64(30), profit.Msg.ProxyFeeRevenue)

	// Whole-order: nothing is stored on a line, so none is reported there.
	whole := settingsProto()
	whole.PickupTiming = v1.PickupTiming_PICKUP_TIMING_AT_ORDER
	whole.PricingMode = v1.PricingMode_PRICING_MODE_WHOLE_ORDER
	whole.Proxy = &v1.ProxySettings{ProposalsOpen: true, FeeKind: v1.ProxyFeeKind_PROXY_FEE_KIND_FIXED, FeeAmount: 25}
	gb = createGBProto(t, h, org, whole)
	assert.Equal(t, []any{v1.ProxyFeeKind_PROXY_FEE_KIND_FIXED, int64(25), ""},
		[]any{gb.Settings.Proxy.FeeKind, gb.Settings.Proxy.FeeAmount, gb.Settings.Proxy.FeePercent})
	setGBStatus(t, db, gb.Id, "open")
	order = accept()
	assert.Nil(t, order.Items[0].UnitProxyFee)
	assert.Equal(t, int64(75), order.ProxyFee)
}

// A fee kind that does not exist is refused and leaves the stored fee, and a
// group buy without a fee reads back as none, not as unspecified.
func TestRule_PX24_HandlerFeeKinds(t *testing.T) {
	_, h, ctx := newGBHandler(t)
	plain := createGBProto(t, h, ctx, settingsProto())
	require.NotNil(t, plain.Settings.Proxy)
	assert.Equal(t, v1.ProxyFeeKind_PROXY_FEE_KIND_NONE, plain.Settings.Proxy.FeeKind)

	s := settingsProto()
	s.Proxy = &v1.ProxySettings{FeeKind: v1.ProxyFeeKind_PROXY_FEE_KIND_FIXED, FeeAmount: 25}
	gb := createGBProto(t, h, ctx, s)
	s.Proxy = &v1.ProxySettings{FeeKind: v1.ProxyFeeKind(99)}
	_, err := h.UpdateGroupBuy(ctx, connect.NewRequest(&v1.UpdateGroupBuyRequest{Id: gb.Id, Settings: s}))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
	got, err := h.GetGroupBuy(ctx, connect.NewRequest(&v1.GetGroupBuyRequest{Id: gb.Id}))
	require.NoError(t, err)
	assert.Equal(t, []any{v1.ProxyFeeKind_PROXY_FEE_KIND_FIXED, int64(25)},
		[]any{got.Msg.GroupBuy.Settings.Proxy.FeeKind, got.Msg.GroupBuy.Settings.Proxy.FeeAmount})
}
