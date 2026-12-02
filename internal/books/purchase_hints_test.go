package books

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func unitPLN(s string) *Money {
	m := NewMoney(decimal.RequireFromString(s))
	return &m
}

// kinds are the hint kinds of line 0 of p from rows
func kinds(p DomesticPurchase, rows []InvoiceRow) []HintKind {
	var out []HintKind
	for _, h := range PurchaseHints(p, rows) {
		if h.Line == 0 {
			out = append(out, h.Kind)
		}
	}
	return out
}

func TestPurchaseHints_Codes(t *testing.T) {
	p := purchase("FV/1", 5, line("Towar", "23"))
	for _, tc := range []struct {
		name string
		row  InvoiceRow
		want []HintKind
	}{
		{"GTU_02", InvoiceRow{GTU: "GTU_02"}, []HintKind{HintFuel}},
		{"CN 2710", InvoiceRow{CN: "2710 19 43"}, []HintKind{HintFuel}},
		{"CN 2711", InvoiceRow{CN: "27111294"}, []HintKind{HintFuel}},
		{"GTU_07", InvoiceRow{GTU: "GTU_07"}, []HintKind{HintVehicle}},
		{"CN 8703", InvoiceRow{CN: "8703 23"}, []HintKind{HintVehicle}},
		{"PKWiU 55", InvoiceRow{PKWiU: "55.10.10.0"}, []HintKind{HintAccommodation}},
		{"PKWiU 56.10", InvoiceRow{PKWiU: "56.10.11.0"}, []HintKind{HintRestaurant}},
		{"PKWiU 56.30", InvoiceRow{PKWiU: "56.30.10.0"}, []HintKind{HintRestaurant}},
		{"catering 56.21", InvoiceRow{PKWiU: "56.21.11.0"}, nil},
		{"catering 56.29", InvoiceRow{PKWiU: "56.29.19.0"}, nil},
		{"another code", InvoiceRow{GTU: "GTU_12", PKWiU: "62.01", CN: "8471"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, kinds(p, []InvoiceRow{tc.row}))
		})
	}
	hints := PurchaseHints(p, []InvoiceRow{{GTU: "GTU_02"}})
	require.Len(t, hints, 1)
	assert.Equal(t, "line 1 looks like fuel (GTU_02): half if it is for a mixed-use vehicle (art. 86a)", hints[0].Text())
}

func TestPurchaseHints_Words(t *testing.T) {
	for _, tc := range []struct {
		name string
		want []HintKind
	}{
		{"Paliwo PB95", []HintKind{HintFuel}},
		{"benzyna bezołowiowa", []HintKind{HintFuel}},
		{"Olej napędowy Verva", []HintKind{HintFuel}},
		{"PB98", []HintKind{HintFuel}},
		{"LPG", []HintKind{HintFuel}},
		{"Diesel", []HintKind{HintFuel}},
		{"Nocleg 2 doby", []HintKind{HintAccommodation}},
		{"Usługi noclegowe", []HintKind{HintAccommodation}},
		{"Hotel Mercure", []HintKind{HintAccommodation}},
		{"zakwaterowanie", []HintKind{HintAccommodation}},
		{"Usługi restauracyjne", []HintKind{HintRestaurant}},
		{"Usługa gastronomiczna", []HintKind{HintRestaurant}},
		{"Posiłek regeneracyjny", []HintKind{HintRestaurant}},
		{"Superpaliwo", nil},
		{"Akcja hotelowa", []HintKind{HintAccommodation}},
		{"Pokój bezhotelowy", nil},
		{"Rata leasingowa", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := purchase("FV/1", 5, line(tc.name, "23"))
			assert.Equal(t, tc.want, kinds(p, []InvoiceRow{{Name: tc.name}}))
			assert.Equal(t, tc.want, kinds(p, nil), "an imported document's own line")
		})
	}
}

func TestPurchaseHints_FixedAsset(t *testing.T) {
	p := purchase("FV/1", 5, line("Laptop", "23"))
	assert.Equal(t, []HintKind{HintFixedAsset}, kinds(p, []InvoiceRow{{UnitNetPLN: unitPLN("10800.00")}}))
	assert.Nil(t, kinds(p, []InvoiceRow{{UnitNetPLN: unitPLN("10000.00")}}), "above 10,000 PLN only")
	assert.Nil(t, kinds(p, []InvoiceRow{{UnitNetPLN: unitPLN("12000.00"), Correction: true}}), "never on a correction")
	hints := PurchaseHints(p, []InvoiceRow{{UnitNetPLN: unitPLN("10800.00")}})
	assert.Equal(t, "line 1 costs 10800.00 PLN net a unit: check whether it is a fixed asset (K_40/K_41); 10,000 PLN is aga's round threshold for asking", hints[0].Text())

	// an imported document: its net price, else its net over its quantity,
	// in PLN at the printed rate
	l := line("Laptop", "23")
	l.Net = NewMoney(decimal.RequireFromString("21000"))
	q := NewFraction(decimal.NewFromInt(2))
	l.Quantity = &q
	assert.Equal(t, []HintKind{HintFixedAsset}, kinds(purchase("FV/1", 5, l), nil))
	q = NewFraction(decimal.NewFromInt(3))
	assert.Nil(t, kinds(purchase("FV/1", 5, l), nil), "7000 a unit")
	eur := purchase("FV/1", 5, line("Laptop", "23"))
	eur.Lines[0].Net = NewMoney(decimal.RequireFromString("2400"))
	eur.Currency = "EUR"
	eur.PLN = &PrintedPLN{Rate: NewFraction(decimal.RequireFromString("4.25"))}
	assert.Equal(t, []HintKind{HintFixedAsset}, kinds(eur, nil), "10,200 PLN")
}

// a hint the line's choice already follows is not shown
func TestPurchaseHints_Suppressed(t *testing.T) {
	assert.Nil(t, kinds(purchase("FV/1", 5, line("Paliwo", "23", "half")), nil))
	assert.Equal(t, []HintKind{HintFuel}, kinds(purchase("FV/1", 5, line("Paliwo", "23", "none")), nil))
	assert.Nil(t, kinds(purchase("FV/1", 5, line("Hotel", "23", "none")), nil))
	assert.Nil(t, kinds(purchase("FV/1", 5, line("Laptop", "23", "asset")), []InvoiceRow{{UnitNetPLN: unitPLN("12000")}}))
	assert.Nil(t, kinds(purchase("FV/1", 5, line("Paliwo", "zw")), nil), "no VAT to deduct")
}

// the rows of a gross-priced invoice booked into one line give a hint only
// when every one of them gives it
func TestPurchaseHints_GroupedRows(t *testing.T) {
	p := purchase("FV/1", 5, line("Nocleg; Nocleg; Parking", "8"))
	rows := []InvoiceRow{{Name: "Nocleg 12.10"}, {Name: "Hotel, doba 13.10", PKWiU: "55.10.10.0"}}
	hints := PurchaseHints(p, rows)
	require.Len(t, hints, 1)
	assert.Equal(t, HintAccommodation, hints[0].Kind)
	assert.Equal(t, "line 1 looks like accommodation (PKWiU 55.10.10.0, nocleg): none (art. 88 ust. 1 pkt 4), unless bought for resale", hints[0].Text())

	assert.Nil(t, kinds(p, append(rows, InvoiceRow{Name: "Parking"})), "a row without a signal")
	assert.Nil(t, kinds(p, []InvoiceRow{{Name: "Nocleg"}, {Name: "Kolacja", PKWiU: "56.10"}}), "rows that look different")
	assert.Nil(t, kinds(p, []InvoiceRow{{Line: -1, Name: "Nocleg"}}), "a row booked into no line")
}
