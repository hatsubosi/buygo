package handler

import (
	"context"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/service"
)

func fromProtoProposal(in *v1.ProposalInput) service.ProposalInput {
	return service.ProposalInput{URL: in.GetUrl(), Name: in.GetName(), SpecName: in.GetSpecName(),
		PriceOriginal: in.GetPriceOriginal(), Quantity: int(in.GetQuantity()), Note: in.GetNote()}
}

func toProtoProposal(p *groupbuy.Proposal) *v1.Proposal {
	out := &v1.Proposal{
		Id: p.ID, GroupBuyId: p.GroupBuyID, Proposer: toProtoUserRef(p.Proposer),
		Url: p.URL, Name: p.Name, SpecName: p.SpecName,
		PriceOriginal: p.PriceOriginal.String(), SourceCurrency: p.SourceCurrency,
		Quantity: safeIntToInt32(p.Quantity), Note: p.Note,
		Status: v1.ProposalStatus(safeIntToInt32(p.Status)), Version: safeIntToInt32(p.Version),
		RejectReason: p.RejectReason, CreatedAt: timestamppb.New(p.CreatedAt), ProductId: p.ProductID,
		Cancelled: p.Cancelled, Converted: p.Converted,
	}
	if p.DecidedAt != nil {
		out.DecidedAt = timestamppb.New(*p.DecidedAt)
	}
	return out
}

func toProtoProposals(list []*groupbuy.Proposal) []*v1.Proposal {
	out := make([]*v1.Proposal, len(list))
	for i, p := range list {
		out[i] = toProtoProposal(p)
	}
	return out
}

func (h *GroupBuyHandler) ProposeProduct(ctx context.Context, req *connect.Request[v1.ProposeProductRequest]) (*connect.Response[v1.ProposeProductResponse], error) {
	m := req.Msg
	if err := checkID(m.GroupBuyId); err != nil {
		return nil, err
	}
	in := service.ProposeInput{GroupBuyID: m.GroupBuyId, Proposal: fromProtoProposal(m.Proposal), NoticeAgreed: m.NoticeAgreed}
	if c := m.Contact; c != nil {
		platform, _ := fromProtoContactPlatform(c.Platform)
		in.Contact = &service.ContactInput{Platform: platform, Handle: c.Handle}
	}
	p, err := h.svc.ProposeProduct(ctx, in)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.ProposeProductResponse{Proposal: toProtoProposal(p)}), nil
}

func (h *GroupBuyHandler) UpdateMyProposal(ctx context.Context, req *connect.Request[v1.UpdateMyProposalRequest]) (*connect.Response[v1.UpdateMyProposalResponse], error) {
	if err := checkID(req.Msg.ProposalId); err != nil {
		return nil, err
	}
	p, err := h.svc.UpdateMyProposal(ctx, req.Msg.ProposalId, fromProtoProposal(req.Msg.Proposal))
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.UpdateMyProposalResponse{Proposal: toProtoProposal(p)}), nil
}

func (h *GroupBuyHandler) WithdrawMyProposal(ctx context.Context, req *connect.Request[v1.WithdrawMyProposalRequest]) (*connect.Response[v1.WithdrawMyProposalResponse], error) {
	if err := checkID(req.Msg.ProposalId); err != nil {
		return nil, err
	}
	if err := h.svc.WithdrawMyProposal(ctx, req.Msg.ProposalId); err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.WithdrawMyProposalResponse{}), nil
}

func (h *GroupBuyHandler) ListMyProposals(ctx context.Context, req *connect.Request[v1.ListMyProposalsRequest]) (*connect.Response[v1.ListMyProposalsResponse], error) {
	if err := checkID(req.Msg.GroupBuyId); err != nil {
		return nil, err
	}
	limit, offset, err := pageOf(req.Msg.Page)
	if err != nil {
		return nil, err
	}
	mine, err := h.svc.ListMyProposals(ctx, req.Msg.GroupBuyId, limit, offset)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.ListMyProposalsResponse{Proposals: toProtoProposals(mine.Proposals),
		HasContact: mine.HasContact, NoticeAgreed: mine.NoticeAgreed,
		PageInfo: &v1.PageInfo{Total: safeIntToInt32(mine.Total)}}), nil
}

func (h *GroupBuyHandler) ListProposals(ctx context.Context, req *connect.Request[v1.ListProposalsRequest]) (*connect.Response[v1.ListProposalsResponse], error) {
	m := req.Msg
	if err := checkID(m.GroupBuyId); err != nil {
		return nil, err
	}
	limit, offset, err := pageOf(m.Page)
	if err != nil {
		return nil, err
	}
	list, err := h.svc.ListProposals(ctx, m.GroupBuyId, groupbuy.ProposalStatus(m.Status), limit, offset)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.ListProposalsResponse{Proposals: toProtoProposals(list.Proposals),
		PageInfo: &v1.PageInfo{Total: safeIntToInt32(list.Total)}, PendingCount: safeIntToInt32(list.Pending)}), nil
}

func (h *GroupBuyHandler) AcceptProposal(ctx context.Context, req *connect.Request[v1.AcceptProposalRequest]) (*connect.Response[v1.AcceptProposalResponse], error) {
	m := req.Msg
	if err := checkID(m.ProposalId); err != nil {
		return nil, err
	}
	p, v, err := h.svc.AcceptProposal(ctx, service.AcceptProposalInput{ProposalID: m.ProposalId,
		ExpectedVersion: int(m.ExpectedVersion), Name: m.Name, PriceOriginal: m.PriceOriginal,
		Quantity: int(m.Quantity), ImageKey: m.ImageKey})
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.AcceptProposalResponse{Proposal: toProtoProposal(p),
		Order: toProtoOrder(h.images, v, forOrderManager)}), nil
}

func (h *GroupBuyHandler) RejectProposal(ctx context.Context, req *connect.Request[v1.RejectProposalRequest]) (*connect.Response[v1.RejectProposalResponse], error) {
	m := req.Msg
	if err := checkID(m.ProposalId); err != nil {
		return nil, err
	}
	p, err := h.svc.RejectProposal(ctx, m.ProposalId, int(m.ExpectedVersion), m.Reason)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.RejectProposalResponse{Proposal: toProtoProposal(p)}), nil
}

func (h *GroupBuyHandler) ConvertProposedProduct(ctx context.Context, req *connect.Request[v1.ConvertProposedProductRequest]) (*connect.Response[v1.ConvertProposedProductResponse], error) {
	if err := checkID(req.Msg.ProductId); err != nil {
		return nil, err
	}
	p, err := h.svc.ConvertProposedProduct(ctx, req.Msg.ProductId)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.ConvertProposedProductResponse{Product: toProtoProduct(p, h.images)}), nil
}
