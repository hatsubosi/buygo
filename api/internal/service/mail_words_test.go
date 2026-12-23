package service

import (
	"context"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/hatsubosi/buygo/api/internal/domain/notify"
)

// Every kind the loop claims has a class and words: claiming one without them
// would fail its letter.
func TestRule_NT05_EveryKindHasWords(t *testing.T) {
	for _, k := range slices.Concat(notify.MailKinds, notify.KindsOf(notify.ClassConfirm),
		notify.KindsOf(notify.ClassActivity), notify.KindsOf(notify.ClassDeadline)) {
		// The reminder that a group buy is about to close is not mailed yet.
		if k == notify.KindDeadlineSoon && !slices.Contains(notify.MailKinds, k) {
			continue
		}
		_, err := k.Class()
		assert.NoError(t, err, k)
		_, ok := composers[k]
		assert.True(t, ok || k == notify.KindConfirmEmail, "%s has no words", k)
	}
}

// now is a snapshot that reads straight away.
type now struct{}

func (now) Snapshot(ctx context.Context, read func(context.Context) error) error { return read(ctx) }

// A claimed kind without words is a letter that cannot be written, never a
// crash of the loop.
func TestRule_NT05_NoWordsIsAnError(t *testing.T) {
	s := &MailService{snapshots: now{}}
	_, err := s.composeActivity(context.Background(), "a@example.com", []notify.Row{{ID: "1", Kind: "no_such_kind"}})
	assert.ErrorContains(t, err, "no_such_kind")
}
