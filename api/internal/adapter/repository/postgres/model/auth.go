package model

import (
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

type UserIdentity struct {
	ID        string `gorm:"primaryKey;type:uuid"`
	UserID    string `gorm:"type:uuid"`
	Provider  string
	Subject   string
	CreatedAt time.Time
}

func (UserIdentity) TableName() string { return "user_identities" }

func (m *UserIdentity) ToDomain() *user.Identity {
	return &user.Identity{
		ID:        m.ID,
		UserID:    m.UserID,
		Provider:  user.Provider(m.Provider),
		Subject:   m.Subject,
		CreatedAt: m.CreatedAt,
	}
}

func FromDomainIdentity(i *user.Identity) *UserIdentity {
	return &UserIdentity{
		ID:        i.ID,
		UserID:    i.UserID,
		Provider:  string(i.Provider),
		Subject:   i.Subject,
		CreatedAt: i.CreatedAt,
	}
}

type Session struct {
	ID         string `gorm:"primaryKey;type:uuid"`
	TokenHash  []byte
	UserID     string `gorm:"type:uuid"`
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
}

func (m *Session) ToDomain() *user.Session {
	return &user.Session{
		ID:         m.ID,
		TokenHash:  m.TokenHash,
		UserID:     m.UserID,
		CreatedAt:  m.CreatedAt,
		LastSeenAt: m.LastSeenAt,
		ExpiresAt:  m.ExpiresAt,
	}
}

func FromDomainSession(s *user.Session) *Session {
	return &Session{
		ID:         s.ID,
		TokenHash:  s.TokenHash,
		UserID:     s.UserID,
		CreatedAt:  s.CreatedAt,
		LastSeenAt: s.LastSeenAt,
		ExpiresAt:  s.ExpiresAt,
	}
}

type AccessToken struct {
	ID         string `gorm:"primaryKey;type:uuid"`
	UserID     string `gorm:"type:uuid"`
	Name       string
	TokenHash  []byte
	ExpiresAt  time.Time
	RevokedAt  *time.Time
	LastUsedAt *time.Time
	CreatedAt  time.Time
}

func (m *AccessToken) ToDomain() *user.AccessToken {
	return &user.AccessToken{
		ID:         m.ID,
		UserID:     m.UserID,
		Name:       m.Name,
		TokenHash:  m.TokenHash,
		ExpiresAt:  m.ExpiresAt,
		RevokedAt:  m.RevokedAt,
		LastUsedAt: m.LastUsedAt,
		CreatedAt:  m.CreatedAt,
	}
}

func FromDomainAccessToken(t *user.AccessToken) *AccessToken {
	return &AccessToken{
		ID:         t.ID,
		UserID:     t.UserID,
		Name:       t.Name,
		TokenHash:  t.TokenHash,
		ExpiresAt:  t.ExpiresAt,
		RevokedAt:  t.RevokedAt,
		LastUsedAt: t.LastUsedAt,
		CreatedAt:  t.CreatedAt,
	}
}
