package fixtures_test

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/testutil/fixtures"
)

func TestID_IsAStableUUIDPerName(t *testing.T) {
	a := fixtures.ID("creator-1")
	_, err := uuid.Parse(a)
	require.NoError(t, err)
	assert.Equal(t, a, fixtures.ID("creator-1"), "same name, same ID")
	assert.NotEqual(t, a, fixtures.ID("creator-2"), "different names, different IDs")
}
