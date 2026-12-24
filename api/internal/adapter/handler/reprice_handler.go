package handler

import (
	"context"
	"strings"

	"connectrpc.com/connect"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
)

func (h *GroupBuyHandler) RepriceOrders(ctx context.Context, req *connect.Request[v1.RepriceOrdersRequest]) (*connect.Response[v1.RepriceOrdersResponse], error) {
	if err := checkID(req.Msg.GroupBuyId); err != nil {
		return nil, err
	}
	r, err := h.svc.RepriceOrders(ctx, strings.ToLower(req.Msg.GroupBuyId), req.Msg.DryRun)
	if err != nil {
		return nil, mapError(err)
	}
	out := &v1.RepriceOrdersResponse{
		Rows:          make([]*v1.RepriceRow, len(r.Rows)),
		Written:       r.Written,
		OldGoodsTotal: r.OldGoodsTotal,
		NewGoodsTotal: r.NewGoodsTotal,

		OldProxyFeeTotal: r.OldProxyFeeTotal,
		NewProxyFeeTotal: r.NewProxyFeeTotal,
	}
	for i, row := range r.Rows {
		out.Rows[i] = &v1.RepriceRow{
			OrderId:         row.OrderID,
			User:            toProtoUserRef(row.User),
			OldPayable:      row.OldPayable,
			NewPayable:      row.NewPayable,
			ConfirmedAmount: row.Confirmed,
			NewDifference:   row.NewDifference,
			PendingAmount:   row.Pending,
			PayableChange:   row.PayableChange,
		}
	}
	return connect.NewResponse(out), nil
}

func (h *GroupBuyHandler) GetProfitSummary(ctx context.Context, req *connect.Request[v1.GetProfitSummaryRequest]) (*connect.Response[v1.GetProfitSummaryResponse], error) {
	if err := checkID(req.Msg.GroupBuyId); err != nil {
		return nil, err
	}
	v, err := h.svc.GetProfitSummary(ctx, strings.ToLower(req.Msg.GroupBuyId))
	if err != nil {
		return nil, mapError(err)
	}
	s := v.Summary
	out := &v1.GetProfitSummaryResponse{
		GoodsRevenue:      s.GoodsRevenue,
		ProxyFeeRevenue:   s.ProxyFeeRevenue,
		ShareRevenue:      s.ShareRevenue,
		Adjustments:       s.Adjustments,
		Revenue:           s.Revenue,
		GoodsCost:         s.GoodsCost,
		OtherCosts:        s.OtherCosts,
		Costs:             make([]*v1.Cost, len(v.Costs)),
		Cost:              s.Cost,
		Profit:            s.Profit,
		ShippingCollected: s.ShippingCollected,
		ConfirmedPayments: s.ConfirmedPayments,
		RateUsed:          s.RateUsed.String(),
		UsedQuoteRate:     s.UsedQuoteRate,
	}
	for i, c := range v.Costs {
		out.Costs[i] = toProtoCost(c)
	}
	return connect.NewResponse(out), nil
}
