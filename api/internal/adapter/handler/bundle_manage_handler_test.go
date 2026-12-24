package handler

import (
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// The five RPCs a manager has for opened bundles carry their requests to the
// service and the answers back, and a stale account comes back in the error
// detail.
func TestBundleManagementRPCs(t *testing.T) {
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
	friendUser := fixtures.User(t, db, "friend-name", user.RoleUser)
	contact := &v1.Contact{Platform: v1.ContactPlatform_CONTACT_PLATFORM_LINE, Handle: "@o"}
	open := func() string {
		id := uuid.NewString()
		_, err := h.SaveMyOrder(fixtures.AuthContext(ownerUser), connect.NewRequest(&v1.SaveMyOrderRequest{GroupBuyId: gbID,
			NoticeAgreed: true, Contact: contact,
			OpenBundles: []*v1.NewBundle{{Id: id, ProductId: p.Id, Pieces: []*v1.DesiredQuantity{{SpecId: b, Quantity: 1}}}}}))
		require.NoError(t, err)
		return id
	}
	bundle, spare := open(), open()
	up := strings.ToUpper

	preview, err := h.PreviewBundleChange(creator, connect.NewRequest(&v1.PreviewBundleChangeRequest{
		Change: &v1.PreviewBundleChangeRequest_ChangeBundleId{ChangeBundleId: up(bundle)}, UserId: up(friendUser.ID)}))
	require.NoError(t, err)
	seen := preview.Msg.Seen
	assert.Equal(t, []any{bundle, ownerUser.ID, ownerUser.DisplayName, false}, []any{seen.BundleId, seen.OwnerUserId, seen.OwnerName, seen.Settled})
	require.Len(t, seen.Fallen, 1)
	assert.True(t, proto.Equal(&v1.FallenPiece{SpecId: a, Quantity: 2}, seen.Fallen[0]))
	assert.False(t, preview.Msg.ReceiverHasOrder)

	// A stale account: the detail carries the bundle as it is now.
	stale := proto.Clone(seen).(*v1.BundleSeen)
	stale.FallAmount++
	advance := &v1.AdvanceBundlesRequest{GroupBuyId: gbID, FromStatus: v1.OrderItemStatus_ORDER_ITEM_STATUS_UNORDERED,
		ToStatus: v1.OrderItemStatus_ORDER_ITEM_STATUS_ORDERED, Bundles: []*v1.BundleAdvance{{BundleId: up(bundle), Seen: stale}}}
	_, err = h.AdvanceBundles(creator, connect.NewRequest(advance))
	require.Equal(t, connect.CodeAborted, connect.CodeOf(err))
	var cerr *connect.Error
	require.ErrorAs(t, err, &cerr)
	detail := errorDetail(t, cerr)
	assert.Equal(t, "CONFLICT", detail.Reason)
	require.Len(t, detail.Bundles, 1)
	assert.True(t, proto.Equal(seen, detail.Bundles[0]), "got %v", detail.Bundles[0])

	changed, err := h.ChangeBundleOwner(creator, connect.NewRequest(&v1.ChangeBundleOwnerRequest{BundleId: up(bundle),
		UserId: up(friendUser.ID), Contact: contact, Seen: seen}))
	require.NoError(t, err)
	assert.Equal(t, friendUser.ID, changed.Msg.Bundle.Owner.UserId)

	seen = proto.Clone(seen).(*v1.BundleSeen)
	seen.OwnerUserId = friendUser.ID
	advance.Bundles[0].Seen = seen
	_, err = h.AdvanceBundles(creator, connect.NewRequest(&v1.AdvanceBundlesRequest{GroupBuyId: gbID,
		FromStatus: advance.FromStatus, ToStatus: advance.ToStatus, Bundles: []*v1.BundleAdvance{{BundleId: "no"}}}))
	assert.Equal(t, connect.CodeNotFound, connect.CodeOf(err))

	// Settle the other box, then move a piece of it.
	setGBStatus(t, db, gbID, "closed")
	preview, err = h.PreviewBundleChange(creator, connect.NewRequest(&v1.PreviewBundleChangeRequest{
		Change: &v1.PreviewBundleChangeRequest_ChangeBundleId{ChangeBundleId: spare}, UserId: friendUser.ID}))
	assert.Equal(t, connect.CodeAborted, connect.CodeOf(err), "not settled yet")

	moved, err := h.AdvanceBundles(creator, connect.NewRequest(advance))
	require.NoError(t, err)
	assert.EqualValues(t, 0, moved.Msg.Fallen, "it fell when it was settled")
	assert.Len(t, moved.Msg.Moved, 2)

	list, err := h.ListBundles(creator, connect.NewRequest(&v1.ListBundlesRequest{GroupBuyId: gbID}))
	require.NoError(t, err)
	var line string
	for _, x := range list.Msg.Bundles {
		if x.Id == spare {
			line = x.Pieces[0].Shares[0].OrderItemId
		}
	}
	require.NotEmpty(t, line)
	preview, err = h.PreviewBundleChange(creator, connect.NewRequest(&v1.PreviewBundleChangeRequest{
		Change: &v1.PreviewBundleChangeRequest_MoveOrderItemId{MoveOrderItemId: up(line)}, Quantity: 1, UserId: friendUser.ID}))
	require.NoError(t, err)
	m := preview.Msg
	assert.Equal(t, []any{ownerUser.ID, int32(2)}, []any{m.GiverUserId, m.LineQuantity})
	res, err := h.MoveBundleItem(creator, connect.NewRequest(&v1.MoveBundleItemRequest{OrderItemId: up(line), Quantity: 1,
		ToUserId: up(friendUser.ID), ExpectedFromUserId: up(m.GiverUserId), ExpectedOwnerUserId: up(m.Seen.OwnerUserId),
		ExpectedLineQuantity: m.LineQuantity, ExpectedReceiverAmount: m.ReceiverAmount, ExpectedGiverAmount: m.GiverAmount}))
	require.NoError(t, err)
	assert.Len(t, res.Msg.Bundle.Pieces[0].Shares, 2)

	failedBundle, err := h.FailBundle(creator, connect.NewRequest(&v1.FailBundleRequest{BundleId: up(spare)}))
	require.NoError(t, err)
	assert.NotNil(t, failedBundle.Msg.Bundle.FailedAt)

	for name, bad := range map[string]error{
		"fail":   second(h.FailBundle(creator, connect.NewRequest(&v1.FailBundleRequest{BundleId: "no"}))),
		"change": second(h.ChangeBundleOwner(creator, connect.NewRequest(&v1.ChangeBundleOwnerRequest{BundleId: bundle, UserId: "no"}))),
		"preview": second(h.PreviewBundleChange(creator, connect.NewRequest(&v1.PreviewBundleChangeRequest{
			Change: &v1.PreviewBundleChangeRequest_OpenProductId{OpenProductId: "no"}, UserId: friendUser.ID}))),
		"move": second(h.MoveBundleItem(creator, connect.NewRequest(&v1.MoveBundleItemRequest{OrderItemId: "no"}))),
	} {
		assert.Equal(t, connect.CodeNotFound, connect.CodeOf(bad), name)
	}
}
