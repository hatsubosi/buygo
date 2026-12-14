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
		if h.User.SuspendedAt != nil {
			return ErrPermissionDenied
		}
		if strings.TrimSpace(confirmName) != h.User.DisplayName {
			return invalid("輸入的名稱和你的名稱不同")
		}
		blockers, err := h.Blockers(now)
		if err != nil {
			return err
		}
		if len(blockers) > 0 {
			return domainerr.WithReason(ErrFailedPrecondition, domainerr.ReasonDeletionBlocked, "還有沒結束的訂單、報名、團購或活動，現在不能刪除")
		}
		return nil
	}))
}

// goneIsSignedOut: a caller who is not found deleted themselves in another
// request, so this one comes from nobody.
func goneIsSignedOut(err error) error {
	if errors.Is(err, ErrNotFound) {
		return ErrUnauthorized
	}
	return err
}
