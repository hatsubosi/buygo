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

// VIP rate 0.2 against the normal 0.23, rounded down to tens: 1000 yen is
// 230, and 200 for a VIP.
// The list says who deleted their account, whatever anyone calls themselves.
func TestRule_VP07_DeletedVipIsMarked(t *testing.T) {
	db, h, creator := newGBHandler(t)
	gbID := createGBProto(t, h, creator, settingsProto()).Id
	gone := fixtures.User(t, db, "gone", user.RoleUser)
	namesake := fixtures.User(t, db, user.DeletedDisplayName, user.RoleUser)
	for _, u := range []*user.User{gone, namesake} {
		_, err := h.AddGroupBuyVip(creator, connect.NewRequest(&v1.AddGroupBuyVipRequest{GroupBuyId: gbID, UserId: u.ID}))
		require.NoError(t, err)
	}
	require.NoError(t, db.Exec(`UPDATE users SET deleted_at = now(), role = 'user', email = NULL, notify_activity = false, notify_deadline = false, display_name = ? WHERE id = ?`,
		user.DeletedDisplayName, gone.ID).Error)

	resp, err := h.ListGroupBuyVips(creator, connect.NewRequest(&v1.ListGroupBuyVipsRequest{GroupBuyId: gbID}))

	require.NoError(t, err)
	assert.Len(t, resp.Msg.Users, 2)
	assert.Equal(t, []string{gone.ID}, resp.Msg.DeletedUserIds)
}

func TestRule_VP08_VipHiddenFromOthers(t *testing.T) {
	db, h, creator := newGBHandler(t)
	gbID := createGBProto(t, h, creator, settingsProto()).Id
	add := func(name, rate string) *v1.Product {
		t.Helper()
		resp, err := h.AddProduct(creator, connect.NewRequest(&v1.AddProductRequest{GroupBuyId: gbID,
			Product: &v1.ProductInput{Name: name, PriceOriginal: "1000", ExchangeRate: rate}}))
		require.NoError(t, err)
		return resp.Msg.Product
	}
	plain := add("plain", "")
	add("own rate", "0.3")
	setGBStatus(t, db, gbID, "open")

	person := func(name string) (*user.User, context.Context) {
		u := fixtures.User(t, db, name, user.RoleUser)
		return u, fixtures.AuthContext(u)
	}
	_, member := person("member")
	_, ordered := person("ordered")
	vipUser, vip := person("vip")
	managerUser, manager := person("manager")
	fixtures.GroupBuyManager(t, db, gbID, managerUser.ID)
	order := func(ctx context.Context) {
		t.Helper()
		_, err := h.SaveMyOrder(ctx, connect.NewRequest(&v1.SaveMyOrderRequest{
			GroupBuyId: gbID, Items: []*v1.DesiredQuantity{{SpecId: plain.Specs[0].Id, Quantity: 1}},
			Contact:      &v1.Contact{Platform: v1.ContactPlatform_CONTACT_PLATFORM_LINE, Handle: "@a"},
			NoticeAgreed: true,
		}))
		require.NoError(t, err)
	}
	order(ordered)

	viewers := map[string]context.Context{"guest": context.Background(), "member": member, "ordered": ordered, "vip": vip, "manager": manager}
	get := func(ctx context.Context) *v1.GetGroupBuyResponse {
		t.Helper()
		resp, err := h.GetGroupBuy(ctx, connect.NewRequest(&v1.GetGroupBuyRequest{Id: gbID}))
		require.NoError(t, err)
		return resp.Msg
	}
	wire := func(m proto.Message) []byte {
		t.Helper()
		b, err := proto.MarshalOptions{Deterministic: true}.Marshal(m)
		require.NoError(t, err)
		return b
	}
	before := map[string]*v1.GetGroupBuyResponse{}
	for name, ctx := range viewers {
		before[name] = get(ctx)
	}

	_, err := h.SetGroupBuyVipRate(creator, connect.NewRequest(&v1.SetGroupBuyVipRateRequest{GroupBuyId: gbID, VipExchangeRate: "0.2"}))
	require.NoError(t, err)
	_, err = h.AddGroupBuyVip(creator, connect.NewRequest(&v1.AddGroupBuyVipRequest{GroupBuyId: gbID, UserId: vipUser.ID}))
	require.NoError(t, err)

	// Nobody but the VIP and the managers can tell that anything changed.
	for _, name := range []string{"guest", "member", "ordered"} {
		got := get(viewers[name])
		assert.Equal(t, wire(before[name]), wire(got), "%s: %v", name, got)
	}

	// vipPrices is the VIP price of each product and of its first spec, nil
	// for none.
	vipPrices := func(r *v1.GetGroupBuyResponse) map[string][]*int64 {
		out := map[string][]*int64{}
		for _, p := range r.Products {
			out[p.Name] = []*int64{p.VipPriceFinal, p.Specs[0].VipPriceFinal}
		}
		return out
	}
	price := int64(200)
	want := map[string][]*int64{"plain": {&price, &price}, "own rate": {nil, nil}}

	got := get(vip)
	assert.True(t, got.GroupBuy.ViewerIsVip)
	assert.Equal(t, "0.2", got.GroupBuy.VipExchangeRate)
	assert.Equal(t, want, vipPrices(got))

	got = get(manager)
	assert.False(t, got.GroupBuy.ViewerIsVip, "a manager is not thereby a VIP")
	assert.Equal(t, "0.2", got.GroupBuy.VipExchangeRate)
	assert.Equal(t, want, vipPrices(got))
	got = get(creator)
	assert.False(t, got.GroupBuy.ViewerIsVip)
	assert.Equal(t, want, vipPrices(got))

	// The lists members see carry no VIP rate, the VIP's included.
	for name, ctx := range viewers {
		resp, err := h.ListGroupBuys(ctx, connect.NewRequest(&v1.ListGroupBuysRequest{}))
		require.NoError(t, err)
		require.Len(t, resp.Msg.GroupBuys, 1)
		assert.Empty(t, resp.Msg.GroupBuys[0].VipExchangeRate, name)
		assert.False(t, resp.Msg.GroupBuys[0].ViewerIsVip, name)
	}

	// The managers' list and the sysadmins' list carry the VIP rate.
	for name, ctx := range map[string]context.Context{"manager": manager, "creator": creator} {
		resp, err := h.ListManagerGroupBuys(ctx, connect.NewRequest(&v1.ListManagerGroupBuysRequest{}))
		require.NoError(t, err)
		require.Len(t, resp.Msg.GroupBuys, 1, name)
		assert.Equal(t, "0.2", resp.Msg.GroupBuys[0].GroupBuy.VipExchangeRate, name)
	}
	admin := fixtures.AuthContext(fixtures.User(t, db, "admin", user.RoleSysAdmin))
	all, err := h.ListAllGroupBuys(admin, connect.NewRequest(&v1.ListAllGroupBuysRequest{}))
	require.NoError(t, err)
	require.Len(t, all.Msg.GroupBuys, 1)
	assert.Equal(t, "0.2", all.Msg.GroupBuys[0].VipExchangeRate)

	// A listed user of a group buy with no VIP rate is told nothing either.
	_, err = h.SetGroupBuyVipRate(creator, connect.NewRequest(&v1.SetGroupBuyVipRateRequest{GroupBuyId: gbID}))
	require.NoError(t, err)
	got = get(vip)
	assert.False(t, got.GroupBuy.ViewerIsVip)
	assert.Equal(t, wire(before["vip"]), wire(got))

	// The list itself is for managers.
	_, err = h.ListGroupBuyVips(manager, connect.NewRequest(&v1.ListGroupBuyVipsRequest{GroupBuyId: gbID}))
	require.NoError(t, err)
	_, err = h.ListGroupBuyVips(vip, connect.NewRequest(&v1.ListGroupBuyVipsRequest{GroupBuyId: gbID}))
	assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
}
