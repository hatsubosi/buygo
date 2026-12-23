package service

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/notify"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// Invite lifetimes (A-1c): 7 days unless asked, 30 days at most.
const (
	defaultInviteTTL = 7 * 24 * time.Hour
	maxInviteTTL     = 30 * 24 * time.Hour

	// maxFavoriteBatch is how many IDs one AddManagersFromFavorites takes:
	// a whole favourite list at most.
	maxFavoriteBatch = user.MaxFavoriteManagers
)

// CreateManagerInvite makes an invite link for a group buy (GB-07). Only the
// creator and sysadmins may (GB-09), in any status; an access token may not
// (TK-05), since anyone can accept the link. The secret is returned once; only
// its hash is stored.
func (s *GroupBuyService) CreateManagerInvite(ctx context.Context, groupBuyID string, expiresAt *time.Time) (*groupbuy.ManagerInvite, string, error) {
	userID, role, err := checkSession(ctx)
	if err != nil {
		return nil, "", err
	}
	now := s.now()
	expires, err := inviteExpiry(now, expiresAt)
	if err != nil {
		return nil, "", err
	}
	token, hash, err := auth.NewSecret()
	if err != nil {
		return nil, "", err
	}
	c := caller{id: userID, role: role, ok: true}
	inv, err := s.repo.CreateInvite(ctx, groupbuy.NewManagerInvite{
		ID:         uuid.New().String(),
		GroupBuyID: groupBuyID,
		TokenHash:  hash,
		CreatedBy:  userID,
		ExpiresAt:  expires,
		CreatedAt:  now,
	}, func(gb *groupbuy.GroupBuy) error {
		return creatorOnlyCheck(c, gb)
	})
	if err != nil {
		return nil, "", err
	}
	return inv, token, nil
}

// RevokeManagerInvite makes an unused invite unusable. The invite is found
// by its ID and the permission is checked on the group buy it belongs to
// (AZ-01); an event invite is NotFound. Revoking twice succeeds.
func (s *GroupBuyService) RevokeManagerInvite(ctx context.Context, inviteID string) error {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return err
	}
	c := caller{id: userID, role: role, ok: true}
	return s.repo.RevokeInvite(ctx, inviteID, s.now(), func(gb *groupbuy.GroupBuy) error {
		// An invite ID does not say which group buy it belongs to, so
		// someone who does not run that group buy learns nothing about it.
		return revokeInviteCheck(c, gb)
	})
}

// RemoveManager removes a manager (A-1d). Someone who is not the creator, a
// manager or a sysadmin gets NotFound for a group buy they cannot see and
// PermissionDenied for one they can (AZ-01); the creator and sysadmins remove
// anyone, a manager only themself (FM-04). The favourite-manager lists are
// not touched.
func (s *GroupBuyService) RemoveManager(ctx context.Context, groupBuyID, targetID string) error {
	userID, role, err := checkLogin(ctx)
	if err != nil {
		return err
	}
	c := caller{id: userID, role: role, ok: true}
	return s.repo.RemoveManager(ctx, groupBuyID, targetID, s.now(), func(gb *groupbuy.GroupBuy) error {
		return removeManagerCheck(c, gb, targetID)
	})
}

// AddManagersFromFavorites makes people from the caller's own favourite list
// managers right away (A-1d, FM-02) and returns every manager afterwards.
// Only the creator and sysadmins may, in any status, and an access token may
// not (TK-05); a sysadmin uses their own
// list. The permission is checked first, then the size of the request.
func (s *GroupBuyService) AddManagersFromFavorites(ctx context.Context, groupBuyID string, userIDs []string) ([]*user.User, error) {
	userID, role, err := checkSession(ctx)
	if err != nil {
		return nil, err
	}
	c := caller{id: userID, role: role, ok: true}
	gb, err := s.repo.AddManagersFromFavorites(ctx, groupBuyID, userID, uniqueIDs(userIDs), func(gb *groupbuy.GroupBuy) error {
		if err := creatorOnlyCheck(c, gb); err != nil {
			return err
		}
		return checkFavoriteBatch(userIDs)
	}, runNotices(s.mailOn, notify.KindManagerAdded, userID, groupBuyID, s.now(), uniqueIDs(userIDs)...)...)
	if err != nil {
		return nil, err
	}
	return gb.Managers, nil
}

// PurgeExpiredInvites deletes the invites that expired 30 days before now or
// earlier and returns how many (A-13).
func (s *GroupBuyService) PurgeExpiredInvites(ctx context.Context, now time.Time) (int64, error) {
	return s.repo.PurgeExpiredInvites(ctx, now)
}
