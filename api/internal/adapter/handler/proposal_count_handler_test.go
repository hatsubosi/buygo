package handler

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/clock"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// The counts of waiting proposals reach those who run the group buy and no
// answer anyone else gets (PX-36).
func TestRule_PX36_HandlerCarriesCounts(t *testing.T) {
	db, h, org := newGBHandler(t)
	settings := settingsProto()
	settings.Proxy = &v1.ProxySettings{ProposalsOpen: true}
	gb := createGBProto(t, h, org, settings)
	setGBStatus(t, db, gb.Id, "open")
	a := fixtures.AuthContext(fixtures.User(t, db, "alice", user.RoleUser))
	for range 2 {
		_, err := h.ProposeProduct(a, connect.NewRequest(&v1.ProposeProductRequest{GroupBuyId: gb.Id, NoticeAgreed: true,
			Proposal: &v1.ProposalInput{Url: "https://shop.example/a", Name: "玩偶", PriceOriginal: "1", Quantity: 1},
			Contact:  &v1.Contact{Platform: v1.ContactPlatform_CONTACT_PLATFORM_LINE, Handle: "@alice"}}))
		require.NoError(t, err)
	}

	managed, err := h.ListManagerGroupBuys(org, connect.NewRequest(&v1.ListManagerGroupBuysRequest{}))
	require.NoError(t, err)
	require.Len(t, managed.Msg.GroupBuys, 1)
	assert.Equal(t, int32(2), managed.Msg.GroupBuys[0].PendingProposalCount)
	sum, err := h.GetSpecSummary(org, connect.NewRequest(&v1.GetSpecSummaryRequest{GroupBuyId: gb.Id}))
	require.NoError(t, err)
	assert.Equal(t, int32(2), sum.Msg.PendingProposalCount)

	uh := newUserHandlerOn(db, WithHome(service.NewHomeService(service.NewGroupBuyService(
		postgres.NewGroupBuyRepository(db), clock.New(handlerT0).Now), nil), testImages))
	todos, err := uh.GetMyTodos(org, connect.NewRequest(&v1.GetMyTodosRequest{}))
	require.NoError(t, err)
	require.Len(t, todos.Msg.Todos, 1)
	todo := todos.Msg.Todos[0]
	assert.Equal(t, v1.TodoKind_TODO_KIND_REVIEW_PROPOSALS, todo.Kind)
	assert.Equal(t, []any{gb.Id, "東京代購", int32(2), int64(0)}, []any{todo.GroupBuyId, todo.Title, todo.Count, todo.Amount})

	// What others get says nothing of them, to the proposer either.
	for name, ctx := range map[string]context.Context{"the proposer": a, "a visitor": context.Background()} {
		list, err := h.ListGroupBuys(ctx, connect.NewRequest(&v1.ListGroupBuysRequest{}))
		require.NoError(t, err)
		require.NotEmpty(t, list.Msg.GroupBuys, name)
		one, err := h.GetGroupBuy(ctx, connect.NewRequest(&v1.GetGroupBuyRequest{Id: gb.Id}))
		require.NoError(t, err)
		for _, m := range []string{protojson.Format(list.Msg), protojson.Format(one.Msg)} {
			assert.NotContains(t, m, "pendingProposalCount", name)
		}
		_, err = h.GetSpecSummary(ctx, connect.NewRequest(&v1.GetSpecSummaryRequest{GroupBuyId: gb.Id}))
		assert.Error(t, err, name)
	}
}
