package handler

import (
	"context"
	"strings"

	"connectrpc.com/connect"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// The manager side of an order. IDs are lowercased before they reach
// the service, which compares them with stored IDs in Go.

func (h *GroupBuyHandler) AdjustOrder(ctx context.Context, req *connect.Request[v1.AdjustOrderRequest]) (*connect.Response[v1.AdjustOrderResponse], error) {
	m := req.Msg
	if err := checkIDs([]string{m.GroupBuyId, m.UserId}); err != nil {
		return nil, err
	}
	in := service.AdjustOrderInput{GroupBuyID: strings.ToLower(m.GroupBuyId), UserID: strings.ToLower(m.UserId)}
	for _, it := range m.Items {
		if err := checkID(it.SpecId); err != nil {
			return nil, err
		}
		in.Items = append(in.Items, service.DesiredQuantity{SpecID: strings.ToLower(it.SpecId), Quantity: int(it.Quantity)})
	}
	if c := m.Contact; c != nil {
		platform, _ := fromProtoContactPlatform(c.Platform)
		in.Contact = &service.ContactInput{Platform: platform, Handle: c.Handle, Note: c.Note}
	}
	v, over, err := h.svc.AdjustOrder(ctx, in)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.AdjustOrderResponse{Order: toProtoOrder(h.images, v, forOrderManager), OverLimitSpecIds: over}), nil
}

func (h *GroupBuyHandler) SetOrderPickup(ctx context.Context, req *connect.Request[v1.SetOrderPickupRequest]) (*connect.Response[v1.SetOrderPickupResponse], error) {
	m := req.Msg
	if err := checkID(m.OrderId); err != nil {
		return nil, err
	}
	v, err := h.svc.SetOrderPickup(ctx, service.SetOrderPickupInput{
		OrderID: strings.ToLower(m.OrderId), Pickup: fromProtoPickup(m.Pickup), ExternalURL: m.PickupExternalUrl,
	})
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.SetOrderPickupResponse{Order: toProtoOrder(h.images, v, forOrderManager)}), nil
}

func (h *GroupBuyHandler) AddOrderAdjustment(ctx context.Context, req *connect.Request[v1.AddOrderAdjustmentRequest]) (*connect.Response[v1.AddOrderAdjustmentResponse], error) {
	m := req.Msg
	if err := checkID(m.OrderId); err != nil {
		return nil, err
	}
	v, err := h.svc.AddOrderAdjustment(ctx, strings.ToLower(m.OrderId), m.Label, m.Amount)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.AddOrderAdjustmentResponse{Order: toProtoOrder(h.images, v, forOrderManager)}), nil
}

func (h *GroupBuyHandler) UpdateOrderAdjustment(ctx context.Context, req *connect.Request[v1.UpdateOrderAdjustmentRequest]) (*connect.Response[v1.UpdateOrderAdjustmentResponse], error) {
	m := req.Msg
	if err := checkID(m.AdjustmentId); err != nil {
		return nil, err
	}
	v, err := h.svc.UpdateOrderAdjustment(ctx, strings.ToLower(m.AdjustmentId), m.Label, m.Amount)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.UpdateOrderAdjustmentResponse{Order: toProtoOrder(h.images, v, forOrderManager)}), nil
}

func (h *GroupBuyHandler) DeleteOrderAdjustment(ctx context.Context, req *connect.Request[v1.DeleteOrderAdjustmentRequest]) (*connect.Response[v1.DeleteOrderAdjustmentResponse], error) {
	if err := checkID(req.Msg.AdjustmentId); err != nil {
		return nil, err
	}
	v, err := h.svc.DeleteOrderAdjustment(ctx, strings.ToLower(req.Msg.AdjustmentId))
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.DeleteOrderAdjustmentResponse{Order: toProtoOrder(h.images, v, forOrderManager)}), nil
}

func (h *GroupBuyHandler) AddOrderPayment(ctx context.Context, req *connect.Request[v1.AddOrderPaymentRequest]) (*connect.Response[v1.AddOrderPaymentResponse], error) {
	if err := checkID(req.Msg.OrderId); err != nil {
		return nil, err
	}
	v, err := h.svc.AddOrderPayment(ctx, strings.ToLower(req.Msg.OrderId), fromProtoPaymentInput(req.Msg.Payment))
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.AddOrderPaymentResponse{Order: toProtoOrder(h.images, v, forOrderManager)}), nil
}

func (h *GroupBuyHandler) ConfirmPayment(ctx context.Context, req *connect.Request[v1.ConfirmPaymentRequest]) (*connect.Response[v1.ConfirmPaymentResponse], error) {
	if err := checkID(req.Msg.PaymentId); err != nil {
		return nil, err
	}
	v, err := h.svc.ConfirmPayment(ctx, strings.ToLower(req.Msg.PaymentId), req.Msg.ExpectedAmount)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.ConfirmPaymentResponse{Order: toProtoOrder(h.images, v, forOrderManager)}), nil
}

func (h *GroupBuyHandler) RejectPayment(ctx context.Context, req *connect.Request[v1.RejectPaymentRequest]) (*connect.Response[v1.RejectPaymentResponse], error) {
	if err := checkID(req.Msg.PaymentId); err != nil {
		return nil, err
	}
	v, err := h.svc.RejectPayment(ctx, strings.ToLower(req.Msg.PaymentId), req.Msg.Reason)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.RejectPaymentResponse{Order: toProtoOrder(h.images, v, forOrderManager)}), nil
}

func (h *GroupBuyHandler) GetOrderByPickupCode(ctx context.Context, req *connect.Request[v1.GetOrderByPickupCodeRequest]) (*connect.Response[v1.GetOrderByPickupCodeResponse], error) {
	// The code is a secret string, not an ID: any text is looked up as it is.
	gbID, orderID, err := h.svc.GetOrderByPickupCode(ctx, req.Msg.Code)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.GetOrderByPickupCodeResponse{GroupBuyId: gbID, OrderId: orderID}), nil
}

// fromProtoPickup maps a pickup choice; nil stays nil.
func fromProtoPickup(p *v1.Pickup) *service.PickupInput {
	if p == nil {
		return nil
	}
	return &service.PickupInput{
		Type: groupbuy.PickupType(p.Type), RecipientName: p.RecipientName, RecipientPhone: p.RecipientPhone,
		Address: p.Address, StoreBrand: p.StoreBrand, StoreName: p.StoreName,
	}
}
