package groupbuy

import (
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

type PriceTemplate struct {
	ID             string
	Name           string
	SourceCurrency string
	ExchangeRate   decimal.Decimal
	Rounding       *RoundingConfig
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func NewPriceTemplate(name, sourceCurrency string, rate decimal.Decimal, rounding *RoundingConfig) *PriceTemplate {
	return &PriceTemplate{
		ID:             uuid.New().String(),
		Name:           name,
		SourceCurrency: sourceCurrency,
		ExchangeRate:   rate,
		Rounding:       rounding,
		CreatedAt:      time.Now(),
		UpdatedAt:      time.Now(),
	}
}
