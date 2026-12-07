package groupbuy

import (
	"time"

	"github.com/shopspring/decimal"
)

// RateRoundingTemplate is a site-wide exchange rate and rounding setting an
// organizer can copy into a group buy. Applying it copies the values; the
// group buy never refers back to the template (PR-09).
type RateRoundingTemplate struct {
	ID             string
	Name           string
	SourceCurrency string
	ExchangeRate   decimal.Decimal
	Rounding       RoundingConfig
	CreatedAt      time.Time
}

// SpecTemplate is a site-wide list of spec names an organizer can copy into
// a product. Applying it copies the names (PR-09).
type SpecTemplate struct {
	ID        string
	Name      string
	SpecNames []string
	CreatedAt time.Time
}
