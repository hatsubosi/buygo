package service

import (
	"context"

	"github.com/google/uuid"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

// AddTrackingNumber records a tracking number for the group buy (overseas)
// or an order (domestic) and returns every number of that owner, oldest
// first (TN-01 to TN-04). Archived group buys are no obstacle (TN-06).
func (s *GroupBuyService) AddTrackingNumber(ctx context.Context, target groupbuy.TrackingTarget, number, note string) ([]*groupbuy.TrackingNumber, error) {
	if err := target.Check(); err != nil {
		return nil, err
	}
	return s.writeTracking(ctx, target, "", func(c caller, gb *groupbuy.GroupBuy, current []*groupbuy.TrackingNumber, _ *groupbuy.TrackingNumber) (*groupbuy.TrackingWrite, error) {
		number, note, err := groupbuy.CheckTracking(number, note)
		if err != nil {
			return nil, err
		}
		if err := groupbuy.CheckTrackingRoom(target.OrderID != "", len(current)); err != nil {
			return nil, err
		}
		now := s.now()
		n := &groupbuy.TrackingNumber{
			ID: uuid.NewString(), OrderID: target.OrderID, Number: number, Note: note,
			CreatedBy: c.id, CreatedAt: now, UpdatedAt: now,
		}
		if target.OrderID == "" {
			n.GroupBuyID = gb.ID
		}
		return &groupbuy.TrackingWrite{Insert: n}, nil
	})
}

// UpdateTrackingNumber changes a number and its note (TN-02).
func (s *GroupBuyService) UpdateTrackingNumber(ctx context.Context, id, number, note string) ([]*groupbuy.TrackingNumber, error) {
	return s.writeTracking(ctx, groupbuy.TrackingTarget{}, id, func(_ caller, _ *groupbuy.GroupBuy, _ []*groupbuy.TrackingNumber, existing *groupbuy.TrackingNumber) (*groupbuy.TrackingWrite, error) {
		number, note, err := groupbuy.CheckTracking(number, note)
		if err != nil {
			return nil, err
		}
		edited := *existing
		edited.Number, edited.Note, edited.UpdatedAt = number, note, s.now()
		return &groupbuy.TrackingWrite{Update: &edited}, nil
	})
}

// DeleteTrackingNumber removes a number.
func (s *GroupBuyService) DeleteTrackingNumber(ctx context.Context, id string) ([]*groupbuy.TrackingNumber, error) {
	return s.writeTracking(ctx, groupbuy.TrackingTarget{}, id, func(caller, *groupbuy.GroupBuy, []*groupbuy.TrackingNumber, *groupbuy.TrackingNumber) (*groupbuy.TrackingWrite, error) {
		return &groupbuy.TrackingWrite{DeleteID: id}, nil
	})
}

// writeTracking runs one change as a logged-in caller (access tokens too).
// The permission check runs inside, after the owner's row is locked
// (AZ-01: the IDs decide which group buy is checked; for a tracking number's
// own ID, anyone who cannot manage it gets NotFound); there is no archived
// check (TN-06).
func (s *GroupBuyService) writeTracking(ctx context.Context, target groupbuy.TrackingTarget, id string,
	change func(c caller, gb *groupbuy.GroupBuy, current []*groupbuy.TrackingNumber, existing *groupbuy.TrackingNumber) (*groupbuy.TrackingWrite, error),
) ([]*groupbuy.TrackingNumber, error) {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return nil, err
	}
	c := caller{id: userID, role: role, ok: true}
	return s.repo.WriteTrackingNumber(ctx, target, id, func(gb *groupbuy.GroupBuy, current []*groupbuy.TrackingNumber, existing *groupbuy.TrackingNumber) (*groupbuy.TrackingWrite, error) {
		if id != "" {
			// A tracking number's ID is data only the people who run the
			// group buy may see (A-13 rule 5): anyone else gets NotFound.
			if !c.canManage(gb) {
				return nil, ErrNotFound
			}
		} else if err := checkFulfillmentRead(c, gb); err != nil {
			return nil, err
		}
		return change(c, gb, current, existing)
	})
}
