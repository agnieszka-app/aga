package cmd

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
)

const v7kKSeF = "5555555555-20261106-0A1B2C3D4E5F-01"

// v7kBooks are books on the cash method from January 2026 with an October
// invoice in KSeF, its rate, the jpk block and the GTU decision, seen on
// 2026-11-20; quarterly says whether settings.json files Q4 quarterly yet
func v7kBooks(t *testing.T, quarterly bool) *repo.Repo {
	t.Helper()
	r := newTestBooksWith(t, append([]string{"--from", "2026-01", "--vat-method", "cash"}, jpkFlags...)...)
	old := booksToday
	booksToday = func() books.Date { return books.NewDate(2026, 11, 20) }
	t.Cleanup(func() { booksToday = old })
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/10/001", "2026-10-31", "5000.00")), "--yes", "--ksef-number", v7kKSeF)
	require.NoError(t, err)
	s, _, _ := testStreams("")
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(context.Background(), r, s))
	v7mSettings(t, r, true)
	if quarterly {
		fileQuarterlyFrom(t, r, "2026-10")
	}
	return r
}

// fileQuarterlyFrom adds a settings period filing VAT quarterly from month,
// as a hand edit committed by books replay
func fileQuarterlyFrom(t *testing.T, r *repo.Repo, month string) {
	t.Helper()
	data, err := r.ReadFile(books.SettingsFile)
	require.NoError(t, err)
	var settings map[string]any
	require.NoError(t, json.Unmarshal(data, &settings))
	periods := settings["periods"].([]any)
	last := map[string]any{}
	for k, v := range periods[len(periods)-1].(map[string]any) {
		last[k] = v
	}
	last["from"], last["vat_filing"] = month, "quarterly"
	settings["periods"] = append(periods, last)
	out, err := json.MarshalIndent(settings, "", "  ")
	require.NoError(t, err)
	require.NoError(t, r.WriteFile(books.SettingsFile, append(out, '\n')))
	s, _, _ := testStreams("")
	require.NoError(t, (&booksReplayOptions{reason: "quarterly VAT filing"}).run(context.Background(), r, s))
}

func runJPKV7K(t *testing.T, r *repo.Repo, month string, args ...string) (string, error) {
	t.Helper()
	old := jpkNow
	jpkNow = func() time.Time { return time.Date(2026, 11, 20, 9, 30, 47, 500, time.UTC) }
	t.Cleanup(func() { jpkNow = old })
	o := &booksJPKV7KOptions{}
	parseOpts(t, o, args...)
	s, out, _ := testStreams("")
	err := o.run(context.Background(), r, month, s)
	return out.String(), err
}

func readV7KRecord(t *testing.T, r *repo.Repo, m string, version int) books.JPKV7MRecord {
	t.Helper()
	month, err := books.ParseMonth(m)
	require.NoError(t, err)
	_, record := books.JPKPaths(month, version, books.StructureV7K)
	data, err := r.ReadFile(record)
	require.NoError(t, err)
	rec, err := books.Decode[books.JPKV7MRecord](data)
	require.NoError(t, err)
	return rec
}

// October, month 1 of Q4 filed quarterly: the ledger-only JPK_V7K, written,
// filed and confirmed at close, its snapshot without the declaration
func TestBooksJPKV7K_LedgerOnlyMonth(t *testing.T) {
	needXmllint(t)
	r := v7kBooks(t, true)
	ctx := context.Background()

	_, err := runJPKV7M(t, r, "2026-10")
	assert.EqualError(t, err, "2026-10 is filed quarterly (vat_filing in settings.json): write its JPK_V7K with aga books jpk-v7k 2026-10")
	_, err = runJPKV7K(t, r, "2026-09")
	assert.EqualError(t, err, `2026-09 is filed monthly: write its JPK_V7M with aga books jpk-v7m 2026-09; quarterly filing is "vat_filing": "quarterly" in settings.json`)
	_, err = runJPKV7K(t, r, "2026-11")
	assert.EqualError(t, err, "2026-11 has not ended yet; its JPK_V7K is written after it ends")
	_, err = runJPKV7K(t, r, "2026-10", "--filed")
	assert.EqualError(t, err, "2026-10 has no JPK_V7K file waiting to be filed; write one with aga books jpk-v7k 2026-10")

	check := filepath.Join(t.TempDir(), "check.xml")
	out, err := runJPKV7K(t, r, "2026-10", "--check", "-o", check)
	require.NoError(t, err)
	assert.Equal(t, "✓ "+check+": 1 sales rows, 0 purchase rows, the ledger only: the quarter 2026-Q4 is declared with 2026-12, valid against the JPK_V7K(3) schema (not recorded)\n", out)
	assert.False(t, r.Exists("jpk/2026/JPK_V7K_2026-10.xml"), "nothing in the books")

	out, err = runJPKV7K(t, r, "2026-10", "--validate")
	require.NoError(t, err)
	assert.Contains(t, out, "  jpk/2026/JPK_V7K_2026-10.xml: 1 sales rows, 0 purchase rows, the ledger only: the quarter 2026-Q4 is declared with 2026-12\n")
	assert.Contains(t, out, "  valid against the JPK_V7K(3) schema\n")
	assert.Contains(t, out, "  file it in Klient JPK WEB by 2026-11-25\n")
	assert.Contains(t, out, "  after filing it: aga books period close 2026-10\n")
	assert.Equal(t, "books: jpk-v7k 2026-10 v1", lastCommitMessage(t, r))
	data, err := r.ReadFile("jpk/2026/JPK_V7K_2026-10.xml")
	require.NoError(t, err)
	xml := string(data)
	assert.Contains(t, xml, `xmlns="http://crd.gov.pl/wzor/2025/12/19/14089/"`)
	assert.Contains(t, xml, `kodSystemowy="JPK_V7K (3)"`)
	assert.Contains(t, xml, "<NrKSeF>"+v7kKSeF+"</NrKSeF>")
	assert.NotContains(t, xml, "<Deklaracja>")
	rec := readV7KRecord(t, r, "2026-10", 1)
	assert.Equal(t, books.StructureV7K, rec.Structure)
	assert.Equal(t, []string{books.PartLedger}, rec.Parts)
	assert.Empty(t, rec.DeclarationDigest)
	assert.Nil(t, rec.Quarter, "no declaration in month 1")
	assert.NoError(t, r.RequireClean(ctx))

	out, err = runJPKV7K(t, r, "2026-10")
	require.NoError(t, err)
	assert.Equal(t, "jpk/2026/JPK_V7K_2026-10.xml (written on 2026-11-20) is up to date; file it in Klient JPK WEB\n", out)

	s, closed, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-10", s))
	assert.Contains(t, closed.String(), "jpk/2026/JPK_V7K_2026-10.xml (v1) recorded as filed\n")
	assert.Equal(t, "filed close", readV7KRecord(t, r, "2026-10", 1).Status+" "+readV7KRecord(t, r, "2026-10", 1).FiledBy)
	snapshot, err := r.ReadFile("periods/2026-10.json")
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, json.Unmarshal(snapshot, &doc))
	vat := doc["vat"].(map[string]any)
	assert.Equal(t, "quarterly", vat["filing"])
	assert.Contains(t, vat, "carry")
	for _, field := range []string{"p_11", "p_38", "p_51", "vat_due"} {
		assert.NotContains(t, vat, field, "the closed month 1 has no declaration")
	}

	verified, err := runVerify(t, r)
	require.NoError(t, err, verified)
}

// period show of a ledger-only month names the quarter, not a VAT to pay
func TestBooksJPKV7K_PeriodShow(t *testing.T) {
	r := v7kBooks(t, true)
	s, out, _ := testStreams("")
	require.NoError(t, (&booksPeriodShowOptions{}).run(r, "2026-10", s))
	assert.Contains(t, out.String(), "JPK_V7K 2026-10, the ledger only (due 2026-11-25)")
	assert.Contains(t, out.String(), "no declaration and no VAT to pay this month: the quarter 2026-Q4 is declared with 2026-12")
	assert.NotContains(t, out.String(), "VAT due")
}

// a JPK_V7M written for October before the settings filed it quarterly, and
// never filed, is replaced only when asked; the JPK_V7K takes v1
func TestBooksJPKV7K_ReplacesAnUnfiledJPKV7M(t *testing.T) {
	r := v7kBooks(t, false)
	_, err := runJPKV7M(t, r, "2026-10")
	require.NoError(t, err)
	fileQuarterlyFrom(t, r, "2026-10")

	_, err = runJPKV7K(t, r, "2026-10")
	assert.EqualError(t, err, "jpk/2026/JPK_V7M_2026-10.xml, written on 2026-11-20 as JPK_V7M, is not the form 2026-10 is filed in now (vat_filing): if you did not file it, run again with --replace, which removes it; if you filed it, the month was filed as JPK_V7M")
	s, _, _ := testStreams("")
	err = closeBooksPeriod(context.Background(), r, "2026-10", s)
	assert.ErrorContains(t, err, "jpk/2026/JPK_V7M_2026-10.xml was written as JPK_V7M, but 2026-10 is filed as JPK_V7K now (vat_filing): write its JPK_V7K with aga books jpk-v7k 2026-10 --replace before closing")

	_, err = runJPKV7K(t, r, "2026-10", "--replace")
	require.NoError(t, err)
	assert.False(t, r.Exists("jpk/2026/JPK_V7M_2026-10.xml"), "the candidate is gone")
	assert.False(t, r.Exists("jpk/2026/JPK_V7M_2026-10.json"))
	assert.Equal(t, 1, readV7KRecord(t, r, "2026-10", 1).Version, "the JPK_V7K takes v1: the JPK_V7M was never filed")
	assert.NoError(t, r.RequireClean(context.Background()))
}

// a month filed as JPK_V7M is the past periods' question: aga writes no
// JPK_V7K over it
func TestBooksJPKV7K_RefusesAFiledJPKV7M(t *testing.T) {
	r := v7kBooks(t, false)
	_, err := runJPKV7M(t, r, "2026-10")
	require.NoError(t, err)
	_, err = runJPKV7M(t, r, "2026-10", "--filed")
	require.NoError(t, err)
	fileQuarterlyFrom(t, r, "2026-10")

	_, err = runJPKV7K(t, r, "2026-10", "--replace")
	require.Error(t, err)
	assert.True(t, strings.HasPrefix(err.Error(), "2026-10 was filed as JPK_V7M (jpk/2026/JPK_V7M_2026-10.xml): aga writes no JPK_V7K over it; whether months filed monthly are filed again as JPK_V7K"), err.Error())
	assert.True(t, r.Exists("jpk/2026/JPK_V7M_2026-10.xml"), "the filed file stays")
}

// a jpk-v7k commit is undone as a jpk-v7m one is
func TestBooksJPKV7K_Revert(t *testing.T) {
	r := v7kBooks(t, true)
	_, err := runJPKV7K(t, r, "2026-10")
	require.NoError(t, err)
	written := headHash(t, r)
	_, err = runRevert(t, r, written[:7], "y\n")
	require.NoError(t, err)
	assert.False(t, r.Exists("jpk/2026/JPK_V7K_2026-10.xml"))
}

// December, month 3 of Q4: December's ledger and the VAT-7K of the quarter,
// whose P_11 is October's and December's rows rounded once
func TestBooksJPKV7K_QuarterMonth(t *testing.T) {
	needXmllint(t)
	r := v7kBooks(t, true)
	booksToday = func() books.Date { return books.NewDate(2027, 1, 10) }
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/12/001", "2026-12-31", "1000.00")), "--yes", "--ksef-number", "5555555555-20261231-0A1B2C3D4E5F-02")
	require.NoError(t, err)
	s, _, _ := testStreams("")
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(context.Background(), r, s))

	out, err := runJPKV7K(t, r, "2026-12", "--validate")
	require.NoError(t, err)
	assert.Contains(t, out, "  jpk/2026/JPK_V7K_2026-12.xml: 1 sales rows, 0 purchase rows, the VAT-7K of 2026-Q4: VAT to pay 0 PLN\n")
	assert.Contains(t, out, "  valid against the JPK_V7K(3) schema\n")
	assert.Contains(t, out, "  file it in Klient JPK WEB by 2027-01-25\n")
	data, err := r.ReadFile("jpk/2026/JPK_V7K_2026-12.xml")
	require.NoError(t, err)
	xml := string(data)
	assert.Contains(t, xml, `<KodFormularzaDekl kodSystemowy="VAT-7K (17)"`)
	assert.Contains(t, xml, "<Kwartal>4</Kwartal>")
	assert.Contains(t, xml, "<Miesiac>12</Miesiac>")

	state, err := loadBooks(r)
	require.NoError(t, err)
	oct, _ := state.ledger.VAT(books.NewMonth(2026, time.October))
	dec, _ := state.ledger.VAT(books.NewMonth(2026, time.December))
	require.Len(t, oct.Rows, 1)
	require.Len(t, dec.Rows, 1)
	quarter := books.NewWholePLN(oct.Rows[0].K11.Add(dec.Rows[0].K11.Decimal))
	assert.Contains(t, xml, "<P_11>"+quarter.StringFixed(0)+"</P_11>", "the quarter's sales")
	assert.Equal(t, 1, strings.Count(xml, "<SprzedazWiersz>"), "the ledger is December's")

	rec := readV7KRecord(t, r, "2026-12", 1)
	assert.Equal(t, []string{books.PartDeclaration, books.PartLedger}, rec.Parts)
	require.NotNil(t, rec.Quarter)
	assert.Equal(t, "2026-10-01 2026-12-31", rec.Quarter.From.String()+" "+rec.Quarter.To.String())

	ps, shown, _ := testStreams("")
	require.NoError(t, (&booksPeriodShowOptions{}).run(r, "2026-12", ps))
	assert.Contains(t, shown.String(), "JPK_V7K 2026-12 with the VAT-7K of 2026-Q4 (due 2027-01-25)")
	assert.Contains(t, shown.String(), "the declaration's figures are the quarter's, 2026-10-01 to 2026-12-31")
}

// a problem touching the VAT figures in an earlier month of the quarter, an
// October sale without its rate, stops the quarter's VAT-7K
func TestBooksJPKV7K_QuarterBlockedByItsMonth(t *testing.T) {
	r := v7kBooks(t, true)
	booksToday = func() books.Date { return books.NewDate(2027, 1, 10) }
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/12/001", "2026-12-31", "1000.00")), "--yes", "--ksef-number", "5555555555-20261231-0A1B2C3D4E5F-02")
	require.NoError(t, err)
	s, _, _ := testStreams("")
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(context.Background(), r, s))
	_, err = runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/10/002", "2026-10-15", "1000.00")), "--yes", "--ksef-number", "5555555555-20261015-0A1B2C3D4E5F-03")
	require.NoError(t, err)

	_, err = runJPKV7K(t, r, "2026-12")
	assert.EqualError(t, err, "the JPK_V7K of 2026-12 cannot be written yet:\n  EUR rate for 2026-10-15: not fetched yet (run: aga books fx-fetch)")
}

// --figures sums a past quarter's three closed months, filed monthly, into
// the VAT-7K they make, for refiling it elsewhere; it records nothing
func TestBooksJPKV7K_Figures(t *testing.T) {
	r := closedYear(t, "2026-03", jpkFlags...)
	before := headHash(t, r)

	out, err := runJPKV7K(t, r, "2026-03", "--figures")
	require.NoError(t, err)
	state, err := loadBooks(r)
	require.NoError(t, err)
	var sales books.Money
	for _, e := range state.latest {
		if e.Period.QuarterLabel() == "2026-Q1" {
			for _, row := range e.VAT.Rows {
				sales = books.NewMoney(sales.Add(row.K11.Decimal))
			}
		}
	}
	p11 := books.NewWholePLN(sales.Decimal).StringFixed(0)
	assert.Contains(t, out, "VAT-7K of 2026-Q1 from the closed months 2026-01 to 2026-03, recomputed from their rows; aga records nothing\n")
	assert.Contains(t, out, "  P_11 "+p11+"  P_12 "+p11+"  P_37 "+p11+"  P_38 0\n")
	assert.Contains(t, out, "  P_51 0  P_53 0  P_62 0: no refund asked for (P_54), which is yours to decide when filing\n")
	assert.Contains(t, out, "whether as a first filing or as a korekta is a question for your accountant")
	assert.Equal(t, before, headHash(t, r), "nothing recorded")

	_, err = runJPKV7K(t, r, "2026-02", "--figures")
	assert.EqualError(t, err, "--figures takes a quarter's third month: 2026-02 is in 2026-Q1, whose third month is 2026-03")
	_, err = runJPKV7K(t, r, "2026-06", "--figures")
	assert.EqualError(t, err, "2026-04 is not closed: --figures sums the quarter's closed months")
	_, err = runJPKV7K(t, r, "2026-03", "--figures", "--validate")
	assert.EqualError(t, err, "--figures goes with no other flag of the command: it records nothing and writes no file")
}

// a purchase found in a closed month 1 of a quarter: the korekta of its
// ledger only, recorded as filed by the amend
func TestBooksJPKV7K_LedgerKorekta(t *testing.T) {
	needXmllint(t)
	r := newTestBooksWith(t, append([]string{"--from", "2026-01", "--vat-method", "accrual"}, jpkFlags...)...)
	booksToday = func() books.Date { return books.NewDate(2026, 11, 20) }
	ctx := context.Background()
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/10/001", "2026-10-31", "5000.00")), "--yes", "--ksef-number", v7kKSeF)
	require.NoError(t, err)
	s, out, _ := testStreams("")
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(ctx, r, s))
	v7mSettings(t, r, true)
	fileQuarterlyFrom(t, r, "2026-10")
	_, err = runJPKV7K(t, r, "2026-10")
	require.NoError(t, err)
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-10", s))

	writeDomestic(t, r, domesticJSONDoc, "inputs/purchases/2026/sklep-pl--FV-1-10-2026")
	korekta, err := runJPKV7K(t, r, "2026-10", "--validate")
	require.NoError(t, err)
	assert.Contains(t, korekta, "  jpk/2026/JPK_V7K_2026-10.v2.xml: 1 sales rows, 1 purchase rows, the ledger only: the quarter 2026-Q4 is declared with 2026-12\n")
	assert.Contains(t, korekta, "  a korekta (CelZlozenia 2) of the ledger only, against v1\n")
	assert.Contains(t, korekta, `aga books period amend 2026-10 --reason "JPK_V7K korekta filed", or aga books jpk-v7k 2026-10 --filed`)
	data, err := r.ReadFile("jpk/2026/JPK_V7K_2026-10.v2.xml")
	require.NoError(t, err)
	assert.Contains(t, string(data), `<CelZlozenia poz="P_7">2</CelZlozenia>`)
	assert.NotContains(t, string(data), "<Deklaracja>")
	assert.Equal(t, []string{books.PartLedger}, readV7KRecord(t, r, "2026-10", 2).Parts)

	out.Reset()
	require.NoError(t, (&booksPeriodAmendOptions{reason: "JPK_V7K korekta filed"}).run(ctx, r, "2026-10", s))
	assert.Contains(t, out.String(), "jpk/2026/JPK_V7K_2026-10.v2.xml (v2) recorded as filed\n")
	assert.NoError(t, r.RequireClean(ctx))
}

// --compare puts another program's JPK_V7K next to aga's; a JPK_V7M of a
// quarterly month is another form
func TestBooksJPKV7K_Compare(t *testing.T) {
	needXmllint(t)
	r := v7kBooks(t, true)
	other := filepath.Join(t.TempDir(), "other.xml")
	_, err := runJPKV7K(t, r, "2026-10", "--check", "-o", other)
	require.NoError(t, err)

	out, err := runJPKV7K(t, r, "2026-10", "--compare", other)
	require.NoError(t, err)
	assert.Equal(t, "JPK_V7K 2026-10: no declaration; ledger: 0 rows differ\n", out)
	assert.False(t, r.Exists("jpk/2026/JPK_V7K_2026-10.xml"), "nothing recorded")

	monthly := filepath.Join("..", "internal", "jpkv7m", "testdata", "v7m-2026-10-sales.xml")
	_, err = runJPKV7K(t, r, "2026-10", "--compare", monthly)
	assert.EqualError(t, err, monthly+" is a JPK_V7M(3), but 2026-10 is filed as JPK_V7K: aga compares a month's file only with another program's file of the same form")
	_, err = runJPKV7K(t, r, "2026-10", "--compare", other, "--validate")
	assert.EqualError(t, err, "--compare goes with no other flag of the command: it records nothing and writes no file")
}
