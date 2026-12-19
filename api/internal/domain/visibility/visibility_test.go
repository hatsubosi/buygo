package visibility_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/visibility"
)

func TestRule_GB25_ParseTakesEveryoneForUnspecified(t *testing.T) {
	for in, want := range map[visibility.Visibility]visibility.Visibility{
		visibility.Unspecified: visibility.Everyone,
		visibility.Everyone:    visibility.Everyone,
		visibility.SignedIn:    visibility.SignedIn,
	} {
		got, err := visibility.Parse(in)
		require.NoError(t, err, string(in))
		assert.Equal(t, want, got, "%q", string(in))
	}
}

func TestRule_GB25_ParseRefusesAnUnknownValue(t *testing.T) {
	for _, in := range []visibility.Visibility{"friends", "Everyone", "signed-in", " "} {
		_, err := visibility.Parse(in)
		require.ErrorIs(t, err, domainerr.ErrInvalidArgument, string(in))
		assert.Contains(t, err.Error(), "visibility 不合法")
	}
}

func TestRule_GB25_OnlyEveryoneIsListedAndReadableByGuests(t *testing.T) {
	assert.True(t, visibility.Everyone.Listed())
	assert.False(t, visibility.SignedIn.Listed())
	assert.True(t, visibility.Everyone.ReadableBy(false))
	assert.True(t, visibility.Everyone.ReadableBy(true))
	assert.False(t, visibility.SignedIn.ReadableBy(false))
	assert.True(t, visibility.SignedIn.ReadableBy(true))
}
