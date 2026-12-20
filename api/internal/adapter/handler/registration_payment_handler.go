package handler

import (
	"context"
	"strings"

	"connectrpc.com/connect"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
)

// The registrant's payment RPCs return the registration as its registrant
// sees it, check-in code included; the managers' as a manager sees it
// (QR-01).

func (h *EventHandler) AddMyRegistrationPayment(ctx context.Context, req *connect.Request[v1.AddMyRegistrationPaymentRequest]) (*connect.Response[v1.AddMyRegistrationPaymentResponse], error) {
	if err := checkID(req.Msg.RegistrationId); err != nil {
		return nil, err
	}
	v, err := h.svc.AddMyRegistrationPayment(ctx, strings.ToLower(req.Msg.RegistrationId), fromProtoPaymentInput(req.Msg.Payment))
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.AddMyRegistrationPaymentResponse{Registration: toProtoRegistration(h.images, v, forRegistrant)}), nil
}

func (h *EventHandler) UpdateMyRegistrationPayment(ctx context.Context, req *connect.Request[v1.UpdateMyRegistrationPaymentRequest]) (*connect.Response[v1.UpdateMyRegistrationPaymentResponse], error) {
	if err := checkID(req.Msg.PaymentId); err != nil {
		return nil, err
	}
	v, err := h.svc.UpdateMyRegistrationPayment(ctx, strings.ToLower(req.Msg.PaymentId), fromProtoPaymentInput(req.Msg.Payment))
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.UpdateMyRegistrationPaymentResponse{Registration: toProtoRegistration(h.images, v, forRegistrant)}), nil
}

func (h *EventHandler) DeleteMyRegistrationPayment(ctx context.Context, req *connect.Request[v1.DeleteMyRegistrationPaymentRequest]) (*connect.Response[v1.DeleteMyRegistrationPaymentResponse], error) {
	if err := checkID(req.Msg.PaymentId); err != nil {
		return nil, err
	}
	v, err := h.svc.DeleteMyRegistrationPayment(ctx, strings.ToLower(req.Msg.PaymentId))
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.DeleteMyRegistrationPaymentResponse{Registration: toProtoRegistration(h.images, v, forRegistrant)}), nil
}

func (h *EventHandler) AddRegistrationPayment(ctx context.Context, req *connect.Request[v1.AddRegistrationPaymentRequest]) (*connect.Response[v1.AddRegistrationPaymentResponse], error) {
	if err := checkID(req.Msg.RegistrationId); err != nil {
		return nil, err
	}
	v, err := h.svc.AddRegistrationPayment(ctx, strings.ToLower(req.Msg.RegistrationId), fromProtoPaymentInput(req.Msg.Payment))
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.AddRegistrationPaymentResponse{Registration: toProtoRegistration(h.images, v, forManager)}), nil
}

func (h *EventHandler) ConfirmRegistrationPayment(ctx context.Context, req *connect.Request[v1.ConfirmRegistrationPaymentRequest]) (*connect.Response[v1.ConfirmRegistrationPaymentResponse], error) {
	if err := checkID(req.Msg.PaymentId); err != nil {
		return nil, err
	}
	v, err := h.svc.ConfirmRegistrationPayment(ctx, strings.ToLower(req.Msg.PaymentId), req.Msg.ExpectedAmount)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.ConfirmRegistrationPaymentResponse{Registration: toProtoRegistration(h.images, v, forManager)}), nil
}

func (h *EventHandler) RejectRegistrationPayment(ctx context.Context, req *connect.Request[v1.RejectRegistrationPaymentRequest]) (*connect.Response[v1.RejectRegistrationPaymentResponse], error) {
	if err := checkID(req.Msg.PaymentId); err != nil {
		return nil, err
	}
	v, err := h.svc.RejectRegistrationPayment(ctx, strings.ToLower(req.Msg.PaymentId), req.Msg.Reason)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.RejectRegistrationPaymentResponse{Registration: toProtoRegistration(h.images, v, forManager)}), nil
}
