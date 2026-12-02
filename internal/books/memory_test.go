package books

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const memoryNIP = "1234563218"

// line is a purchase line at rate with its choices: "", half, none, and
// asset for a fixed asset
func line(name, rate string, choices ...string) PurchaseLine {
	l := PurchaseLine{Name: name, VATRate: rate, Net: NewMoney(decimal.NewFromInt(100)), VAT: NewMoney(decimal.NewFromInt(23))}
	for _, c := range choices {
		if c == "asset" {
			l.FixedAsset = true
		} else {
			l.Deduction = c
		}
	}
	return l
}

// purchase is a purchase from the supplier of memoryNIP received on day
// (2026-10-day)
func purchase(number string, day int, lines ...PurchaseLine) DomesticPurchase {
	received := NewDate(2026, 10, day)
	return DomesticPurchase{Number: number, IssueDate: received, ReceivedDate: &received,
		Supplier: DomesticSupplier{Name: "Orlen S.A.", NIP: memoryNIP}, Lines: lines}
}

func correction(number, of string, lines ...PurchaseLine) DomesticPurchase {
	p := purchase(number, 20, lines...)
	p.Corrects = &CorrectedDoc{Number: of, IssueDate: NewDate(2026, 10, 1)}
	return p
}

func stored(ps ...DomesticPurchase) []StoredDomesticPurchase {
	var out []StoredDomesticPurchase
	for _, p := range ps {
		out = append(out, StoredDomesticPurchase{Invoice: p, Path: "inputs/purchases/2026/" + p.ID() + ".json"})
	}
	return out
}

func TestRememberPurchase_Invoice(t *testing.T) {
	earlier := purchase("FV/1", 5,
		line("Pb95", "23", "half"),
		line("Rata leasingowa 10/36", "23", "half"),
		line("  Hot-dog. ", "8", "none"),
		line("Laptop", "23", "asset"),
		line("Mycie", "23", "half"), line("mycie", "23"),
		line("Kawa", "23", "none"), line("Kawa", "23", "none"))
	p := purchase("FV/2", 6,
		line("PB95", "23"),
		line("Rata leasingowa 11/36", "23"),
		line("hot-dog", "8"),
		line("laptop", "23"),
		line("Mycie", "23"),
		line("Kawa", "23"),
		line("", "23"),
		line("Szkolenie", "zw"))
	m := RememberPurchase(p, stored(earlier), nil)
	require.Len(t, m.Lines, 8)
	assert.Equal(t, LineMemory{From: "FV/1", Deduction: DeductHalf}, m.Lines[0], "the same name in other letters")
	assert.Empty(t, m.Lines[1].From, "the digits are kept")
	assert.Equal(t, "no line of FV/1 is named like this", m.Lines[1].Why.String())
	assert.Equal(t, LineMemory{From: "FV/1", Deduction: DeductNone}, m.Lines[2], "spaces and the punctuation at the ends")
	assert.Equal(t, LineMemory{From: "FV/1", Deduction: DeductFull, FixedAsset: true}, m.Lines[3])
	assert.Empty(t, m.Lines[4].From, "lines named alike booked differently")
	assert.Equal(t, "lines of FV/1 named like this were booked differently", m.Lines[4].Why.String())
	assert.Equal(t, LineMemory{From: "FV/1", Deduction: DeductNone}, m.Lines[5], "duplicates booked alike")
	assert.Equal(t, "a line without a name matches no line of FV/1", m.Lines[6].Why.String())
	assert.Equal(t, LineMemory{}, m.Lines[7], "no VAT to deduct, nothing to remember")
	assert.Empty(t, m.Notes)
}

func TestRememberPurchase_NoMatch(t *testing.T) {
	earlier := purchase("FV/0310/2026", 5, line("Rata leasingowa 10/36", "23", "half"), line("Opłata", "23"))
	m := RememberPurchase(purchase("FV/0311/2026", 6, line("Rata leasingowa 11/36", "23")), stored(earlier), nil)
	assert.Empty(t, m.Lines[0].From)
	require.Len(t, m.Notes, 1)
	assert.Equal(t, "FV/0310/2026 had: Rata leasingowa 10/36 half; no line here is named like those", m.Notes[0].String())

	plain := purchase("FV/0310/2026", 5, line("Opłata", "23"))
	m = RememberPurchase(purchase("FV/0311/2026", 6, line("Abonament", "23")), stored(plain), nil)
	assert.Empty(t, m.Notes, "nothing but the default to tell")

	m = RememberPurchase(purchase("FV/1", 6, line("Pb95", "23")), nil, nil)
	assert.Equal(t, PurchaseMemory{Lines: []LineMemory{{}}}, m, "no earlier purchase")
}

func TestRememberPurchase_Latest(t *testing.T) {
	older := purchase("FV/1", 5, line("Pb95", "23", "half"))
	newer := purchase("FV/2", 7, line("Pb95", "23", "none"))
	p := purchase("FV/3", 6, line("Pb95", "23"))
	m := RememberPurchase(p, stored(newer, older), nil)
	assert.Equal(t, "FV/2", m.Lines[0].From, "the latest by receipt date, even received after this one")

	// an older purchase booked again later does not change it: the receipt
	// date counts, not when it was booked
	again := purchase("FV/1", 5, line("Pb95", "23", "asset"))
	m = RememberPurchase(p, stored(newer, again), nil)
	assert.Equal(t, DeductNone, m.Lines[0].Deduction)

	// on the same day, the greater id
	sameDay := purchase("FV/9", 7, line("Pb95", "23"))
	m = RememberPurchase(p, stored(newer, sameDay), nil)
	assert.Equal(t, "FV/9", m.Lines[0].From)

	// a correction is passed over, booked or skipped
	corr := correction("KOR/1", "FV/2", line("Pb95", "23", "half"))
	m = RememberPurchase(p, stored(older, corr), []SkippedPurchase{{ID: "orlen-s-a--KOR-2", NIP: memoryNIP, Number: "KOR/2", Received: NewDate(2026, 10, 30), Correction: true}})
	assert.Equal(t, "FV/1", m.Lines[0].From)

	// the purchase itself is not remembered, by id or KSeF number
	self := purchase("FV/3", 6, line("Pb95", "23", "none"))
	m = RememberPurchase(p, stored(self), nil)
	assert.Empty(t, m.Lines[0].From)
	other := purchase("FV/3-x", 6, line("Pb95", "23", "none"))
	other.KSeFNumber, p.KSeFNumber = "1234563218-20261006-0A1B2C3D4E5F-01", "1234563218-20261006-0A1B2C3D4E5F-01"
	m = RememberPurchase(p, stored(other), nil)
	assert.Empty(t, m.Lines[0].From)

	// another NIP is another supplier
	elsewhere := purchase("FV/7", 9, line("Pb95", "23", "none"))
	elsewhere.Supplier.NIP = "9876543210"
	m = RememberPurchase(purchase("FV/3", 6, line("Pb95", "23")), stored(older, elsewhere), nil)
	assert.Equal(t, "FV/1", m.Lines[0].From)
}

func TestRememberPurchase_Skipped(t *testing.T) {
	older := purchase("FV/1", 5, line("Pb95", "23", "half"))
	skip := SkippedPurchase{ID: "orlen-s-a--SR-2026-03-0102", NIP: memoryNIP, Number: "SR/2026/03/0102", Reason: "private purchase", Received: NewDate(2026, 10, 8)}
	m := RememberPurchase(purchase("FV/3", 9, line("Pb95", "23")), stored(older), []SkippedPurchase{skip})
	assert.Empty(t, m.Lines[0].From, "a skip gives no choices")
	require.Len(t, m.Notes, 1)
	assert.Equal(t, "last time: skipped SR/2026/03/0102 (private purchase)", m.Notes[0].String())
}

func TestRememberPurchase_Correction(t *testing.T) {
	original := purchase("FV/1", 5,
		line("Paliwo", "23", "half"), line("Myjnia", "23", "half"),
		line("Hot-dog", "8", "none"))
	m := RememberPurchase(correction("KOR/1", "FV/1", line("correction of invoice FV/1", "23"), line("correction of invoice FV/1", "8")), stored(original), nil)
	assert.Equal(t, LineMemory{From: "FV/1", Deduction: DeductHalf}, m.Lines[0], "one choice at the rate")
	assert.Equal(t, LineMemory{From: "FV/1", Deduction: DeductNone}, m.Lines[1], "each rate its own")
	assert.Empty(t, m.Notes)

	// half and full at one rate: no default, and the split-line way
	mixed := purchase("FV/2", 5, line("Paliwo", "23", "half"), line("Serwis", "23"))
	m = RememberPurchase(correction("KOR/2", "FV/2", line("correction of invoice FV/2", "23")), stored(mixed), nil)
	assert.True(t, m.Lines[0].NoDeduction)
	assert.False(t, m.Lines[0].NoMark)
	assert.Equal(t, "the lines of FV/2 at 23 differ: Paliwo half; Serwis full", m.Lines[0].Why.String())
	require.Len(t, m.Notes, 1)
	assert.Contains(t, m.Notes[0].String(), "cannot be booked right as one line; book it with its lines split: aga books import-purchase <file>")

	// only the mark differs: both are asked
	marks := purchase("FV/3", 5, line("Laptop", "23", "asset"), line("Torba", "23"))
	m = RememberPurchase(correction("KOR/3", "FV/3", line("correction of invoice FV/3", "23")), stored(marks), nil)
	assert.True(t, m.Lines[0].NoDeduction)
	assert.True(t, m.Lines[0].NoMark)

	// a rate the original does not have, and an original not in the books
	m = RememberPurchase(correction("KOR/1", "FV/1", line("correction of invoice FV/1", "5")), stored(original), nil)
	assert.True(t, m.Lines[0].NoDeduction)
	assert.Equal(t, "FV/1 has no line at 5", m.Lines[0].Why.String())
	m = RememberPurchase(correction("KOR/9", "FV/0", line("correction of invoice FV/0", "23")), stored(original), nil)
	assert.True(t, m.Lines[0].NoDeduction)
	assert.Equal(t, "FV/0 is not in the books", m.Lines[0].Why.String())
	assert.Empty(t, m.Notes)

	// a gross-priced original is booked one line per rate, which the
	// correction's line takes
	gross := purchase("FV/4", 5, line("23%", "23", "none"))
	m = RememberPurchase(correction("KOR/4", "FV/4", line("correction of invoice FV/4", "23")), stored(gross), nil)
	assert.Equal(t, LineMemory{From: "FV/4", Deduction: DeductNone}, m.Lines[0])
}
