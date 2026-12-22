package service

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/payment"
)

// RegistrationItemInput is the seats wanted of one event item.
type RegistrationItemInput struct {
	EventItemID string
	Quantity    int
}

// SaveMyRegistrationInput is a SaveMyRegistration request: the complete
// list of items wanted (A-14).
type SaveMyRegistrationInput struct {
	EventID      string
	Items        []RegistrationItemInput
	Contact      ContactInput
	NoticeAgreed bool
}

// RegistrationView is a registration with its event and what the server
// computes for the screen (A-5, A-6, A-18).
type RegistrationView struct {
	Registration *event.Registration
	Event        *event.Event
	// EventStatus is the event's status at the service's clock, archived
	// included (RG-15).
	EventStatus lifecycle.Status
	Subtotal    int64
	Summary     payment.Summary
	CanModify   bool
	CanCancel   bool
}

// ItemName returns the name of the event item, or "".
func (v *RegistrationView) ItemName(eventItemID string) string {
	for _, it := range v.Event.Items {
		if it.ID == eventItemID {
			return it.Name
		}
	}
	return ""
}

// modifiable is RG-08's change condition: effectively open and letting
// registrants change.
func (s *EventService) modifiable(ev *event.Event) bool {
	return modifiableAt(ev, ev.EffectiveStatus(s.now()))
}

// modifiableAt is modifiable for the effective status already read.
func modifiableAt(ev *event.Event, status lifecycle.Status) bool {
	return status == lifecycle.Open && ev.AllowModification
}

// registrationView reads the clock once: the status the view carries and
// what a registrant may do are the same moment's (RG-15).
func (s *EventService) registrationView(ev *event.Event, r *event.Registration) *RegistrationView {
	status := ev.EffectiveStatus(s.now())
	canModify := modifiableAt(ev, status)
	return &RegistrationView{
		Registration: r,
		Event:        ev,
		EventStatus:  status,
		Subtotal:     r.Subtotal(),
		Summary:      r.Summary(),
		CanModify:    canModify,
		CanCancel:    canModify && !r.HasConfirmedPayment() && !r.HasAttended(),
	}
}

// checkRegistrationItems validates the request's items (A-14: no item
// twice; RG-02: at least one seat each) and returns their IDs, sorted; the
// error is reported after the event checks.
func checkRegistrationItems(items []RegistrationItemInput) ([]string, []RegistrationItemInput, error) {
	ids := make([]string, 0, len(items))
	seen := make(map[string]bool, len(items))
	var err error
	for _, it := range items {
		if seen[it.EventItemID] {
			err = fmt.Errorf("%w: 同一個項目出現兩次", ErrInvalidArgument)
			break
		}
		seen[it.EventItemID] = true
		if it.Quantity < 1 {
			err = fmt.Errorf("%w: 名額數至少是 1", ErrInvalidArgument)
			break
		}
		if err = event.CheckItemQuantity(it.Quantity); err != nil {
			break
		}
		ids = append(ids, it.EventItemID)
	}
	slices.Sort(ids)
	wants := slices.Clone(items)
	slices.SortFunc(wants, func(a, b RegistrationItemInput) int { return cmp.Compare(a.EventItemID, b.EventItemID) })
	return ids, wants, err
}

// cancelBlocker is RG-10's member condition with AT-02, in A-14's order:
// modifiable, then no confirmed payment, then no seat arrived.
func (s *EventService) cancelBlocker(ev *event.Event, r *event.Registration) error {
	switch {
	case !s.modifiable(ev):
		return domainerr.WithReason(ErrFailedPrecondition, domainerr.ReasonNotModifiable, "這個活動目前不能修改或取消報名")
	case r.HasConfirmedPayment():
		return domainerr.WithReason(ErrFailedPrecondition, domainerr.ReasonHasConfirmedPayment, "已有確認的付款，不能取消報名，請聯絡主辦人")
	case r.HasAttended():
		return belowAttended()
	}
	return nil
}

func belowAttended() error {
	return domainerr.WithReason(ErrFailedPrecondition, domainerr.ReasonBelowAttended, "已有報到的名額，不能減少或取消")
}

// SaveMyRegistration creates or changes the caller's registration for the
// event (A-14). It returns the registration as stored, or cancelled when an
// empty list removed it.
func (s *EventService) SaveMyRegistration(ctx context.Context, in SaveMyRegistrationInput) (*RegistrationView, bool, error) {
	c := callerOf(ctx)
	if !c.ok {
		return nil, false, ErrUnauthorized
	}
	contact, contactErr := checkContact(in.Contact)
	itemIDs, wants, inputErr := checkRegistrationItems(in.Items)
	cancel := len(in.Items) == 0
	var visible bool
	return s.saveRegistration(ctx, c.id, in.EventID, itemIDs, func(ev *event.Event) (*event.Registration, error) {
		visible = c.visible(ev)
		if cancel {
			// The same path as CancelRegistration (A-14): change decides,
			// with nothing inserted.
			return nil, nil
		}
		if !visible {
			return nil, ErrNotFound
		}
		// AZ-01 first: an item of another event is not found, whatever else
		// is wrong with the request. The repository checks it again under
		// the item locks.
		for _, id := range itemIDs {
			if !slices.ContainsFunc(ev.Items, func(it *event.Item) bool { return it.ID == id }) {
				return nil, ErrNotFound
			}
		}
		if ev.EffectiveStatus(s.now()) != lifecycle.Open {
			return nil, domainerr.WithReason(ErrFailedPrecondition, domainerr.ReasonNotOpen, "活動目前沒有開放報名")
		}
		if contactErr != nil {
			return nil, contactErr
		}
		if inputErr != nil {
			return nil, inputErr
		}
		code, _, err := auth.NewSecret()
		if err != nil {
			return nil, err
		}
		now := s.now()
		return &event.Registration{
			ID: uuid.NewString(), EventID: ev.ID, UserID: c.id,
			ContactPlatform: contact.Platform, ContactHandle: contact.Handle, Note: contact.Note,
			CheckinCode: code, CreatedAt: now, UpdatedAt: now,
		}, nil
	}, func(tx event.RegistrationTx, ev *event.Event, items map[string]*event.LockedItem, r *event.Registration, isNew bool) (bool, error) {
		if cancel {
			switch {
			case r != nil:
				return true, s.cancelBlocker(ev, r)
			case visible:
				return false, fmt.Errorf("%w: 請至少選一個項目", ErrInvalidArgument)
			}
			return false, ErrNotFound
		}
		if r.User.Deleted() {
			return false, ErrUnauthorized
		}
		if !isNew && !ev.AllowModification {
			return false, domainerr.WithReason(ErrFailedPrecondition, domainerr.ReasonNotModifiable, "這個活動不開放修改報名")
		}
		now := s.now()
		if ev.NoticeText != "" && r.NoticeAgreedAt == nil {
			if !in.NoticeAgreed {
				return false, domainerr.WithReason(ErrInvalidArgument, domainerr.ReasonNoticeRequired, "請先閱讀並同意注意事項")
			}
			r.NoticeAgreedAt = &now
		}
		if err := applySeats(tx, items, r, wants); err != nil {
			return false, err
		}
		r.ContactPlatform, r.ContactHandle, r.Note = contact.Platform, contact.Handle, contact.Note
		r.DiscountAmount = event.DiscountFor(ev.Discounts, r.Items)
		r.UpdatedAt = now
		return false, nil
	})
}

// applySeats sets r's items to wants with the items locked (A-14): within
// the cap (A-4), one seat a person unless the item allows more (RG-02),
// never below the seats arrived (AT-02); a kept item keeps its price
// (RG-07), a new one takes the item's price.
func applySeats(tx event.RegistrationTx, items map[string]*event.LockedItem, r *event.Registration, wants []RegistrationItemInput) error {
	next := make([]*event.RegistrationItem, 0, len(wants))
	for _, w := range wants {
		item := items[w.EventItemID]
		if !item.AllowMultiple && w.Quantity > 1 {
			return fmt.Errorf("%w: 「%s」每人只能報 1 個名額", ErrInvalidArgument, item.Name)
		}
		line := r.Item(item.ID)
		old := 0
		if line != nil {
			old = line.Quantity
		} else {
			line = &event.RegistrationItem{EventItemID: item.ID, UnitPrice: item.Price}
		}
		if w.Quantity > old && item.MaxParticipants != nil {
			used, err := tx.UsedSeats(item.ID)
			if err != nil {
				return err
			}
			if used+w.Quantity-old > *item.MaxParticipants {
				left := max(*item.MaxParticipants-used, 0)
				return domainerr.WithDetail(ErrResourceExhausted,
					domainerr.Detail{Reason: domainerr.ReasonQuantityExceeded, EventItemID: item.ID, Remaining: left},
					fmt.Sprintf("「%s」名額不足，還剩 %d 個", item.Name, left))
			}
		}
		if w.Quantity < line.AttendedQuantity {
			return belowAttended()
		}
		line.Quantity = w.Quantity
		next = append(next, line)
	}
	for _, it := range r.Items {
		kept := slices.ContainsFunc(next, func(n *event.RegistrationItem) bool { return n.EventItemID == it.EventItemID })
		if !kept && it.AttendedQuantity > 0 {
			return belowAttended()
		}
	}
	if err := event.CheckSubtotal(next); err != nil {
		return err
	}
	r.Items = next
	return nil
}

// registrationSave is a repository save of one registration, named by key: a
// member's by the user (SaveRegistration), a walk-in's by its ID
// (SaveWalkInRegistration).
type registrationSave func(ctx context.Context, eventID, key string, itemIDs []string,
	prepare func(ev *event.Event) (*event.Registration, error),
	change func(tx event.RegistrationTx, ev *event.Event, items map[string]*event.LockedItem, r *event.Registration, isNew bool) (bool, error),
) (*event.Registration, *event.Event, error)

// saveRegistration saves a member's registration and makes the view.
func (s *EventService) saveRegistration(ctx context.Context, userID, eventID string, itemIDs []string,
	prepare func(ev *event.Event) (*event.Registration, error),
	change func(tx event.RegistrationTx, ev *event.Event, items map[string]*event.LockedItem, r *event.Registration, isNew bool) (bool, error),
) (*RegistrationView, bool, error) {
	return s.saveWith(ctx, s.repo.SaveRegistration, eventID, userID, itemIDs, prepare, change)
}

// saveWith runs the repository save and makes the view.
func (s *EventService) saveWith(ctx context.Context, save registrationSave, eventID, key string, itemIDs []string,
	prepare func(ev *event.Event) (*event.Registration, error),
	change func(tx event.RegistrationTx, ev *event.Event, items map[string]*event.LockedItem, r *event.Registration, isNew bool) (bool, error),
) (*RegistrationView, bool, error) {
	var removed bool
	stored, ev, err := save(ctx, eventID, key, itemIDs, prepare,
		func(tx event.RegistrationTx, ev *event.Event, items map[string]*event.LockedItem, r *event.Registration, isNew bool) (bool, error) {
			remove, err := change(tx, ev, items, r, isNew)
			removed = remove
			return remove, err
		})
	if err != nil {
		return nil, false, err
	}
	if removed {
		return nil, true, nil
	}
	return s.registrationView(ev, stored), false, nil
}

// CancelRegistration removes the caller's registration: the same path as
// saving an empty list (A-14, RG-10).
func (s *EventService) CancelRegistration(ctx context.Context, registrationID string) error {
	c := callerOf(ctx)
	if !c.ok {
		return ErrUnauthorized
	}
	eventID, userID, err := s.repo.RegistrationOwner(ctx, registrationID)
	if err != nil {
		return err
	}
	if userID != c.id {
		return ErrNotFound
	}
	_, _, err = s.saveRegistration(ctx, c.id, eventID, nil,
		func(*event.Event) (*event.Registration, error) { return nil, nil },
		func(_ event.RegistrationTx, ev *event.Event, _ map[string]*event.LockedItem, r *event.Registration, _ bool) (bool, error) {
			if r == nil || r.ID != registrationID {
				return false, ErrNotFound
			}
			return true, s.cancelBlocker(ev, r)
		})
	return err
}

// GetMyEventRegistration returns the caller's registration for the event,
// or nil when there is none. The event must be visible to the caller,
// except that a registrant always sees their registration (as OR-14).
func (s *EventService) GetMyEventRegistration(ctx context.Context, eventID string) (*RegistrationView, error) {
	c := callerOf(ctx)
	if !c.ok {
		return nil, ErrUnauthorized
	}
	r, ev, err := s.repo.GetUserRegistration(ctx, eventID, c.id)
	if err != nil {
		return nil, err
	}
	if r == nil {
		if !c.visible(ev) {
			return nil, ErrNotFound
		}
		return nil, nil
	}
	return s.registrationView(ev, r), nil
}

// GetMyRegistrations lists the caller's registrations, newest first.
func (s *EventService) GetMyRegistrations(ctx context.Context, limit, offset int) ([]*RegistrationView, int, error) {
	c := callerOf(ctx)
	if !c.ok {
		return nil, 0, ErrUnauthorized
	}
	limit, offset = pageBounds(limit, offset)
	regs, events, total, err := s.repo.ListUserRegistrations(ctx, c.id, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	out := make([]*RegistrationView, 0, len(regs))
	for _, r := range regs {
		out = append(out, s.registrationView(events[r.EventID], r))
	}
	return out, total, nil
}
