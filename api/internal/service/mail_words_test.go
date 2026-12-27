package service

import (
	"context"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/notify"
)

// Every kind the loop claims has a class and words: claiming one without them
// would fail its letter.
func TestRule_NT05_EveryKindHasWords(t *testing.T) {
	for _, k := range slices.Concat(notify.MailKinds, notify.KindsOf(notify.ClassConfirm),
		notify.KindsOf(notify.ClassActivity), notify.KindsOf(notify.ClassDeadline)) {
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

// A slash inside a part of a link is written as %2F, so the part stays one
// segment of the path; the channel's message builds its address the same way.
func TestLinks_APartIsOneSegment(t *testing.T) {
	origin, err := url.Parse("https://buygo.example")
	require.NoError(t, err)
	m := &MailService{origin: origin}
	assert.Equal(t, "https://buygo.example/g/id-1/order", m.link("g", "id-1", "order"))
	assert.Equal(t, "https://buygo.example/g/a%2Fb/order", m.link("g", "a/b", "order"))
	c := &ChannelService{origin: origin}
	assert.True(t, strings.HasSuffix(c.message("s", "t", "e", "id-1"), "\nhttps://buygo.example/e/id-1"))
	assert.True(t, strings.HasSuffix(c.message("s", "t", "e", "a/b"), "\nhttps://buygo.example/e/a%2Fb"))
}
