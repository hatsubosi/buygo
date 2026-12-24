package handler

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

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
