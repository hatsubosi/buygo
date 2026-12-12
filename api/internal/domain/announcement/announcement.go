// Package announcement holds the site-wide announcements an administrator
// publishes on the home page (AN-01, AN-02).
package announcement

import (
	"context"
	"time"
)

// Announcement is one site-wide notice. It is active from StartsAt until
// EndsAt, or for good when EndsAt is nil.
type Announcement struct {
	ID    string
	Title string
	// Body is plain text; line breaks are kept.
	Body      string
	Pinned    bool
	StartsAt  time.Time
	EndsAt    *time.Time
	CreatedBy string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// ActiveAt reports whether the announcement is shown at now: it has started
// (StartsAt <= now) and has not ended (no EndsAt, or EndsAt > now).
func (a *Announcement) ActiveAt(now time.Time) bool {
	return !a.StartsAt.After(now) && (a.EndsAt == nil || a.EndsAt.After(now))
}

// ListFilter selects and pages the announcements to list. Limit must be
// positive; the service applies the default and the cap.
type ListFilter struct {
	// Now is the time "active" is judged at; it comes from the service's
	// injected clock, never from the database.
	Now time.Time
	// IncludeInactive also returns announcements not yet started or already ended.
	IncludeInactive bool
	Limit, Offset   int
}

// Repository Port: announcement storage.
type Repository interface {
	// List returns one page ordered pinned first, then StartsAt newest
	// first, then ID, and how many rows match the filter ignoring paging.
	List(ctx context.Context, f ListFilter) ([]*Announcement, int, error)
	// Create stores a. ID, CreatedBy and the three times are set by the caller.
	Create(ctx context.Context, a *Announcement) error
	// Update replaces Title, Body, Pinned, StartsAt, EndsAt and UpdatedAt of
	// the row with a.ID, then reads the whole row back into a (so CreatedBy
	// and CreatedAt are filled). domainerr.ErrNotFound if there is no such row.
	Update(ctx context.Context, a *Announcement) error
	// Delete removes the row; domainerr.ErrNotFound if there is no such row.
	Delete(ctx context.Context, id string) error
}
