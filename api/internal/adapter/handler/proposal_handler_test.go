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
