package model

import (
	"time"

	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

type User struct {
	ID          string `gorm:"primaryKey;type:uuid"`
	DisplayName string
	AvatarURL   *string
	Email       *string
	// Written when the row is created; later only by the confirmation.
	EmailConfirmedAt *time.Time `gorm:"<-:create"`
	// Read only: the database defaults apply on creation, and each switch has
	// its own statement.
	NotifyActivity         bool `gorm:"->"`
	NotifyDeadline         bool `gorm:"->"`
	Role                   string
	SuspendedAt            *time.Time
	DefaultContactPlatform *string
	DefaultContactHandle   *string
	CreatedAt              time.Time
	DeletedAt              *time.Time
}

func (u *User) ToDomain() *user.User {
	return &user.User{
		ID:                     u.ID,
		DisplayName:            u.DisplayName,
		AvatarURL:              fromNullable(u.AvatarURL),
		Email:                  fromNullable(u.Email),
		EmailConfirmedAt:       u.EmailConfirmedAt,
		NotifyActivity:         u.NotifyActivity,
		NotifyDeadline:         u.NotifyDeadline,
		Role:                   user.Role(u.Role),
		SuspendedAt:            u.SuspendedAt,
		DefaultContactPlatform: fromNullable(u.DefaultContactPlatform),
		DefaultContactHandle:   fromNullable(u.DefaultContactHandle),
		CreatedAt:              u.CreatedAt,
		DeletedAt:              u.DeletedAt,
	}
}

func FromDomainUser(u *user.User) *User {
	return &User{
		ID:                     u.ID,
		DisplayName:            u.DisplayName,
		AvatarURL:              nullable(u.AvatarURL),
		Email:                  nullable(u.Email),
		EmailConfirmedAt:       u.EmailConfirmedAt,
		NotifyActivity:         u.NotifyActivity,
		NotifyDeadline:         u.NotifyDeadline,
		Role:                   string(u.Role),
		SuspendedAt:            u.SuspendedAt,
		DefaultContactPlatform: nullable(u.DefaultContactPlatform),
		DefaultContactHandle:   nullable(u.DefaultContactHandle),
		CreatedAt:              u.CreatedAt,
		DeletedAt:              u.DeletedAt,
	}
}

// nullable maps the domain's "" (not set) to NULL.
func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// fromNullable maps NULL back to "".
func fromNullable(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
