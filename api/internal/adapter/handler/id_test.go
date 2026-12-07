package handler

import (
	"errors"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCheckID(t *testing.T) {
	assert.NoError(t, checkID("019ae3a4-7d1c-7c6e-9a0b-3f4e5d6c7b8a"))

	for _, bad := range []string{"", "gb1", "creator-1", "019ae3a4-7d1c-7c6e-9a0b", "019ae3a4-7d1c-7c6e-9a0b-3f4e5d6c7b8az"} {
		err := checkID(bad)
		require.Error(t, err, "%q", bad)
		var ce *connect.Error
		require.True(t, errors.As(err, &ce), "%q", bad)
		assert.Equal(t, connect.CodeNotFound, ce.Code(), "%q", bad)
	}
}
