package cmd

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/ksef"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// vat9MBooksRepo are books from 2026-01, exempt from their first day, with
// the jpk block, a US subscription and an Irish one in September and their
// rates; seen on 2026-10-06
func vat9MBooksRepo(t *testing.T, initArgs ...string) *repo.Repo {
	t.Helper()
	args := append([]string{"--from", "2026-01", "--vat-method", "accrual", "--vat-status", "exempt", "--no-excluded-services"}, initArgs...)
	r := newTestBooksWith(t, args...)
	for _, p := range []string{
		purchaseJSON("INV-1", "Acme Software Inc.", "US", "", "199.00", ""),
		purchaseJSON("IE-1", "Cloud Ireland Ltd", "IE", "IE1234567T", "20.00", ""),
	} {
		_, err := runImportPurchase(t, r, "", writeInvoice(t, p), "--yes")
		require.NoError(t, err)
	}
	s, _, _ := testStreams("")
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(context.Background(), r, s))
	return r
}

func runVAT9M(t *testing.T, r *repo.Repo, month string, args ...string) (string, error) {
	t.Helper()
	o := &booksVAT9MOptions{}
	parseOpts(t, o, args...)
	s, out, _ := testStreams("")
	err := o.run(context.Background(), r, month, s)
	return out.String(), err
}

func readVAT9MRecord(t *testing.T, r *repo.Repo, m string, version int) books.VAT9MRecord {
	t.Helper()
	month, err := books.ParseMonth(m)
	require.NoError(t, err)
	_, record := books.VAT9MPaths(month, version)
	data, err := r.ReadFile(record)
	require.NoError(t, err)
	rec, err := books.Decode[books.VAT9MRecord](data)
	require.NoError(t, err)
	return rec
}

// writeVAT9MRecord writes a VAT-9M file with data and its record, by hand
func writeVAT9MRecord(t *testing.T, r *repo.Repo, month string, version int, data []byte) {
	t.Helper()
	m, err := books.ParseMonth(month)
	require.NoError(t, err)
	file, record := books.VAT9MPaths(m, version)
	sum := sha256.Sum256(data)
	require.NoError(t, r.WriteFile(file, data))
	rec := books.VAT9MRecord{FilingHeader: books.FilingHeader{Schema: books.SchemaVAT9M, Period: m, Version: version, Status: books.FilingGenerated,
		WrittenOn: books.NewDate(2026, 10, 20), SHA256: hex.EncodeToString(sum[:])}, Purpose: 1, VAT9MFigures: books.VAT9MFiguresOf(nil)}
	require.NoError(t, writeDocument(r, record, rec, nil))
}

// the figures the books give month m now
func vat9MOf(t *testing.T, r *repo.Repo, m string) books.VAT9MMonth {
	t.Helper()
	state, err := loadBooks(r)
	require.NoError(t, err)
	month, err := books.ParseMonth(m)
	require.NoError(t, err)
	v, ok := state.ledger.VAT9M(month)
	require.True(t, ok)
	return v
}

func TestLoadVAT9M(t *testing.T) {
	r := septemberBooks(t)
	writeVAT9MRecord(t, r, "2026-09", 1, []byte("<Deklaracja/>\n"))
	writeVAT9MRecord(t, r, "2026-09", 2, []byte("<Deklaracja/>\n"))
	recs, err := loadVAT9M(r)
	require.NoError(t, err)
	got := recs[books.NewMonth(2026, 9)]
	require.Len(t, got, 2)
	assert.Equal(t, []int{1, 2}, []int{got[0].Version, got[1].Version})

	r = septemberBooks(t)
	m := books.NewMonth(2026, 9)
	_, record := books.VAT9MPaths(m, 1)
	rec := books.VAT9MRecord{FilingHeader: books.FilingHeader{Schema: books.SchemaVAT9M, Period: books.NewMonth(2026, 8), Version: 1, Status: books.FilingGenerated}}
	require.NoError(t, writeDocument(r, record, rec, nil))
	_, err = loadVAT9M(r)
	assert.EqualError(t, err, "jpk/2026/VAT-9M_2026-09.json: contents are for the VAT-9M of 2026-08, version 1")
}

// a VAT-9M file is what was filed: edited after aga wrote it, the books do
// not verify
func TestBooksVerify_ChecksVAT9MFiles(t *testing.T) {
	r := septemberBooks(t)
	ctx := context.Background()
	writeVAT9MRecord(t, r, "2026-09", 1, []byte("<Deklaracja/>\n"))
	require.NoError(t, commitBooks(ctx, r, ioStreams{out: &discard{}}, "vat-9m", ""))
	s, out, _ := testStreams("")
	require.NoError(t, verifyBooks(ctx, r, s))
	assert.Equal(t, "✓ books verify\n", out.String())

	require.NoError(t, r.WriteFile("jpk/2026/VAT-9M_2026-09.xml", []byte("<Deklaracja>edited</Deklaracja>\n")))
	s, out, _ = testStreams("")
	assert.EqualError(t, verifyBooks(ctx, r, s), "books do not verify")
	assert.Contains(t, out.String(), "VAT-9M file jpk/2026/VAT-9M_2026-09.xml: changed since aga wrote it")
}

func TestBooksVAT9M_WriteAndClose(t *testing.T) {
	needXmllint(t)
	r := vat9MBooksRepo(t, jpkFlags...)
	ctx := context.Background()

	_, err := runVAT9M(t, r, "2025-02")
	assert.EqualError(t, err, "VAT-9M(11) covers periods from 2025-03; the VAT-9M of 2025-02 is VAT-9M(10), which aga does not write: file it by hand")
	_, err = runVAT9M(t, r, "2026-10")
	assert.EqualError(t, err, "2026-10 has not ended yet; its VAT-9M is written after it ends")
	_, err = runVAT9M(t, r, "2026-08")
	assert.EqualError(t, err, "2026-08 has no import of services: it has no VAT-9M")

	// a look first records nothing; VAT-9M needs no email
	v := vat9MOf(t, r, "2026-09")
	fields := "P_10 " + v.P10.StringFixed(0) + ", P_11 " + v.P11.StringFixed(0) + ", P_12 " + v.P12.StringFixed(0) + ", P_13 " + v.P13.StringFixed(0) + ", P_18 " + v.P18.StringFixed(0) + " PLN"
	assert.True(t, v.P10.IsPositive() && v.P12.IsPositive(), "both imports")
	check := filepath.Join(t.TempDir(), "check.xml")
	out, err := runVAT9M(t, r, "2026-09", "--check", "-o", check)
	require.NoError(t, err)
	assert.Equal(t, "✓ "+check+": "+fields+", valid against the VAT-9M(11) schema (not recorded)\n", out)
	assert.FileExists(t, check)
	assert.False(t, r.Exists("jpk"), "nothing in the books")

	// the file to upload, kept in the books and committed
	out, err = runVAT9M(t, r, "2026-09", "--validate")
	require.NoError(t, err)
	assert.Contains(t, out, "  jpk/2026/VAT-9M_2026-09.xml: "+fields+"\n")
	assert.Contains(t, out, "  valid against the VAT-9M(11) schema\n")
	assert.Contains(t, out, "  upload it by 2026-10-25 in "+vatUEUploadLine+" and sign it there\n")
	assert.Contains(t, out, "  pay its VAT, "+v.P18.StringFixed(0)+" PLN (P_18), by 2026-10-25 to your tax micro-account (mikrorachunek podatkowy)\n")
	assert.Contains(t, out, "  after filing it: aga books period close 2026-09\n")
	assert.Equal(t, "books: vat-9m 2026-09 v1", lastCommitMessage(t, r))
	data, err := r.ReadFile("jpk/2026/VAT-9M_2026-09.xml")
	require.NoError(t, err)
	xml := string(data)
	assert.Contains(t, xml, `<KodFormularza kodSystemowy="VAT-9M (11)" kodPodatku="VAT" rodzajZobowiazania="Z" wersjaSchemy="1-0E">VAT-9M</KodFormularza>`)
	assert.Contains(t, xml, `<CelZlozenia poz="P_7">1</CelZlozenia>`)
	assert.Contains(t, xml, "<Miesiac>9</Miesiac>")
	assert.Contains(t, xml, "<P_18>"+v.P18.StringFixed(0)+"</P_18>")
	assert.Contains(t, xml, "<KodUrzedu>1471</KodUrzedu>")
	rec := readVAT9MRecord(t, r, "2026-09", 1)
	assert.Equal(t, "generated 1", rec.Status+" "+itoa(rec.Purpose))
	assert.True(t, rec.Matches(v.Figures()))
	assert.Equal(t, ksef.SHA256Hex(data), rec.SHA256)
	assert.NotEmpty(t, rec.HeaderDigest)
	assert.NoError(t, r.RequireClean(ctx))

	out, err = runVAT9M(t, r, "2026-09", "--validate")
	require.NoError(t, err)
	assert.Equal(t, "jpk/2026/VAT-9M_2026-09.xml (written on 2026-10-06) is up to date; upload it in "+vatUEUploadLine+"\n"+
		"  valid against the VAT-9M(11) schema\n", out)

	// the books change before filing: replaced only when asked, and a close
	// refuses the stale file
	_, err = runImportPurchase(t, r, "", writeInvoice(t, purchaseJSON("IE-2", "Cloud Ireland Ltd", "IE", "IE1234567T", "30.00", "")), "--yes")
	require.NoError(t, err)
	_, err = runVAT9M(t, r, "2026-09")
	assert.EqualError(t, err, "jpk/2026/VAT-9M_2026-09.xml, written on 2026-10-06, differs from the books now. If you filed it, record that first: aga books vat-9m 2026-09 --filed, and this command then writes its korekta. If you did not, run again with --replace")
	s, _, _ := testStreams("")
	err = closeBooksPeriod(ctx, r, "2026-09", s)
	assert.ErrorContains(t, err, "jpk/2026/VAT-9M_2026-09.xml, written on 2026-10-06, differs from the books: write it again with aga books vat-9m 2026-09 --replace and file that one, or, if you filed this one, record it with aga books vat-9m 2026-09 --filed and file its korekta")
	_, err = runVAT9M(t, r, "2026-09", "--replace")
	require.NoError(t, err)
	v = vat9MOf(t, r, "2026-09")
	rec = readVAT9MRecord(t, r, "2026-09", 1)
	assert.True(t, rec.Matches(v.Figures()), "the same version, replaced")

	// the close confirms it as filed
	s, closeOut, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))
	assert.Contains(t, closeOut.String(), "jpk/2026/VAT-9M_2026-09.xml (v1) recorded as filed\n")
	rec = readVAT9MRecord(t, r, "2026-09", 1)
	assert.Equal(t, "filed close", rec.Status+" "+rec.FiledBy)
	out, err = runVAT9M(t, r, "2026-09")
	require.NoError(t, err)
	assert.Equal(t, "the VAT-9M of 2026-09 has not changed since v1; nothing to correct\n", out)

	// a late import: the korekta, which the amend records as filed
	_, err = runImportPurchase(t, r, "", writeInvoice(t, purchaseJSON("IE-3", "Cloud Ireland Ltd", "IE", "IE1234567T", "500.00", "")), "--yes")
	require.NoError(t, err)
	filed := v.P18
	v = vat9MOf(t, r, "2026-09")
	out, err = runVAT9M(t, r, "2026-09", "--validate")
	require.NoError(t, err)
	assert.Contains(t, out, "  jpk/2026/VAT-9M_2026-09.v2.xml: a korekta of v1: P_10 ")
	assert.Contains(t, out, ", P_18 filed "+filed.StringFixed(0)+" PLN\n")
	assert.Contains(t, out, "  upload it in "+vatUEUploadLine+" and sign it there\n", "a korekta has no deadline")
	assert.Contains(t, out, "  pay the "+v.P18.Sub(filed.Decimal).StringFixed(0)+" PLN it adds to the VAT filed to your tax micro-account (mikrorachunek podatkowy), with interest for late payment (odsetki za zwłokę) from 2026-10-26\n")
	assert.Contains(t, out, `  after filing it: aga books period amend 2026-09 --reason "VAT-9M filed", or aga books vat-9m 2026-09 --filed when the books have nothing else to amend`)
	data, err = r.ReadFile("jpk/2026/VAT-9M_2026-09.v2.xml")
	require.NoError(t, err)
	assert.Contains(t, string(data), `<CelZlozenia poz="P_7">2</CelZlozenia>`)
	assert.Equal(t, 2, readVAT9MRecord(t, r, "2026-09", 2).Purpose)
	s, amendOut, _ := testStreams("")
	require.NoError(t, (&booksPeriodAmendOptions{reason: "VAT-9M filed"}).run(ctx, r, "2026-09", s))
	assert.Contains(t, amendOut.String(), "jpk/2026/VAT-9M_2026-09.v2.xml (v2) recorded as filed\n")
	assert.Equal(t, "filed amend", readVAT9MRecord(t, r, "2026-09", 2).Status+" "+readVAT9MRecord(t, r, "2026-09", 2).FiledBy)
	assert.NoError(t, r.RequireClean(ctx))
}

// a month closed with no file aga wrote was filed by hand: the close
// confirms nothing; --filed records a file filed while an earlier month is
// open
func TestBooksVAT9M_ClosedWithoutAFileAndFiled(t *testing.T) {
	r := vat9MBooksRepo(t, jpkFlags...)
	ctx := context.Background()
	s, out, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))
	assert.NotContains(t, out.String(), "VAT-9M")

	r = vat9MBooksRepo(t, jpkFlags...)
	_, err := runVAT9M(t, r, "2026-09")
	require.NoError(t, err)
	out2, err := runVAT9M(t, r, "2026-09", "--filed")
	require.NoError(t, err)
	assert.Equal(t, "✓ jpk/2026/VAT-9M_2026-09.xml (v1) recorded as filed\n", out2[strings.LastIndex(out2, "✓"):])
	assert.Equal(t, "books: vat-9m 2026-09 v1 filed", lastCommitMessage(t, r))
	_, err = runVAT9M(t, r, "2026-09", "--filed")
	assert.EqualError(t, err, "2026-09 has no VAT-9M file waiting to be filed; write one with aga books vat-9m 2026-09")
	s, out, _ = testStreams("")
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))
	assert.NotContains(t, out.String(), "recorded as filed", "filed already")
}

func TestBooksVAT9M_Refusals(t *testing.T) {
	// no jpk block: the fields it needs
	r := vat9MBooksRepo(t)
	_, err := runVAT9M(t, r, "2026-09")
	assert.EqualError(t, err, "the jpk block of settings.json: first_name is missing; surname is missing; birth_date is missing; tax_office_code is missing")

	// books with Polish VAT declare imports in JPK_V7M
	r = v7mBooks(t)
	_, err = runImportPurchase(t, r, "", writeInvoice(t, purchaseJSON("INV-1", "Acme Software Inc.", "US", "", "199.00", "")), "--yes")
	require.NoError(t, err)
	_, err = runVAT9M(t, r, "2026-09")
	assert.EqualError(t, err, "2026-09 is not exempt from VAT (art. 113) all month: it has no VAT-9M, and its imports of services are in its JPK_V7M")

	// an import without its rate yet
	r = vat9MBooksRepo(t, jpkFlags...)
	_, err = runImportPurchase(t, r, "", writeInvoice(t, strings.Replace(purchaseJSON("INV-9", "Acme Software Inc.", "US", "", "50.00", ""), `"currency": "USD"`, `"currency": "GBP"`, 1)), "--yes")
	require.NoError(t, err)
	_, err = runVAT9M(t, r, "2026-09")
	assert.ErrorContains(t, err, "the VAT-9M of 2026-09 cannot be written yet:\n  purchase acme-software-inc--INV-9 has no PLN amount yet: its NBP rate is missing")
}

// a month whose imports went: a candidate is removed only when asked
func TestBooksVAT9M_NothingToFile(t *testing.T) {
	r := vat9MBooksRepo(t, jpkFlags...)
	writeVAT9MRecord(t, r, "2026-08", 1, []byte("<Deklaracja/>\n"))
	require.NoError(t, commitBooks(context.Background(), r, ioStreams{out: &discard{}}, "a stale candidate", ""))
	_, err := runVAT9M(t, r, "2026-08")
	assert.EqualError(t, err, "jpk/2026/VAT-9M_2026-08.xml, written on 2026-10-20, is not needed any more: 2026-08 has nothing to file now. If you filed it, record that first: aga books vat-9m 2026-08 --filed, and this command then writes its korekta. If you did not, remove it with --replace")
	out, err := runVAT9M(t, r, "2026-08", "--replace")
	require.NoError(t, err)
	assert.Equal(t, "✓ removed jpk/2026/VAT-9M_2026-08.xml, which was not filed: 2026-08 has nothing to file now\n", out[strings.LastIndex(out, "✓"):])
	assert.False(t, r.Exists("jpk/2026/VAT-9M_2026-08.xml"))
	assert.Equal(t, "books: vat-9m 2026-08 v1 removed", lastCommitMessage(t, r))
	assert.NoError(t, r.RequireClean(context.Background()))

	// filed, then its import went: the korekta to zero
	needXmllint(t)
	r = vat9MBooksRepo(t, jpkFlags...)
	_, err = runVAT9M(t, r, "2026-09")
	require.NoError(t, err)
	_, err = runVAT9M(t, r, "2026-09", "--filed")
	require.NoError(t, err)
	for _, id := range []string{"acme-software-inc--INV-1", "cloud-ireland-ltd--IE-1"} {
		require.NoError(t, r.RemoveFile("inputs/purchases/2026/"+id+".json"))
		require.NoError(t, r.RemoveFile("inputs/purchases/2026/"+id+".meta.json"))
	}
	s, _, _ := testStreams("")
	require.NoError(t, (&booksReplayOptions{reason: "imports removed"}).run(context.Background(), r, s))
	out, err = runVAT9M(t, r, "2026-09", "--validate")
	require.NoError(t, err)
	assert.Contains(t, out, "  jpk/2026/VAT-9M_2026-09.v2.xml: a korekta of v1: P_10 0, P_11 0, P_12 0, P_13 0, P_18 0 PLN")
	assert.Regexp(t, regexp.MustCompile(`it lowers the VAT filed by \d+ PLN`), out)
	data, err := r.ReadFile("jpk/2026/VAT-9M_2026-09.v2.xml")
	require.NoError(t, err)
	assert.Contains(t, string(data), "<P_18>0</P_18>")
}
