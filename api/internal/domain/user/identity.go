package user

import (
	"context"
	"errors"
	"time"
)

// Provider is a way to log in: a linked login provider.
type Provider string

const (
	ProviderDiscord Provider = "discord"
	ProviderLine    Provider = "line"
	ProviderGoogle  Provider = "google"
	ProviderApple   Provider = "apple"
	// ProviderDev is the development-only fake login.
	ProviderDev Provider = "dev"
)

// Valid reports whether p is one of the five providers.
func (p Provider) Valid() bool {
	switch p {
	case ProviderDiscord, ProviderLine, ProviderGoogle, ProviderApple, ProviderDev:
		return true
	}
	return false
}

// ErrIdentityExists is returned by IdentityRepository.Create when the
// (provider, subject) pair is already linked to someone, or the user already
// has an identity for that provider.
var ErrIdentityExists = errors.New("identity already exists")

// Identity links a user to an account at a login provider.
type Identity struct {
	ID       string
	UserID   string
	Provider Provider
	// Subject is the provider's own id for the account.
	Subject   string
	CreatedAt time.Time
}

// IdentityRepository Port. Callers generate IDs (uuid) and set CreatedAt
// from the injected clock.
type IdentityRepository interface {
	// Create stores the identity; ErrIdentityExists on a UNIQUE conflict.
	Create(ctx context.Context, identity *Identity) error
	// GetByProviderSubject returns domainerr.ErrNotFound when nothing is linked.
	GetByProviderSubject(ctx context.Context, provider Provider, subject string) (*Identity, error)
	// ListByUser returns the user's identities, oldest first.
	ListByUser(ctx context.Context, userID string) ([]*Identity, error)
	// Delete unlinks the user's identity for the provider;
	// domainerr.ErrNotFound when there is none.
	Delete(ctx context.Context, userID string, provider Provider) error
	// DeleteUnlessLast unlinks the user's identity for the provider unless
	// it is the user's only one (AU-04): domainerr.ErrNotFound when there is
	// none, domainerr.ErrLastIdentity when it is the last. Concurrent calls
	// for the same user are serialized, so they cannot remove the last two.
	DeleteUnlessLast(ctx context.Context, userID string, provider Provider) error
}
