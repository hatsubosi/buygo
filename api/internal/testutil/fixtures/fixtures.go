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
	"github.com/hatsubosi/buygo/api/internal/testutil/testid"
)

// ID returns the fixed uuid for a readable test name such as "creator-1":
// the same name gives the same ID on every call and every run.
func ID(name string) string {
	return testid.ID(name)
}

// User inserts a user named name with the given role. Its ID is ID(name) and
// its email is derived from the name, so both are unique per name.
func User(t testing.TB, db *gorm.DB, name string, role user.Role) *user.User {
	t.Helper()
	u := &user.User{
		ID:          ID(name),
		DisplayName: "User " + name,
		Email:       name + "@example.test",
		Role:        role,
		CreatedAt:   time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	if err := postgres.NewUserRepository(db).Create(context.Background(), u); err != nil {
		t.Fatalf("fixtures.User(%q): %v", name, err)
	}
	return u
}

// AuthContext returns a context authenticated as u, the way the auth
// interceptor sets it for a request.
func AuthContext(u *user.User) context.Context {
	return auth.NewContext(context.Background(), auth.Identity{UserID: u.ID, Role: u.Role})
}
