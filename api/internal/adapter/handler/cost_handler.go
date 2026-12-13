package handler

import (
	"context"
	"strings"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// Costs and their sharing (4-6, A-9). IDs are lowercased before they reach
// the service.

var costKinds = map[v1.CostKind]groupbuy.CostKind{
	v1.CostKind_COST_KIND_OVERSEAS_SHIPPING:      groupbuy.CostKindOverseasShipping,
	v1.CostKind_COST_KIND_INTERNATIONAL_SHIPPING: groupbuy.CostKindInternationalShipping,
	v1.CostKind_COST_KIND_CUSTOMS:                groupbuy.CostKindCustoms,
	v1.CostKind_COST_KIND_OTHER:                  groupbuy.CostKindOther,
}

var splitMethods = map[v1.SplitMethod]groupbuy.SplitMethod{
	v1.SplitMethod_SPLIT_METHOD_BY_AMOUNT:   groupbuy.SplitByAmount,
	v1.SplitMethod_SPLIT_METHOD_PER_HEAD:    groupbuy.SplitPerHead,
	v1.SplitMethod_SPLIT_METHOD_BY_QUANTITY: groupbuy.SplitByQuantity,
}

// fromProtoCostInput maps a cost input; an unknown kind or split method
// becomes one the domain rejects, unspecified split method the default.
func fromProtoCostInput(in *v1.CostInput) groupbuy.CostInput {
	if in == nil {
		return groupbuy.CostInput{}
	}
	out := groupbuy.CostInput{Kind: costKinds[in.Kind], Name: in.Name, Amount: in.Amount, Currency: in.Currency, Shared: in.Shared}
	if in.SplitMethod != v1.SplitMethod_SPLIT_METHOD_UNSPECIFIED {
		out.SplitMethod = splitMethods[in.SplitMethod]
		if out.SplitMethod == "" {
			out.SplitMethod = "unknown"
		}
	}
	return out
}

func toProtoCostShares(shares []*groupbuy.CostShare) []*v1.CostShare {
	out := make([]*v1.CostShare, 0, len(shares))
	for _, s := range shares {
		out = append(out, &v1.CostShare{OrderId: s.OrderID, User: toProtoUserRef(s.User), Amount: s.Amount})
	}
	return out
}

func toProtoCost(v *service.CostView) *v1.Cost {
	c := v.Cost
	out := &v1.Cost{
		Id: c.ID, Name: c.Name, Amount: c.Amount.String(), Currency: c.Currency, Shared: c.Shared,
		AmountTwd: v.AmountTWD, ConfirmedShares: toProtoCostShares(c.ConfirmedShares),
		ConfirmedSharesTotal: groupbuy.SharesTotal(c.ConfirmedShares),
	}
	for k, d := range costKinds {
		if d == c.Kind {
			out.Kind = k
		}
	}
	for k, d := range splitMethods {
		if d == c.SplitMethod {
			out.SplitMethod = k
		}
	}
	if c.ShareConfirmedAt != nil {
		out.ShareConfirmedAt = timestamppb.New(*c.ShareConfirmedAt)
	}
	return out
}

func (h *GroupBuyHandler) ListCosts(ctx context.Context, req *connect.Request[v1.ListCostsRequest]) (*connect.Response[v1.ListCostsResponse], error) {
	if err := checkID(req.Msg.GroupBuyId); err != nil {
		return nil, err
	}
	limit, offset, err := pageOf(req.Msg.Page)
	if err != nil {
		return nil, err
	}
	costs, total, err := h.svc.ListCosts(ctx, strings.ToLower(req.Msg.GroupBuyId), limit, offset)
	if err != nil {
		return nil, mapError(err)
	}
	out := &v1.ListCostsResponse{Costs: make([]*v1.Cost, 0, len(costs)), PageInfo: &v1.PageInfo{Total: safeIntToInt32(total)}}
	for _, c := range costs {
		out.Costs = append(out.Costs, toProtoCost(c))
	}
	return connect.NewResponse(out), nil
}

func (h *GroupBuyHandler) AddCost(ctx context.Context, req *connect.Request[v1.AddCostRequest]) (*connect.Response[v1.AddCostResponse], error) {
	if err := checkID(req.Msg.GroupBuyId); err != nil {
		return nil, err
	}
	v, err := h.svc.AddCost(ctx, strings.ToLower(req.Msg.GroupBuyId), fromProtoCostInput(req.Msg.Cost))
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.AddCostResponse{Cost: toProtoCost(v)}), nil
}

func (h *GroupBuyHandler) UpdateCost(ctx context.Context, req *connect.Request[v1.UpdateCostRequest]) (*connect.Response[v1.UpdateCostResponse], error) {
	if err := checkID(req.Msg.CostId); err != nil {
		return nil, err
	}
	v, err := h.svc.UpdateCost(ctx, strings.ToLower(req.Msg.CostId), fromProtoCostInput(req.Msg.Cost))
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.UpdateCostResponse{Cost: toProtoCost(v)}), nil
}

func (h *GroupBuyHandler) DeleteCost(ctx context.Context, req *connect.Request[v1.DeleteCostRequest]) (*connect.Response[v1.DeleteCostResponse], error) {
	if err := checkID(req.Msg.CostId); err != nil {
		return nil, err
	}
	if err := h.svc.DeleteCost(ctx, strings.ToLower(req.Msg.CostId)); err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.DeleteCostResponse{}), nil
}

func (h *GroupBuyHandler) PreviewCostShare(ctx context.Context, req *connect.Request[v1.PreviewCostShareRequest]) (*connect.Response[v1.PreviewCostShareResponse], error) {
	if err := checkID(req.Msg.CostId); err != nil {
		return nil, err
	}
	p, err := h.svc.PreviewCostShare(ctx, strings.ToLower(req.Msg.CostId))
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.PreviewCostShareResponse{
		AmountTwd: p.AmountTWD, Shares: toProtoCostShares(p.Shares), SharesTotal: p.SharesTotal,
	}), nil
}

func (h *GroupBuyHandler) ConfirmCostShare(ctx context.Context, req *connect.Request[v1.ConfirmCostShareRequest]) (*connect.Response[v1.ConfirmCostShareResponse], error) {
	if err := checkID(req.Msg.CostId); err != nil {
		return nil, err
	}
	v, err := h.svc.ConfirmCostShare(ctx, strings.ToLower(req.Msg.CostId))
	if err != nil {
		return nil, mapError(err)
	}
	c := toProtoCost(v)
	return connect.NewResponse(&v1.ConfirmCostShareResponse{Cost: c, Shares: c.ConfirmedShares}), nil
}

func (h *GroupBuyHandler) UnconfirmCostShare(ctx context.Context, req *connect.Request[v1.UnconfirmCostShareRequest]) (*connect.Response[v1.UnconfirmCostShareResponse], error) {
	if err := checkID(req.Msg.CostId); err != nil {
		return nil, err
	}
	v, err := h.svc.UnconfirmCostShare(ctx, strings.ToLower(req.Msg.CostId))
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.UnconfirmCostShareResponse{Cost: toProtoCost(v)}), nil
}
