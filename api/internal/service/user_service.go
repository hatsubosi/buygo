package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/organizer"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// TokenIssuer creates an access token and returns its plaintext.
// SessionService implements it.
type TokenIssuer interface {
	CreateAccessToken(ctx context.Context, userID, name string, expiresAt time.Time) (string, error)
}

// Me is the caller's own account.
type Me struct {
	User            *user.User
	Providers       []user.Provider
	ManagesAnything bool
}

// UserService serves the signed-in user's own account, access tokens, user
// lookup and, for sysadmins, user management.
type UserService struct {
	users      user.Repository
	identities user.IdentityRepository
	tokens     user.AccessTokenRepository
	management user.ManagementRepository
	admin      user.AdminRepository
	issuer     TokenIssuer
	now        func() time.Time
}

func NewUserService(users user.Repository, identities user.IdentityRepository, tokens user.AccessTokenRepository, management user.ManagementRepository, admin user.AdminRepository, issuer TokenIssuer, now func() time.Time) *UserService {
	return &UserService{users: users, identities: identities, tokens: tokens, management: management, admin: admin, issuer: issuer, now: now}
}

// Limits from OR-18 and the users / access_tokens CHECK constraints, in characters.
const (
	maxDisplayNameLen   = 50
	maxTokenNameLen     = 50
	maxContactHandleLen = 100
)

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidArgument, fmt.Sprintf(format, args...))
}

// managesAnythingChecker is what canManageAnything asks about the database.
type managesAnythingChecker interface {
	ManagesAnything(ctx context.Context, userID string) (bool, error)
}

// canManageAnything reports whether the caller is an organizer, a sysadmin,
// or the creator or a current manager of any group buy or event.
func canManageAnything(ctx context.Context, m managesAnythingChecker, userID string, role user.Role) (bool, error) {
	if user.CanManageAnything(role) {
		return true, nil
	}
	return m.ManagesAnything(ctx, userID)
}

func (s *UserService) canManageAnything(ctx context.Context, userID string, role user.Role) (bool, error) {
	return canManageAnything(ctx, s.management, userID, role)
}

// requireManager fails unless the caller may manage anything (TK-04).
func (s *UserService) requireManager(ctx context.Context) (auth.Identity, error) {
	id, ok := auth.FromContext(ctx)
	if !ok {
		return auth.Identity{}, ErrUnauthorized
	}
	manages, err := s.canManageAnything(ctx, id.UserID, id.Role)
	if err != nil {
		return auth.Identity{}, err
	}
	if !manages {
		return auth.Identity{}, ErrPermissionDenied
	}
	return id, nil
}

func (s *UserService) me(ctx context.Context, u *user.User) (*Me, error) {
	identities, err := s.identities.ListByUser(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	providers := make([]user.Provider, 0, len(identities))
	for _, i := range identities {
		providers = append(providers, i.Provider)
	}
	manages, err := s.canManageAnything(ctx, u.ID, u.Role)
	if err != nil {
		return nil, err
	}
	return &Me{User: u, Providers: providers, ManagesAnything: manages}, nil
}

// loadCaller returns the signed-in caller's identity and stored user.
func (s *UserService) loadCaller(ctx context.Context) (auth.Identity, *user.User, error) {
	id, ok := auth.FromContext(ctx)
	if !ok {
		return auth.Identity{}, nil, ErrUnauthorized
	}
	u, err := s.users.GetByID(ctx, id.UserID)
	if errors.Is(err, user.ErrNotFound) {
		return auth.Identity{}, nil, ErrNotFound
	}
	if err != nil {
		return auth.Identity{}, nil, err
	}
	return id, u, nil
}

// GetMe returns the caller's account, or nil for a guest.
func (s *UserService) GetMe(ctx context.Context) (*Me, error) {
	if _, ok := auth.FromContext(ctx); !ok {
		return nil, nil
	}
	_, u, err := s.loadCaller(ctx)
	if err != nil {
		return nil, err
	}
	return s.me(ctx, u)
}

// UpdateMe changes the caller's display name and default contact. An empty
// platform clears both contact columns; handle is then ignored.
func (s *UserService) UpdateMe(ctx context.Context, displayName, platform, handle string) (*Me, error) {
	_, u, err := s.loadCaller(ctx)
	if err != nil {
		return nil, err
	}
	displayName = strings.TrimSpace(displayName)
	if n := utf8.RuneCountInString(displayName); n < 1 || n > maxDisplayNameLen {
		return nil, invalid("display name must be 1 to %d characters", maxDisplayNameLen)
	}
	if platform == "" {
		handle = ""
	} else {
		handle = strings.TrimSpace(handle)
		if !slices.Contains(organizer.Platforms, platform) {
			return nil, invalid("unknown contact platform")
		}
		if n := utf8.RuneCountInString(handle); n < 1 || n > maxContactHandleLen {
			return nil, invalid("contact handle must be 1 to %d characters", maxContactHandleLen)
		}
	}
	u.DisplayName = displayName
	u.DefaultContactPlatform = platform
	u.DefaultContactHandle = handle
	if err := s.users.Update(ctx, u); err != nil {
		return nil, err
	}
	return s.me(ctx, u)
}

// UnlinkIdentity removes one login method; the last one stays (AU-04).
// An access token may not call it (TK-05).
func (s *UserService) UnlinkIdentity(ctx context.Context, provider user.Provider) (*Me, error) {
	id, u, err := s.loadCaller(ctx)
	if err != nil {
		return nil, err
	}
	if id.ViaToken {
		return nil, ErrPermissionDenied
	}
	if err := s.identities.DeleteUnlessLast(ctx, u.ID, provider); err != nil {
		return nil, err
	}
	return s.me(ctx, u)
}

// CreateAccessToken creates a token for the caller and returns it with its
// plaintext, the only time the plaintext exists. An access token may not call
// it (TK-05); only people who manage anything may (TK-04).
func (s *UserService) CreateAccessToken(ctx context.Context, name string, expiresAt time.Time) (*user.AccessToken, string, error) {
	if id, ok := auth.FromContext(ctx); ok && id.ViaToken {
		return nil, "", ErrPermissionDenied
	}
	id, err := s.requireManager(ctx)
	if err != nil {
		return nil, "", err
	}
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > maxTokenNameLen {
		return nil, "", invalid("token name must be 1 to %d characters", maxTokenNameLen)
	}
	now := s.now()
	if !expiresAt.After(now) || expiresAt.After(now.AddDate(1, 0, 0)) {
		return nil, "", invalid("expires_at must be in the future and at most one year away")
	}
	plaintext, err := s.issuer.CreateAccessToken(ctx, id.UserID, name, expiresAt)
	if err != nil {
		return nil, "", err
	}
	tok, err := s.tokens.GetByTokenHash(ctx, auth.HashSecret(plaintext))
	if err != nil {
		return nil, "", err
	}
	return tok, plaintext, nil
}

// ListAccessTokens returns one page of the caller's tokens, newest first, and
// the total (PG-01). They carry no plaintext, and TokenHash is cleared.
func (s *UserService) ListAccessTokens(ctx context.Context, limit, offset int) ([]*user.AccessToken, int, error) {
	id, ok := auth.FromContext(ctx)
	if !ok {
		return nil, 0, ErrUnauthorized
	}
	limit, offset = pageBounds(limit, offset)
	tokens, total, err := s.tokens.ListByUser(ctx, id.UserID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	for _, t := range tokens {
		t.TokenHash = nil
	}
	return tokens, total, nil
}

// RevokeAccessToken revokes one of the caller's tokens; someone else's, or a
// missing one, is NotFound.
func (s *UserService) RevokeAccessToken(ctx context.Context, tokenID string) error {
	id, ok := auth.FromContext(ctx)
	if !ok {
		return ErrUnauthorized
	}
	return s.tokens.Revoke(ctx, id.UserID, tokenID, s.now())
}

// ListFavoriteVips returns the caller's own favourite VIPs (VP-10). Only
// for callers who manage something: otherwise adding a bare ID and reading the
// list back would be a name lookup for any member.
func (s *UserService) ListFavoriteVips(ctx context.Context, limit, offset int) ([]*user.User, int, error) {
	id, err := s.requireManager(ctx)
	if err != nil {
		return nil, 0, err
	}
	limit, offset = pageBounds(limit, offset)
	return s.management.ListFavoriteVips(ctx, id.UserID, limit, offset)
}

// AddFavoriteVip puts a user on the caller's favourite-VIP list (VP-10).
func (s *UserService) AddFavoriteVip(ctx context.Context, userID string) error {
	id, err := s.requireManager(ctx)
	if err != nil {
		return err
	}
	if userID == id.UserID {
		return invalid("不能把自己加進常用 VIP")
	}
	return s.management.AddFavoriteVip(ctx, id.UserID, userID, s.now())
}

// RemoveFavoriteVip takes a user off the caller's favourite-VIP list; VIP
// lists of group buys do not change.
func (s *UserService) RemoveFavoriteVip(ctx context.Context, userID string) error {
	id, err := s.requireManager(ctx)
	if err != nil {
		return err
	}
	return s.management.RemoveFavoriteVip(ctx, id.UserID, userID)
}

// LookupUser returns the user with exactly this id, for callers who manage
// anything. A suspended user is returned like anyone else.
func (s *UserService) LookupUser(ctx context.Context, userID string) (*user.User, error) {
	if _, err := s.requireManager(ctx); err != nil {
		return nil, err
	}
	u, err := s.users.GetByID(ctx, userID)
	if errors.Is(err, user.ErrNotFound) {
		return nil, ErrNotFound
	}
	return u, err
}

// Paging of ListUsers (common.proto Page): 0 means the default; the cap bounds
// what one call can read.
const (
	defaultUserPageLimit = 50
	maxUserPageLimit     = 200
)

// ListUsersQuery is what a sysadmin asks ListUsers for. Role "" means every
// role; Limit 0 means the default page size.
type ListUsersQuery struct {
	Query         string
	Role          user.Role
	SuspendedOnly bool
	Limit, Offset int
}

// requireSysAdmin fails unless the caller is a sysadmin signed in with a
// session. It does not rely on the interceptor having refused tokens already.
// The repository re-checks the stored role when it writes.
func (s *UserService) requireSysAdmin(ctx context.Context) (auth.Identity, error) {
	id, ok := auth.FromContext(ctx)
	if !ok {
		return auth.Identity{}, ErrUnauthorized
	}
	if id.Role != user.RoleSysAdmin || id.ViaToken {
		return auth.Identity{}, ErrPermissionDenied
	}
	return id, nil
}

// ListUsers returns one page of users, oldest first, and how many match
// ignoring the paging (SA-01).
func (s *UserService) ListUsers(ctx context.Context, q ListUsersQuery) ([]*user.AdminUser, int, error) {
	if _, err := s.requireSysAdmin(ctx); err != nil {
		return nil, 0, err
	}
	if q.Limit < 0 || q.Offset < 0 {
		return nil, 0, invalid("limit and offset must not be negative")
	}
	if q.Role != "" && !q.Role.Valid() {
		return nil, 0, invalid("unknown role")
	}
	limit := q.Limit
	if limit == 0 {
		limit = defaultUserPageLimit
	}
	limit = min(limit, maxUserPageLimit)
	return s.admin.ListUsers(ctx, user.ListFilter{
		Query:         strings.TrimSpace(q.Query),
		Role:          q.Role,
		SuspendedOnly: q.SuspendedOnly,
		Limit:         limit,
		Offset:        q.Offset,
	})
}

// UpdateUserRole sets a user's role. Callers cannot change their own (AU-09).
// A sysadmin who is demoted loses their unused invites (GB-24).
func (s *UserService) UpdateUserRole(ctx context.Context, userID string, role user.Role) (*user.AdminUser, error) {
	actor, err := s.requireSysAdmin(ctx)
	if err != nil {
		return nil, err
	}
	if !role.Valid() {
		return nil, invalid("role must be user, organizer or sysadmin")
	}
	return s.admin.SetRole(ctx, actor.UserID, userID, role, s.now())
}

// SetUserSuspended suspends or restores a user. Suspending deletes all their
// sessions; their orders and registrations stay (AU-08). Callers cannot
// suspend themselves (AU-09).
func (s *UserService) SetUserSuspended(ctx context.Context, userID string, suspended bool) (*user.AdminUser, error) {
	actor, err := s.requireSysAdmin(ctx)
	if err != nil {
		return nil, err
	}
	var at *time.Time
	if suspended {
		now := s.now()
		at = &now
	}
	return s.admin.SetSuspended(ctx, actor.UserID, userID, at)
}

// GetManagerInvite tells a signed-in user what an invite link is for before
// they accept it. It does not use the invite up. A link that is unknown,
// used, revoked, expired or empty is one and the same ErrNotFound.
func (s *UserService) GetManagerInvite(ctx context.Context, token string) (*user.ManagerInviteInfo, error) {
	if _, ok := auth.FromContext(ctx); !ok {
		return nil, ErrUnauthorized
	}
	if token == "" {
		return nil, ErrNotFound
	}
	return s.management.GetManagerInvite(ctx, auth.HashSecret(token), s.now())
}

// AcceptManagerInvite makes the caller a manager of the group buy or event
// the invite is for, and uses the invite up (GB-07, GB-08). Any signed-in
// user may; an access token may not (TK-05). A caller who already manages it
// gets its ID without using the invite.
func (s *UserService) AcceptManagerInvite(ctx context.Context, token string) (*user.ManagerInviteTarget, error) {
	id, ok := auth.FromContext(ctx)
	if !ok {
		return nil, ErrUnauthorized
	}
	if id.ViaToken {
		return nil, ErrPermissionDenied
	}
	return s.management.AcceptManagerInvite(ctx, auth.HashSecret(token), id.UserID, s.now())
}

// ListFavoriteManagers returns the caller's own favourite managers (FM-01),
// ordered by display name, then user ID, one page with the total (PG-01).
func (s *UserService) ListFavoriteManagers(ctx context.Context, limit, offset int) ([]*user.User, int, error) {
	id, ok := auth.FromContext(ctx)
	if !ok {
		return nil, 0, ErrUnauthorized
	}
	limit, offset = pageBounds(limit, offset)
	return s.management.ListFavoriteManagers(ctx, id.UserID, limit, offset)
}

// AddFavoriteManager puts a user on the caller's list (A-1d, FM-01). The
// access token ban of TK-05 does not cover it.
func (s *UserService) AddFavoriteManager(ctx context.Context, userID string) error {
	id, ok := auth.FromContext(ctx)
	if !ok {
		return ErrUnauthorized
	}
	if userID == id.UserID {
		return invalid("不能把自己加進常用管理員")
	}
	return s.management.AddFavoriteManager(ctx, id.UserID, userID, s.now())
}

// RemoveFavoriteManager takes a user off the caller's list (FM-03). They stay
// a manager wherever they already are.
func (s *UserService) RemoveFavoriteManager(ctx context.Context, userID string) error {
	id, ok := auth.FromContext(ctx)
	if !ok {
		return ErrUnauthorized
	}
	return s.management.RemoveFavoriteManager(ctx, id.UserID, userID)
}
