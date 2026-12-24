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

// TestProposalHandler carries the five proposal RPCs through the handler:
// every field both ways, and for each RPC what a request signed out, with a
// missing or malformed ID, or with another person's ID gets (AZ-01).
func TestProposalHandler(t *testing.T) {
	db, h, org := newGBHandler(t)
	settings := settingsProto()
	settings.Proxy = &v1.ProxySettings{ProposalsOpen: true}
	gb := createGBProto(t, h, org, settings)
	setGBStatus(t, db, gb.Id, "open")
	alice := fixtures.User(t, db, "alice", user.RoleUser)
	a := fixtures.AuthContext(alice)
	b := fixtures.AuthContext(fixtures.User(t, db, "bob", user.RoleUser))
	guest := context.Background()
	input := &v1.ProposalInput{Url: "https://shop.example/a", Name: "玩偶", SpecName: "紅", PriceOriginal: "1200.5", Quantity: 3, Note: "有貨再買"}

	made, err := h.ProposeProduct(a, connect.NewRequest(&v1.ProposeProductRequest{GroupBuyId: gb.Id, Proposal: input, NoticeAgreed: true,
		Contact: &v1.Contact{Platform: v1.ContactPlatform_CONTACT_PLATFORM_LINE, Handle: "@alice"}}))
	require.NoError(t, err)
	p := made.Msg.Proposal
	assert.Equal(t, []string{gb.Id, "https://shop.example/a", "玩偶", "紅", "1200.5", "JPY", "有貨再買"},
		[]string{p.GroupBuyId, p.Url, p.Name, p.SpecName, p.PriceOriginal, p.SourceCurrency, p.Note})
	assert.Equal(t, int32(3), p.Quantity)
	assert.Equal(t, int32(1), p.Version)
	assert.Equal(t, v1.ProposalStatus_PROPOSAL_STATUS_PENDING, p.Status)
	assert.Nil(t, p.Proposer)
	assert.Nil(t, p.DecidedAt)
	require.NotNil(t, p.CreatedAt)

	edit := &v1.ProposalInput{Url: "https://shop.example/b", Name: "新的", PriceOriginal: "2", Quantity: 1}
	changed, err := h.UpdateMyProposal(a, connect.NewRequest(&v1.UpdateMyProposalRequest{ProposalId: p.Id, Proposal: edit}))
	require.NoError(t, err)
	assert.Equal(t, "新的", changed.Msg.Proposal.Name)
	assert.Equal(t, int32(2), changed.Msg.Proposal.Version)

	mine, err := h.ListMyProposals(a, connect.NewRequest(&v1.ListMyProposalsRequest{GroupBuyId: gb.Id}))
	require.NoError(t, err)
	require.Len(t, mine.Msg.Proposals, 1)
	assert.True(t, mine.Msg.HasContact)
	assert.True(t, mine.Msg.NoticeAgreed)

	all, err := h.ListProposals(org, connect.NewRequest(&v1.ListProposalsRequest{GroupBuyId: gb.Id,
		Status: v1.ProposalStatus_PROPOSAL_STATUS_PENDING, Page: &v1.Page{Limit: 10}}))
	require.NoError(t, err)
	require.Len(t, all.Msg.Proposals, 1)
	assert.Equal(t, alice.ID, all.Msg.Proposals[0].Proposer.GetId())
	assert.Equal(t, int32(1), all.Msg.PageInfo.Total)
	assert.Equal(t, int32(1), all.Msg.PendingCount)
	_, err = h.ListProposals(org, connect.NewRequest(&v1.ListProposalsRequest{GroupBuyId: gb.Id, Page: &v1.Page{Limit: -1}}))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))

	calls := map[string]func(ctx context.Context, id string) error{
		"propose": func(ctx context.Context, id string) error {
			_, err := h.ProposeProduct(ctx, connect.NewRequest(&v1.ProposeProductRequest{GroupBuyId: id, Proposal: input}))
			return err
		},
		"update": func(ctx context.Context, id string) error {
			_, err := h.UpdateMyProposal(ctx, connect.NewRequest(&v1.UpdateMyProposalRequest{ProposalId: id, Proposal: edit}))
			return err
		},
		"withdraw": func(ctx context.Context, id string) error {
			_, err := h.WithdrawMyProposal(ctx, connect.NewRequest(&v1.WithdrawMyProposalRequest{ProposalId: id}))
			return err
		},
		"list mine": func(ctx context.Context, id string) error {
			_, err := h.ListMyProposals(ctx, connect.NewRequest(&v1.ListMyProposalsRequest{GroupBuyId: id}))
			return err
		},
		"list": func(ctx context.Context, id string) error {
			_, err := h.ListProposals(ctx, connect.NewRequest(&v1.ListProposalsRequest{GroupBuyId: id}))
			return err
		},
	}
	snapshot := func() string {
		var s string
		require.NoError(t, db.Raw(`SELECT COALESCE(jsonb_agg(to_jsonb(r))::text, '') FROM proposals r`).Scan(&s).Error)
		return s
	}
	before := snapshot()
	for name, call := range calls {
		own := gb.Id
		if name == "update" || name == "withdraw" {
			own = p.Id
		}
		assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(call(guest, own)), name)
		missing := call(b, fixtures.ID("nothing"))
		assert.Equal(t, connect.CodeNotFound, connect.CodeOf(missing), name)
		assert.Equal(t, connect.CodeNotFound, connect.CodeOf(call(b, "not-an-id")), name)
		if own == p.Id {
			theirs := call(b, p.Id)
			require.Error(t, theirs, name)
			assert.Equal(t, connect.CodeNotFound, connect.CodeOf(theirs), name)
			assert.Equal(t, missing.Error(), theirs.Error(), name)
			assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(call(org, p.Id)), name)
		}
	}
	assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(calls["list"](b, gb.Id)))
	assert.Equal(t, before, snapshot())

	_, err = h.WithdrawMyProposal(a, connect.NewRequest(&v1.WithdrawMyProposalRequest{ProposalId: p.Id}))
	require.NoError(t, err)
	assert.Empty(t, snapshot())
}

// TestReviewHandler carries accept, reject and convert through the handler,
// with the flags they set on the other reads.
func TestReviewHandler(t *testing.T) {
	db, h, org := newGBHandler(t)
	settings := settingsProto()
	settings.Proxy = &v1.ProxySettings{ProposalsOpen: true}
	gb := createGBProto(t, h, org, settings)
	setGBStatus(t, db, gb.Id, "open")
	alice := fixtures.User(t, db, "alice", user.RoleUser)
	a := fixtures.AuthContext(alice)
	b := fixtures.AuthContext(fixtures.User(t, db, "bob", user.RoleUser))
	guest := context.Background()
	propose := func() *v1.Proposal {
		t.Helper()
		res, err := h.ProposeProduct(a, connect.NewRequest(&v1.ProposeProductRequest{GroupBuyId: gb.Id, NoticeAgreed: true,
			Proposal: &v1.ProposalInput{Url: "https://shop.example/a", Name: "玩偶", SpecName: "紅", PriceOriginal: "1200", Quantity: 2},
			Contact:  &v1.Contact{Platform: v1.ContactPlatform_CONTACT_PLATFORM_LINE, Handle: "@alice"}}))
		require.NoError(t, err)
		return res.Msg.Proposal
	}
	p, q := propose(), propose()

	accept := func(ctx context.Context, id string) (*connect.Response[v1.AcceptProposalResponse], error) {
		return h.AcceptProposal(ctx, connect.NewRequest(&v1.AcceptProposalRequest{ProposalId: id, ExpectedVersion: 1,
			Name: "正式", PriceOriginal: "800", Quantity: 3}))
	}
	calls := map[string]func(ctx context.Context, id string) error{
		"accept": func(ctx context.Context, id string) error { _, err := accept(ctx, id); return err },
		"reject": func(ctx context.Context, id string) error {
			_, err := h.RejectProposal(ctx, connect.NewRequest(&v1.RejectProposalRequest{ProposalId: id, ExpectedVersion: 1, Reason: "缺貨"}))
			return err
		},
		"convert": func(ctx context.Context, id string) error {
			_, err := h.ConvertProposedProduct(ctx, connect.NewRequest(&v1.ConvertProposedProductRequest{ProductId: id}))
			return err
		},
	}
	refusals := func(name string, call func(context.Context, string) error, theirs string) {
		t.Helper()
		assert.Equal(t, connect.CodeUnauthenticated, connect.CodeOf(call(guest, theirs)), name)
		missing := call(b, fixtures.ID("nothing"))
		assert.Equal(t, connect.CodeNotFound, connect.CodeOf(missing), name)
		assert.Equal(t, connect.CodeNotFound, connect.CodeOf(call(org, fixtures.ID("nothing"))), name)
		assert.Equal(t, connect.CodeNotFound, connect.CodeOf(call(b, "not-an-id")), name)
		got := call(b, theirs)
		require.Error(t, got, name)
		assert.Equal(t, missing.Error(), got.Error(), name)
		assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(call(a, theirs)), name)
	}
	refusals("accept", calls["accept"], p.Id)
	refusals("reject", calls["reject"], q.Id)

	accepted, err := accept(org, p.Id)
	require.NoError(t, err)
	got := accepted.Msg.Proposal
	assert.Equal(t, v1.ProposalStatus_PROPOSAL_STATUS_ACCEPTED, got.Status)
	assert.NotEmpty(t, got.ProductId)
	require.NotNil(t, got.DecidedAt)
	require.Len(t, accepted.Msg.Order.Items, 1)
	item := accepted.Msg.Order.Items[0]
	assert.True(t, item.MemberProposed)
	assert.Equal(t, []string{"正式", "紅"}, []string{item.ProductName, item.SpecName})
	assert.Equal(t, int32(3), item.Quantity)
	assert.Equal(t, int64(180), item.GetUnitPrice())

	rejected, err := h.RejectProposal(org, connect.NewRequest(&v1.RejectProposalRequest{ProposalId: q.Id, ExpectedVersion: 1, Reason: "缺貨"}))
	require.NoError(t, err)
	assert.Equal(t, v1.ProposalStatus_PROPOSAL_STATUS_REJECTED, rejected.Msg.Proposal.Status)
	assert.Equal(t, "缺貨", rejected.Msg.Proposal.RejectReason)

	proposedRows := func() map[string]bool {
		t.Helper()
		res, err := h.GetSpecSummary(org, connect.NewRequest(&v1.GetSpecSummaryRequest{GroupBuyId: gb.Id}))
		require.NoError(t, err)
		out := map[string]bool{}
		for _, r := range res.Msg.Rows {
			out[r.ProductName] = r.MemberProposed
		}
		return out
	}
	assert.True(t, proposedRows()["正式"])
	refusals("convert", calls["convert"], got.ProductId)

	converted, err := h.ConvertProposedProduct(org, connect.NewRequest(&v1.ConvertProposedProductRequest{ProductId: got.ProductId}))
	require.NoError(t, err)
	assert.Equal(t, got.ProductId, converted.Msg.Product.Id)
	assert.False(t, converted.Msg.Product.MemberProposed)
	assert.Nil(t, converted.Msg.Product.Proposer)
	assert.False(t, proposedRows()["正式"])
	mine, err := h.ListMyProposals(a, connect.NewRequest(&v1.ListMyProposalsRequest{GroupBuyId: gb.Id}))
	require.NoError(t, err)
	for _, m := range mine.Msg.Proposals {
		assert.Equal(t, m.Id == p.Id, m.Converted)
		assert.False(t, m.Cancelled)
	}
	order, err := h.GetMyGroupBuyOrder(a, connect.NewRequest(&v1.GetMyGroupBuyOrderRequest{GroupBuyId: gb.Id}))
	require.NoError(t, err)
	require.Len(t, order.Msg.Order.Items, 1)
	assert.False(t, order.Msg.Order.Items[0].MemberProposed)

	// With the line gone from their order the proposal reads cancelled (PX-17).
	require.NoError(t, db.Exec(`DELETE FROM order_items`).Error)
	mine, err = h.ListMyProposals(a, connect.NewRequest(&v1.ListMyProposalsRequest{GroupBuyId: gb.Id}))
	require.NoError(t, err)
	for _, m := range mine.Msg.Proposals {
		assert.Equal(t, m.Id == p.Id, m.Cancelled, m.Name)
	}
}
