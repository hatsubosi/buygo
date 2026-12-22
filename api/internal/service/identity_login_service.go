package service

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// Link refusals (A-13), each shown to the user as an error code.
var (
	// ErrIdentityTaken: the external account is linked to another user.
	ErrIdentityTaken = errors.New("identity belongs to another user")
	// ErrProviderAlreadyLinked: the user already linked a different account
	// of the same provider.
	ErrProviderAlreadyLinked = errors.New("user already linked another account of this provider")
)

const (
	maxDisplayNameRunes = 50
	maxAvatarURLLength  = 2000
	// fallbackDisplayName is used when the provider gives no name at all.
	fallbackDisplayName = "使用者"
)

// ExternalProfile is the account a login provider vouched for.
type ExternalProfile struct {
	Subject     string
	DisplayName string
	// AccountName is the provider's separate user name (Discord), used
	// when the display name is empty.
	AccountName string
	AvatarURL   string
	Email       string
}

// IdentityLoginService turns a provider login into a BuyGo user, and links
// further identities to a user (A-13 callback).
type IdentityLoginService struct {
	users      user.Repository
	identities user.IdentityRepository
	now        func() time.Time
}

func NewIdentityLoginService(users user.Repository, identities user.IdentityRepository, now func() time.Time) *IdentityLoginService {
	return &IdentityLoginService{users: users, identities: identities, now: now}
}

// Login returns the user behind (provider, subject), creating the user and
// the identity on the first login (AU-01). An existing user's name, avatar
// and email are never updated (AU-13). The caller checks suspension.
func (s *IdentityLoginService) Login(ctx context.Context, provider user.Provider, p ExternalProfile) (*user.User, error) {
	ident, err := s.identities.GetByProviderSubject(ctx, provider, p.Subject)
	if errors.Is(err, domainerr.ErrNotFound) {
		ident, err = s.createUser(ctx, provider, p)
	}
	if err != nil {
		return nil, err
	}
	return s.users.GetByID(ctx, ident.UserID)
}

func (s *IdentityLoginService) createUser(ctx context.Context, provider user.Provider, p ExternalProfile) (*user.Identity, error) {
	now := s.now()
	u := &user.User{
		ID:          uuid.New().String(),
		DisplayName: CleanDisplayName(p.DisplayName, p.AccountName),
		Email:       p.Email,
		Role:        user.RoleUser,
		CreatedAt:   now,
	}
	// Discord and Google hand over an address only when they verified it;
	// LINE says nothing about it, so the person has to confirm it (NT-02).
	if p.Email != "" && (provider == user.ProviderDiscord || provider == user.ProviderGoogle) {
		u.EmailConfirmedAt = &now
	}
	if len(p.AvatarURL) <= maxAvatarURLLength {
		u.AvatarURL = p.AvatarURL
	}
	if err := s.users.Create(ctx, u); err != nil {
		return nil, err
	}
	ident := &user.Identity{ID: uuid.New().String(), UserID: u.ID, Provider: provider, Subject: p.Subject, CreatedAt: now}
	err := s.identities.Create(ctx, ident)
	if errors.Is(err, user.ErrIdentityExists) {
		// A concurrent first login with the same account won; use its user.
		// The user created here stays unused.
		return s.identities.GetByProviderSubject(ctx, provider, p.Subject)
	}
	if err != nil {
		return nil, err
	}
	return ident, nil
}

// Link attaches (provider, subject) to userID (AU-03). Linking an identity
// the user already has is a no-op.
func (s *IdentityLoginService) Link(ctx context.Context, userID string, provider user.Provider, subject string) error {
	ident, err := s.identities.GetByProviderSubject(ctx, provider, subject)
	switch {
	case err == nil && ident.UserID == userID:
		return nil
	case err == nil:
		return ErrIdentityTaken
	case !errors.Is(err, domainerr.ErrNotFound):
		return err
	}

	mine, err := s.identities.ListByUser(ctx, userID)
	if err != nil {
		return err
	}
	for _, i := range mine {
		if i.Provider == provider {
			return ErrProviderAlreadyLinked
		}
	}

	err = s.identities.Create(ctx, &user.Identity{
		ID: uuid.New().String(), UserID: userID, Provider: provider, Subject: subject, CreatedAt: s.now(),
	})
	if errors.Is(err, user.ErrIdentityExists) {
		// Lost a race: someone linked it, or this user linked the provider.
		// Re-check to give the right answer.
		ident, gerr := s.identities.GetByProviderSubject(ctx, provider, subject)
		if gerr == nil && ident.UserID == userID {
			return nil
		}
		if gerr == nil {
			return ErrIdentityTaken
		}
		return ErrProviderAlreadyLinked
	}
	return err
}

// CleanDisplayName applies A-13's cleanup, done once when a user is created:
// the trimmed display name, else the trimmed account name, else 使用者; at
// most 50 characters.
func CleanDisplayName(displayName, accountName string) string {
	name := strings.TrimSpace(strings.ToValidUTF8(displayName, ""))
	if name == "" {
		name = strings.TrimSpace(strings.ToValidUTF8(accountName, ""))
	}
	if name == "" {
		return fallbackDisplayName
	}
	if utf8.RuneCountInString(name) > maxDisplayNameRunes {
		name = string([]rune(name)[:maxDisplayNameRunes])
	}
	return name
}
