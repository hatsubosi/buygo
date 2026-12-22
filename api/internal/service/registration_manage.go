package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
)

// The registrations as the people who run the event see and change them:
// the list, a change on a member's behalf, removal and attendance (A-14,
// A-14b).

// ListRegistrationsInput is a ListEventRegistrations request (A-14b).
// Filters given together all apply.
type ListRegistrationsInput struct {
	EventID              string
	EventItemID          string
	Query                string
	NotFullyPaidOnly     bool
	NotFullyAttendedOnly bool
	PaymentPendingOnly   bool
	OverpaidOnly         bool
	Limit, Offset        int
}

// ItemAttendance is one event item's totals over the whole event.
type ItemAttendance struct {
	EventItemID        string
	ItemName           string
	RegistrationCount  int
	RegisteredQuantity int
	AttendedQuantity   int
}

// RegistrationList is a page of an event's registrations (Total is how many
// match the filters) with the whole event's attendance and filter counts.
type RegistrationList struct {
	Registrations         []*RegistrationView
	Total                 int
	Attendance            []ItemAttendance
	TotalCount            int
	NotFullyPaidCount     int
	NotFullyAttendedCount int
	PaymentPendingCount   int
	OverpaidCount         int
	// PaymentTotals is the money of every registration of the event,
	// ignoring the query, the filters and the paging (PY-15).
	PaymentTotals payment.Tally
}

// AdjustRegistrationInput is an AdjustRegistration request. Contact is
// required only when this creates the registration.
type AdjustRegistrationInput struct {
	EventID string
	UserID  string
	Items   []RegistrationItemInput
	Contact *ContactInput
}

// AttendanceInput is one item's arrived seats and the value the caller saw.
type AttendanceInput struct {
	EventItemID string
	Attended    int
	Expected    int
}

// checkRun lets the people who run m through: hidden from the caller is
// NotFound, seen but not theirs PermissionDenied (AZ-01).
func checkRun(c caller, m managed) error {
	if !c.visible(m) {
		return ErrNotFound
	}
	if !c.canManage(m) {
		return ErrPermissionDenied
	}
	return nil
}

func hasItem(ev *event.Event, itemID string) bool {
	return slices.ContainsFunc(ev.Items, func(it *event.Item) bool { return it.ID == itemID })
}

// ListEventRegistrations lists an event's registrations, oldest first then
// by ID, filtered and paged, with attendance per item and the filter
// counts for the whole event (A-14b, RG-13, AT-03).
func (s *EventService) ListEventRegistrations(ctx context.Context, in ListRegistrationsInput) (*RegistrationList, error) {
	c := callerOf(ctx)
	if !c.ok {
		return nil, ErrUnauthorized
	}
	limit, offset := pageBounds(in.Limit, in.Offset)
	ev, regs, err := s.repo.ListRegistrations(ctx, in.EventID, func(ev *event.Event) error {
		if err := checkRun(c, ev); err != nil {
			return err
		}
		if in.EventItemID != "" && !hasItem(ev, in.EventItemID) {
			return ErrNotFound
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	out := &RegistrationList{TotalCount: len(regs), Attendance: make([]ItemAttendance, len(ev.Items))}
	row := make(map[string]*ItemAttendance, len(ev.Items))
	for i, it := range ev.Items {
		out.Attendance[i] = ItemAttendance{EventItemID: it.ID, ItemName: it.Name}
		row[it.ID] = &out.Attendance[i]
	}
	query := strings.ToLower(strings.TrimSpace(in.Query))
	var matched []*RegistrationView
	for _, r := range regs {
		v := s.registrationView(ev, r)
		out.PaymentTotals.Add(v.Summary, r.Payments)
		status := v.Summary.Status
		notPaid := status == payment.StatusUnpaid || status == payment.StatusPartial
		overpaid := status == payment.StatusOverpaid
		pending := slices.ContainsFunc(r.Payments, func(p *payment.Record) bool { return p.Status == payment.RecordPending })
		for _, it := range r.Items {
			if a := row[it.EventItemID]; a != nil {
				a.RegistrationCount++
				a.RegisteredQuantity += it.Quantity
				a.AttendedQuantity += it.AttendedQuantity
			}
		}
		count(&out.NotFullyPaidCount, notPaid)
		count(&out.OverpaidCount, overpaid)
		count(&out.PaymentPendingCount, pending)
		count(&out.NotFullyAttendedCount, !r.FullyAttended(""))
		switch {
		case in.EventItemID != "" && r.Item(in.EventItemID) == nil,
			in.NotFullyPaidOnly && !notPaid,
			in.OverpaidOnly && !overpaid,
			in.PaymentPendingOnly && !pending,
			in.NotFullyAttendedOnly && r.FullyAttended(in.EventItemID),
			!registrationMatches(r, query):
			continue
		}
		matched = append(matched, v)
	}
	out.Total = len(matched)
	start := min(offset, len(matched))
	out.Registrations = slices.Clone(matched[start:min(start+limit, len(matched))])
	return out, nil
}

func count(n *int, yes bool) {
	if yes {
		*n++
	}
}

// registrationMatches: the lower-cased query is part of the member's
// display name or contact handle, or a walk-in's typed name, or of the last five digits of any of the
// registration's payment records, whatever their status (PY-16). Empty
// matches all.
func registrationMatches(r *event.Registration, query string) bool {
	if query == "" {
		return true
	}
	name := ""
	if r.User != nil {
		name = r.User.DisplayName
	}
	return strings.Contains(strings.ToLower(name), query) || strings.Contains(strings.ToLower(r.ContactHandle), query) ||
		strings.Contains(strings.ToLower(r.WalkInName), query) || paidWithLast5(r.Payments, query)
}

// AdjustRegistration changes a member's registration on their behalf at any
// time (RG-09), still within the caps and never below the seats arrived;
// with no registration yet it creates one, which needs a contact and a
// person who is not suspended (RG-18). No open
// or allow_modification check, no notice, but an archived event is refused
// (RG-20). An empty list is refused: the way to remove is RemoveRegistration.
func (s *EventService) AdjustRegistration(ctx context.Context, in AdjustRegistrationInput) (*RegistrationView, error) {
	c := callerOf(ctx)
	if !c.ok {
		return nil, ErrUnauthorized
	}
	itemIDs, wants, inputErr := checkRegistrationItems(in.Items)
	var contact ContactInput
	var contactErr error
	if in.Contact != nil {
		contact, contactErr = checkContact(*in.Contact)
	}
	v, _, err := s.saveRegistration(ctx, in.UserID, in.EventID, itemIDs, func(ev *event.Event) (*event.Registration, error) {
		if err := checkRun(c, ev); err != nil {
			return nil, err
		}
		if err := checkRegistrationsNotFrozen(ev); err != nil {
			return nil, err
		}
		for _, id := range itemIDs {
			if !hasItem(ev, id) {
				return nil, ErrNotFound
			}
		}
		if inputErr != nil {
			return nil, inputErr
		}
		if len(in.Items) == 0 {
			return nil, fmt.Errorf("%w: 請至少選一個項目；要移除報名請用移除", ErrInvalidArgument)
		}
		if in.Contact == nil {
			return nil, nil // change it if it exists; nothing to create from
		}
		if contactErr != nil {
			return nil, contactErr
		}
		code, _, err := auth.NewSecret()
		if err != nil {
			return nil, err
		}
		now := s.now()
		return &event.Registration{
			ID: uuid.NewString(), EventID: ev.ID, UserID: in.UserID,
			ContactPlatform: contact.Platform, ContactHandle: contact.Handle, Note: contact.Note,
			CheckinCode: code, CreatedAt: now, UpdatedAt: now,
		}, nil
	}, func(tx event.RegistrationTx, ev *event.Event, items map[string]*event.LockedItem, r *event.Registration, isNew bool) (bool, error) {
		if r == nil {
			return false, fmt.Errorf("%w: 替人建立報名要填聯絡方式", ErrInvalidArgument)
		}
		// RG-18: the person was read after the insert took their row's
		// key share, so a deletion has already been answered NotFound; a
		// registration that exists keeps being adjustable (isNew false).
		if isNew && r.User != nil && r.User.SuspendedAt != nil {
			return false, fmt.Errorf("%w: 這位使用者已被停權，不能替他建立報名", ErrFailedPrecondition)
		}
		s.registrationRose(tx, c.id, r)
		if err := applySeats(tx, items, r, wants); err != nil {
			return false, err
		}
		if in.Contact != nil {
			r.ContactPlatform, r.ContactHandle, r.Note = contact.Platform, contact.Handle, contact.Note
		}
		r.DiscountAmount = event.DiscountFor(ev.Discounts, r.Items)
		r.UpdatedAt = s.now()
		return false, nil
	})
	return v, err
}

// checkRegistrationsNotFrozen is RG-20: an archived event's registrations
// cannot be added, changed or removed, not even by the people who run it.
// Payments (PY-14) and attendance (AT-01) have their own rules.
func checkRegistrationsNotFrozen(ev *event.Event) error {
	if ev.Lifecycle() == lifecycle.Archived {
		return fmt.Errorf("%w: 活動已封存，不能再改報名", ErrFailedPrecondition)
	}
	return nil
}

// RemoveRegistration removes a member's registration for the people who run
// the event (RG-10): whatever RG-08 says, but only while the confirmed
// payments sum to 0 (HAS_CONFIRMED_PAYMENT: record the refund first), then
// only with no seat arrived (BELOW_ATTENDED). Items and payment records go
// with it. An archived event is refused (RG-20).
func (s *EventService) RemoveRegistration(ctx context.Context, registrationID string) error {
	c := callerOf(ctx)
	if !c.ok {
		return ErrUnauthorized
	}
	eventID, userID, err := s.repo.RegistrationOwner(ctx, registrationID)
	if err != nil {
		return err
	}
	// A walk-in has no user: its row is found by ID. Otherwise the two are
	// removed alike (RG-22).
	save, key := registrationSave(s.repo.SaveRegistration), userID
	if userID == "" {
		save, key = s.repo.SaveWalkInRegistration, registrationID
	}
	_, _, err = s.saveWith(ctx, save, eventID, key, nil,
		func(ev *event.Event) (*event.Registration, error) {
			if err := checkRun(c, ev); err != nil {
				return nil, err
			}
			return nil, checkRegistrationsNotFrozen(ev)
		},
		func(_ event.RegistrationTx, _ *event.Event, _ map[string]*event.LockedItem, r *event.Registration, _ bool) (bool, error) {
			switch {
			case r == nil || r.ID != registrationID:
				return false, ErrNotFound
			case r.ConfirmedTotal() != 0:
				return false, domainerr.WithReason(ErrFailedPrecondition, domainerr.ReasonHasConfirmedPayment,
					"已確認的付款合計不是 0，請先代記一筆退款")
			case r.HasAttended():
				return false, belowAttended()
			}
			return true, nil
		})
	return err
}

// SetAttendance records arrived seats on one registration (A-14b, AT-01):
// for the people who run the event, not on an archived one; each entry
// 0 up to the item's quantity and carrying the value the caller saw, else
// the whole request is Aborted (CONFLICT). Unchanged values are not
// rewritten; items not listed are left as they are.
func (s *EventService) SetAttendance(ctx context.Context, registrationID string, entries []AttendanceInput) (*RegistrationView, error) {
	c := callerOf(ctx)
	if !c.ok {
		return nil, ErrUnauthorized
	}
	r, ev, err := s.repo.SetAttendance(ctx, registrationID, func(ev *event.Event, r *event.Registration) ([]event.AttendanceChange, error) {
		if err := checkRun(c, ev); err != nil {
			return nil, err
		}
		if ev.Lifecycle() == lifecycle.Archived {
			return nil, fmt.Errorf("%w: 活動已封存，不能再改出席紀錄", ErrFailedPrecondition)
		}
		if len(entries) == 0 {
			return nil, fmt.Errorf("%w: 請至少登記一個項目", ErrInvalidArgument)
		}
		seen := make(map[string]bool, len(entries))
		now := s.now()
		var changes []event.AttendanceChange
		for _, e := range entries {
			if seen[e.EventItemID] {
				return nil, fmt.Errorf("%w: 同一個項目出現兩次", ErrInvalidArgument)
			}
			seen[e.EventItemID] = true
			line := r.Item(e.EventItemID)
			if line == nil {
				return nil, ErrNotFound
			}
			if e.Attended < 0 || e.Attended > line.Quantity {
				return nil, fmt.Errorf("%w: 已到名額要在 0 到 %d 之間", ErrInvalidArgument, line.Quantity)
			}
			if e.Expected != line.AttendedQuantity {
				return nil, domainerr.WithReason(ErrAborted, domainerr.ReasonConflict, "出席人數剛被別人改過，請重新整理後再登記")
			}
			if e.Attended != line.AttendedQuantity {
				changes = append(changes, event.AttendanceChange{EventItemID: line.EventItemID,
					From: line.AttendedQuantity, To: e.Attended, At: now, By: c.id})
			}
		}
		return changes, nil
	})
	if err != nil {
		return nil, err
	}
	return s.registrationView(ev, r), nil
}

// GetRegistrationByCheckinCode finds the registration a scanned check-in
// code belongs to (A-14b, QR-02), for the people who run its event. An
// unknown code and a caller who does not run that event get the same error
// value, so a code tells a guesser nothing; the check-in code in the result
// is cleared by the handler like every manager response (QR-01).
func (s *EventService) GetRegistrationByCheckinCode(ctx context.Context, code string) (*RegistrationView, error) {
	c := callerOf(ctx)
	if !c.ok {
		return nil, ErrUnauthorized
	}
	r, ev, err := s.repo.GetRegistrationByCheckinCode(ctx, code)
	if errors.Is(err, ErrNotFound) {
		return nil, errCheckinNotFound
	}
	if err != nil {
		return nil, err
	}
	if !c.canManage(ev) {
		return nil, errCheckinNotFound
	}
	return s.registrationView(ev, r), nil
}

// errCheckinNotFound is the one answer to an unknown code and to a caller
// who does not run the event (QR-02).
var errCheckinNotFound = fmt.Errorf("%w: 找不到這筆報名", ErrNotFound)
