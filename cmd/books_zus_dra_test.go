package cmd

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeZUSDRARecord writes a KEDU file and its record for version of month,
// with the record's own month and version
func writeZUSDRARecord(t *testing.T, r *repo.Repo, month string, version int, recordMonth string, data []byte) {
	t.Helper()
	m, err := books.ParseMonth(month)
	require.NoError(t, err)
	rm, err := books.ParseMonth(recordMonth)
	require.NoError(t, err)
	file, record := books.ZUSDRAPaths(m, version)
	sum := sha256.Sum256(data)
	require.NoError(t, r.WriteFile(file, data))
	rec := books.ZUSDRARecord{FilingHeader: books.FilingHeader{Schema: books.SchemaZUSDRA, Period: rm, Version: version, Status: books.FilingGenerated,
		WrittenOn: books.NewDate(2026, 10, 20), SHA256: hex.EncodeToString(sum[:])}, Structure: books.StructureKEDU57, Documents: []string{books.DocDRA},
		DRA: books.ZUSDRAState{Identifier: "01", Model: books.ZUSDRAModel{Period: rm}}}
	require.NoError(t, writeDocument(r, record, rec, nil))
}

func TestLoadZUSDRA(t *testing.T) {
	r := septemberBooks(t)
	writeZUSDRARecord(t, r, "2026-09", 1, "2026-09", []byte("<KEDU/>\n"))
	writeZUSDRARecord(t, r, "2026-09", 2, "2026-09", []byte("<KEDU/>\n"))
	recs, err := loadZUSDRA(r)
	require.NoError(t, err)
	got := recs[books.NewMonth(2026, 9)]
	require.Len(t, got, 2)
	assert.Equal(t, 1, got[0].Version)
	assert.Equal(t, 2, got[1].Version)

	r = septemberBooks(t)
	writeZUSDRARecord(t, r, "2026-09", 1, "2026-08", []byte("<KEDU/>\n"))
	_, err = loadZUSDRA(r)
	assert.EqualError(t, err, "zus/2026/ZUS_DRA_2026-09.json: contents are for the ZUS DRA of 2026-08, version 1")

	state, err := loadBooks(septemberBooks(t))
	require.NoError(t, err)
	assert.Empty(t, state.ledger.ZUSDRA, "no zus/ directory")
}

// verify names a KEDU file that no longer has the bytes aga wrote
func TestVerify_EditedZUSDRAFile(t *testing.T) {
	r := septemberBooks(t)
	writeZUSDRARecord(t, r, "2026-09", 1, "2026-09", []byte("<KEDU/>\n"))
	state, err := loadBooks(r)
	require.NoError(t, err)
	files := filingFiles(state.ledger.ZUSDRA, func(rec books.ZUSDRARecord) (string, string) {
		file, _ := books.ZUSDRAPaths(rec.Period, rec.Version)
		return "ZUS DRA", file
	})
	assert.Empty(t, verifyFilingFiles(r, files))
	require.NoError(t, r.WriteFile("zus/2026/ZUS_DRA_2026-09.xml", []byte("<KEDU>edited</KEDU>\n")))
	assert.Equal(t, []string{"ZUS DRA file zus/2026/ZUS_DRA_2026-09.xml: changed since aga wrote it"}, verifyFilingFiles(r, files))
}

func TestFilingAttribute(t *testing.T) {
	assert.Equal(t, repo.JPKAttribute, repo.FilingAttribute("jpk/2026/JPK_V7M_2026-09.xml"))
	assert.Equal(t, repo.ZUSAttribute, repo.FilingAttribute("zus/2026/ZUS_DRA_2026-09.xml"))
}

// draBooks are the JPK_V7M books (from 2026-01, pełny ZUS with sickness) with
// the zus block DRA files need, seen on 2026-10-06
func draBooks(t *testing.T) *repo.Repo {
	t.Helper()
	r := v7mBooks(t)
	zusSettings(t, r, "Kowalski Uslugi IT")
	return r
}

// zusSettings writes the zus block into the settings by hand, as BOOKS.md
// says, and replays
func zusSettings(t *testing.T, r *repo.Repo, shortName string) {
	t.Helper()
	zusBlock(t, r, map[string]any{"pesel": "85041201234", "regon": "123456785", "short_name": shortName})
}

// zusBlock writes block as the zus block of the settings and replays
func zusBlock(t *testing.T, r *repo.Repo, block map[string]any) {
	t.Helper()
	data, err := r.ReadFile(books.SettingsFile)
	require.NoError(t, err)
	var settings map[string]any
	require.NoError(t, json.Unmarshal(data, &settings))
	settings["zus"] = block
	out, err := json.MarshalIndent(settings, "", "  ")
	require.NoError(t, err)
	require.NoError(t, r.WriteFile(books.SettingsFile, append(out, '\n')))
	s, _, _ := testStreams("")
	require.NoError(t, (&booksReplayOptions{reason: "zus settings"}).run(context.Background(), r, s))
}

func runZUSDRA(t *testing.T, r *repo.Repo, month string, args ...string) (string, error) {
	t.Helper()
	o := &booksZUSDRAOptions{}
	parseOpts(t, o, args...)
	s, out, _ := testStreams("")
	err := o.run(context.Background(), r, month, s)
	return out.String(), err
}

// runZUSDRAStreams is runZUSDRA with what the command printed on stderr
func runZUSDRAStreams(t *testing.T, r *repo.Repo, month string, args ...string) (string, string, error) {
	t.Helper()
	o := &booksZUSDRAOptions{}
	parseOpts(t, o, args...)
	s, out, errOut := testStreams("")
	err := o.run(context.Background(), r, month, s)
	return out.String(), errOut.String(), err
}

func readZUSDRARecord(t *testing.T, r *repo.Repo, m string, version int) books.ZUSDRARecord {
	t.Helper()
	month, err := books.ParseMonth(m)
	require.NoError(t, err)
	_, record := books.ZUSDRAPaths(month, version)
	data, err := r.ReadFile(record)
	require.NoError(t, err)
	rec, err := books.Decode[books.ZUSDRARecord](data)
	require.NoError(t, err)
	return rec
}

func TestBooksZUSDRA_Write(t *testing.T) {
	if _, err := exec.LookPath("xmllint"); err != nil {
		t.Skip("xmllint not installed")
	}
	r := draBooks(t)
	out, err := runZUSDRA(t, r, "2026-09", "--validate")
	require.NoError(t, err)
	assert.Contains(t, out, "  zus/2026/ZUS_DRA_2026-09.xml: DRA 01 09 2026; to pay 2410.71: social 1788.29, health 483.95, Fundusz Pracy 138.47\n")
	assert.Contains(t, out, "  valid against the KEDU 5.7 schema\n")
	assert.Contains(t, out, "  import it by 2026-10-20 in eZUS → ePłatnik → Dokumenty ubezpieczeniowe → Import KEDU (or in the Płatnik program), sign it there and send it\n")
	assert.Equal(t, "books: zus-dra 2026-09 v1", lastCommitMessage(t, r))
	rec := readZUSDRARecord(t, r, "2026-09", 1)
	assert.Equal(t, books.FilingGenerated, rec.Status)
	assert.Equal(t, []string{books.DocDRA}, rec.Documents)
	assert.Equal(t, "01", rec.DRA.Identifier)
	data, err := r.ReadFile("zus/2026/ZUS_DRA_2026-09.xml")
	require.NoError(t, err)
	assert.Contains(t, string(data), "<p6>KOWALSKI USLUGI IT</p6>")
	assert.NoError(t, r.RequireClean(context.Background()))

	// an unchanged rerun names the same file
	output := filepath.Join(t.TempDir(), "dra.xml")
	out, err = runZUSDRA(t, r, "2026-09", "--validate", "-o", output)
	require.NoError(t, err)
	assert.Contains(t, out, "zus/2026/ZUS_DRA_2026-09.xml (written on 2026-10-06) is up to date; import it in eZUS → ePłatnik → Dokumenty ubezpieczeniowe → Import KEDU\n")
	copied, err := os.ReadFile(output)
	require.NoError(t, err)
	assert.Equal(t, data, copied)

	// --check builds and validates, recording nothing
	out, err = runZUSDRA(t, r, "2026-08", "--check")
	require.NoError(t, err)
	assert.Contains(t, out, "✓ ZUS_DRA_2026-08.xml: DRA 01 08 2026")
	assert.Contains(t, out, "(not recorded)")
	assert.False(t, r.Exists("zus/2026/ZUS_DRA_2026-08.xml"))
}

// a candidate that differs from the books is replaced only with --replace;
// --filed records it; a filed file the books agree with needs nothing; a
// changed DRA after it was filed is its korekta 02
func TestBooksZUSDRA_CandidateFiledKorekta(t *testing.T) {
	r := draBooks(t)
	_, err := runZUSDRA(t, r, "2026-09")
	require.NoError(t, err)

	zusSettings(t, r, "Kowalski IT")
	_, err = runZUSDRA(t, r, "2026-09")
	assert.EqualError(t, err, "zus/2026/ZUS_DRA_2026-09.xml, written on 2026-10-06, differs from the books now. If you filed it, record that first: aga books zus-dra 2026-09 --filed, and this command then writes its korekta. If you did not, run again with --replace")
	out, err := runZUSDRA(t, r, "2026-09", "--replace")
	require.NoError(t, err)
	assert.Contains(t, out, "zus/2026/ZUS_DRA_2026-09.xml: DRA 01 09 2026", "the candidate keeps its version and number")

	out, err = runZUSDRA(t, r, "2026-09", "--filed")
	require.NoError(t, err)
	assert.Contains(t, out, "✓ zus/2026/ZUS_DRA_2026-09.xml (v1) recorded as filed\n")
	assert.Equal(t, books.FilingFiled, readZUSDRARecord(t, r, "2026-09", 1).Status)
	_, err = runZUSDRA(t, r, "2026-09", "--filed")
	assert.EqualError(t, err, "2026-09 has no DRA file waiting to be filed; write one with aga books zus-dra 2026-09")

	out, err = runZUSDRA(t, r, "2026-09")
	require.NoError(t, err)
	assert.Equal(t, "zus/2026/ZUS_DRA_2026-09.xml is filed and says what the books say; nothing to correct\n", out)

	// a holiday granted afterwards changes the filed DRA
	_, err = runZUSHoliday(t, r, "2026-09", "--sickness", "exempt")
	require.NoError(t, err)
	_, err = runZUSDRA(t, r, "2026-09", "--identifier", "01")
	assert.EqualError(t, err, "--identifier 01 is not above 01, the last identifier aga knows was sent for 2026-09")
	out, err = runZUSDRA(t, r, "2026-09")
	require.NoError(t, err)
	assert.Contains(t, out, "zus/2026/ZUS_DRA_2026-09.v2.xml: DRA 02 09 2026, 2 RCA (wakacje składkowe); to pay 483.95: social 0.00, health 483.95, Fundusz Pracy 0.00\n")
	rec := readZUSDRARecord(t, r, "2026-09", 2)
	assert.Equal(t, []string{books.DocDRA, books.DocRCA, books.DocRCA}, rec.Documents)
	assert.Equal(t, "02", rec.DRA.Identifier)
}

func TestBooksZUSDRA_Refused(t *testing.T) {
	r := v7mBooks(t)
	_, err := runZUSDRA(t, r, "2026-09")
	assert.EqualError(t, err, `settings.json has no zus block: add "zus": {"pesel": "…", "regon": "…", "short_name": "…"} and run aga books replay`)

	zusSettings(t, r, "Kowalski Uslugi IT")
	_, err = runZUSDRA(t, r, "2026-10")
	assert.EqualError(t, err, "2026-10 has not ended yet; its DRA is written after it ends")
	_, err = runZUSDRA(t, r, "2026-03")
	assert.EqualError(t, err, "aga writes ZUS DRA files from 2026-04, the first settlement on the KEDU 5.7 forms; file 2026-03 with Płatnik or ePłatnik")
	_, err = runZUSDRA(t, r, "2026-09", "--identifier", "40")
	assert.EqualError(t, err, `--identifier "40" must be a number from 01 to 39`)

	// a holiday recorded before ZUS's decision
	old := books.ZUSHoliday{Schema: books.SchemaZUSHoliday, Month: books.NewMonth(2026, 9), RecordedOn: books.NewDate(2026, 8, 20)}
	require.NoError(t, writeDocument(r, books.ZUSHolidayPath(2026), old, old.Validate()))
	_, err = r.Commit(context.Background(), "an old record")
	require.NoError(t, err)
	_, err = runZUSDRA(t, r, "2026-09")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "the DRA of 2026-09 cannot be written yet:\n  wakacje składkowe 2026-09 were recorded before ZUS's decision")
}

// withPassport is the zus block of the test books with a passport
func withPassport(number string) map[string]any {
	return map[string]any{"pesel": "85041201234", "regon": "123456785", "short_name": "Kowalski Uslugi IT",
		"id_document": map[string]any{"type": "passport", "number": number}}
}

// the zus block's identity document goes into block II; a new passport makes
// an unfiled candidate another file, and is never a korekta of a filed one
func TestBooksZUSDRA_IdentityDocument(t *testing.T) {
	r := v7mBooks(t)
	zusBlock(t, r, withPassport("visa?"))
	_, err := runZUSDRA(t, r, "2026-09")
	assert.EqualError(t, err, "the zus block of settings.json: id_document.number VISA? may hold only letters and digits")

	zusBlock(t, r, withPassport("ab 1234567"))
	_, err = runZUSDRA(t, r, "2026-09")
	require.NoError(t, err)
	data, err := r.ReadFile("zus/2026/ZUS_DRA_2026-09.xml")
	require.NoError(t, err)
	assert.Contains(t, string(data), "<p3>85041201234</p3>\n      <p4>2</p4>\n      <p5>AB1234567</p5>\n")

	zusBlock(t, r, withPassport("CD7654321"))
	_, err = runZUSDRA(t, r, "2026-09")
	assert.ErrorContains(t, err, "zus/2026/ZUS_DRA_2026-09.xml, written on 2026-10-06, differs from the books now")
	_, err = runZUSDRA(t, r, "2026-09", "--replace")
	require.NoError(t, err)
	data, err = r.ReadFile("zus/2026/ZUS_DRA_2026-09.xml")
	require.NoError(t, err)
	assert.Contains(t, string(data), "<p5>CD7654321</p5>")
	_, err = runZUSDRA(t, r, "2026-09", "--filed")
	require.NoError(t, err)

	zusBlock(t, r, withPassport("EF1111111"))
	out, err := runZUSDRA(t, r, "2026-09")
	require.NoError(t, err)
	assert.Equal(t, "zus/2026/ZUS_DRA_2026-09.xml is filed and says what the books say; nothing to correct\n", out)
}

func amendPeriod(t *testing.T, r *repo.Repo, month, reason string) (string, error) {
	t.Helper()
	s, out, _ := testStreams("")
	err := (&booksPeriodAmendOptions{reason: reason}).run(context.Background(), r, month, s)
	return out.String(), err
}

// close records the JPK_V7M, the VAT-UE and the ZUS DRA as filed, in its own
// commit
func TestPeriodClose_ConfirmsTheZUSDRA(t *testing.T) {
	r := draBooks(t)
	v7mSettings(t, r, true)
	ctx := context.Background()
	_, err := runJPKV7M(t, r, "2026-09")
	require.NoError(t, err)
	_, err = runVATUE(t, r, "2026-09")
	require.NoError(t, err)
	_, err = runZUSDRA(t, r, "2026-09")
	require.NoError(t, err)

	s, out, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))
	assert.Contains(t, out.String(), "jpk/2026/JPK_V7M_2026-09.xml (v1) recorded as filed\njpk/2026/VAT-UE_2026-09.xml (v1) recorded as filed\nzus/2026/ZUS_DRA_2026-09.xml (v1) recorded as filed\n")
	rec := readZUSDRARecord(t, r, "2026-09", 1)
	assert.Equal(t, books.FilingFiled, rec.Status)
	assert.Equal(t, books.FiledByClose, rec.FiledBy)
	assert.NoError(t, r.RequireClean(ctx), "all in the close's commit")
}

// a DRA file that no longer says what the books say refuses the close, which
// writes nothing; a month without a DRA file closes
func TestPeriodClose_StaleZUSDRA(t *testing.T) {
	r := draBooks(t)
	ctx := context.Background()
	_, err := runZUSDRA(t, r, "2026-09")
	require.NoError(t, err)
	_, err = runZUSHoliday(t, r, "2026-09", "--sickness", "exempt")
	require.NoError(t, err)

	s, _, _ := testStreams("")
	err = closeBooksPeriod(ctx, r, "2026-09", s)
	require.ErrorIs(t, err, books.ErrCannotClose)
	assert.Contains(t, err.Error(), "zus/2026/ZUS_DRA_2026-09.xml, written on 2026-10-06, differs from the books: write it again with aga books zus-dra 2026-09 --replace")
	assert.Equal(t, books.FilingGenerated, readZUSDRARecord(t, r, "2026-09", 1).Status)
	assert.NoError(t, r.RequireClean(ctx))

	r = draBooks(t)
	s, _, _ = testStreams("")
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s), "filed by hand, or not written")
}

// a holiday granted after the close changes the filed DRA: its korekta 02 is
// written and amend records it as filed
func TestPeriodAmend_ConfirmsTheDRAKorekta(t *testing.T) {
	r := draBooks(t)
	ctx := context.Background()
	_, err := runZUSDRA(t, r, "2026-09")
	require.NoError(t, err)
	s, _, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))

	_, err = runZUSHoliday(t, r, "2026-09", "--sickness", "exempt", "--reason", "ZUS granted it late")
	require.NoError(t, err)
	_, err = amendPeriod(t, r, "2026-09", "DRA korekta filed")
	require.Error(t, err, "the korekta is not written yet")
	assert.Contains(t, err.Error(), "zus/2026/ZUS_DRA_2026-09.xml, filed, differs from the books: write its korekta with aga books zus-dra 2026-09 and file it first")

	out, err := runZUSDRA(t, r, "2026-09")
	require.NoError(t, err)
	assert.Contains(t, out, "DRA 02 09 2026, 2 RCA (wakacje składkowe)")
	assert.Contains(t, out, `after filing it: aga books period amend 2026-09 --reason "DRA korekta filed"`)
	out, err = amendPeriod(t, r, "2026-09", "DRA korekta filed")
	require.NoError(t, err)
	assert.Contains(t, out, "zus/2026/ZUS_DRA_2026-09.v2.xml (v2) recorded as filed\n")
	rec := readZUSDRARecord(t, r, "2026-09", 2)
	assert.Equal(t, books.FilingFiled, rec.Status)
	assert.Equal(t, books.FiledByAmend, rec.FiledBy)
	assert.NoError(t, r.RequireClean(ctx))
}

// an amend checks the DRA only when it changes the DRA's figures
func TestZUSDRAFiling_Changed(t *testing.T) {
	r := draBooks(t)
	_, err := runZUSDRA(t, r, "2026-09")
	require.NoError(t, err)
	state, err := loadBooks(r)
	require.NoError(t, err)
	m := books.NewMonth(2026, 9)
	before := state.ledger.Export(m)

	pitOnly := before
	pitOnly.PIT.Revenue = books.NewMoney(pitOnly.PIT.Revenue.Add(before.PIT.Revenue.Decimal))
	assert.False(t, zusDRAFiling.changed(state, m, before, pitOnly))

	health := before
	health.ZUS.Expected.Health = books.NewMoney(before.ZUS.Expected.Health.Add(before.ZUS.Expected.Health.Decimal))
	assert.True(t, zusDRAFiling.changed(state, m, before, health))

	empty, err := loadBooks(draBooks(t))
	require.NoError(t, err)
	assert.False(t, zusDRAFiling.changed(empty, m, before, health), "no DRA file: nothing to check")
}

// --check takes the settings as they are: each gap is a warning and the file
// is built with those fields empty; the file kept in the books still refuses
// them
func TestBooksZUSDRA_CheckWarns(t *testing.T) {
	if _, err := exec.LookPath("xmllint"); err != nil {
		t.Skip("xmllint not installed")
	}
	r := v7mBooks(t)
	out, errOut, err := runZUSDRAStreams(t, r, "2026-09", "--check")
	require.NoError(t, err)
	assert.Contains(t, errOut, "Warning: settings.json has no zus block, so the DRA names no PESEL, REGON or short name\n")
	assert.NotContains(t, errOut, "id_document", "without a zus block the gap says it")
	assert.Contains(t, out, "✓ ZUS_DRA_2026-09.xml: DRA 01 09 2026")
	assert.Contains(t, out, "valid against the KEDU 5.7 schema (not recorded)")
	assert.False(t, r.Exists("zus/2026/ZUS_DRA_2026-09.xml"))
	assert.NoError(t, r.RequireClean(context.Background()))
	_, err = runZUSDRA(t, r, "2026-09")
	assert.EqualError(t, err, `settings.json has no zus block: add "zus": {"pesel": "…", "regon": "…", "short_name": "…"} and run aga books replay`)

	// a bad ID card number
	zusBlock(t, r, map[string]any{"pesel": "85041201234", "regon": "123456785", "short_name": "Kowalski Uslugi IT",
		"id_document": map[string]any{"type": "id_card", "number": "ABC123456"}})
	_, errOut, err = runZUSDRAStreams(t, r, "2026-09", "--check")
	require.NoError(t, err)
	assert.Contains(t, errOut, "Warning: the zus block of settings.json: id_document.number ABC123456 is not the series and number of an ID card\n")
	_, err = runZUSDRA(t, r, "2026-09")
	assert.EqualError(t, err, "the zus block of settings.json: id_document.number ABC123456 is not the series and number of an ID card")

	// a gap the schema refuses too: an error after the warnings, never the
	// success line
	zusBlock(t, r, map[string]any{"pesel": "85041201234", "regon": "123456785", "short_name": strings.Repeat("A", 32)})
	out, errOut, err = runZUSDRAStreams(t, r, "2026-09", "--check")
	require.Error(t, err)
	assert.Contains(t, errOut, "Warning: the zus block of settings.json: short_name is longer than 31 characters\n")
	assert.NotContains(t, out, "valid against")
	assert.NoError(t, r.RequireClean(context.Background()))
}

// a file without id_document is written with a warning, as its registration
// may name one; with the document there is none
func TestBooksZUSDRA_NoIDDocumentWarns(t *testing.T) {
	r := draBooks(t)
	_, errOut, err := runZUSDRAStreams(t, r, "2026-09")
	require.NoError(t, err)
	assert.Contains(t, errOut, "Warning: no id_document: if your ZUS registration names an identity document, ePłatnik drafts a ZUS ZIPA when it imports this file\n")

	zusBlock(t, r, withPassport("AB1234567"))
	_, errOut, err = runZUSDRAStreams(t, r, "2026-09", "--replace")
	require.NoError(t, err)
	assert.NotContains(t, errOut, "id_document")
}

// --html shows the month's file as its form and records nothing: what aga
// would write, the candidate that is it, what --replace would write over a
// stale one, the filed file when nothing is to be corrected
func TestBooksZUSDRA_HTML(t *testing.T) {
	r := draBooks(t)
	ctx := context.Background()
	commit := lastCommitMessage(t, r)
	out, errOut, err := runZUSDRAStreams(t, r, "2026-09", "--html")
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(out, "<!doctype html>"), "only HTML on stdout")
	assert.Contains(t, out, "KOWALSKI USLUGI IT")
	assert.Contains(t, out, "ZUS_DRA_2026-09.xml")
	assert.Contains(t, errOut, "Warning: not checked against the KEDU 5.7 schema: add --validate\n")
	assert.Contains(t, out, "not checked against the KEDU 5.7 schema: add --validate", "the note on the page too")
	assert.False(t, r.Exists("zus/2026/ZUS_DRA_2026-09.xml"))
	assert.Equal(t, commit, lastCommitMessage(t, r), "no commit")
	assert.NoError(t, r.RequireClean(ctx))

	// the candidate written is what the books would write
	_, err = runZUSDRA(t, r, "2026-09")
	require.NoError(t, err)
	_, errOut, err = runZUSDRAStreams(t, r, "2026-09", "--html")
	require.NoError(t, err)
	assert.Contains(t, errOut, "zus/2026/ZUS_DRA_2026-09.xml, written on 2026-10-06 and not filed, is what the books would write")

	// a stale candidate: the page is what --replace would write
	zusSettings(t, r, "Kowalski IT")
	out, errOut, err = runZUSDRAStreams(t, r, "2026-09", "--html")
	require.NoError(t, err)
	assert.Contains(t, errOut, "zus/2026/ZUS_DRA_2026-09.xml, written on 2026-10-06, differs from the books: the page shows what --replace would write")
	assert.Contains(t, out, "KOWALSKI IT")
	commit = lastCommitMessage(t, r)

	// filed and unchanged
	_, err = runZUSDRA(t, r, "2026-09", "--replace")
	require.NoError(t, err)
	_, err = runZUSDRA(t, r, "2026-09", "--filed")
	require.NoError(t, err)
	_, errOut, err = runZUSDRAStreams(t, r, "2026-09", "--html", "--validate")
	require.NoError(t, err)
	assert.Contains(t, errOut, "zus/2026/ZUS_DRA_2026-09.xml is filed and says what the books say")
	if _, lookErr := exec.LookPath("xmllint"); lookErr == nil {
		assert.Contains(t, errOut, "valid against the KEDU 5.7 schema")
	}
	assert.NotEqual(t, commit, lastCommitMessage(t, r))
	assert.NoError(t, r.RequireClean(ctx))
}

// a month closed with no file in the books was filed by hand: the page shows
// its closed figures; a korekta whose identifier aga cannot count shows that
// box empty until --identifier gives it
func TestBooksZUSDRA_HTMLFiledByHand(t *testing.T) {
	r := draBooks(t)
	ctx := context.Background()
	s, _, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))
	out, errOut, err := runZUSDRAStreams(t, r, "2026-09", "--html")
	require.NoError(t, err)
	assert.Contains(t, errOut, "aga has no file of 2026-09, filed as its closed figures show it: the page shows those figures, the identifier left empty")
	assert.Contains(t, out, `<span class="val">09 2026</span>`, "the identifier box without a number")

	_, err = runZUSHoliday(t, r, "2026-09", "--sickness", "exempt", "--reason", "ZUS granted it late")
	require.NoError(t, err)
	out, errOut, err = runZUSDRAStreams(t, r, "2026-09", "--html")
	require.NoError(t, err)
	assert.Contains(t, errOut, "aga does not know the identifier of 2026-09's korekta, the next after the last one sent: its box is empty; --identifier gives it")
	assert.Contains(t, out, "ZUS RCA", "the holiday's reports")
	out, _, err = runZUSDRAStreams(t, r, "2026-09", "--html", "--identifier", "02")
	require.NoError(t, err)
	assert.Contains(t, out, `<span class="val">02 09 2026</span>`)
	assert.NoError(t, r.RequireClean(ctx))
}

// the identity the settings lack is a warning on the page; a DRA aga cannot
// compute is refused
func TestBooksZUSDRA_HTMLLenient(t *testing.T) {
	r := v7mBooks(t)
	out, errOut, err := runZUSDRAStreams(t, r, "2026-09", "--html")
	require.NoError(t, err)
	assert.Contains(t, errOut, "Warning: settings.json has no zus block, so the DRA names no PESEL, REGON or short name\n")
	assert.Contains(t, out, "settings.json has no zus block, so the DRA names no PESEL, REGON or short name")
	assert.Contains(t, out, "DEKLARACJA ROZLICZENIOWA")

	old := books.ZUSHoliday{Schema: books.SchemaZUSHoliday, Month: books.NewMonth(2026, 9), RecordedOn: books.NewDate(2026, 8, 20)}
	require.NoError(t, writeDocument(r, books.ZUSHolidayPath(2026), old, old.Validate()))
	_, err = r.Commit(context.Background(), "an old record")
	require.NoError(t, err)
	_, _, err = runZUSDRAStreams(t, r, "2026-09", "--html")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "the DRA of 2026-09 cannot be written yet")
}

// --compare with another program's file of the month; the flags --html does
// not go with; an output inside the books
func TestBooksZUSDRA_HTMLCompare(t *testing.T) {
	if _, err := exec.LookPath("xmllint"); err != nil {
		t.Skip("xmllint not installed")
	}
	r := draBooks(t)
	theirs := filepath.Join(t.TempDir(), "eplatnik.xml")
	_, err := runZUSDRA(t, r, "2026-09", "--check", "--output", theirs)
	require.NoError(t, err)
	data, err := os.ReadFile(theirs)
	require.NoError(t, err)
	edited := strings.Replace(string(data), "<p2>2410.71</p2>", "<p1>0.00</p1>\n      <p2>2410.72</p2>", 1)
	require.NotEqual(t, string(data), edited)
	require.NoError(t, os.WriteFile(theirs, []byte(edited), 0o644))

	out, errOut, err := runZUSDRAStreams(t, r, "2026-09", "--html", "--compare", theirs)
	require.NoError(t, err)
	assert.Contains(t, errOut, "ZUSDRA 09 2026: 1 field(s) differ, 1 written differently\n")
	assert.Contains(t, out, "eplatnik.xml: 2\u00a0410,72")

	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"--html", "--filed"}, "--html shows the month's file and records nothing: it goes with neither --check, --filed nor --replace"},
		{[]string{"--html", "--check"}, "--html shows the month's file and records nothing: it goes with neither --check, --filed nor --replace"},
		{[]string{"--compare", theirs}, "--compare goes with --html: aga books zus-dra 2026-09 --html --compare " + theirs},
	} {
		_, err := runZUSDRA(t, r, "2026-09", tt.args...)
		assert.EqualError(t, err, tt.want, tt.args)
	}
	page := filepath.Join(r.Dir(), "dra.html")
	_, err = runZUSDRA(t, r, "2026-09", "--html", "--output", page)
	assert.EqualError(t, err, page+" is inside the books ("+r.Dir()+"): write it elsewhere, it is not part of the books", "the page is not kept in the books")
	assert.False(t, r.Exists("dra.html"))
}

// books from June with --prev-month-zus compute May's DRA, paid in June, and
// write and check its file, though their settings start in June; without the
// flag May has no ZUS status and no DRA
func TestBooksZUSDRA_MonthBeforeTheBooks(t *testing.T) {
	r := newTestBooksWith(t, append([]string{"--start", "2026-06", "--prev-month-zus"}, jpkFlags...)...)
	zusSettings(t, r, "Kowalski Uslugi IT")
	out, err := runZUSDRA(t, r, "2026-05")
	require.NoError(t, err, out)
	out, err = runZUSDRA(t, r, "2026-05", "--check")
	require.NoError(t, err, out)
	out, err = runVerify(t, r)
	require.NoError(t, err, out)

	r = newTestBooksWith(t, append([]string{"--start", "2026-06"}, jpkFlags...)...)
	zusSettings(t, r, "Kowalski Uslugi IT")
	_, err = runZUSDRA(t, r, "2026-05")
	assert.Error(t, err)
}
