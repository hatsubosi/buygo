package postgres

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/hatsubosi/buygo/api/internal/domain/account"
)

// A first proposal committed between the group buy locks and the user's row
// leaves a group buy unlocked: the deletion must start over (PX-38).
func TestRule_PX38_ProposedGroupBuyMustBeLocked(t *testing.T) {
	h := &account.Holdings{ProposedGroupBuys: []string{"g"}}
	locked := [][]string{{"other"}, nil, nil, nil, nil}
	assert.False(t, holdsAll(h, locked))
	locked[0] = []string{"g", "other"}
	assert.True(t, holdsAll(h, locked))
}
