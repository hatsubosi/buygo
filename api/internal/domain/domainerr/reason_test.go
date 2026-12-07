package domainerr_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
)

func TestWithReason(t *testing.T) {
	err := domainerr.WithReason(domainerr.ErrFailedPrecondition, "INVITE_UNUSABLE", "the invite is used up")
	assert.ErrorIs(t, err, domainerr.ErrFailedPrecondition)
	assert.Contains(t, err.Error(), "the invite is used up")

	wrapped := fmt.Errorf("accepting: %w", err)
	r, ok := domainerr.ReasonOf(wrapped)
	assert.True(t, ok)
	assert.Equal(t, "INVITE_UNUSABLE", r)

	r, ok = domainerr.ReasonOf(errors.New("plain"))
	assert.False(t, ok)
	assert.Empty(t, r)
}
