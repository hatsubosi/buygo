package handler

import (
	"testing"
	"time"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/user"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
	now := time.Now()
	deadline := now.Add(24 * time.Hour)

	gb := &groupbuy.GroupBuy{
		ID:             "gb-1",
		Title:          "My GroupBuy",
		Description:    "Desc",
		CoverImage:     "http://cover.jpg",
		Status:         groupbuy.GroupBuyStatusActive,
		CreatedAt:      now,
		Deadline:       &deadline,
		ExchangeRate:   decimal.RequireFromString("0.25"),
		Rounding:       &groupbuy.RoundingConfig{Method: 2, Digit: 1},
		SourceCurrency: "JPY",
		ShippingConfigs: []*groupbuy.ShippingConfig{
			{ID: "sc-1", Name: "Standard", Type: 1, Price: 100},
		},
	}

	proto := toProtoGroupBuy(gb)
	assert.Equal(t, "gb-1", proto.Id)
	assert.Equal(t, "My GroupBuy", proto.Title)
	assert.Equal(t, "Desc", proto.Description)
	assert.Equal(t, "http://cover.jpg", proto.CoverImageUrl)
	assert.Equal(t, v1.GroupBuyStatus(groupbuy.GroupBuyStatusActive), proto.Status)
	assert.Equal(t, "0.25", proto.ExchangeRate)
	assert.Equal(t, "JPY", proto.SourceCurrency)
	assert.NotNil(t, proto.Deadline)
	assert.NotNil(t, proto.RoundingConfig)
	assert.Equal(t, v1.RoundingMethod(2), proto.RoundingConfig.Method)
	assert.Equal(t, int32(1), proto.RoundingConfig.Digit)
	assert.Len(t, proto.ShippingConfigs, 1)
	assert.Equal(t, "sc-1", proto.ShippingConfigs[0].Id)
}

func TestToProtoGroupBuy_Nil(t *testing.T) {
	assert.Nil(t, toProtoGroupBuy(nil))
}

func TestToProtoGroupBuy_NoDeadline(t *testing.T) {
	gb := &groupbuy.GroupBuy{
		ID:       "gb-2",
		Rounding: &groupbuy.RoundingConfig{Method: 1, Digit: 0},
	}
	proto := toProtoGroupBuy(gb)
	assert.Nil(t, proto.Deadline)
}

func TestToProtoProduct(t *testing.T) {
	p := &groupbuy.Product{
		ID:            "prod-1",
		GroupBuyID:    "gb-1",
		Name:          "Gadget",
		Description:   "Cool gadget",
		ImageURL:      "http://img.jpg",
		PriceOriginal: decimal.RequireFromString("1000"),
		ExchangeRate:  decPtr("0.25"),
		Rounding:      &groupbuy.RoundingConfig{Method: 1, Digit: 0},
		PriceFinal:    250,
		MaxQuantity:   10,
		Specs: []*groupbuy.ProductSpec{
			{ID: "s1", Name: "Large"},
			{ID: "s2", Name: "Small"},
		},
	}

	proto := toProtoProduct(p)
	assert.Equal(t, "prod-1", proto.Id)
	assert.Equal(t, "Gadget", proto.Name)
	assert.Equal(t, "1000", proto.PriceOriginal)
	assert.Equal(t, int64(250), proto.PriceFinal)
	assert.Len(t, proto.Specs, 2)
	assert.Equal(t, "Large", proto.Specs[0].Name)
	assert.NotNil(t, proto.RoundingConfig)
}

func TestToProtoProduct_Nil(t *testing.T) {
	assert.Nil(t, toProtoProduct(nil))
}

func TestToProtoShippingConfig(t *testing.T) {
	c := &groupbuy.ShippingConfig{
		ID:    "sc-1",
		Name:  "Express",
		Type:  2,
		Price: 500,
	}
	proto := toProtoShippingConfig(c)
	assert.Equal(t, "sc-1", proto.Id)
	assert.Equal(t, "Express", proto.Name)
	assert.Equal(t, v1.ShippingType(2), proto.Type)
	assert.Equal(t, int64(500), proto.Price)
}

func TestToProtoShippingConfig_Nil(t *testing.T) {
	assert.Nil(t, toProtoShippingConfig(nil))
}

func TestFromProtoProduct(t *testing.T) {
	proto := &v1.Product{
		Id:            "prod-1",
		GroupBuyId:    "gb-1",
		Name:          "Widget",
		PriceOriginal: "500",
		ExchangeRate:  "0.3",
		RoundingConfig: &v1.RoundingConfig{
			Method: v1.RoundingMethod(2),
			Digit:  1,
		},
		Specs: []*v1.ProductSpec{
			{Id: "s1", Name: "Red"},
		},
	}

	domain, err := fromProtoProduct(proto)
	require.NoError(t, err)
	assert.Equal(t, "prod-1", domain.ID)
	assert.Equal(t, "Widget", domain.Name)
	assert.True(t, decimal.NewFromInt(500).Equal(domain.PriceOriginal))
	assert.NotNil(t, domain.Rounding)
	assert.Equal(t, groupbuy.RoundingMethodCeil, domain.Rounding.Method)
	assert.Len(t, domain.Specs, 1)
}

func TestFromProtoProduct_Nil(t *testing.T) {
	p, err := fromProtoProduct(nil)
	require.NoError(t, err)
	assert.Nil(t, p)
}

func TestFromProtoShippingConfig(t *testing.T) {
	proto := &v1.ShippingConfig{
		Id:    "sc-1",
		Name:  "Store Pickup",
		Type:  v1.ShippingType_SHIPPING_TYPE_STORE_PICKUP,
		Price: 80,
	}

	domain := fromProtoShippingConfig(proto)
	assert.Equal(t, "sc-1", domain.ID)
	assert.Equal(t, "Store Pickup", domain.Name)
	assert.Equal(t, groupbuy.ShippingTypeStorePickup, domain.Type)
	assert.Equal(t, int64(80), domain.Price)
}

func TestFromProtoShippingConfig_Nil(t *testing.T) {
	assert.Nil(t, fromProtoShippingConfig(nil))
}

func TestToProtoProducts_And_Category_PriceTemplate(t *testing.T) {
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

	result := toProtoProducts(products)
	assert.Len(t, result, 2)
	assert.Equal(t, "p-1", result[0].Id)
	assert.Nil(t, result[1])

	cat := toProtoCategory(&groupbuy.Category{
		ID:        "cat-1",
		Name:      "Shoes",
		SpecNames: []string{"size", "color"},
	})
	assert.Equal(t, "cat-1", cat.Id)
	assert.Equal(t, "Shoes", cat.Name)
	assert.Equal(t, []string{"size", "color"}, cat.SpecNames)
	assert.Nil(t, toProtoCategory(nil))

	pt := toProtoPriceTemplate(&groupbuy.PriceTemplate{
		ID:             "tpl-1",
		Name:           "JP Template",
		SourceCurrency: "JPY",
		ExchangeRate:   decimal.RequireFromString("0.22"),
		Rounding:       &groupbuy.RoundingConfig{Method: groupbuy.RoundingMethodFloor, Digit: 0},
	})
	assert.Equal(t, "tpl-1", pt.Id)
	assert.Equal(t, "JP Template", pt.Name)
	assert.Equal(t, "JPY", pt.SourceCurrency)
	assert.Equal(t, v1.RoundingMethod_ROUNDING_METHOD_FLOOR, pt.RoundingConfig.Method)

	assert.Nil(t, toProtoPriceTemplate(nil))
}
