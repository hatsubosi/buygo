package service

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/hatsubosi/buygo/api/internal/domain/notify"
)

// Every kind the loop claims has a class and words: claiming one without them
// would fail its letter.
func TestRule_NT05_EveryKindHasWords(t *testing.T) {
	for _, k := range notify.MailKinds {
		_, err := k.Class()
		assert.NoError(t, err, k)
		_, ok := composers[k]
		assert.True(t, ok || k == notify.KindConfirmEmail, "%s has no words", k)
	}
}
