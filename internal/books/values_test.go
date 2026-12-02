package books

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// other packages set this global; books values must not depend on it
func withNumbersWithoutQuotes(t *testing.T) {
	t.Helper()
	old := decimal.MarshalJSONWithoutQuotes
	decimal.MarshalJSONWithoutQuotes = true
	t.Cleanup(func() { decimal.MarshalJSONWithoutQuotes = old })
}

func dec(s string) decimal.Decimal { return decimal.RequireFromString(s) }

func TestValues_MarshalCanonicalStrings(t *testing.T) {
	withNumbersWithoutQuotes(t)

	doc := struct {
		Money    Money    `json:"money"`
		Rate     Rate     `json:"rate"`
		Fraction Fraction `json:"fraction"`
		Whole    WholePLN `json:"whole"`
		Date     Date     `json:"date"`
		Month    Month    `json:"month"`
	}{
		Money:    NewMoney(dec("1000")),
		Rate:     NewRate(dec("4.27")),
		Fraction: NewFraction(dec("0.09750")),
		Whole:    NewWholePLN(dec("19334.50")),
		Date:     NewDate(2026, time.September, 30),
		Month:    NewMonth(2026, time.September),
	}

	b, err := json.Marshal(doc)
	require.NoError(t, err)
	assert.JSONEq(t, `{"money":"1000.00","rate":"4.2700","fraction":"0.0975","whole":"19335","date":"2026-09-30","month":"2026-09"}`, string(b))
	assert.Contains(t, string(b), `"money":"1000.00"`, "money must stay a string")
}

func TestMoney_UnmarshalAcceptsAnyDecimalForm(t *testing.T) {
	for _, in := range []string{`"1000"`, `"1000.0"`, `"1000.00"`, `"1000.000"`} {
		var m Money
		require.NoError(t, json.Unmarshal([]byte(in), &m), in)
		assert.True(t, m.Equal(dec("1000")), in)
	}
}

func TestValues_UnmarshalRejects(t *testing.T) {
	tests := []struct {
		name    string
		target  any
		in      string
		wantErr string
	}{
		{"money with three decimals", &Money{}, `"10.005"`, "more than 2 decimal places"},
		{"money as bare number", &Money{}, `10.5`, "expected a decimal string"},
		{"money not a number", &Money{}, `"ten"`, "invalid decimal"},
		{"rate zero", &Rate{}, `"0"`, "must be positive"},
		{"whole PLN with grosze", &WholePLN{}, `"10.50"`, "has decimal places"},
		{"bad date", &Date{}, `"30.09.2026"`, "expected YYYY-MM-DD"},
		{"date as number", &Date{}, `20260930`, "expected a date string"},
		{"bad month", &Month{}, `"2026-13"`, "expected YYYY-MM"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := json.Unmarshal([]byte(tt.in), tt.target)
			assert.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestValues_RoundTrip(t *testing.T) {
	withNumbersWithoutQuotes(t)

	in := `{"m":"21350.00","r":"4.2700","d":"2026-09-30","mo":"2026-09","w":"2320"}`
	var doc struct {
		M  Money    `json:"m"`
		R  Rate     `json:"r"`
		D  Date     `json:"d"`
		Mo Month    `json:"mo"`
		W  WholePLN `json:"w"`
	}
	require.NoError(t, json.Unmarshal([]byte(in), &doc))
	out, err := json.Marshal(doc)
	require.NoError(t, err)
	assert.JSONEq(t, in, string(out))
}

func TestRounding(t *testing.T) {
	tests := []struct {
		in, grosze, whole string
	}{
		{"19334.50", "19334.50", "19335"},
		{"19334.49", "19334.49", "19334"},
		{"10.005", "10.01", "10"},
		{"10.004", "10.00", "10"},
		{"-10.5", "-10.50", "-11"},
	}
	for _, tt := range tests {
		assert.True(t, RoundGrosze(dec(tt.in)).Equal(dec(tt.grosze)), "grosze %s", tt.in)
		assert.True(t, RoundWholePLN(dec(tt.in)).Equal(dec(tt.whole)), "whole %s", tt.in)
	}
}

func TestMonth(t *testing.T) {
	dec2026 := NewMonth(2026, time.December)
	assert.Equal(t, "2027-01", dec2026.Next().String())
	assert.Equal(t, "2026-11", dec2026.Prev().String())
	assert.Equal(t, "2025-12", NewMonth(2026, time.January).Prev().String())

	feb := NewMonth(2028, time.February)
	assert.Equal(t, "2028-02-29", feb.LastDay().String())
	assert.Equal(t, "2028-02-01", feb.FirstDay().String())

	assert.True(t, feb.Before(feb.Next()))
	assert.Equal(t, 0, feb.Compare(NewMonth(2028, time.February)))
	assert.Equal(t, 1, NewMonth(2029, time.January).Compare(dec2026))

	sep30 := NewDate(2026, time.September, 30)
	assert.Equal(t, "2026-09", sep30.Month().String())
	assert.Equal(t, "2026-10-01", sep30.AddDays(1).String())
	assert.True(t, sep30.Before(sep30.AddDays(1)))
}
