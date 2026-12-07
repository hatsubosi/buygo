package auth

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/hatsubosi/buygo/api/internal/domain/user"
)

func TestContext(t *testing.T) {
	t.Run("NewContext and FromContext", func(t *testing.T) {
		want := Identity{UserID: "user-123", Role: user.RoleOrganizer, ViaToken: true}
		got, ok := FromContext(NewContext(context.Background(), want))
		assert.True(t, ok)
		assert.Equal(t, want, got)
	})

	t.Run("FromContext with empty context", func(t *testing.T) {
		got, ok := FromContext(context.Background())
		assert.False(t, ok)
		assert.Zero(t, got)
	})
}
