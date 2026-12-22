package handler

import (
	"context"
	"errors"
	"strings"
	"testing"

	"connectrpc.com/connect"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// The four manager RPCs end to end: the list with its counts and
// attendance, a change on a member's behalf, attendance and removal. The
// manager's copies carry who recorded attendance, never the check-in code.
func TestEventHandler_ManagedRegistrations(t *testing.T) {
	db, h, org := newEventHandler(t)
	created, err := h.CreateEvent(org, connect.NewRequest(&v1.CreateEventRequest{
		Settings: eventSettingsProto(),
		Items:    []*v1.EventItemInput{{Name: "上午場", Price: 300}, {Name: "下午場", Price: 500, AllowMultiple: true}},
	}))
	if err != nil {
		t.Fatalf("CreateEvent: %v", err)
	}
	id, items := created.Msg.Event.Id, created.Msg.Items
	if _, err := h.UpdateEventStatus(org, connect.NewRequest(&v1.UpdateEventStatusRequest{Id: id, Status: v1.LifecycleStatus_LIFECYCLE_STATUS_OPEN})); err != nil {
		t.Fatalf("open: %v", err)
	}
	member := fixtures.User(t, db, "mg-member", user.RoleUser)
	contact := &v1.Contact{Platform: v1.ContactPlatform_CONTACT_PLATFORM_LINE, Handle: "@walkin"}

	adjusted, err := h.AdjustRegistration(org, connect.NewRequest(&v1.AdjustRegistrationRequest{EventId: id, UserId: member.ID, Contact: contact,
		Items: []*v1.RegistrationItemInput{{EventItemId: items[0].Id, Quantity: 1}, {EventItemId: items[1].Id, Quantity: 2}}}))
	if err != nil {
		t.Fatalf("AdjustRegistration: %v", err)
	}
	r := adjusted.Msg.Registration
	if r.CheckinCode != "" || r.User.GetId() != member.ID || len(r.Items) != 2 || r.Subtotal != 1300 {
		t.Fatalf("adjusted = %v", r)
	}

	set, err := h.SetAttendance(org, connect.NewRequest(&v1.SetAttendanceRequest{RegistrationId: r.Id,
		Entries: []*v1.AttendanceInput{{EventItemId: items[1].Id, AttendedQuantity: 1}}}))
	if err != nil {
		t.Fatalf("SetAttendance: %v", err)
	}
	if got := set.Msg.Registration; got.CheckinCode != "" || got.Items[1].AttendedQuantity != 1 || got.Items[1].AttendedBy == nil {
		t.Fatalf("after attendance = %v", got)
	}
	if _, err := h.SetAttendance(org, connect.NewRequest(&v1.SetAttendanceRequest{RegistrationId: r.Id,
		Entries: []*v1.AttendanceInput{{EventItemId: items[1].Id, AttendedQuantity: 2}}})); connect.CodeOf(err) != connect.CodeAborted {
		t.Fatalf("stale expected value code = %v", connect.CodeOf(err))
	}

	list, err := h.ListEventRegistrations(org, connect.NewRequest(&v1.ListEventRegistrationsRequest{EventId: id, NotFullyAttendedOnly: true}))
	if err != nil {
		t.Fatalf("ListEventRegistrations: %v", err)
	}
	m := list.Msg
	if pt := m.PaymentTotals; pt.GetUnpaidCount() != 1 || pt.GetUnpaidAmount() != 1300 || pt.GetPayableTotal() != 1300 ||
		pt.GetPendingCount() != 0 || pt.GetPendingAmount() != 0 || pt.GetConfirmedAmount() != 0 ||
		pt.GetOverpaidCount() != 0 || pt.GetOverpaidAmount() != 0 {
		t.Fatalf("payment totals = %v", pt)
	}
	if len(m.Registrations) != 1 || m.Registrations[0].CheckinCode != "" || m.Registrations[0].Items[1].AttendedBy == nil ||
		m.PageInfo.Total != 1 || m.TotalCount != 1 || m.NotFullyAttendedCount != 1 || m.NotFullyPaidCount != 1 ||
		m.PaymentPendingCount != 0 || m.OverpaidCount != 0 || len(m.Attendance) != 2 ||
		m.Attendance[1].ItemName != "下午場" || m.Attendance[1].RegisteredQuantity != 2 || m.Attendance[1].AttendedQuantity != 1 ||
		m.Attendance[1].RegistrationCount != 1 {
		t.Fatalf("list = %v", m)
	}

	if _, err := h.RemoveRegistration(org, connect.NewRequest(&v1.RemoveRegistrationRequest{RegistrationId: r.Id})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("remove with a seat arrived code = %v", connect.CodeOf(err))
	}
	if _, err := h.SetAttendance(org, connect.NewRequest(&v1.SetAttendanceRequest{RegistrationId: r.Id,
		Entries: []*v1.AttendanceInput{{EventItemId: items[1].Id, AttendedQuantity: 0, ExpectedAttendedQuantity: 1}}})); err != nil {
		t.Fatalf("SetAttendance back to 0: %v", err)
	}
	if _, err := h.RemoveRegistration(org, connect.NewRequest(&v1.RemoveRegistrationRequest{RegistrationId: r.Id})); err != nil {
		t.Fatalf("RemoveRegistration: %v", err)
	}

	// Malformed IDs are not found before the service runs.
	for name, err := range map[string]error{
		"list event": func() error {
			_, err := h.ListEventRegistrations(org, connect.NewRequest(&v1.ListEventRegistrationsRequest{EventId: "bad"}))
			return err
		}(),
		"list item": func() error {
			_, err := h.ListEventRegistrations(org, connect.NewRequest(&v1.ListEventRegistrationsRequest{EventId: id, EventItemId: "bad"}))
			return err
		}(),
		"adjust user": func() error {
			_, err := h.AdjustRegistration(org, connect.NewRequest(&v1.AdjustRegistrationRequest{EventId: id, UserId: "bad"}))
			return err
		}(),
		"adjust event": func() error {
			_, err := h.AdjustRegistration(org, connect.NewRequest(&v1.AdjustRegistrationRequest{EventId: "bad", UserId: member.ID}))
			return err
		}(),
		"adjust item": func() error {
			_, err := h.AdjustRegistration(org, connect.NewRequest(&v1.AdjustRegistrationRequest{EventId: id, UserId: member.ID,
				Items: []*v1.RegistrationItemInput{{EventItemId: "bad", Quantity: 1}}}))
			return err
		}(),
		"remove": func() error {
			_, err := h.RemoveRegistration(org, connect.NewRequest(&v1.RemoveRegistrationRequest{RegistrationId: "bad"}))
			return err
		}(),
		"attendance registration": func() error {
			_, err := h.SetAttendance(org, connect.NewRequest(&v1.SetAttendanceRequest{RegistrationId: "bad"}))
			return err
		}(),
		"attendance item": func() error {
			_, err := h.SetAttendance(org, connect.NewRequest(&v1.SetAttendanceRequest{RegistrationId: r.Id,
				Entries: []*v1.AttendanceInput{{EventItemId: "bad"}}}))
			return err
		}(),
	} {
		if code := connect.CodeOf(err); code != connect.CodeNotFound {
			t.Errorf("%s: code = %v", name, code)
		}
	}
}

// QR-02 at the handler: a manager finds the registration by its code, with
// no check-in code in the answer; a stranger, an unknown code and text that
// is not even a uuid all get one NotFound, same message.
func TestEventHandler_GetRegistrationByCheckinCode(t *testing.T) {
	db, h, org := newEventHandler(t)
	created, err := h.CreateEvent(org, connect.NewRequest(&v1.CreateEventRequest{
		Settings: eventSettingsProto(),
		Items:    []*v1.EventItemInput{{Name: "上午場", Price: 300}},
	}))
	if err != nil {
		t.Fatalf("CreateEvent: %v", err)
	}
	id, items := created.Msg.Event.Id, created.Msg.Items
	if _, err := h.UpdateEventStatus(org, connect.NewRequest(&v1.UpdateEventStatusRequest{Id: id, Status: v1.LifecycleStatus_LIFECYCLE_STATUS_OPEN})); err != nil {
		t.Fatalf("open: %v", err)
	}
	member := fixtures.User(t, db, "qr-member", user.RoleUser)
	adjusted, err := h.AdjustRegistration(org, connect.NewRequest(&v1.AdjustRegistrationRequest{EventId: id, UserId: member.ID,
		Contact: &v1.Contact{Platform: v1.ContactPlatform_CONTACT_PLATFORM_LINE, Handle: "@qr"},
		Items:   []*v1.RegistrationItemInput{{EventItemId: items[0].Id, Quantity: 1}}}))
	if err != nil {
		t.Fatalf("AdjustRegistration: %v", err)
	}
	regID := adjusted.Msg.Registration.Id
	var code string
	if err := db.Raw(`SELECT checkin_code FROM registrations WHERE id = ?`, regID).Scan(&code).Error; err != nil || code == "" {
		t.Fatalf("reading the code: %q, %v", code, err)
	}

	got, err := h.GetRegistrationByCheckinCode(org, connect.NewRequest(&v1.GetRegistrationByCheckinCodeRequest{Code: code}))
	if err != nil {
		t.Fatalf("GetRegistrationByCheckinCode: %v", err)
	}
	if r := got.Msg.Registration; r.Id != regID || r.CheckinCode != "" || r.Subtotal != 300 || len(r.Items) != 1 {
		t.Fatalf("registration = %v", r)
	}

	var want *connect.Error
	for name, c := range map[string]struct {
		ctx  context.Context
		code string
	}{
		"the registrant":  {fixtures.AuthContext(member), code},
		"unknown code":    {org, "AAAAAAAAAAAAAAAAAAAAAA"},
		"not a uuid":      {org, "bad"},
		"empty":           {org, ""},
		"upper-cased":     {org, strings.ToUpper(code)},
		"sql-looking one": {org, "' OR 1=1 --"},
	} {
		_, err := h.GetRegistrationByCheckinCode(c.ctx, connect.NewRequest(&v1.GetRegistrationByCheckinCodeRequest{Code: c.code}))
		var cerr *connect.Error
		if !errors.As(err, &cerr) || cerr.Code() != connect.CodeNotFound {
			t.Fatalf("%s: err = %v", name, err)
		}
		if want == nil {
			want = cerr
		}
		if cerr.Message() != want.Message() {
			t.Errorf("%s: message %q differs from %q", name, cerr.Message(), want.Message())
		}
	}
}

// QR-01 and RG-21: neither walk-in response carries the check-in code, and
// the code (read from the table) still finds the walk-in for a manager.
func TestRule_QR01_CheckinCodeOnlyToOwner_WalkIn(t *testing.T) {
	db, h, org := newEventHandler(t)
	created, err := h.CreateEvent(org, connect.NewRequest(&v1.CreateEventRequest{
		Settings: eventSettingsProto(),
		Items:    []*v1.EventItemInput{{Name: "上午場", Price: 300, AllowMultiple: true}},
	}))
	if err != nil {
		t.Fatalf("CreateEvent: %v", err)
	}
	id, item := created.Msg.Event.Id, created.Msg.Items[0].Id
	added, err := h.AddWalkInRegistration(org, connect.NewRequest(&v1.AddWalkInRegistrationRequest{EventId: strings.ToUpper(id),
		Name: " 小安 ", Note: "現金", Items: []*v1.RegistrationItemInput{{EventItemId: strings.ToUpper(item), Quantity: 1}}}))
	if err != nil {
		t.Fatalf("AddWalkInRegistration: %v", err)
	}
	r := added.Msg.Registration
	if !r.WalkIn || r.WalkInName != "小安" || r.User != nil || r.CheckinCode != "" || r.Contact.GetNote() != "現金" ||
		r.Contact.GetHandle() != "" || r.Contact.GetPlatform() != v1.ContactPlatform_CONTACT_PLATFORM_UNSPECIFIED || r.Subtotal != 300 {
		t.Fatalf("added = %v", r)
	}
	updated, err := h.UpdateWalkInRegistration(org, connect.NewRequest(&v1.UpdateWalkInRegistrationRequest{RegistrationId: strings.ToUpper(r.Id),
		Name: "小美", Items: []*v1.RegistrationItemInput{{EventItemId: item, Quantity: 2}}}))
	if err != nil {
		t.Fatalf("UpdateWalkInRegistration: %v", err)
	}
	if u := updated.Msg.Registration; u.Id != r.Id || !u.WalkIn || u.WalkInName != "小美" || u.CheckinCode != "" || u.Subtotal != 600 {
		t.Fatalf("updated = %v", u)
	}
	var code string
	if err := db.Raw(`SELECT checkin_code FROM registrations WHERE id = ?`, r.Id).Scan(&code).Error; err != nil || code == "" {
		t.Fatalf("reading the code: %q, %v", code, err)
	}
	got, err := h.GetRegistrationByCheckinCode(org, connect.NewRequest(&v1.GetRegistrationByCheckinCodeRequest{Code: code}))
	if err != nil || got.Msg.Registration.Id != r.Id || !got.Msg.Registration.WalkIn || got.Msg.Registration.CheckinCode != "" {
		t.Fatalf("by code = %v, %v", got, err)
	}

	items := []*v1.RegistrationItemInput{{EventItemId: item, Quantity: 1}}
	bad := []*v1.RegistrationItemInput{{EventItemId: "bad", Quantity: 1}}
	for name, call := range map[string]func() error{
		"add to a malformed event": func() error {
			_, err := h.AddWalkInRegistration(org, connect.NewRequest(&v1.AddWalkInRegistrationRequest{EventId: "bad", Name: "a", Items: items}))
			return err
		},
		"add a malformed item": func() error {
			_, err := h.AddWalkInRegistration(org, connect.NewRequest(&v1.AddWalkInRegistrationRequest{EventId: id, Name: "a", Items: bad}))
			return err
		},
		"update a malformed id": func() error {
			_, err := h.UpdateWalkInRegistration(org, connect.NewRequest(&v1.UpdateWalkInRegistrationRequest{RegistrationId: "bad", Name: "a", Items: items}))
			return err
		},
		"update with a malformed item": func() error {
			_, err := h.UpdateWalkInRegistration(org, connect.NewRequest(&v1.UpdateWalkInRegistrationRequest{RegistrationId: r.Id, Name: "a", Items: bad}))
			return err
		},
	} {
		if err := call(); connect.CodeOf(err) != connect.CodeNotFound {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, err := range map[string]error{
		"add": func() error {
			_, err := h.AddWalkInRegistration(context.Background(), connect.NewRequest(&v1.AddWalkInRegistrationRequest{EventId: id, Name: "a", Items: items}))
			return err
		}(),
		"update": func() error {
			_, err := h.UpdateWalkInRegistration(context.Background(), connect.NewRequest(&v1.UpdateWalkInRegistrationRequest{RegistrationId: r.Id, Name: "a", Items: items}))
			return err
		}(),
	} {
		if connect.CodeOf(err) != connect.CodeUnauthenticated {
			t.Errorf("anonymous %s: %v", name, err)
		}
	}
}
