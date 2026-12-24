package handler

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"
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

// Opening and claiming cross the API: the request's bundle IDs, the lines'
// bundle and the owner's amounts.
func TestRule_BD09_HandlerOpensAndClaims(t *testing.T) {
	db, h, creator := newGBHandler(t)
	gbID := createGBProto(t, h, creator, settingsProto()).Id
	added, err := h.AddProduct(creator, connect.NewRequest(&v1.AddProductRequest{GroupBuyId: gbID,
		Product: &v1.ProductInput{Name: "盒玩", PriceOriginal: "2500",
			Bundle: &v1.BundleInput{Opening: v1.BundleOpening_BUNDLE_OPENING_MEMBERS, MaxBundles: 4},
			Specs: []*v1.SpecInput{
				{Name: "A", PriceOriginal: "1000", BundleQuantity: proto.Int32(2)},
				{Name: "B", PriceOriginal: "500", BundleQuantity: proto.Int32(1)},
			}}}))
	require.NoError(t, err)
	p := added.Msg.Product
	a, b := p.Specs[0].Id, p.Specs[1].Id
	setGBStatus(t, db, gbID, "open")
	owner := fixtures.AuthContext(fixtures.User(t, db, "owner", user.RoleUser))
	friendUser := fixtures.User(t, db, "friend", user.RoleUser)
	friend := fixtures.AuthContext(friendUser)
	bundle := uuid.NewString()
	contact := &v1.Contact{Platform: v1.ContactPlatform_CONTACT_PLATFORM_LINE, Handle: "@o"}
	res, err := h.SaveMyOrder(owner, connect.NewRequest(&v1.SaveMyOrderRequest{GroupBuyId: gbID, Contact: contact, NoticeAgreed: true,
		OpenBundles: []*v1.NewBundle{{Id: strings.ToUpper(bundle), ProductId: p.Id,
			Pieces: []*v1.DesiredQuantity{{SpecId: a, Quantity: 1}}}}}))
	require.NoError(t, err)
	o := res.Msg.Order
	require.Len(t, o.Items, 1)
	assert.Equal(t, []any{bundle, int32(1), false}, []any{o.Items[0].BundleId, o.Items[0].BundleNumber, o.Items[0].BundleFallback})
	// At 0.23 down to tens: A is 230, B 110. One A and the B would fall.
	want := &v1.OwnedBundle{BundleId: bundle, ProductId: p.Id, ProductName: "盒玩", Number: 1, SelfOpened: true,
		Unclaimed: 2, FallAmount: 340, CanCancel: true, ClaimedAmount: 230, OwnerTotal: 570}
	require.Len(t, o.Bundles, 1)
	assert.True(t, proto.Equal(want, o.Bundles[0]), "got %v", o.Bundles[0])
	assert.EqualValues(t, 340, o.BundlesFallTotal)

	_, err = h.SaveMyOrder(friend, connect.NewRequest(&v1.SaveMyOrderRequest{GroupBuyId: gbID, Contact: contact, NoticeAgreed: true,
		Items: []*v1.DesiredQuantity{{SpecId: b, Quantity: 2, BundleId: bundle}}}))
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))
	var cerr *connect.Error
	require.ErrorAs(t, err, &cerr)
	detail := errorDetail(t, cerr)
	assert.Equal(t, []any{"QUANTITY_EXCEEDED", b, bundle, int32(1)}, []any{detail.Reason, detail.SpecId, detail.BundleId, detail.Remaining})

	adjusted, err := h.AdjustOrder(creator, connect.NewRequest(&v1.AdjustOrderRequest{GroupBuyId: gbID, UserId: friendUser.ID,
		Contact: contact, Items: []*v1.DesiredQuantity{{SpecId: b, Quantity: 1, BundleId: strings.ToUpper(bundle)}}}))
	require.NoError(t, err)
	require.Len(t, adjusted.Msg.Order.Items, 1)
	assert.Equal(t, bundle, adjusted.Msg.Order.Items[0].BundleId)

	for name, req := range map[string]*v1.SaveMyOrderRequest{
		"a bundle ID":  {Items: []*v1.DesiredQuantity{{SpecId: a, Quantity: 1, BundleId: "no"}}},
		"a new ID":     {OpenBundles: []*v1.NewBundle{{Id: "no", ProductId: p.Id}}},
		"a product ID": {OpenBundles: []*v1.NewBundle{{Id: uuid.NewString(), ProductId: "no"}}},
		"a piece's ID": {OpenBundles: []*v1.NewBundle{{Id: uuid.NewString(), ProductId: p.Id, Pieces: []*v1.DesiredQuantity{{SpecId: "no"}}}}},
	} {
		req.GroupBuyId, req.Contact = gbID, contact
		_, err := h.SaveMyOrder(owner, connect.NewRequest(req))
		assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err), name)
	}
}

// Everyone gets the same counts of opened bundles from GetGroupBuy, and
// ListBundles carries names only to the signed in.
func TestRule_BD44_PublicCountsOnly(t *testing.T) {
	db, h, creator := newGBHandler(t)
	gbID := createGBProto(t, h, creator, settingsProto()).Id
	added, err := h.AddProduct(creator, connect.NewRequest(&v1.AddProductRequest{GroupBuyId: gbID,
		Product: &v1.ProductInput{Name: "盒玩", PriceOriginal: "2500",
			Bundle: &v1.BundleInput{Opening: v1.BundleOpening_BUNDLE_OPENING_MEMBERS, MaxBundles: 4},
			Specs: []*v1.SpecInput{
				{Name: "A", PriceOriginal: "1000", BundleQuantity: proto.Int32(2)},
				{Name: "B", PriceOriginal: "500", BundleQuantity: proto.Int32(1)},
			}}}))
	require.NoError(t, err)
	p := added.Msg.Product
	a, b := p.Specs[0].Id, p.Specs[1].Id
	setGBStatus(t, db, gbID, "open")
	ownerUser := fixtures.User(t, db, "owner-name", user.RoleUser)
	owner := fixtures.AuthContext(ownerUser)
	stranger := fixtures.AuthContext(fixtures.User(t, db, "stranger-name", user.RoleUser))
	bundle := uuid.NewString()
	_, err = h.SaveMyOrder(owner, connect.NewRequest(&v1.SaveMyOrderRequest{GroupBuyId: gbID, NoticeAgreed: true,
		Contact:     &v1.Contact{Platform: v1.ContactPlatform_CONTACT_PLATFORM_LINE, Handle: "@o"},
		OpenBundles: []*v1.NewBundle{{Id: bundle, ProductId: p.Id, Pieces: []*v1.DesiredQuantity{{SpecId: a, Quantity: 1}}}}}))
	require.NoError(t, err)

	products := func(ctx context.Context) []byte {
		res, err := h.GetGroupBuy(ctx, connect.NewRequest(&v1.GetGroupBuyRequest{Id: gbID}))
		require.NoError(t, err)
		got, err := proto.MarshalOptions{Deterministic: true}.Marshal(&v1.GetGroupBuyResponse{Products: res.Msg.Products})
		require.NoError(t, err)
		var back v1.GetGroupBuyResponse
		require.NoError(t, proto.Unmarshal(got, &back))
		var counts []*v1.BundleCount
		for _, pr := range back.Products {
			if pr.Id == p.Id {
				counts = pr.Bundle.Bundles
			}
		}
		require.Len(t, counts, 1)
		assert.True(t, proto.Equal(&v1.BundleCount{Id: bundle, Number: 1,
			Pieces: []*v1.PieceCount{{SpecId: a, Claimed: 1}, {SpecId: b}}}, counts[0]), "got %v", counts[0])
		return got
	}
	guest := products(context.Background())
	assert.Equal(t, guest, products(stranger))
	assert.Equal(t, guest, products(owner))
	assert.NotContains(t, string(guest), ownerUser.DisplayName)
	assert.NotContains(t, string(guest), ownerUser.ID)

	list := connect.NewRequest(&v1.ListBundlesRequest{GroupBuyId: gbID})
	_, err = h.ListBundles(context.Background(), list)
	assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(err))
	res, err := h.ListBundles(stranger, list)
	require.NoError(t, err)
	require.Len(t, res.Msg.Bundles, 1)
	// A member who is neither owner nor manager: names, "is it me" and counts.
	want := &v1.Bundle{Id: bundle, ProductId: p.Id, Number: 1, SelfOpened: true, Unclaimed: 2,
		Owner: &v1.BundlePerson{DisplayName: ownerUser.DisplayName},
		Pieces: []*v1.BundlePiece{
			{SpecId: a, Total: 2, Unclaimed: 1, Shares: []*v1.BundleShare{
				{Person: &v1.BundlePerson{DisplayName: ownerUser.DisplayName}, Quantity: 1}}},
			{SpecId: b, Total: 1, Unclaimed: 1},
		}}
	assert.True(t, proto.Equal(want, res.Msg.Bundles[0]), "got %v", res.Msg.Bundles[0])

	mine, err := h.ListBundles(owner, list)
	require.NoError(t, err)
	got := mine.Msg.Bundles[0]
	assert.True(t, got.Owner.Me)
	assert.Equal(t, []any{int64(230), int64(340), int64(570)}, []any{got.GetClaimedAmount(), got.GetFallAmount(), got.GetOwnerTotal()})

	opened, err := h.OpenBundle(creator, connect.NewRequest(&v1.OpenBundleRequest{Id: strings.ToUpper(uuid.NewString()),
		ProductId: p.Id, UserId: ownerUser.ID}))
	require.NoError(t, err)
	assert.Equal(t, []any{int32(2), ownerUser.ID, false}, []any{opened.Msg.Bundle.Number, opened.Msg.Bundle.Owner.UserId, opened.Msg.Bundle.SelfOpened})

	cancelled, err := h.CancelMyBundle(owner, connect.NewRequest(&v1.CancelMyBundleRequest{BundleId: opened.Msg.Bundle.Id}))
	require.NoError(t, err)
	require.NotNil(t, cancelled.Msg.Order)
	assert.False(t, cancelled.Msg.OrderCancelled)
	for _, bad := range []error{
		second(h.CancelMyBundle(owner, connect.NewRequest(&v1.CancelMyBundleRequest{BundleId: "no"}))),
		second(h.OpenBundle(creator, connect.NewRequest(&v1.OpenBundleRequest{Id: "no", ProductId: p.Id, UserId: ownerUser.ID}))),
		second(h.ListBundles(owner, connect.NewRequest(&v1.ListBundlesRequest{GroupBuyId: gbID, ProductId: "no"}))),
	} {
		assert.Equal(t, connect.CodeNotFound, connect.CodeOf(bad))
	}
}

func second[T any](_ T, err error) error { return err }
