package fa3

import (
	"testing"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInWords(t *testing.T) {
	tests := []struct{ amount, pl, en string }{
		// the amount of raw/09.2026.pdf, as inFakt wrote it
		{"6382.00", "sześć tysięcy trzysta osiemdziesiąt dwa EUR 0/100", "Six thousand three hundred and eighty-two EUR 0/100"},
		{"0", "zero EUR 0/100", "Zero EUR 0/100"},
		{"0.05", "zero EUR 5/100", "Zero EUR 5/100"},
		{"1", "jeden EUR 0/100", "One EUR 0/100"},
		{"2", "dwa EUR 0/100", "Two EUR 0/100"},
		{"5", "pięć EUR 0/100", "Five EUR 0/100"},
		{"11", "jedenaście EUR 0/100", "Eleven EUR 0/100"},
		{"12", "dwanaście EUR 0/100", "Twelve EUR 0/100"},
		{"15", "piętnaście EUR 0/100", "Fifteen EUR 0/100"},
		{"19", "dziewiętnaście EUR 0/100", "Nineteen EUR 0/100"},
		{"20", "dwadzieścia EUR 0/100", "Twenty EUR 0/100"},
		{"21", "dwadzieścia jeden EUR 0/100", "Twenty-one EUR 0/100"},
		{"100", "sto EUR 0/100", "One hundred EUR 0/100"},
		{"101", "sto jeden EUR 0/100", "One hundred and one EUR 0/100"},
		{"215.99", "dwieście piętnaście EUR 99/100", "Two hundred and fifteen EUR 99/100"},
		{"1000", "tysiąc EUR 0/100", "One thousand EUR 0/100"},
		{"1001", "tysiąc jeden EUR 0/100", "One thousand and one EUR 0/100"},
		{"2000", "dwa tysiące EUR 0/100", "Two thousand EUR 0/100"},
		{"4000", "cztery tysiące EUR 0/100", "Four thousand EUR 0/100"},
		{"5000", "pięć tysięcy EUR 0/100", "Five thousand EUR 0/100"},
		{"12000", "dwanaście tysięcy EUR 0/100", "Twelve thousand EUR 0/100"},
		{"12345", "dwanaście tysięcy trzysta czterdzieści pięć EUR 0/100", "Twelve thousand three hundred and forty-five EUR 0/100"},
		{"22000", "dwadzieścia dwa tysiące EUR 0/100", "Twenty-two thousand EUR 0/100"},
		{"101000", "sto jeden tysięcy EUR 0/100", "One hundred and one thousand EUR 0/100"},
		{"112000", "sto dwanaście tysięcy EUR 0/100", "One hundred and twelve thousand EUR 0/100"},
		{"1000000", "milion EUR 0/100", "One million EUR 0/100"},
		{"3000500", "trzy miliony pięćset EUR 0/100", "Three million five hundred EUR 0/100"},
		{"25000000", "dwadzieścia pięć milionów EUR 0/100", "Twenty-five million EUR 0/100"},
		{"2000000001", "dwa miliardy jeden EUR 0/100", "Two billion and one EUR 0/100"},
		{"999999999999.99", "dziewięćset dziewięćdziesiąt dziewięć miliardów dziewięćset dziewięćdziesiąt dziewięć milionów dziewięćset dziewięćdziesiąt dziewięć tysięcy dziewięćset dziewięćdziesiąt dziewięć EUR 99/100",
			"Nine hundred and ninety-nine billion nine hundred and ninety-nine million nine hundred and ninety-nine thousand nine hundred and ninety-nine EUR 99/100"},
	}
	for _, tt := range tests {
		t.Run(tt.amount, func(t *testing.T) {
			w, err := InWords(books.NewMoney(decimal.RequireFromString(tt.amount)), "EUR")
			require.NoError(t, err)
			assert.Equal(t, tt.pl, w.PL)
			assert.Equal(t, tt.en, w.EN)
		})
	}
}

func TestInWordsLimits(t *testing.T) {
	for _, amount := range []string{"-1", "-0.01", "1000000000000"} {
		_, err := InWords(books.NewMoney(decimal.RequireFromString(amount)), "EUR")
		assert.ErrorContains(t, err, "cannot be written in words", amount)
	}
	w, err := InWords(books.NewMoney(decimal.RequireFromString("10.005")), "PLN")
	require.NoError(t, err)
	assert.Equal(t, "dziesięć PLN 1/100", w.PL, "rounded to grosze first")
}
