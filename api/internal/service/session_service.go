package service

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// Session and access-token lifetimes (A-13).
const (
	sessionLifetime    = 30 * 24 * time.Hour
	sessionMaxLifetime = 90 * 24 * time.Hour
	sessionTouchAfter  = time.Hour
	tokenTouchAfter    = time.Minute

	// TokenPrefix starts every access token.
	TokenPrefix = "bgo_"
)

// ErrInvalidToken is returned for an Authorization header that is malformed
// or names a missing, revoked or expired access token.
var ErrInvalidToken = errors.New("invalid access token")

// Authenticated is the outcome of a successful session or token check.
type Authenticated struct {
	User     *user.User
	ViaToken bool
	// RenewMaxAge is set (> 0) when the session's expiry was extended: the
	// session cookie must be sent again with this Max-Age, in seconds.
	RenewMaxAge int
}

// SessionService creates, checks and deletes sessions and access tokens.
// The login endpoints, the dev login and the CreateAccessToken RPC call it;
// the auth interceptor uses the two Authenticate methods.
type SessionService struct {
	users    user.Repository
	sessions user.SessionRepository
	tokens   user.AccessTokenRepository
	now      func() time.Time
}

func NewSessionService(users user.Repository, sessions user.SessionRepository, tokens user.AccessTokenRepository, now func() time.Time) *SessionService {
	return &SessionService{users: users, sessions: sessions, tokens: tokens, now: now}
}

// CreateSession starts a session for userID and returns the cookie value.
func (s *SessionService) CreateSession(ctx context.Context, userID string) (string, error) {
	plaintext, hash, err := auth.NewSecret()
	if err != nil {
		return "", fmt.Errorf("new session secret: %w", err)
	}
	now := s.now()
	err = s.sessions.Create(ctx, &user.Session{
		ID:         uuid.New().String(),
		TokenHash:  hash,
		UserID:     userID,
		CreatedAt:  now,
		LastSeenAt: now,
		ExpiresAt:  now.Add(sessionLifetime),
	})
	if err != nil {
		return "", err
	}
	return plaintext, nil
}

// DeleteSession ends the session with this cookie value. A missing session is
// not an error.
func (s *SessionService) DeleteSession(ctx context.Context, plaintext string) error {
	return s.sessions.DeleteByTokenHash(ctx, auth.HashSecret(plaintext))
}

// DeleteUserSessions ends every session of userID (suspension).
func (s *SessionService) DeleteUserSessions(ctx context.Context, userID string) error {
	return s.sessions.DeleteByUser(ctx, userID)
}

// CreateAccessToken issues a token for userID and returns it in plaintext,
// the only time it is available.
func (s *SessionService) CreateAccessToken(ctx context.Context, userID, name string, expiresAt time.Time) (string, error) {
	secret, _, err := auth.NewSecret()
	if err != nil {
		return "", fmt.Errorf("new token secret: %w", err)
	}
	plaintext := TokenPrefix + secret
	err = s.tokens.Create(ctx, &user.AccessToken{
		ID:        uuid.New().String(),
		UserID:    userID,
		Name:      name,
		TokenHash: auth.HashSecret(plaintext),
		ExpiresAt: expiresAt,
		CreatedAt: s.now(),
	})
	if err != nil {
		return "", err
	}
	return plaintext, nil
}

// PurgeExpired deletes sessions with expires_at <= now and returns how many.
func (s *SessionService) PurgeExpired(ctx context.Context, now time.Time) (int64, error) {
	return s.sessions.PurgeExpired(ctx, now)
}

// AuthenticateSession resolves a session cookie value. It returns nil, nil
// when the cookie names no live session: the request is then anonymous. An
// expired session is deleted. A session last seen more than an hour ago is
// touched and its expiry slides to 30 days from now, capped at 90 days from
// creation.
func (s *SessionService) AuthenticateSession(ctx context.Context, plaintext string) (*Authenticated, error) {
	sess, err := s.sessions.GetByTokenHash(ctx, auth.HashSecret(plaintext))
	if errors.Is(err, domainerr.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	now := s.now()
	if !sess.ExpiresAt.After(now) {
		if err := s.sessions.Delete(ctx, sess.ID); err != nil {
			return nil, err
		}
		return nil, nil
	}

	u, err := s.users.GetByID(ctx, sess.UserID)
	if errors.Is(err, user.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	result := &Authenticated{User: u}
	if now.Sub(sess.LastSeenAt) > sessionTouchAfter {
		expiresAt := now.Add(sessionLifetime)
		if limit := sess.CreatedAt.Add(sessionMaxLifetime); expiresAt.After(limit) {
			expiresAt = limit
		}
		if !expiresAt.After(sess.ExpiresAt) {
			expiresAt = sess.ExpiresAt
		} else {
			result.RenewMaxAge = int(expiresAt.Sub(now) / time.Second)
		}
		err := s.sessions.Touch(ctx, sess.ID, now, expiresAt)
		if errors.Is(err, domainerr.ErrNotFound) {
			return nil, nil // deleted meanwhile (logout)
		}
		if err != nil {
			return nil, err
		}
	}
	return result, nil
}

// AuthenticateToken resolves an Authorization header, which must be
// "Bearer bgo_<secret>". Anything else, and a missing, revoked or expired
// token, gives ErrInvalidToken.
func (s *SessionService) AuthenticateToken(ctx context.Context, header string) (*Authenticated, error) {
	plaintext, ok := strings.CutPrefix(header, "Bearer ")
	if !ok || !validTokenFormat(plaintext) {
		return nil, ErrInvalidToken
	}

	tok, err := s.tokens.GetByTokenHash(ctx, auth.HashSecret(plaintext))
	if errors.Is(err, domainerr.ErrNotFound) {
		return nil, ErrInvalidToken
	}
	if err != nil {
		return nil, err
	}

	now := s.now()
	if tok.RevokedAt != nil || !tok.ExpiresAt.After(now) {
		return nil, ErrInvalidToken
	}

	u, err := s.users.GetByID(ctx, tok.UserID)
	if errors.Is(err, user.ErrNotFound) {
		return nil, ErrInvalidToken
	}
	if err != nil {
		return nil, err
	}

	if tok.LastUsedAt == nil || now.Sub(*tok.LastUsedAt) > tokenTouchAfter {
		err := s.tokens.TouchLastUsed(ctx, tok.ID, now)
		if errors.Is(err, domainerr.ErrNotFound) {
			return nil, ErrInvalidToken
		}
		if err != nil {
			return nil, err
		}
	}
	return &Authenticated{User: u, ViaToken: true}, nil
}

// validTokenFormat reports whether plaintext is "bgo_" followed by 32 bytes
// in unpadded base64url.
func validTokenFormat(plaintext string) bool {
	secret, ok := strings.CutPrefix(plaintext, TokenPrefix)
	if !ok {
		return false
	}
	b, err := base64.RawURLEncoding.Strict().DecodeString(secret)
	return err == nil && len(b) == 32
}
