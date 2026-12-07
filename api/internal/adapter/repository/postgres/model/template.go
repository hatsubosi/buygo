package model

import (
	"time"

	"github.com/lib/pq"
	"github.com/shopspring/decimal"

	"github.com/hatsubosi/buygo/api/internal/domain/groupbuy"
)

// RateRoundingTemplate is a row of rate_rounding_templates.
type RateRoundingTemplate struct {
	ID             string `gorm:"primaryKey"`
	Name           string
	SourceCurrency string
	ExchangeRate   decimal.Decimal
	RoundingMethod string
	RoundingDigit  int
	CreatedAt      time.Time
}

func (RateRoundingTemplate) TableName() string { return "rate_rounding_templates" }

func FromDomainRateRoundingTemplate(t *groupbuy.RateRoundingTemplate) *RateRoundingTemplate {
	return &RateRoundingTemplate{
		ID:             t.ID,
		Name:           t.Name,
		SourceCurrency: t.SourceCurrency,
		ExchangeRate:   t.ExchangeRate,
		RoundingMethod: roundingMethodText(t.Rounding.Method),
		RoundingDigit:  t.Rounding.Digit,
		CreatedAt:      t.CreatedAt,
	}
}

func (m *RateRoundingTemplate) ToDomain() *groupbuy.RateRoundingTemplate {
	return &groupbuy.RateRoundingTemplate{
		ID:             m.ID,
		Name:           m.Name,
		SourceCurrency: m.SourceCurrency,
		ExchangeRate:   m.ExchangeRate,
		Rounding:       groupbuy.RoundingConfig{Method: roundingMethodFromText(m.RoundingMethod), Digit: m.RoundingDigit},
		CreatedAt:      m.CreatedAt,
	}
}

// SpecTemplate is a row of spec_templates.
type SpecTemplate struct {
	ID        string `gorm:"primaryKey"`
	Name      string
	SpecNames pq.StringArray `gorm:"type:text[]"`
	CreatedAt time.Time
}

func (SpecTemplate) TableName() string { return "spec_templates" }

func FromDomainSpecTemplate(t *groupbuy.SpecTemplate) *SpecTemplate {
	return &SpecTemplate{ID: t.ID, Name: t.Name, SpecNames: pq.StringArray(t.SpecNames), CreatedAt: t.CreatedAt}
}

func (m *SpecTemplate) ToDomain() *groupbuy.SpecTemplate {
	return &groupbuy.SpecTemplate{ID: m.ID, Name: m.Name, SpecNames: []string(m.SpecNames), CreatedAt: m.CreatedAt}
}
