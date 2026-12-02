package jpkewp

import (
	"context"
	"flag"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/xsd"
)

var update = flag.Bool("update", false, "regenerate the golden file")

func date(s string) books.Date {
	d, err := books.ParseDate(s)
	if err != nil {
		panic(err)
	}
	return d
}

func money(s string) books.Money { return books.NewMoney(decimal.RequireFromString(s)) }

func rate(s string) books.Fraction {
	f, err := books.ParseRatePercent(s)
	if err != nil {
		panic(err)
	}
	return f
}

func line(lp int, kind, document, entry, revenue, notes string, parts ...books.RateAmount) books.RegisterLine {
	total := decimal.Zero
	for _, p := range parts {
		total = total.Add(p.Amount.Decimal)
	}
	return books.RegisterLine{
		RegisterEntry: books.RegisterEntry{LP: lp, EntryDate: date(entry), RevenueDate: date(revenue), Document: document, Amount: books.NewMoney(total), Notes: notes},
		Rates:         parts, Kind: kind,
	}
}

func at(pct, amount string) books.RateAmount {
	return books.RateAmount{Rate: rate(pct), Amount: money(amount)}
}

// register is a small year: an invoice, an invoice at two rates, the exchange
// difference of the first, and a correction of the second
func register() books.RegisterExport {
	months := []books.RegisterMonth{
		{Period: books.NewMonth(2026, time.January), Entries: []books.RegisterLine{
			line(1, books.LineInvoice, "FV/2026/01/001", "2026-02-02", "2026-01-31", "", at("12", "21015.00")),
		}},
		{Period: books.NewMonth(2026, time.February), Entries: []books.RegisterLine{
			line(2, books.LineInvoice, "FV/2026/02/001", "2026-03-02", "2026-02-28", "", at("12", "8000.00"), at("8.5", "2000.00")),
			line(3, books.LineFXDifference, "DW/RK/P/FV/2026/01/001", "2026-02-10", "2026-02-10", "różnice kursowe FV/2026/01/001", at("12", "-8.50")),
		}},
		{Period: books.NewMonth(2026, time.March), Entries: []books.RegisterLine{
			line(4, books.LineCorrection, "FV/2026/02/001", "2026-03-15", "2026-03-01", "korekta FV/2026/02/001 z 2026-02", at("12", "-100.00")),
		}},
	}
	total := decimal.Zero
	for _, m := range months {
		for _, l := range m.Entries {
			total = total.Add(l.Amount.Decimal)
		}
	}
	return books.RegisterExport{Year: 2026, Months: months, Totals: books.RegisterTotals{Total: books.NewMoney(total)}}
}

func sales(number string) (books.EWPSale, bool) {
	switch number {
	case "FV/2026/01/001":
		return books.EWPSale{KSeFNumber: "5555555555-20260202-0A1B2C3D4E5F-01", Country: "LT", VATID: "LT123456789"}, true
	case "FV/2026/02/001":
		return books.EWPSale{KSeFNumber: "5555555555-20260302-0A1B2C3D4E5F-02", Country: "GR", VATID: "EL012345678"}, true
	}
	return books.EWPSale{}, false
}

func header() Header {
	born := date("1985-04-12")
	return Header{Year: 2026, NIP: "5555555555", Purpose: PurposeFirst, Created: time.Date(2027, 3, 21, 9, 30, 47, 0, time.Local),
		Taxpayer: books.JPKTaxpayer{FirstName: "Jan", Surname: "Kowalski", BirthDate: &born, TaxOfficeCode: "1471", Email: "jan@example.com"}}
}

func golden(t *testing.T) (Doc, []books.EWPRow) {
	t.Helper()
	rows, _, err := books.EWPRows(register(), sales)
	require.NoError(t, err)
	d, err := Build(rows, header())
	require.NoError(t, err)
	return d, rows
}

func TestBuild_Totals(t *testing.T) {
	d, _ := golden(t)
	assert.Equal(t, 5, d.Ctrl.LiczbaWierszy)
	assert.Equal(t, "30906.50", d.Ctrl.SumaPrzychodow)
}

// the golden file is the whole document; it validates against the official
// schema
func TestGolden(t *testing.T) {
	d, _ := golden(t)
	out, err := Marshal(d)
	require.NoError(t, err)
	const path = "testdata/ewp-2026.xml"
	if *update {
		require.NoError(t, os.WriteFile(path, out, 0o600))
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, string(want), string(out))

	if _, err := exec.LookPath("xmllint"); err != nil {
		t.Skip("xmllint not installed")
	}
	assert.NoError(t, xsd.Validate(context.Background(), out, Schema))

	d.Naglowek.CelZlozenia = PurposeCorrection
	out, err = Marshal(d)
	require.NoError(t, err)
	assert.Contains(t, string(out), "<CelZlozenia>2</CelZlozenia>")
	assert.NoError(t, xsd.Validate(context.Background(), out, Schema))
}

// a stored file gives its rows back, with their register months
func TestParseRows(t *testing.T) {
	_, rows := golden(t)
	data, err := os.ReadFile("testdata/ewp-2026.xml")
	require.NoError(t, err)
	got, err := ParseRows(data)
	require.NoError(t, err)
	assert.Equal(t, rows, got)

	_, err = ParseRows([]byte("<JPK"))
	assert.ErrorContains(t, err, "read the JPK_EWP file")
}
