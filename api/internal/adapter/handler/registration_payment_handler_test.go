package handler

import (
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

// The six payment RPCs of registrations, and QR-01 on their responses: the
// registrant's carry the check-in code, the managers' do not.
func TestEventHandler_RegistrationPayments(t *testing.T) {
	db, h, org := newEventHandler(t)
	created, err := h.CreateEvent(org, connect.NewRequest(&v1.CreateEventRequest{
		Settings: eventSettingsProto(),
		Items:    []*v1.EventItemInput{{Name: "上午場", Price: 300}},
	}))
	if err != nil {
		t.Fatalf("CreateEvent: %v", err)
	}
	id := created.Msg.Event.Id
	if _, err := h.UpdateEventStatus(org, connect.NewRequest(&v1.UpdateEventStatusRequest{Id: id, Status: v1.LifecycleStatus_LIFECYCLE_STATUS_OPEN})); err != nil {
		t.Fatalf("open: %v", err)
	}
	member := fixtures.AuthContext(fixtures.User(t, db, "pay-member", user.RoleUser))
	saved, err := h.SaveMyRegistration(member, connect.NewRequest(&v1.SaveMyRegistrationRequest{EventId: id,
		Items:   []*v1.RegistrationItemInput{{EventItemId: created.Msg.Items[0].Id, Quantity: 1}},
		Contact: &v1.Contact{Platform: v1.ContactPlatform_CONTACT_PLATFORM_LINE, Handle: "@me"}, NoticeAgreed: true}))
	if err != nil {
		t.Fatalf("SaveMyRegistration: %v", err)
	}
	regID, code := saved.Msg.Registration.Id, saved.Msg.Registration.CheckinCode
	// The handler's clock stands still, so records share created_at: find
	// them by amount, not by position.
	byAmount := func(r *v1.Registration, amount int64) *v1.Payment {
		for _, p := range r.Payments {
			if p.Amount == amount {
				return p
			}
		}
		t.Fatalf("no record of %d in %v", amount, r.Payments)
		return nil
	}
	cash := func(amount int64) *v1.PaymentInput {
		return &v1.PaymentInput{Method: v1.PaymentMethod_PAYMENT_METHOD_CASH, Amount: amount, PaidAt: timestamppb.New(handlerT0.Add(-time.Hour))}
	}

	added, err := h.AddMyRegistrationPayment(member, connect.NewRequest(&v1.AddMyRegistrationPaymentRequest{RegistrationId: regID, Payment: cash(100)}))
	if err != nil {
		t.Fatalf("AddMyRegistrationPayment: %v", err)
	}
	r := added.Msg.Registration
	if r.CheckinCode != code || len(r.Payments) != 1 || r.Payments[0].Status != v1.PaymentRecordStatus_PAYMENT_RECORD_STATUS_PENDING || r.Summary.PendingAmount != 100 {
		t.Fatalf("after add = %v", r)
	}
	payID := r.Payments[0].Id
	updated, err := h.UpdateMyRegistrationPayment(member, connect.NewRequest(&v1.UpdateMyRegistrationPaymentRequest{PaymentId: payID, Payment: cash(300)}))
	if err != nil || updated.Msg.Registration.Payments[0].Amount != 300 || updated.Msg.Registration.CheckinCode != code {
		t.Fatalf("UpdateMyRegistrationPayment = %v, %v", updated, err)
	}

	confirmed, err := h.ConfirmRegistrationPayment(org, connect.NewRequest(&v1.ConfirmRegistrationPaymentRequest{PaymentId: payID, ExpectedAmount: 300}))
	if err != nil {
		t.Fatalf("ConfirmRegistrationPayment: %v", err)
	}
	r = confirmed.Msg.Registration
	if r.CheckinCode != "" || r.Payments[0].Status != v1.PaymentRecordStatus_PAYMENT_RECORD_STATUS_CONFIRMED || r.Summary.Status != v1.PaymentStatus_PAYMENT_STATUS_PAID {
		t.Fatalf("after confirm = %v", r)
	}
	if _, err := h.ConfirmRegistrationPayment(org, connect.NewRequest(&v1.ConfirmRegistrationPaymentRequest{PaymentId: payID, ExpectedAmount: 300})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("confirm twice code = %v", connect.CodeOf(err))
	}
	rejected, err := h.RejectRegistrationPayment(org, connect.NewRequest(&v1.RejectRegistrationPaymentRequest{PaymentId: payID, Reason: "沒收到"}))
	if err != nil || rejected.Msg.Registration.CheckinCode != "" || rejected.Msg.Registration.Payments[0].RejectReason != "沒收到" {
		t.Fatalf("RejectRegistrationPayment = %v, %v", rejected, err)
	}
	refund, err := h.AddRegistrationPayment(org, connect.NewRequest(&v1.AddRegistrationPaymentRequest{RegistrationId: regID, Payment: cash(-50)}))
	if err != nil {
		t.Fatalf("AddRegistrationPayment: %v", err)
	}
	r = refund.Msg.Registration
	if r.CheckinCode != "" || len(r.Payments) != 2 || !byAmount(r, -50).RecordedByManager || byAmount(r, 300).RecordedByManager {
		t.Fatalf("after manager record = %v", r)
	}
	if _, err := h.DeleteMyRegistrationPayment(member, connect.NewRequest(&v1.DeleteMyRegistrationPaymentRequest{PaymentId: payID})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("delete a rejected record code = %v", connect.CodeOf(err))
	}
	if _, err := h.AddMyRegistrationPayment(member, connect.NewRequest(&v1.AddMyRegistrationPaymentRequest{RegistrationId: regID, Payment: cash(0)})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("zero amount code = %v", connect.CodeOf(err))
	}
	second, err := h.AddMyRegistrationPayment(member, connect.NewRequest(&v1.AddMyRegistrationPaymentRequest{RegistrationId: regID, Payment: cash(10)}))
	if err != nil {
		t.Fatalf("second add: %v", err)
	}
	deleted, err := h.DeleteMyRegistrationPayment(member, connect.NewRequest(&v1.DeleteMyRegistrationPaymentRequest{PaymentId: byAmount(second.Msg.Registration, 10).Id}))
	if err != nil || len(deleted.Msg.Registration.Payments) != 2 || deleted.Msg.Registration.CheckinCode != code {
		t.Fatalf("DeleteMyRegistrationPayment = %v, %v", deleted, err)
	}

	// Malformed IDs are not found before the service runs.
	for name, call := range map[string]func() error{
		"add mine": func() error {
			_, err := h.AddMyRegistrationPayment(member, connect.NewRequest(&v1.AddMyRegistrationPaymentRequest{RegistrationId: "bad", Payment: cash(1)}))
			return err
		},
		"update mine": func() error {
			_, err := h.UpdateMyRegistrationPayment(member, connect.NewRequest(&v1.UpdateMyRegistrationPaymentRequest{PaymentId: "bad", Payment: cash(1)}))
			return err
		},
		"delete mine": func() error {
			_, err := h.DeleteMyRegistrationPayment(member, connect.NewRequest(&v1.DeleteMyRegistrationPaymentRequest{PaymentId: "bad"}))
			return err
		},
		"add": func() error {
			_, err := h.AddRegistrationPayment(org, connect.NewRequest(&v1.AddRegistrationPaymentRequest{RegistrationId: "bad", Payment: cash(1)}))
			return err
		},
		"confirm": func() error {
			_, err := h.ConfirmRegistrationPayment(org, connect.NewRequest(&v1.ConfirmRegistrationPaymentRequest{PaymentId: "bad"}))
			return err
		},
		"reject": func() error {
			_, err := h.RejectRegistrationPayment(org, connect.NewRequest(&v1.RejectRegistrationPaymentRequest{PaymentId: "bad"}))
			return err
		},
	} {
		if code := connect.CodeOf(call()); code != connect.CodeNotFound {
			t.Errorf("%s: code = %v", name, code)
		}
	}
	// A member is not one of the people who run the event.
	if _, err := h.ConfirmRegistrationPayment(member, connect.NewRequest(&v1.ConfirmRegistrationPaymentRequest{PaymentId: payID, ExpectedAmount: 300})); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("member confirming code = %v", connect.CodeOf(err))
	}
}
