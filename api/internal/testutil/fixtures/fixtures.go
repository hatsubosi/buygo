// Package fixtures creates the rows tests build on, through the real
// repositories, so foreign keys hold the same way they do in production.
package fixtures

import (
	"context"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/hatsubosi/buygo/api/internal/adapter/repository/postgres"
	"github.com/hatsubosi/buygo/api/internal/domain/auth"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

// User inserts a user with the given ID and role. The email is derived from
// the ID, so it is unique per ID.
func User(t testing.TB, db *gorm.DB, id string, role user.UserRole) *user.User {
	t.Helper()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	u := &user.User{
		ID:        id,
		Name:      "User " + id,
		Email:     id + "@example.test",
		Role:      role,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := postgres.NewUserRepository(db).Create(context.Background(), u); err != nil {
		t.Fatalf("fixtures.User(%q): %v", id, err)
	}
	return u
}

// AuthContext returns a context authenticated as u, the way the auth
// interceptor sets it for a request.
func AuthContext(u *user.User) context.Context {
	return auth.NewContext(context.Background(), u.ID, int(u.Role))
}
