package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The seed must see every row of a paged list, not the first page (PG-01).
func TestAllPages_ReadsEveryPage(t *testing.T) {
	for _, n := range []int{0, 1, 199, 200, 201, 450} {
		calls := 0
		all, err := allPages(func(limit, offset int) ([]int, int, error) {
			calls++
			require.Equal(t, 200, limit)
			var page []int
			for i := offset; i < min(offset+limit, n); i++ {
				page = append(page, i)
			}
			return page, n, nil
		})
		require.NoError(t, err)
		assert.Len(t, all, n, "n=%d", n)
		for i, v := range all {
			require.Equal(t, i, v, "n=%d: every row once, in order", n)
		}
		assert.LessOrEqual(t, calls, n/200+2, "n=%d: no endless loop", n)
	}
}

func TestAllPages_StopsOnAnEmptyPageAndPassesErrors(t *testing.T) {
	calls := 0
	all, err := allPages(func(limit, offset int) ([]int, int, error) {
		calls++
		if calls == 1 {
			return []int{1, 2}, 99, nil
		}
		return nil, 99, nil
	})
	require.NoError(t, err)
	assert.Equal(t, []int{1, 2}, all)

	_, err = allPages(func(int, int) ([]int, int, error) { return nil, 0, assert.AnError })
	assert.ErrorIs(t, err, assert.AnError)
}
