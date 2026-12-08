package money_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/hatsubosi/buygo/api/internal/domain/domainerr"
	"github.com/hatsubosi/buygo/api/internal/domain/money"
)

func TestParsePrice(t *testing.T) {
	ok := []struct{ in, want string }{
		{"0", "0"},
		{"1458", "1458"},
		{"300.5", "300.5"},
		{"300.50", "300.5"},
		{"0.01", "0.01"},
		{"9999999999", "9999999999"},       // 10 integer digits: the limit
		{"9999999999.99", "9999999999.99"}, // and exactly 2 decimals
	}
	for _, c := range ok {
		t.Run("ok "+c.in, func(t *testing.T) {
			got, err := money.ParsePrice("price_original", c.in)
			require.NoError(t, err)
			assert.Equal(t, c.want, got.String())
		})
	}

	bad := []string{
		"1458.123", "-1", "1,458", " 1458 ", "1e3", "+5", ".5", "5.", "0x10", "１４５８",
		"", "12345678901", "1.2.3", "abc", "1_000", "−1", "NaN", "Infinity",
	}
	for _, in := range bad {
		t.Run("bad "+in, func(t *testing.T) {
			_, err := money.ParsePrice("price_original", in)
			require.ErrorIs(t, err, domainerr.ErrInvalidArgument)
			assert.Contains(t, err.Error(), "price_original", "the message names the field")
		})
	}
}

func TestParseRate(t *testing.T) {
	ok := []struct{ in, want string }{
		{"0.23", "0.23"},
		{"1", "1"},
		{"0.000001", "0.000001"},           // exactly 6 decimals
		{"999999.999999", "999999.999999"}, // 6 integer digits: the limit
		{"4.5", "4.5"},
	}
	for _, c := range ok {
		t.Run("ok "+c.in, func(t *testing.T) {
			got, err := money.ParseRate("exchange_rate", c.in)
			require.NoError(t, err)
			assert.Equal(t, c.want, got.String())
		})
	}

	bad := []string{
		"0.1234567", "1234567", "0", "0.000000", "-1", "1,5", " 1 ", "1e3", "+5", ".5", "5.", "0x10", "０.２３", "",
	}
	for _, in := range bad {
		t.Run("bad "+in, func(t *testing.T) {
			_, err := money.ParseRate("exchange_rate", in)
			require.ErrorIs(t, err, domainerr.ErrInvalidArgument)
			assert.Contains(t, err.Error(), "exchange_rate")
		})
	}
}

func TestParseOptionalRate(t *testing.T) {
	got, err := money.ParseOptionalRate("exchange_rate", "")
	require.NoError(t, err)
	assert.Nil(t, got, "empty means no override")

	got, err = money.ParseOptionalRate("exchange_rate", "0.25")
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "0.25", got.String())

	_, err = money.ParseOptionalRate("exchange_rate", "0")
	require.ErrorIs(t, err, domainerr.ErrInvalidArgument)
}

func TestParseOptionalPrice(t *testing.T) {
	got, err := money.ParseOptionalPrice("price_original", "")
	require.NoError(t, err)
	assert.Nil(t, got, "empty means none")

	got, err = money.ParseOptionalPrice("price_original", "0")
	require.NoError(t, err)
	require.NotNil(t, got)
	assert.Equal(t, "0", got.String())

	_, err = money.ParseOptionalPrice("price_original", "1.234")
	require.ErrorIs(t, err, domainerr.ErrInvalidArgument)
}

func TestParseDecimal_Limits(t *testing.T) {
	_, err := money.ParseDecimal("x", "123.456", 3, 3)
	require.NoError(t, err)
	_, err = money.ParseDecimal("x", "1234.456", 3, 3)
	require.ErrorIs(t, err, domainerr.ErrInvalidArgument, "four integer digits")
	_, err = money.ParseDecimal("x", "123.4567", 3, 3)
	require.ErrorIs(t, err, domainerr.ErrInvalidArgument, "four decimals is not rounded")
	_, err = money.ParseDecimal("x", "123", 0, 3)
	require.NoError(t, err)
	_, err = money.ParseDecimal("x", "1.5", 0, 3)
	require.ErrorIs(t, err, domainerr.ErrInvalidArgument, "no decimals allowed")
}

func TestCheckCurrency(t *testing.T) {
	for _, in := range []string{"JPY", "USD", "TWD"} {
		assert.NoError(t, money.CheckCurrency("source_currency", in), in)
	}
	for _, in := range []string{"jpy", "Jpy", "JP", "JPYY", "", " JPY", "J1Y", "ＪＰＹ"} {
		err := money.CheckCurrency("source_currency", in)
		require.ErrorIs(t, err, domainerr.ErrInvalidArgument, in)
		assert.Contains(t, err.Error(), "source_currency")
	}
}
