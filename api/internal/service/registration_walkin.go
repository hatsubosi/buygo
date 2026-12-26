package service

import (
	"context"
	"fmt"
	"strings"
	"unicode"

	"github.com/google/uuid"

	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

// Walk-in registrations (RG-21 to RG-23): a person at the venue who has no
// account. The people who run the event add and change them; nobody owns one.

// maxWalkInNameRunes is the longest typed name (RG-21); the column checks it too.
const maxWalkInNameRunes = 50

// WalkInInput is a walk-in's typed name, the complete list of items and the
// note.
type WalkInInput struct {
	Name  string
	Items []RegistrationItemInput
	Note  string
}

// walkInRequest is a WalkInInput checked; err is reported after the
// permission, archived and item checks.
type walkInRequest struct {
	name, note string
	itemIDs    []string
	wants      []RegistrationItemInput
	err        error
}

func checkWalkIn(in WalkInInput) walkInRequest {
	req := walkInRequest{name: strings.TrimSpace(in.Name), note: in.Note}
	var itemsErr error
	req.itemIDs, req.wants, itemsErr = checkRegistrationItems(in.Items)
	switch {
	case itemsErr != nil:
		req.err = itemsErr
	case req.name == "":
		req.err = fmt.Errorf("%w: 請填寫名字", ErrInvalidArgument)
	case len(in.Items) == 0:
		req.err = fmt.Errorf("%w: 請至少選一個項目；要移除報名請用移除", ErrInvalidArgument)
	case strings.ContainsFunc(req.name, lineBreaking):
		req.err = fmt.Errorf("%w: 名字不能有控制字元", ErrInvalidArgument)
	case !strings.ContainsFunc(req.name, visible):
		req.err = fmt.Errorf("%w: 請填寫名字", ErrInvalidArgument)
	case strings.ContainsFunc(req.note, controlInNote):
		req.err = fmt.Errorf("%w: 備註不能有控制字元", ErrInvalidArgument)
	default:
		req.err = groupbuy.CheckRunes("名字", req.name, maxWalkInNameRunes)
		if req.err == nil {
			req.err = groupbuy.CheckRunes("備註", req.note, groupbuy.MaxOrderNoteRunes)
		}
	}
	return req
}

// lineBreaking is what a one-line name cannot hold: a control character or
// Unicode's line and paragraph separators.
func lineBreaking(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Zl, unicode.Zp) }

// visible: a letter, number, punctuation mark or symbol, other than the
// ones Unicode puts in those classes but draws as nothing (the Hangul
// fillers and the blank braille pattern). Spaces and zero-width characters
// alone are no name.
func visible(r rune) bool {
	switch r {
	case '\u115f', '\u1160', '\u3164', '\uffa0', '\u2800':
		return false
	}
	return unicode.In(r, unicode.L, unicode.N, unicode.P, unicode.S)
}

// controlInNote is a control character other than a note's line breaks and tabs.
func controlInNote(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' }

// check is what both walk-in saves require of the event and the request once
// the caller's permission is established, in RG-21's order.
func (req walkInRequest) check(ev *event.Event) error {
	for _, id := range req.itemIDs {
		if !hasItem(ev, id) {
			return ErrNotFound
		}
	}
	return req.err
}

// AddWalkInRegistration registers a person with no account (RG-21), for the
// people who run the event, in any status but archived (RG-20). The seats
// follow the rules of every registration; there is no user, so no RG-18 and
// no notice.
func (s *EventService) AddWalkInRegistration(ctx context.Context, eventID string, in WalkInInput) (*RegistrationView, error) {
	c := callerOf(ctx)
	if !c.ok {
		return nil, ErrUnauthorized
	}
	req := checkWalkIn(in)
	id := uuid.NewString()
	v, _, err := s.saveWith(ctx, s.repo.SaveWalkInRegistration, eventID, id, req.itemIDs,
		func(ev *event.Event) (*event.Registration, error) {
			if err := checkRun(c, ev); err != nil {
				return nil, err
			}
			if err := checkRegistrationsNotFrozen(ev); err != nil {
				return nil, err
			}
			if err := req.check(ev); err != nil {
				return nil, err
			}
			code, _, err := auth.NewSecret()
			if err != nil {
				return nil, err
			}
			now := s.now()
			return &event.Registration{ID: id, EventID: ev.ID, WalkInName: req.name, CheckinCode: code, CreatedAt: now, UpdatedAt: now}, nil
		}, s.walkInChange(req))
	return v, err
}

// UpdateWalkInRegistration replaces a walk-in's name, items and note
// (RG-22). The event comes only from the row; a member's registration is
// refused (AdjustRegistration changes those).
func (s *EventService) UpdateWalkInRegistration(ctx context.Context, registrationID string, in WalkInInput) (*RegistrationView, error) {
	c := callerOf(ctx)
	if !c.ok {
		return nil, ErrUnauthorized
	}
	eventID, userID, err := s.repo.RegistrationOwner(ctx, registrationID)
	if err != nil {
		return nil, err
	}
	req := checkWalkIn(in)
	v, _, err := s.saveWith(ctx, s.repo.SaveWalkInRegistration, eventID, registrationID, req.itemIDs,
		func(ev *event.Event) (*event.Registration, error) {
			if err := checkRun(c, ev); err != nil {
				return nil, err
			}
			if err := checkRegistrationsNotFrozen(ev); err != nil {
				return nil, err
			}
			if userID != "" {
				return nil, fmt.Errorf("%w: 這是成員的報名，不是現場報名", ErrFailedPrecondition)
			}
			return nil, req.check(ev)
		}, s.walkInChange(req))
	return v, err
}

// walkInChange stores req on the walk-in's row; a row removed meanwhile is
// NotFound. The discount is recomputed at every save (RG-06).
func (s *EventService) walkInChange(req walkInRequest) func(event.RegistrationTx, *event.Event, map[string]*event.LockedItem, *event.Registration, bool) (bool, error) {
	return func(tx event.RegistrationTx, ev *event.Event, items map[string]*event.LockedItem, r *event.Registration, _ bool) (bool, error) {
		if r == nil {
			return false, ErrNotFound
		}
		if err := applySeats(tx, items, r, req.wants); err != nil {
			return false, err
		}
		r.WalkInName, r.Note = req.name, req.note
		r.DiscountAmount = event.DiscountFor(ev.Discounts, r.Items)
		r.UpdatedAt = s.now()
		return false, nil
	}
}
