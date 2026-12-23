package model

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

// Who proposed a product survives both directions, and "nobody" is NULL
// (PX-18: a product written back without it would be shown to everyone).
func TestProduct_ProposedByRoundTrip(t *testing.T) {
	for _, by := range []string{"", "a-member"} {
		row := FromDomainProduct(&groupbuy.Product{ProposedBy: by})
		assert.Equal(t, by == "", row.ProposedBy == nil)
		assert.Equal(t, by, row.ToDomain().ProposedBy)
	}
}
