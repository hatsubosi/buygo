package service

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/hatsubosi/buygo/api/internal/domain/announcement"
	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// Limits of the announcements table's CHECKs (OR-18), in characters.
const (
	maxAnnouncementTitleRunes = 100
	maxAnnouncementBodyRunes  = 5000
)

// AnnouncementService serves the site-wide announcements: anyone reads the
// active ones, a sysadmin writes them (AN-01, AN-02).
type AnnouncementService struct {
	repo announcement.Repository
	now  func() time.Time
}

func NewAnnouncementService(repo announcement.Repository, now func() time.Time) *AnnouncementService {
	return &AnnouncementService{repo: repo, now: now}
}

// AnnouncementInput is what Create and Update take; an update replaces every field.
type AnnouncementInput struct {
	Title    string
	Body     string
	Pinned   bool
	StartsAt time.Time
	// EndsAt nil means the announcement never ends.
	EndsAt *time.Time
}

// ListAnnouncementsQuery is what a caller asks ListAnnouncements for.
// Limit 0 means the default page size.
type ListAnnouncementsQuery struct {
	IncludeInactive bool
	Limit, Offset   int
}

// requireAnnouncementWriter lets only a sysadmin signed in with a session
// through (AN-01); an access token may not (TK-05). It does not rely on the
// interceptor having refused tokens already.
func requireAnnouncementWriter(ctx context.Context) (auth.Identity, error) {
	id, ok := auth.FromContext(ctx)
	if !ok {
		return auth.Identity{}, ErrUnauthorized
	}
	if id.Role != user.RoleSysAdmin || id.ViaToken {
		return auth.Identity{}, ErrPermissionDenied
	}
	return id, nil
}

// List returns one page of announcements and how many match ignoring the
// paging. Everyone gets only the active ones (AN-02); include_inactive counts
// only for a sysadmin signed in with a session, and is ignored for anyone else.
func (s *AnnouncementService) List(ctx context.Context, q ListAnnouncementsQuery) ([]*announcement.Announcement, int, error) {
	if q.Limit < 0 || q.Offset < 0 {
		return nil, 0, invalid("limit and offset must not be negative")
	}
	limit := q.Limit
	if limit == 0 {
		limit = defaultUserPageLimit
	}
	limit = min(limit, maxUserPageLimit)
	includeInactive := false
	if id, ok := auth.FromContext(ctx); ok && q.IncludeInactive {
		includeInactive = id.Role == user.RoleSysAdmin && !id.ViaToken
	}
	return s.repo.List(ctx, announcement.ListFilter{Now: s.now(), IncludeInactive: includeInactive, Limit: limit, Offset: q.Offset})
}

// Create publishes an announcement (sysadmin only).
func (s *AnnouncementService) Create(ctx context.Context, in AnnouncementInput) (*announcement.Announcement, error) {
	actor, err := requireAnnouncementWriter(ctx)
	if err != nil {
		return nil, err
	}
	a, err := parseAnnouncement(in)
	if err != nil {
		return nil, err
	}
	now := s.now()
	a.ID, a.CreatedBy, a.CreatedAt, a.UpdatedAt = uuid.NewString(), actor.UserID, now, now
	if err := s.repo.Create(ctx, a); err != nil {
		return nil, err
	}
	return a, nil
}

// Update replaces an announcement's values (sysadmin only).
func (s *AnnouncementService) Update(ctx context.Context, id string, in AnnouncementInput) (*announcement.Announcement, error) {
	if _, err := requireAnnouncementWriter(ctx); err != nil {
		return nil, err
	}
	a, err := parseAnnouncement(in)
	if err != nil {
		return nil, err
	}
	a.ID, a.UpdatedAt = id, s.now()
	if err := s.repo.Update(ctx, a); err != nil {
		return nil, err
	}
	return a, nil
}

// Delete removes an announcement (sysadmin only).
func (s *AnnouncementService) Delete(ctx context.Context, id string) error {
	if _, err := requireAnnouncementWriter(ctx); err != nil {
		return err
	}
	return s.repo.Delete(ctx, id)
}

// parseAnnouncement checks the input and returns the announcement without
// an ID, creator or creation time. The title is stored trimmed, the body as
// given; both are counted in characters (OR-18).
func parseAnnouncement(in AnnouncementInput) (*announcement.Announcement, error) {
	title := strings.TrimSpace(in.Title)
	if n := utf8.RuneCountInString(title); n < 1 || n > maxAnnouncementTitleRunes {
		return nil, invalid("title 必填，最多 %d 字", maxAnnouncementTitleRunes)
	}
	if utf8.RuneCountInString(in.Body) > maxAnnouncementBodyRunes {
		return nil, invalid("body 最多 %d 字", maxAnnouncementBodyRunes)
	}
	if in.StartsAt.IsZero() {
		return nil, invalid("starts_at 必填")
	}
	if in.EndsAt != nil && !in.EndsAt.After(in.StartsAt) {
		return nil, invalid("ends_at 必須晚於 starts_at")
	}
	return &announcement.Announcement{
		Title: title, Body: in.Body, Pinned: in.Pinned, StartsAt: in.StartsAt, EndsAt: in.EndsAt,
	}, nil
}
