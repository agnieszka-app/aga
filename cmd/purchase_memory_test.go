package cmd

import (
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/ksef/fake"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	correctionKSeF = "1234563218-20261005-0A1B2C3D4E5F-05"
	correctionID   = "biuro-rachunkowe-sp-z-o-o--KOR-0412-10-2026"
)

// purchaseCorrectionXML is a correction of the fixture's purchase lowering
// it by 100.00 net at 23% and 10.00 net at 8%
func purchaseCorrectionXML(t *testing.T) string {
	t.Helper()
	xml := unpaidFixture(t)
	for _, r := range [][2]string{
		{"<P_2>FV/0412/09/2026</P_2>", "<P_2>KOR/0412/10/2026</P_2>"},
		{"<RodzajFaktury>VAT</RodzajFaktury>", `<RodzajFaktury>KOR</RodzajFaktury>
    <PrzyczynaKorekty>rabat</PrzyczynaKorekty>
    <DaneFaKorygowanej>
      <DataWystFaKorygowanej>2026-10-02</DataWystFaKorygowanej>
      <NrFaKorygowanej>FV/0412/09/2026</NrFaKorygowanej>
      <NrKSeF>1</NrKSeF>
      <NrKSeFFaKorygowanej>` + purchaseKSeF + `</NrKSeFFaKorygowanej>
    </DaneFaKorygowanej>`},
		{"<P_13_1>666.66</P_13_1>\n    <P_14_1>153.33</P_14_1>\n    <P_13_2>100.00</P_13_2>\n    <P_14_2>8.00</P_14_2>\n    <P_13_7>50.00</P_13_7>",
			"<P_13_1>-100.00</P_13_1>\n    <P_14_1>-23.00</P_14_1>\n    <P_13_2>-10.00</P_13_2>\n    <P_14_2>-0.80</P_14_2>"},
	} {
		require.Contains(t, xml, r[0])
		xml = strings.Replace(xml, r[0], r[1], 1)
	}
	return xml
}

// correctedBooks are issue books with the fixture's purchase and its
// correction fetched from KSeF, the purchase booked with bookArgs
func correctedBooks(t *testing.T, bookArgs ...string) *repo.Repo {
	t.Helper()
	r, f := issueBooks(t, "prod")
	seedPurchase(f, purchaseKSeF, "FV/0412/09/2026", purchaseFixture(t))
	f.AddPurchase(fake.Purchase{KSeFNumber: correctionKSeF, InvoiceNumber: "KOR/0412/10/2026", SellerNIP: "1234563218",
		SellerName: "Biuro Rachunkowe Sp. z o.o.", Currency: "PLN", IssueDate: time.Date(2026, 10, 2, 0, 0, 0, 0, time.UTC),
		Invoicing: time.Date(2026, 10, 5, 9, 0, 0, 0, time.UTC), Net: "-110.00", VAT: "-23.80", Gross: "-133.80", XML: []byte(purchaseCorrectionXML(t))})
	_, _, err := runFetch(t, r)
	require.NoError(t, err)
	_, err = runBook(t, r, purchaseID, "", append([]string{"--yes"}, bookArgs...)...)
	require.NoError(t, err)
	return r
}

// bookedLines are the lines of the purchase stored as id
func bookedLines(t *testing.T, r *repo.Repo, id string) []books.PurchaseLine {
	t.Helper()
	p, ok := booking(t, r, id)
	require.True(t, ok, "%s is not in the books", id)
	return p.Invoice.Lines
}

// an imported purchase counts, and --yes applies the remembered choices,
// printed per line
func TestInvoiceBook_RememberedWithYes(t *testing.T) {
	r := fetchedBooks(t, string(purchaseFixture(t)))
	earlier := `{"schema":"domestic-purchase/v1","number":"FV/0300/08/2026","issue_date":"2026-09-01","received_date":"2026-09-02",
  "currency":"PLN","supplier":{"name":"Biuro Rachunkowe Sp. z o.o.","nip":"1234563218"},
  "lines":[{"name":"Kadry i płace,  sierpień 2026","net":"333.33","vat_rate":"23","vat":"76.67","deduction":"half"},
    {"name":"Kadry i płace, wrzesień 2026","net":"333.33","vat_rate":"23","vat":"76.67","deduction":"half","fixed_asset":true}],
  "net_total":"666.66","vat_total":"153.34","gross_total":"820.00",
  "source":{"file":"FV.pdf","sha256":"` + strings.Repeat("c", 64) + `"}}`
	_, err := runImportPurchase(t, r, "", writeInvoice(t, earlier), "--yes")
	require.NoError(t, err)

	out, err := runBook(t, r, purchaseID, "", "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "  1. Prowadzenie księgowości, wrzesień 2026: net 333.33, VAT 76.66 at 23, deducted in full (no line of FV/0300/08/2026 is named like this)\n")
	assert.Contains(t, out, "  2. Kadry i płace, wrzesień 2026: net 333.33, VAT 76.67 at 23, half deducted (as in FV/0300/08/2026), fixed asset (as in FV/0300/08/2026)\n")
	lines := bookedLines(t, r, purchaseID)
	assert.Equal(t, books.DeductFull, lines[0].Deduct())
	assert.Equal(t, books.DeductHalf, lines[1].Deduct())
	assert.True(t, lines[1].FixedAsset)
}

// the walk reads the books again after each commit, so a purchase booked in
// it is remembered for the next one
func TestInvoiceBookWalk_Remembers(t *testing.T) {
	r := walkBooks(t, same)
	out, err := runWalk(t, r, "2=none\ny\ny\ny\n")
	require.NoError(t, err)
	assert.Contains(t, out, "  2. Kadry i płace, wrzesień 2026: net 333.33, VAT 76.67 at 23, not deducted (as in FV/0500/10/2026)\n")
	assert.Contains(t, out, "  1. Prowadzenie księgowości, wrzesień 2026: net 333.33, VAT 76.66 at 23, deducted in full (as in FV/0500/10/2026)\n")
	for _, id := range []string{walkFirst, walkSecond, walkThird} {
		assert.Equal(t, books.DeductNone, bookedLines(t, r, id)[1].Deduct(), id)
	}
}

// a correction takes its original's choice at each rate when they agree;
// at a rate where they differ the line has no default
func TestInvoiceBook_CorrectionRemembers(t *testing.T) {
	r := correctedBooks(t, "--line", "1=half")

	out, err := runBook(t, r, correctionID, "", "--yes")
	assert.ErrorContains(t, err, "the books cannot tell some lines of purchase "+correctionID+"; give them with --line: 1=full, 1=half or 1=none")
	assert.Contains(t, out, "  1. correction of invoice FV/0412/09/2026: net -100.00, VAT -23.00 at 23, deduction to choose: 1=full, 1=half or 1=none (the lines of FV/0412/09/2026 at 23 differ: Kadry i płace, wrzesień 2026 full; Prowadzenie księgowości, wrzesień 2026 half)\n")
	assert.Contains(t, out, "  2. correction of invoice FV/0412/09/2026: net -10.00, VAT -0.80 at 8, deducted in full (as in FV/0412/09/2026)\n")
	assert.Contains(t, out, "cannot be booked right as one line; book it with its lines split: aga books import-purchase <file>")
	_, booked := booking(t, r, correctionID)
	assert.False(t, booked)

	// a bare y asks for the choice; given, y books
	out, err = runBook(t, r, correctionID, "y\n1=half\ny\n")
	require.NoError(t, err)
	assert.Contains(t, out, "The books cannot tell some lines; choose first: 1=full, 1=half or 1=none\n")
	assert.Contains(t, out, "half deducted (chosen)")
	assert.Equal(t, books.DeductHalf, bookedLines(t, r, correctionID)[0].Deduct())
	assert.Equal(t, books.DeductFull, bookedLines(t, r, correctionID)[1].Deduct())
	requireVerified(t, r)
}

func TestInvoiceBook_CorrectionChoicesWithYes(t *testing.T) {
	r := correctedBooks(t, "--line", "1=half")
	_, err := runBook(t, r, correctionID, "", "--yes", "--line", "1=full")
	require.NoError(t, err)
	assert.Equal(t, books.DeductFull, bookedLines(t, r, correctionID)[0].Deduct())
}

// only the fixed-asset mark differs at the rate: both are asked
func TestInvoiceBook_CorrectionMarkDiffers(t *testing.T) {
	r := correctedBooks(t, "--line", "1=asset")
	out, err := runBook(t, r, correctionID, "1=full\ny\n1=noasset\ny\n")
	require.NoError(t, err)
	assert.Contains(t, out, "deduction to choose: 1=full, 1=half or 1=none (the lines of FV/0412/09/2026 at 23 differ: Kadry i płace, wrzesień 2026 full; Prowadzenie księgowości, wrzesień 2026 asset), fixed asset to choose: 1=asset or 1=noasset\n")
	assert.Contains(t, out, "The books cannot tell some lines; choose first: 1=asset or 1=noasset\n")
	lines := bookedLines(t, r, correctionID)
	assert.Equal(t, books.DeductFull, lines[0].Deduct())
	assert.False(t, lines[0].FixedAsset)
}

// the name aga gives a correction's line is stored in English, as data,
// and shown in the output language
func TestInvoiceBook_CorrectionLineNameTranslated(t *testing.T) {
	r := correctedBooks(t, "--line", "1=none", "--line", "2=none")
	withLanguage(t)
	i18n.Set(i18n.PL)
	out, err := runBook(t, r, correctionID, "", "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "  1. korekta faktury FV/0412/09/2026: netto -100.00, VAT -23.00 według 23, bez odliczenia (jak w FV/0412/09/2026)\n")
	assert.NotContains(t, out, "correction of invoice")
	assert.Equal(t, "correction of invoice FV/0412/09/2026", bookedLines(t, r, correctionID)[0].Name)
}

// one choice at the rate is inherited, with no note
func TestInvoiceBook_CorrectionInherits(t *testing.T) {
	r := correctedBooks(t, "--line", "1=none", "--line", "2=none")
	out, err := runBook(t, r, correctionID, "", "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "  1. correction of invoice FV/0412/09/2026: net -100.00, VAT -23.00 at 23, not deducted (as in FV/0412/09/2026)\n")
	assert.NotContains(t, out, "lines split")
	assert.Equal(t, books.DeductNone, bookedLines(t, r, correctionID)[0].Deduct())
}
