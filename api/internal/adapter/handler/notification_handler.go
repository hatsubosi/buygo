package handler

import (
	"context"
	"errors"

	"connectrpc.com/connect"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/service"
)

var errNoAddresses = connect.NewError(connect.CodeUnimplemented, errors.New("notifications are not served"))

// protoMe is toProtoMe with the pending address and whether mail is sent.
func (h *UserHandler) protoMe(ctx context.Context, me *service.Me) (*v1.Me, error) {
	out := toProtoMe(me)
	if out == nil || h.addresses == nil {
		return out, nil
	}
	a, err := h.addresses.Of(ctx, me.User.ID)
	if err != nil {
		return nil, err
	}
	out.PendingEmail, out.MailEnabled = a.Pending, a.MailEnabled
	return out, nil
}

// freshMe reads the caller's account after a change.
func (h *UserHandler) freshMe(ctx context.Context) (*v1.Me, error) {
	me, err := h.svc.GetMe(ctx)
	if err != nil {
		return nil, err
	}
	return h.protoMe(ctx, me)
}

func (h *UserHandler) RequestEmailConfirmation(ctx context.Context, req *connect.Request[v1.RequestEmailConfirmationRequest]) (*connect.Response[v1.RequestEmailConfirmationResponse], error) {
	if h.addresses == nil {
		return nil, errNoAddresses
	}
	if err := h.addresses.RequestConfirmation(ctx, req.Msg.Email); err != nil {
		return nil, mapError(err)
	}
	me, err := h.freshMe(ctx)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.RequestEmailConfirmationResponse{Me: me}), nil
}

func (h *UserHandler) ConfirmEmail(ctx context.Context, req *connect.Request[v1.ConfirmEmailRequest]) (*connect.Response[v1.ConfirmEmailResponse], error) {
	if h.addresses == nil {
		return nil, errNoAddresses
	}
	if err := h.addresses.Confirm(ctx, req.Msg.Token); err != nil {
		return nil, mapError(err)
	}
	me, err := h.freshMe(ctx)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.ConfirmEmailResponse{Me: me}), nil
}

func (h *UserHandler) UpdateNotificationSettings(ctx context.Context, req *connect.Request[v1.UpdateNotificationSettingsRequest]) (*connect.Response[v1.UpdateNotificationSettingsResponse], error) {
	if h.addresses == nil {
		return nil, errNoAddresses
	}
	if err := h.addresses.SetSwitches(ctx, req.Msg.NotifyActivity, req.Msg.NotifyDeadline); err != nil {
		return nil, mapError(err)
	}
	me, err := h.freshMe(ctx)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.UpdateNotificationSettingsResponse{Me: me}), nil
}

func (h *UserHandler) TurnOffNotifications(ctx context.Context, req *connect.Request[v1.TurnOffNotificationsRequest]) (*connect.Response[v1.TurnOffNotificationsResponse], error) {
	if h.addresses == nil {
		return nil, errNoAddresses
	}
	class := map[v1.NotificationClass]notify.Class{
		v1.NotificationClass_NOTIFICATION_CLASS_ACTIVITY: notify.ClassActivity,
		v1.NotificationClass_NOTIFICATION_CLASS_DEADLINE: notify.ClassDeadline,
	}[req.Msg.NotificationClass]
	if err := h.addresses.TurnOff(ctx, req.Msg.Token, class); err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.TurnOffNotificationsResponse{}), nil
}
