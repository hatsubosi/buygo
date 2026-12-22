package service

import "github.com/hatsubosi/buygo/api/internal/domain/notify"

// WithoutWords takes away the composer of a kind until restore is called, so
// that a test can have a row of a kind nothing writes.
func WithoutWords(k notify.Kind) (restore func()) {
	composer := composers[k]
	delete(composers, k)
	return func() { composers[k] = composer }
}
