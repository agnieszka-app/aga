package cmd

import (
	"context"
	"fmt"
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
	"github.com/agnieszka-app/aga/internal/jpkewp"
)

var jpkFlags = []string{"--first-name", "Jan", "--surname", "Kowalski", "--birth-date", "1985-04-12", "--tax-office", "1471"}

// closedYear are books of 2026 from January with an invoice in January and
// one in December, every month closed, seen on 2027-01-15
func closedYear(t *testing.T, through string, initArgs ...string) *repo.Repo {
	t.Helper()
	r := newTestBooksWith(t, append([]string{"--from", "2026-01"}, initArgs...)...)
	booksToday = func() books.Date { return books.NewDate(2027, 1, 15) }
	ctx := context.Background()
	s, _, _ := testStreams("")
	for _, inv := range []struct{ number, to, net, ksef string }{
		{"FV/2026/01/001", "2026-01-31", "5000.00", "5555555555-20260202-0A1B2C3D4E5F-01"},
		{"FV/2026/12/001", "2026-12-31", "1000.00", "5555555555-20270105-0A1B2C3D4E5F-02"},
	} {
		_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON(inv.number, inv.to, inv.net)), "--yes", "--ksef-number", inv.ksef)
		require.NoError(t, err)
	}
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(ctx, r, s))
	for m := books.NewMonth(2026, time.January); !books.NewMonth(2026, time.December).Before(m); m = m.Next() {
		if through != "" && m.String() > through {
			break
		}
		require.NoError(t, closeBooksPeriod(ctx, r, m.String(), s), m.String())
	}
	return r
}

func runJPKEWP(t *testing.T, r *repo.Repo, year int, args ...string) (string, error) {
	t.Helper()
	old := jpkNow
	jpkNow = func() time.Time { return time.Date(2027, 1, 20, 9, 30, 47, 500, time.Local) }
	t.Cleanup(func() { jpkNow = old })
	o := &booksJPKEWPOptions{}
	parseOpts(t, o, args...)
	s, out, _ := testStreams("")
	err := o.run(context.Background(), r, year, s)
	return out.String(), err
}

func TestBooksJPKEWP(t *testing.T) {
	r := closedYear(t, "", jpkFlags...)
	ctx := context.Background()
	dir := t.TempDir()
	read := func(rel string) string {
		data, err := r.ReadFile(rel)
		require.NoError(t, err)
		return string(data)
	}
	validate := []string{}
	if _, err := exec.LookPath("xmllint"); err == nil {
		validate = append(validate, "--validate")
	}

	// a look first records nothing
	check := filepath.Join(dir, "check.xml")
	out, err := runJPKEWP(t, r, 2026, "--check", "-o", check)
	if _, lookErr := exec.LookPath("xmllint"); lookErr != nil {
		require.Error(t, err, "--check validates")
		t.Skip("xmllint not installed")
	}
	require.NoError(t, err)
	assert.Contains(t, out, "✓ "+check+": 2 rows, revenue ")
	assert.Contains(t, out, "(not recorded)")
	assert.FileExists(t, check)
	assert.False(t, r.Exists("jpk"), "nothing in the books")

	// written when sent: kept in the books and committed
	out, err = runJPKEWP(t, r, 2026, validate...)
	require.NoError(t, err)
	assert.Contains(t, out, "✓ jpk-ewp 2026 v1 (commit ")
	assert.Contains(t, out, "  jpk/2026/JPK_EWP_2026.xml: 2 rows, revenue ")
	assert.Contains(t, out, "  file it in Klient JPK WEB by 2027-04-30\n")
	assert.Contains(t, out, "  not final: MF gives no official instructions for the rows; check the file before filing\n")
	xml := read("jpk/2026/JPK_EWP_2026.xml")
	assert.Contains(t, xml, "<CelZlozenia>1</CelZlozenia>")
	assert.Contains(t, xml, "<DataWytworzeniaJPK>2027-01-20T09:30:47</DataWytworzeniaJPK>")
	assert.Contains(t, xml, "<K_5>5555555555-20260202-0A1B2C3D4E5F-01</K_5>")
	assert.Contains(t, xml, "<K_6>LT</K_6>\n    <K_7>123456789</K_7>")
	rec, err := books.Decode[books.JPKEWPRecord]([]byte(read("jpk/2026/JPK_EWP_2026.json")))
	require.NoError(t, err)
	assert.Equal(t, "2026 1 1 2027-01-15 2", fmt.Sprint(rec.Year, rec.Version, rec.Purpose, rec.WrittenOn, rec.Rows))
	assert.Equal(t, "books: jpk-ewp 2026 v1", lastCommitMessage(t, r))
	assert.NoError(t, r.RequireClean(ctx))

	_, err = runJPKEWP(t, r, 2026)
	assert.EqualError(t, err, "nothing changed since jpk/2026/JPK_EWP_2026.xml (v1); file that one")

	// the register changes after filing: a correction
	s, _, _ := testStreams("")
	require.NoError(t, (&booksSetEnteredOptions{invoice: "FV/2026/01/001", date: "2026-10-20"}).run(ctx, r, s))
	state, err := loadBooks(r)
	require.NoError(t, err)
	changes, err := state.ledger.EWPChanges(2026)
	require.NoError(t, err)
	assert.Equal(t, []string{"FV/2026/01/001 (2026-01)"}, changes)

	existing := filepath.Join(dir, "taken.xml")
	require.NoError(t, os.WriteFile(existing, []byte("x"), 0o600))
	_, err = runJPKEWP(t, r, 2026, "-o", existing)
	assert.ErrorContains(t, err, "already exists; aga does not overwrite it")
	assert.False(t, r.Exists("jpk/2026/JPK_EWP_2026.v2.xml"), "nothing written for a refused copy")

	copyPath := filepath.Join(dir, "v2.xml")
	out, err = runJPKEWP(t, r, 2026, "-o", copyPath)
	require.NoError(t, err)
	assert.Contains(t, out, "✓ jpk-ewp 2026 v2 (commit ")
	assert.Contains(t, out, "  a correction (CelZlozenia 2)\n")
	assert.Contains(t, read("jpk/2026/JPK_EWP_2026.v2.xml"), "<CelZlozenia>2</CelZlozenia>")
	assert.Contains(t, read("jpk/2026/JPK_EWP_2026.v2.xml"), "<K_2>2026-10-20</K_2>")
	assert.FileExists(t, copyPath)
	state, err = loadBooks(r)
	require.NoError(t, err)
	assert.Equal(t, 2, state.ledger.JPKFiled[2026].Record.Version)
	changes, err = state.ledger.EWPChanges(2026)
	require.NoError(t, err)
	assert.Empty(t, changes, "the correction is the latest file")

	_, err = runJPKEWP(t, r, 2025)
	assert.EqualError(t, err, "JPK_EWP(4) covers the years from 2026")

	// a dirty repo is refused
	require.NoError(t, (&booksSetEnteredOptions{invoice: "FV/2026/12/001", date: "2027-01-10"}).run(ctx, r, s))
	require.NoError(t, r.WriteFile("notes.txt", []byte("x")))
	_, err = runJPKEWP(t, r, 2026)
	assert.ErrorContains(t, err, "uncommitted changes: notes.txt")
	assert.False(t, r.Exists("jpk/2026/JPK_EWP_2026.v3.xml"))
}

func TestBooksJPKEWP_SentFromOutsideAga(t *testing.T) {
	r := closedYear(t, "", jpkFlags...)
	out, err := runJPKEWP(t, r, 2026, "--correction")
	require.NoError(t, err)
	assert.Contains(t, out, "✓ jpk-ewp 2026 v1 (commit ")
	data, err := r.ReadFile("jpk/2026/JPK_EWP_2026.xml")
	require.NoError(t, err)
	assert.Contains(t, string(data), "<CelZlozenia>2</CelZlozenia>")
}

func TestBooksJPKEWP_ChangedClosedMonth(t *testing.T) {
	r := closedYear(t, "", jpkFlags...)
	_, err := runJPKEWP(t, r, 2026)
	require.NoError(t, err)
	_, err = runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/01/001", "2026-01-31", "4800.00")), "--yes",
		"--replace", "FV/2026/01/001", "--reason", "amount misread", "--ksef-number", "5555555555-20260202-0A1B2C3D4E5F-01")
	require.NoError(t, err)
	_, err = runJPKEWP(t, r, 2026)
	assert.ErrorContains(t, err, "resolve the problems of the books first", "a changed closed month is corrected and amended first")

	ctx := context.Background()
	s, _, _ := testStreams("")
	correct := &booksCorrectOptions{invoice: "FV/2026/01/001"}
	parseOpts(t, correct, "--period", "2026-01", "--target", "original", "--reason", "amount misread")
	require.NoError(t, correct.run(ctx, r, s))
	require.NoError(t, (&booksPeriodAmendOptions{reason: "korekta filed"}).run(ctx, r, "2026-01", s))
	state, err := loadBooks(r)
	require.NoError(t, err)
	changes, err := state.ledger.EWPChanges(2026)
	require.NoError(t, err)
	assert.Equal(t, []string{"FV/2026/01/001 (2026-01)"}, changes, "the amended month changed the filed rows")
	out, err := runJPKEWP(t, r, 2026)
	require.NoError(t, err)
	assert.Contains(t, out, "✓ jpk-ewp 2026 v2 (commit ")
}

func TestBooksJPKEWP_Refusals(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "x.xml")

	r := closedYear(t, "2026-10", jpkFlags...)
	_, err := runJPKEWP(t, r, 2026, "-o", out)
	assert.EqualError(t, err, "JPK_EWP is written from closed months; not closed yet: 2026-11, 2026-12")

	r = closedYear(t, "2026-01", "--surname", "Kowalski")
	_, err = runJPKEWP(t, r, 2026, "-o", out)
	assert.EqualError(t, err, "the jpk block of settings.json: first_name is missing; birth_date is missing; tax_office_code is missing")

	// a register taken over in July
	r = newTestBooksWith(t, append([]string{"--start", "2026-07", "--register-last-lp", "14", "--ytd-revenue", "126000"}, jpkFlags...)...)
	_, err = runJPKEWP(t, r, 2026, "-o", out)
	assert.EqualError(t, err, "the books took over a register kept elsewhere in 2026-07, and aga has no lines of it; JPK_EWP covers the whole year")

	// a business started in May needs May to December only
	r = newTestBooksWith(t, append([]string{"--zus-type", "preferential", "--business-start", "2026-05-01"}, jpkFlags...)...)
	_, err = runJPKEWP(t, r, 2026, "-o", out)
	assert.ErrorContains(t, err, "not closed yet: 2026-05, 2026-06")
	assert.NotContains(t, err.Error(), "2026-04")
	assert.NoFileExists(t, out)
}

func TestLoadBooks_JPKRecordMustMatchItsName(t *testing.T) {
	r := closedYear(t, "", jpkFlags...)
	_, err := runJPKEWP(t, r, 2026)
	require.NoError(t, err)
	data, err := r.ReadFile("jpk/2026/JPK_EWP_2026.json")
	require.NoError(t, err)
	require.NoError(t, r.WriteFile("jpk/2026/JPK_EWP_2026.v2.json", data))
	_, err = loadBooks(r)
	assert.EqualError(t, err, "jpk/2026/JPK_EWP_2026.v2.json: contents are for 2026 version 1")
}

// books kept next to another program all year have no jpk block: the
// comparison of the year needs none and records nothing
func TestBooksJPKEWP_Compare(t *testing.T) {
	r := closedYear(t, "")
	state, err := loadBooks(r)
	require.NoError(t, err)
	rows, _, err := state.ledger.EWPRowsOf(2026)
	require.NoError(t, err)
	doc, err := jpkewp.Build(rows, jpkewp.Header{Year: 2026, NIP: "5555555555", Purpose: books.JPKPurposeFirst, Created: time.Now()})
	require.NoError(t, err)
	data, err := jpkewp.Marshal(doc)
	require.NoError(t, err)
	dir := t.TempDir()
	same := filepath.Join(dir, "infakt.xml")
	require.NoError(t, os.WriteFile(same, data, 0o600))
	first := head(t, r)

	out, err := runJPKEWP(t, r, 2026, "--compare", same)
	require.NoError(t, err)
	assert.Equal(t, "JPK_EWP 2026: 0 rows differ\n", out)

	amount := rows[0].K8
	edited := filepath.Join(dir, "edited.xml")
	require.NoError(t, os.WriteFile(edited, []byte(strings.Replace(string(data), "<K_8>"+amount+"</K_8>", "<K_8>1.00</K_8>", 1)), 0o600))
	out, err = runJPKEWP(t, r, 2026, "--compare", edited)
	require.NoError(t, err, "differences are a result, not an error")
	assert.Equal(t, "JPK_EWP 2026: 1 row(s) differ\n  row FV/2026/01/001 at "+rows[0].K9+"% K_8: aga "+amount+", the other file 1.00\n", out)

	_, err = runJPKEWP(t, r, 2025, "--compare", same)
	assert.Error(t, err)
	for _, flag := range []string{"--check", "--validate", "--correction"} {
		_, err = runJPKEWP(t, r, 2026, "--compare", same, flag)
		assert.EqualError(t, err, "--compare goes with no other flag of the command: it records nothing and writes no file", flag)
	}
	assert.Equal(t, first, head(t, r), "nothing committed")
	assert.False(t, r.Exists("jpk"), "nothing written")

	// the year's own conditions stay: every month closed
	r = closedYear(t, "2026-10")
	_, err = runJPKEWP(t, r, 2026, "--compare", same)
	assert.EqualError(t, err, "JPK_EWP is written from closed months; not closed yet: 2026-11, 2026-12")
}
