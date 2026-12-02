package books

import (
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func ewpLine(lp int, kind, document, entry, revenue, notes string, parts ...RateAmount) RegisterLine {
	total := decimal.Zero
	for _, p := range parts {
		total = total.Add(p.Amount.Decimal)
	}
	return RegisterLine{
		RegisterEntry: RegisterEntry{LP: lp, EntryDate: mustDate(entry), RevenueDate: mustDate(revenue), Document: document, Amount: NewMoney(total), Notes: notes},
		Rates:         parts, Kind: kind,
	}
}

func ewpAt(pct, amount string) RateAmount {
	r, err := ParseRatePercent(pct)
	if err != nil {
		panic(err)
	}
	return RateAmount{Rate: r, Amount: NewMoney(dec(amount))}
}

// ewpRegister is a small year: an invoice, an invoice at two rates, the
// exchange difference of the first, and a correction of the second
func ewpRegister() RegisterExport {
	months := []RegisterMonth{
		{Period: NewMonth(2026, time.January), Entries: []RegisterLine{
			ewpLine(1, LineInvoice, "FV/2026/01/001", "2026-02-02", "2026-01-31", "", ewpAt("12", "21015.00")),
		}},
		{Period: NewMonth(2026, time.February), Entries: []RegisterLine{
			ewpLine(2, LineInvoice, "FV/2026/02/001", "2026-03-02", "2026-02-28", "", ewpAt("12", "8000.00"), ewpAt("8.5", "2000.00")),
			ewpLine(3, LineFXDifference, "DW/RK/P/FV/2026/01/001", "2026-02-10", "2026-02-10", "różnice kursowe FV/2026/01/001", ewpAt("12", "-8.50")),
		}},
		{Period: NewMonth(2026, time.March), Entries: []RegisterLine{
			ewpLine(4, LineCorrection, "FV/2026/02/001", "2026-03-15", "2026-03-01", "korekta FV/2026/02/001 z 2026-02", ewpAt("12", "-100.00")),
		}},
	}
	total := decimal.Zero
	for _, m := range months {
		for _, l := range m.Entries {
			total = total.Add(l.Amount.Decimal)
		}
	}
	return RegisterExport{Year: 2026, Months: months, Totals: RegisterTotals{Total: NewMoney(total)}}
}

func ewpSales(number string) (EWPSale, bool) {
	switch number {
	case "FV/2026/01/001":
		return EWPSale{KSeFNumber: "5555555555-20260202-0A1B2C3D4E5F-01", Country: "LT", VATID: "LT123456789"}, true
	case "FV/2026/02/001":
		return EWPSale{KSeFNumber: "5555555555-20260302-0A1B2C3D4E5F-02", Country: "GR", VATID: "EL012345678"}, true
	}
	return EWPSale{}, false
}

func TestEWPRows(t *testing.T) {
	rows, warnings, err := EWPRows(ewpRegister(), ewpSales)
	require.NoError(t, err)
	assert.Empty(t, warnings)
	require.Len(t, rows, 5, "the two-rate line gives two rows")

	jan, feb, mar := NewMonth(2026, time.January), NewMonth(2026, time.February), NewMonth(2026, time.March)
	assert.Equal(t, EWPRow{Month: jan, K1: 1, K2: "2026-02-02", K3: "2026-01-31", K4: "FV/2026/01/001", K5: "5555555555-20260202-0A1B2C3D4E5F-01", K6: "LT", K7: "123456789", K8: "21015.00", K9: "12"}, rows[0])

	twelve, eight := rows[1], rows[2]
	assert.Equal(t, "12 8000.00", twelve.K9+" "+twelve.K8)
	assert.Equal(t, "8.5 2000.00", eight.K9+" "+eight.K8)
	twelve.K8, twelve.K9, eight.K8, eight.K9 = "", "", "", ""
	assert.Equal(t, twelve, eight, "K_1 to K_7 and K_10 repeat (MF FAQ 144)")
	assert.Equal(t, "GR 012345678", twelve.K6+" "+twelve.K7, "the EL VAT prefix is Greece")

	assert.Equal(t, EWPRow{Month: feb, K1: 3, K2: "2026-02-10", K3: "2026-02-10", K4: "DW/RK/P/FV/2026/01/001", K8: "-8.50", K9: "12", K10: "różnice kursowe FV/2026/01/001"}, rows[3],
		"an internal document names no counterparty and no KSeF number")
	assert.Equal(t, EWPRow{Month: mar, K1: 4, K2: "2026-03-15", K3: "2026-03-01", K4: "FV/2026/02/001", K5: "5555555555-20260302-0A1B2C3D4E5F-02", K6: "GR", K7: "012345678", K8: "-100.00", K9: "12", K10: "korekta FV/2026/02/001 z 2026-02"}, rows[4],
		"a correction carries the corrected invoice")
}

func TestSplitTaxID(t *testing.T) {
	tests := []struct{ country, id, k6, k7 string }{
		{"LT", "LT123456789", "LT", "123456789"},
		{"GR", "EL012345678", "GR", "012345678"},
		{"PL", "5555555555", "PL", "5555555555"},
		{"PL", "PL5555555555", "PL", "5555555555"},
		{"DE", "DE 123 456 789", "DE", "123456789"},
		{"LT", "", "", ""},
	}
	for _, tt := range tests {
		k6, k7, unsplit := splitTaxID(tt.country, tt.id)
		assert.Equal(t, tt.k6+" "+tt.k7, k6+" "+k7, tt.id)
		assert.False(t, unsplit, tt.id)
	}
	k6, k7, unsplit := splitTaxID("US", "12-3456789")
	assert.Equal(t, " 12-3456789", k6+" "+k7)
	assert.True(t, unsplit)
}

func TestEWPRows_UnsplitTaxIDWarns(t *testing.T) {
	odd := func(string) (EWPSale, bool) { return EWPSale{Country: "US", VATID: "12-3456789"}, true }
	reg := ewpRegister()
	reg.Months = reg.Months[:1]
	reg.Totals.Total = NewMoney(dec("21015.00"))
	rows, warnings, err := EWPRows(reg, odd)
	require.NoError(t, err)
	assert.Equal(t, []string{"FV/2026/01/001: buyer tax ID 12-3456789 is written without its country (K_6)"}, warnings)
	assert.Equal(t, " 12-3456789", rows[0].K6+" "+rows[0].K7)
}

func TestEWPRows_Refusals(t *testing.T) {
	reg := ewpRegister()
	badKSeF := func(n string) (EWPSale, bool) { s, ok := ewpSales(n); s.KSeFNumber = "K-1"; return s, ok }
	_, _, err := EWPRows(reg, badKSeF)
	assert.EqualError(t, err, "register line 1 (FV/2026/01/001): K-1 is not a KSeF number (fix it with books set-ksef)")

	reg = ewpRegister()
	reg.Months[0].Entries[0].Rates = []RateAmount{{Rate: NewFraction(dec("0.2")), Amount: NewMoney(dec("21015.00"))}}
	_, _, err = EWPRows(reg, ewpSales)
	assert.EqualError(t, err, "register line 1 (FV/2026/01/001): the rate 20% is not one JPK_EWP knows")

	reg = ewpRegister()
	reg.Months[0].Entries[0].Notes = strings.Repeat("ż", 257)
	_, _, err = EWPRows(reg, ewpSales)
	assert.EqualError(t, err, "register line 1 (FV/2026/01/001): K_10 is longer than 256 characters")

	_, _, err = EWPRows(RegisterExport{Year: 2026}, ewpSales)
	assert.EqualError(t, err, "the register of 2026 has no lines; JPK_EWP needs at least one")

	reg = ewpRegister()
	reg.Totals.Total = NewMoney(dec("1.00"))
	_, _, err = EWPRows(reg, ewpSales)
	assert.EqualError(t, err, "the rows add up to 30906.50, the register of 2026 to 1.00")
}

func TestJPKYearReady_NoSettings(t *testing.T) {
	assert.EqualError(t, (&Ledger{}).JPKYearReady(2026), "no settings in the books")
	assert.EqualError(t, (&Ledger{}).JPKYearReady(2025), "JPK_EWP(4) covers the years from 2026")
}
