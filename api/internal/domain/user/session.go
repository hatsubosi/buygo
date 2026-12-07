package user

import (
	"context"
	"time"
)

// Session is a browser login. Only the SHA-256 of the cookie value is stored.
type Session struct {
	ID         string
	TokenHash  []byte
	UserID     string
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
}

// SessionRepository Port. Callers generate IDs (uuid) and every timestamp.
type SessionRepository interface {
	Create(ctx context.Context, s *Session) error
	// GetByTokenHash returns domainerr.ErrNotFound for an unknown hash. It
	// returns expired sessions too; the caller checks ExpiresAt.
	GetByTokenHash(ctx context.Context, hash []byte) (*Session, error)
	// Touch sets last_seen_at and expires_at; domainerr.ErrNotFound if the
	// session is gone.
	Touch(ctx context.Context, id string, lastSeenAt, expiresAt time.Time) error
	// Delete removes one session. Deleting a missing session is not an error
	// (logout twice, or an expired session deleted by two requests at once).
	Delete(ctx context.Context, id string) error
	// DeleteByTokenHash is Delete for the logout path, which only has the cookie.
	DeleteByTokenHash(ctx context.Context, hash []byte) error
	// DeleteByUser removes all of a user's sessions (suspension).
	DeleteByUser(ctx context.Context, userID string) error
	// PurgeExpired deletes sessions with expires_at <= now and returns how many.
	PurgeExpired(ctx context.Context, now time.Time) (int64, error)
}
