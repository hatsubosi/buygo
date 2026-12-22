package groupbuy_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

func TestCheckTracking(t *testing.T) {
	n, note, err := groupbuy.CheckTracking("  AB 1 ", " 黑貓\t")
	require.NoError(t, err)
	assert.Equal(t, "AB 1", n)
	assert.Equal(t, "黑貓", note)

	_, _, err = groupbuy.CheckTracking(strings.Repeat("號", 40), "")
	assert.NoError(t, err)
	for _, bad := range [][2]string{{"", ""}, {"  ", ""}, {strings.Repeat("號", 41), ""}, {"a", strings.Repeat("😀", 31)}} {
		_, _, err = groupbuy.CheckTracking(bad[0], bad[1])
		assert.ErrorIs(t, err, domainerr.ErrInvalidArgument, bad[0])
	}
}

func TestCheckTrackingRoom(t *testing.T) {
	assert.NoError(t, groupbuy.CheckTrackingRoom(false, 19))
	assert.ErrorIs(t, groupbuy.CheckTrackingRoom(false, 20), domainerr.ErrFailedPrecondition)
	assert.NoError(t, groupbuy.CheckTrackingRoom(true, 4))
	assert.ErrorIs(t, groupbuy.CheckTrackingRoom(true, 5), domainerr.ErrFailedPrecondition)
}

func TestTrackingTarget_Check(t *testing.T) {
	assert.NoError(t, groupbuy.TrackingTarget{GroupBuyID: "g"}.Check())
	assert.NoError(t, groupbuy.TrackingTarget{OrderID: "o"}.Check())
	assert.ErrorIs(t, groupbuy.TrackingTarget{}.Check(), domainerr.ErrInvalidArgument)
	assert.ErrorIs(t, groupbuy.TrackingTarget{GroupBuyID: "g", OrderID: "o"}.Check(), domainerr.ErrInvalidArgument)
}
