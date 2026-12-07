package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
)

// secretBytes is the number of random bytes in a secret.
const secretBytes = 32

// NewSecret returns a fresh random secret: 32 bytes from crypto/rand, encoded
// as base64url without padding. Only the SHA-256 hash of the plaintext is
// stored; the plaintext goes to the client once. Used for sessions, access
// tokens and invite links.
func NewSecret() (plaintext string, hash []byte, err error) {
	b := make([]byte, secretBytes)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	plaintext = base64.RawURLEncoding.EncodeToString(b)
	return plaintext, HashSecret(plaintext), nil
}

// HashSecret returns the SHA-256 of the plaintext string, which is what the
// database stores and looks up.
func HashSecret(plaintext string) []byte {
	sum := sha256.Sum256([]byte(plaintext))
	return sum[:]
}
