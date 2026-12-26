package handler

import (
	"context"
	"strings"

	"connectrpc.com/connect"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/gen/buygo/v1/buygov1connect"
	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/service"
)

type EventHandler struct {
	svc    service.EventServiceInterface
	images image.PublicBase
}

// NewEventHandler serves the event RPCs; images is where uploaded images
// are shown from.
func NewEventHandler(svc service.EventServiceInterface, images image.PublicBase) *EventHandler {
	return &EventHandler{svc: svc, images: images}
}

var _ buygov1connect.EventServiceHandler = (*EventHandler)(nil)

func (h *EventHandler) CreateEvent(ctx context.Context, req *connect.Request[v1.CreateEventRequest]) (*connect.Response[v1.CreateEventResponse], error) {
	v, err := h.svc.CreateEvent(ctx, fromProtoEventInput(req.Msg.Settings, req.Msg.Items, req.Msg.Discounts))
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.CreateEventResponse{
		Event: toProtoEvent(v, h.images), Items: toProtoEventItems(v.Event.Items), Discounts: toProtoEventDiscounts(v.Event.Discounts),
	}), nil
}

func (h *EventHandler) GetEvent(ctx context.Context, req *connect.Request[v1.GetEventRequest]) (*connect.Response[v1.GetEventResponse], error) {
	if err := checkID(req.Msg.Id); err != nil {
		return nil, err
	}
	v, err := h.svc.GetEvent(ctx, req.Msg.Id)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.GetEventResponse{
		Event: toProtoEvent(v, h.images), Items: toProtoEventItems(v.Event.Items), Discounts: toProtoEventDiscounts(v.Event.Discounts),
	}), nil
}

func (h *EventHandler) eventsOf(views []*service.EventView) []*v1.Event {
	out := make([]*v1.Event, 0, len(views))
	for _, v := range views {
		out = append(out, toProtoEvent(v, h.images))
	}
	return out
}

func (h *EventHandler) ListEvents(ctx context.Context, req *connect.Request[v1.ListEventsRequest]) (*connect.Response[v1.ListEventsResponse], error) {
	limit, offset, err := pageOf(req.Msg.Page)
	if err != nil {
		return nil, err
	}
	views, total, err := h.svc.ListEvents(ctx, limit, offset)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.ListEventsResponse{Events: h.eventsOf(views), PageInfo: &v1.PageInfo{Total: safeIntToInt32(total)}}), nil
}

func (h *EventHandler) ListManagerEvents(ctx context.Context, req *connect.Request[v1.ListManagerEventsRequest]) (*connect.Response[v1.ListManagerEventsResponse], error) {
	limit, offset, err := pageOf(req.Msg.Page)
	if err != nil {
		return nil, err
	}
	views, total, err := h.svc.ListManagerEvents(ctx, req.Msg.IncludeArchived, limit, offset)
	if err != nil {
		return nil, mapError(err)
	}
	out := make([]*v1.ManagerEvent, 0, len(views))
	for _, v := range views {
		out = append(out, &v1.ManagerEvent{
			Event:               toProtoEvent(&v.EventView, h.images),
			RegistrationCount:   safeIntToInt32(v.RegistrationCount),
			PendingPaymentCount: safeIntToInt32(v.PendingPaymentCount),
			ItemsBelowMinimum:   v.ItemsBelowMinimum,
		})
	}
	return connect.NewResponse(&v1.ListManagerEventsResponse{Events: out, PageInfo: &v1.PageInfo{Total: safeIntToInt32(total)}}), nil
}

func (h *EventHandler) ListAllEvents(ctx context.Context, req *connect.Request[v1.ListAllEventsRequest]) (*connect.Response[v1.ListAllEventsResponse], error) {
	limit, offset, err := pageOf(req.Msg.Page)
	if err != nil {
		return nil, err
	}
	views, total, err := h.svc.ListAllEvents(ctx, req.Msg.Query, limit, offset)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.ListAllEventsResponse{Events: h.eventsOf(views), PageInfo: &v1.PageInfo{Total: safeIntToInt32(total)}}), nil
}

func (h *EventHandler) UpdateEvent(ctx context.Context, req *connect.Request[v1.UpdateEventRequest]) (*connect.Response[v1.UpdateEventResponse], error) {
	if err := checkID(req.Msg.Id); err != nil {
		return nil, err
	}
	for _, it := range req.Msg.Items {
		// A malformed item ID is not an item of this event (AZ-01).
		if it != nil && it.Id != "" {
			if err := checkID(it.Id); err != nil {
				return nil, err
			}
		}
	}
	v, err := h.svc.UpdateEvent(ctx, req.Msg.Id, fromProtoEventInput(req.Msg.Settings, req.Msg.Items, req.Msg.Discounts))
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.UpdateEventResponse{
		Event: toProtoEvent(v, h.images), Items: toProtoEventItems(v.Event.Items), Discounts: toProtoEventDiscounts(v.Event.Discounts),
	}), nil
}

func (h *EventHandler) SetEventDiscordWebhook(ctx context.Context, req *connect.Request[v1.SetEventDiscordWebhookRequest]) (*connect.Response[v1.SetEventDiscordWebhookResponse], error) {
	if err := checkID(req.Msg.Id); err != nil {
		return nil, err
	}
	v, err := h.svc.SetDiscordWebhook(ctx, req.Msg.Id, req.Msg.WebhookUrl)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.SetEventDiscordWebhookResponse{Event: toProtoEvent(v, h.images)}), nil
}

func (h *EventHandler) SendEventDiscordTest(ctx context.Context, req *connect.Request[v1.SendEventDiscordTestRequest]) (*connect.Response[v1.SendEventDiscordTestResponse], error) {
	if err := checkID(req.Msg.Id); err != nil {
		return nil, err
	}
	v, err := h.svc.SendDiscordTest(ctx, req.Msg.Id)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.SendEventDiscordTestResponse{Event: toProtoEvent(v, h.images)}), nil
}

func (h *EventHandler) UpdateEventStatus(ctx context.Context, req *connect.Request[v1.UpdateEventStatusRequest]) (*connect.Response[v1.UpdateEventStatusResponse], error) {
	if err := checkID(req.Msg.Id); err != nil {
		return nil, err
	}
	v, err := h.svc.UpdateEventStatus(ctx, req.Msg.Id, fromProtoLifecycleStatus(req.Msg.Status), toTime(req.Msg.NewDeadline), req.Msg.ClearDeadline)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.UpdateEventStatusResponse{Event: toProtoEvent(v, h.images)}), nil
}

func (h *EventHandler) DeleteEvent(ctx context.Context, req *connect.Request[v1.DeleteEventRequest]) (*connect.Response[v1.DeleteEventResponse], error) {
	if err := checkID(req.Msg.Id); err != nil {
		return nil, err
	}
	if err := h.svc.DeleteEvent(ctx, req.Msg.Id); err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.DeleteEventResponse{}), nil
}

func (h *EventHandler) TransferEvent(ctx context.Context, req *connect.Request[v1.TransferEventRequest]) (*connect.Response[v1.TransferEventResponse], error) {
	if err := checkID(req.Msg.Id); err != nil {
		return nil, err
	}
	if err := checkID(req.Msg.NewCreatorUserId); err != nil {
		return nil, err
	}
	v, err := h.svc.TransferEvent(ctx, req.Msg.Id, req.Msg.NewCreatorUserId)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.TransferEventResponse{Event: toProtoEvent(v, h.images)}), nil
}

func (h *EventHandler) CreateEventManagerInvite(ctx context.Context, req *connect.Request[v1.CreateEventManagerInviteRequest]) (*connect.Response[v1.CreateEventManagerInviteResponse], error) {
	if err := checkID(req.Msg.EventId); err != nil {
		return nil, err
	}
	inv, token, err := h.svc.CreateEventManagerInvite(ctx, req.Msg.EventId, toTime(req.Msg.ExpiresAt))
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.CreateEventManagerInviteResponse{Invite: toProtoManagerInvite(inv), Token: token}), nil
}

func (h *EventHandler) RevokeEventManagerInvite(ctx context.Context, req *connect.Request[v1.RevokeEventManagerInviteRequest]) (*connect.Response[v1.RevokeEventManagerInviteResponse], error) {
	if err := checkID(req.Msg.InviteId); err != nil {
		return nil, err
	}
	if err := h.svc.RevokeEventManagerInvite(ctx, req.Msg.InviteId); err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.RevokeEventManagerInviteResponse{}), nil
}

func (h *EventHandler) RemoveEventManager(ctx context.Context, req *connect.Request[v1.RemoveEventManagerRequest]) (*connect.Response[v1.RemoveEventManagerResponse], error) {
	if err := checkID(req.Msg.EventId); err != nil {
		return nil, err
	}
	if err := checkID(req.Msg.UserId); err != nil {
		return nil, err
	}
	if err := h.svc.RemoveEventManager(ctx, req.Msg.EventId, req.Msg.UserId); err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.RemoveEventManagerResponse{}), nil
}

func (h *EventHandler) AddEventManagersFromFavorites(ctx context.Context, req *connect.Request[v1.AddEventManagersFromFavoritesRequest]) (*connect.Response[v1.AddEventManagersFromFavoritesResponse], error) {
	if err := checkID(req.Msg.EventId); err != nil {
		return nil, err
	}
	// A malformed ID is not on anyone's list: NotFound, like an unknown one.
	if err := checkIDs(req.Msg.UserIds); err != nil {
		return nil, err
	}
	managers, err := h.svc.AddEventManagersFromFavorites(ctx, req.Msg.EventId, req.Msg.UserIds)
	if err != nil {
		return nil, mapError(err)
	}
	out := &v1.AddEventManagersFromFavoritesResponse{}
	for _, m := range managers {
		out.Managers = append(out.Managers, toProtoUserRef(m))
	}
	return connect.NewResponse(out), nil
}

func (h *EventHandler) RemindUnpaidEvent(ctx context.Context, req *connect.Request[v1.RemindUnpaidEventRequest]) (*connect.Response[v1.RemindUnpaidEventResponse], error) {
	if err := checkID(req.Msg.EventId); err != nil {
		return nil, err
	}
	n, err := h.svc.RemindUnpaidEvent(ctx, strings.ToLower(req.Msg.EventId))
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.RemindUnpaidEventResponse{RecipientCount: safeIntToInt32(n)}), nil
}
