package handler

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// proxyShop is an open group buy with a listed product and one proposed by
// each of two members.
func proxyShop(t *testing.T) (h *GroupBuyHandler, gbID string, org, a context.Context) {
	t.Helper()
	db, h, org := newGBHandler(t)
	gb := createGBProto(t, h, org, settingsProto())
	alice := fixtures.User(t, db, "alice", user.RoleUser)
	bob := fixtures.User(t, db, "bob", user.RoleUser)
	for name, owner := range map[string]string{"listed": "", "alice's": alice.ID, "bob's": bob.ID} {
		resp, err := h.AddProduct(org, connect.NewRequest(&v1.AddProductRequest{GroupBuyId: gb.Id,
			Product: &v1.ProductInput{Name: name, PriceOriginal: "300"}}))
		require.NoError(t, err)
		if owner != "" {
			require.NoError(t, db.Exec(`UPDATE products SET proposed_by = ? WHERE id = ?`, owner, resp.Msg.Product.Id).Error)
		}
	}
	setGBStatus(t, db, gb.Id, "open")
	return h, gb.Id, org, fixtures.AuthContext(alice)
}

func TestRule_PX18_ProposedProductsOnlyForProposerAndManagers(t *testing.T) {
	h, id, org, alice := proxyShop(t)
	get := func(ctx context.Context) *v1.GetGroupBuyResponse {
		resp, err := h.GetGroupBuy(ctx, connect.NewRequest(&v1.GetGroupBuyRequest{Id: id}))
		require.NoError(t, err)
		return resp.Msg
	}

	guest := get(context.Background())
	require.Len(t, guest.Products, 1)
	assert.Equal(t, "listed", guest.Products[0].Name)
	assert.False(t, guest.Products[0].MemberProposed)
	assert.Empty(t, guest.ProposedProducts)

	own := get(alice)
	require.Len(t, own.Products, 1)
	require.Len(t, own.ProposedProducts, 1)
	assert.Equal(t, "alice's", own.ProposedProducts[0].Name)
	assert.True(t, own.ProposedProducts[0].MemberProposed)
	assert.Nil(t, own.ProposedProducts[0].Proposer)

	run := get(org)
	require.Len(t, run.Products, 1)
	require.Len(t, run.ProposedProducts, 2)
	for _, p := range run.ProposedProducts {
		assert.True(t, p.MemberProposed)
		require.NotNil(t, p.Proposer, p.Name)
		assert.Equal(t, "User "+p.Name[:len(p.Name)-2], p.Proposer.DisplayName)
	}
}

func TestRule_PX19_CountsLeaveOutProposed(t *testing.T) {
	h, id, org, alice := proxyShop(t)
	for name, ctx := range map[string]context.Context{"guest": context.Background(), "proposer": alice, "creator": org} {
		one, err := h.GetGroupBuy(ctx, connect.NewRequest(&v1.GetGroupBuyRequest{Id: id}))
		require.NoError(t, err)
		assert.Equal(t, int32(1), one.Msg.GroupBuy.ProductCount, name)
		list, err := h.ListGroupBuys(ctx, connect.NewRequest(&v1.ListGroupBuysRequest{}))
		require.NoError(t, err)
		require.Len(t, list.Msg.GroupBuys, 1)
		assert.Equal(t, int32(1), list.Msg.GroupBuys[0].ProductCount, name)
	}
	mine, err := h.ListManagerGroupBuys(org, connect.NewRequest(&v1.ListManagerGroupBuysRequest{}))
	require.NoError(t, err)
	require.Len(t, mine.Msg.GroupBuys, 1)
	assert.Equal(t, int32(1), mine.Msg.GroupBuys[0].GroupBuy.ProductCount)
}
