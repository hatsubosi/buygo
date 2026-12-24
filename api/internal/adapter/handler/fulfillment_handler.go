package handler

import (
	"context"
	"strings"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// fromProtoOrderItemStatus maps the API enum to the stored status; an
// unknown or unspecified value gives "", which the service rejects.
func fromProtoOrderItemStatus(s v1.OrderItemStatus) groupbuy.OrderItemStatus {
	for d, p := range orderItemStatuses {
		if p == s {
			return d
		}
	}
	return ""
}

// summaryStatusOrder is the order of a summary row's quantities: the item
// statuses as the API enum lists them.
var summaryStatusOrder = []groupbuy.OrderItemStatus{
	groupbuy.OrderItemStatusUnordered,
	groupbuy.OrderItemStatusOrdered,
	groupbuy.OrderItemStatusArrivedOverseas,
	groupbuy.OrderItemStatusShippedOverseas,
	groupbuy.OrderItemStatusArrivedDomestic,
	groupbuy.OrderItemStatusDelivered,
	groupbuy.OrderItemStatusFailed,
}

func (h *GroupBuyHandler) GetSpecSummary(ctx context.Context, req *connect.Request[v1.GetSpecSummaryRequest]) (*connect.Response[v1.GetSpecSummaryResponse], error) {
	if err := checkID(req.Msg.GroupBuyId); err != nil {
		return nil, err
	}
	sum, err := h.svc.GetSpecSummary(ctx, req.Msg.GroupBuyId)
	if err != nil {
		return nil, mapError(err)
	}
	resp := &v1.GetSpecSummaryResponse{
		BuyerCount:           safeIntToInt32(sum.BuyerCount),
		PendingPaymentCount:  safeIntToInt32(sum.PendingPaymentCount),
		PendingProposalCount: safeIntToInt32(sum.PendingProposalCount),
		Rows:                 make([]*v1.SpecSummaryRow, 0, len(sum.Rows)),

		OverseasTrackingNumbers: toProtoTrackingNumbers(sum.OverseasTrackingNumbers),
	}
	for _, r := range sum.Rows {
		row := &v1.SpecSummaryRow{
			ProductId:        r.ProductID,
			ProductName:      r.ProductName,
			SpecId:           r.SpecID,
			SpecName:         r.SpecName,
			IsDefault:        r.IsDefault,
			ProductSortOrder: safeIntToInt32(r.ProductSortOrder),
			SpecSortOrder:    safeIntToInt32(r.SpecSortOrder),
			MemberProposed:   r.MemberProposed,
			Bundle:           r.Bundle,
		}
		if r.MaxQuantity != nil {
			n := safeIntToInt32(*r.MaxQuantity)
			row.MaxQuantity = &n
		}
		for _, st := range summaryStatusOrder {
			if q := r.Quantities[st]; q > 0 {
				row.Quantities = append(row.Quantities, &v1.StatusQuantity{Status: toProtoOrderItemStatus(st), Quantity: safeIntToInt32(q)})
			}
		}
		resp.Rows = append(resp.Rows, row)
	}
	return connect.NewResponse(resp), nil
}

func (h *GroupBuyHandler) PreviewAdvance(ctx context.Context, req *connect.Request[v1.PreviewAdvanceRequest]) (*connect.Response[v1.PreviewAdvanceResponse], error) {
	m := req.Msg
	in, err := advanceInput(m.GroupBuyId, m.FromStatus, m.ToStatus, m.Lines)
	if err != nil {
		return nil, err
	}
	got, err := h.svc.PreviewAdvance(ctx, in)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.PreviewAdvanceResponse{Allocations: toProtoAllocations(got)}), nil
}

func (h *GroupBuyHandler) AdvanceStatus(ctx context.Context, req *connect.Request[v1.AdvanceStatusRequest]) (*connect.Response[v1.AdvanceStatusResponse], error) {
	m := req.Msg
	in, err := advanceInput(m.GroupBuyId, m.FromStatus, m.ToStatus, m.Lines)
	if err != nil {
		return nil, err
	}
	got, err := h.svc.AdvanceStatus(ctx, in)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.AdvanceStatusResponse{Allocations: toProtoAllocations(got)}), nil
}

func advanceInput(groupBuyID string, from, to v1.OrderItemStatus, lines []*v1.SpecQuantity) (service.AdvanceInput, error) {
	if err := checkID(groupBuyID); err != nil {
		return service.AdvanceInput{}, err
	}
	// IDs are compared and echoed back as stored (lowercase): the same
	// spec in two casings is a duplicate, not two specs.
	in := service.AdvanceInput{GroupBuyID: strings.ToLower(groupBuyID), From: fromProtoOrderItemStatus(from), To: fromProtoOrderItemStatus(to)}
	for _, l := range lines {
		if err := checkID(l.SpecId); err != nil {
			return service.AdvanceInput{}, err
		}
		in.Lines = append(in.Lines, service.SpecLine{SpecID: strings.ToLower(l.SpecId), Quantity: int(l.Quantity)})
	}
	return in, nil
}

func toProtoAllocations(as []*groupbuy.Allocation) []*v1.Allocation {
	out := make([]*v1.Allocation, 0, len(as))
	for _, a := range as {
		out = append(out, &v1.Allocation{
			SpecId:       a.SpecID,
			OrderId:      a.OrderID,
			User:         toProtoUserRef(a.User),
			Quantity:     safeIntToInt32(a.Quantity),
			Split:        a.Split,
			LeftBehind:   safeIntToInt32(a.LeftBehind),
			OrderedAt:    timestamppb.New(a.OrderedAt),
			ItemQuantity: safeIntToInt32(a.ItemQuantity),
		})
	}
	return out
}

func (h *GroupBuyHandler) FailSpecItems(ctx context.Context, req *connect.Request[v1.FailSpecItemsRequest]) (*connect.Response[v1.FailSpecItemsResponse], error) {
	m := req.Msg
	in, err := advanceInput(m.GroupBuyId, m.FromStatus, v1.OrderItemStatus_ORDER_ITEM_STATUS_FAILED, m.Lines)
	if err != nil {
		return nil, err
	}
	got, err := h.svc.FailSpecItems(ctx, in.GroupBuyID, in.From, in.Lines)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.FailSpecItemsResponse{Allocations: toProtoAllocations(got)}), nil
}

func (h *GroupBuyHandler) FailOrderItem(ctx context.Context, req *connect.Request[v1.FailOrderItemRequest]) (*connect.Response[v1.FailOrderItemResponse], error) {
	m := req.Msg
	if err := checkID(m.OrderItemId); err != nil {
		return nil, err
	}
	var quantity *int
	if m.Quantity != nil {
		n := int(*m.Quantity)
		quantity = &n
	}
	v, err := h.svc.FailOrderItem(ctx, strings.ToLower(m.OrderItemId), quantity)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.FailOrderItemResponse{Order: toProtoOrder(h.images, v, forOrderManager)}), nil
}

func (h *GroupBuyHandler) ListGroupBuyOrders(ctx context.Context, req *connect.Request[v1.ListGroupBuyOrdersRequest]) (*connect.Response[v1.ListGroupBuyOrdersResponse], error) {
	m := req.Msg
	if err := checkID(m.GroupBuyId); err != nil {
		return nil, err
	}
	limit, offset, err := pageOf(m.Page)
	if err != nil {
		return nil, err
	}
	got, err := h.svc.ListGroupBuyOrders(ctx, service.ListOrdersInput{
		GroupBuyID: strings.ToLower(m.GroupBuyId), Filter: groupbuy.OrderFilter(m.Filter),
		Query: m.Query, Limit: limit, Offset: offset,
	})
	if err != nil {
		return nil, mapError(err)
	}
	orders := make([]*v1.Order, 0, len(got.Orders))
	for _, v := range got.Orders {
		orders = append(orders, toProtoOrder(h.images, v, forOrderManager))
	}
	counts := make(map[int32]int32, len(got.FilterCounts))
	for f, n := range got.FilterCounts {
		counts[safeIntToInt32(f)] = safeIntToInt32(n)
	}
	return connect.NewResponse(&v1.ListGroupBuyOrdersResponse{
		Orders: orders, PageInfo: &v1.PageInfo{Total: safeIntToInt32(got.Total)}, FilterCounts: counts,
		PaymentTotals: toProtoPaymentTotals(got.PaymentTotals),
	}), nil
}

// toProtoPaymentTotals is the money totals of a group buy or an event (PY-15).
func toProtoPaymentTotals(t payment.Tally) *v1.PaymentTotals {
	return &v1.PaymentTotals{
		PendingCount: safeIntToInt32(t.PendingCount), PendingAmount: t.PendingAmount,
		ConfirmedAmount: t.ConfirmedAmount,
		UnpaidCount:     safeIntToInt32(t.UnpaidCount), UnpaidAmount: t.UnpaidAmount,
		OverpaidCount: safeIntToInt32(t.OverpaidCount), OverpaidAmount: t.OverpaidAmount,
		PayableTotal: t.PayableTotal,
	}
}

func (h *GroupBuyHandler) GetOrder(ctx context.Context, req *connect.Request[v1.GetOrderRequest]) (*connect.Response[v1.GetOrderResponse], error) {
	if err := checkID(req.Msg.OrderId); err != nil {
		return nil, err
	}
	v, err := h.svc.GetOrder(ctx, strings.ToLower(req.Msg.OrderId))
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.GetOrderResponse{Order: toProtoOrder(h.images, v, forOrderManager)}), nil
}

func (h *GroupBuyHandler) MarkOrderDelivered(ctx context.Context, req *connect.Request[v1.MarkOrderDeliveredRequest]) (*connect.Response[v1.MarkOrderDeliveredResponse], error) {
	m := req.Msg
	if err := checkID(m.OrderId); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(m.OrderItemIds))
	for _, id := range m.OrderItemIds {
		if err := checkID(id); err != nil {
			return nil, err
		}
		ids = append(ids, strings.ToLower(id))
	}
	v, err := h.svc.MarkOrderDelivered(ctx, strings.ToLower(m.OrderId), ids)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.MarkOrderDeliveredResponse{Order: toProtoOrder(h.images, v, forOrderManager)}), nil
}
