package service

import "github.com/hatsubosi/buygo/api/internal/domain/notify"

// DropComposer takes a kind's words away for one test.
func DropComposer(k notify.Kind) (restore func()) {
	w := composers[k]
	delete(composers, k)
	return func() { composers[k] = w }
}
