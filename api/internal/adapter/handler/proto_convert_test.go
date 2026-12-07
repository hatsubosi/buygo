package handler

import (
	"math"
	"testing"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/event"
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

func TestProtoEnumMappings_Event(t *testing.T) {
	eventStatusCases := []struct {
		in   event.EventStatus
		want v1.EventStatus
	}{
		{event.EventStatusDraft, v1.EventStatus_EVENT_STATUS_DRAFT},
		{event.EventStatusActive, v1.EventStatus_EVENT_STATUS_ACTIVE},
		{event.EventStatusEnded, v1.EventStatus_EVENT_STATUS_ENDED},
		{event.EventStatusArchived, v1.EventStatus_EVENT_STATUS_ARCHIVED},
		{event.EventStatusUnspecified, v1.EventStatus_EVENT_STATUS_UNSPECIFIED},
	}
	for _, tc := range eventStatusCases {
		if got := toProtoEventStatus(tc.in); got != tc.want {
			t.Fatalf("toProtoEventStatus(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}

	regStatusCases := []struct {
		in   event.RegistrationStatus
		want v1.RegistrationStatus
	}{
		{event.RegistrationStatusPending, v1.RegistrationStatus_REGISTRATION_STATUS_PENDING},
		{event.RegistrationStatusConfirmed, v1.RegistrationStatus_REGISTRATION_STATUS_CONFIRMED},
		{event.RegistrationStatusCancelled, v1.RegistrationStatus_REGISTRATION_STATUS_CANCELLED},
		{event.RegistrationStatusUnspecified, v1.RegistrationStatus_REGISTRATION_STATUS_UNSPECIFIED},
	}
	for _, tc := range regStatusCases {
		if got := toProtoRegistrationStatus(tc.in); got != tc.want {
			t.Fatalf("toProtoRegistrationStatus(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}

	eventPaymentCases := []struct {
		in   event.PaymentStatus
		want v1.LegacyPaymentStatus
	}{
		{event.PaymentStatusUnpaid, v1.LegacyPaymentStatus_LEGACY_PAYMENT_STATUS_UNSET},
		{event.PaymentStatusSubmitted, v1.LegacyPaymentStatus_LEGACY_PAYMENT_STATUS_SUBMITTED},
		{event.PaymentStatusPaid, v1.LegacyPaymentStatus_LEGACY_PAYMENT_STATUS_CONFIRMED},
		{event.PaymentStatusRefunded, v1.LegacyPaymentStatus_LEGACY_PAYMENT_STATUS_REJECTED},
		{event.PaymentStatusUnspecified, v1.LegacyPaymentStatus_LEGACY_PAYMENT_STATUS_UNSPECIFIED},
	}
	for _, tc := range eventPaymentCases {
		if got := toProtoEventPaymentStatus(tc.in); got != tc.want {
			t.Fatalf("toProtoEventPaymentStatus(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
}
