package handler

import (
	"math"
	"time"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func safeIntToInt32[T ~int](n T) int32 {
	if n > math.MaxInt32 {
		return math.MaxInt32
	}
	if n < math.MinInt32 {
		return math.MinInt32
	}
	return int32(n)
}

func toProtoRoundingMethod(method groupbuy.RoundingMethod) v1.RoundingMethod {
	switch method {
	case groupbuy.RoundingMethodFloor:
		return v1.RoundingMethod_ROUNDING_METHOD_FLOOR
	case groupbuy.RoundingMethodCeil:
		return v1.RoundingMethod_ROUNDING_METHOD_CEIL
	case groupbuy.RoundingMethodRound:
		return v1.RoundingMethod_ROUNDING_METHOD_ROUND
	default:
		return v1.RoundingMethod_ROUNDING_METHOD_UNSPECIFIED
	}
}

func toProtoUserRef(u *user.User) *v1.UserRef {
	if u == nil {
		return nil
	}
	return &v1.UserRef{
		Id:          u.ID,
		DisplayName: u.DisplayName,
		AvatarUrl:   u.AvatarURL,
	}
}

func toTime(ts *timestamppb.Timestamp) *time.Time {
	if ts == nil {
		return nil
	}
	t := ts.AsTime()
	return &t
}
