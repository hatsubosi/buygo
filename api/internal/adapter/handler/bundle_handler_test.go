package handler

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// A bundle product's settings, counts and price cross the API, and the VIP
// total goes only where the VIP prices go (BD-07, VP-08).
func TestRule_BD07_HandlerCarriesBundle(t *testing.T) {
	db, h, creator := newGBHandler(t)
	gbID := createGBProto(t, h, creator, settingsProto()).Id
	input := func() *v1.ProductInput {
		return &v1.ProductInput{Name: "盒玩", PriceOriginal: "2500",
			Bundle: &v1.BundleInput{Opening: v1.BundleOpening_BUNDLE_OPENING_MEMBERS, MaxBundles: 4},
			Specs: []*v1.SpecInput{
				{Name: "A", PriceOriginal: "1000", BundleQuantity: proto.Int32(2)},
				{Name: "B", PriceOriginal: "500", BundleQuantity: proto.Int32(1)},
			}}
	}
	added, err := h.AddProduct(creator, connect.NewRequest(&v1.AddProductRequest{GroupBuyId: gbID, Product: input()}))
	require.NoError(t, err)
	p := added.Msg.Product
	// At 0.23 down to tens: 1000 is 230, 500 is 110.
	require.NotNil(t, p.Bundle)
	assert.Equal(t, []any{v1.BundleOpening_BUNDLE_OPENING_MEMBERS, int32(4), int64(570)},
		[]any{p.Bundle.Opening, p.Bundle.MaxBundles, p.Bundle.PriceTotal})
	assert.Nil(t, p.Bundle.VipPriceTotal)
	assert.Equal(t, []int32{2, 1}, []int32{p.Specs[0].GetBundleQuantity(), p.Specs[1].GetBundleQuantity()})

	update := input()
	update.Bundle = &v1.BundleInput{Opening: v1.BundleOpening_BUNDLE_OPENING_MANAGERS, MaxBundles: 7}
	update.Specs[0].Id, update.Specs[1].Id = p.Specs[0].Id, p.Specs[1].Id
	updated, err := h.UpdateProduct(creator, connect.NewRequest(&v1.UpdateProductRequest{ProductId: p.Id, Product: update}))
	require.NoError(t, err)
	assert.Equal(t, []any{v1.BundleOpening_BUNDLE_OPENING_MANAGERS, int32(7)},
		[]any{updated.Msg.Product.Bundle.Opening, updated.Msg.Product.Bundle.MaxBundles})
	update.Bundle = &v1.BundleInput{MaxBundles: 7}
	_, err = h.UpdateProduct(creator, connect.NewRequest(&v1.UpdateProductRequest{ProductId: p.Id, Product: update}))
	require.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "no opening")

	ordinary, err := h.AddProduct(creator, connect.NewRequest(&v1.AddProductRequest{GroupBuyId: gbID,
		Product: &v1.ProductInput{Name: "抹茶", PriceOriginal: "300"}}))
	require.NoError(t, err)
	assert.Nil(t, ordinary.Msg.Product.Bundle)
	assert.Nil(t, ordinary.Msg.Product.Specs[0].BundleQuantity)

	summary, err := h.GetSpecSummary(creator, connect.NewRequest(&v1.GetSpecSummaryRequest{GroupBuyId: gbID}))
	require.NoError(t, err)
	pieces := map[string]bool{}
	for _, r := range summary.Msg.Rows {
		pieces[r.SpecName] = r.Bundle
	}
	assert.Equal(t, map[string]bool{"A": true, "B": true, "": false}, pieces, "the summary marks the pieces (BD-37)")

	setGBStatus(t, db, gbID, "open")
	vipUser := fixtures.User(t, db, "vip", user.RoleUser)
	vip := fixtures.AuthContext(vipUser)
	member := fixtures.AuthContext(fixtures.User(t, db, "member", user.RoleUser))
	get := func(ctx context.Context) *v1.GetGroupBuyResponse {
		t.Helper()
		res, err := h.GetGroupBuy(ctx, connect.NewRequest(&v1.GetGroupBuyRequest{Id: gbID}))
		require.NoError(t, err)
		return res.Msg
	}
	before := map[string]*v1.GetGroupBuyResponse{"guest": get(context.Background()), "member": get(member)}

	_, err = h.SetGroupBuyVipRate(creator, connect.NewRequest(&v1.SetGroupBuyVipRateRequest{GroupBuyId: gbID, VipExchangeRate: "0.2"}))
	require.NoError(t, err)
	_, err = h.AddGroupBuyVip(creator, connect.NewRequest(&v1.AddGroupBuyVipRequest{GroupBuyId: gbID, UserId: vipUser.ID}))
	require.NoError(t, err)

	for name, ctx := range map[string]context.Context{"guest": context.Background(), "member": member} {
		assert.True(t, proto.Equal(before[name], get(ctx)), "%s must not see a change", name)
	}
	// 2 × 200 + 100.
	for name, ctx := range map[string]context.Context{"creator": creator, "vip": vip} {
		b := get(ctx).Products[0].Bundle
		require.NotNil(t, b.VipPriceTotal, name)
		assert.Equal(t, []int64{570, 500}, []int64{b.PriceTotal, *b.VipPriceTotal}, name)
	}
}

func TestRule_BD08_HandlerCarriesPastBundles(t *testing.T) {
	db, h, creator := newGBHandler(t)
	gbID := createGBProto(t, h, creator, settingsProto()).Id
	added, err := h.AddProduct(creator, connect.NewRequest(&v1.AddProductRequest{GroupBuyId: gbID,
		Product: &v1.ProductInput{Name: "盒玩", PriceOriginal: "1000",
			Bundle: &v1.BundleInput{Opening: v1.BundleOpening_BUNDLE_OPENING_MEMBERS, MaxBundles: 4},
			Specs:  []*v1.SpecInput{{Name: "A", PriceOriginal: "500", BundleQuantity: proto.Int32(2)}}}}))
	require.NoError(t, err)
	list := func(ctx context.Context, exclude string) (*v1.ListPastBundlesResponse, error) {
		res, err := h.ListPastBundles(ctx, connect.NewRequest(&v1.ListPastBundlesRequest{ExcludeGroupBuyId: exclude}))
		if err != nil {
			return nil, err
		}
		return res.Msg, nil
	}
	got, err := list(creator, "")
	require.NoError(t, err)
	want := &v1.ListPastBundlesResponse{PageInfo: &v1.PageInfo{Total: 1}, Bundles: []*v1.PastBundle{{
		ProductId: added.Msg.Product.Id, GroupBuyTitle: "東京代購", Name: "盒玩", SourceCurrency: "JPY", PriceOriginal: "1000",
		Pieces:    []*v1.PastPiece{{Name: "A", BundleQuantity: 2, PriceOriginal: "500"}},
		CreatedAt: timestamppb.New(handlerT0),
	}}}
	assert.True(t, proto.Equal(want, got), "got %v", got)

	got, err = list(creator, gbID)
	require.NoError(t, err)
	assert.Empty(t, got.Bundles)
	stranger := fixtures.AuthContext(fixtures.User(t, db, "stranger", user.RoleOrganizer))
	got, err = list(stranger, "")
	require.NoError(t, err)
	assert.Empty(t, got.Bundles)

	_, err = list(creator, "not-an-id")
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))
	_, err = list(context.Background(), "")
	assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
}
