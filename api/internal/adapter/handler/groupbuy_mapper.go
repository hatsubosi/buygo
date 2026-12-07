package handler

import (
	"github.com/shopspring/decimal"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1 "github.com/hatsubosi/buygo/api/gen/buygo/v1"
	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
	"github.com/hatsubosi/buygo/api/internal/domain/money"
)

// fromProtoProducts converts the products of a request; it never returns
// nil, so an empty list still clears the products.
func fromProtoProducts(ps []*v1.Product) ([]*groupbuy.Product, error) {
	products := make([]*groupbuy.Product, 0, len(ps))
	for _, p := range ps {
		product, err := fromProtoProduct(p)
		if err != nil {
			return nil, err
		}
		products = append(products, product)
	}
	return products, nil
}

// optionalRate parses a rate where empty means "unchanged": it gives zero.
func optionalRate(s string) (decimal.Decimal, error) {
	rate, err := money.ParseOptionalRate("exchange_rate", s)
	if err != nil || rate == nil {
		return decimal.Decimal{}, err
	}
	return *rate, nil
}

// checkOptionalCurrency checks a source currency that may be left empty.
func checkOptionalCurrency(s string) error {
	if s == "" {
		return nil
	}
	return money.CheckCurrency("source_currency", s)
}

func fromProtoProduct(p *v1.Product) (*groupbuy.Product, error) {
	if p == nil {
		return nil, nil
	}

	var specs []*groupbuy.ProductSpec
	for _, s := range p.Specs {
		specs = append(specs, &groupbuy.ProductSpec{
			ID:   s.Id,
			Name: s.Name,
		})
	}

	var rc *groupbuy.RoundingConfig
	if p.RoundingConfig != nil {
		rc = &groupbuy.RoundingConfig{
			Method: groupbuy.RoundingMethod(p.RoundingConfig.Method),
			Digit:  int(p.RoundingConfig.Digit),
		}
	}

	price, err := money.ParsePrice("price_original", p.PriceOriginal)
	if err != nil {
		return nil, err
	}
	rate, err := money.ParseOptionalRate("exchange_rate", p.ExchangeRate)
	if err != nil {
		return nil, err
	}

	return &groupbuy.Product{
		ID:            p.Id,
		GroupBuyID:    p.GroupBuyId,
		Name:          p.Name,
		Description:   p.Description,
		ImageURL:      p.ImageUrl,
		PriceOriginal: price,
		ExchangeRate:  rate,
		Rounding:      rc,
		PriceFinal:    p.PriceFinal,
		MaxQuantity:   p.MaxQuantity,
		Specs:         specs,
	}, nil
}

func fromProtoShippingConfig(c *v1.ShippingConfig) *groupbuy.ShippingConfig {
	if c == nil {
		return nil
	}
	return &groupbuy.ShippingConfig{
		ID:    c.Id,
		Name:  c.Name,
		Type:  groupbuy.ShippingType(c.Type),
		Price: c.Price,
	}
}

func toProtoGroupBuy(gb *groupbuy.GroupBuy) *v1.GroupBuy {
	if gb == nil {
		return nil
	}

	var deadline *timestamppb.Timestamp
	if gb.Deadline != nil {
		deadline = timestamppb.New(*gb.Deadline)
	}

	return &v1.GroupBuy{
		Id:             gb.ID,
		Title:          gb.Title,
		Description:    gb.Description,
		CoverImageUrl:  gb.CoverImage,
		Status:         toProtoGroupBuyStatus(gb.Status),
		CreatedAt:      timestamppb.New(gb.CreatedAt),
		Deadline:       deadline,
		ExchangeRate:   gb.ExchangeRate.String(),
		RoundingConfig: toProtoRoundingConfig(gb.Rounding),
		Creator:        toProtoUserRef(gb.Creator),

		SourceCurrency:  gb.SourceCurrency,
		ShippingConfigs: toProtoShippingConfigs(gb.ShippingConfigs),
	}
}

func toProtoRoundingConfig(r *groupbuy.RoundingConfig) *v1.RoundingConfig {
	if r == nil {
		return nil
	}
	return &v1.RoundingConfig{
		Method: toProtoRoundingMethod(r.Method),
		Digit:  safeIntToInt32(r.Digit),
	}
}

func toProtoShippingConfigs(configs []*groupbuy.ShippingConfig) []*v1.ShippingConfig {
	var res []*v1.ShippingConfig
	for _, c := range configs {
		res = append(res, toProtoShippingConfig(c))
	}
	return res
}

func toProtoShippingConfig(c *groupbuy.ShippingConfig) *v1.ShippingConfig {
	if c == nil {
		return nil
	}
	return &v1.ShippingConfig{
		Id:    c.ID,
		Name:  c.Name,
		Type:  toProtoShippingType(c.Type),
		Price: c.Price,
	}
}

func toProtoProducts(products []*groupbuy.Product) []*v1.Product {
	var res []*v1.Product
	for _, p := range products {
		res = append(res, toProtoProduct(p))
	}
	return res
}

func toProtoProduct(p *groupbuy.Product) *v1.Product {
	if p == nil {
		return nil
	}
	var specs []*v1.ProductSpec
	for _, s := range p.Specs {
		specs = append(specs, &v1.ProductSpec{Id: s.ID, Name: s.Name})
	}
	var rc *v1.RoundingConfig
	if p.Rounding != nil {
		rc = &v1.RoundingConfig{
			Method: toProtoRoundingMethod(p.Rounding.Method),
			Digit:  safeIntToInt32(p.Rounding.Digit),
		}
	}
	return &v1.Product{
		Id:             p.ID,
		GroupBuyId:     p.GroupBuyID,
		Name:           p.Name,
		Description:    p.Description,
		ImageUrl:       p.ImageURL,
		PriceOriginal:  p.PriceOriginal.String(),
		ExchangeRate:   rateString(p.ExchangeRate),
		RoundingConfig: rc,
		PriceFinal:     p.PriceFinal,
		MaxQuantity:    p.MaxQuantity,
		Specs:          specs,
	}
}

func toProtoCategory(c *groupbuy.Category) *v1.Category {
	if c == nil {
		return nil
	}
	return &v1.Category{
		Id:        c.ID,
		Name:      c.Name,
		SpecNames: c.SpecNames,
	}
}

func toProtoPriceTemplate(pt *groupbuy.PriceTemplate) *v1.PriceTemplate {
	if pt == nil {
		return nil
	}
	var rc *v1.RoundingConfig
	if pt.Rounding != nil {
		rc = &v1.RoundingConfig{
			Method: toProtoRoundingMethod(pt.Rounding.Method),
			Digit:  safeIntToInt32(pt.Rounding.Digit),
		}
	}
	return &v1.PriceTemplate{
		Id:             pt.ID,
		Name:           pt.Name,
		SourceCurrency: pt.SourceCurrency,
		ExchangeRate:   pt.ExchangeRate.String(),
		RoundingConfig: rc,
	}
}

func fromProtoRoundingConfig(rc *v1.RoundingConfig) *groupbuy.RoundingConfig {
	if rc == nil {
		return nil
	}
	return &groupbuy.RoundingConfig{
		Method: groupbuy.RoundingMethod(rc.Method),
		Digit:  int(rc.Digit),
	}
}

// rateString writes an optional rate; nil (inherited) is the empty string.
func rateString(r *decimal.Decimal) string {
	if r == nil {
		return ""
	}
	return r.String()
}
