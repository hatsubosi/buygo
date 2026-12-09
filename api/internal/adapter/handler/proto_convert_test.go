package handler

import (
	"math"
	"testing"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

func TestSafeIntToInt32(t *testing.T) {
	if got := safeIntToInt32(math.MaxInt32 + 10); got != math.MaxInt32 {
		t.Fatalf("safeIntToInt32(max overflow) = %d, want %d", got, int32(math.MaxInt32))
	}
	if got := safeIntToInt32(math.MinInt32 - 10); got != math.MinInt32 {
		t.Fatalf("safeIntToInt32(min overflow) = %d, want %d", got, int32(math.MinInt32))
	}
	if got := safeIntToInt32(123); got != 123 {
		t.Fatalf("safeIntToInt32(123) = %d, want 123", got)
	}
}

func TestProtoEnumMappings_GroupBuy(t *testing.T) {
	roundCases := []struct {
		in   groupbuy.RoundingMethod
		want v1.RoundingMethod
	}{
		{groupbuy.RoundingMethodFloor, v1.RoundingMethod_ROUNDING_METHOD_FLOOR},
		{groupbuy.RoundingMethodCeil, v1.RoundingMethod_ROUNDING_METHOD_CEIL},
		{groupbuy.RoundingMethodRound, v1.RoundingMethod_ROUNDING_METHOD_ROUND},
		{groupbuy.RoundingMethodUnspecified, v1.RoundingMethod_ROUNDING_METHOD_UNSPECIFIED},
	}
	for _, tc := range roundCases {
		if got := toProtoRoundingMethod(tc.in); got != tc.want {
			t.Fatalf("toProtoRoundingMethod(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
}
