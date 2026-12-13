package user

import (
	"context"
	"time"
)

// AccessToken is a personal API token. Only the SHA-256 of the token is stored.
type AccessToken struct {
	ID        string
	UserID    string
	Name      string
	TokenHash []byte
	ExpiresAt time.Time
	// RevokedAt and LastUsedAt are nil until set.
	RevokedAt  *time.Time
	LastUsedAt *time.Time
	CreatedAt  time.Time
}

// AccessTokenRepository Port. Callers generate IDs (uuid) and CreatedAt.
type AccessTokenRepository interface {
	Create(ctx context.Context, t *AccessToken) error
	// GetByTokenHash returns domainerr.ErrNotFound for an unknown hash. It
	// returns revoked and expired tokens too; the caller checks them.
	GetByTokenHash(ctx context.Context, hash []byte) (*AccessToken, error)
	// TouchLastUsed sets last_used_at; domainerr.ErrNotFound if the token is gone.
	TouchLastUsed(ctx context.Context, id string, at time.Time) error
	// Revoke sets revoked_at on the user's token (the first revocation time is
	// kept if it is already revoked); domainerr.ErrNotFound if the token does
	// not exist or belongs to another user.
	Revoke(ctx context.Context, userID, id string, at time.Time) error
	// ListByUser returns one page of the user's tokens, newest first, then by
	// ID, revoked ones included, and the total (PG-01).
	ListByUser(ctx context.Context, userID string, limit, offset int) ([]*AccessToken, int, error)
}
