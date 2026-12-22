package model

import (
	"testing"

	"github.com/hatsubosi/buygo/api/internal/domain/event"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A walk-in whose name was cleared (EV-04) is written as an empty string and
// stays a walk-in: NULL would break registrations_walk_in_check.
func TestRule_EV04_ClearedWalkInNameStaysAWalkIn(t *testing.T) {
	m := FromDomainRegistration(&event.Registration{ID: "r", EventID: "e"})
	require.NotNil(t, m.WalkInName)
	assert.Empty(t, *m.WalkInName)
	assert.Nil(t, m.UserID)
	assert.Nil(t, m.ContactPlatform)
	assert.Nil(t, m.ContactHandle)
	assert.True(t, m.ToDomain().WalkIn())

	member := FromDomainRegistration(&event.Registration{ID: "r", EventID: "e", UserID: "u"})
	assert.Nil(t, member.WalkInName)
}
