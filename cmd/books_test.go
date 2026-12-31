package cmd

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/nbp"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/testenv"
	"github.com/agnieszka-app/aga/internal/textfile"

	"github.com/shopspring/decimal"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testParamsJSON = `{"schema":"params/v1","year":2026,
  "minimum_wage":"4806.00","forecast_average_wage":"9420.00","q4_average_wage_prev_year":"8962.00",
  "social_rates":{"pension":"0.1952","disability":"0.08","sickness":"0.0245","accident":"0.0167","labour_fund":"0.0245"},
  "social_bases":{"full":"0.6","preferential":"0.3"},
  "health":{"rate":"0.09","brackets":[{"up_to":"60000","base_fraction":"0.6"},{"up_to":"300000","base_fraction":"1"},{"base_fraction":"1.8"}]}}
`

// invoiceJSON returns a parser document for a September-style invoice
func invoiceJSON(number, to, net string) string {
	sum := sha256.Sum256([]byte(number + to + net))
	return fmt.Sprintf(`{
  "schema": "sale-invoice/v1",
  "number": %q,
  "issue_date": "2026-10-06",
  "service_period": {"from": "%s-01", "to": %q},
  "currency": "EUR",
  "seller": {"name": "Jan Kowalski", "nip": "5555555555"},
  "buyer": {"name": "UAB Example", "country": "LT", "vat_id": "LT123456789"},
  "items": [{"name": "Software development", "quantity": "1", "unit": "service", "net_price": %q}],
  "net_total": %q,
  "vat_treatment": "reverse_charge",
  "source": {"file": "invoice.pdf", "sha256": %q}
}`, number, to[:7], to, net, net, hex.EncodeToString(sum[:]))
}

// newTestBooks creates a books directory in an isolated HOME, with 2026
// parameters, and fixes "today" at 2026-10-06
func newTestBooks(t *testing.T) *repo.Repo {
	t.Helper()
	return newTestBooksWith(t, "--from", "2026-01")
}

// newTestBooksWith is newTestBooks with extra books init flags
func newTestBooksWith(t *testing.T, initArgs ...string) *repo.Repo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	testenv.SetHome(t, t.TempDir())
	oldToday := booksToday
	booksToday = func() books.Date { return books.NewDate(2026, 10, 6) }
	t.Cleanup(func() { booksToday = oldToday })

	dir := filepath.Join(t.TempDir(), "books")
	o := &booksInitOptions{lang: "en"} // in English, like the assertions
	parseOpts(t, o, append([]string{"--nip", "5555555555", "--zus-type", "full", "--sickness", "--health-mode", "current-year"}, initArgs...)...)
	in, err := o.parse()
	require.NoError(t, err)
	s, _, _ := testStreams("")
	require.NoError(t, o.run(context.Background(), dir, "--books-dir", in, s))

	r, err := repo.Open(dir)
	require.NoError(t, err)
	t.Setenv(booksDirEnv, r.Dir())
	require.NoError(t, r.WriteFile(books.ParamsPath(2026), []byte(testParamsJSON)))
	require.NoError(t, commitBooks(context.Background(), r, s, "params 2026", ""))
	return r
}

func writeInvoice(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "invoice.json")
	require.NoError(t, os.WriteFile(p, []byte(content), 0o600))
	return p
}

func head(t *testing.T, r *repo.Repo) string {
	t.Helper()
	h, err := r.HeadCommit(context.Background())
	require.NoError(t, err)
	return h
}

func lastCommitMessage(t *testing.T, r *repo.Repo) string {
	t.Helper()
	out, err := exec.Command("git", "-C", r.Dir(), "log", "-1", "--format=%B").Output()
	require.NoError(t, err)
	return strings.TrimSpace(string(out))
}

func runImport(t *testing.T, r *repo.Repo, input, source string, args ...string) (string, error) {
	t.Helper()
	o := &booksImportOptions{}
	parseOpts(t, o, args...)
	if err := o.parse(); err != nil {
		return "", err
	}
	s, out, _ := testStreams(input)
	err := o.run(context.Background(), r, source, s)
	return out.String(), err
}

func TestBooksInit(t *testing.T) {
	r := newTestBooks(t)

	home, err := os.UserHomeDir()
	require.NoError(t, err)
	_, err = os.Stat(filepath.Join(home, ".config", "aga"))
	assert.True(t, os.IsNotExist(err), "books init writes nothing outside the books")

	data, err := r.ReadFile(books.SettingsFile)
	require.NoError(t, err)
	settings, err := books.Decode[books.Settings](data)
	require.NoError(t, err)
	assert.Equal(t, "0.12", settings.RyczaltRate.String())
	assert.False(t, settings.Periods[0].HasZUS(), "the ZUS status is a record")
	assert.NotContains(t, string(data), "zus_type")
	assert.Equal(t, books.VATAccrual, settings.Periods[0].VATMethod, "the statutory default; cash needs a notice")

	data, err = r.ReadFile("inputs/zus-status/2026-01.json")
	require.NoError(t, err)
	zus, err := books.Decode[books.ZUSStatus](data)
	require.NoError(t, err)
	assert.Equal(t, books.ZUSFull, zus.Type)
	assert.True(t, zus.SicknessInsurance)
}

// books straight from init verify: their first commit holds the derived
// files, so there is nothing for a replay to write
func TestBooksInit_Verifies(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	testenv.SetHome(t, t.TempDir())
	oldToday := booksToday
	booksToday = func() books.Date { return books.NewDate(2026, 10, 6) }
	t.Cleanup(func() { booksToday = oldToday })

	for _, tc := range []struct {
		name  string
		args  []string
		month string // the books' first month, which has a derived file; none without an opening
	}{
		{"january", []string{"--zus-type", "full", "--health-mode", "current-year", "--from", "2026-01"}, ""},
		{"mid-year", []string{"--zus-type", "full", "--health-mode", "current-year", "--start", "2026-04", "--prev-month-zus", "--register-last-lp", "3", "--ytd-revenue", "63600"}, "2026-04"},
		{"new business", []string{"--zus-type", "start-relief", "--health-mode", "current-year", "--business-start", "2026-02-16"}, "2026-02"},
		{"no health mode", []string{"--zus-type", "full", "--start", "2026-04"}, "2026-04"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "books")
			o := &booksInitOptions{lang: "en"}
			parseOpts(t, o, append([]string{"--nip", "5555555555"}, tc.args...)...)
			in, err := o.parse()
			require.NoError(t, err)
			s, _, _ := testStreams("")
			require.NoError(t, o.run(context.Background(), dir, "--books-dir", in, s))

			r, err := repo.Open(dir)
			require.NoError(t, err)
			out, err := runVerify(t, r)
			require.NoError(t, err, out)
			_, err = r.RequireCleanExcept(context.Background(), nil)
			require.NoError(t, err, "init leaves nothing uncommitted")
			if tc.month != "" {
				_, err = r.ReadFile("derived/periods/" + tc.month + ".json")
				require.NoError(t, err, "the first month's derived file is in the first commit")
			}
		})
	}
}

// runBooksInit runs books init like the CLI does, with the directory found
// by the lookup
func runBooksInit(t *testing.T, args ...string) (string, error) {
	t.Helper()
	o := &booksInitOptions{}
	base := []string{"--nip", "5555555555", "--zus-type", "full", "--health-mode", "current-year"}
	// --from is the first month of books without --start only
	if !slices.Contains(args, "--start") {
		base = append(base, "--from", "2026-01")
	}
	parseOpts(t, o, append(base, args...)...)
	in, err := o.parse()
	require.NoError(t, err)
	s, out, _ := testStreams("")
	dir, source, err := resolveBooksDir()
	if err != nil {
		return "", err
	}
	err = o.run(context.Background(), dir, source, in, s)
	return out.String(), err
}

func tildeMessage(dir, source string) string {
	return dir + " (" + source + "): aga does not expand ~: give the directory's full path, or a path relative to the current directory"
}

// aga uses no home directory: a ~ the shell left unexpanded is refused, a
// path without one is used as given
func TestResolveBooksDir_Tilde(t *testing.T) {
	old := booksDirFlag
	t.Cleanup(func() { booksDirFlag = old })
	t.Setenv(booksDirEnv, "")
	for _, dir := range []string{"~", "~/books", `~\books`, "~alice/books"} {
		booksDirFlag = dir
		_, _, err := resolveBooksDir()
		assert.EqualError(t, err, tildeMessage(dir, "--books-dir"), dir)
	}
	booksDirFlag = ""
	t.Setenv(booksDirEnv, `~\books`)
	_, _, err := resolveBooksDir()
	assert.EqualError(t, err, tildeMessage(`~\books`, booksDirEnv))

	t.Setenv(booksDirEnv, "b/~")
	dir, source, err := resolveBooksDir()
	require.NoError(t, err)
	assert.Equal(t, []string{"b/~", booksDirEnv}, []string{dir, source}, "a ~ later in the path is a name like any other")

	t.Setenv(booksDirEnv, "")
	abs := t.TempDir()
	for _, given := range []string{"rel", abs} {
		booksDirFlag = given
		dir, source, err = resolveBooksDir()
		require.NoError(t, err)
		assert.Equal(t, []string{given, "--books-dir"}, []string{dir, source}, "used as given")
	}
	booksDirFlag = ""
	dir, _, err = resolveBooksDir()
	require.NoError(t, err)
	assert.Equal(t, ".", dir)
}

// PowerShell passes ~ to aga unexpanded: books init refuses it and creates
// nothing, in the home or in the current directory; next and the other
// commands refuse it too
func TestBooksInit_TildeInBooksDir(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	home := t.TempDir()
	testenv.SetHome(t, home)
	cwd := t.TempDir()
	t.Chdir(cwd)
	old := booksDirFlag
	t.Cleanup(func() { booksDirFlag = old })

	booksDirFlag = "~/b"
	_, err := runBooksInit(t)
	assert.EqualError(t, err, tildeMessage("~/b", "--books-dir"))
	assert.NoDirExists(t, filepath.Join(home, "b"), "nothing in the home")
	assert.NoDirExists(t, filepath.Join(cwd, "~"), "nothing named ~ in the current directory")

	booksDirFlag = ""
	t.Setenv(booksDirEnv, "~/b")
	_, err = openBooks()
	assert.EqualError(t, err, tildeMessage("~/b", booksDirEnv))
	s, out, _ := testStreams("")
	assert.EqualError(t, printNext(context.Background(), s), tildeMessage("~/b", booksDirEnv), "not a books init step for a directory named ~")
	assert.Empty(t, out.String())
}

func TestBooksInit_Directory(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	testenv.SetHome(t, t.TempDir())
	t.Setenv(booksDirEnv, "")

	cwd := t.TempDir()
	t.Chdir(cwd)
	out, err := runBooksInit(t)
	require.NoError(t, err)
	_, err = repo.Open(cwd)
	assert.NoError(t, err, "books in the empty current directory")
	assert.NotContains(t, out, "AGA_BOOKS_DIR=", "the next command finds them the same way")

	_, err = runBooksInit(t)
	assert.EqualError(t, err, absPath(cwd)+" is not empty: run books init in an empty directory, or name one with --books-dir or AGA_BOOKS_DIR")

	env := filepath.Join(t.TempDir(), "env-books")
	t.Setenv(booksDirEnv, env)
	out, err = runBooksInit(t)
	require.NoError(t, err)
	assert.Contains(t, out, "✓ Books created at "+env+"\n")
	assert.NotContains(t, out, "AGA_BOOKS_DIR=")

	flag := filepath.Join(t.TempDir(), "flag-books")
	old := booksDirFlag
	t.Cleanup(func() { booksDirFlag = old })
	booksDirFlag = flag
	out, err = runBooksInit(t)
	require.NoError(t, err)
	assert.Contains(t, out, "✓ Books created at "+flag+"\n", "the flag wins over the variable")
	assert.Contains(t, out, "Run books commands in "+userShell.path(flag)+", or set AGA_BOOKS_DIR="+userShell.path(flag)+"\n")

	setShell(t, powerShell)
	home := t.TempDir()
	testenv.SetHome(t, home)
	booksDirFlag = filepath.Join(home, "my-books")
	out, err = runBooksInit(t)
	require.NoError(t, err)
	shown := powerShell.path(booksDirFlag) // quoted when the temp directory has a space
	assert.Contains(t, out, "Run books commands in "+shown+", or set "+powerShell.assign(booksDirEnv, shown)+"\n", "the path as given, never under $HOME")
	assert.NotContains(t, out, "$HOME")
}

func TestBooksInit_Language(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	testenv.SetHome(t, t.TempDir())
	for _, tc := range []struct{ lang, want string }{{"", "pl"}, {"EN", "en"}} {
		dir := filepath.Join(t.TempDir(), "books")
		o := &booksInitOptions{lang: tc.lang}
		parseOpts(t, o, "--nip", "5555555555", "--zus-type", "full", "--health-mode", "current-year", "--from", "2026-01")
		in, err := o.parse()
		require.NoError(t, err)
		s, out, _ := testStreams("")
		require.NoError(t, o.run(context.Background(), dir, "--books-dir", in, s))
		assert.Contains(t, out.String(), "Language: "+tc.want+", saved in config.json; aga config language en|pl changes it\n")

		r, err := repo.Open(dir)
		require.NoError(t, err)
		c, err := books.LoadConfig(r.FS())
		require.NoError(t, err)
		assert.Equal(t, tc.want, c.Language, "--lang %q", tc.lang)
		require.NoError(t, r.RequireClean(context.Background()), "config.json is in the first commit")
	}

	o := &booksInitOptions{lang: "de"}
	parseOpts(t, o, "--nip", "5555555555")
	_, err := o.parse()
	assert.EqualError(t, err, `--lang: unsupported language "de": use en or pl`)
}

func TestBooksInit_Params(t *testing.T) {
	oldToday := booksToday
	t.Cleanup(func() { booksToday = oldToday })
	years := func(today books.Date, args ...string) []int {
		t.Helper()
		booksToday = func() books.Date { return today }
		o := &booksInitOptions{}
		parseOpts(t, o, append([]string{"--nip", "5555555555", "--zus-type", "full", "--health-mode", "current-year"}, args...)...)
		in, err := o.parse()
		require.NoError(t, err)
		var ys []int
		for _, p := range in.params {
			assert.Empty(t, p.Validate())
			ys = append(ys, p.Year)
		}
		return ys
	}
	october := books.NewDate(2026, 10, 6)
	assert.Equal(t, []int{2026}, years(october, "--start", "2026-01"))
	assert.Equal(t, []int{2025, 2026}, years(october, "--start", "2026-01", "--prev-month-zus"), "a ZUS status from 2025: the month before the books")
	assert.Equal(t, []int{2025, 2026}, years(october, "--start", "2026-01", "--prev-year-revenue-after-social", "230000"),
		"the opening's 2025 figures: the rozliczenie roczne of 2025 in April")
	assert.Equal(t, []int{2026}, years(books.NewDate(2026, 1, 20), "--start", "2026-01"))
	assert.Nil(t, years(books.NewDate(2024, 3, 1), "--from", "2024-01"), "aga has no 2024 wages")

	// the files go into the first commit
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	testenv.SetHome(t, t.TempDir())
	t.Setenv(booksDirEnv, filepath.Join(t.TempDir(), "books"))
	booksToday = func() books.Date { return october }
	out, err := runBooksInit(t)
	require.NoError(t, err)
	assert.Contains(t, out, "ZUS parameters 2026: aga's figures, check them against the ZUS announcements\n")
	r, err := repo.Open(os.Getenv(booksDirEnv))
	require.NoError(t, err)
	assert.True(t, r.Exists(books.ParamsPath(2026)))
	require.NoError(t, r.RequireClean(context.Background()))

	t.Setenv(booksDirEnv, filepath.Join(t.TempDir(), "books"))
	booksToday = func() books.Date { return books.NewDate(2024, 3, 1) }
	out, err = runBooksInit(t, "--from", "2024-01")
	require.NoError(t, err)
	assert.NotContains(t, out, "ZUS parameters")
}

func TestBooksInit_RefusesADirectoryArgument(t *testing.T) {
	cmd := newBooksInitCmd()
	assert.NoError(t, cmd.Args(cmd, nil))
	assert.EqualError(t, cmd.Args(cmd, []string{"~/books"}),
		"books init takes no directory argument: name it with --books-dir ~/books, set AGA_BOOKS_DIR, or run books init in it")
}

func TestBooksInit_RejectsBadSettings(t *testing.T) {
	o := &booksInitOptions{}
	parseOpts(t, o, "--nip", "1234567890")
	_, err := o.parse()
	assert.ErrorContains(t, err, "taxpayer_nip")

	o = &booksInitOptions{}
	parseOpts(t, o, "--nip", "5555555555", "--zus-type", "small")
	_, err = o.parse()
	assert.ErrorContains(t, err, `invalid ZUS type "small"`)

	o = &booksInitOptions{}
	parseOpts(t, o, "--nip", "5555555555", "--ryczalt-rate", "13")
	_, err = o.parse()
	assert.ErrorContains(t, err, "ryczałt rate 13% is not supported")

	o = &booksInitOptions{}
	parseOpts(t, o, "--nip", "5555555555", "--ryczalt-rate", "8.5%")
	in, err := o.parse()
	require.NoError(t, err)
	assert.Equal(t, "0.085", in.settings.RyczaltRate.String())
}

func TestBooksInit_ZUSTypes(t *testing.T) {
	oldToday := booksToday
	booksToday = func() books.Date { return books.NewDate(2026, 10, 6) }
	t.Cleanup(func() { booksToday = oldToday })
	tests := []struct {
		name string
		args []string
		from string // settings and record start; "" means an error
		want string // record type, or the error
	}{
		{"full by default", nil, "2026-01", books.ZUSFull},
		{"preferential since", []string{"--zus-type", "preferential", "--preferential-since", "2025-08", "--start", "2026-01"}, "2026-01", books.ZUSPreferential},
		{"relief from the business start", []string{"--zus-type", "start-relief", "--business-start", "2026-02-16"}, "2026-02", books.ZUSStartRelief},
		{"relief with a matching start", []string{"--zus-type", "start-relief", "--business-start", "2026-02-16", "--start", "2026-02"}, "2026-02", books.ZUSStartRelief},
		{"relief with another start", []string{"--zus-type", "start-relief", "--business-start", "2026-02-16", "--start", "2026-01"}, "",
			"the books cannot start before the business (2026-02-16 is after 2026-01)"},
		{"preferential new business", []string{"--zus-type", "preferential", "--business-start", "2026-05-01"}, "2026-05", books.ZUSPreferential},
		{"full new business", []string{"--zus-type", "full", "--business-start", "2026-05-01", "--sickness"}, "2026-05", books.ZUSFull},
		{"preferential mid-month start", []string{"--zus-type", "preferential", "--business-start", "2026-05-16"}, "2026-05", books.ZUSPreferential},
		{"new business with a later start", []string{"--zus-type", "preferential", "--business-start", "2026-05-01", "--start", "2026-06"}, "2026-05", books.ZUSPreferential},
		{"small plus with business start", []string{"--zus-type", "small-plus", "--business-start", "2026-05-01"}, "", "--business-start is not used with --type small-plus"},
		{"previous-year health mode of a new business", []string{"--zus-type", "preferential", "--business-start", "2026-05-01", "--health-mode", "previous-year"}, "",
			"--health-mode previous-year needs a full year of business before, but --business-start is 2026-05-01"},
		{"relief without business start", []string{"--zus-type", "start-relief"}, "", "business_start is required"},
		{"small plus with figures", []string{"--zus-type", "small-plus", "--revenue", "84000", "--days", "319", "--start", "2027-01"}, "2027-01", books.ZUSSmallPlus},
		{"flag of another type", []string{"--zus-type", "full", "--preferential-since", "2025-08"}, "", "--preferential-since is only for --type preferential"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := &booksInitOptions{}
			parseOpts(t, o, append([]string{"--nip", "5555555555"}, tt.args...)...)
			in, err := o.parse()
			if tt.from == "" {
				assert.ErrorContains(t, err, tt.want)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, in.zus.Type)
			assert.Equal(t, tt.from, in.zus.From.String())
			assert.Equal(t, tt.from, in.settings.Periods[0].From.String())
		})
	}
}

func TestBooksInit_NewBusinessOpensBooksAtBusinessStart(t *testing.T) {
	parse := func(args ...string) booksInitInput {
		t.Helper()
		o := &booksInitOptions{}
		parseOpts(t, o, append([]string{"--nip", "5555555555"}, args...)...)
		in, err := o.parse()
		require.NoError(t, err)
		return in
	}

	in := parse("--zus-type", "start-relief", "--business-start", "2026-02-16")
	require.NotNil(t, in.opening, "nothing comes before a new business")
	assert.Equal(t, "2026-02", in.opening.Start.String())
	assert.Empty(t, in.opening.Validate())
	assert.True(t, in.opening.YTDRevenue.IsZero())
	assert.Zero(t, in.opening.RegisterLastLP)

	in = parse("--zus-type", "start-relief", "--business-start", "2026-02-16", "--start", "2026-02", "--ytd-revenue", "100")
	assert.Equal(t, "100", in.opening.YTDRevenue.String(), "--start keeps its own opening")

	in = parse("--zus-type", "preferential", "--business-start", "2026-05-01", "--health-mode", "current-year")
	require.NotNil(t, in.opening, "any new business")
	assert.Equal(t, "2026-05", in.opening.Start.String())
	assert.Equal(t, "2026-05-01", in.zus.BusinessStart.String())
	require.Len(t, in.healthModes, 1)
	assert.Equal(t, 2026, in.healthModes[0].Year)

	assert.Nil(t, parse("--zus-type", "full").opening, "without --business-start, books start at their first record")
}

func TestBooksImport(t *testing.T) {
	r := newTestBooks(t)

	out, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "5000.00")), "--yes", "--ksef-number", "K-1")
	require.NoError(t, err)

	assert.Contains(t, out, "Net total: 5000.00 EUR (odwrotne obciążenie)")
	assert.Contains(t, out, "✓ import FV/2026/09/001 (commit ")
	assert.Contains(t, out, "not fetched yet", "the missing rate is reported right away")
	assert.Equal(t, "books: import FV/2026/09/001", lastCommitMessage(t, r))

	assert.True(t, r.Exists("inputs/sales/2026/FV-2026-09-001.json"))
	meta, err := r.ReadFile("inputs/sales/2026/FV-2026-09-001.meta.json")
	require.NoError(t, err)
	assert.Contains(t, string(meta), `"imported_on": "2026-10-06"`)
	assert.True(t, r.Exists(books.KSeFPath("FV/2026/09/001")))
	assert.True(t, r.Exists("derived/periods/2026-09.json"))
	assert.NoError(t, r.RequireClean(context.Background()))
}

func TestBooksImport_Confirmation(t *testing.T) {
	r := newTestBooks(t)
	before := head(t, r)
	file := writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "5000.00"))

	_, err := runImport(t, r, "n\n", file)
	assert.EqualError(t, err, "import cancelled")
	assert.Equal(t, before, head(t, r))

	_, err = runImport(t, r, "", "-")
	assert.ErrorContains(t, err, "add --yes")

	out, err := runImport(t, r, "y\n", file)
	require.NoError(t, err)
	assert.Contains(t, out, "Import this invoice? [y/N] ")
}

func TestBooksImport_Stdin(t *testing.T) {
	r := newTestBooks(t)

	_, err := runImport(t, r, invoiceJSON("FV/2026/09/001", "2026-09-30", "5000.00"), "-", "--yes")
	require.NoError(t, err)
	meta, err := r.ReadFile("inputs/sales/2026/FV-2026-09-001.meta.json")
	require.NoError(t, err)
	assert.Contains(t, string(meta), `"source_file": "invoice.pdf"`)
}

// utf16LE is s as Windows PowerShell 5.1 writes it with >: UTF-16LE with its
// byte order mark
func utf16LE(s string) []byte {
	out := []byte{0xFF, 0xFE}
	for _, u := range utf16.Encode([]rune(s)) {
		out = append(out, byte(u), byte(u>>8))
	}
	return out
}

// a JSON file written on Windows: a UTF-8 byte order mark is dropped, UTF-16
// refused with what to do
func TestBooksImport_Encodings(t *testing.T) {
	bom := "\xEF\xBB\xBF"
	r := newTestBooks(t)
	_, err := runImport(t, r, "", writeInvoice(t, bom+invoiceJSON("FV/2026/09/001", "2026-09-30", "5000.00")), "--yes")
	require.NoError(t, err)
	stored, err := r.ReadFile("inputs/sales/2026/FV-2026-09-001.json")
	require.NoError(t, err)
	assert.False(t, strings.HasPrefix(string(stored), bom), "the books keep it without the mark")

	_, err = runImport(t, r, bom+invoiceJSON("FV/2026/09/002", "2026-09-30", "5000.00"), "-", "--yes")
	require.NoError(t, err, "from standard input too")

	path := filepath.Join(t.TempDir(), "fv.json")
	require.NoError(t, os.WriteFile(path, utf16LE(invoiceJSON("FV/2026/09/003", "2026-09-30", "5000.00")), 0o600))
	_, err = runImport(t, r, "", path, "--yes")
	assert.EqualError(t, err, "read "+path+": UTF-16 text: save it as UTF-8 (Windows PowerShell 5.1 writes UTF-16 with >; use | Out-File -Encoding utf8, or PowerShell 7)")
	_, err = runImport(t, r, string(utf16LE(invoiceJSON("FV/2026/09/003", "2026-09-30", "5000.00"))), "-", "--yes")
	assert.ErrorIs(t, err, textfile.ErrUTF16)
}

func TestBooksImport_Rules(t *testing.T) {
	r := newTestBooks(t)
	original := invoiceJSON("FV/2026/09/001", "2026-09-30", "5000.00")
	_, err := runImport(t, r, "", writeInvoice(t, original), "--yes")
	require.NoError(t, err)
	before := head(t, r)

	t.Run("same document again is a no-op", func(t *testing.T) {
		out, err := runImport(t, r, "", writeInvoice(t, original), "--yes")
		require.NoError(t, err)
		assert.Contains(t, out, "already imported: this document is invoice FV/2026/09/001")
		assert.Equal(t, before, head(t, r))
	})

	t.Run("same number, other document", func(t *testing.T) {
		_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "4800.00")), "--yes")
		assert.ErrorContains(t, err, "use --replace FV/2026/09/001 --reason")
	})

	t.Run("invalid document leaves no commit", func(t *testing.T) {
		bad := strings.Replace(original, `"net_total": "5000.00"`, `"net_total": "1.00"`, 1)
		_, err := runImport(t, r, "", writeInvoice(t, bad), "--yes")
		assert.ErrorContains(t, err, "does not match the items")
		assert.Equal(t, before, head(t, r))
	})

	t.Run("someone else's invoice", func(t *testing.T) {
		other := strings.Replace(invoiceJSON("FV/X/1", "2026-09-30", "1.00"), "5555555555", "1234563218", 1)
		_, err := runImport(t, r, "", writeInvoice(t, other), "--yes")
		assert.ErrorContains(t, err, "is not your NIP")
	})

	t.Run("replace needs a reason", func(t *testing.T) {
		_, err := runImport(t, r, "", "unused", "--replace", "FV/2026/09/001")
		assert.EqualError(t, err, "--replace needs --reason")
	})

	t.Run("replace unknown invoice", func(t *testing.T) {
		_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/9", "2026-09-30", "1.00")), "--yes", "--replace", "FV/8", "--reason", "x")
		assert.ErrorContains(t, err, "--replace FV/8: no such invoice")
	})

	t.Run("dirty tree is refused", func(t *testing.T) {
		require.NoError(t, r.WriteFile("notes.txt", []byte("x")))
		defer r.RemoveFile("notes.txt")
		_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/002", "2026-09-30", "1.00")), "--yes")
		assert.ErrorContains(t, err, "uncommitted changes: notes.txt")
	})
}

func TestBooksImport_Replace(t *testing.T) {
	r := newTestBooks(t)
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "5000.00")), "--yes", "--ksef-number", "K-1")
	require.NoError(t, err)

	_, err = runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/01", "2026-09-30", "4800.00")), "--yes",
		"--replace", "FV/2026/09/001", "--reason", "number and amount misread")
	require.NoError(t, err)

	assert.False(t, r.Exists("inputs/sales/2026/FV-2026-09-001.json"))
	assert.False(t, r.Exists(books.KSeFPath("FV/2026/09/001")), "the KSeF number belonged to the old number")
	meta, err := r.ReadFile("inputs/sales/2026/FV-2026-09-01.meta.json")
	require.NoError(t, err)
	assert.Contains(t, string(meta), `"replaces": "FV/2026/09/001"`)
	assert.Equal(t, "books: import FV/2026/09/01 replacing FV/2026/09/001\n\nReason: number and amount misread", lastCommitMessage(t, r))
}

func TestBooksInputCommands(t *testing.T) {
	r := newTestBooks(t)
	ctx := context.Background()
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "5000.00")), "--yes")
	require.NoError(t, err)
	s, out, _ := testStreams("")

	ksef := &booksSetKSeFOptions{invoice: "FV/2026/09/001", ksefNumber: "K-1"}
	require.NoError(t, ksef.run(ctx, r, s))
	assert.Equal(t, "books: set-ksef FV/2026/09/001 K-1", lastCommitMessage(t, r))

	again := &booksSetKSeFOptions{invoice: "FV/2026/09/001", ksefNumber: "K-2"}
	assert.ErrorContains(t, again.run(ctx, r, s), "already has KSeF number K-1; to replace it add --reason")
	assert.ErrorContains(t, (&booksSetKSeFOptions{invoice: "FV/404", ksefNumber: "K"}).run(ctx, r, s), "FV/404 is not in the books")

	pay := &booksPayOptions{}
	parseOpts(t, pay, "--date", "2026-10-14", "--amount", "2000")
	pay.invoice = "FV/2026/09/001"
	require.NoError(t, pay.run(ctx, r, s))
	require.NoError(t, pay.run(ctx, r, s))
	assert.True(t, r.Exists("inputs/payments/2026/2026-10-14_FV-2026-09-001_02.json"), "a second payment the same day gets the next seq")
	assert.Equal(t, "books: pay FV/2026/09/001 2000.00 EUR on 2026-10-14", lastCommitMessage(t, r))

	zus := &booksZUSPaidOptions{}
	parseOpts(t, zus, "--date", "2026-10-18", "--for", "2026-10", "--social", "1788.29", "--labour-fund", "138.47", "--health", "483.95")
	require.NoError(t, zus.run(ctx, r, s))
	assert.ErrorContains(t, zus.run(ctx, r, s), "a ZUS payment for 2026-10 on 2026-10-18 is already recorded")

	correct := &booksCorrectOptions{invoice: "FV/2026/09/001"}
	parseOpts(t, correct, "--period", "2026-09", "--target", "original", "--reason", "x")
	assert.ErrorContains(t, correct.run(ctx, r, s), "2026-09 is not closed")

	assert.Contains(t, out.String(), "✓ zus-paid 2026-10-18 for 2026-10")
	assert.NoError(t, r.RequireClean(ctx))
}

func TestOpenBooks_NotBooks(t *testing.T) {
	t.Chdir(t.TempDir())
	cwd, err := filepath.Abs(".")
	require.NoError(t, err)

	_, err = openBooks()
	assert.EqualError(t, err, cwd+" (current directory) is not a books directory: cd into your books, or use --books-dir or AGA_BOOKS_DIR")
	assert.ErrorIs(t, err, repo.ErrNotBooks)

	t.Setenv(booksDirEnv, filepath.Join(cwd, "nope"))
	_, err = openBooks()
	assert.EqualError(t, err, filepath.Join(cwd, "nope")+" (AGA_BOOKS_DIR) is not a books directory: cd into your books, or use --books-dir or AGA_BOOKS_DIR")
}

func TestOpenBooks_Lookup(t *testing.T) {
	r := newTestBooks(t)
	other := newTestBooks(t)
	t.Setenv(booksDirEnv, "")

	t.Chdir(r.Dir())
	opened, err := openBooks()
	require.NoError(t, err)
	assert.Equal(t, r.Dir(), opened.Dir(), "the current directory")

	t.Setenv(booksDirEnv, other.Dir())
	opened, err = openBooks()
	require.NoError(t, err)
	assert.Equal(t, other.Dir(), opened.Dir(), "AGA_BOOKS_DIR wins over the current directory")

	old := booksDirFlag
	t.Cleanup(func() { booksDirFlag = old })
	booksDirFlag = r.Dir()
	t.Chdir(t.TempDir())
	opened, err = openBooks()
	require.NoError(t, err)
	assert.Equal(t, r.Dir(), opened.Dir(), "--books-dir wins over AGA_BOOKS_DIR")
}

// fakeNBP serves table A rates for every business day: day D of a month has
// rate 4.2000 + D/10000, so 2026-09-29 is 4.2029
func fakeNBP(t *testing.T) *nbp.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		from, err1 := books.ParseDate(parts[len(parts)-2])
		to, err2 := books.ParseDate(parts[len(parts)-1])
		if err1 != nil || err2 != nil {
			http.Error(w, "bad range", http.StatusBadRequest)
			return
		}
		var rates []string
		for d := from; !d.After(to); d = d.AddDays(1) {
			if wd := d.Time().Weekday(); wd == time.Saturday || wd == time.Sunday {
				continue
			}
			rates = append(rates, fmt.Sprintf(`{"no":"%d/A/NBP/2026","effectiveDate":"%s","mid":%s}`,
				d.Time().YearDay(), d, decimal.RequireFromString("4.2").Add(decimal.New(int64(d.Time().Day()), -4)).String()))
		}
		if len(rates) == 0 {
			http.Error(w, "404 NotFound - Brak danych", http.StatusNotFound)
			return
		}
		// the asked currency, at EUR's made-up rates
		fmt.Fprintf(w, `{"table":"A","code":"%s","rates":[%s]}`, strings.ToUpper(parts[len(parts)-3]), strings.Join(rates, ","))
	}))
	t.Cleanup(srv.Close)
	return &nbp.Client{BaseURL: srv.URL, HTTP: srv.Client()}
}

// septemberBooks has the September invoice with its KSeF number, its rate and
// an October ZUS payment, ready to close September
func septemberBooks(t *testing.T) *repo.Repo {
	t.Helper()
	r := newTestBooks(t)
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "5000.00")), "--yes", "--ksef-number", "K-1")
	require.NoError(t, err)
	s, _, _ := testStreams("")
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(context.Background(), r, s))
	return r
}

func TestBooksFXFetch(t *testing.T) {
	r := newTestBooks(t)
	ctx := context.Background()
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "5000.00")), "--yes")
	require.NoError(t, err)

	o := &booksFXFetchOptions{client: fakeNBP(t)}
	s, out, _ := testStreams("")
	require.NoError(t, o.run(ctx, r, s))

	assert.Contains(t, out.String(), "EUR rate of 2026-09-29: 4.2029 (table 272/A/NBP/2026)\n", "the date of the rate used, no range")
	assert.NotContains(t, out.String(), "2026-09-20", "the days asked for stay out of the output")
	assert.Equal(t, "books: fx-fetch EUR 2026-09-29", lastCommitMessage(t, r))
	assert.NotContains(t, out.String(), "problem(s)", "the rate was the only thing missing")

	// only the rate used is kept: NBP answered seven tables for the ten days
	data, err := r.ReadFile("inputs/fx/nbp/EUR/2026-09-29_2026-09-29.json")
	require.NoError(t, err)
	stored, err := books.Decode[books.FXRates](data)
	require.NoError(t, err)
	require.Len(t, stored.Rates, 1)
	assert.Equal(t, "2026-09-29", stored.Rates[0].EffectiveDate.String())
	assert.False(t, r.Exists("inputs/fx/nbp/EUR/2026-09-20_2026-09-29.json"), "the whole window is not stored")

	s, out, _ = testStreams("")
	require.NoError(t, o.run(ctx, r, s))
	assert.Equal(t, "All needed rates are stored.\n", out.String())
}

func TestBooksFXFetch_WeekendKeepsOneRate(t *testing.T) {
	ctx := context.Background()
	r := newTestBooks(t)
	for _, inv := range []string{invoiceJSON("FV/1", "2026-10-03", "1.00"), invoiceJSON("FV/2", "2026-10-04", "1.00")} {
		_, err := runImport(t, r, "", writeInvoice(t, inv), "--yes")
		require.NoError(t, err)
	}

	o := &booksFXFetchOptions{client: fakeNBP(t)}
	s, out, _ := testStreams("")
	require.NoError(t, o.run(ctx, r, s))

	// Saturday and Sunday both use Friday's table: Sunday's part, covering
	// Friday and Saturday, settles Saturday too
	assert.Equal(t, 1, strings.Count(out.String(), "EUR rate of 2026-10-02:"), out.String())
	assert.True(t, r.Exists("inputs/fx/nbp/EUR/2026-10-02_2026-10-03.json"))
	assert.False(t, r.Exists("inputs/fx/nbp/EUR/2026-10-02_2026-10-02.json"), "Saturday needs no file of its own")
	assert.Equal(t, "books: fx-fetch EUR 2026-10-02", lastCommitMessage(t, r))
}

func TestMissingFXRanges(t *testing.T) {
	r := newTestBooks(t)
	for _, inv := range []string{invoiceJSON("FV/1", "2026-09-30", "1.00"), invoiceJSON("FV/2", "2026-10-02", "1.00"), invoiceJSON("FV/3", "2026-10-31", "1.00")} {
		_, err := runImport(t, r, "", writeInvoice(t, inv), "--yes")
		require.NoError(t, err)
	}
	state, err := loadBooks(r)
	require.NoError(t, err)

	// FV/3 is issued on 2026-10-06, before its services end on 2026-10-31:
	// its VAT takes the rate before its issue date (art. 31a ust. 2), its PIT
	// the rate before the services' end, not published yet
	ranges, skipped := missingFXRanges(state, books.NewDate(2026, 10, 6))
	require.Len(t, ranges, 1, "overlapping windows merge; October 31 is not published yet")
	assert.Equal(t, "2026-09-20", ranges[0].period.From.String())
	assert.Equal(t, "2026-10-05", ranges[0].period.To.String())
	require.Len(t, ranges[0].refs, 3)
	assert.Equal(t, "2026-10-06", ranges[0].refs[0].String(), "the dates the request serves, latest first")
	assert.Equal(t, "2026-10-02", ranges[0].refs[1].String())
	assert.Equal(t, "2026-09-30", ranges[0].refs[2].String())
	assert.Equal(t, []string{"EUR rate for 2026-10-31"}, skipped)
}

func TestBooksPeriodShow(t *testing.T) {
	r := septemberBooks(t)

	o := &booksPeriodShowOptions{}
	s, out, _ := testStreams("")
	require.NoError(t, o.run(r, "", s))
	assert.Contains(t, out.String(), "2026-09 (open)")
	assert.Contains(t, out.String(), "P_11 21015")

	o.json = true
	s, out, _ = testStreams("")
	require.NoError(t, o.run(r, "2026-09", s))
	state, err := loadBooks(r)
	require.NoError(t, err)
	live, err := state.export("2026-09")
	require.NoError(t, err)
	want, err := books.MarshalExport(live)
	require.NoError(t, err)
	assert.Equal(t, string(want), out.String(), "the export's bytes, as they are")
	export, err := books.DecodeSnapshot([]byte(strings.Replace(out.String(), `"status": "open"`, `"status": "closed"`, 1)))
	require.NoError(t, err)
	assert.Equal(t, "21014.50", export.Register[0].Amount.StringFixed(2))

	assert.ErrorContains(t, o.run(r, "2026/09", s), "invalid month")
}

func TestBooksPeriodCloseAndCorrect(t *testing.T) {
	r := septemberBooks(t)
	ctx := context.Background()
	s, out, _ := testStreams("")

	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))
	assert.True(t, r.Exists("periods/2026-09.json"))
	exists, err := r.TagExists(ctx, "period/2026-09")
	require.NoError(t, err)
	assert.True(t, exists)
	assert.False(t, r.Exists("derived/periods/2026-09.json"), "a closed month leaves derived/")
	assert.Contains(t, out.String(), "tagged period/2026-09")

	assert.ErrorContains(t, closeBooksPeriod(ctx, r, "2026-09", s), "cannot close 2026-09")

	// the September invoice turns out to be 4800 EUR
	_, err = runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "4800.00")), "--yes",
		"--replace", "FV/2026/09/001", "--reason", "amount misread")
	require.NoError(t, err)

	show := &booksPeriodShowOptions{}
	s, out, _ = testStreams("")
	require.NoError(t, show.run(r, "2026-09", s))
	assert.Contains(t, out.String(), "2026-09 (closed)", "a closed month shows its snapshot")

	amend := &booksPeriodAmendOptions{reason: "korekta filed"}
	assert.ErrorContains(t, amend.run(ctx, r, "2026-09", s), "record a correction decision first")

	correct := &booksCorrectOptions{invoice: "FV/2026/09/001"}
	parseOpts(t, correct, "--period", "2026-09", "--target", "original", "--reason", "amount misread")
	require.NoError(t, correct.run(ctx, r, s))

	s, out, _ = testStreams("")
	require.NoError(t, amend.run(ctx, r, "2026-09", s))
	assert.True(t, r.Exists("periods/2026-09.v2.json"))
	assert.Contains(t, out.String(), "tagged period/2026-09-v2")
	assert.Contains(t, out.String(), "corrections recorded for: FV/2026/09/001")

	s, out, _ = testStreams("")
	require.NoError(t, verifyBooks(ctx, r, s))
	assert.Equal(t, "✓ books verify\n", out.String())
}

// a hand-made tag of another case: on a case-insensitive disk (macOS,
// Windows) one file answers for Period/2026-09 and period/2026-09, so the
// close refuses before it writes rather than commit a close it cannot tag
func TestBooksPeriodClose_TagOfAnotherCase(t *testing.T) {
	r := septemberBooks(t)
	ctx := context.Background()
	out, err := exec.Command("git", "-C", r.Dir(), "tag", "Period/2026-09").CombinedOutput()
	require.NoError(t, err, string(out))
	_, statErr := os.Stat(filepath.Join(r.Dir(), ".git", "head"))
	before := head(t, r)

	s, _, _ := testStreams("")
	err = closeBooksPeriod(ctx, r, "2026-09", s)
	if statErr != nil {
		// a case-sensitive disk holds both tags
		require.NoError(t, err)
		return
	}
	assert.ErrorContains(t, err, "tag period/2026-09 already exists")
	assert.Equal(t, before, head(t, r), "nothing committed")
	assert.False(t, r.Exists("periods/2026-09.json"))
	require.NoError(t, r.RequireClean(ctx))
}

func TestBooksVerify_DetectsHandEditedDerived(t *testing.T) {
	r := septemberBooks(t)
	ctx := context.Background()
	require.NoError(t, r.WriteFile("derived/register/2026.csv", []byte("lp\n")))

	s, out, _ := testStreams("")
	assert.EqualError(t, verifyBooks(ctx, r, s), "books do not verify")
	assert.Contains(t, out.String(), "derived file derived/register/2026.csv: changed")
}

func TestBooksVerify_ReportsDataChange(t *testing.T) {
	r := septemberBooks(t)
	ctx := context.Background()
	s, _, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "4800.00")), "--yes",
		"--replace", "FV/2026/09/001", "--reason", "amount misread")
	require.NoError(t, err)

	s, out, _ := testStreams("")
	require.NoError(t, verifyBooks(ctx, r, s), "a data change is reported, not a failure")
	assert.Contains(t, out.String(), "2026-09 differs from its snapshot: data change")
	assert.NotContains(t, out.String(), "logic change")
}

func TestBooksVerify_ReportsClosedZUSChange(t *testing.T) {
	r := septemberBooks(t)
	ctx := context.Background()
	s, _, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))

	// a hand-written record drops sickness insurance from the closed September on
	require.NoError(t, r.WriteFile("inputs/zus-status/2026-09.json",
		[]byte(`{"schema":"zus-status/v1","from":"2026-09","type":"full"}`)))
	require.NoError(t, (&booksReplayOptions{reason: "no sickness"}).run(ctx, r, s))

	s, out, _ := testStreams("")
	require.NoError(t, verifyBooks(ctx, r, s), "reported, not a failure")
	assert.Contains(t, out.String(), "ZUS 2026-09: closed with full (social 1788.29")
	assert.Contains(t, out.String(), "aga books period amend 2026-09")
}

func TestBooksReplay(t *testing.T) {
	r := septemberBooks(t)
	ctx := context.Background()
	o := &booksReplayOptions{}

	s, out, _ := testStreams("")
	require.NoError(t, o.run(ctx, r, s))
	assert.Equal(t, "Books are up to date.\n", out.String())

	settings, err := r.ReadFile(books.SettingsFile)
	require.NoError(t, err)
	require.NoError(t, r.WriteFile(books.SettingsFile, []byte(strings.Replace(string(settings), `"0.12"`, `"0.085"`, 1))))
	assert.ErrorContains(t, o.run(ctx, r, s), "inputs changed (inputs/settings.json); add --reason")

	o.reason = "ryczałt rate 8.5%, per accountant"
	require.NoError(t, o.run(ctx, r, s))
	assert.Equal(t, "books: replay\n\nReason: ryczałt rate 8.5%, per accountant", lastCommitMessage(t, r))
	derived, err := r.ReadFile("derived/periods/2026-09.json")
	require.NoError(t, err)
	assert.Contains(t, string(derived), `"rate": "0.12"`, "an imported invoice keeps its rate; books set-rate changes it")
	assert.NotContains(t, string(derived), `"rate": "0.085"`)
}

func TestBooksPeriod_TypoIsUnknownCommand(t *testing.T) {
	rootCmd.SetArgs([]string{"books", "period", "clsoe", "2026-09"})
	t.Cleanup(func() { rootCmd.SetArgs(nil) })
	_, err := rootCmd.ExecuteC()
	assert.EqualError(t, err, `unknown command "clsoe" for "aga books period"`)
}

func TestBooksInit_Start(t *testing.T) {
	r := newTestBooksWith(t, "--start", "2026-01")

	opening, err := r.ReadFile(books.OpeningFile)
	require.NoError(t, err)
	assert.Contains(t, string(opening), `"start": "2026-01"`)
	settings, err := r.ReadFile(books.SettingsFile)
	require.NoError(t, err)
	assert.Contains(t, string(settings), `"from": "2026-01"`, "settings default to the books start")

	out, err := exec.Command("git", "-C", r.Dir(), "show", "--name-only", "--format=", "HEAD~1").Output()
	require.NoError(t, err)
	assert.Contains(t, string(out), "inputs/opening.json", "opening is part of the first commit")
}

func TestBooksInit_StartValidation(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{"carry with a January start", []string{"--start", "2026-01", "--pit-carry", "100"}, "a January start carries nothing over"},
		{"balances without a start", []string{"--ytd-revenue", "1000"}, "need --start"},
		{"from with a start", []string{"--start", "2026-01", "--from", "2026-03"}, "--from is for books without --start: for the ZUS status of the month before --start give --prev-month-zus"},
		{"from equal to the start", []string{"--start", "2026-01", "--from", "2026-01"}, "when --from is --start, leave it out"},
		{"month before without a start", []string{"--prev-month-zus"}, "--prev-month-zus is for books with --start"},
		{"month before with a business start", []string{"--start", "2026-04", "--prev-month-zus", "--business-start", "2025-05-12"}, "--business-start already sets where the ZUS status begins; leave out --prev-month-zus"},
		{"bad carry", []string{"--start", "2026-07", "--pit-carry", "x"}, "invalid --pit-carry"},
		{"VAT carry without a start", []string{"--vat-carry-in", "500"}, "the --ytd-* and --prev-year-* flags need --start"},
		{"VAT carry in grosze", []string{"--start", "2026-07", "--vat-carry-in", "500.50"}, "invalid --vat-carry-in"},
		{"negative VAT carry", []string{"--start", "2026-07", "--vat-carry-in", "-5"}, "vat_carry_in cannot be negative"},
		{"domestic sales without a start", []string{"--domestic-sales-ytd", "1000"}, "--domestic-sales-ytd and the --ytd-* and --prev-year-* flags need --start"},
		{"bad domestic sales", []string{"--start", "2026-07", "--domestic-sales-ytd", "x"}, "invalid --domestic-sales-ytd"},
		{"last year's figure without a start", []string{"--prev-year-revenue-after-social", "230000"}, "the --ytd-* and --prev-year-* flags need --start"},
		{"bad last year's figure", []string{"--start", "2026-01", "--prev-year-revenue-after-social", "x"}, "invalid --prev-year-revenue-after-social"},
		{"negative last year's figure", []string{"--start", "2026-01", "--prev-year-revenue-after-social", "-1"}, "cannot be negative"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			o := &booksInitOptions{}
			parseOpts(t, o, append([]string{"--nip", "5555555555"}, tt.args...)...)
			_, err := o.parse()
			assert.ErrorContains(t, err, tt.wantErr)
		})
	}

	// the pair it replaced is gone
	for _, flag := range []string{"--prev-year-revenue", "--prev-year-social-paid"} {
		cmd := newBooksInitCmd()
		assert.ErrorContains(t, cmd.ParseFlags([]string{flag, "1"}), "unknown flag: "+flag, flag)
	}
	o := &booksInitOptions{}
	parseOpts(t, o, "--nip", "5555555555", "--start", "2026-01", "--prev-year-revenue-after-social", "0")
	in, err := o.parse()
	require.NoError(t, err)
	assert.Equal(t, "0.00", in.opening.PrevYearRevenueAfterSocial.StringFixed(2), "0 is a figure given")

	o = &booksInitOptions{}
	parseOpts(t, o, "--nip", "5555555555", "--start", "2026-07", "--register-last-lp", "14", "--ytd-revenue", "126000", "--pit-carry", "0")
	in, err = o.parse()
	require.NoError(t, err)
	assert.Equal(t, 14, in.opening.RegisterLastLP)

	o = &booksInitOptions{}
	parseOpts(t, o, "--nip", "5555555555", "--start", "2026-01", "--vat-carry-in", "500")
	in, err = o.parse()
	require.NoError(t, err, "a VAT surplus carries into January")
	assert.Equal(t, "500", in.opening.VATCarryIn.StringFixed(0))

	o = &booksInitOptions{}
	parseOpts(t, o, "--nip", "5555555555", "--start", "2026-07", "--domestic-sales-ytd", "120000.50")
	in, err = o.parse()
	require.NoError(t, err)
	require.NotNil(t, in.opening.DomesticSalesYTD, "the art. 113 count before the books")
	assert.Equal(t, "120000.50", in.opening.DomesticSalesYTD.StringFixed(2))
}

func TestBooksStart_ImportNoteAndPeriodGuard(t *testing.T) {
	r := newTestBooksWith(t, "--start", "2026-10")

	out, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "5000.00")), "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "Note: revenue date 2026-09-30 is before the books start (2026-10)")

	show := &booksPeriodShowOptions{}
	s, _, _ := testStreams("")
	assert.EqualError(t, show.run(r, "2026-08", s), "2026-08 is before the books start 2026-10")
}

func TestBooksAdjust(t *testing.T) {
	r := newTestBooksWith(t, "--start", "2026-10")
	ctx := context.Background()
	s, out, _ := testStreams("")

	adjust := func(args ...string) error {
		o := &booksAdjustOptions{}
		parseOpts(t, o, args...)
		return o.run(ctx, r, s)
	}

	require.NoError(t, adjust("--date", "2026-10-15", "--document", "FV/2026/08/003", "--amount", "-120", "--reason", "korekta of August"))
	assert.Equal(t, "books: adjust FV/2026/08/003 -120.00 on 2026-10-15\n\nReason: korekta of August", lastCommitMessage(t, r))
	assert.Contains(t, out.String(), "✓ adjust")
	register, err := r.ReadFile("derived/register/2026.csv")
	require.NoError(t, err)
	assert.Contains(t, string(register), "1,2026-10-15,2026-10-15,FV/2026/08/003,0.12,-120.00,korekta of August")

	assert.ErrorContains(t, adjust("--date", "2026-10-15", "--document", "FV/2026/08/003", "--amount", "-1", "--reason", "x"), "already exists")
	assert.EqualError(t, adjust("--date", "2026-09-30", "--document", "X", "--amount", "1", "--reason", "x"), "2026-09-30 is before the books start 2026-10")

	booksToday = func() books.Date { return books.NewDate(2026, 11, 2) } // October has ended
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-10", s))
	assert.EqualError(t, adjust("--date", "2026-10-20", "--document", "Y", "--amount", "1", "--reason", "x"), "2026-10 is closed; date the line in an open month")
}

func TestBooksPeriodShow_MonthBeforeTheStart(t *testing.T) {
	r := newTestBooksWith(t, "--start", "2026-01", "--prev-month-zus", "--prev-year-revenue-after-social", "230000")
	require.NoError(t, r.WriteFile(books.ParamsPath(2025), []byte(strings.Replace(testParamsJSON, `"year":2026`, `"year":2025`, 1))))
	s, _, _ := testStreams("")
	require.NoError(t, commitBooks(context.Background(), r, s, "params 2025", ""))

	opening, err := r.ReadFile(books.OpeningFile)
	require.NoError(t, err)
	assert.Contains(t, string(opening), `"prev_year_revenue_after_social": "230000.00"`)
	assert.NotContains(t, string(opening), `"prev_year_revenue":`)
	settings, err := r.ReadFile(books.SettingsFile)
	require.NoError(t, err)
	assert.Contains(t, string(settings), `"from": "2026-01"`, "the settings start with the books")
	_, err = r.ReadFile(books.ZUSStatusPath(books.NewMonth(2025, time.December)))
	require.NoError(t, err, "the ZUS status starts the month before")
	_, err = r.ReadFile(books.HealthModePath(2025))
	require.NoError(t, err, "December's health contribution needs 2025's mode")

	show := &booksPeriodShowOptions{}
	s, out, _ := testStreams("")
	require.NoError(t, show.run(r, "2025-12", s))
	assert.Contains(t, out.String(), "2025-12 (before the books start: ZUS DRA only)\n")
	assert.Contains(t, out.String(), "ZUS DRA 2025-12 (due 2026-01-20)\n")
	assert.NotContains(t, out.String(), "JPK_V7M")

	jsonShow := &booksPeriodShowOptions{json: true}
	s, out, _ = testStreams("")
	require.NoError(t, jsonShow.run(r, "2025-12", s))
	assert.Contains(t, out.String(), `"status": "before_start"`)
	assert.Contains(t, out.String(), `"basis": "230000.00"`)

	assert.EqualError(t, show.run(r, "2025-11", s), "2025-11 is before the books start 2026-01")

	out2, err := runVerify(t, r)
	require.NoError(t, err, out2)
}

func TestBooksHealthMode(t *testing.T) {
	r := newTestBooksWith(t, "--from", "2026-01")
	assert.True(t, r.Exists(books.HealthModePath(2026)), "books init --health-mode records the first year")

	run := func(year string, args ...string) (string, error) {
		o := &booksHealthModeOptions{}
		parseOpts(t, o, args...)
		o.year = year
		s, out, _ := testStreams("")
		err := o.run(context.Background(), r, s)
		return out.String(), err
	}
	out, err := run("2026", "--mode", "current-year")
	require.NoError(t, err)
	assert.Contains(t, out, "2026 already has health mode current_year")
	_, err = run("2026", "--mode", "previous-year")
	assert.EqualError(t, err, "2026 already has health mode current_year; to change it add --reason")
	_, err = run("2027", "--mode", "yearly")
	assert.EqualError(t, err, `health mode "yearly" is not current-year or previous-year`)

	_, err = run("2027", "--mode", "previous-year")
	require.NoError(t, err)
	assert.Equal(t, "books: health-mode 2027 previous_year", lastCommitMessage(t, r))
	data, err := r.ReadFile(books.HealthModePath(2027))
	require.NoError(t, err)
	assert.Contains(t, string(data), `"mode": "previous_year"`)

	_, err = run("2026", "--mode", "previous-year", "--reason", "declared so in the January DRA")
	require.NoError(t, err)
	assert.Equal(t, "books: health-mode 2026 previous_year\n\nReason: declared so in the January DRA", lastCommitMessage(t, r))
}

func TestBooksInit_HealthModeForEveryFirstYear(t *testing.T) {
	o := &booksInitOptions{}
	parseOpts(t, o, "--nip", "5555555555", "--start", "2026-01", "--prev-month-zus", "--health-mode", "current-year",
		"--prev-year-revenue-after-social", "230000")
	in, err := o.parse()
	require.NoError(t, err)
	require.Len(t, in.healthModes, 2)
	assert.Equal(t, "2025 2026", strconv.Itoa(in.healthModes[0].Year)+" "+strconv.Itoa(in.healthModes[1].Year))
	assert.Equal(t, "230000.00", in.opening.PrevYearRevenueAfterSocial.StringFixed(2))
	assert.Nil(t, in.opening.PrevYearRevenue)
	assert.Nil(t, in.healthDeclared)

	// the whole of 2025, December included: a record of its own
	o = &booksInitOptions{}
	parseOpts(t, o, "--nip", "5555555555", "--start", "2026-01", "--prev-month-zus", "--prev-year-health-declared", "9233.16")
	in, err = o.parse()
	require.NoError(t, err)
	require.NotNil(t, in.healthDeclared)
	assert.Equal(t, "2025 9233.16", strconv.Itoa(in.healthDeclared.Year)+" "+in.healthDeclared.Amount.StringFixed(2))

	// January to November is refused, with or without the revenue
	for _, extra := range [][]string{nil, {"--prev-year-revenue-after-social", "230000"}} {
		o = &booksInitOptions{}
		parseOpts(t, o, append([]string{"--nip", "5555555555", "--start", "2026-01", "--prev-month-zus", "--prev-year-health-declared", "8463.73"}, extra...)...)
		_, err = o.parse()
		assert.ErrorContains(t, err, "--prev-year-health-declared: invalid input:\n  health contributions declared for 2025: 8463.73 is the health contributions of 11 months of 2025, and the year has 12")
	}

	o = &booksInitOptions{}
	parseOpts(t, o, "--nip", "5555555555", "--start", "2026-01", "--prev-year-health-declared", "-1")
	_, err = o.parse()
	assert.ErrorContains(t, err, "cannot be negative")
	o = &booksInitOptions{}
	parseOpts(t, o, "--nip", "5555555555", "--prev-year-health-declared", "100")
	_, err = o.parse()
	assert.ErrorContains(t, err, "the --ytd-* and --prev-year-* flags need --start")

	// a May start writes April's DRA, settling 2025, only with the month
	// before computed
	o = &booksInitOptions{}
	parseOpts(t, o, "--nip", "5555555555", "--start", "2026-05", "--prev-month-zus", "--prev-year-health-declared", "9233.16")
	in, err = o.parse()
	require.NoError(t, err)
	require.NotNil(t, in.healthDeclared)
	assert.Equal(t, 2025, in.healthDeclared.Year)
	assert.True(t, slices.ContainsFunc(in.params, func(p books.Params) bool { return p.Year == 2025 }), "the 2025 parameters for the settlement")
	o = &booksInitOptions{}
	parseOpts(t, o, "--nip", "5555555555", "--start", "2026-05", "--prev-year-health-declared", "9233.16")
	_, err = o.parse()
	assert.ErrorContains(t, err, "--prev-year-health-declared is for books that write the April DRA of 2026, which settles 2025: a start by April, or in May with --prev-month-zus")

	// a business started in the start year has no 2025
	o = &booksInitOptions{}
	parseOpts(t, o, "--nip", "5555555555", "--zus-type", "start-relief", "--business-start", "2026-02-16", "--start", "2026-02", "--prev-year-health-declared", "9233.16")
	_, err = o.parse()
	assert.ErrorContains(t, err, "--prev-year-health-declared: the business started on 2026-02-16, after 2025")

	o = &booksInitOptions{}
	parseOpts(t, o, "--nip", "5555555555", "--start", "2026-07", "--ytd-revenue", "40000", "--ytd-health-declared", "2903.70")
	in, err = o.parse()
	require.NoError(t, err)
	assert.Equal(t, "2903.70", in.opening.YTDHealthDeclared.StringFixed(2))

	o = &booksInitOptions{}
	parseOpts(t, o, "--nip", "5555555555", "--start", "2026-01", "--ytd-health-declared", "100")
	_, err = o.parse()
	assert.ErrorContains(t, err, "a January start carries nothing over")

	o = &booksInitOptions{}
	parseOpts(t, o, "--nip", "5555555555", "--health-mode", "monthly")
	_, err = o.parse()
	assert.EqualError(t, err, `health mode "monthly" is not current-year or previous-year`)
}

func TestBooksZUSPaid_AsExpected(t *testing.T) {
	r := newTestBooks(t)
	ctx := context.Background()
	run := func(args ...string) (string, error) {
		o := &booksZUSPaidOptions{}
		parseOpts(t, o, args...)
		s, out, _ := testStreams("")
		err := o.run(ctx, r, s)
		return out.String(), err
	}
	payment := func(date string) books.ZUSPayment {
		d, err := books.ParseDate(date)
		require.NoError(t, err)
		data, err := r.ReadFile(books.ZUSPath(d))
		require.NoError(t, err)
		z, err := books.Decode[books.ZUSPayment](data)
		require.NoError(t, err)
		return z
	}

	// a short health payment, then the rest
	_, err := run("--date", "2026-10-10", "--for", "2026-09", "--social", "1788.29", "--labour-fund", "138.47", "--health", "432.54")
	require.NoError(t, err)
	out, err := run("--date", "2026-10-15", "--for", "2026-09", "--as-expected")
	require.NoError(t, err)
	assert.Contains(t, out, "recorded for 2026-09: social 0.00, Fundusz Pracy 0.00, health 51.41\n")
	assert.Contains(t, out, "the rest of the DRA: expected social 1788.29, Fundusz Pracy 138.47, health 483.95; recorded before social 1788.29, Fundusz Pracy 138.47, health 432.54\n")
	assert.Equal(t, "51.41", payment("2026-10-15").Health.StringFixed(2), "the amount is written into the payment")

	_, err = run("--date", "2026-10-16", "--for", "2026-09", "--as-expected")
	assert.EqualError(t, err, "the DRA for 2026-09 is already recorded in full (social 1788.29, Fundusz Pracy 138.47, health 483.95)")

	// nothing recorded yet: the whole DRA
	out, err = run("--date", "2026-11-15", "--for", "2026-10", "--as-expected")
	require.NoError(t, err)
	assert.Contains(t, out, "recorded for 2026-10: social 1788.29, Fundusz Pracy 138.47, health 483.95\n")
	assert.NotContains(t, out, "the rest of the DRA")

	_, err = run("--date", "2026-11-16", "--for", "2026-11", "--as-expected", "--health", "1")
	assert.EqualError(t, err, "--as-expected cannot be combined with --social, --labour-fund or --health")
	_, err = run("--date", "2026-11-17", "--for", "2027-01", "--as-expected")
	assert.ErrorContains(t, err, "cannot record 2027-01 as expected: no parameters for 2027")
	_, err = run("--date", "2026-11-15", "--for", "2026-10", "--as-expected")
	assert.ErrorContains(t, err, "a ZUS payment for 2026-10 on 2026-11-15 is already recorded; if you paid again that day")
	// another month the same day: a record of its own
	_, err = run("--date", "2026-11-15", "--for", "2026-11", "--as-expected")
	require.NoError(t, err)
	assert.True(t, r.Exists("inputs/zus/2026/2026-11-15_2026-11.json"))
}

func TestBooksPeriodClose_ZUSPaymentWarnings(t *testing.T) {
	ctx := context.Background()
	closeWith := func(health string) string {
		r := septemberBooks(t)
		s, out, _ := testStreams("")
		if health != "" {
			zus := &booksZUSPaidOptions{}
			parseOpts(t, zus, "--date", "2026-10-15", "--for", "2026-09", "--social", "1788.29", "--labour-fund", "138.47", "--health", health)
			require.NoError(t, zus.run(ctx, r, s))
		}
		require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))
		return out.String()
	}

	assert.Contains(t, closeWith(""), "⚠️  no ZUS payment recorded for 2026-09 yet (expected social 1788.29, Fundusz Pracy 138.47, health 483.95)\n")
	assert.Contains(t, closeWith("493.95"), "⚠️  ZUS 2026-09: recorded 10.00 more health than the DRA expects\n")
	assert.NotContains(t, closeWith("483.95"), "⚠️")
}

func TestBooksEnteredOn(t *testing.T) {
	r := newTestBooks(t)
	booksToday = func() books.Date { return books.NewDate(2026, 10, 20) }
	ctx := context.Background()
	meta := func(number string) books.ImportMeta {
		data, err := r.ReadFile(books.SaleMetaPath(2026, number))
		require.NoError(t, err)
		m, err := books.Decode[books.ImportMeta](data)
		require.NoError(t, err)
		return m
	}

	// imported with the date it entered the earlier register
	_, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "5000.00")), "--yes", "--entered-on", "2026-10-08")
	require.NoError(t, err)
	require.NotNil(t, meta("FV/2026/09/001").EnteredOn)
	assert.Equal(t, "2026-10-08", meta("FV/2026/09/001").EnteredOn.String())

	_, err = runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/002", "2026-09-30", "100.00")), "--yes", "--entered-on", "2026-10-01")
	assert.ErrorContains(t, err, "FV/2026/09/002 entered the register on 2026-10-01, before it was issued on")
	assert.False(t, r.Exists(books.SalePath(2026, "FV/2026/09/002")), "nothing written")

	// set later for an invoice already imported
	_, err = runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/003", "2026-09-30", "100.00")), "--yes")
	require.NoError(t, err)
	s, out, _ := testStreams("")
	set := func(args ...string) error {
		return (&booksSetEnteredOptions{invoice: args[0], date: args[1]}).run(ctx, r, s)
	}
	require.NoError(t, set("FV/2026/09/003", "2026-10-09"))
	assert.Equal(t, "2026-10-09", meta("FV/2026/09/003").EnteredOn.String())
	assert.Equal(t, "books: set-entered FV/2026/09/003 2026-10-09", lastCommitMessage(t, r))
	require.NoError(t, set("FV/2026/09/003", "2026-10-09"))
	assert.Contains(t, out.String(), "FV/2026/09/003 already entered the register on 2026-10-09")

	assert.ErrorContains(t, set("FV/2026/09/003", "2026-10-21"), "after aga imported it on 2026-10-20")
	assert.EqualError(t, set("FV/404", "2026-10-09"), "invoice FV/404 is not in the books")
	assert.NoError(t, r.RequireClean(ctx))
}

func TestBooksInit_JPK(t *testing.T) {
	parse := func(args ...string) (booksInitInput, error) {
		o := &booksInitOptions{}
		parseOpts(t, o, append([]string{"--nip", "5555555555"}, args...)...)
		return o.parse()
	}
	in, err := parse("--first-name", "Jan", "--surname", "Kowalski", "--birth-date", "1985-04-12", "--tax-office", "1471")
	require.NoError(t, err)
	require.NotNil(t, in.settings.JPK)
	assert.Equal(t, "Jan Kowalski 1985-04-12 1471", in.settings.JPK.FirstName+" "+in.settings.JPK.Surname+" "+in.settings.JPK.BirthDate.String()+" "+in.settings.JPK.TaxOfficeCode)
	assert.NoError(t, in.settings.JPK.Check(true))

	in, err = parse("--surname", "Kowalski")
	require.NoError(t, err, "the rest can be added later")
	assert.Equal(t, "Kowalski", in.settings.JPK.Surname)

	in, err = parse()
	require.NoError(t, err)
	assert.Nil(t, in.settings.JPK)

	_, err = parse("--tax-office", "9999")
	assert.EqualError(t, err, "the jpk block of settings.json: tax_office_code 9999 is not a tax office code (kod urzędu skarbowego)")
	_, err = parse("--birth-date", "12.04.1985")
	assert.Error(t, err)
}

func TestBooksPeriodClose_OnlyAfterTheMonthEnds(t *testing.T) {
	r := septemberBooks(t)
	ctx := context.Background()
	s, _, _ := testStreams("")
	head, err := r.HeadCommit(ctx)
	require.NoError(t, err)

	// today 2026-10-06: October has not ended, even before September is closed
	err = closeBooksPeriod(ctx, r, "2026-10", s)
	assert.EqualError(t, err, "cannot close 2026-10: it ends on 2026-10-31; file it and close it from 2026-11-01")
	assert.True(t, errors.Is(err, books.ErrCannotClose))
	assert.False(t, r.Exists("periods/2026-10.json"))

	// the last day of the month is refused, the day after closes it
	booksToday = func() books.Date { return books.NewDate(2026, 9, 30) }
	assert.EqualError(t, closeBooksPeriod(ctx, r, "2026-09", s), "cannot close 2026-09: it ends on 2026-09-30; file it and close it from 2026-10-01")
	after, err := r.HeadCommit(ctx)
	require.NoError(t, err)
	assert.Equal(t, head, after, "nothing committed")

	booksToday = func() books.Date { return books.NewDate(2026, 10, 1) }
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))
	assert.True(t, r.Exists("periods/2026-09.json"))
}

func TestBooksInit_BusinessStartedBeforeTheBooks(t *testing.T) {
	parse := func(args ...string) (booksInitInput, error) {
		o := &booksInitOptions{}
		parseOpts(t, o, append([]string{"--nip", "5555555555"}, args...)...)
		return o.parse()
	}
	years := func(in booksInitInput) (out []int) {
		for _, h := range in.healthModes {
			out = append(out, h.Year)
		}
		return out
	}

	in, err := parse("--zus-type", "preferential", "--business-start", "2025-05-12", "--start", "2026-01", "--health-mode", "current-year")
	require.NoError(t, err)
	assert.Equal(t, "2025-05", in.settings.Periods[0].From.String())
	assert.Equal(t, "2025-05", in.zus.From.String())
	require.NotNil(t, in.zus.BusinessStart)
	assert.Equal(t, "2025-05-12", in.zus.BusinessStart.String())
	assert.Equal(t, "2026-01", in.opening.Start.String())
	assert.Equal(t, []int{2025, 2026}, years(in))

	_, err = parse("--zus-type", "preferential", "--business-start", "2025-05-12", "--start", "2026-01", "--health-mode", "previous-year")
	assert.EqualError(t, err, "--health-mode previous-year needs a full year of business before, but --business-start is 2025-05-12")

	// an older business: modes only from the month before the books, previous-year allowed
	in, err = parse("--zus-type", "full", "--business-start", "2023-03-01", "--start", "2026-01", "--health-mode", "previous-year")
	require.NoError(t, err)
	assert.Equal(t, "2023-03", in.zus.From.String())
	assert.Equal(t, []int{2025, 2026}, years(in))

	in, err = parse("--zus-type", "start-relief", "--business-start", "2025-11-16", "--start", "2026-01")
	require.NoError(t, err, "ulga na start in force when the books start")
	assert.Equal(t, "2025-11", in.zus.From.String())

	in, err = parse("--zus-type", "preferential", "--business-start", "2026-02-10", "--start", "2026-07", "--register-last-lp", "14", "--ytd-revenue", "126000")
	require.NoError(t, err)
	assert.Equal(t, "2026-02", in.zus.From.String())
	assert.Equal(t, "2026-07 14 126000", in.opening.Start.String()+" "+fmt.Sprint(in.opening.RegisterLastLP)+" "+in.opening.YTDRevenue.String(), "the balances are kept")

	_, err = parse("--zus-type", "preferential", "--business-start", "2026-03-01", "--start", "2026-01")
	assert.EqualError(t, err, "the books cannot start before the business (2026-03-01 is after 2026-01)")
	_, err = parse("--zus-type", "preferential", "--business-start", "2026-03-01", "--start", "2026-01", "--from", "2026-03")
	assert.ErrorContains(t, err, "--from is for books without --start", "--from with --start is refused before anything else")
	_, err = parse("--zus-type", "preferential", "--business-start", "2025-05-12", "--start", "2026-01", "--from", "2025-06")
	assert.ErrorContains(t, err, "--from is for books without --start")
	_, err = parse("--zus-type", "preferential", "--business-start", "2025-05-12", "--from", "2025-06")
	assert.EqualError(t, err, "the business started in 2025-05 (--business-start); --from 2025-06 must be that month")
}

func TestBooksLateEntryWarning(t *testing.T) {
	r := newTestBooks(t)
	booksToday = func() books.Date { return books.NewDate(2026, 10, 21) } // September's entries were due on 2026-10-20
	ctx := context.Background()
	imp := func(number, to string, args ...string) string {
		out, err := runImport(t, r, "", writeInvoice(t, invoiceJSON(number, to, "100.00")), append([]string{"--yes"}, args...)...)
		require.NoError(t, err)
		return out
	}
	const late = "FV/2026/09/001 entered the register on 2026-10-21, after 2026-10-20, the deadline for 2026-09 (§ 6)"
	const hint = "aga books set-entered FV/2026/09/001 YYYY-MM-DD"

	out := imp("FV/2026/09/001", "2026-09-30")
	assert.Contains(t, out, late)
	assert.Contains(t, out, hint)

	assert.NotContains(t, imp("FV/2026/09/002", "2026-09-30", "--entered-on", "2026-10-20"), "the deadline for", "the deadline day is on time")

	out = imp("FV/2026/09/003", "2026-09-30", "--entered-on", "2026-10-21")
	assert.Contains(t, out, "FV/2026/09/003 entered the register on 2026-10-21, after 2026-10-20")
	assert.NotContains(t, out, "set-entered", "the date given is the real one")

	// issued after its deadline: no on-time entry was possible
	out = imp("FV/2026/08/001", "2026-08-31")
	assert.Contains(t, out, "FV/2026/08/001 entered the register on 2026-10-21, after 2026-09-20, the deadline for 2026-08 (§ 6)")
	assert.NotContains(t, out, "set-entered")

	// a replacement in an open month resets the entry date
	out, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/09/001", "2026-09-30", "110.00")), "--yes", "--replace", "FV/2026/09/001", "--reason", "amount")
	require.NoError(t, err)
	assert.Contains(t, out, late)
	assert.Contains(t, out, hint)

	// set-entered: late warns, on time and the no-op do not (a line needs its rate)
	s, sout, _ := testStreams("")
	require.NoError(t, (&booksFXFetchOptions{client: fakeNBP(t)}).run(ctx, r, s))
	s, sout, _ = testStreams("")
	require.NoError(t, (&booksSetEnteredOptions{invoice: "FV/2026/09/002", date: "2026-10-21"}).run(ctx, r, s))
	assert.Contains(t, sout.String(), "FV/2026/09/002 entered the register on 2026-10-21, after 2026-10-20")
	s, sout, _ = testStreams("")
	require.NoError(t, (&booksSetEnteredOptions{invoice: "FV/2026/09/001", date: "2026-10-15"}).run(ctx, r, s))
	require.NoError(t, (&booksSetEnteredOptions{invoice: "FV/2026/09/001", date: "2026-10-15"}).run(ctx, r, s))
	assert.NotContains(t, sout.String(), "the deadline for")

	// an invoice imported into a closed month gets no line of its own
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-08", s))
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))
	assert.NotContains(t, imp("FV/2026/09/004", "2026-09-30"), "the deadline for")
}

func TestBooksLateEntryWarning_BeforeTheBooks(t *testing.T) {
	r := newTestBooksWith(t, "--start", "2026-09")
	booksToday = func() books.Date { return books.NewDate(2026, 10, 21) }
	out, err := runImport(t, r, "", writeInvoice(t, invoiceJSON("FV/2026/08/001", "2026-08-31", "100.00")), "--yes")
	require.NoError(t, err)
	assert.Contains(t, out, "before the books start")
	assert.NotContains(t, out, "the deadline for", "no register line")
}

// a JPK_V7M file is what was filed: edited after aga wrote it, the books do
// not verify
func TestBooksVerify_ChecksJPKV7MFiles(t *testing.T) {
	r := septemberBooks(t)
	ctx := context.Background()
	data := []byte("<JPK/>\n")
	sum := sha256.Sum256(data)
	file, record := books.JPKV7MPaths(books.NewMonth(2026, 9), 1)
	require.NoError(t, r.WriteFile(file, data))
	require.NoError(t, r.WriteFile(record, []byte(`{"schema":"jpk-v7m/v1","period":"2026-09","version":1,"purpose":1,"parts":["declaration","ledger"],"status":"generated",`+
		`"written_on":"2026-10-20","created":"2026-10-20T08:00:00Z","structure":"JPK_V7M(3)","sha256":"`+hex.EncodeToString(sum[:])+`",`+
		`"declaration_digest":"d","ledger_digest":"l","gtu":[],"inputs_hash":"h","sales_rows":1,"purchase_rows":0,"p_51":"0","p_62":"0"}`+"\n")))

	s, out, _ := testStreams("")
	require.NoError(t, verifyBooks(ctx, r, s))
	assert.Equal(t, "✓ books verify\n", out.String())

	require.NoError(t, r.WriteFile(file, []byte("<JPK>edited</JPK>\n")))
	s, out, _ = testStreams("")
	assert.EqualError(t, verifyBooks(ctx, r, s), "books do not verify")
	assert.Contains(t, out.String(), "JPK_V7M file jpk/2026/JPK_V7M_2026-09.xml: changed since aga wrote it")

	state, err := loadBooks(r)
	require.NoError(t, err)
	recs := state.ledger.JPKV7M[books.NewMonth(2026, 9)]
	require.Len(t, recs, 1, "loaded with the books")
	assert.Equal(t, books.FilingGenerated, recs[0].Status)
}

func TestBooks_RetiredOpeningCommitsNothing(t *testing.T) {
	r := newTestBooksWith(t, "--start", "2026-01")
	before := head(t, r)
	require.NoError(t, r.WriteFile(books.OpeningFile, []byte(`{"schema":"opening/v1","start":"2026-01","register_last_lp":0,"ytd_revenue":"0.00","pit_carry":"0.00","prev_year_health_declared":"8463.73"}`)))
	s, _, _ := testStreams("")
	err := (&booksReplayOptions{reason: "old books"}).run(context.Background(), r, s)
	assert.ErrorContains(t, err, "holds prev_year_health_declared, which aga no longer reads: make the books again with books init")
	assert.Equal(t, before, head(t, r), "no commit")
}
