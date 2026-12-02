package cmd

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/jpkv7m"
	"github.com/agnieszka-app/aga/internal/ksef"
)

const v7mKSeF = "5555555555-20261006-0A1B2C3D4E5F-01"

// v7mBooks are books from January 2026 on the accrual method, with the jpk
// block from books init and a September invoice in KSeF, seen on 2026-10-06
func v7mBooks(t *testing.T) *repo.Repo {
	t.Helper()
	r := newTestBooksWith(t, append([]string{"--from", "2026-01", "--vat-method", "accrual"}, jpkFlags...)...)
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "5000.00")), "--yes", "--ksef-number", v7mKSeF)
	require.NoError(t, err)
	s, _, _ := testStreams("")
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(context.Background(), r, s))
	return r
}

// v7mSettings adds by hand what JPK_V7M needs on top of books init: the email
// and, with gtu, the decision that no GTU code applies
func v7mSettings(t *testing.T, r *repo.Repo, gtu bool) {
	t.Helper()
	data, err := r.ReadFile(books.SettingsFile)
	require.NoError(t, err)
	var settings map[string]any
	require.NoError(t, json.Unmarshal(data, &settings))
	settings["jpk"].(map[string]any)["email"] = "jan@example.com"
	if gtu {
		for _, p := range settings["periods"].([]any) {
			p.(map[string]any)["jpk_gtu"] = []any{}
		}
	}
	out, err := json.MarshalIndent(settings, "", "  ")
	require.NoError(t, err)
	require.NoError(t, r.WriteFile(books.SettingsFile, append(out, '\n')))
	s, _, _ := testStreams("")
	require.NoError(t, (&booksReplayOptions{reason: "jpk settings"}).run(context.Background(), r, s))
}

func runJPKV7M(t *testing.T, r *repo.Repo, month string, args ...string) (string, error) {
	t.Helper()
	old := jpkNow
	jpkNow = func() time.Time { return time.Date(2026, 10, 20, 9, 30, 47, 500, time.UTC) }
	t.Cleanup(func() { jpkNow = old })
	o := &booksJPKV7MOptions{}
	parseOpts(t, o, args...)
	s, out, _ := testStreams("")
	err := o.run(context.Background(), r, month, s)
	return out.String(), err
}

func needXmllint(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("xmllint"); err != nil {
		t.Skip("xmllint not installed")
	}
}

func readV7MRecord(t *testing.T, r *repo.Repo, m string, version int) books.JPKV7MRecord {
	t.Helper()
	month, err := books.ParseMonth(m)
	require.NoError(t, err)
	_, record := books.JPKV7MPaths(month, version)
	data, err := r.ReadFile(record)
	require.NoError(t, err)
	rec, err := books.Decode[books.JPKV7MRecord](data)
	require.NoError(t, err)
	return rec
}

func TestBooksJPKV7M_WriteAndFile(t *testing.T) {
	needXmllint(t)
	r := v7mBooks(t)
	ctx := context.Background()

	_, err := runJPKV7M(t, r, "2026-01")
	assert.EqualError(t, err, "JPK_V7M(3) covers periods from 2026-02; 2026-01 uses an older JPK_V7M structure, which aga does not write")
	_, err = runJPKV7M(t, r, "2026-10")
	assert.EqualError(t, err, "2026-10 has not ended yet; its JPK_V7M is written after it ends")
	_, err = runJPKV7M(t, r, "2026-09")
	assert.EqualError(t, err, "the jpk block of settings.json: email is missing")
	v7mSettings(t, r, false)
	_, err = runJPKV7M(t, r, "2026-09")
	assert.ErrorContains(t, err, "has no jpk_gtu")
	v7mSettings(t, r, true)

	// a look first records nothing
	check := filepath.Join(t.TempDir(), "check.xml")
	out, err := runJPKV7M(t, r, "2026-09", "--check", "-o", check)
	require.NoError(t, err)
	assert.Equal(t, "✓ "+check+": 1 sales rows, 0 purchase rows, VAT to pay 0 PLN, valid against the JPK_V7M(3) schema (not recorded)\n", out)
	assert.FileExists(t, check)
	assert.False(t, r.Exists("jpk"), "nothing in the books")

	// the file to upload, kept in the books and committed
	out, err = runJPKV7M(t, r, "2026-09", "--validate")
	require.NoError(t, err)
	assert.Contains(t, out, "  jpk/2026/JPK_V7M_2026-09.xml: 1 sales rows, 0 purchase rows, VAT to pay 0 PLN\n")
	assert.Contains(t, out, "  valid against the JPK_V7M(3) schema\n")
	assert.Contains(t, out, "  file it in Klient JPK WEB by 2026-10-25\n")
	assert.Contains(t, out, "  after filing it: aga books period close 2026-09\n")
	assert.NotContains(t, out, "korekta")
	assert.Equal(t, "books: jpk-v7m 2026-09 v1", lastCommitMessage(t, r))
	data, err := r.ReadFile("jpk/2026/JPK_V7M_2026-09.xml")
	require.NoError(t, err)
	xml := string(data)
	assert.Contains(t, xml, `<CelZlozenia poz="P_7">1</CelZlozenia>`)
	assert.Contains(t, xml, "<DataWytworzeniaJPK>2026-10-20T09:30:47Z</DataWytworzeniaJPK>")
	assert.Contains(t, xml, "<NrKSeF>"+v7mKSeF+"</NrKSeF>")
	assert.Contains(t, xml, "<Email>jan@example.com</Email>")
	rec := readV7MRecord(t, r, "2026-09", 1)
	assert.Equal(t, books.FilingGenerated, rec.Status)
	assert.Equal(t, []string{books.PartDeclaration, books.PartLedger}, rec.Parts)
	assert.Equal(t, "2026-10-06", rec.WrittenOn.String())
	assert.Equal(t, 1, rec.SalesRows)
	assert.Equal(t, 1, rec.Purpose)
	assert.Equal(t, ksef.SHA256Hex(data), rec.SHA256)
	assert.Empty(t, rec.GTU)
	assert.NoError(t, r.RequireClean(ctx))

	out, err = runJPKV7M(t, r, "2026-09")
	require.NoError(t, err)
	assert.Equal(t, "jpk/2026/JPK_V7M_2026-09.xml (written on 2026-10-06) is up to date; file it in Klient JPK WEB\n", out)

	// the books change before filing: replaced only when asked
	_, err = runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/002", "2026-09-30", "1000.00")), "--yes", "--ksef-number", "5555555555-20261006-0A1B2C3D4E5F-02")
	require.NoError(t, err)
	_, err = runJPKV7M(t, r, "2026-09")
	assert.EqualError(t, err, "jpk/2026/JPK_V7M_2026-09.xml, written on 2026-10-06, differs from the books now. If you filed it, record that first: aga books jpk-v7m 2026-09 --filed, and this command then writes its korekta. If you did not, run again with --replace")
	_, err = runJPKV7M(t, r, "2026-09", "--replace")
	require.NoError(t, err)
	assert.Equal(t, 2, readV7MRecord(t, r, "2026-09", 1).SalesRows, "the same version, replaced")
	assert.False(t, r.Exists("jpk/2026/JPK_V7M_2026-09.v2.xml"))

	// filed: recorded, and never rewritten
	out, err = runJPKV7M(t, r, "2026-09", "--filed")
	require.NoError(t, err)
	assert.Equal(t, "✓ jpk/2026/JPK_V7M_2026-09.xml (v1) recorded as filed\n", out[strings.LastIndex(out, "✓"):])
	assert.Equal(t, "books: jpk-v7m 2026-09 v1 filed", lastCommitMessage(t, r))
	rec = readV7MRecord(t, r, "2026-09", 1)
	assert.Equal(t, "filed mark 2026-10-06", rec.Status+" "+rec.FiledBy+" "+rec.FiledOn.String())
	_, err = runJPKV7M(t, r, "2026-09", "--filed")
	assert.EqualError(t, err, "2026-09 has no JPK_V7M file waiting to be filed; write one with aga books jpk-v7m 2026-09")
	_, err = runJPKV7M(t, r, "2026-09")
	assert.EqualError(t, err, "the JPK_V7M of 2026-09 has not changed since v1; nothing to correct")
	assert.NoError(t, r.RequireClean(ctx))
}

// aga records as filed only the bytes it wrote
func TestBooksJPKV7M_EditedFileIsNotFiled(t *testing.T) {
	r := v7mBooks(t)
	v7mSettings(t, r, true)
	_, err := runJPKV7M(t, r, "2026-09")
	require.NoError(t, err)
	require.NoError(t, r.WriteFile("jpk/2026/JPK_V7M_2026-09.xml", []byte("<JPK>edited</JPK>\n")))
	_, err = runJPKV7M(t, r, "2026-09", "--filed")
	assert.EqualError(t, err, "jpk/2026/JPK_V7M_2026-09.xml changed since aga wrote it; aga records as filed only the file it wrote")
}

// an unchanged rerun names the file written as the one to upload: it checks
// its bytes, and validates them when asked
func TestBooksJPKV7M_UnchangedRerunChecksTheFile(t *testing.T) {
	needXmllint(t)
	r := v7mBooks(t)
	v7mSettings(t, r, true)
	_, err := runJPKV7M(t, r, "2026-09")
	require.NoError(t, err)

	out, err := runJPKV7M(t, r, "2026-09", "--validate")
	require.NoError(t, err)
	assert.Equal(t, "jpk/2026/JPK_V7M_2026-09.xml (written on 2026-10-06) is up to date; file it in Klient JPK WEB\n"+
		"  valid against the JPK_V7M(3) schema\n", out)

	require.NoError(t, r.WriteFile("jpk/2026/JPK_V7M_2026-09.xml", []byte("<JPK>edited</JPK>\n")))
	_, err = runJPKV7M(t, r, "2026-09")
	assert.EqualError(t, err, "jpk/2026/JPK_V7M_2026-09.xml changed since aga wrote it; restore the file aga wrote, which the books' git history keeps")
}

func TestBooksJPKV7M_Blockers(t *testing.T) {
	r := v7mBooks(t)
	v7mSettings(t, r, true)
	// issued after the first invoice in KSeF, it needs a KSeF number too
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/002", "2026-09-30", "1000.00")), "--yes")
	require.NoError(t, err)
	_, err = runJPKV7M(t, r, "2026-09", "--check")
	assert.EqualError(t, err, "the JPK_V7M of 2026-09 cannot be written yet:\n  invoice FV/2026/09/002 has no KSeF number; invoices issued from 2026-10-06 on need one (aga books set-ksef)")
}

// a sale whose FA(3) carries a GTU, TP or procedure marker is booked from its
// PDF, and the books carry no marker: aga does not write that month's file
func TestBooksJPKV7M_SaleWithAMarker(t *testing.T) {
	r := v7mBooks(t)
	v7mSettings(t, r, true)
	storeFetchedSale(t, r, "001/092026/1", strings.Replace(infaktSale(t), "<tns:P_12>np II</tns:P_12>", "<tns:P_12>np II</tns:P_12><tns:GTU>GTU_12</tns:GTU>", 1))
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("001/092026/1", "2026-09-30", "8000.00")), "--yes", "--ksef-number", infaktKSeF)
	require.NoError(t, err)
	_, err = runJPKV7M(t, r, "2026-09", "--check")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invoice 001/092026/1 carries a JPK_V7M marker (GTU, TP or a procedure), which aga does not write: file the JPK_V7M of 2026-09 from another program")
}

// a month closed before aga wrote its file was filed by hand: its snapshot is
// what a korekta is measured against
func TestBooksJPKV7M_ClosedMonthFiledByHand(t *testing.T) {
	needXmllint(t)
	r := v7mBooks(t)
	v7mSettings(t, r, true)
	ctx := context.Background()
	s, _, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))

	_, err := runJPKV7M(t, r, "2026-09")
	assert.EqualError(t, err, "the JPK_V7M of 2026-09 has not changed since snapshot v1; nothing to correct")

	// a September purchase turns up after the close
	september := strings.NewReplacer(`"number":"FV/1/10/2026","issue_date":"2026-10-05"`, `"number":"FV/1/09/2026","issue_date":"2026-09-05","received_date":"2026-09-06"`).Replace(domesticJSONDoc)
	require.NotEqual(t, domesticJSONDoc, september)
	writeDomestic(t, r, september, "inputs/purchases/2026/sklep-pl--FV-1-09-2026")

	out, err := runJPKV7M(t, r, "2026-09", "--check")
	require.NoError(t, err)
	assert.Contains(t, out, "1 sales rows, 1 purchase rows, VAT to pay 0 PLN")
	assert.Contains(t, out, "  a korekta (CelZlozenia 2) of the declaration and the ledger, against snapshot v1\n")
	assert.Contains(t, out, "  the month was filed by hand: aga compares with its closed figures, not with the file you filed, whose GTU codes it does not know\n")
	assert.False(t, r.Exists("jpk"))

	out, err = runJPKV7M(t, r, "2026-09")
	require.NoError(t, err)
	assert.Contains(t, out, `  after filing it: aga books period amend 2026-09 --reason "JPK_V7M korekta filed", or aga books jpk-v7m 2026-09 --filed when the books have nothing else to amend`)
	rec := readV7MRecord(t, r, "2026-09", 1)
	assert.Equal(t, "snapshot v1", rec.Baseline)
	assert.Equal(t, 2, rec.Purpose)
	data, err := r.ReadFile("jpk/2026/JPK_V7M_2026-09.xml")
	require.NoError(t, err)
	assert.Contains(t, string(data), `<CelZlozenia poz="P_7">2</CelZlozenia>`)
}

func TestBooksJPKV7M_FiledElsewhere(t *testing.T) {
	needXmllint(t)
	r := v7mBooks(t)
	v7mSettings(t, r, true)
	out, err := runJPKV7M(t, r, "2026-09", "--correction", "--check")
	require.NoError(t, err)
	assert.Contains(t, out, "  a korekta (CelZlozenia 2) of a month filed elsewhere, with both parts: aga does not know what was filed\n")
}

// November filed while October is open: recorded as filed with --filed, as
// November cannot close before October
func TestBooksJPKV7M_EarlierMonthOpen(t *testing.T) {
	r := v7mBooks(t)
	v7mSettings(t, r, true)
	booksToday = func() books.Date { return books.NewDate(2026, 11, 6) }
	out, err := runJPKV7M(t, r, "2026-10")
	require.NoError(t, err)
	assert.Contains(t, out, "  2026-09 is still open, so 2026-10 cannot close yet: after filing, record it with aga books jpk-v7m 2026-10 --filed\n")
	assert.Contains(t, out, "  jpk/2026/JPK_V7M_2026-10.xml: 0 sales rows, 0 purchase rows, VAT to pay 0 PLN\n", "a month with no activity")

	existing := filepath.Join(t.TempDir(), "taken.xml")
	require.NoError(t, os.WriteFile(existing, []byte("x"), 0o600))
	_, err = runJPKV7M(t, r, "2026-10", "-o", existing)
	assert.ErrorContains(t, err, "already exists; aga does not overwrite it")
}

// setEmail edits the jpk block's email by hand
func setEmail(t *testing.T, r *repo.Repo, email string) {
	t.Helper()
	data, err := r.ReadFile(books.SettingsFile)
	require.NoError(t, err)
	var settings map[string]any
	require.NoError(t, json.Unmarshal(data, &settings))
	settings["jpk"].(map[string]any)["email"] = email
	out, err := json.MarshalIndent(settings, "", "  ")
	require.NoError(t, err)
	require.NoError(t, r.WriteFile(books.SettingsFile, append(out, '\n')))
	s, _, _ := testStreams("")
	require.NoError(t, (&booksReplayOptions{reason: "new email"}).run(context.Background(), r, s))
}

// close records the month's file as filed when it says what the month
// freezes; a new email is no reason for a korekta
func TestPeriodClose_ConfirmsTheJPKV7MFile(t *testing.T) {
	r := v7mBooks(t)
	v7mSettings(t, r, true)
	ctx := context.Background()
	_, err := runJPKV7M(t, r, "2026-09")
	require.NoError(t, err)
	setEmail(t, r, "kowalski@example.com")

	s, out, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))
	assert.Contains(t, out.String(), "jpk/2026/JPK_V7M_2026-09.xml (v1) recorded as filed\n")
	assert.Equal(t, "books: close 2026-09", lastCommitMessage(t, r))
	rec := readV7MRecord(t, r, "2026-09", 1)
	assert.Equal(t, "filed close", rec.Status+" "+rec.FiledBy)
	assert.NoError(t, r.RequireClean(ctx), "in the close's commit")
}

func TestPeriodClose_RefusesAStaleJPKV7MFile(t *testing.T) {
	r := v7mBooks(t)
	v7mSettings(t, r, true)
	ctx := context.Background()
	_, err := runJPKV7M(t, r, "2026-09")
	require.NoError(t, err)
	_, err = runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/002", "2026-09-30", "1000.00")), "--yes", "--ksef-number", "5555555555-20261006-0A1B2C3D4E5F-02")
	require.NoError(t, err)

	s, _, _ := testStreams("")
	err = closeBooksPeriod(ctx, r, "2026-09", s)
	require.ErrorIs(t, err, books.ErrCannotClose)
	assert.Contains(t, err.Error(), "jpk/2026/JPK_V7M_2026-09.xml, written on 2026-10-06, differs from the books in the declaration and the ledger: write it again with aga books jpk-v7m 2026-09 --replace and file that one, or, if you filed this one, record it with aga books jpk-v7m 2026-09 --filed and file its korekta")
	assert.False(t, r.Exists("periods/2026-09.json"))
}

// a file filed before the books changed needs its korekta before the month
// closes; close then records the korekta as filed
func TestPeriodClose_FiledFileNeedsItsKorekta(t *testing.T) {
	needXmllint(t)
	r := v7mBooks(t)
	v7mSettings(t, r, true)
	ctx := context.Background()
	_, err := runJPKV7M(t, r, "2026-09")
	require.NoError(t, err)
	_, err = runJPKV7M(t, r, "2026-09", "--filed")
	require.NoError(t, err)
	_, err = runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/002", "2026-09-30", "1000.00")), "--yes", "--ksef-number", "5555555555-20261006-0A1B2C3D4E5F-02")
	require.NoError(t, err)

	s, _, _ := testStreams("")
	err = closeBooksPeriod(ctx, r, "2026-09", s)
	require.ErrorIs(t, err, books.ErrCannotClose)
	assert.Contains(t, err.Error(), "jpk/2026/JPK_V7M_2026-09.xml, filed, differs from the books in the declaration and the ledger: write its korekta with aga books jpk-v7m 2026-09 and file it first")

	out, err := runJPKV7M(t, r, "2026-09", "--validate")
	require.NoError(t, err)
	assert.Contains(t, out, "  jpk/2026/JPK_V7M_2026-09.v2.xml: 2 sales rows")
	assert.Contains(t, out, "  a korekta (CelZlozenia 2) of the declaration and the ledger, against v1\n")

	s, closeOut, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))
	assert.Contains(t, closeOut.String(), "jpk/2026/JPK_V7M_2026-09.v2.xml (v2) recorded as filed\n")
	assert.Equal(t, books.FilingFiled, readV7MRecord(t, r, "2026-09", 2).Status)
}

// the korekta aga wrote for a month filed by hand is recorded as filed by the
// amend that freezes it
func TestPeriodAmend_ConfirmsTheKorekta(t *testing.T) {
	r := v7mBooks(t)
	v7mSettings(t, r, true)
	ctx := context.Background()
	s, _, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))
	september := strings.NewReplacer(`"number":"FV/1/10/2026","issue_date":"2026-10-05"`, `"number":"FV/1/09/2026","issue_date":"2026-09-05","received_date":"2026-09-06"`).Replace(domesticJSONDoc)
	writeDomestic(t, r, september, "inputs/purchases/2026/sklep-pl--FV-1-09-2026")
	_, err := runJPKV7M(t, r, "2026-09")
	require.NoError(t, err)

	amend := &booksPeriodAmendOptions{reason: "JPK_V7M korekta filed"}
	s, out, _ := testStreams("")
	require.NoError(t, amend.run(ctx, r, "2026-09", s))
	assert.Contains(t, out.String(), "jpk/2026/JPK_V7M_2026-09.xml (v1) recorded as filed\n")
	rec := readV7MRecord(t, r, "2026-09", 1)
	assert.Equal(t, "filed amend", rec.Status+" "+rec.FiledBy)
	assert.NoError(t, r.RequireClean(ctx))
}

// an amendment that leaves the JPK_V7M as it was needs no file
func TestPeriodAmend_ZUSOnlyNeedsNoJPKV7M(t *testing.T) {
	r := v7mBooks(t)
	v7mSettings(t, r, true)
	ctx := context.Background()
	_, err := runJPKV7M(t, r, "2026-09")
	require.NoError(t, err)
	s, _, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))

	require.NoError(t, r.WriteFile("inputs/zus-status/2026-09.json", []byte(`{"schema":"zus-status/v1","from":"2026-09","type":"full"}`)))
	require.NoError(t, (&booksReplayOptions{reason: "no sickness"}).run(ctx, r, s))
	amend := &booksPeriodAmendOptions{reason: "DRA korekta filed"}
	s, out, _ := testStreams("")
	require.NoError(t, amend.run(ctx, r, "2026-09", s))
	assert.NotContains(t, out.String(), "recorded as filed")
	assert.Equal(t, "filed close", readV7MRecord(t, r, "2026-09", 1).Status+" "+readV7MRecord(t, r, "2026-09", 1).FiledBy)
}

func TestBooksJPKV7M_Compare(t *testing.T) {
	needXmllint(t)
	r := v7mBooks(t)
	v7mSettings(t, r, true)
	other := filepath.Join(t.TempDir(), "other.xml")
	_, err := runJPKV7M(t, r, "2026-09", "--check", "-o", other)
	require.NoError(t, err)
	first := head(t, r)

	out, err := runJPKV7M(t, r, "2026-09", "--compare", other)
	require.NoError(t, err)
	assert.Equal(t, "JPK_V7M 2026-09: declaration 0 field(s) differ; ledger: 0 rows differ\n", out)

	// another program's file with another figure in the row and the declaration
	data, err := os.ReadFile(other)
	require.NoError(t, err)
	xml := string(data)
	k11 := xml[strings.Index(xml, "<K_11>")+len("<K_11>") : strings.Index(xml, "</K_11>")]
	p11 := xml[strings.Index(xml, "<P_11>")+len("<P_11>") : strings.Index(xml, "</P_11>")]
	edited := filepath.Join(t.TempDir(), "edited.xml")
	xml = strings.Replace(strings.Replace(xml, "<K_11>"+k11+"</K_11>", "<K_11>99999.00</K_11>", 1), "<P_11>"+p11+"</P_11>", "<P_11>99999</P_11>", 1)
	require.NoError(t, os.WriteFile(edited, []byte(xml), 0o600))
	out, err = runJPKV7M(t, r, "2026-09", "--compare", edited)
	require.NoError(t, err, "differences are a result, not an error")
	assert.Contains(t, out, "JPK_V7M 2026-09: declaration 1 field(s) differ; ledger: 1 sale(s) differ\n")
	assert.Contains(t, out, "  declaration P_11: aga "+p11+", the other file 99999\n")
	assert.Contains(t, out, "  sale FV/2026/09/001 (")
	assert.Contains(t, out, ") K_11: aga "+k11+", the other file 99999.00\n")

	// another month's file, and the flags that record
	_, err = runJPKV7M(t, r, "2026-08", "--compare", other)
	assert.ErrorContains(t, err, other+" is the JPK_V7M of 2026-09, not of 2026-08")
	for _, flag := range []string{"--check", "--validate", "--replace", "--filed", "--correction"} {
		_, err = runJPKV7M(t, r, "2026-09", "--compare", other, flag)
		assert.EqualError(t, err, "--compare goes with no other flag of the command: it records nothing and writes no file", flag)
	}
	_, err = runJPKV7M(t, r, "2026-09", "--compare", filepath.Join(t.TempDir(), "missing.xml"))
	assert.ErrorContains(t, err, "missing.xml")

	assert.Equal(t, first, head(t, r), "nothing committed")
	assert.False(t, r.Exists("jpk"), "nothing written")
}

// books on the cash method are warned that the form may be JPK_V7K (art. 99
// ust. 2), which aga does not write; books on the accrual method are not
func TestBooksJPKV7M_CashMethodWarnsOfQuarterlyFiling(t *testing.T) {
	const warning = "vat_method is cash and vat_filing is monthly for 2026-09: a small taxpayer on the cash method files VAT for quarters, as JPK_V7K (art. 99 ust. 2 ustawy o VAT)"
	run := func(t *testing.T, r *repo.Repo) string {
		t.Helper()
		v7mSettings(t, r, true)
		o := &booksJPKV7MOptions{}
		parseOpts(t, o)
		s, _, errOut := testStreams("")
		require.NoError(t, o.run(context.Background(), r, "2026-09", s))
		return errOut.String()
	}

	cash := newTestBooksWith(t, append([]string{"--from", "2026-01", "--vat-method", "cash"}, jpkFlags...)...)
	_, err := runImport(t, cash, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "5000.00")), "--yes", "--ksef-number", v7mKSeF)
	require.NoError(t, err)
	s, _, _ := testStreams("")
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(context.Background(), cash, s))
	assert.Contains(t, run(t, cash), warning)

	assert.NotContains(t, run(t, v7mBooks(t)), "vat_method is cash")
}

// books kept next to another program have neither the jpk block's email nor
// a GTU decision: the comparison needs neither, and keeps the blockers
func TestBooksJPKV7M_CompareWithoutJPKSettings(t *testing.T) {
	r := v7mBooks(t)
	state, err := loadBooks(r)
	require.NoError(t, err)
	m, err := books.ParseMonth("2026-09")
	require.NoError(t, err)
	v, _ := state.ledger.VAT(m)
	doc, err := jpkv7m.Build(books.JPKV7MModelOf(m, v, nil), jpkv7m.Header{NIP: "5555555555", Purpose: jpkv7m.PurposeFirst, Created: time.Now()},
		books.JPKV7MParts{Declaration: true, Ledger: true})
	require.NoError(t, err)
	data, err := jpkv7m.Marshal(doc)
	require.NoError(t, err)
	other := filepath.Join(t.TempDir(), "infakt.xml")
	require.NoError(t, os.WriteFile(other, data, 0o600))

	o := &booksJPKV7MOptions{}
	parseOpts(t, o, "--compare", other)
	s, out, errOut := testStreams("")
	require.NoError(t, o.run(context.Background(), r, "2026-09", s))
	assert.Equal(t, "JPK_V7M 2026-09: declaration 0 field(s) differ; ledger: 0 rows differ\n", out.String())
	assert.Contains(t, errOut.String(), "settings.json has no jpk_gtu for 2026-09: aga's rows carry no GTU code")

	// a month aga has no final figures for is not compared
	_, err = runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/002", "2026-09-30", "1000.00")), "--yes")
	require.NoError(t, err)
	_, err = runJPKV7M(t, r, "2026-09", "--compare", other)
	assert.ErrorContains(t, err, "the JPK_V7M of 2026-09 cannot be written yet:\n  invoice FV/2026/09/002 has no KSeF number")
}

// a month exempt from VAT all month files no JPK_V7M (art. 99 ust. 7)
func TestBooksJPKV7M_ExemptMonth(t *testing.T) {
	r := v7mBooks(t)
	v7mSettings(t, r, true)
	require.NoError(t, r.WriteFile(books.VATStatusPath(books.NewDate(2026, 1, 1)), []byte(`{"schema":"vat-status/v1","from":"2026-01-01","status":"exempt","no_excluded_services":true}`+"\n")))
	s, _, _ := testStreams("")
	require.NoError(t, (&booksReplayOptions{reason: "exempt"}).run(context.Background(), r, s))
	_, err := runJPKV7M(t, r, "2026-09")
	assert.EqualError(t, err, "2026-09 is a month of the VAT exemption (art. 113) all month: no JPK_V7M is filed for it (art. 99 ust. 7, art. 109 ust. 3)")
}
