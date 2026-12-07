package model

import (
	"database/sql/driver"
	"fmt"
	"strconv"
	"strings"
)

// WholeNumeric holds a numeric column, such as products.price_original
// (numeric(12,2)), for code that still works in whole units. It reads the
// database's decimal text without going through floating point and refuses
// a value with a non-zero fraction, which the whole-unit code cannot
// represent. Work item 2-2 replaces it with a decimal type.
type WholeNumeric int64

// Value writes the whole number; PostgreSQL converts it to numeric.
func (n WholeNumeric) Value() (driver.Value, error) {
	return int64(n), nil
}

// Scan reads the numeric's text form ("300.00") or an integer.
func (n *WholeNumeric) Scan(src any) error {
	var text string
	switch v := src.(type) {
	case int64:
		*n = WholeNumeric(v)
		return nil
	case string:
		text = v
	case []byte:
		text = string(v)
	default:
		return fmt.Errorf("WholeNumeric: cannot scan %T", src)
	}
	whole, frac, _ := strings.Cut(text, ".")
	if strings.Trim(frac, "0") != "" {
		return fmt.Errorf("WholeNumeric: %q has a fraction", text)
	}
	i, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return fmt.Errorf("WholeNumeric: %w", err)
	}
	*n = WholeNumeric(i)
	return nil
}
