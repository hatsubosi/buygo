package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWholeNumeric_Scan(t *testing.T) {
	ok := []struct {
		src  any
		want WholeNumeric
	}{
		{"300.00", 300},
		{"300", 300},
		{[]byte("1500.0"), 1500},
		{"-2.00", -2},
		{int64(7), 7},
	}
	for _, c := range ok {
		var n WholeNumeric
		require.NoError(t, n.Scan(c.src), "%v", c.src)
		assert.Equal(t, c.want, n, "%v", c.src)
	}

	for _, src := range []any{"300.50", "abc", 1.5, nil} {
		var n WholeNumeric
		assert.Error(t, n.Scan(src), "%v", src)
	}

	v, err := WholeNumeric(42).Value()
	require.NoError(t, err)
	assert.Equal(t, int64(42), v)
}
