// Package testid turns the readable names tests use ("creator-1", "gb1")
// into fixed uuids: the same name gives the same uuid on every run.
//
// Tests normally call fixtures.ID. This package exists for the tests that
// cannot import fixtures without an import cycle (the postgres repository
// and model packages, which fixtures itself imports).
package testid

import "github.com/google/uuid"

// namespace keeps these uuids apart from any other name-based uuids.
var namespace = uuid.MustParse("6f1c7a52-3b0e-4d8e-9a41-2c5b7e9d0f13")

// ID returns the uuid for name.
func ID(name string) string {
	return uuid.NewSHA1(namespace, []byte(name)).String()
}
