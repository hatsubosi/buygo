package groupbuy

import "github.com/shopspring/decimal"

// ProxyFeeKind is how a group buy charges for proposed products (PX-24).
type ProxyFeeKind int

const (
	ProxyFeeKindNone ProxyFeeKind = iota
	ProxyFeeKindFixed
	ProxyFeeKindPercent
)

// ProxyFee is the group buy's fee setting.
type ProxyFee struct {
	Kind    ProxyFeeKind
	Amount  int64           // fixed: whole TWD per piece
	Percent decimal.Decimal // percent: of the TWD amount, 3 is 3%
}

// On is the fee of one piece priced twd TWD (PX-25), or of twd TWD of goods
// (PX-27): the fixed amount, or the percent of twd rounded as rounding says.
func (f ProxyFee) On(twd int64, rounding RoundingConfig) int64 {
	switch f.Kind {
	case ProxyFeeKindFixed:
		return f.Amount
	case ProxyFeeKindPercent:
		return ConvertPrice(decimal.NewFromInt(twd), f.Percent.Shift(-2), rounding)
	default:
		return 0
	}
}
