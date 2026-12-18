package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/account"
	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
)

// AccountService lets users delete themselves (algorithms.md A-13c).
type AccountService struct {
	repo account.Repository
	now  func() time.Time
}

func NewAccountService(repo account.Repository, now func() time.Time) *AccountService {
	return &AccountService{repo: repo, now: now}
}

// GetMyDeletionBlockers lists what keeps the caller from deleting
// themselves (AU-16, AU-17); empty when nothing does.
func (s *AccountService) GetMyDeletionBlockers(ctx context.Context) ([]account.Blocker, error) {
	id, ok := auth.FromContext(ctx)
	if !ok {
		return nil, ErrUnauthorized
	}
	h, err := s.repo.Load(ctx, id.UserID)
	if err != nil {
		return nil, goneIsSignedOut(err)
	}
	return h.Blockers(s.now())
}

// DeleteMe deletes the caller for good (AU-15). confirmName must be their
// current display name; an access token may not call it (AU-17).
func (s *AccountService) DeleteMe(ctx context.Context, confirmName string) error {
	id, ok := auth.FromContext(ctx)
	if !ok {
		return ErrUnauthorized
	}
	if id.ViaToken {
		return ErrPermissionDenied
	}
	now := s.now()
	return goneIsSignedOut(s.repo.Delete(ctx, id.UserID, now, func(h *account.Holdings) error {
		return s.gate(h, now, &confirmName)
	}))
}

// ErrAlreadyDeleted is what DeleteForOperator says of a user who is already
// deleted: nothing to do, and not a failure.
var ErrAlreadyDeleted = errors.New("already deleted")

// DeletionBlockedError is a refused deletion with the reasons (AU-16, AU-17).
// It is a FailedPrecondition with DELETION_BLOCKED, as DeleteMe has always
// answered.
type DeletionBlockedError struct {
	Blockers []account.Blocker
}

func (e *DeletionBlockedError) Error() string { return deletionBlocked.Error() }

func (e *DeletionBlockedError) Unwrap() error { return deletionBlocked }

var deletionBlocked = domainerr.WithReason(ErrFailedPrecondition, domainerr.ReasonDeletionBlocked, "還有沒結束的訂單、報名、團購或活動，現在不能刪除")

// gate is what keeps a deletion from going ahead, read after the rows are
// locked: the same for DeleteMe and DeleteForOperator. confirmName is the
// one thing only a live request has; nil skips it.
func (s *AccountService) gate(h *account.Holdings, now time.Time, confirmName *string) error {
	if h.User.SuspendedAt != nil {
		return ErrPermissionDenied
	}
	if confirmName != nil && strings.TrimSpace(*confirmName) != h.User.DisplayName {
		return invalid("輸入的名稱和你的名稱不同")
	}
	blockers, err := h.Blockers(now)
	if err != nil {
		return err
	}
	if len(blockers) > 0 {
		return &DeletionBlockedError{Blockers: blockers}
	}
	return nil
}

// DeleteForOperator deletes the user as DeleteMe would (AU-20), for the
// operator of the host after a restore brought back someone who had deleted
// themselves. There is no caller: no session, no access token, no name to
// confirm. Everything else DeleteMe looks at is looked at here, by the same
// code. ErrAlreadyDeleted when the user was deleted before, ErrNotFound when
// there never was such a user, *DeletionBlockedError when the rules refuse.
func (s *AccountService) DeleteForOperator(ctx context.Context, userID string) error {
	now := s.now()
	err := s.repo.Delete(ctx, userID, now, func(h *account.Holdings) error { return s.gate(h, now, nil) })
	if !errors.Is(err, ErrNotFound) {
		return err
	}
	deleted, derr := s.repo.IsDeleted(ctx, userID)
	if derr != nil {
		return derr
	}
	if deleted {
		return ErrAlreadyDeleted
	}
	return ErrNotFound
}

// goneIsSignedOut: a caller who is not found deleted themselves in another
// request, so this one comes from nobody.
func goneIsSignedOut(err error) error {
	if errors.Is(err, ErrNotFound) {
		return ErrUnauthorized
	}
	return err
}
