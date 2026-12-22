package handler

import (
	"context"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/service"
)

// registrationAudience says who a Registration is written for (A-14b): the
// registrant, by the RPCs only they can call, gets the check-in code;
// managers get who recorded attendance instead.
type registrationAudience int

const (
	forRegistrant registrationAudience = iota
	forManager
)

// toProtoRegistration maps a registration view; nil stays nil.
func toProtoRegistration(img image.PublicBase, v *service.RegistrationView, to registrationAudience) *v1.Registration {
	if v == nil {
		return nil
	}
	r := v.Registration
	platform, _ := toProtoContactPlatform(r.ContactPlatform)
	out := &v1.Registration{
		Id:         r.ID,
		EventId:    r.EventID,
		EventTitle: v.Event.Title,
		User:       toProtoUserRef(r.User),
		Contact:    &v1.Contact{Platform: platform, Handle: r.ContactHandle, Note: r.Note},
		Subtotal:   v.Subtotal,
		Discount:   r.DiscountAmount,
		Summary:    toProtoPaymentSummary(v.Summary),
		CreatedAt:  timestamppb.New(r.CreatedAt),
		CanModify:  v.CanModify,
		CanCancel:  v.CanCancel,

		EventStatus:        toProtoLifecycleStatus(v.EventStatus),
		EventCoverImageUrl: img.URL(v.Event.CoverImageKey, ""),
		WalkIn:             r.WalkIn(),
		WalkInName:         r.WalkInName,
	}
	if d := v.Event.RegistrationDeadline; d != nil {
		out.EventRegistrationDeadline = timestamppb.New(*d)
	}
	if to == forRegistrant {
		out.CheckinCode = r.CheckinCode
	}
	if r.NoticeAgreedAt != nil {
		out.NoticeAgreedAt = timestamppb.New(*r.NoticeAgreedAt)
	}
	for _, it := range r.Items {
		line := &v1.RegistrationItem{
			EventItemId:      it.EventItemID,
			ItemName:         v.ItemName(it.EventItemID),
			Quantity:         safeIntToInt32(it.Quantity),
			UnitPrice:        it.UnitPrice,
			AttendedQuantity: safeIntToInt32(it.AttendedQuantity),
		}
		if it.AttendedAt != nil {
			line.AttendedAt = timestamppb.New(*it.AttendedAt)
		}
		if to == forManager {
			line.AttendedBy = toProtoUserRef(it.AttendedBy)
		}
		out.Items = append(out.Items, line)
	}
	for _, p := range r.Payments {
		out.Payments = append(out.Payments, toProtoPayment(p, r.UserID))
	}
	return out
}

func (h *EventHandler) SaveMyRegistration(ctx context.Context, req *connect.Request[v1.SaveMyRegistrationRequest]) (*connect.Response[v1.SaveMyRegistrationResponse], error) {
	m := req.Msg
	if err := checkID(m.EventId); err != nil {
		return nil, err
	}
	in := service.SaveMyRegistrationInput{EventID: m.EventId, NoticeAgreed: m.NoticeAgreed}
	for _, it := range m.Items {
		// A malformed item ID is not an item of this event (AZ-01).
		if err := checkID(it.EventItemId); err != nil {
			return nil, err
		}
		in.Items = append(in.Items, service.RegistrationItemInput{EventItemID: it.EventItemId, Quantity: int(it.Quantity)})
	}
	if c := m.Contact; c != nil {
		platform, _ := fromProtoContactPlatform(c.Platform)
		in.Contact = service.ContactInput{Platform: platform, Handle: c.Handle, Note: c.Note}
	}
	v, cancelled, err := h.svc.SaveMyRegistration(ctx, in)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.SaveMyRegistrationResponse{Registration: toProtoRegistration(h.images, v, forRegistrant), Cancelled: cancelled}), nil
}

func (h *EventHandler) GetMyEventRegistration(ctx context.Context, req *connect.Request[v1.GetMyEventRegistrationRequest]) (*connect.Response[v1.GetMyEventRegistrationResponse], error) {
	if err := checkID(req.Msg.EventId); err != nil {
		return nil, err
	}
	v, err := h.svc.GetMyEventRegistration(ctx, req.Msg.EventId)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.GetMyEventRegistrationResponse{Registration: toProtoRegistration(h.images, v, forRegistrant)}), nil
}

func (h *EventHandler) GetMyRegistrations(ctx context.Context, req *connect.Request[v1.GetMyRegistrationsRequest]) (*connect.Response[v1.GetMyRegistrationsResponse], error) {
	limit, offset, err := pageOf(req.Msg.Page)
	if err != nil {
		return nil, err
	}
	views, total, err := h.svc.GetMyRegistrations(ctx, limit, offset)
	if err != nil {
		return nil, mapError(err)
	}
	out := &v1.GetMyRegistrationsResponse{PageInfo: &v1.PageInfo{Total: safeIntToInt32(total)}}
	for _, v := range views {
		out.Registrations = append(out.Registrations, toProtoRegistration(h.images, v, forRegistrant))
	}
	return connect.NewResponse(out), nil
}

func (h *EventHandler) CancelRegistration(ctx context.Context, req *connect.Request[v1.CancelRegistrationRequest]) (*connect.Response[v1.CancelRegistrationResponse], error) {
	if err := checkID(req.Msg.RegistrationId); err != nil {
		return nil, err
	}
	if err := h.svc.CancelRegistration(ctx, req.Msg.RegistrationId); err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(&v1.CancelRegistrationResponse{}), nil
}
