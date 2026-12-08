// Package money parses the decimal strings the API carries for prices,
// exchange rates and fee amounts (algorithms.md A-2). Every caller uses
// these functions instead of its own parsing, so the format rules live in
// one place.
package money

import (
	"fmt"
	"regexp"

	"github.com/shopspring/decimal"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
)

// Digits of the numeric columns: prices and fees are numeric(12,2), rates
// numeric(12,6).
const (
	PriceIntDigits  = 10
	PriceFracDigits = 2
	RateIntDigits   = 6
	RateFracDigits  = 6
)

var currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)

// ParseDecimal parses s as a plain non-negative decimal with at most maxInt
// integer digits and maxFrac decimals: ASCII digits, an optional point with
// at least one digit on each side, nothing else. Input with more decimals is
// rejected, never rounded, because a numeric column would round it silently.
// field names the request field in the error message.
func ParseDecimal(field, s string, maxFrac, maxInt int) (decimal.Decimal, error) {
	pattern := fmt.Sprintf(`^[0-9]{1,%d}`, maxInt)
	if maxFrac > 0 {
		pattern += fmt.Sprintf(`(\.[0-9]{1,%d})?`, maxFrac)
	}
	if !regexp.MustCompile(pattern + `$`).MatchString(s) {
		return decimal.Decimal{}, invalid(field, maxInt, maxFrac)
	}
	d, err := decimal.NewFromString(s)
	if err != nil {
		return decimal.Decimal{}, invalid(field, maxInt, maxFrac)
	}
	return d, nil
}

// ParsePrice parses an original price: up to 10 integer digits and 2
// decimals; 0 is allowed.
func ParsePrice(field, s string) (decimal.Decimal, error) {
	return ParseDecimal(field, s, PriceFracDigits, PriceIntDigits)
}

// ParseOptionalPrice parses a price that may be left out: the empty string
// means "none" and gives nil (a spec's own price, PR-13).
func ParseOptionalPrice(field, s string) (*decimal.Decimal, error) {
	if s == "" {
		return nil, nil
	}
	d, err := ParsePrice(field, s)
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// ParseRate parses a required exchange rate: up to 6 integer digits and 6
// decimals, greater than 0.
func ParseRate(field, s string) (decimal.Decimal, error) {
	d, err := ParseDecimal(field, s, RateFracDigits, RateIntDigits)
	if err != nil {
		return decimal.Decimal{}, err
	}
	if !d.IsPositive() {
		return decimal.Decimal{}, fmt.Errorf("%w: %s 必須大於 0", domainerr.ErrInvalidArgument, field)
	}
	return d, nil
}

// ParseOptionalRate parses an exchange rate that may be left out: the empty
// string means "none" and gives nil.
func ParseOptionalRate(field, s string) (*decimal.Decimal, error) {
	if s == "" {
		return nil, nil
	}
	d, err := ParseRate(field, s)
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// CheckCurrency checks a source currency code: three upper-case letters
// (ISO 4217 style). It is not upper-cased for the caller.
func CheckCurrency(field, s string) error {
	if !currencyPattern.MatchString(s) {
		return fmt.Errorf("%w: %s 必須是三個大寫英文字母，例如 JPY", domainerr.ErrInvalidArgument, field)
	}
	return nil
}

func invalid(field string, maxInt, maxFrac int) error {
	if maxFrac == 0 {
		return fmt.Errorf("%w: %s 必須是最多 %d 位數的整數", domainerr.ErrInvalidArgument, field, maxInt)
	}
	return fmt.Errorf("%w: %s 必須是數字，最多 %d 位整數、%d 位小數", domainerr.ErrInvalidArgument, field, maxInt, maxFrac)
}
