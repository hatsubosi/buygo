package handler

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/image"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// QR-01 and A-14b: the check-in code goes only to the registrant, who
// recorded attendance only to managers, from the one converter.
func TestRule_QR01_CheckinCodeOnlyToOwner_Converter(t *testing.T) {
	at := handlerT0
	helper := &user.User{ID: fixtures.ID("helper"), DisplayName: "幫手"}
	v := &service.RegistrationView{
		Event: &event.Event{Title: "春季講座", Items: []*event.Item{{ID: "item-1", Name: "上午場"}}},
		Registration: &event.Registration{ID: "r", UserID: "u", CheckinCode: "code-0123456789abcdefghij",
			Items: []*event.RegistrationItem{{EventItemID: "item-1", Quantity: 2, UnitPrice: 300, AttendedQuantity: 1, AttendedAt: &at, AttendedBy: helper}}},
	}
	mine := toProtoRegistration("", v, forRegistrant)
	if mine.CheckinCode != "code-0123456789abcdefghij" || mine.Items[0].AttendedBy != nil || mine.Items[0].AttendedQuantity != 1 || mine.Items[0].ItemName != "上午場" {
		t.Fatalf("registrant view = %v", mine)
	}
	managed := toProtoRegistration("", v, forManager)
	if managed.CheckinCode != "" || managed.Items[0].AttendedBy.GetId() != helper.ID {
		t.Fatalf("manager view = %v", managed)
	}
	if toProtoRegistration("", nil, forRegistrant) != nil {
		t.Fatal("nil stays nil")
	}
}

func TestEventHandler_MyRegistration(t *testing.T) {
	db, h, ctx := newEventHandler(t)
	created, err := h.CreateEvent(ctx, connect.NewRequest(&v1.CreateEventRequest{
		Settings: eventSettingsProto(),
		Items:    []*v1.EventItemInput{{Name: "上午場", Price: 300}, {Name: "下午場", Price: 500, AllowMultiple: true}},
	}))
	if err != nil {
		t.Fatalf("CreateEvent: %v", err)
	}
	id := created.Msg.Event.Id
	if _, err := h.UpdateEventStatus(ctx, connect.NewRequest(&v1.UpdateEventStatusRequest{Id: id, Status: v1.LifecycleStatus_LIFECYCLE_STATUS_OPEN})); err != nil {
		t.Fatalf("open: %v", err)
	}
	items := created.Msg.Items
	member := fixtures.AuthContext(fixtures.User(t, db, "ev-member", user.RoleUser))
	contact := &v1.Contact{Platform: v1.ContactPlatform_CONTACT_PLATFORM_LINE, Handle: "@me", Note: "素食"}

	save := func(list ...*v1.RegistrationItemInput) (*v1.SaveMyRegistrationResponse, error) {
		resp, err := h.SaveMyRegistration(member, connect.NewRequest(&v1.SaveMyRegistrationRequest{EventId: id, Items: list, Contact: contact, NoticeAgreed: true}))
		if err != nil {
			return nil, err
		}
		return resp.Msg, nil
	}
	got, err := save(&v1.RegistrationItemInput{EventItemId: items[0].Id, Quantity: 1}, &v1.RegistrationItemInput{EventItemId: items[1].Id, Quantity: 2})
	if err != nil {
		t.Fatalf("SaveMyRegistration: %v", err)
	}
	r := got.Registration
	if r.EventTitle != "春季講座" || r.Subtotal != 1300 || r.Summary.Payable != 1300 || len(r.Items) != 2 || r.Items[1].ItemName != "下午場" ||
		r.CheckinCode == "" || !r.CanModify || !r.CanCancel || r.Contact.Note != "素食" || r.NoticeAgreedAt == nil {
		t.Fatalf("registration = %v", r)
	}
	if _, err := save(&v1.RegistrationItemInput{EventItemId: "bad", Quantity: 1}); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("malformed item id code = %v", connect.CodeOf(err))
	}
	if _, err := save(&v1.RegistrationItemInput{EventItemId: items[0].Id, Quantity: 2}); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("two seats of a one-seat item code = %v", connect.CodeOf(err))
	}

	mine, err := h.GetMyEventRegistration(member, connect.NewRequest(&v1.GetMyEventRegistrationRequest{EventId: id}))
	if err != nil || mine.Msg.Registration.GetId() != r.Id || mine.Msg.Registration.CheckinCode != r.CheckinCode {
		t.Fatalf("GetMyEventRegistration = %v, %v", mine, err)
	}
	list, err := h.GetMyRegistrations(member, connect.NewRequest(&v1.GetMyRegistrationsRequest{}))
	if err != nil || list.Msg.PageInfo.Total != 1 || list.Msg.Registrations[0].CheckinCode != r.CheckinCode {
		t.Fatalf("GetMyRegistrations = %v, %v", list, err)
	}
	if _, err := h.GetMyEventRegistration(member, connect.NewRequest(&v1.GetMyEventRegistrationRequest{EventId: "bad"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("malformed event id code = %v", connect.CodeOf(err))
	}

	if _, err := h.CancelRegistration(context.Background(), connect.NewRequest(&v1.CancelRegistrationRequest{RegistrationId: r.Id})); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Fatalf("anonymous cancel code = %v", connect.CodeOf(err))
	}
	if _, err := h.CancelRegistration(member, connect.NewRequest(&v1.CancelRegistrationRequest{RegistrationId: "bad"})); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("malformed registration id code = %v", connect.CodeOf(err))
	}
	if _, err := h.CancelRegistration(member, connect.NewRequest(&v1.CancelRegistrationRequest{RegistrationId: r.Id})); err != nil {
		t.Fatalf("CancelRegistration: %v", err)
	}
	cancelled, err := save()
	if connect.CodeOf(err) != connect.CodeInvalidArgument || cancelled != nil {
		t.Fatalf("an empty first registration = %v, %v", cancelled, err)
	}
}

// RG-15: both event fields reach the proto; no deadline stays unset.
func TestRule_RG15_RegistrationCarriesEventStatus_Converter(t *testing.T) {
	deadline := handlerT0.Add(time.Hour)
	view := func(status lifecycle.Status, d *time.Time) *service.RegistrationView {
		return &service.RegistrationView{
			Event:        &event.Event{Title: "x", RegistrationDeadline: d},
			Registration: &event.Registration{ID: "r", UserID: "u"},
			EventStatus:  status,
		}
	}
	for status, want := range map[lifecycle.Status]v1.LifecycleStatus{
		lifecycle.Open:     v1.LifecycleStatus_LIFECYCLE_STATUS_OPEN,
		lifecycle.Closed:   v1.LifecycleStatus_LIFECYCLE_STATUS_CLOSED,
		lifecycle.Archived: v1.LifecycleStatus_LIFECYCLE_STATUS_ARCHIVED,
	} {
		got := toProtoRegistration("", view(status, &deadline), forRegistrant)
		if got.EventStatus != want || !got.EventRegistrationDeadline.AsTime().Equal(deadline) {
			t.Errorf("status %v: got %v, deadline %v", status, got.EventStatus, got.EventRegistrationDeadline)
		}
	}
	if got := toProtoRegistration("", view(lifecycle.Open, nil), forRegistrant); got.EventRegistrationDeadline != nil {
		t.Errorf("no deadline: got %v", got.EventRegistrationDeadline)
	}
}

// RG-19: a registration carries the address of its event's cover for the
// registrant and for a manager alike; no cover stays empty.
func TestRule_RG19_RegistrationCarriesEventCover(t *testing.T) {
	view := func(key string) *service.RegistrationView {
		return &service.RegistrationView{
			Event:        &event.Event{Title: "x", CoverImageKey: key},
			Registration: &event.Registration{ID: "r", UserID: "u"},
		}
	}
	const base = image.PublicBase("https://img.example.com")
	for _, to := range []registrationAudience{forRegistrant, forManager} {
		got := toProtoRegistration(base, view("covers/e1.webp"), to)
		if want := "https://img.example.com/covers/e1.webp"; got.EventCoverImageUrl != want {
			t.Errorf("audience %v: cover = %q, want %q", to, got.EventCoverImageUrl, want)
		}
	}
	if got := toProtoRegistration(base, view(""), forRegistrant); got.EventCoverImageUrl != "" {
		t.Errorf("no cover: got %q", got.EventCoverImageUrl)
	}
}
