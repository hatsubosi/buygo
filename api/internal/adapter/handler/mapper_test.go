package handler

import (
	"testing"
	"time"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/hatsubosi/buygo/api/internal/service"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestToProtoUserRef(t *testing.T) {
	u := &user.User{
		ID:          "uid-1",
		DisplayName: "Test",
		Email:       "t@example.com",
		AvatarURL:   "http://photo.jpg",
		Role:        user.RoleOrganizer,
	}
	proto := toProtoUserRef(u)
	assert.Equal(t, "uid-1", proto.Id)
	assert.Equal(t, "Test", proto.DisplayName)
	assert.Equal(t, "http://photo.jpg", proto.AvatarUrl)
	assert.Nil(t, toProtoUserRef(nil))
}

func TestToProtoGroupBuy(t *testing.T) {
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	deadline := now.Add(24 * time.Hour)
	changed := now.Add(-time.Hour)
	gb := &groupbuy.GroupBuy{
		ID:                     "gb-1",
		CreatorID:              "c-1",
		Creator:                &user.User{ID: "c-1", DisplayName: "Creator"},
		Managers:               []*user.User{{ID: "m-1"}},
		Title:                  "My GroupBuy",
		Description:            "Desc",
		CoverImageKey:          "cover/c-1/x.jpg",
		Status:                 groupbuy.GroupBuyStatusActive,
		CreatedAt:              now,
		Deadline:               &deadline,
		ExchangeRate:           decimal.RequireFromString("0.25"),
		ActualExchangeRate:     decPtr("0.24"),
		Rounding:               &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodCeil, Digit: 1},
		SourceCurrency:         "JPY",
		PricingMode:            groupbuy.PricingModeWholeOrder,
		PickupTiming:           groupbuy.PickupTimingAtArrival,
		PaymentTiming:          groupbuy.PaymentTimingAtDelivery,
		PaymentTimingChangedAt: &changed,
		CashEnabled:            true,
		TransferInstructions:   "台銀",
		PickupOptions: []*groupbuy.PickupOption{
			{ID: "po-1", Type: groupbuy.PickupTypeStore, Fee: 60, InfoMode: groupbuy.PickupInfoModeExternalLink, ExternalURL: "https://x.example", Note: "7-11"},
		},
		Products: []*groupbuy.Product{{ID: "p-1"}, {ID: "p-2"}},
	}
	view := &service.GroupBuyView{
		GroupBuy:        gb,
		EffectiveStatus: groupbuy.GroupBuyStatusEnded,
		CanManage:       true,
		Invites:         []*groupbuy.ManagerInvite{{ID: "inv-1", ExpiresAt: deadline, CreatedAt: now}},
		OrderCount:      4,
	}

	proto := toProtoGroupBuy(view, testImages)
	assert.Equal(t, "gb-1", proto.Id)
	s := proto.Settings
	assert.Equal(t, "My GroupBuy", s.Title)
	assert.Equal(t, "cover/c-1/x.jpg", s.CoverImageKey)
	assert.Equal(t, "https://img.test/cover/c-1/x.jpg", proto.CoverImageUrl)
	assert.True(t, s.Deadline.AsTime().Equal(deadline))
	assert.Equal(t, "0.25", s.ExchangeRate)
	assert.Equal(t, "0.24", s.ActualExchangeRate)
	assert.Equal(t, v1.RoundingMethod_ROUNDING_METHOD_CEIL, s.Rounding.Method)
	assert.Equal(t, int32(1), s.Rounding.Digit)
	assert.Equal(t, v1.PricingMode_PRICING_MODE_WHOLE_ORDER, s.PricingMode)
	assert.Equal(t, v1.PickupTiming_PICKUP_TIMING_AT_ARRIVAL, s.PickupTiming)
	assert.Equal(t, v1.PaymentTiming_PAYMENT_TIMING_AT_DELIVERY, s.PaymentTiming)
	assert.True(t, s.Payment.CashEnabled)
	assert.False(t, s.Payment.TransferEnabled)
	require.Len(t, s.PickupOptions, 1)
	assert.Equal(t, v1.PickupType_PICKUP_TYPE_STORE, s.PickupOptions[0].Type)
	assert.Equal(t, v1.PickupInfoMode_PICKUP_INFO_MODE_EXTERNAL_LINK, s.PickupOptions[0].InfoMode)
	assert.Equal(t, "https://x.example", s.PickupOptions[0].ExternalUrl)
	assert.Equal(t, "7-11", s.PickupOptions[0].Note)
	assert.Equal(t, v1.LifecycleStatus_LIFECYCLE_STATUS_OPEN, proto.Status)
	assert.Equal(t, v1.LifecycleStatus_LIFECYCLE_STATUS_CLOSED, proto.EffectiveStatus)
	assert.Equal(t, "Creator", proto.Creator.DisplayName)
	assert.True(t, proto.PaymentTimingChangedAt.AsTime().Equal(changed))
	assert.Equal(t, int32(2), proto.ProductCount)
	assert.True(t, proto.CanManage)
	assert.Len(t, proto.Managers, 1)
	require.Len(t, proto.Invites, 1)
	assert.Equal(t, "inv-1", proto.Invites[0].Id)
	assert.Nil(t, proto.Invites[0].UsedAt)
	assert.Equal(t, int32(4), proto.OrderCount)

	// Without CanManage the manager-only fields stay empty.
	view.CanManage = false
	proto = toProtoGroupBuy(view, testImages)
	assert.Nil(t, proto.Managers)
	assert.Nil(t, proto.Invites)
	assert.Zero(t, proto.OrderCount)
}

func TestToProtoGroupBuy_Nil(t *testing.T) {
	assert.Nil(t, toProtoGroupBuy(nil, testImages))
	assert.Nil(t, toProtoGroupBuy(&service.GroupBuyView{}, testImages))
}

func TestToProtoGroupBuy_NoDeadlineNoActualRate(t *testing.T) {
	proto := toProtoGroupBuy(&service.GroupBuyView{GroupBuy: &groupbuy.GroupBuy{
		ID:       "gb-2",
		Rounding: &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodFloor},
	}}, testImages)
	assert.Nil(t, proto.Settings.Deadline)
	assert.Empty(t, proto.Settings.ActualExchangeRate)
	assert.Nil(t, proto.PaymentTimingChangedAt)
}

func TestToProtoLifecycleStatus(t *testing.T) {
	for in, want := range map[groupbuy.GroupBuyStatus]v1.LifecycleStatus{
		groupbuy.GroupBuyStatusDraft:       v1.LifecycleStatus_LIFECYCLE_STATUS_DRAFT,
		groupbuy.GroupBuyStatusActive:      v1.LifecycleStatus_LIFECYCLE_STATUS_OPEN,
		groupbuy.GroupBuyStatusEnded:       v1.LifecycleStatus_LIFECYCLE_STATUS_CLOSED,
		groupbuy.GroupBuyStatusArchived:    v1.LifecycleStatus_LIFECYCLE_STATUS_ARCHIVED,
		groupbuy.GroupBuyStatusUnspecified: v1.LifecycleStatus_LIFECYCLE_STATUS_UNSPECIFIED,
	} {
		assert.Equal(t, want, toProtoLifecycleStatus(in), in)
	}
}

func TestFromProtoSettings(t *testing.T) {
	deadline := time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)
	in := fromProtoSettings(&v1.GroupBuySettings{
		Title:               "T",
		Description:         "D",
		CoverImageKey:       "cover/a/b.jpg",
		Deadline:            timestamppb.New(deadline),
		SourceCurrency:      "JPY",
		ExchangeRate:        "0.23",
		ActualExchangeRate:  "0.22",
		Rounding:            &v1.Rounding{Method: v1.RoundingMethod_ROUNDING_METHOD_ROUND, Digit: 2},
		PricingMode:         v1.PricingMode_PRICING_MODE_WHOLE_ORDER,
		NoticeText:          "N",
		ExpectedArrivalText: "E",
		PickupTiming:        v1.PickupTiming_PICKUP_TIMING_AT_ARRIVAL,
		PaymentTiming:       v1.PaymentTiming_PAYMENT_TIMING_AT_DELIVERY,
		Payment:             &v1.PaymentSettings{TransferEnabled: true, TransferInstructions: "I"},
		PickupOptions: []*v1.PickupOption{
			{Type: v1.PickupType_PICKUP_TYPE_HOME, Fee: 100, Note: " n "},
			{Type: v1.PickupType_PICKUP_TYPE_STORE, InfoMode: v1.PickupInfoMode_PICKUP_INFO_MODE_EXTERNAL_LINK, ExternalUrl: "https://x"},
		},
	})
	assert.Equal(t, "T", in.Title)
	assert.Equal(t, "D", in.Description)
	assert.Equal(t, "cover/a/b.jpg", in.CoverImageKey)
	require.NotNil(t, in.Deadline)
	assert.True(t, in.Deadline.Equal(deadline))
	assert.Equal(t, "0.23", in.ExchangeRate, "decimal strings pass through for the service to check")
	assert.Equal(t, "0.22", in.ActualExchangeRate)
	assert.Equal(t, groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodRound, Digit: 2}, *in.Rounding)
	assert.Equal(t, groupbuy.PricingModeWholeOrder, in.PricingMode)
	assert.Equal(t, "N", in.NoticeText)
	assert.Equal(t, "E", in.ExpectedArrivalText)
	assert.Equal(t, groupbuy.PickupTimingAtArrival, in.PickupTiming)
	assert.Equal(t, groupbuy.PaymentTimingAtDelivery, in.PaymentTiming)
	assert.Equal(t, &service.PaymentSettingsInput{TransferEnabled: true, TransferInstructions: "I"}, in.Payment)
	assert.Equal(t, []service.PickupOptionInput{
		{Type: groupbuy.PickupTypeHome, Fee: 100, Note: " n "},
		{Type: groupbuy.PickupTypeStore, InfoMode: groupbuy.PickupInfoModeExternalLink, ExternalURL: "https://x"},
	}, in.PickupOptions)

	empty := fromProtoSettings(nil)
	assert.Empty(t, empty.Title)
	assert.Nil(t, empty.Rounding)
	assert.Nil(t, empty.Payment, "no payment section sent")
}

func TestToProtoProduct(t *testing.T) {
	maxQty := 5
	p := &groupbuy.Product{
		ID:               "prod-1",
		GroupBuyID:       "gb-1",
		Name:             "Gadget",
		Description:      "Cool gadget",
		SourceURL:        "https://shop.example.jp/g",
		ImageKey:         "product/u/k.jpg",
		ExternalImageURL: "https://img.example.jp/g.jpg",
		PriceOriginal:    decimal.RequireFromString("1000"),
		ExchangeRate:     decPtr("0.25"),
		Rounding:         &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodFloor, Digit: 0},
		PriceFinal:       250,
		SortOrder:        3,
		Specs: []*groupbuy.ProductSpec{
			{ID: "s1", Name: "Large", IsDefault: false, MaxQuantity: &maxQty, SortOrder: 0, OrderedQuantity: 2,
				PerPersonLimit: &maxQty, ExternalImageURL: "https://img.example.jp/s.jpg", SourceURL: "https://shop.example.jp/s"},
			{ID: "s2", Name: "Small", SortOrder: 1, OrderedQuantity: 7, PriceOriginal: decPtr("1500.5"), PriceFinal: 375},
		},
	}
	p.Specs[0].PriceFinal = 250

	proto := toProtoProduct(p, testImages)
	assert.Equal(t, "prod-1", proto.Id)
	assert.Equal(t, "Gadget", proto.Name)
	assert.Equal(t, "product/u/k.jpg", proto.ImageKey)
	assert.Equal(t, "https://img.test/product/u/k.jpg", proto.ImageUrl, "an uploaded image is shown from the public base, ahead of an external one")
	assert.Equal(t, "https://shop.example.jp/g", proto.SourceUrl)
	assert.Equal(t, "1000", proto.PriceOriginal)
	assert.Equal(t, "0.25", proto.ExchangeRate)
	assert.Equal(t, int64(250), proto.PriceFinal)
	assert.Equal(t, int32(3), proto.SortOrder)
	require.NotNil(t, proto.Rounding)
	assert.Equal(t, v1.RoundingMethod_ROUNDING_METHOD_FLOOR, proto.Rounding.Method)
	require.Len(t, proto.Specs, 2)
	assert.Equal(t, "Large", proto.Specs[0].Name)
	require.NotNil(t, proto.Specs[0].MaxQuantity)
	assert.Equal(t, int32(5), *proto.Specs[0].MaxQuantity)
	assert.Equal(t, int32(2), proto.Specs[0].OrderedQuantity)
	assert.Equal(t, int32(3), proto.Specs[0].GetRemaining())
	assert.Equal(t, int32(5), proto.Specs[0].GetPerPersonLimit())
	assert.Equal(t, "https://img.example.jp/s.jpg", proto.Specs[0].ImageUrl, "an external image is shown as it is")
	assert.Equal(t, "https://shop.example.jp/s", proto.Specs[0].SourceUrl)
	assert.Nil(t, proto.Specs[1].MaxQuantity)
	assert.Nil(t, proto.Specs[1].Remaining, "unlimited")
	assert.Nil(t, proto.Specs[1].PerPersonLimit)
	assert.Equal(t, int32(7), proto.Specs[1].OrderedQuantity)
	assert.Equal(t, int32(1), proto.Specs[1].SortOrder)
	assert.Empty(t, proto.Specs[0].PriceOriginal, "uses the product's price")
	assert.Equal(t, int64(250), proto.Specs[0].PriceFinal)
	assert.Equal(t, "1500.5", proto.Specs[1].PriceOriginal)
	assert.Equal(t, int64(375), proto.Specs[1].PriceFinal)

	inheriting := toProtoProduct(&groupbuy.Product{ID: "p-2", PriceOriginal: decimal.RequireFromString("1")}, testImages)
	assert.Empty(t, inheriting.ExchangeRate, "inherits the group buy's rate")
	assert.Nil(t, inheriting.Rounding, "inherits the group buy's rounding")
}

func TestToProtoProduct_Nil(t *testing.T) {
	assert.Nil(t, toProtoProduct(nil, testImages))
}

func TestToProtoProducts(t *testing.T) {
	products := []*groupbuy.Product{
		{
			ID:            "p-1",
			GroupBuyID:    "gb-1",
			Name:          "P1",
			PriceOriginal: decimal.RequireFromString("100"),
			ExchangeRate:  decPtr("0.3"),
			PriceFinal:    30,
			Specs:         []*groupbuy.ProductSpec{{ID: "s-1", Name: "S1"}},
		},
		nil,
	}

	result := toProtoProducts(products, testImages)
	assert.Len(t, result, 2)
	assert.Equal(t, "p-1", result[0].Id)
	assert.Nil(t, result[1])
}

func TestTemplateMappers(t *testing.T) {
	rate := toProtoRateRoundingTemplate(&groupbuy.RateRoundingTemplate{
		ID: "tpl-1", Name: "JP", SourceCurrency: "JPY", ExchangeRate: decimal.RequireFromString("0.220000"),
		Rounding: groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodFloor, Digit: 2},
	})
	assert.Equal(t, "tpl-1", rate.Id)
	assert.Equal(t, "JPY", rate.SourceCurrency)
	assert.Equal(t, "0.22", rate.ExchangeRate)
	assert.Equal(t, v1.RoundingMethod_ROUNDING_METHOD_FLOOR, rate.Rounding.Method)
	assert.Equal(t, int32(2), rate.Rounding.Digit)

	in := fromProtoRateRoundingTemplate(rate)
	assert.Equal(t, "JP", in.Name)
	assert.Equal(t, "0.22", in.ExchangeRate)
	assert.Equal(t, groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodFloor, Digit: 2}, *in.Rounding)
	assert.Zero(t, fromProtoRateRoundingTemplate(nil))
	assert.Nil(t, fromProtoRateRoundingTemplate(&v1.RateRoundingTemplate{}).Rounding)

	spec := toProtoSpecTemplate(&groupbuy.SpecTemplate{ID: "s-1", Name: "Shoes", SpecNames: []string{"size", "color"}})
	assert.Equal(t, "s-1", spec.Id)
	assert.Equal(t, []string{"size", "color"}, spec.SpecNames)
	assert.Equal(t, service.SpecTemplateInput{Name: "Shoes", SpecNames: []string{"size", "color"}}, fromProtoSpecTemplate(spec))
	assert.Zero(t, fromProtoSpecTemplate(nil))
}
