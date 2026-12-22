package service

import (
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/lifecycle"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// What group buys and events share: who may see and run them, how their
// status changes (A-1), and their manager invites (A-1c, A-1d).

// managed is a group buy or an event, as the permission checks see it.
type managed interface {
	ManagerChecker
	Owner() string
	Lifecycle() lifecycle.Status
}

func (c caller) canManage(m managed) bool {
	return c.ok && canManage(c.role, c.id, m)
}

// isCreator: the creator, or a sysadmin (GB-12).
func (c caller) isCreator(m managed) bool {
	return c.ok && (c.role == user.RoleSysAdmin || m.Owner() == c.id)
}

// visible applies GB-05 and GB-06: drafts and archived ones are seen only by
// the people who run them. Reading one also has readable's exception.
func (c caller) visible(m managed) bool {
	switch m.Lifecycle() {
	case lifecycle.Open, lifecycle.Closed:
		return true
	}
	return c.canManage(m)
}

// readable is visible, plus GB-06's exception: an archived one stays
// readable to those with an order or a registration in it (joined).
func (c caller) readable(m managed, joined bool) bool {
	return c.visible(m) || joined && m.Lifecycle() == lifecycle.Archived
}

// managedPaymentCheck lets the people who run m record, confirm or reject
// payments, and write an order's adjustments (AZ-01). A request naming
// someone else's payment record or adjustment is NotFound, as invites are:
// only those who run m and the record's owner see it. Otherwise m hidden is
// NotFound and m visible PermissionDenied.
// byRecord says the request named a record, not the order or registration;
// recordOwner is then the owner of what the record is on. An empty owner (a
// walk-in's, RG-23) is nobody: it matches no caller.
func managedPaymentCheck(c caller, m managed, byRecord bool, recordOwner string) error {
	switch {
	case c.canManage(m):
		return nil
	case byRecord && recordOwner != c.id, !c.visible(m):
		return ErrNotFound
	}
	return ErrPermissionDenied
}

// checkStatusRequest checks a status change request before anything is
// loaded: a known target, and a deadline change only when opening.
func checkStatusRequest(to lifecycle.Status, newDeadline *time.Time, clearDeadline bool, now time.Time) error {
	if !to.Valid() {
		return invalid("status 必須是草稿、開放中、已截止或已封存")
	}
	if newDeadline != nil && clearDeadline {
		return invalid("new_deadline 與 clear_deadline 不能同時給")
	}
	if (newDeadline != nil || clearDeadline) && to != lifecycle.Open {
		return invalid("只有改成開放中時才能同時改截止時間")
	}
	if newDeadline != nil && !newDeadline.After(now) {
		return invalid("新的截止時間必須在現在之後")
	}
	return nil
}

// statusChange is a status change being checked against one group buy or
// event, its row locked. noun names it in messages (團購, 活動).
type statusChange struct {
	noun          string
	c             caller
	m             managed
	deadline      *time.Time // the stored deadline
	now           time.Time
	to            lifecycle.Status
	newDeadline   *time.Time
	clearDeadline bool
}

// plan applies A-1's table and GB-04, after the caller was found to manage
// it: archiving and restoring are the creator's; an open one past its
// deadline may still be closed (so a later deadline edit does not reopen it
// by accident); opening must leave a deadline in the future. It returns the
// effective status it starts from and the deadline that results. The checks
// that depend on what it holds (ready to open, back to draft) are the
// caller's.
func (s statusChange) plan() (from lifecycle.Status, deadline *time.Time, err error) {
	from = lifecycle.Effective(s.m.Lifecycle(), s.deadline, s.now)
	if (from == lifecycle.Archived || s.to == lifecycle.Archived) && !s.c.isCreator(s.m) {
		return from, nil, ErrPermissionDenied
	}
	closingExpired := s.m.Lifecycle() == lifecycle.Open && from == lifecycle.Closed && s.to == lifecycle.Closed
	if !closingExpired && !lifecycle.TransitionAllowed(from, s.to) {
		return from, nil, failed(s.noun + "不能從「" + from.Label() + "」改成「" + s.to.Label() + "」")
	}
	deadline = s.deadline
	if s.to == lifecycle.Open {
		if s.newDeadline != nil {
			deadline = s.newDeadline
		} else if s.clearDeadline {
			deadline = nil
		}
		// GB-04: the deadline that results must not already have passed.
		if deadline != nil && !deadline.After(s.now) {
			return from, nil, failed("截止時間已經過了，請給新的截止時間，或清掉截止時間")
		}
	}
	return from, deadline, nil
}

// inviteExpiry is when a new invite expires (A-1c): 7 days unless asked,
// in the future, 30 days at most.
func inviteExpiry(now time.Time, expiresAt *time.Time) (time.Time, error) {
	if expiresAt == nil {
		return now.Add(defaultInviteTTL), nil
	}
	if !expiresAt.After(now) {
		return time.Time{}, invalid("到期時間必須在現在之後")
	}
	if expiresAt.After(now.Add(maxInviteTTL)) {
		return time.Time{}, invalid("邀請連結最長只能 30 天")
	}
	return *expiresAt, nil
}

// uniqueIDs drops repeated IDs, keeping the first of each.
func uniqueIDs(ids []string) []string {
	out := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// removeManagerCheck is RemoveManager's permission (A-1d, FM-04): NotFound
// for one the caller cannot see, PermissionDenied for one they see but do
// not run; the creator removes anyone, a manager only themself.
func removeManagerCheck(c caller, m managed, targetID string) error {
	if !c.visible(m) {
		return ErrNotFound
	}
	if !c.canManage(m) {
		return ErrPermissionDenied
	}
	if !c.isCreator(m) && targetID != c.id {
		return ErrPermissionDenied
	}
	return nil
}

// revokeInviteCheck is RevokeManagerInvite's permission: someone who does
// not run it learns nothing (NotFound, AZ-01); only the creator revokes.
func revokeInviteCheck(c caller, m managed) error {
	if !c.canManage(m) {
		return ErrNotFound
	}
	if !c.isCreator(m) {
		return ErrPermissionDenied
	}
	return nil
}

// creatorOnlyCheck is the permission of what only the creator does
// (GB-09): NotFound when the caller cannot see it, else PermissionDenied
// unless they are the creator.
func creatorOnlyCheck(c caller, m managed) error {
	if !c.visible(m) {
		return ErrNotFound
	}
	if !c.isCreator(m) {
		return ErrPermissionDenied
	}
	return nil
}

// manageCheck is the permission of what any manager does (AZ-01).
func manageCheck(c caller, m managed) error {
	if !c.visible(m) {
		return ErrNotFound
	}
	if !c.canManage(m) {
		return ErrPermissionDenied
	}
	return nil
}

// checkFavoriteBatch is the size check of AddManagersFromFavorites.
func checkFavoriteBatch(userIDs []string) error {
	if len(userIDs) < 1 || len(userIDs) > maxFavoriteBatch {
		return invalid("一次要加 1 到 %d 位管理員", maxFavoriteBatch)
	}
	return nil
}
