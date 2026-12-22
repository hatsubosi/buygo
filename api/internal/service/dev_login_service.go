package service

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// DevLoginService backs the development-only fake login (A-13).
type DevLoginService struct {
	users      user.Repository
	identities user.IdentityRepository
	now        func() time.Time
}

func NewDevLoginService(users user.Repository, identities user.IdentityRepository, now func() time.Time) *DevLoginService {
	return &DevLoginService{users: users, identities: identities, now: now}
}

// Login finds or creates the user behind the "dev" identity named name and
// sets the user's role to role. The same name is always the same user. A
// suspended user is returned unchanged: the caller must not start a session.
// name must already be trimmed and validated, and role valid.
func (s *DevLoginService) Login(ctx context.Context, name string, role user.Role) (*user.User, error) {
	ident, err := s.identities.GetByProviderSubject(ctx, user.ProviderDev, name)
	if errors.Is(err, domainerr.ErrNotFound) {
		ident, err = s.createUser(ctx, name, role)
	}
	if err != nil {
		return nil, err
	}

	u, err := s.users.GetByID(ctx, ident.UserID)
	if err != nil {
		return nil, err
	}
	if u.SuspendedAt != nil || u.Role == role {
		return u, nil
	}
	if err := s.users.SetRole(ctx, u.ID, role); err != nil {
		return nil, err
	}
	u.Role = role
	return u, nil
}

// createUser makes the user and its dev identity. When a concurrent login
// with the same name wins the identity, that identity is returned instead
// (the user created here stays unused).
func (s *DevLoginService) createUser(ctx context.Context, name string, role user.Role) (*user.Identity, error) {
	now := s.now()
	u := &user.User{ID: uuid.New().String(), DisplayName: name, Role: role, CreatedAt: now}
	if err := s.users.Create(ctx, u); err != nil {
		return nil, err
	}
	ident := &user.Identity{
		ID:        uuid.New().String(),
		UserID:    u.ID,
		Provider:  user.ProviderDev,
		Subject:   name,
		CreatedAt: now,
	}
	err := s.identities.Create(ctx, ident)
	if errors.Is(err, user.ErrIdentityExists) {
		return s.identities.GetByProviderSubject(ctx, user.ProviderDev, name)
	}
	if err != nil {
		return nil, err
	}
	return ident, nil
}
