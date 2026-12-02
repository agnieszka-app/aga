package cmd

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/ksef"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeVATUERecord writes a VAT-UE file with data and its record, by hand
func writeVATUERecord(t *testing.T, r *repo.Repo, month string, version int, form, recordForm string, data []byte) {
	t.Helper()
	m, err := books.ParseMonth(month)
	require.NoError(t, err)
	file, record := books.VATUEPaths(m, version, form)
	sum := sha256.Sum256(data)
	require.NoError(t, r.WriteFile(file, data))
	rec := books.VATUERecord{FilingHeader: books.FilingHeader{Schema: books.SchemaVATUE, Period: m, Version: version, Status: books.FilingGenerated,
		WrittenOn: books.NewDate(2026, 10, 20), SHA256: hex.EncodeToString(sum[:])}, Form: recordForm, Structure: "VAT-UE(5)", Rows: []books.VATUERow{}}
	require.NoError(t, writeDocument(r, record, rec, nil))
}

func TestLoadVATUE(t *testing.T) {
	r := septemberBooks(t)
	writeVATUERecord(t, r, "2026-09", 1, books.FormVATUE, books.FormVATUE, []byte("<Deklaracja/>\n"))
	writeVATUERecord(t, r, "2026-09", 2, books.FormVATUEK, books.FormVATUEK, []byte("<Deklaracja/>\n"))
	recs, err := loadVATUE(r)
	require.NoError(t, err)
	got := recs[books.NewMonth(2026, 9)]
	require.Len(t, got, 2)
	assert.Equal(t, "VAT-UE VAT-UEK", got[0].Form+" "+got[1].Form)

	r = septemberBooks(t)
	writeVATUERecord(t, r, "2026-09", 1, books.FormVATUEK, books.FormVATUE, []byte("<Deklaracja/>\n"))
	_, err = loadVATUE(r)
	assert.EqualError(t, err, "jpk/2026/VAT-UEK_2026-09.json: contents are for the VAT-UE of 2026-09, version 1")

	r = septemberBooks(t)
	writeVATUERecord(t, r, "2026-09", 1, books.FormVATUE, books.FormVATUE, []byte("<Deklaracja/>\n"))
	writeVATUERecord(t, r, "2026-09", 1, books.FormVATUEK, books.FormVATUEK, []byte("<Deklaracja/>\n"))
	_, err = loadVATUE(r)
	assert.ErrorContains(t, err, "2026-09 has two files of version 1")
}

// a VAT-UE file is what was filed: edited after aga wrote it, the books do
// not verify
func TestBooksVerify_ChecksVATUEFiles(t *testing.T) {
	r := septemberBooks(t)
	ctx := context.Background()
	writeVATUERecord(t, r, "2026-09", 1, books.FormVATUE, books.FormVATUE, []byte("<Deklaracja/>\n"))
	require.NoError(t, commitBooks(ctx, r, ioStreams{out: &discard{}}, "vat-ue", ""))
	s, out, _ := testStreams("")
	require.NoError(t, verifyBooks(ctx, r, s))
	assert.Equal(t, "✓ books verify\n", out.String())

	require.NoError(t, r.WriteFile("jpk/2026/VAT-UE_2026-09.xml", []byte("<Deklaracja>edited</Deklaracja>\n")))
	s, out, _ = testStreams("")
	assert.EqualError(t, verifyBooks(ctx, r, s), "books do not verify")
	assert.Contains(t, out.String(), "VAT-UE file jpk/2026/VAT-UE_2026-09.xml: changed since aga wrote it")
}

func runVATUE(t *testing.T, r *repo.Repo, month string, args ...string) (string, error) {
	t.Helper()
	o := &booksVATUEOptions{}
	parseOpts(t, o, args...)
	s, out, _ := testStreams("")
	err := o.run(context.Background(), r, month, s)
	return out.String(), err
}

func readVATUERecord(t *testing.T, r *repo.Repo, m string, version int, form string) books.VATUERecord {
	t.Helper()
	month, err := books.ParseMonth(m)
	require.NoError(t, err)
	_, record := books.VATUEPaths(month, version, form)
	data, err := r.ReadFile(record)
	require.NoError(t, err)
	rec, err := books.Decode[books.VATUERecord](data)
	require.NoError(t, err)
	return rec
}

// invoiceFor is invoiceJSON to a buyer in country with vatID
func invoiceFor(number, to, net, country, vatID string) string {
	return strings.Replace(invoiceJSON(number, to, net), `"country": "LT", "vat_id": "LT123456789"`, `"country": "`+country+`", "vat_id": "`+vatID+`"`, 1)
}

const vatUEUploadLine = "the e-Deklaracje XML tool (https://klient-eformularz.mf.gov.pl/declaration-client/upload)"

func TestBooksVATUE_WriteAndFile(t *testing.T) {
	needXmllint(t)
	r := v7mBooks(t)
	ctx := context.Background()

	_, err := runVATUE(t, r, "2020-12")
	assert.EqualError(t, err, "VAT-UE(5) covers periods from 2021-01; aga does not write the VAT-UE of 2020-12")
	_, err = runVATUE(t, r, "2026-10")
	assert.EqualError(t, err, "2026-10 has not ended yet; its VAT-UE is written after it ends")

	// a look first records nothing; VAT-UE needs no email
	check := filepath.Join(t.TempDir(), "check.xml")
	out, err := runVATUE(t, r, "2026-09", "--check", "-o", check)
	require.NoError(t, err)
	assert.Regexp(t, `^✓ `+regexp.QuoteMeta(check)+`: 1 buyers, \d+ PLN, valid against the VAT-UE\(5\) schema \(not recorded\)\n$`, out)
	assert.FileExists(t, check)
	assert.False(t, r.Exists("jpk"), "nothing in the books")

	// the file to upload, kept in the books and committed
	out, err = runVATUE(t, r, "2026-09", "--validate")
	require.NoError(t, err)
	assert.Contains(t, out, "  jpk/2026/VAT-UE_2026-09.xml: 1 buyers, ")
	assert.Contains(t, out, "  valid against the VAT-UE(5) schema\n")
	assert.Contains(t, out, "  upload it by 2026-10-25 in "+vatUEUploadLine+" and sign it there\n")
	assert.Contains(t, out, "  after filing it: aga books period close 2026-09\n")
	assert.Equal(t, "books: vat-ue 2026-09 v1", lastCommitMessage(t, r))
	data, err := r.ReadFile("jpk/2026/VAT-UE_2026-09.xml")
	require.NoError(t, err)
	xml := string(data)
	assert.Contains(t, xml, `<KodFormularza kodSystemowy="VAT-UE (5)" wersjaSchemy="2-0E">VAT-UE</KodFormularza>`)
	assert.Contains(t, xml, "<P_Ua>LT</P_Ua>")
	assert.Contains(t, xml, "<P_Ub>123456789</P_Ub>")
	assert.Contains(t, xml, "<KodUrzedu>1471</KodUrzedu>")
	rec := readVATUERecord(t, r, "2026-09", 1, books.FormVATUE)
	assert.Equal(t, "generated VAT-UE VAT-UE(5) 1 1", rec.Status+" "+rec.Form+" "+rec.Structure+" "+itoa(len(rec.Rows))+" "+itoa(rec.Entries))
	assert.Equal(t, ksef.SHA256Hex(data), rec.SHA256)
	assert.NotEmpty(t, rec.HeaderDigest)
	assert.Empty(t, rec.Baseline)
	assert.NoError(t, r.RequireClean(ctx))

	out, err = runVATUE(t, r, "2026-09", "--validate")
	require.NoError(t, err)
	assert.Equal(t, "jpk/2026/VAT-UE_2026-09.xml (written on 2026-10-06) is up to date; upload it in "+vatUEUploadLine+"\n"+
		"  valid against the VAT-UE(5) schema\n", out)

	// the books change before filing: replaced only when asked
	_, err = runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/002", "2026-09-30", "1000.00")), "--yes", "--ksef-number", "5555555555-20261006-0A1B2C3D4E5F-02")
	require.NoError(t, err)
	_, err = runVATUE(t, r, "2026-09")
	assert.EqualError(t, err, "jpk/2026/VAT-UE_2026-09.xml, written on 2026-10-06, differs from the books now. If you filed it, record that first: aga books vat-ue 2026-09 --filed, and this command then writes its VAT-UEK. If you did not, run again with --replace")
	before := rec.Rows[0].Amount
	_, err = runVATUE(t, r, "2026-09", "--replace")
	require.NoError(t, err)
	rec = readVATUERecord(t, r, "2026-09", 1, books.FormVATUE)
	assert.True(t, rec.Rows[0].Amount.GreaterThan(before.Decimal), "the same version, replaced")

	// filed: recorded, and never rewritten
	out, err = runVATUE(t, r, "2026-09", "--filed")
	require.NoError(t, err)
	assert.Equal(t, "✓ jpk/2026/VAT-UE_2026-09.xml (v1) recorded as filed\n", out[strings.LastIndex(out, "✓"):])
	assert.Equal(t, "books: vat-ue 2026-09 v1 filed", lastCommitMessage(t, r))
	rec = readVATUERecord(t, r, "2026-09", 1, books.FormVATUE)
	assert.Equal(t, "filed mark 2026-10-06", rec.Status+" "+rec.FiledBy+" "+rec.FiledOn.String())
	_, err = runVATUE(t, r, "2026-09", "--filed")
	assert.EqualError(t, err, "2026-09 has no VAT-UE file waiting to be filed; write one with aga books vat-ue 2026-09")
	out, err = runVATUE(t, r, "2026-09")
	require.NoError(t, err)
	assert.Equal(t, "the VAT-UE of 2026-09 has not changed since v1; nothing to correct\n", out)

	// a new buyer after filing: the VAT-UEK with that buyer alone
	_, err = runImport(t, r, "", writeInvoice(t, invoiceFor("FV/2026/09/003", "2026-09-30", "700.00", "DE", "DE123456789")), "--yes", "--ksef-number", "5555555555-20261006-0A1B2C3D4E5F-03")
	require.NoError(t, err)
	out, err = runVATUE(t, r, "2026-09", "--validate")
	require.NoError(t, err)
	assert.Contains(t, out, "  jpk/2026/VAT-UEK_2026-09.v2.xml: a VAT-UEK of 1 buyers, against v1\n")
	assert.Contains(t, out, "  upload it in "+vatUEUploadLine+" and sign it there\n", "a correction has no deadline")
	assert.Contains(t, out, "  valid against the VAT-UEK(5) schema\n")
	data, err = r.ReadFile("jpk/2026/VAT-UEK_2026-09.v2.xml")
	require.NoError(t, err)
	assert.Contains(t, string(data), "<P_UJa>DE</P_UJa>")
	assert.NotContains(t, string(data), "<P_UBa>", "the Lithuanian buyer is unchanged")
	rec = readVATUERecord(t, r, "2026-09", 2, books.FormVATUEK)
	assert.Equal(t, "VAT-UEK v1 2 1", rec.Form+" "+rec.Baseline+" "+itoa(len(rec.Rows))+" "+itoa(rec.Entries), "the record keeps the month's rows after it")
	assert.NoError(t, r.RequireClean(ctx))
}

// the file to upload is the one aga wrote, with the taxpayer it names
func TestBooksVATUE_CandidateChecks(t *testing.T) {
	r := v7mBooks(t)
	_, err := runVATUE(t, r, "2026-09")
	require.NoError(t, err)
	require.NoError(t, r.WriteFile("jpk/2026/VAT-UE_2026-09.xml", []byte("<Deklaracja>edited</Deklaracja>\n")))
	_, err = runVATUE(t, r, "2026-09")
	assert.EqualError(t, err, "jpk/2026/VAT-UE_2026-09.xml changed since aga wrote it; restore the file aga wrote, which the books' git history keeps")
	_, err = runVATUE(t, r, "2026-09", "--filed")
	assert.EqualError(t, err, "jpk/2026/VAT-UE_2026-09.xml changed since aga wrote it; aga records as filed only the file it wrote")

	// a corrected name makes an unfiled candidate another file
	r = v7mBooks(t)
	_, err = runVATUE(t, r, "2026-09")
	require.NoError(t, err)
	setJPKField(t, r, "first_name", "Janusz")
	_, err = runVATUE(t, r, "2026-09")
	assert.ErrorContains(t, err, "differs from the books now")
}

func setJPKField(t *testing.T, r *repo.Repo, field, value string) {
	t.Helper()
	data, err := r.ReadFile(books.SettingsFile)
	require.NoError(t, err)
	var settings map[string]any
	require.NoError(t, json.Unmarshal(data, &settings))
	settings["jpk"].(map[string]any)[field] = value
	out, err := json.MarshalIndent(settings, "", "  ")
	require.NoError(t, err)
	require.NoError(t, r.WriteFile(books.SettingsFile, append(out, '\n')))
	s, _, _ := testStreams("")
	require.NoError(t, (&booksReplayOptions{reason: "jpk " + field}).run(context.Background(), r, s))
}

// a month without services to EU buyers has no VAT-UE; a candidate left
// there is removed only when asked
func TestBooksVATUE_NothingToFile(t *testing.T) {
	r := v7mBooks(t)
	out, err := runVATUE(t, r, "2026-08")
	require.NoError(t, err)
	assert.Equal(t, "no VAT-UE for 2026-08: no services to buyers in other EU member states\n", out)
	assert.False(t, r.Exists("jpk"))

	writeVATUERecord(t, r, "2026-08", 1, books.FormVATUE, books.FormVATUE, []byte("<Deklaracja/>\n"))
	require.NoError(t, commitBooks(context.Background(), r, ioStreams{out: &discard{}}, "a stale candidate", ""))
	_, err = runVATUE(t, r, "2026-08")
	assert.EqualError(t, err, "jpk/2026/VAT-UE_2026-08.xml, written on 2026-10-20, is not needed any more: 2026-08 has nothing to file now. If you filed it, record that first: aga books vat-ue 2026-08 --filed, and this command then writes its VAT-UEK. If you did not, remove it with --replace")
	out, err = runVATUE(t, r, "2026-08", "--replace")
	require.NoError(t, err)
	assert.Equal(t, "✓ removed jpk/2026/VAT-UE_2026-08.xml, which was not filed: 2026-08 has nothing to file now\n", out[strings.LastIndex(out, "✓"):])
	assert.False(t, r.Exists("jpk/2026/VAT-UE_2026-08.xml"))
	assert.False(t, r.Exists("jpk/2026/VAT-UE_2026-08.json"))
	assert.Equal(t, "books: vat-ue 2026-08 v1 removed", lastCommitMessage(t, r))
	assert.NoError(t, r.RequireClean(context.Background()))
}

func TestBooksVATUE_Refusals(t *testing.T) {
	r := v7mBooks(t)
	setJPKField(t, r, "tax_office_code", "")
	_, err := runVATUE(t, r, "2026-09")
	assert.ErrorContains(t, err, "tax_office_code")

	// a buyer the form cannot carry: Greece written GR
	r = v7mBooks(t)
	_, err = runImport(t, r, "", writeInvoice(t, invoiceFor("FV/2026/09/002", "2026-09-30", "100.00", "GR", "GR123456789")), "--yes", "--ksef-number", "5555555555-20261006-0A1B2C3D4E5F-02")
	require.NoError(t, err)
	_, err = runVATUE(t, r, "2026-09", "--check")
	assert.EqualError(t, err, "the VAT-UE of 2026-09 cannot list buyer GR123456789: a Greek buyer's country is EL, as in its VAT ID")

	// a buyer outside the EU is np I, not in VAT-UE
	r = v7mBooks(t)
	_, err = runImport(t, r, "", writeInvoice(t, invoiceFor("FV/2026/09/002", "2026-09-30", "100.00", "US", "US123456789")), "--yes", "--ksef-number", "5555555555-20261006-0A1B2C3D4E5F-02")
	require.NoError(t, err)
	_, err = runVATUE(t, r, "2026-09", "--check")
	assert.NoError(t, err)

	// --hand-filed is only for a month that needs it
	r = v7mBooks(t)
	_, err = runVATUE(t, r, "2026-09", "--hand-filed", "all")
	assert.EqualError(t, err, "--hand-filed is only for a month filed by hand whose closed figures list a VAT-UE row at 0, which 2026-09 is not")
}

// a month closed before aga wrote its VAT-UE was filed by hand: with a buyer
// at 0 PLN in its closed figures, aga asks what was filed
func TestBooksVATUE_HandFiled(t *testing.T) {
	needXmllint(t)
	r := v7mBooks(t)
	ctx := context.Background()
	_, err := runImport(t, r, "", writeInvoice(t, invoiceFor("FV/2026/09/002", "2026-09-30", "0.10", "DE", "DE123456789")), "--yes", "--ksef-number", "5555555555-20261006-0A1B2C3D4E5F-02")
	require.NoError(t, err)
	s, _, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))

	_, err = runVATUE(t, r, "2026-09")
	assert.EqualError(t, err, "2026-09 was filed by hand, and its closed figures (snapshot v1) list DE123456789 at 0 PLN: aga does not know whether you filed that. Say what you filed with --hand-filed all (the rows, those at 0 included), nonzero (the rows without those at 0) or none (no VAT-UE for 2026-09)")
	out, err := runVATUE(t, r, "2026-09", "--hand-filed", "all")
	require.NoError(t, err)
	assert.Equal(t, "the VAT-UE of 2026-09 has not changed since snapshot v1, all as declared; nothing to correct\n", out)

	// filed without the row at 0: the VAT-UEK adds it
	out, err = runVATUE(t, r, "2026-09", "--hand-filed", "nonzero", "--validate")
	require.NoError(t, err)
	assert.Contains(t, out, "  jpk/2026/VAT-UEK_2026-09.xml: a VAT-UEK of 1 buyers, against snapshot v1, nonzero as declared\n")
	assert.Contains(t, out, "  ⚠️  VAT-UE row DE123456789 is 0 PLN: FV/2026/09/002 total 0.4")
	rec := readVATUERecord(t, r, "2026-09", 1, books.FormVATUEK)
	assert.Equal(t, "nonzero snapshot v1, nonzero as declared", rec.HandFiled+" "+rec.Baseline)

	// a rerun keeps the declaration, and warns again; another one needs
	// --replace
	out, err = runVATUE(t, r, "2026-09")
	require.NoError(t, err)
	assert.Contains(t, out, "is up to date")
	assert.Contains(t, out, "  ⚠️  VAT-UE row DE123456789 is 0 PLN", "the warning on every run")
	out, err = runVATUE(t, r, "2026-09", "--hand-filed", "nonzero", "--check")
	require.NoError(t, err)
	assert.Contains(t, out, "  ⚠️  VAT-UE row DE123456789 is 0 PLN")
	_, err = runVATUE(t, r, "2026-09", "--hand-filed", "none")
	assert.ErrorContains(t, err, "differs from the books now")
	out, err = runVATUE(t, r, "2026-09", "--hand-filed", "none", "--replace")
	require.NoError(t, err)
	assert.Contains(t, out, "  jpk/2026/VAT-UE_2026-09.xml: 2 buyers, ")
	assert.False(t, r.Exists("jpk/2026/VAT-UEK_2026-09.xml"), "the candidate of the other form is gone")
	rec = readVATUERecord(t, r, "2026-09", 1, books.FormVATUE)
	assert.Equal(t, "none snapshot v1, none as declared", rec.HandFiled+" "+rec.Baseline)
	out, err = runVATUE(t, r, "2026-09")
	require.NoError(t, err)
	assert.Contains(t, out, "is up to date", "none is kept too")
	assert.NoError(t, r.RequireClean(ctx))
}

func itoa(n int) string { return strconv.Itoa(n) }

// October filed while September is open: recorded as filed with --filed, as
// October cannot close before September
func TestBooksVATUE_EarlierMonthOpen(t *testing.T) {
	r := v7mBooks(t)
	booksToday = func() books.Date { return books.NewDate(2026, 11, 6) }
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/10/001", "2026-10-31", "1000.00")), "--yes", "--ksef-number", "5555555555-20261106-0A1B2C3D4E5F-01")
	require.NoError(t, err)
	s, _, _ := testStreams("")
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(context.Background(), r, s))
	out, err := runVATUE(t, r, "2026-10")
	require.NoError(t, err)
	assert.Contains(t, out, "  upload it by 2026-11-25 in ")
	assert.Contains(t, out, "  2026-09 is still open, so 2026-10 cannot close yet: after filing, record it with aga books vat-ue 2026-10 --filed\n")
}

// septemberFiles writes September's JPK_V7M and VAT-UE in books that write
// both
func septemberFiles(t *testing.T) *repo.Repo {
	t.Helper()
	r := v7mBooks(t)
	v7mSettings(t, r, true)
	_, err := runJPKV7M(t, r, "2026-09")
	require.NoError(t, err)
	_, err = runVATUE(t, r, "2026-09")
	require.NoError(t, err)
	return r
}

func TestPeriodClose_ConfirmsBothFiles(t *testing.T) {
	r := septemberFiles(t)
	ctx := context.Background()
	s, out, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))
	assert.Contains(t, out.String(), "jpk/2026/JPK_V7M_2026-09.xml (v1) recorded as filed\njpk/2026/VAT-UE_2026-09.xml (v1) recorded as filed\n")
	assert.Equal(t, "books: close 2026-09", lastCommitMessage(t, r))
	rec := readVATUERecord(t, r, "2026-09", 1, books.FormVATUE)
	assert.Equal(t, "filed close", rec.Status+" "+rec.FiledBy)
	assert.NoError(t, r.RequireClean(ctx), "both in the close's commit")
}

// a stale VAT-UE stops the close even when the JPK_V7M matches, and nothing
// is written
func TestPeriodClose_RefusesAStaleVATUEFile(t *testing.T) {
	r := septemberFiles(t)
	ctx := context.Background()
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/002", "2026-09-30", "1000.00")), "--yes", "--ksef-number", "5555555555-20261006-0A1B2C3D4E5F-02")
	require.NoError(t, err)
	_, err = runJPKV7M(t, r, "2026-09", "--replace")
	require.NoError(t, err)

	s, _, _ := testStreams("")
	err = closeBooksPeriod(ctx, r, "2026-09", s)
	require.ErrorIs(t, err, books.ErrCannotClose)
	assert.Contains(t, err.Error(), "jpk/2026/VAT-UE_2026-09.xml, written on 2026-10-06, differs from the books: write it again with aga books vat-ue 2026-09 --replace and file that one, or, if you filed this one, record it with aga books vat-ue 2026-09 --filed and file its VAT-UEK")
	assert.Equal(t, books.FilingGenerated, readV7MRecord(t, r, "2026-09", 1).Status, "the JPK_V7M record was not written")
	assert.NoError(t, r.RequireClean(ctx))
	assert.False(t, r.Exists("periods/2026-09.json"))
}

// a candidate whose buyer the form cannot carry stops the close with why
func TestPeriodClose_VATUEOfABuyerItCannotList(t *testing.T) {
	r := v7mBooks(t)
	_, err := runVATUE(t, r, "2026-09")
	require.NoError(t, err)
	_, err = runImport(t, r, "", writeInvoice(t, invoiceFor("FV/2026/09/002", "2026-09-30", "100.00", "GR", "GR123456789")), "--yes", "--ksef-number", "5555555555-20261006-0A1B2C3D4E5F-02")
	require.NoError(t, err)
	s, _, _ := testStreams("")
	err = closeBooksPeriod(context.Background(), r, "2026-09", s)
	require.ErrorIs(t, err, books.ErrCannotClose)
	assert.Contains(t, err.Error(), "the VAT-UE of 2026-09 cannot list buyer GR123456789: a Greek buyer's country is EL, as in its VAT ID")
}

// a sale to a buyer outside the EU with a vat_id, which VAT-UE refused
// before, is np I: the VAT-UE written before it still matches, and the
// month closes
func TestPeriodClose_NPISaleLeavesTheVATUE(t *testing.T) {
	r := v7mBooks(t)
	_, err := runVATUE(t, r, "2026-09")
	require.NoError(t, err)
	_, err = runImport(t, r, "", writeInvoice(t, invoiceFor("FV/2026/09/002", "2026-09-30", "100.00", "US", "US123456789")), "--yes", "--ksef-number", "5555555555-20261006-0A1B2C3D4E5F-02")
	require.NoError(t, err)
	_, err = runVATUE(t, r, "2026-09", "--check")
	assert.NoError(t, err)
	s, _, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(context.Background(), r, "2026-09", s))
	assert.True(t, r.Exists("periods/2026-09.json"))
}

// closedSeptemberWithFiles closes September with both files filed, then
// changes its invoice and decides the correction in September itself
func closedSeptemberWithFiles(t *testing.T) *repo.Repo {
	t.Helper()
	r := septemberFiles(t)
	ctx := context.Background()
	s, _, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "4800.00")), "--yes",
		"--replace", "FV/2026/09/001", "--reason", "amount misread", "--ksef-number", v7mKSeF)
	require.NoError(t, err)
	correct := &booksCorrectOptions{invoice: "FV/2026/09/001"}
	parseOpts(t, correct, "--period", "2026-09", "--target", "original", "--reason", "amount misread")
	require.NoError(t, correct.run(ctx, r, s))
	return r
}

// the amend records both korekty as filed in its commit
func TestPeriodAmend_ConfirmsTheVATUEK(t *testing.T) {
	r := closedSeptemberWithFiles(t)
	ctx := context.Background()
	_, err := runJPKV7M(t, r, "2026-09")
	require.NoError(t, err)
	out, err := runVATUE(t, r, "2026-09")
	require.NoError(t, err)
	assert.Contains(t, out, "jpk/2026/VAT-UEK_2026-09.v2.xml: a VAT-UEK of 1 buyers, against v1")
	assert.Contains(t, out, `after filing it: aga books period amend 2026-09 --reason "VAT-UEK filed"`)

	s, amendOut, _ := testStreams("")
	require.NoError(t, (&booksPeriodAmendOptions{reason: "korekty filed"}).run(ctx, r, "2026-09", s))
	assert.Contains(t, amendOut.String(), "jpk/2026/JPK_V7M_2026-09.v2.xml (v2) recorded as filed\njpk/2026/VAT-UEK_2026-09.v2.xml (v2) recorded as filed\n")
	assert.Equal(t, "filed amend", readVATUERecord(t, r, "2026-09", 2, books.FormVATUEK).Status+" "+readVATUERecord(t, r, "2026-09", 2, books.FormVATUEK).FiledBy)
	assert.NoError(t, r.RequireClean(ctx))
}

// an amend whose JPK_V7M korekta matches but whose VAT-UEK was never written
// is refused, and nothing is written
func TestPeriodAmend_RefusesWithoutTheVATUEK(t *testing.T) {
	r := closedSeptemberWithFiles(t)
	ctx := context.Background()
	_, err := runJPKV7M(t, r, "2026-09")
	require.NoError(t, err)
	s, _, _ := testStreams("")
	err = (&booksPeriodAmendOptions{reason: "korekty filed"}).run(ctx, r, "2026-09", s)
	assert.EqualError(t, err, "jpk/2026/VAT-UE_2026-09.xml, filed, differs from the books: write its VAT-UEK with aga books vat-ue 2026-09 and file it first")
	assert.Equal(t, books.FilingGenerated, readV7MRecord(t, r, "2026-09", 2).Status, "the JPK_V7M korekta was not recorded")
	assert.NoError(t, r.RequireClean(ctx))
}

// an amend of a purchase leaves the VAT-UE alone
func TestPeriodAmend_PurchaseOnlyNeedsNoVATUEK(t *testing.T) {
	r := septemberFiles(t)
	ctx := context.Background()
	s, _, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))
	september := strings.NewReplacer(`"number":"FV/1/10/2026","issue_date":"2026-10-05"`, `"number":"FV/1/09/2026","issue_date":"2026-09-05","received_date":"2026-09-06"`).Replace(domesticJSONDoc)
	writeDomestic(t, r, september, "inputs/purchases/2026/sklep-pl--FV-1-09-2026")
	_, err := runJPKV7M(t, r, "2026-09")
	require.NoError(t, err)
	s, out, _ := testStreams("")
	require.NoError(t, (&booksPeriodAmendOptions{reason: "JPK_V7M korekta filed"}).run(ctx, r, "2026-09", s))
	assert.Contains(t, out.String(), "JPK_V7M_2026-09.v2.xml (v2) recorded as filed")
	assert.NotContains(t, out.String(), "VAT-UE")
	assert.Equal(t, "filed close", readVATUERecord(t, r, "2026-09", 1, books.FormVATUE).Status+" "+readVATUERecord(t, r, "2026-09", 1, books.FormVATUE).FiledBy)
}

// books kept next to another program have no jpk block: the comparison needs
// none, records nothing, and lists the buyers that differ
func TestBooksVATUE_Compare(t *testing.T) {
	r := newTestBooksWith(t, "--from", "2026-01", "--vat-method", "accrual")
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "5000.00")), "--yes", "--ksef-number", v7mKSeF)
	require.NoError(t, err)
	s, _, _ := testStreams("")
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(context.Background(), r, s))
	state, err := loadBooks(r)
	require.NoError(t, err)
	m, err := books.ParseMonth("2026-09")
	require.NoError(t, err)
	_, ue := state.ledger.VAT(m)
	model, err := books.VATUEModelOf(m, ue)
	require.NoError(t, err)
	require.Len(t, model.Rows, 1)
	amount := model.Rows[0].Amount.StringFixed(0)
	first := head(t, r)

	xmlOf := func(rows string) string {
		path := filepath.Join(t.TempDir(), "infakt.xml")
		doc := `<?xml version="1.0" encoding="UTF-8"?>
<Deklaracja xmlns="http://crd.gov.pl/wzor/2021/01/12/10293/">
  <Naglowek><KodFormularza kodSystemowy="VAT-UE (5)" wersjaSchemy="2-0E">VAT-UE</KodFormularza><WariantFormularza>5</WariantFormularza><Rok>2026</Rok><Miesiac>9</Miesiac><CelZlozenia>1</CelZlozenia><KodUrzedu>1471</KodUrzedu></Naglowek>
  <PozycjeSzczegolowe>` + rows + `</PozycjeSzczegolowe>
  <Pouczenie>1</Pouczenie>
</Deklaracja>`
		require.NoError(t, os.WriteFile(path, []byte(doc), 0o600))
		return path
	}
	same := xmlOf("<Grupa3><P_Ua>LT</P_Ua><P_Ub>LT123456789</P_Ub><P_Uc>" + amount + "</P_Uc></Grupa3>")
	out, err := runVATUE(t, r, "2026-09", "--compare", same)
	require.NoError(t, err)
	assert.Equal(t, "VAT-UE 2026-09: 0 buyers differ\n", out)

	other := xmlOf("<Grupa3><P_Ua>LT</P_Ua><P_Ub>123456789</P_Ub><P_Uc>1</P_Uc></Grupa3>")
	out, err = runVATUE(t, r, "2026-09", "--compare", other)
	require.NoError(t, err, "differences are a result, not an error")
	assert.Equal(t, "VAT-UE 2026-09: 1 buyer(s) differ\n  buyer LT123456789: aga "+amount+" PLN, the other file 1 PLN\n", out)

	_, err = runVATUE(t, r, "2026-08", "--compare", other)
	assert.ErrorContains(t, err, other+" is the VAT-UE of 2026-09, not of 2026-08")
	for _, flag := range []string{"--check", "--validate", "--replace", "--filed", "--hand-filed=all"} {
		_, err = runVATUE(t, r, "2026-09", "--compare", other, flag)
		assert.EqualError(t, err, "--compare goes with no other flag of the command: it records nothing and writes no file", flag)
	}
	assert.Equal(t, first, head(t, r), "nothing committed")
	assert.False(t, r.Exists("jpk"), "nothing written")
}
