package auth

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewSecret(t *testing.T) {
	plain, hash, err := NewSecret()
	require.NoError(t, err)

	raw, err := base64.RawURLEncoding.DecodeString(plain)
	require.NoError(t, err)
	assert.Len(t, raw, 32)
	assert.NotContains(t, plain, "=")

	sum := sha256.Sum256([]byte(plain))
	assert.True(t, bytes.Equal(sum[:], hash))
	assert.Len(t, hash, 32)
}

func TestNewSecretIsDistinct(t *testing.T) {
	seen := map[string]bool{}
	for range 50 {
		plain, _, err := NewSecret()
		require.NoError(t, err)
		assert.False(t, seen[plain])
		seen[plain] = true
	}
}

func TestHashSecret(t *testing.T) {
	plain, hash, err := NewSecret()
	require.NoError(t, err)
	assert.Equal(t, hash, HashSecret(plain))
	assert.NotEqual(t, hash, HashSecret(plain+"x"))
}
