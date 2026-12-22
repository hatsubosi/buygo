package handler

import (
	"context"
	"strings"

	"connectrpc.com/connect"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// The registrations as the people who run the event see them: no check-in
// code, who recorded attendance (QR-01, A-14b).

func (h *EventHandler) ListEventRegistrations(ctx context.Context, req *connect.Request[v1.ListEventRegistrationsRequest]) (*connect.Response[v1.ListEventRegistrationsResponse], error) {
	m := req.Msg
	if err := checkID(m.EventId); err != nil {
		return nil, err
	}
	if m.EventItemId != "" {
		if err := checkID(m.EventItemId); err != nil {
			return nil, err
		}
	}
	limit, offset, err := pageOf(m.Page)
	if err != nil {
		return nil, err
	}
	list, err := h.svc.ListEventRegistrations(ctx, service.ListRegistrationsInput{
		EventID: strings.ToLower(m.EventId), EventItemID: strings.ToLower(m.EventItemId), Query: m.Query,
		NotFullyPaidOnly: m.NotFullyPaidOnly, NotFullyAttendedOnly: m.NotFullyAttendedOnly,
		PaymentPendingOnly: m.PaymentPendingOnly, OverpaidOnly: m.OverpaidOnly,
		Limit: limit, Offset: offset,
	})
	if err != nil {
		return nil, mapError(err)
	}
	out := &v1.ListEventRegistrationsResponse{
		PageInfo:              &v1.PageInfo{Total: safeIntToInt32(list.Total)},
		TotalCount:            safeIntToInt32(list.TotalCount),
		NotFullyPaidCount:     safeIntToInt32(list.NotFullyPaidCount),
		NotFullyAttendedCount: safeIntToInt32(list.NotFullyAttendedCount),
		PaymentPendingCount:   safeIntToInt32(list.PaymentPendingCount),
		OverpaidCount:         safeIntToInt32(list.OverpaidCount),
		PaymentTotals:         toProtoPaymentTotals(list.PaymentTotals),
	}
	for _, v := range list.Registrations {
		out.Registrations = append(out.Registrations, toProtoRegistration(h.images, v, forManager))
	}
	for _, a := range list.Attendance {
		out.Attendance = append(out.Attendance, &v1.ItemAttendance{
			EventItemId: a.EventItemID, ItemName: a.ItemName,
			RegistrationCount:  safeIntToInt32(a.RegistrationCount),
			RegisteredQuantity: safeIntToInt32(a.RegisteredQuantity),
			AttendedQuantity:   safeIntToInt32(a.AttendedQuantity),
		})
	}
	return connect.NewResponse(out), nil
}

func (h *EventHandler) AdjustRegistration(ctx context.Context, req *connect.Request[v1.AdjustRegistrationRequest]) (*connect.Response[v1.AdjustRegistrationResponse], error) {
	m := req.Msg
	if err := checkID(m.EventId); err != nil {
		return nil, err
	}
	if err := checkID(m.UserId); err != nil {
		return nil, err
	}
	in := service.AdjustRegistrationInput{EventID: strings.ToLower(m.EventId), UserID: strings.ToLower(m.UserId)}
	for _, it := range m.Items {
		// A malformed item ID is not an item of this event (AZ-01).
		if err := checkID(it.EventItemId); err != nil {
			return nil, err
		}
		in.Items = append(in.Items, service.RegistrationItemInput{EventItemID: strings.ToLower(it.EventItemId), Quantity: int(it.Quantity)})
	}
	if c := m.Contact; c != nil {
		platform, _ := fromProtoContactPlatform(c.Platform)
		in.Contact = &service.ContactInput{Platform: platform, Handle: c.Handle, Note: c.Note}
	}
	v, err := h.svc.AdjustRegistration(ctx, in)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.AdjustRegistrationResponse{Registration: toProtoRegistration(h.images, v, forManager)}), nil
}

// walkInItems reads a walk-in request's items; a malformed item ID is not an
// item of the event (AZ-01).
func walkInItems(list []*v1.RegistrationItemInput) ([]service.RegistrationItemInput, error) {
	out := make([]service.RegistrationItemInput, 0, len(list))
	for _, it := range list {
		if err := checkID(it.EventItemId); err != nil {
			return nil, err
		}
		out = append(out, service.RegistrationItemInput{EventItemID: strings.ToLower(it.EventItemId), Quantity: int(it.Quantity)})
	}
	return out, nil
}

func (h *EventHandler) AddWalkInRegistration(ctx context.Context, req *connect.Request[v1.AddWalkInRegistrationRequest]) (*connect.Response[v1.AddWalkInRegistrationResponse], error) {
	m := req.Msg
	if err := checkID(m.EventId); err != nil {
		return nil, err
	}
	items, err := walkInItems(m.Items)
	if err != nil {
		return nil, err
	}
	v, err := h.svc.AddWalkInRegistration(ctx, strings.ToLower(m.EventId), service.WalkInInput{Name: m.Name, Items: items, Note: m.Note})
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.AddWalkInRegistrationResponse{Registration: toProtoRegistration(h.images, v, forManager)}), nil
}

func (h *EventHandler) UpdateWalkInRegistration(ctx context.Context, req *connect.Request[v1.UpdateWalkInRegistrationRequest]) (*connect.Response[v1.UpdateWalkInRegistrationResponse], error) {
	m := req.Msg
	if err := checkID(m.RegistrationId); err != nil {
		return nil, err
	}
	items, err := walkInItems(m.Items)
	if err != nil {
		return nil, err
	}
	v, err := h.svc.UpdateWalkInRegistration(ctx, strings.ToLower(m.RegistrationId), service.WalkInInput{Name: m.Name, Items: items, Note: m.Note})
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.UpdateWalkInRegistrationResponse{Registration: toProtoRegistration(h.images, v, forManager)}), nil
}

func (h *EventHandler) RemoveRegistration(ctx context.Context, req *connect.Request[v1.RemoveRegistrationRequest]) (*connect.Response[v1.RemoveRegistrationResponse], error) {
	if err := checkID(req.Msg.RegistrationId); err != nil {
		return nil, err
	}
	if err := h.svc.RemoveRegistration(ctx, strings.ToLower(req.Msg.RegistrationId)); err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.RemoveRegistrationResponse{}), nil
}

func (h *EventHandler) SetAttendance(ctx context.Context, req *connect.Request[v1.SetAttendanceRequest]) (*connect.Response[v1.SetAttendanceResponse], error) {
	m := req.Msg
	if err := checkID(m.RegistrationId); err != nil {
		return nil, err
	}
	entries := make([]service.AttendanceInput, 0, len(m.Entries))
	for _, e := range m.Entries {
		// A malformed item ID is not an item of this registration.
		if err := checkID(e.EventItemId); err != nil {
			return nil, err
		}
		entries = append(entries, service.AttendanceInput{EventItemID: strings.ToLower(e.EventItemId),
			Attended: int(e.AttendedQuantity), Expected: int(e.ExpectedAttendedQuantity)})
	}
	v, err := h.svc.SetAttendance(ctx, strings.ToLower(m.RegistrationId), entries)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.SetAttendanceResponse{Registration: toProtoRegistration(h.images, v, forManager)}), nil
}

func (h *EventHandler) GetRegistrationByCheckinCode(ctx context.Context, req *connect.Request[v1.GetRegistrationByCheckinCodeRequest]) (*connect.Response[v1.GetRegistrationByCheckinCodeResponse], error) {
	// The code is a secret string, not an ID: any text is looked up as it is.
	v, err := h.svc.GetRegistrationByCheckinCode(ctx, req.Msg.Code)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.GetRegistrationByCheckinCodeResponse{Registration: toProtoRegistration(h.images, v, forManager)}), nil
}
