package handler

import (
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
)

// The proxy settings go both ways, and an update without them leaves them be
// (PX-01).
func TestRule_PX01_HandlerCarriesProxySettings(t *testing.T) {
	_, h, ctx := newGBHandler(t)
	s := settingsProto()
	s.Proxy = &v1.ProxySettings{ProposalsOpen: true, PendingLimit: 5}
	gb := createGBProto(t, h, ctx, s)
	require.NotNil(t, gb.Settings.Proxy)
	assert.True(t, gb.Settings.Proxy.ProposalsOpen)
	assert.Equal(t, int32(5), gb.Settings.Proxy.PendingLimit)

	resp, err := h.UpdateGroupBuy(ctx, connect.NewRequest(&v1.UpdateGroupBuyRequest{Id: gb.Id, Settings: settingsProto()}))
	require.NoError(t, err)
	assert.True(t, resp.Msg.GroupBuy.Settings.Proxy.GetProposalsOpen())
	assert.Equal(t, int32(5), resp.Msg.GroupBuy.Settings.Proxy.GetPendingLimit())

	s.Proxy = &v1.ProxySettings{PendingLimit: 51}
	_, err = h.UpdateGroupBuy(ctx, connect.NewRequest(&v1.UpdateGroupBuyRequest{Id: gb.Id, Settings: s}))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}
