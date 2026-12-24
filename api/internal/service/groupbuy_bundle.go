package service

import (
	"context"
	"strings"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

// ListPastBundles lists the bundle products of the group buys the caller
// created or manages, latest group buy first, to copy from (BD-08). A
// sysadmin gets only their own too. name, when not blank, keeps those of
// that name, compared trimmed; excludeGroupBuyID only narrows the list.
func (s *GroupBuyService) ListPastBundles(ctx context.Context, name, excludeGroupBuyID string, limit, offset int) ([]*groupbuy.PastBundle, int, error) {
	userID, _, err := checkLogin(ctx)
	if err != nil {
		return nil, 0, err
	}
	limit, offset = pageBounds(limit, offset)
	return s.repo.ListPastBundles(ctx, userID, strings.TrimSpace(name), excludeGroupBuyID, limit, offset)
}
