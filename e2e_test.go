package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/ksef"
	"github.com/agnieszka-app/aga/internal/ksef/fake"
	"github.com/agnieszka-app/aga/internal/testenv"
)

// TestMain builds the aga binary once for the whole e2e suite, unless
// AGA_BIN points at a prebuilt one. The path is made absolute so it keeps
// working whatever directory a test runs the binary from.
func TestMain(m *testing.M) {
	os.Exit(runE2E(m))
}

func runE2E(m *testing.M) int {
	// never the developer's own books
	os.Unsetenv("AGA_BOOKS_DIR")
	// nor their keychain: KSeF credentials are files in each test's books
	// (.credentials/, which their .gitignore leaves out of git)
	os.Setenv("AGA_INSECURE_STORAGE", "true")
	// no background git maintenance: a detached repack in a books .git races
	// the removal of the test's temp directory ("directory not empty")
	os.Setenv("GIT_CONFIG_COUNT", "1")
	os.Setenv("GIT_CONFIG_KEY_0", "maintenance.auto")
	os.Setenv("GIT_CONFIG_VALUE_0", "false")
	// a whole identity, as a user with one in git has: commits and tags then
	// skip the identity lookup (internal/books/repo tests every identity case)
	os.Setenv("GIT_AUTHOR_NAME", "aga test")
	os.Setenv("GIT_AUTHOR_EMAIL", "test@example.com")
	os.Setenv("GIT_COMMITTER_NAME", "aga test")
	os.Setenv("GIT_COMMITTER_EMAIL", "test@example.com")
	// never the MF white list: a test that needs it starts the fake and sets
	// AGA_WL_URL; any other lookup fails at once on a closed local port
	os.Setenv("AGA_WL_URL", "http://127.0.0.1:9")
	bin := os.Getenv("AGA_BIN")
	if bin == "" {
		buildDir, err := os.MkdirTemp("", "aga-e2e-bin-")
		if err != nil {
			fmt.Fprintf(os.Stderr, "failed to create build dir: %v\n", err)
			return 1
		}
		defer os.RemoveAll(buildDir)

		bin = filepath.Join(buildDir, "aga")
		if runtime.GOOS == "windows" {
			bin += ".exe"
		}
		build := exec.Command("go", "build", "-o", bin, ".")
		if out, err := build.CombinedOutput(); err != nil {
			fmt.Fprintf(os.Stderr, "failed to build aga: %v\n%s", err, out)
			return 1
		}
	}

	abs, err := filepath.Abs(bin)
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to resolve AGA_BIN %q: %v\n", bin, err)
		return 1
	}
	os.Setenv("AGA_BIN", abs)

	// a suite-wide fake HOME backs up isolateHome: a test that forgets it
	// still never touches the developer's real config
	home, err := os.MkdirTemp("", "aga-e2e-home-")
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to create test HOME: %v\n", err)
		return 1
	}
	defer os.RemoveAll(home)
	testenv.SetHomeForSuite(home)
	// assertions are in English whatever the developer's AGA_LANG
	os.Unsetenv("AGA_LANG")
	// and on the real clock: TestE2E_IssueThroughKSeF compares with time.Now
	os.Unsetenv("AGA_TODAY")
	// the assertions show the commands aga suggests in POSIX syntax, which
	// aga writes on Windows for Git Bash; the PowerShell walkthrough clears it
	if runtime.GOOS == "windows" {
		os.Setenv("MSYSTEM", "MINGW64")
	}

	return m.Run()
}

// getAgaBinary returns the absolute path to the aga binary set up by TestMain
func getAgaBinary() string {
	return os.Getenv("AGA_BIN")
}

// isolateHome points HOME at a fresh temp directory for the duration of the
// test, so aga never reads or writes the developer's real config
func isolateHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	testenv.SetHome(t, home)
	return home
}

// aga finds the home directory through USERPROFILE on Windows, HOME elsewhere
func TestIsolateHome_IsTheUserHomeDir(t *testing.T) {
	home := isolateHome(t)
	got, err := os.UserHomeDir()
	if err != nil || got != home {
		t.Fatalf("os.UserHomeDir() = %q, %v; want %q", got, err, home)
	}
}

// fakeNBP serves rates for every weekday of the asked range in the asked
// currency, 4.2000 plus the day of the month in the last digits for EUR
// (4.2029 on the 29th) and 3.2000 plus the day for any other, and the codes
// of table A as NBP had them on 2026-11-20, and returns its URL for
// AGA_NBP_URL
func fakeNBP(t *testing.T) string {
	t.Helper()
	nbp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/exchangerates/tables/A") {
			var rates []string
			for _, c := range strings.Fields("THB USD AUD HKD CAD NZD SGD EUR HUF CHF GBP UAH JPY CZK DKK ISK NOK SEK RON TRY ILS CLP PHP MXN ZAR BRL MYR IDR INR KRW CNY XDR") {
				rates = append(rates, fmt.Sprintf(`{"currency":"%s","code":"%s","mid":1.0}`, c, c))
			}
			fmt.Fprintf(w, `[{"table":"A","no":"226/A/NBP/2026","effectiveDate":"2026-11-20","rates":[%s]}]`, strings.Join(rates, ","))
			return
		}
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		code := strings.ToUpper(parts[len(parts)-3])
		base := 4
		if code != "EUR" {
			base = 3
		}
		from, err1 := time.Parse("2006-01-02", parts[len(parts)-2])
		to, err2 := time.Parse("2006-01-02", parts[len(parts)-1])
		if err1 != nil || err2 != nil {
			http.Error(w, "bad range", http.StatusBadRequest)
			return
		}
		var rates []string
		for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
			if d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
				continue
			}
			rates = append(rates, fmt.Sprintf(`{"no":"%d/A/NBP/%d","effectiveDate":"%s","mid":%d.%04d}`,
				d.YearDay(), d.Year(), d.Format("2006-01-02"), base, 2000+d.Day()))
		}
		fmt.Fprintf(w, `{"table":"A","code":"%s","rates":[%s]}`, code, strings.Join(rates, ","))
	}))
	t.Cleanup(nbp.Close)
	return nbp.URL
}

// TestE2E_HelpText guards against help text for removed features
func TestE2E_HelpText(t *testing.T) {
	isolateHome(t)
	agaBin := getAgaBinary()

	help, err := exec.Command(agaBin, "--help").CombinedOutput()
	if err != nil {
		t.Fatalf("--help failed: %v\n%s", err, help)
	}
	for _, stale := range []string{"TUI", "Google Sheets", "transaction", "  init "} {
		if strings.Contains(string(help), stale) {
			t.Errorf("root help still mentions the removed %q:\n%s", stale, help)
		}
	}
}

// TestE2E_Books runs the monthly books workflow against the built binary: an
// EUR invoice for September 2025, its payment and ZUS, rates from a fake NBP,
// closing September, then a corrected invoice amended into September
func TestE2E_Books(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	isolateHome(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	t.Setenv("AGA_NBP_URL", fakeNBP(t))

	booksDir := filepath.Join(t.TempDir(), "books")
	t.Setenv("AGA_BOOKS_DIR", booksDir)
	agaBin := getAgaBinary()
	run := func(stdin string, args ...string) string {
		t.Helper()
		cmd := exec.Command(agaBin, args...)
		cmd.Stdin = strings.NewReader(stdin)
		out, err := cmd.CombinedOutput()
		noEscapes(t, out)
		if err != nil {
			t.Fatalf("aga %s failed: %v\n%s", strings.Join(args, " "), err, out)
		}
		return string(out)
	}
	invoice := func(net string) string {
		return fmt.Sprintf(`{"schema":"sale-invoice/v1","number":"FV/2025/09/001","issue_date":"2025-10-06",
			"service_period":{"from":"2025-09-01","to":"2025-09-30"},"currency":"EUR",
			"seller":{"name":"Jan Kowalski","nip":"5555555555"},
			"buyer":{"name":"UAB Example","country":"LT","vat_id":"LT123456789"},
			"items":[{"name":"Software development","quantity":"1","unit":"service","net_price":%q}],
			"net_total":%q,"vat_treatment":"reverse_charge",
			"source":{"file":"FV_2025_09_001.pdf","sha256":"%064d"}}`, net, net, len(net))
	}

	run("", "books", "init", "--nip", "5555555555", "--lang", "en", "--health-mode", "current-year", "--from", "2025-01", "--zus-type", "full")
	params := `{"schema":"params/v1","year":2025,"minimum_wage":"4666.00","forecast_average_wage":"8673.00","q4_average_wage_prev_year":"8549.18",
		"social_rates":{"pension":"0.1952","disability":"0.08","sickness":"0.0245","accident":"0.0167","labour_fund":"0.0245"},
		"social_bases":{"full":"0.6","preferential":"0.3"},
		"health":{"rate":"0.09","brackets":[{"up_to":"60000","base_fraction":"0.6"},{"up_to":"300000","base_fraction":"1"},{"base_fraction":"1.8"}]}}`
	if err := os.MkdirAll(filepath.Join(booksDir, "inputs", "params"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(booksDir, "inputs", "params", "2025.json"), []byte(params+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("", "books", "replay", "--reason", "2025 parameters")

	run(invoice("5000.00"), "books", "import", "-", "--yes")
	run("", "books", "set-ksef", "FV/2025/09/001", "5555555555-20251006-0A1B2C3D4E5F-01")
	run("", "books", "pay", "FV/2025/09/001", "--date", "2025-10-14", "--amount", "5000")
	run("", "books", "zus-paid", "--date", "2025-10-18", "--for", "2025-10", "--social", "1647.67", "--labour-fund", "127.49", "--health", "461.66")
	// the dates of the rates used: the revenue's and the payment's, no ranges
	if out := run("", "books", "fx-fetch"); !strings.Contains(out, "EUR rate of 2025-09-29: ") ||
		!strings.Contains(out, "EUR rate of 2025-10-13: ") || strings.Contains(out, "..") {
		t.Errorf("fx-fetch output: %s", out)
	}

	var export struct {
		Register []struct {
			Amount string `json:"amount"`
		} `json:"register"`
		VAT struct {
			P11 string `json:"p_11"`
		} `json:"vat"`
		Problems []any `json:"problems"`
	}
	if err := json.Unmarshal([]byte(run("", "books", "period", "show", "2025-09", "--json")), &export); err != nil {
		t.Fatalf("period JSON: %v", err)
	}
	// 5000 EUR at 4.2029 (29 September)
	if len(export.Register) != 1 || export.Register[0].Amount != "21014.50" || export.VAT.P11 != "21015" || len(export.Problems) != 0 {
		t.Errorf("unexpected September export: %+v", export)
	}

	run("", "books", "period", "close", "2025-09")

	fixed := filepath.Join(t.TempDir(), "fixed.json")
	if err := os.WriteFile(fixed, []byte(strings.Replace(invoice("4800.00"), `"source":{"file":"FV_2025_09_001.pdf"`, `"source":{"file":"FV_2025_09_001b.pdf"`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	run("", "books", "import", fixed, "--yes", "--replace", "FV/2025/09/001", "--reason", "amount misread")
	if out := run("", "books", "period", "show", "2025-10"); !strings.Contains(out, "changed since 2025-09 was closed") {
		t.Errorf("open month does not report the correction:\n%s", out)
	}

	run("", "books", "correct", "FV/2025/09/001", "--period", "2025-09", "--target", "original", "--reason", "amount misread")
	if out := run("", "books", "period", "show", "2025-10"); !strings.Contains(out, "KOREKTA NEEDED") {
		t.Errorf("korekta not listed:\n%s", out)
	}
	run("", "books", "period", "amend", "2025-09", "--reason", "korekta filed")
	if out := run("", "books", "verify"); !strings.Contains(out, "✓ books verify") {
		t.Errorf("verify: %s", out)
	}

	tags, err := exec.Command("git", "-C", booksDir, "tag").Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Fields(string(tags)); strings.Join(got, " ") != "period/2025-09 period/2025-09-v2" {
		t.Errorf("tags = %v", got)
	}
	status, err := exec.Command("git", "-C", booksDir, "status", "--porcelain").Output()
	if err != nil || len(status) != 0 {
		t.Errorf("books directory not clean: %s %v", status, err)
	}
}

// TestE2E_BooksPurchases imports services bought from abroad: a US annual
// subscription paid on the document and an Irish one paid with books pay,
// closes September, then finds a purchase behind it and amends it
func TestE2E_BooksPurchases(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	isolateHome(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	nbp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		code := strings.ToUpper(parts[len(parts)-3])
		from, err1 := time.Parse("2006-01-02", parts[len(parts)-2])
		to, err2 := time.Parse("2006-01-02", parts[len(parts)-1])
		if err1 != nil || err2 != nil {
			http.Error(w, "bad range", http.StatusBadRequest)
			return
		}
		base := 4
		if code == "USD" {
			base = 3
		}
		var rates []string
		for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
			if d.Weekday() == time.Saturday || d.Weekday() == time.Sunday {
				continue
			}
			rates = append(rates, fmt.Sprintf(`{"no":"%d/A/NBP/%d","effectiveDate":"%s","mid":%d.%04d}`,
				d.YearDay(), d.Year(), d.Format("2006-01-02"), base, 8000+d.Day()))
		}
		fmt.Fprintf(w, `{"table":"A","code":%q,"rates":[%s]}`, code, strings.Join(rates, ","))
	}))
	defer nbp.Close()
	t.Setenv("AGA_NBP_URL", nbp.URL)

	booksDir := filepath.Join(t.TempDir(), "books")
	t.Setenv("AGA_BOOKS_DIR", booksDir)
	agaBin := getAgaBinary()
	run := func(stdin string, args ...string) string {
		t.Helper()
		cmd := exec.Command(agaBin, append([]string{"--lang", "en"}, args...)...)
		cmd.Stdin = strings.NewReader(stdin)
		out, err := cmd.CombinedOutput()
		noEscapes(t, out)
		if err != nil {
			t.Fatalf("aga %s failed: %v\n%s", strings.Join(args, " "), err, out)
		}
		return string(out)
	}
	purchase := func(number, supplier, country, vatID, currency, net, issued, payments string) string {
		return fmt.Sprintf(`{"schema":"purchase-invoice/v1","number":%q,"issue_date":%q,
			"service_period":{"from":"2025-09-01","to":"2025-09-30"},"currency":%q,
			"supplier":{"name":%q,"country":%q,"vat_id":%q},
			"items":[{"name":"Subscription","quantity":"1","unit":"service","net_price":%q}],
			"net_total":%q,"vat_treatment":"reverse_charge",%s
			"source":{"file":"%s.pdf","sha256":"%064d"}}`, number, issued, currency, supplier, country, vatID, net, net, payments, number, len(number+supplier))
	}

	run("", "books", "init", "--nip", "5555555555", "--lang", "en", "--health-mode", "current-year", "--from", "2025-01", "--zus-type", "full")
	params := `{"schema":"params/v1","year":2025,"minimum_wage":"4666.00","forecast_average_wage":"8673.00","q4_average_wage_prev_year":"8549.18",
		"social_rates":{"pension":"0.1952","disability":"0.08","sickness":"0.0245","accident":"0.0167","labour_fund":"0.0245"},
		"social_bases":{"full":"0.6","preferential":"0.3"},
		"health":{"rate":"0.09","brackets":[{"up_to":"60000","base_fraction":"0.6"},{"up_to":"300000","base_fraction":"1"},{"base_fraction":"1.8"}]}}`
	if err := os.MkdirAll(filepath.Join(booksDir, "inputs", "params"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(booksDir, "inputs", "params", "2025.json"), []byte(params+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("", "books", "replay", "--reason", "2025 parameters")

	run(purchase("INV-0903", "Acme Software Inc.", "US", "", "USD", "199.00", "2025-09-03",
		`"payments":[{"date":"2025-09-03","amount":"199.00"}],`), "books", "import-purchase", "-", "--yes")
	run(purchase("IE-5501", "Cloud Ireland Ltd", "IE", "IE1234567T", "EUR", "20.00", "2025-09-01", ""), "books", "import-purchase", "-", "--yes")
	run("", "books", "pay", "IE-5501", "--date", "2025-09-25", "--amount", "20")
	run("", "books", "zus-paid", "--date", "2025-09-18", "--for", "2025-09", "--social", "1647.67", "--labour-fund", "127.49", "--health", "461.66")
	out := run("", "books", "fx-fetch")
	if !strings.Contains(out, "USD rate of 2025-09-02: ") || !strings.Contains(out, "EUR rate of 2025-09-24: ") {
		t.Errorf("fx-fetch output: %s", out)
	}

	show := run("", "books", "period", "show", "2025-09")
	for _, want := range []string{"import of services (import usług)", "US  Acme Software Inc.  INV-0903  tax point 2025-09-03  K_27",
		"IE1234567T  Cloud Ireland Ltd  IE-5501  tax point 2025-09-25  K_29", "deduction (VAT naliczony)", "VAT due 0"} {
		if !strings.Contains(show, want) {
			t.Errorf("period show lacks %q:\n%s", want, show)
		}
	}
	var export struct {
		VAT struct {
			ImportRows []struct {
				Field string `json:"field"`
				Net   string `json:"net"`
				VAT   string `json:"vat"`
			} `json:"import_rows"`
			PurchaseRows []any  `json:"purchase_rows"`
			P28          string `json:"p_28"`
			P43          string `json:"p_43"`
			VATDue       string `json:"vat_due"`
		} `json:"vat"`
		Problems []any `json:"problems"`
	}
	if err := json.Unmarshal([]byte(run("", "books", "period", "show", "2025-09", "--json")), &export); err != nil {
		t.Fatalf("period JSON: %v", err)
	}
	// 199 USD at 3.8002 (2 September) = 756.24, VAT 173.94; 20 EUR at 4.8024 (24 September) = 96.05, VAT 22.09
	v := export.VAT
	if len(v.ImportRows) != 2 || v.ImportRows[0].Net != "756.24" || v.ImportRows[0].VAT != "173.94" ||
		v.ImportRows[1].Field != "K_29" || v.ImportRows[1].Net != "96.05" || len(v.PurchaseRows) != 2 ||
		v.P28 != "174" || v.P43 != "196" || v.VATDue != "0" || len(export.Problems) != 0 {
		t.Errorf("unexpected September export: %+v", export)
	}

	run("", "books", "period", "close", "2025-09")
	run(purchase("LATE-1", "Late Tools LLC", "US", "", "USD", "10.00", "2025-09-02",
		`"payments":[{"date":"2025-09-02","amount":"10.00"}],`), "books", "import-purchase", "-", "--yes")
	run("", "books", "fx-fetch") // its rate: a missing one is not taken for a change
	if out := run("", "books", "verify"); !strings.Contains(out, "2025-09 differs from its snapshot: data change") || !strings.Contains(out, "file a JPK_V7M korekta") {
		t.Errorf("verify does not report the late purchase:\n%s", out)
	}
	run("", "books", "period", "amend", "2025-09", "--reason", "JPK_V7M korekta filed")
	if out := run("", "books", "verify"); !strings.Contains(out, "✓ books verify") {
		t.Errorf("verify after amend: %s", out)
	}
	var amended struct {
		KorektaNeeded []struct {
			Invoice  string `json:"invoice"`
			Document string `json:"document"`
		} `json:"korekta_needed"`
	}
	data, err := os.ReadFile(filepath.Join(booksDir, "periods", "2025-09.v2.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &amended); err != nil || len(amended.KorektaNeeded) != 1 ||
		amended.KorektaNeeded[0].Invoice != "late-tools-llc--LATE-1" || amended.KorektaNeeded[0].Document != "purchase" {
		t.Errorf("amended snapshot korekta: %+v %v", amended, err)
	}
}

// TestE2E_BooksDomesticPurchases deducts Polish invoices: books started in
// September with a carried surplus, September closed, a refund in October,
// then a late September invoice that changes both closed months
func TestE2E_BooksDomesticPurchases(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	isolateHome(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	booksDir := filepath.Join(t.TempDir(), "books")
	t.Setenv("AGA_BOOKS_DIR", booksDir)
	agaBin := getAgaBinary()
	exec2 := func(stdin string, args ...string) (string, error) {
		cmd := exec.Command(agaBin, append([]string{"--lang", "en"}, args...)...)
		cmd.Stdin = strings.NewReader(stdin)
		out, err := cmd.CombinedOutput()
		noEscapes(t, out)
		return string(out), err
	}
	run := func(stdin string, args ...string) string {
		t.Helper()
		out, err := exec2(stdin, args...)
		if err != nil {
			t.Fatalf("aga %s failed: %v\n%s", strings.Join(args, " "), err, out)
		}
		return out
	}
	invoice := func(number, issued, ksefDate, net, vat string) string {
		gross := map[string]string{"1000.00": "1230.00", "400.00": "492.00"}[net]
		return fmt.Sprintf(`{"schema":"domestic-purchase/v1","number":%q,"issue_date":%q,
			"ksef_number":"1234563218-%s-ABCDEF123456-01","currency":"PLN",
			"supplier":{"name":"Biuro Rachunkowe Sp. z o.o.","nip":"1234563218"},
			"lines":[{"name":"Services","net":%q,"vat_rate":"23","vat":%q}],
			"net_total":%q,"vat_total":%q,"gross_total":%q,
			"source":{"file":"%s.pdf","sha256":"%064d"}}`, number, issued, ksefDate, net, vat, net, vat, gross, number, len(number)+len(net))
	}

	run("", "books", "init", "--nip", "5555555555", "--lang", "en", "--health-mode", "current-year", "--start", "2025-09", "--zus-type", "full",
		"--vat-method", "accrual", "--vat-carry-in", "100")
	params := `{"schema":"params/v1","year":2025,"minimum_wage":"4666.00","forecast_average_wage":"8673.00","q4_average_wage_prev_year":"8549.18",
		"social_rates":{"pension":"0.1952","disability":"0.08","sickness":"0.0245","accident":"0.0167","labour_fund":"0.0245"},
		"social_bases":{"full":"0.6","preferential":"0.3"},
		"health":{"rate":"0.09","brackets":[{"up_to":"60000","base_fraction":"0.6"},{"up_to":"300000","base_fraction":"1"},{"base_fraction":"1.8"}]}}`
	if err := os.MkdirAll(filepath.Join(booksDir, "inputs", "params"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(booksDir, "inputs", "params", "2025.json"), []byte(params+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("", "books", "replay", "--reason", "2025 parameters")

	out := run(invoice("FV/1/09/2025", "2025-09-10", "20250910", "1000.00", "230.00"), "books", "import-purchase", "-", "--yes")
	if !strings.Contains(out, "Deduction: 230.00 PLN in 2025-09") {
		t.Errorf("import preview:\n%s", out)
	}
	run("", "books", "zus-paid", "--date", "2025-10-15", "--for", "2025-10", "--social", "1647.67", "--labour-fund", "127.49", "--health", "461.66")

	var export struct {
		VAT struct {
			PurchaseRows []struct {
				SupplierVATID string `json:"supplier_vat_id"`
				KSeFNumber    string `json:"ksef_number"`
				K43           string `json:"k_43"`
			} `json:"purchase_rows"`
			P39 string `json:"p_39"`
			P43 string `json:"p_43"`
			P53 string `json:"p_53"`
			P62 string `json:"p_62"`
		} `json:"vat"`
	}
	if err := json.Unmarshal([]byte(run("", "books", "period", "show", "2025-09", "--json")), &export); err != nil {
		t.Fatal(err)
	}
	v := export.VAT
	if len(v.PurchaseRows) != 1 || v.PurchaseRows[0].SupplierVATID != "1234563218" || v.PurchaseRows[0].K43 != "230.00" ||
		v.P39 != "100" || v.P43 != "230" || v.P53 != "330" || v.P62 != "330" {
		t.Errorf("unexpected September VAT: %+v", v)
	}

	run("", "books", "period", "close", "2025-09")
	run("", "books", "vat-refund", "2025-10", "--amount", "300", "--days", "60")
	if out := run("", "books", "period", "show", "2025-10"); !strings.Contains(out, "P_53 330: refund P_54 300, carried to the next month P_62 30") {
		t.Errorf("October after the refund:\n%s", out)
	}
	run("", "books", "period", "close", "2025-10")

	// a September invoice received late
	run(invoice("FV/2/09/2025", "2025-09-20", "20250920", "400.00", "92.00"), "books", "import-purchase", "-", "--yes")
	out = run("", "books", "verify")
	for _, want := range []string{"2025-09 differs from its snapshot: data change", "2025-10 differs from its snapshot: carried VAT changed (an earlier month changed)",
		"VAT carried into 2025-10", "✓ books verify"} {
		if !strings.Contains(out, want) {
			t.Errorf("verify lacks %q:\n%s", want, out)
		}
	}
	if out, err := exec2("", "books", "period", "amend", "2025-10", "--reason", "P_39 korekta"); err == nil || !strings.Contains(out, "amend 2025-09 first") {
		t.Errorf("amending October first: %v\n%s", err, out)
	}
	run("", "books", "period", "amend", "2025-09", "--reason", "late invoice, JPK_V7M korekta")
	out = run("", "books", "verify")
	if strings.Contains(out, "2025-09 differs") || !strings.Contains(out, "2025-10 differs from its snapshot: carried VAT changed") {
		t.Errorf("verify after amending September:\n%s", out)
	}
	run("", "books", "period", "amend", "2025-10", "--reason", "P_39 korekta")
	if out := run("", "books", "verify"); strings.Contains(out, "differs") || !strings.Contains(out, "✓ books verify") {
		t.Errorf("verify after amending both:\n%s", out)
	}
	if out := run("", "books", "period", "show", "2025-11"); !strings.Contains(out, "P_38 0  P_39 122") {
		t.Errorf("November carries 30 + 92:\n%s", out)
	}
	status, err := exec.Command("git", "-C", booksDir, "status", "--porcelain").Output()
	if err != nil || len(status) != 0 {
		t.Errorf("books directory not clean: %s %v", status, err)
	}
}

// TestE2E_BooksStart starts books in January 2026: December's invoice, paid in
// January, only brings its exchange difference, and December's ZUS paid in
// January is a January deduction
func TestE2E_BooksStart(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	isolateHome(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	t.Setenv("AGA_NBP_URL", fakeNBP(t))

	booksDir := filepath.Join(t.TempDir(), "books")
	t.Setenv("AGA_BOOKS_DIR", booksDir)
	agaBin := getAgaBinary()
	run := func(stdin string, args ...string) string {
		t.Helper()
		cmd := exec.Command(agaBin, args...)
		cmd.Stdin = strings.NewReader(stdin)
		out, err := cmd.CombinedOutput()
		noEscapes(t, out)
		if err != nil {
			t.Fatalf("aga %s failed: %v\n%s", strings.Join(args, " "), err, out)
		}
		return string(out)
	}
	invoice := func(number, from, to, sha string) string {
		return fmt.Sprintf(`{"schema":"sale-invoice/v1","number":%q,"issue_date":"2026-01-05",
			"service_period":{"from":%q,"to":%q},"currency":"EUR",
			"seller":{"name":"Jan Kowalski","nip":"5555555555"},
			"buyer":{"name":"UAB Example","country":"LT","vat_id":"LT123456789"},
			"items":[{"name":"Software development","quantity":"1","unit":"service","net_price":"5000.00"}],
			"net_total":"5000.00","vat_treatment":"reverse_charge",
			"source":{"file":"invoice.pdf","sha256":"%064s"}}`, number, from, to, sha)
	}

	run("", "books", "init", "--nip", "5555555555", "--lang", "en", "--health-mode", "current-year", "--zus-type", "full", "--start", "2026-01")
	params := `{"schema":"params/v1","year":2026,"minimum_wage":"4806.00","forecast_average_wage":"9420.00","q4_average_wage_prev_year":"8962.00",
		"social_rates":{"pension":"0.1952","disability":"0.08","sickness":"0.0245","accident":"0.0167","labour_fund":"0.0245"},
		"social_bases":{"full":"0.6","preferential":"0.3"},
		"health":{"rate":"0.09","brackets":[{"up_to":"60000","base_fraction":"0.6"},{"up_to":"300000","base_fraction":"1"},{"base_fraction":"1.8"}]}}`
	if err := os.MkdirAll(filepath.Join(booksDir, "inputs", "params"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(booksDir, "inputs", "params", "2026.json"), []byte(params+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("", "books", "replay", "--reason", "2026 parameters")

	if out := run(invoice("FV/2025/12/001", "2025-12-01", "2025-12-31", "1"), "books", "import", "-", "--yes"); !strings.Contains(out, "before the books start") {
		t.Errorf("no pre-start note:\n%s", out)
	}
	run(invoice("FV/2026/01/001", "2026-01-01", "2026-01-31", "2"), "books", "import", "-", "--yes")
	run("", "books", "set-ksef", "FV/2026/01/001", "5555555555-20260205-0A1B2C3D4E5F-01")
	run("", "books", "pay", "FV/2025/12/001", "--date", "2026-01-14", "--amount", "5000")
	run("", "books", "zus-paid", "--date", "2026-01-19", "--for", "2025-12", "--social", "1788.29", "--labour-fund", "138.47", "--health", "483.95")
	run("", "books", "fx-fetch")

	var export struct {
		Register []struct {
			Document string `json:"document"`
			Amount   string `json:"amount"`
		} `json:"register"`
		PIT struct {
			Revenue    string `json:"revenue"`
			SocialPaid string `json:"social_paid"`
		} `json:"pit"`
		Problems []any `json:"problems"`
	}
	if err := json.Unmarshal([]byte(run("", "books", "period", "show", "--json")), &export); err != nil {
		t.Fatalf("period JSON: %v", err)
	}
	// December rate 4.2030 (30 Dec), January payment rate 4.2013 (13 Jan): -8.50;
	// January invoice at 4.2030 (30 Jan): 21015.00
	if len(export.Register) != 2 || export.Register[0].Amount != "-8.50" || export.Register[1].Document != "FV/2026/01/001" ||
		export.PIT.Revenue != "21006.50" || export.PIT.SocialPaid != "1788.29" || len(export.Problems) != 0 {
		t.Errorf("unexpected January export: %+v", export)
	}

	run("", "books", "period", "close", "2026-01")
	if _, err := os.Stat(filepath.Join(booksDir, "periods", "2025-12.json")); !os.IsNotExist(err) {
		t.Errorf("December must never be a books month")
	}
}

// TestE2E_BooksZUSStatus walks a new business from ulga na start into
// preferential ZUS
func TestE2E_BooksZUSStatus(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	isolateHome(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	booksDir := filepath.Join(t.TempDir(), "books")
	t.Setenv("AGA_BOOKS_DIR", booksDir)
	agaBin := getAgaBinary()
	try := func(args ...string) (string, error) {
		out, err := exec.Command(agaBin, args...).CombinedOutput()
		noEscapes(t, out)
		return string(out), err
	}
	run := func(args ...string) string {
		t.Helper()
		out, err := try(args...)
		if err != nil {
			t.Fatalf("aga %s failed: %v\n%s", strings.Join(args, " "), err, out)
		}
		return out
	}

	out := run("books", "init", "--nip", "5555555555", "--lang", "en", "--health-mode", "current-year", "--zus-type", "start-relief", "--business-start", "2026-02-16")
	if !strings.Contains(out, "ZUS status: ulga na start from 2026-02") {
		t.Errorf("init output:\n%s", out)
	}
	params := `{"schema":"params/v1","year":2026,"minimum_wage":"4806.00","forecast_average_wage":"9420.00","q4_average_wage_prev_year":"8962.00",
		"social_rates":{"pension":"0.1952","disability":"0.08","sickness":"0.0245","accident":"0.0167","labour_fund":"0.0245"},
		"social_bases":{"full":"0.6","preferential":"0.3"},
		"health":{"rate":"0.09","brackets":[{"up_to":"60000","base_fraction":"0.6"},{"up_to":"300000","base_fraction":"1"},{"base_fraction":"1.8"}]}}`
	if err := os.MkdirAll(filepath.Join(booksDir, "inputs", "params"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(booksDir, "inputs", "params", "2026.json"), []byte(params+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("books", "replay", "--reason", "2026 parameters")
	run("books", "zus-paid", "--date", "2026-04-15", "--for", "2026-03", "--health", "483.95")

	out, err := try("books", "zus-check", "--from", "2026-07", "--type", "preferential")
	if err == nil || !strings.Contains(out, "preferential  no       2026-09") {
		t.Errorf("preferential must wait for the relief end: %v\n%s", err, out)
	}
	out = run("books", "zus-check", "--from", "2026-09")
	if !strings.Contains(out, "ulga na start from 2026-02 (until 2026-08-31)") || !strings.Contains(out, "preferential  yes      2026-09") {
		t.Errorf("zus-check at the relief end:\n%s", out)
	}

	if _, err := try("books", "zus-status", "--from", "2026-10", "--type", "preferential"); err == nil {
		t.Errorf("a gap after the relief must be refused")
	}
	out = run("books", "zus-status", "--from", "2026-09", "--type", "preferential", "--reason", "ulga na start ended")
	if !strings.Contains(out, "ZUS status from 2026-09: preferencyjny ZUS, contribution base 1441.80, social contributions 420.86, Fundusz Pracy 0.00") {
		t.Errorf("zus-status output:\n%s", out)
	}
	run("books", "zus-paid", "--date", "2026-10-15", "--for", "2026-09", "--social", "420.86", "--health", "483.95")

	if out := run("books", "period", "show", "2026-03"); !strings.Contains(out, "ulga na start, contribution base (podstawa wymiaru) 0.00\n  ulga na start until 2026-08-31, no social contributions") {
		t.Errorf("March is in the relief:\n%s", out)
	}
	if out := run("books", "period", "show", "2026-09"); !strings.Contains(out, "preferencyjny ZUS, contribution base (podstawa wymiaru) 1441.80") {
		t.Errorf("September is preferential:\n%s", out)
	}

	log, err := exec.Command("git", "-C", booksDir, "log", "--format=%s").Output()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(log), "books: zus-status preferential from 2026-09") {
		t.Errorf("git log:\n%s", log)
	}
}

// TestE2E_Languages runs aga in Polish, Russian and English: the output
// follows the language, the files aga writes do not
func TestE2E_Languages(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	isolateHome(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	booksDir := filepath.Join(t.TempDir(), "books")
	t.Setenv("AGA_BOOKS_DIR", booksDir)
	agaBin := getAgaBinary()
	run := func(env []string, args ...string) string {
		t.Helper()
		cmd := exec.Command(agaBin, args...)
		cmd.Env = append(os.Environ(), env...)
		out, err := cmd.CombinedOutput()
		noEscapes(t, out)
		if err != nil {
			t.Fatalf("aga %s failed: %v\n%s", strings.Join(args, " "), err, out)
		}
		return string(out)
	}
	expect := func(out string, phrases ...string) {
		t.Helper()
		for _, p := range phrases {
			if !strings.Contains(out, p) {
				t.Errorf("missing %q in:\n%s", p, out)
			}
		}
	}

	// without --lang the books are in Polish, and so is books init
	expect(run(nil, "books", "init", "--nip", "5555555555", "--health-mode", "current-year", "--zus-type", "preferential", "--start", "2026-01"),
		"✓ Księgi utworzone w", "status ZUS: preferencyjny ZUS od 2026-01", "Język: pl, zapisany w config.json")
	expect(run(nil, "config", "language"), "Język: pl (źródło: "+filepath.Join(booksDir, "config.json")+")")
	expect(run(nil, "config", "language", "pl"), "✓ Ustawiono język: pl")
	expect(run(nil, "next"), "Następne kroki:", "Wystaw albo zaimportuj pierwszą fakturę")

	// a ZUS payment with a problem in it keeps a problem message in the derived files
	run(nil, "books", "zus-paid", "--date", "2026-02-15", "--for", "2026-01", "--social", "420.86", "--health", "483.95")

	pl := run(nil, "books", "period", "show", "2026-01")
	expect(pl, "PPE 2026-01 (termin 2026-02-20)", "preferencyjny ZUS, podstawa wymiaru składek 1441.80", "składki społeczne")
	en := run([]string{"AGA_LANG=en"}, "books", "period", "show", "2026-01")
	expect(en, "PPE 2026-01 (due 2026-02-20)", "social contributions (składki społeczne)", "EWIDENCJA PRZYCHODÓW")

	// files and --json do not depend on the language
	for _, lang := range []string{"pl", "en"} {
		expect(run(nil, "books", "verify", "--lang", lang), map[string]string{"pl": "✓ księgi są zgodne", "en": "✓ books verify"}[lang])
	}
	jsonPL := run(nil, "books", "period", "show", "2026-01", "--json")
	jsonEN := run(nil, "books", "period", "show", "2026-01", "--json", "--lang", "en")
	if jsonPL != jsonEN {
		t.Errorf("--json differs between languages")
	}
	log, err := exec.Command("git", "-C", booksDir, "log", "--format=%s").Output()
	if err != nil {
		t.Fatal(err)
	}
	expect(string(log), "books: zus-paid 2026-02-15 for 2026-01", "books: init")

	expect(run(nil, "--help", "--lang", "en"), "Available Commands:")

	if out, err := exec.Command(agaBin, "next", "--lang", "de").CombinedOutput(); err == nil || !strings.Contains(string(out), `--lang: unsupported language "de"`) {
		t.Errorf("an unknown --lang must fail: %v\n%s", err, out)
	}
}

// TestE2E_BooksItemRates imports an invoice with items at two ryczałt rates
// and reads them back from the register export
func TestE2E_BooksItemRates(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	isolateHome(t)
	booksDir := filepath.Join(t.TempDir(), "books")
	t.Setenv("AGA_BOOKS_DIR", booksDir)
	run := func(stdin string, args ...string) string {
		t.Helper()
		cmd := exec.Command(getAgaBinary(), args...)
		cmd.Stdin = strings.NewReader(stdin)
		out, err := cmd.CombinedOutput()
		noEscapes(t, out)
		if err != nil {
			t.Fatalf("aga %s failed: %v\n%s", strings.Join(args, " "), err, out)
		}
		return string(out)
	}

	run("", "books", "init", "--nip", "5555555555", "--lang", "en", "--health-mode", "current-year", "--from", "2026-01", "--zus-type", "full")
	fx := `{"schema":"fx-rates/v1","source":"nbp","currency":"EUR","covered":{"from":"2026-09-20","to":"2026-09-30"},"rates":[{"table":"189/A/NBP/2026","effective_date":"2026-09-29","rate":"4.2000"}]}`
	dir := filepath.Join(booksDir, "inputs", "fx", "nbp", "EUR")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "2026-09-20_2026-09-30.json"), []byte(fx+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("", "books", "replay", "--reason", "NBP rates")

	invoice := `{"schema":"sale-invoice/v1","number":"FV/2026/09/001","issue_date":"2026-10-06",
		"service_period":{"from":"2026-09-01","to":"2026-09-30"},"currency":"EUR",
		"seller":{"name":"Jan Kowalski","nip":"5555555555"},
		"buyer":{"name":"UAB Example","country":"LT","vat_id":"LT123456789"},
		"items":[{"name":"Software development","quantity":"1","unit":"service","net_price":"4000.00"},
		         {"name":"Najem sprzętu","quantity":"1","unit":"service","net_price":"1000.00"}],
		"net_total":"5000.00","vat_treatment":"reverse_charge",
		"source":{"file":"FV_2026_09_001.pdf","sha256":"` + strings.Repeat("a", 64) + `"}}`
	if out := run(invoice, "books", "import", "-", "--yes", "--item-rate", "2=8.5"); !strings.Contains(out, "ryczałt 8.5% (item)") {
		t.Fatalf("import preview shows no item rate:\n%s", out)
	}

	var export struct {
		Months []struct {
			Entries []struct {
				Document string `json:"document"`
				Amount   string `json:"amount"`
				ByRate   []struct {
					Rate   string `json:"rate"`
					Amount string `json:"amount"`
				} `json:"by_rate"`
			} `json:"entries"`
		} `json:"months"`
	}
	if err := json.Unmarshal([]byte(run("", "books", "register", "2026-09", "--json")), &export); err != nil {
		t.Fatal(err)
	}
	line := export.Months[0].Entries[0]
	if line.Amount != "21000.00" || len(line.ByRate) != 2 || line.ByRate[0].Amount != "16800.00" || line.ByRate[1].Rate != "0.085" || line.ByRate[1].Amount != "4200.00" {
		t.Errorf("register line by rate: %+v", line)
	}
}

// newE2EBooks makes books for nip in a temp directory and points
// AGA_BOOKS_DIR at them: the KSeF commands log in with the books'
// configuration
func newE2EBooks(t *testing.T, nip string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir := filepath.Join(t.TempDir(), "books")
	t.Setenv("AGA_BOOKS_DIR", dir)
	init := exec.Command(getAgaBinary(), "books", "init", "--nip", nip, "--lang", "en", "--health-mode", "current-year", "--start", "2026-09", "--zus-type", "full")
	if out, err := init.CombinedOutput(); err != nil {
		t.Fatalf("books init: %v\n%s", err, out)
	}
	return dir
}

// TestE2E_KSeFPurchases lists and shows the invoices issued to you, asking
// KSeF each time; json goes to stdout alone
func TestE2E_KSeFPurchases(t *testing.T) {
	isolateHome(t)
	const nip, token = "5555555555", "e2e-token"
	newE2EBooks(t, nip)
	ksefFake := fake.New(t, nip, token)
	ksefFake.Now = time.Now().UTC() // the binary checks the key certificate against its own clock
	t.Setenv(ksef.BaseURLEnv, ksefFake.URL)
	ksefFake.AddPurchase(fake.Purchase{KSeFNumber: "9876543210-20260915-0000000000AB-01", InvoiceNumber: "FV/9/2026",
		SellerNIP: "9876543210", SellerName: "Biuro", Currency: "PLN",
		IssueDate: time.Date(2026, 9, 15, 0, 0, 0, 0, time.UTC), Net: "100.00", VAT: "23.00", Gross: "123.00"})

	agaBin := getAgaBinary()
	if out, err := exec.Command(agaBin, "ksef", "config", "--token", token, "--env", "test").CombinedOutput(); err != nil {
		t.Fatalf("ksef config failed: %v\n%s", err, out)
	}

	out, err := exec.Command(agaBin, "ksef", "list", "--from", "2026-09-01", "--to", "2026-09-30", "--format", "json").Output()
	if err != nil {
		t.Fatalf("ksef list failed: %v", err)
	}
	var listed []struct {
		Number string      `json:"ksef_reference_number"`
		Gross  json.Number `json:"gross_amount"`
	}
	if err := json.Unmarshal(out, &listed); err != nil || len(listed) != 1 || listed[0].Number != "9876543210-20260915-0000000000AB-01" || listed[0].Gross != "123" {
		t.Errorf("ksef list --format json: %v\n%s", err, out)
	}

	out, err = exec.Command(agaBin, "ksef", "show", "9876543210-20260915-0000000000AB-01").CombinedOutput()
	if err != nil || !strings.Contains(string(out), "Gross Amount: 123.00 PLN") || !strings.Contains(string(out), "Biuro") {
		t.Errorf("ksef show: %v\n%s", err, out)
	}
	out, err = exec.Command(agaBin, "ksef", "show", "9876543210-20260915-0000000000CD-02").CombinedOutput()
	if err == nil || !strings.Contains(string(out), "is not among the invoices issued to you in KSeF") {
		t.Errorf("ksef show of an unknown number must fail: %v\n%s", err, out)
	}
}

// TestE2E_KSeFCertificateLogin stores a KSeF certificate whose key's password
// comes on standard input, then logs in with it
func TestE2E_KSeFCertificateLogin(t *testing.T) {
	isolateHome(t)
	const nip = "5555555555"
	newE2EBooks(t, nip)
	fixtures := filepath.Join("internal", "ksef", "testdata", "xades")
	certData, err := os.ReadFile(filepath.Join(fixtures, "ec.crt"))
	if err != nil {
		t.Fatal(err)
	}
	keyData, err := os.ReadFile(filepath.Join(fixtures, "ec.key"))
	if err != nil {
		t.Fatal(err)
	}
	cert, err := ksef.ReadCertificate(certData, keyData, "")
	if err != nil {
		t.Fatal(err)
	}
	ksefFake := fake.New(t, nip, "unused")
	ksefFake.Now = time.Now().UTC()
	ksefFake.Certificate = cert.Cert
	t.Setenv(ksef.BaseURLEnv, ksefFake.URL)

	agaBin := getAgaBinary()
	config := exec.Command(agaBin, "ksef", "config", "--env", "test",
		"--cert", filepath.Join(fixtures, "ec.crt"), "--key", filepath.Join(fixtures, "ec-enc.key"), "--key-password-stdin")
	config.Stdin = strings.NewReader("test-password\n")
	out, err := config.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "Agnieszka Test (uwierzytelnienie)") {
		t.Fatalf("ksef config --cert: %v\n%s", err, out)
	}

	out, err = exec.Command(agaBin, "ksef", "list", "--from", "2026-09-01", "--to", "2026-09-30").CombinedOutput()
	if err != nil {
		t.Fatalf("ksef list: %v\n%s", err, out)
	}
	if ksefFake.Count("POST /auth/xades-signature") != 1 || ksefFake.Count("POST /auth/ksef-token") != 0 {
		t.Errorf("ksef list logged in with %v, want the certificate", ksefFake.Requests())
	}
}

// TestE2E_IssueThroughKSeF issues an invoice end to end with the built binary:
// a draft cloned from the example, FA(3) XML, the send to a fake KSeF, and the
// import into the books with its documents
func TestE2E_IssueThroughKSeF(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	isolateHome(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	const nip, token = "5555555555", "e2e-token"
	ksefFake := fake.New(t, nip, token)
	ksefFake.Now = time.Now().UTC() // the binary checks the key certificate against its own clock
	t.Setenv(ksef.BaseURLEnv, ksefFake.URL)

	nbp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		from, _ := time.Parse("2006-01-02", parts[len(parts)-2])
		to, _ := time.Parse("2006-01-02", parts[len(parts)-1])
		var rates []string
		for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
			if d.Weekday() != time.Saturday && d.Weekday() != time.Sunday {
				rates = append(rates, fmt.Sprintf(`{"no":"%d/A/NBP/%d","effectiveDate":"%s","mid":4.2500}`, d.YearDay(), d.Year(), d.Format("2006-01-02")))
			}
		}
		fmt.Fprintf(w, `{"table":"A","code":"EUR","rates":[%s]}`, strings.Join(rates, ","))
	}))
	defer nbp.Close()
	t.Setenv("AGA_NBP_URL", nbp.URL)

	agaBin := getAgaBinary()
	work := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		out, err := exec.Command(agaBin, append([]string{"--lang", "en"}, args...)...).CombinedOutput()
		noEscapes(t, out)
		if err != nil {
			t.Fatalf("aga %s failed: %v\n%s", strings.Join(args, " "), err, out)
		}
		return string(out)
	}

	booksDir := filepath.Join(work, "books")
	t.Setenv("AGA_BOOKS_DIR", booksDir)
	run("books", "init", "--nip", nip, "--lang", "en", "--health-mode", "current-year", "--from", "2026-01", "--zus-type", "full")
	params := `{"schema":"params/v1","year":2026,"minimum_wage":"4806.00","forecast_average_wage":"9420.00","q4_average_wage_prev_year":"8900.00",
		"social_rates":{"pension":"0.1952","disability":"0.08","sickness":"0.0245","accident":"0.0167","labour_fund":"0.0245"},
		"social_bases":{"full":"0.6","preferential":"0.3"},
		"health":{"rate":"0.09","brackets":[{"up_to":"60000","base_fraction":"0.6"},{"up_to":"300000","base_fraction":"1"},{"base_fraction":"1.8"}]}}`
	if err := os.MkdirAll(filepath.Join(booksDir, "inputs", "params"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(booksDir, "inputs", "params", "2026.json"), []byte(params+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("books", "replay", "--reason", "2026 parameters")

	// the send logs in with the books' KSeF configuration
	run("ksef", "config", "--token", token, "--env", "test")
	draft, xml := filepath.Join(work, "fv.json"), filepath.Join(work, "fv.xml")
	run("fa", "draft", "--from", "schemas/examples/invoice-draft.json", "--number", "FV/2026/09/001",
		"--issue-date", "2026-10-05", "--period", "2026-09", "-o", draft)
	xmlArgs := []string{"fa", "xml", draft, "-o", xml}
	if _, err := exec.LookPath("xmllint"); err == nil {
		xmlArgs = append(xmlArgs, "--validate")
	}
	run(xmlArgs...)
	if out, err := exec.Command(agaBin, "fa", "xml", draft, "-o", xml).CombinedOutput(); err == nil || !strings.Contains(string(out), "already exists") {
		t.Errorf("a second fa xml to the same file must fail:\n%s", out)
	}

	out := run("ksef", "send", xml, "--yes")
	invoices := ksefFake.Invoices()
	if len(invoices) != 1 || !strings.Contains(out, invoices[0].KSeFNumber) {
		t.Fatalf("send output does not show the KSeF number:\n%s", out)
	}
	number := invoices[0].KSeFNumber
	if out := run("ksef", "send", xml); !strings.Contains(out, "is in KSeF already") || ksefFake.Count("POST /sessions/online") != 1 {
		t.Errorf("a second send must not send again:\n%s", out)
	}
	var view struct {
		KSeF struct {
			Status string `json:"status"`
			Number string `json:"number"`
			QR     struct {
				URL   string `json:"url"`
				Label string `json:"label"`
			} `json:"qr"`
		} `json:"ksef"`
	}
	if err := json.Unmarshal([]byte(run("fa", "view", xml)), &view); err != nil {
		t.Fatalf("fa view JSON: %v", err)
	}
	if view.KSeF.Status != "accepted" || view.KSeF.Number != number || view.KSeF.QR.Label != number ||
		!strings.HasPrefix(view.KSeF.QR.URL, "https://qr-test.ksef.mf.gov.pl/invoice/"+nip+"/05-10-2026/") {
		t.Errorf("unexpected view: %+v", view.KSeF)
	}

	// a fetch before the import does not take the send for a sale issued
	// elsewhere: books import of its own XML brings its KSeF record and UPO
	if out := run("invoice", "fetch"); !strings.Contains(out, "book it with aga books import <its XML>") {
		t.Errorf("fetch before the import:\n%s", out)
	}
	if out := run("books", "import", xml, "--yes"); !strings.Contains(out, number) {
		t.Errorf("import output does not show the KSeF number:\n%s", out)
	}
	run("books", "fx-fetch")
	if out := run("books", "register", "2026-09", "--json"); !strings.Contains(out, number) {
		t.Errorf("the register does not carry the KSeF number:\n%s", out)
	}
	for _, ext := range []string{".xml", ".upo.xml", ".ksef.json"} {
		if _, err := os.Stat(filepath.Join(booksDir, "documents", "sales", "2026", "FV-2026-09-001"+ext)); err != nil {
			t.Errorf("document %s missing: %v", ext, err)
		}
	}
	if out := run("books", "verify"); !strings.Contains(out, "✓ books verify") {
		t.Errorf("verify: %s", out)
	}

	// aga revert takes back a payment and the rate fetched for it, and keeps
	// the import that recorded the send
	run("books", "pay", "FV/2026/09/001", "--date", "2026-10-14", "--amount", "100")
	run("books", "fx-fetch")
	payHash, err := exec.Command("git", "-C", booksDir, "log", "-1", "--format=%H", "--grep", "^books: pay").Output()
	if err != nil {
		t.Fatal(err)
	}
	pay := strings.TrimSpace(string(payHash))[:7]
	list := run("revert")
	for _, want := range []string{"Changes you can undo", pay, "books: import FV/2026/09/001", "stays: sent to KSeF", "books: fx-fetch"} {
		if !strings.Contains(list, want) {
			t.Errorf("revert list lacks %q:\n%s", want, list)
		}
	}
	polish, _ := exec.Command(agaBin, "--lang", "pl", "revert").CombinedOutput()
	if !strings.Contains(string(polish), "Zmiany, które możesz cofnąć") || !strings.Contains(string(polish), "zostaje: wysłana do KSeF") {
		t.Errorf("revert list in Polish:\n%s", polish)
	}
	declined := exec.Command(agaBin, "--lang", "pl", "revert", pay)
	declined.Stdin = strings.NewReader("n\n")
	if out, err := declined.CombinedOutput(); err == nil || !strings.Contains(string(out), "Cofnąć je? [y/N]") {
		t.Errorf("a declined revert in Polish must ask and fail:\n%s", out)
	}
	if out := run("revert", pay, "--yes", "--reason", "wrong amount"); !strings.Contains(out, "✓ revert "+pay+" and 1 later change") {
		t.Errorf("revert output:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(booksDir, "inputs", "payments", "2026", "2026-10-14_FV-2026-09-001_01.json")); !os.IsNotExist(err) {
		t.Errorf("the payment should be gone: %v", err)
	}
	for _, ext := range []string{".xml", ".upo.xml", ".ksef.json"} {
		if _, err := os.Stat(filepath.Join(booksDir, "documents", "sales", "2026", "FV-2026-09-001"+ext)); err != nil {
			t.Errorf("document %s of the kept send missing after the revert: %v", ext, err)
		}
	}
	if out := run("next"); !strings.Contains(out, "FV/2026/09/001") {
		t.Errorf("aga next should ask for the payment again:\n%s", out)
	}
	if out := run("books", "verify"); !strings.Contains(out, "✓ books verify") {
		t.Errorf("verify after the revert: %s", out)
	}
}

// TestE2E_BooksJPKEWP keeps 2026 the way books are filled in later: a January
// start with last December's invoice, invoices at two rates, an exchange
// difference, an entry date from an earlier register; every month closed,
// then the year's JPK_EWP
func TestE2E_BooksJPKEWP(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	isolateHome(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("AGA_LANG", "en")
	t.Setenv("AGA_NBP_URL", fakeNBP(t))
	t.Setenv("AGA_TODAY", "2027-01-20")

	work := t.TempDir()
	booksDir := filepath.Join(work, "books")
	t.Setenv("AGA_BOOKS_DIR", booksDir)
	agaBin := getAgaBinary()
	run := func(stdin string, args ...string) string {
		t.Helper()
		cmd := exec.Command(agaBin, args...)
		cmd.Dir = work
		cmd.Stdin = strings.NewReader(stdin)
		out, err := cmd.CombinedOutput()
		noEscapes(t, out)
		if err != nil {
			t.Fatalf("aga %s failed: %v\n%s", strings.Join(args, " "), err, out)
		}
		return string(out)
	}
	invoice := func(number, issued, from, to, items string) string {
		sha := sha256.Sum256([]byte(number))
		return fmt.Sprintf(`{"schema":"sale-invoice/v1","number":%q,"issue_date":%q,
			"service_period":{"from":%q,"to":%q},"currency":"EUR",
			"seller":{"name":"Jan Kowalski","nip":"5555555555"},
			"buyer":{"name":"UAB Example","country":"LT","vat_id":"LT123456789"},
			"items":[%s],"net_total":"5000.00","vat_treatment":"reverse_charge",
			"source":{"file":"invoice.pdf","sha256":"%x"}}`, number, issued, from, to, items, sha)
	}
	one := `{"name":"Software development","quantity":"1","unit":"service","net_price":"5000.00"}`
	two := `{"name":"Software development","quantity":"1","unit":"service","net_price":"4000.00"},
		{"name":"Licence","quantity":"1","unit":"service","net_price":"1000.00"}`

	run("", "books", "init", "--nip", "5555555555", "--lang", "en", "--health-mode", "current-year", "--zus-type", "full", "--start", "2026-01",
		"--first-name", "Jan", "--surname", "Kowalski", "--birth-date", "1985-04-12", "--tax-office", "1471")
	params := `{"schema":"params/v1","year":2026,"minimum_wage":"4806.00","forecast_average_wage":"9420.00","q4_average_wage_prev_year":"8962.00",
		"social_rates":{"pension":"0.1952","disability":"0.08","sickness":"0.0245","accident":"0.0167","labour_fund":"0.0245"},
		"social_bases":{"full":"0.6","preferential":"0.3"},
		"health":{"rate":"0.09","brackets":[{"up_to":"60000","base_fraction":"0.6"},{"up_to":"300000","base_fraction":"1"},{"base_fraction":"1.8"}]}}`
	if err := os.MkdirAll(filepath.Join(booksDir, "inputs", "params"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(booksDir, "inputs", "params", "2026.json"), []byte(params+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("", "books", "replay", "--reason", "2026 parameters")

	run(invoice("FV/2025/12/001", "2025-12-31", "2025-12-01", "2025-12-31", one), "books", "import", "-", "--yes")
	run(invoice("FV/2026/01/001", "2026-02-02", "2026-01-01", "2026-01-31", two), "books", "import", "-", "--yes",
		"--item-rate", "2=8.5", "--ksef-number", "5555555555-20260202-0A1B2C3D4E5F-01", "--entered-on", "2026-02-03")
	run(invoice("FV/2026/12/001", "2027-01-04", "2026-12-01", "2026-12-31", one), "books", "import", "-", "--yes",
		"--ksef-number", "5555555555-20270104-0A1B2C3D4E5F-02")
	run("", "books", "pay", "FV/2025/12/001", "--date", "2026-01-14", "--amount", "5000")
	run("", "books", "fx-fetch")
	for m := 1; m <= 12; m++ {
		run("", "books", "period", "close", fmt.Sprintf("2026-%02d", m))
	}

	if next := run("", "next"); !strings.Contains(next, "Send the 2026 JPK_EWP by 2027-04-30") {
		t.Errorf("aga next does not ask for the 2026 JPK_EWP:\n%s", next)
	}
	args := []string{"books", "jpk-ewp", "2026"}
	if _, err := exec.LookPath("xmllint"); err == nil {
		args = append(args, "--validate")
		// a look first records nothing
		if out := run("", "books", "jpk-ewp", "2026", "--check", "--output", "look.xml"); !strings.Contains(out, "(not recorded)") {
			t.Errorf("jpk-ewp --check output:\n%s", out)
		}
		if _, err := os.Stat(filepath.Join(booksDir, "jpk")); err == nil {
			t.Error("--check wrote into the books")
		}
	}
	out := run("", args...)
	if !strings.Contains(out, "✓ jpk-ewp 2026 v1 (commit ") || !strings.Contains(out, "  jpk/2026/JPK_EWP_2026.xml: 4 rows, revenue ") ||
		!strings.Contains(out, "file it in Klient JPK WEB by 2027-04-30") {
		t.Errorf("jpk-ewp output:\n%s", out)
	}
	data, err := os.ReadFile(filepath.Join(booksDir, "jpk", "2026", "JPK_EWP_2026.xml"))
	if err != nil {
		t.Fatal(err)
	}
	xml := string(data)
	for _, want := range []string{
		// the December invoice paid in January: its exchange difference, no counterparty
		"<K_4>DW/RK/P/FV/2025/12/001</K_4>\n    <K_8>",
		// the January invoice at two rates, entered in the earlier register on 3 February
		"<K_2>2026-02-03</K_2>\n    <K_3>2026-01-31</K_3>\n    <K_4>FV/2026/01/001</K_4>",
		"<K_9>8.5</K_9>",
		"<K_5>5555555555-20260202-0A1B2C3D4E5F-01</K_5>\n    <K_6>LT</K_6>\n    <K_7>123456789</K_7>",
		"<LiczbaWierszy>4</LiczbaWierszy>",
	} {
		if !strings.Contains(xml, want) {
			t.Errorf("jpk/2026/JPK_EWP_2026.xml lacks %q:\n%s", want, xml)
		}
	}
	if next := run("", "next"); strings.Contains(next, "JPK_EWP") {
		t.Errorf("aga next still asks for JPK_EWP after it was written:\n%s", next)
	}

	// the December invoice was entered in an earlier register: the filed rows changed
	run("", "books", "set-entered", "FV/2026/12/001", "2027-01-10")
	next := run("", "next")
	for _, want := range []string{
		"Send a JPK_EWP correction for 2026",
		"FV/2026/12/001 (2026-12) changed after jpk/2026/JPK_EWP_2026.xml (v1) was written",
		"aga books jpk-ewp 2026 --validate   # writes JPK_EWP_2026.v2.xml as a korekta",
	} {
		if !strings.Contains(next, want) {
			t.Errorf("aga next lacks %q:\n%s", want, next)
		}
	}
	if out := run("", args...); !strings.Contains(out, "✓ jpk-ewp 2026 v2 (commit ") || !strings.Contains(out, "a correction (CelZlozenia 2)") {
		t.Errorf("second jpk-ewp output:\n%s", out)
	}
	v2, err := os.ReadFile(filepath.Join(booksDir, "jpk", "2026", "JPK_EWP_2026.v2.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(v2), "<CelZlozenia>2</CelZlozenia>") || !strings.Contains(string(v2), "<K_2>2027-01-10</K_2>") {
		t.Errorf("JPK_EWP_2026.v2.xml:\n%s", v2)
	}
}

// TestE2E_InvoiceCommand runs a month with aga invoice: the profile and the
// client from an inFakt XML, a draft and its copy, the issue through KSeF and
// the client copy, the overview, a fetch of a purchase and of a sale issued
// elsewhere, booking one and skipping another, and closing the month
func TestE2E_InvoiceCommand(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	isolateHome(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	const nip, token = "5555555555", "e2e-token"
	ksefFake := fake.New(t, nip, token)
	ksefFake.Now = time.Now().UTC() // the binary checks the key certificate against its own clock
	t.Setenv(ksef.BaseURLEnv, ksefFake.URL)
	t.Setenv("AGA_NBP_URL", fakeNBP(t))

	agaBin := getAgaBinary()
	work := t.TempDir()
	booksDir := filepath.Join(work, "books")
	t.Setenv("AGA_BOOKS_DIR", booksDir)
	run := func(args ...string) string {
		t.Helper()
		out, err := exec.Command(agaBin, append([]string{"--lang", "en"}, args...)...).CombinedOutput()
		noEscapes(t, out)
		if err != nil {
			t.Fatalf("aga %s failed: %v\n%s", strings.Join(args, " "), err, out)
		}
		return string(out)
	}
	expect := func(out string, wants ...string) {
		t.Helper()
		for _, want := range wants {
			if !strings.Contains(out, want) {
				t.Errorf("output lacks %q:\n%s", want, out)
			}
		}
	}
	// answer runs aga with the answers piped to its questions
	answer := func(stdin string, args ...string) string {
		t.Helper()
		cmd := exec.Command(agaBin, append([]string{"--lang", "en"}, args...)...)
		cmd.Stdin = strings.NewReader(stdin)
		out, err := cmd.CombinedOutput()
		noEscapes(t, out)
		if err != nil {
			t.Fatalf("aga %s failed: %v\n%s", strings.Join(args, " "), err, out)
		}
		return string(out)
	}

	run("books", "init", "--nip", nip, "--lang", "en", "--health-mode", "current-year", "--start", "2026-09", "--zus-type", "full")
	run("ksef", "config", "--token", token, "--env", "test")
	run("books", "params", "2026")

	expect(run("invoice", "setup", "--from", "internal/fa3/testdata/real/infakt.xml", "--client-id", "uab", "--term-days", "14"),
		"Client uab: UAB Example")
	run("invoice", "profile", "set", "--phone", "123456789", "--issuer", "Jan Kowalski")
	expect(run("invoice", "new", "--client", "uab", "--price", "5000", "--period", "2026-09", "--issue-date", "2026-10-05"),
		"Draft FV/2026/10/001 for UAB Example (uab)", "2026-10-19", "5000.00 EUR")

	draftCopy := filepath.Join(work, "draft.html")
	run("invoice", "print", "FV/2026/10/001", "-o", draftCopy)
	if html, err := os.ReadFile(draftCopy); err != nil || !strings.Contains(string(html), "PROJEKT / DRAFT") {
		t.Errorf("the draft copy is not marked as a draft: %v", err)
	}

	expect(run("invoice", "issue", "FV/2026/10/001", "--yes"), "Invoice FV/2026/10/001 is in KSeF")
	sent := ksefFake.Invoices()
	if len(sent) != 1 {
		t.Fatalf("KSeF has %d invoices, want 1", len(sent))
	}
	number := sent[0].KSeFNumber
	copyPath := filepath.Join(work, "fv.html")
	run("invoice", "print", "FV/2026/10/001", "-o", copyPath)
	html, err := os.ReadFile(copyPath)
	if err != nil {
		t.Fatal(err)
	}
	expect(string(html), number, "123456789", "pięć tysięcy EUR 0/100", "Jan Kowalski")

	// a purchase and a sale issued elsewhere wait in KSeF, and an advance
	// invoice aga cannot book
	purchase, err := os.ReadFile("internal/fa3/testdata/purchase-two-rates.xml")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	ksefFake.AddPurchase(fake.Purchase{KSeFNumber: "1234563218-20261003-0A1B2C3D4E5F-01", InvoiceNumber: "FV/0412/09/2026",
		SellerNIP: "1234563218", SellerName: "Biuro Rachunkowe Sp. z o.o.", Currency: "PLN",
		IssueDate: time.Date(2026, 10, 2, 0, 0, 0, 0, time.UTC), Invoicing: now, Gross: "977.99", XML: purchase})
	advance := strings.Replace(strings.Replace(string(purchase), "<RodzajFaktury>VAT</RodzajFaktury>", "<RodzajFaktury>ZAL</RodzajFaktury>", 1),
		"<P_2>FV/0412/09/2026</P_2>", "<P_2>ZAL/1/2026</P_2>", 1)
	ksefFake.AddPurchase(fake.Purchase{KSeFNumber: "1234563218-20261003-0A1B2C3D4E5F-02", InvoiceNumber: "ZAL/1/2026",
		SellerNIP: "1234563218", SellerName: "Biuro Rachunkowe Sp. z o.o.", Currency: "PLN",
		IssueDate: time.Date(2026, 10, 2, 0, 0, 0, 0, time.UTC), Invoicing: now, Gross: "977.99", XML: []byte(advance)})
	private := strings.Replace(string(purchase), "<P_2>FV/0412/09/2026</P_2>", "<P_2>FV/0413/09/2026</P_2>", 1)
	ksefFake.AddPurchase(fake.Purchase{KSeFNumber: "1234563218-20261003-0A1B2C3D4E5F-03", InvoiceNumber: "FV/0413/09/2026",
		SellerNIP: "1234563218", SellerName: "Biuro Rachunkowe Sp. z o.o.", Currency: "PLN",
		IssueDate: time.Date(2026, 10, 2, 0, 0, 0, 0, time.UTC), Invoicing: now, Gross: "977.99", XML: []byte(private)})
	const elsewhere = "5555555555-20261004-5FDCC580000A-A4"
	ksefFake.AddSale(fake.Sale{KSeFNumber: elsewhere, InvoiceNumber: "123/092026/5", BuyerName: "UAB Example", BuyerID: "LT123456789",
		Currency: "EUR", IssueDate: time.Date(2026, 10, 4, 0, 0, 0, 0, time.UTC), Invoicing: now, Net: "1000.00", Gross: "1000.00",
		XML: elsewhereSale(t, "123/092026/5", "2026-10-04", "1000")})
	const fromXML = "5555555555-20261004-5FDCC580000B-B5"
	ksefFake.AddSale(fake.Sale{KSeFNumber: fromXML, InvoiceNumber: "124/092026/1", BuyerName: "UAB Example", BuyerID: "LT123456789",
		Currency: "EUR", IssueDate: time.Date(2026, 10, 4, 0, 0, 0, 0, time.UTC), Invoicing: now, Net: "2000.00", Gross: "2000.00",
		XML: elsewhereSale(t, "124/092026/1", "2026-10-04", "2000")})

	expect(run("invoice", "fetch"),
		"aga invoice book biuro-rachunkowe-sp-z-o-o--FV-0412-09-2026",
		"cannot be booked by aga: it is a ZAL invoice",
		"issued elsewhere: book it with aga invoice book 123/092026/5",
		"issued elsewhere: book it with aga invoice book 124/092026/1")
	expect(run("invoice", "list", "--todo"), "fetched, not booked", "cannot be booked", "in KSeF, issued elsewhere")

	// one sale issued elsewhere is booked from the XML KSeF has, the other
	// from its PDF below
	expect(run("invoice", "book", "124/092026/1", "--yes"), "KSeF:      "+fromXML, "metoda kasowa (P_16)")
	run("books", "fx-fetch")
	expect(run("books", "period", "show", "2026-09", "--json"), "124/092026/1", fromXML)
	expect(run("books", "register", "2026-09"), "124/092026/1")

	// the purchases are decided at the prompt: one line changed, then booked;
	// another one skipped with its reason
	out := answer("2=half\ny\n", "invoice", "book", "biuro-rachunkowe-sp-z-o-o--FV-0412-09-2026")
	expect(out, "  2. Kadry i płace, wrzesień 2026: net 333.33", "half deducted (chosen)", "✓ book biuro-rachunkowe-sp-z-o-o--FV-0412-09-2026")
	if n := strings.Count(out, "Book it? "); n != 2 {
		t.Errorf("asked %d times, want twice:\n%s", n, out)
	}
	expect(answer("s\nprivate purchase\n", "invoice", "book", "biuro-rachunkowe-sp-z-o-o--FV-0413-09-2026"),
		"Reason: ", "✓ skip biuro-rachunkowe-sp-z-o-o--FV-0413-09-2026")
	run("invoice", "skip", "biuro-rachunkowe-sp-z-o-o--ZAL-1-2026", "--reason", "advance, booked with its final invoice")
	sum := sha256.Sum256([]byte("123/092026/5"))
	sale := fmt.Sprintf(`{"schema": "sale-invoice/v1", "number": "123/092026/5", "issue_date": "2026-10-04",
  "service_period": {"from": "2026-09-01", "to": "2026-09-30"}, "currency": "EUR",
  "seller": {"name": "Jan Kowalski", "nip": "5555555555"},
  "buyer": {"name": "UAB Example", "country": "LT", "vat_id": "LT123456789"},
  "items": [{"name": "Consulting", "quantity": "1", "unit": "service", "net_price": "1000.00"}],
  "net_total": "1000.00", "vat_treatment": "reverse_charge", "source": {"file": "123.pdf", "sha256": "%x"}}`, sum)
	salePath := filepath.Join(work, "123.json")
	if err := os.WriteFile(salePath, []byte(sale), 0o600); err != nil {
		t.Fatal(err)
	}
	run("books", "import", salePath, "--yes", "--ksef-number", elsewhere)
	if out := run("invoice", "list", "--todo"); strings.Contains(out, "issued elsewhere") || strings.Contains(out, "fetched") {
		t.Errorf("the fetched invoices still wait:\n%s", out)
	}

	var rows []struct {
		Number string `json:"number"`
		State  string `json:"state"`
	}
	if err := json.Unmarshal([]byte(run("invoice", "list", "--sales", "--format", "json")), &rows); err != nil {
		t.Fatal(err)
	}
	states := map[string]string{}
	for _, r := range rows {
		states[r.Number] = r.State
	}
	// on the real clock the issued invoice and the one booked from its XML may
	// already be past their due dates
	owed := func(st string) bool { return st == "outstanding" || st == "overdue" }
	if !owed(states["FV/2026/10/001"]) || states["123/092026/5"] != "outstanding" || !owed(states["124/092026/1"]) {
		t.Errorf("sale states: %v", states)
	}

	// a numbering of the client's own: a supplier id, the service month, the issue day
	run("invoice", "client", "set", "uab", "--numbering", "123/{mm:service}{yyyy:service}/{d}")
	expect(run("invoice", "new", "--client", "uab", "--period", "2026-10", "--issue-date", "2026-11-05"),
		"Draft 123/102026/5 for UAB Example (uab)")

	run("books", "fx-fetch")
	expect(run("books", "period", "close", "2026-09"), "tagged period/2026-09")
	expect(run("books", "verify"), "✓ books verify")
}

// TestE2E_InvoiceIssueResumed stops an issue while KSeF checks the invoice and
// finishes it with a second run, which sends nothing again
func TestE2E_InvoiceIssueResumed(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	isolateHome(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	const nip, token = "5555555555", "e2e-token"
	ksefFake := fake.New(t, nip, token)
	ksefFake.Now = time.Now().UTC()
	t.Setenv(ksef.BaseURLEnv, ksefFake.URL)
	agaBin := getAgaBinary()
	t.Setenv("AGA_BOOKS_DIR", filepath.Join(t.TempDir(), "books"))
	run := func(args ...string) (string, error) {
		out, err := exec.Command(agaBin, append([]string{"--lang", "en"}, args...)...).CombinedOutput()
		noEscapes(t, out)
		return string(out), err
	}
	must := func(args ...string) string {
		t.Helper()
		out, err := run(args...)
		if err != nil {
			t.Fatalf("aga %s failed: %v\n%s", strings.Join(args, " "), err, out)
		}
		return out
	}

	must("books", "init", "--nip", nip, "--lang", "en", "--health-mode", "current-year", "--start", "2026-09", "--zus-type", "full")
	must("ksef", "config", "--token", token, "--env", "test")
	must("books", "params", "2026")
	must("invoice", "setup", "--from", "internal/fa3/testdata/real/infakt.xml", "--client-id", "uab")
	must("invoice", "new", "--client", "uab", "--period", "2026-09", "--issue-date", "2026-10-05")

	ksefFake.InvoicePolls = 1_000_000
	out, err := run("invoice", "issue", "FV/2026/10/001", "--yes", "--wait", "1s")
	if err == nil || !strings.Contains(out, "has not finished checking") {
		t.Fatalf("the issue should stop while KSeF checks the invoice: %v\n%s", err, out)
	}
	if out := must("invoice", "list", "--format", "json"); !strings.Contains(out, `"state": "pending"`) {
		t.Errorf("the invoice is not pending:\n%s", out)
	}

	ksefFake.FinishProcessing()
	out = must("invoice", "issue", "FV/2026/10/001")
	if !strings.Contains(out, "Continuing the send of invoice FV/2026/10/001 (pending)") || ksefFake.Count("POST /sessions/online") != 1 {
		t.Errorf("the second run must continue the send, not send again:\n%s", out)
	}
	if out := must("invoice", "show", "FV/2026/10/001"); !strings.Contains(out, "Outstanding:   8000.00 EUR") {
		t.Errorf("the invoice is not booked:\n%s", out)
	}
	must("books", "verify")
}

// TestE2E_InvoiceCorrection corrects a mistake on an invoice of a closed month
// (korekta, then amend), gives a discount agreed later, and replaces an
// invoice of the wrong month by a correction to zero and a new invoice
func TestE2E_InvoiceCorrection(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	isolateHome(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	const nip, token = "5555555555", "e2e-token"
	ksefFake := fake.New(t, nip, token)
	ksefFake.Now = time.Now().UTC()
	t.Setenv(ksef.BaseURLEnv, ksefFake.URL)
	t.Setenv("AGA_NBP_URL", fakeNBP(t))
	t.Setenv("AGA_BOOKS_DIR", filepath.Join(t.TempDir(), "books"))
	agaBin := getAgaBinary()
	run := func(args ...string) string {
		t.Helper()
		out, err := exec.Command(agaBin, append([]string{"--lang", "en"}, args...)...).CombinedOutput()
		noEscapes(t, out)
		if err != nil {
			t.Fatalf("aga %s failed: %v\n%s", strings.Join(args, " "), err, out)
		}
		return string(out)
	}
	expect := func(out string, wants ...string) {
		t.Helper()
		for _, want := range wants {
			if !strings.Contains(out, want) {
				t.Errorf("output lacks %q:\n%s", want, out)
			}
		}
	}

	t.Setenv("AGA_TODAY", "2026-10-05")
	run("books", "init", "--nip", nip, "--lang", "en", "--health-mode", "current-year", "--start", "2026-09", "--zus-type", "full")
	run("ksef", "config", "--token", token, "--env", "test")
	run("books", "params", "2026")
	run("invoice", "setup", "--from", "internal/fa3/testdata/real/infakt.xml", "--client-id", "uab", "--term-days", "14")
	run("invoice", "new", "--client", "uab", "--price", "5000", "--period", "2026-09")
	expect(run("invoice", "issue", "FV/2026/10/001", "--yes"), "Invoice FV/2026/10/001 is in KSeF")
	run("books", "fx-fetch")
	expect(run("books", "period", "close", "2026-09"), "tagged period/2026-09")

	// a mistake found after September closed: a korekta of September
	t.Setenv("AGA_TODAY", "2026-11-04")
	expect(run("invoice", "correct", "FV/2026/10/001", "--cause", "mistake", "--price", "4500", "--reason", "4500 agreed, not 5000"),
		"Correction KOR/2026/11/001 of FV/2026/10/001", "Difference: -500.00 EUR")
	expect(run("invoice", "issue", "KOR/2026/11/001", "--yes"), "Invoice KOR/2026/11/001 is in KSeF")
	expect(run("next"), "File the korekty of closed months, then amend them",
		"2026-09: FV/2026/10/001 (KOR/2026/11/001) changed; file the korekta of PPE, JPK_V7M, VAT-UE",
		"aga books period amend 2026-09")
	expect(run("books", "period", "amend", "2026-09", "--reason", "korekta filed 2026-11-04"), "period/2026-09-v2")
	expect(run("books", "verify"), "✓ books verify")

	// a discount agreed later: booked in the month of the correction
	run("invoice", "new", "--client", "uab", "--price", "3000", "--period", "2026-10")
	run("invoice", "issue", "FV/2026/11/001", "--yes")
	run("invoice", "correct", "FV/2026/11/001", "--cause", "later", "--price", "2700", "--reason", "10% discount for the delay")
	run("invoice", "issue", "KOR/2026/11/002", "--yes")
	run("books", "fx-fetch")
	expect(run("books", "period", "show", "2026-11"), "KOR/2026/11/002")

	// the wrong month: a correction to zero and a new invoice, sent in one run
	run("invoice", "new", "--client", "uab", "--price", "2000", "--period", "2026-11", "--again")
	run("invoice", "issue", "FV/2026/11/002", "--yes")
	expect(run("invoice", "correct", "FV/2026/11/002", "--period", "2026-12", "--reason", "December's services"),
		"followed by a new invoice, sent after the correction")
	expect(run("invoice", "issue", "KOR/2026/11/003", "--yes"), "Next, invoice FV/2026/11/003, which follows the correction")

	var rows []struct {
		Number   string `json:"number"`
		State    string `json:"state"`
		Corrects string `json:"corrects"`
	}
	if err := json.Unmarshal([]byte(run("invoice", "list", "--sales", "--format", "json")), &rows); err != nil {
		t.Fatal(err)
	}
	states := map[string]string{}
	for _, r := range rows {
		states[r.Number] = r.State + " " + r.Corrects
	}
	for number, want := range map[string]string{
		"KOR/2026/11/001": "booked FV/2026/10/001",
		"KOR/2026/11/002": "booked FV/2026/11/001",
		"KOR/2026/11/003": "booked FV/2026/11/002",
		"FV/2026/11/002":  "paid ",
		"FV/2026/11/003":  "outstanding ",
	} {
		if states[number] != want {
			t.Errorf("%s is %q, want %q (all: %v)", number, states[number], want, states)
		}
	}
	expect(run("books", "verify"), "✓ books verify")
}

// elsewhereSale is the anonymized inFakt invoice of the fa3 tests as sale
// number, issued on issued, for net EUR to LT123456789
func elsewhereSale(t *testing.T, number, issued, net string) []byte {
	t.Helper()
	data, err := os.ReadFile("internal/fa3/testdata/real/infakt.xml")
	if err != nil {
		t.Fatal(err)
	}
	xml := strings.Replace(string(data), "<tns:P_2>001/092026/1</tns:P_2>", "<tns:P_2>"+number+"</tns:P_2>", 1)
	xml = strings.Replace(xml, "<tns:P_1>2026-10-05</tns:P_1>", "<tns:P_1>"+issued+"</tns:P_1>", 1)
	xml = strings.Replace(xml, "<tns:NrVatUE>123456789012</tns:NrVatUE>", "<tns:NrVatUE>123456789</tns:NrVatUE>", 1)
	return []byte(strings.ReplaceAll(xml, ">8000<", ">"+net+"<"))
}

// TestE2E_BooksJPKV7M writes the JPK_V7M of each month before filing it:
// September written and confirmed by its close; November written while
// October is open and recorded with --filed; October's late purchase changes
// the surplus November carries, so November's close asks for a declaration
// korekta; a late September purchase gives a korekta of both parts,
// confirmed by the amend
func TestE2E_BooksJPKV7M(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	if _, err := exec.LookPath("xmllint"); err != nil {
		t.Skip("xmllint not installed")
	}
	isolateHome(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("AGA_LANG", "en")
	t.Setenv("AGA_NBP_URL", fakeNBP(t))
	t.Setenv("AGA_TODAY", "2026-10-20")

	work := t.TempDir()
	booksDir := filepath.Join(work, "books")
	t.Setenv("AGA_BOOKS_DIR", booksDir)
	agaBin := getAgaBinary()
	call := func(stdin string, args ...string) (string, error) {
		t.Helper()
		cmd := exec.Command(agaBin, args...)
		cmd.Dir = work
		cmd.Stdin = strings.NewReader(stdin)
		out, err := cmd.CombinedOutput()
		noEscapes(t, out)
		return string(out), err
	}
	run := func(stdin string, args ...string) string {
		t.Helper()
		out, err := call(stdin, args...)
		if err != nil {
			t.Fatalf("aga %s failed: %v\n%s", strings.Join(args, " "), err, out)
		}
		return out
	}
	want := func(what, out string, parts ...string) {
		t.Helper()
		for _, p := range parts {
			if !strings.Contains(out, p) {
				t.Errorf("%s lacks %q:\n%s", what, p, out)
			}
		}
	}
	purchase := func(number, issued, received string) string {
		return fmt.Sprintf(`{"schema":"domestic-purchase/v1","number":%q,"issue_date":%q,"received_date":%q,
			"currency":"PLN","supplier":{"name":"Sklep PL","nip":"1234563218"},
			"lines":[{"name":"Monitor","net":"10000.00","vat_rate":"23","vat":"2300.00"}],
			"net_total":"10000.00","vat_total":"2300.00","gross_total":"12300.00",
			"source":{"file":"%s.pdf","sha256":"%x"}}`, number, issued, received, strings.ReplaceAll(number, "/", "-"), sha256.Sum256([]byte(number)))
	}

	run("", "books", "init", "--nip", "5555555555", "--lang", "en", "--health-mode", "current-year", "--zus-type", "full", "--start", "2026-09",
		"--vat-method", "accrual", "--first-name", "Jan", "--surname", "Kowalski", "--birth-date", "1985-04-12", "--tax-office", "1471")
	params := `{"schema":"params/v1","year":2026,"minimum_wage":"4806.00","forecast_average_wage":"9420.00","q4_average_wage_prev_year":"8962.00",
		"social_rates":{"pension":"0.1952","disability":"0.08","sickness":"0.0245","accident":"0.0167","labour_fund":"0.0245"},
		"social_bases":{"full":"0.6","preferential":"0.3"},
		"health":{"rate":"0.09","brackets":[{"up_to":"60000","base_fraction":"0.6"},{"up_to":"300000","base_fraction":"1"},{"base_fraction":"1.8"}]}}`
	if err := os.MkdirAll(filepath.Join(booksDir, "inputs", "params"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(booksDir, "inputs", "params", "2026.json"), []byte(params+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// JPK_V7M needs the email and the GTU decision, added by hand
	settingsPath := filepath.Join(booksDir, "inputs", "settings.json")
	data, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	var settings map[string]any
	if err := json.Unmarshal(data, &settings); err != nil {
		t.Fatal(err)
	}
	settings["jpk"].(map[string]any)["email"] = "jan@example.com"
	for _, p := range settings["periods"].([]any) {
		p.(map[string]any)["jpk_gtu"] = []any{}
	}
	if data, err = json.MarshalIndent(settings, "", "  "); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsPath, append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	run("", "books", "replay", "--reason", "2026 parameters, JPK_V7M settings")

	sha := sha256.Sum256([]byte("FV/2026/09/001"))
	run(fmt.Sprintf(`{"schema":"sale-invoice/v1","number":"FV/2026/09/001","issue_date":"2026-10-02",
		"service_period":{"from":"2026-09-01","to":"2026-09-30"},"currency":"EUR",
		"seller":{"name":"Jan Kowalski","nip":"5555555555"},
		"buyer":{"name":"UAB Example","country":"LT","vat_id":"LT123456789"},
		"items":[{"name":"Software development","quantity":"1","unit":"service","net_price":"5000.00"}],"net_total":"5000.00","vat_treatment":"reverse_charge",
		"source":{"file":"invoice.pdf","sha256":"%x"}}`, sha), "books", "import", "-", "--yes", "--ksef-number", "5555555555-20261002-0A1B2C3D4E5F-01")
	run("", "books", "fx-fetch")

	// September: written before filing, confirmed by its close
	want("aga next", run("", "next"), "aga books jpk-v7m 2026-09 --validate   # the JPK_V7M to upload in Klient JPK WEB")
	want("jpk-v7m --check", run("", "books", "jpk-v7m", "2026-09", "--check", "--output", "look.xml"), "(not recorded)")
	if _, err := os.Stat(filepath.Join(booksDir, "jpk")); err == nil {
		t.Error("--check wrote into the books")
	}
	want("jpk-v7m", run("", "books", "jpk-v7m", "2026-09", "--validate", "--output", "upload.xml"),
		"✓ jpk-v7m 2026-09 v1 (commit ", "  jpk/2026/JPK_V7M_2026-09.xml: 1 sales rows, 0 purchase rows, VAT to pay 0 PLN",
		"  valid against the JPK_V7M(3) schema", "  after filing it: aga books period close 2026-09")
	inBooks, err := os.ReadFile(filepath.Join(booksDir, "jpk", "2026", "JPK_V7M_2026-09.xml"))
	if err != nil {
		t.Fatal(err)
	}
	upload, err := os.ReadFile(filepath.Join(work, "upload.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(inBooks) != string(upload) {
		t.Error("the file kept in the books differs from the one to upload")
	}
	want("JPK_V7M_2026-09.xml", string(inBooks), `<CelZlozenia poz="P_7">1</CelZlozenia>`,
		"<NrKSeF>5555555555-20261002-0A1B2C3D4E5F-01</NrKSeF>", "<KodKrajuNadaniaTIN>LT</KodKrajuNadaniaTIN>")
	want("aga next", run("", "next"), "jpk/2026/JPK_V7M_2026-09.xml is written: upload it in Klient JPK WEB, then close the month")
	want("period close 2026-09", run("", "books", "period", "close", "2026-09"), "jpk/2026/JPK_V7M_2026-09.xml (v1) recorded as filed")

	// November filed while October is still open
	t.Setenv("AGA_TODAY", "2026-12-05")
	want("jpk-v7m 2026-11", run("", "books", "jpk-v7m", "2026-11", "--validate"),
		"  jpk/2026/JPK_V7M_2026-11.xml: 0 sales rows, 0 purchase rows, VAT to pay 0 PLN",
		"  2026-10 is still open, so 2026-11 cannot close yet: after filing, record it with aga books jpk-v7m 2026-11 --filed")
	want("jpk-v7m --filed", run("", "books", "jpk-v7m", "2026-11", "--filed"), "✓ jpk/2026/JPK_V7M_2026-11.xml (v1) recorded as filed")

	// October's purchase turns up: its surplus is November's P_39
	run(purchase("FV/1/10/2026", "2026-10-05", "2026-10-06"), "books", "import-purchase", "-", "--yes")
	want("jpk-v7m 2026-10", run("", "books", "jpk-v7m", "2026-10", "--validate"), "  jpk/2026/JPK_V7M_2026-10.xml: 0 sales rows, 1 purchase rows, VAT to pay 0 PLN")
	want("period close 2026-10", run("", "books", "period", "close", "2026-10"), "jpk/2026/JPK_V7M_2026-10.xml (v1) recorded as filed")
	out, err := call("", "books", "period", "close", "2026-11")
	if err == nil {
		t.Fatalf("November closed with a filed file that no longer matches:\n%s", out)
	}
	want("period close 2026-11", out, "jpk/2026/JPK_V7M_2026-11.xml, filed, differs from the books in the declaration: write its korekta with aga books jpk-v7m 2026-11 and file it first")
	want("jpk-v7m 2026-11 korekta", run("", "books", "jpk-v7m", "2026-11", "--validate"),
		"  jpk/2026/JPK_V7M_2026-11.v2.xml: ", "  a korekta (CelZlozenia 2) of the declaration only, against v1")
	v2, err := os.ReadFile(filepath.Join(booksDir, "jpk", "2026", "JPK_V7M_2026-11.v2.xml"))
	if err != nil {
		t.Fatal(err)
	}
	want("JPK_V7M_2026-11.v2.xml", string(v2), `<CelZlozenia poz="P_7">2</CelZlozenia>`, "<P_39>2300</P_39>", "<P_62>2300</P_62>")
	if strings.Contains(string(v2), "<Ewidencja>") {
		t.Errorf("a declaration korekta carries the ledger:\n%s", v2)
	}
	want("period close 2026-11", run("", "books", "period", "close", "2026-11"), "jpk/2026/JPK_V7M_2026-11.v2.xml (v2) recorded as filed")

	// a September purchase turns up after the close: a korekta of both parts,
	// confirmed by the amend
	run(purchase("FV/7/09/2026", "2026-09-05", "2026-09-06"), "books", "import-purchase", "-", "--yes")
	want("aga next", run("", "next"), "aga books jpk-v7m YYYY-MM --validate   # the JPK_V7M korekta to file")
	want("jpk-v7m 2026-09 korekta", run("", "books", "jpk-v7m", "2026-09", "--validate"),
		"  jpk/2026/JPK_V7M_2026-09.v2.xml: 1 sales rows, 1 purchase rows", "  a korekta (CelZlozenia 2) of the declaration and the ledger, against v1")
	want("period amend 2026-09", run("", "books", "period", "amend", "2026-09", "--reason", "JPK_V7M korekta filed"),
		"jpk/2026/JPK_V7M_2026-09.v2.xml (v2) recorded as filed")
	want("books verify", run("", "books", "verify"), "✓ books verify")
}

// TestE2E_BooksVATUE writes the VAT-UE of each month before filing it, next
// to its JPK_V7M: September's two buyers written and confirmed with the
// JPK_V7M by its close; a changed September invoice, decided in September,
// gives a VAT-UEK with that buyer's rows as filed and as they are, confirmed
// with the JPK_V7M korekta by the amend; October has no services, so no
// VAT-UE; November filed while October is open is recorded with --filed
func TestE2E_BooksVATUE(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	if _, err := exec.LookPath("xmllint"); err != nil {
		t.Skip("xmllint not installed")
	}
	isolateHome(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("AGA_LANG", "en")
	t.Setenv("AGA_NBP_URL", fakeNBP(t))
	t.Setenv("AGA_TODAY", "2026-10-20")

	work := t.TempDir()
	booksDir := filepath.Join(work, "books")
	t.Setenv("AGA_BOOKS_DIR", booksDir)
	agaBin := getAgaBinary()
	call := func(stdin string, args ...string) (string, error) {
		t.Helper()
		cmd := exec.Command(agaBin, args...)
		cmd.Dir = work
		cmd.Stdin = strings.NewReader(stdin)
		out, err := cmd.CombinedOutput()
		noEscapes(t, out)
		return string(out), err
	}
	run := func(stdin string, args ...string) string {
		t.Helper()
		out, err := call(stdin, args...)
		if err != nil {
			t.Fatalf("aga %s failed: %v\n%s", strings.Join(args, " "), err, out)
		}
		return out
	}
	want := func(what, out string, parts ...string) {
		t.Helper()
		for _, p := range parts {
			if !strings.Contains(out, p) {
				t.Errorf("%s lacks %q:\n%s", what, p, out)
			}
		}
	}
	invoice := func(number, issued, to, net, country, vatID string) string {
		return fmt.Sprintf(`{"schema":"sale-invoice/v1","number":%q,"issue_date":%q,
			"service_period":{"from":"%s-01","to":%q},"currency":"EUR",
			"seller":{"name":"Jan Kowalski","nip":"5555555555"},
			"buyer":{"name":"Example","country":%q,"vat_id":%q},
			"items":[{"name":"Software development","quantity":"1","unit":"service","net_price":%q}],"net_total":%q,"vat_treatment":"reverse_charge",
			"source":{"file":"invoice.pdf","sha256":"%x"}}`, number, issued, to[:7], to, country, vatID, net, net, sha256.Sum256([]byte(number+net)))
	}
	read := func(rel string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(booksDir, rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	run("", "books", "init", "--nip", "5555555555", "--lang", "en", "--health-mode", "current-year", "--zus-type", "full", "--start", "2026-09",
		"--vat-method", "accrual", "--first-name", "Jan", "--surname", "Kowalski", "--birth-date", "1985-04-12", "--tax-office", "1471")
	params := `{"schema":"params/v1","year":2026,"minimum_wage":"4806.00","forecast_average_wage":"9420.00","q4_average_wage_prev_year":"8962.00",
		"social_rates":{"pension":"0.1952","disability":"0.08","sickness":"0.0245","accident":"0.0167","labour_fund":"0.0245"},
		"social_bases":{"full":"0.6","preferential":"0.3"},
		"health":{"rate":"0.09","brackets":[{"up_to":"60000","base_fraction":"0.6"},{"up_to":"300000","base_fraction":"1"},{"base_fraction":"1.8"}]}}`
	if err := os.MkdirAll(filepath.Join(booksDir, "inputs", "params"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(booksDir, "inputs", "params", "2026.json"), []byte(params+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// JPK_V7M needs the email and the GTU decision, added by hand; VAT-UE
	// needs neither
	settingsPath := filepath.Join(booksDir, "inputs", "settings.json")
	data, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	var settings map[string]any
	if err := json.Unmarshal(data, &settings); err != nil {
		t.Fatal(err)
	}
	settings["jpk"].(map[string]any)["email"] = "jan@example.com"
	for _, p := range settings["periods"].([]any) {
		p.(map[string]any)["jpk_gtu"] = []any{}
	}
	if data, err = json.MarshalIndent(settings, "", "  "); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsPath, append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	run("", "books", "replay", "--reason", "2026 parameters, JPK_V7M settings")

	run(invoice("FV/2026/09/001", "2026-10-02", "2026-09-30", "5000.00", "LT", "LT123456789"), "books", "import", "-", "--yes", "--ksef-number", "5555555555-20261002-0A1B2C3D4E5F-01")
	run(invoice("FV/2026/09/002", "2026-10-02", "2026-09-30", "2000.00", "DE", "DE123456789"), "books", "import", "-", "--yes", "--ksef-number", "5555555555-20261002-0A1B2C3D4E5F-02")
	run("", "books", "fx-fetch")

	// September: both files written before filing, confirmed by its close
	want("aga next", run("", "next"),
		"aga books jpk-v7m 2026-09 --validate   # the JPK_V7M to upload in Klient JPK WEB",
		"aga books vat-ue 2026-09 --validate    # the VAT-UE to upload in e-Deklaracje")
	want("vat-ue --check", run("", "books", "vat-ue", "2026-09", "--check", "--output", "look.xml"), "2 buyers, ", "(not recorded)")
	if _, err := os.Stat(filepath.Join(booksDir, "jpk")); err == nil {
		t.Error("--check wrote into the books")
	}
	run("", "books", "jpk-v7m", "2026-09", "--validate")
	want("vat-ue", run("", "books", "vat-ue", "2026-09", "--validate", "--output", "upload.xml"),
		"✓ vat-ue 2026-09 v1 (commit ", "  jpk/2026/VAT-UE_2026-09.xml: 2 buyers, ", "  valid against the VAT-UE(5) schema",
		"  upload it by 2026-10-25 in the e-Deklaracje XML tool (https://klient-eformularz.mf.gov.pl/declaration-client/upload) and sign it there",
		"  after filing it: aga books period close 2026-09")
	vatUE := read("jpk/2026/VAT-UE_2026-09.xml")
	upload, err := os.ReadFile(filepath.Join(work, "upload.xml"))
	if err != nil {
		t.Fatal(err)
	}
	if vatUE != string(upload) {
		t.Error("the file kept in the books differs from the one to upload")
	}
	want("VAT-UE_2026-09.xml", vatUE, `<KodFormularza kodSystemowy="VAT-UE (5)" wersjaSchemy="2-0E">VAT-UE</KodFormularza>`,
		"<P_Ua>DE</P_Ua>", "<P_Ub>123456789</P_Ub>", "<P_Ua>LT</P_Ua>", "<etd:NIP>5555555555</etd:NIP>")
	want("aga next", run("", "next"), "jpk/2026/VAT-UE_2026-09.xml is written: upload it in e-Deklaracje, then close the month")
	want("period close 2026-09", run("", "books", "period", "close", "2026-09"),
		"jpk/2026/JPK_V7M_2026-09.xml (v1) recorded as filed\njpk/2026/VAT-UE_2026-09.xml (v1) recorded as filed")

	// the Lithuanian invoice was misread: decided in September, it gives the
	// JPK_V7M korekta and a VAT-UEK of that buyer
	run(invoice("FV/2026/09/001", "2026-10-02", "2026-09-30", "4800.00", "LT", "LT123456789"), "books", "import", "-", "--yes",
		"--replace", "FV/2026/09/001", "--reason", "amount misread", "--ksef-number", "5555555555-20261002-0A1B2C3D4E5F-01")
	run("", "books", "correct", "FV/2026/09/001", "--period", "2026-09", "--target", "original", "--reason", "amount misread")
	want("aga next", run("", "next"),
		"aga books jpk-v7m 2026-09 --validate   # the JPK_V7M korekta to file",
		"aga books vat-ue 2026-09 --validate    # the VAT-UEK to file")
	run("", "books", "jpk-v7m", "2026-09", "--validate")
	want("vat-ue 2026-09 korekta", run("", "books", "vat-ue", "2026-09", "--validate"),
		"  jpk/2026/VAT-UEK_2026-09.v2.xml: a VAT-UEK of 1 buyers, against v1", "  valid against the VAT-UEK(5) schema",
		"  upload it in the e-Deklaracje XML tool")
	vatUEK := read("jpk/2026/VAT-UEK_2026-09.v2.xml")
	want("VAT-UEK_2026-09.v2.xml", vatUEK, `<KodFormularza kodSystemowy="VATUEK (5)" wersjaSchemy="2-1E">VAT-UEK</KodFormularza>`,
		"<P_UBa>LT</P_UBa>", "<P_UJa>LT</P_UJa>")
	if strings.Contains(vatUEK, "DE</P_U") {
		t.Errorf("the VAT-UEK lists the unchanged German buyer:\n%s", vatUEK)
	}
	want("period amend 2026-09", run("", "books", "period", "amend", "2026-09", "--reason", "korekty filed"),
		"jpk/2026/JPK_V7M_2026-09.v2.xml (v2) recorded as filed\njpk/2026/VAT-UEK_2026-09.v2.xml (v2) recorded as filed")

	// October has no services: no VAT-UE, in Polish too
	t.Setenv("AGA_TODAY", "2026-12-05")
	want("vat-ue 2026-10", run("", "books", "vat-ue", "2026-10"), "no VAT-UE for 2026-10: no services to buyers in other EU member states")
	t.Setenv("AGA_LANG", "pl")
	want("vat-ue 2026-10 (pl)", run("", "books", "vat-ue", "2026-10"), "brak VAT-UE za 2026-10: brak usług dla nabywców z innych państw członkowskich UE")
	t.Setenv("AGA_LANG", "en")

	// November filed while October is still open
	run(invoice("FV/2026/11/001", "2026-12-01", "2026-11-30", "3000.00", "LT", "LT123456789"), "books", "import", "-", "--yes", "--ksef-number", "5555555555-20261201-0A1B2C3D4E5F-01")
	run("", "books", "fx-fetch")
	want("vat-ue 2026-11", run("", "books", "vat-ue", "2026-11", "--validate"),
		"  jpk/2026/VAT-UE_2026-11.xml: 1 buyers, ",
		"  2026-10 is still open, so 2026-11 cannot close yet: after filing, record it with aga books vat-ue 2026-11 --filed")
	want("vat-ue --filed", run("", "books", "vat-ue", "2026-11", "--filed"), "✓ jpk/2026/VAT-UE_2026-11.xml (v1) recorded as filed")
	run("", "books", "period", "close", "2026-10")
	out, err := call("", "books", "period", "close", "2026-11")
	if err != nil {
		t.Fatalf("November did not close:\n%s", out)
	}
	if strings.Contains(out, "VAT-UE_2026-11.xml (v1) recorded as filed") {
		t.Errorf("the close recorded again a file --filed recorded:\n%s", out)
	}
	want("books verify", run("", "books", "verify"), "✓ books verify")
}

// TestE2E_BooksZUSDRA walks a month's ZUS DRA file through aga: written
// before filing and confirmed by the close, a wakacje składkowe granted after
// the close giving the korekta 02 with its two RCA, confirmed by the amend,
// and the holiday withdrawn giving the korekta 03 that cancels its RCA
func TestE2E_BooksZUSDRA(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	if _, err := exec.LookPath("xmllint"); err != nil {
		t.Skip("xmllint not installed")
	}
	isolateHome(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("AGA_LANG", "en")
	t.Setenv("AGA_NBP_URL", fakeNBP(t))
	t.Setenv("AGA_TODAY", "2026-10-12")

	work := t.TempDir()
	booksDir := filepath.Join(work, "books")
	t.Setenv("AGA_BOOKS_DIR", booksDir)
	agaBin := getAgaBinary()
	run := func(stdin string, args ...string) string {
		t.Helper()
		cmd := exec.Command(agaBin, args...)
		cmd.Dir = work
		cmd.Stdin = strings.NewReader(stdin)
		out, err := cmd.CombinedOutput()
		noEscapes(t, out)
		if err != nil {
			t.Fatalf("aga %s failed: %v\n%s", strings.Join(args, " "), err, out)
		}
		return string(out)
	}
	want := func(what, out string, parts ...string) {
		t.Helper()
		for _, p := range parts {
			if !strings.Contains(out, p) {
				t.Errorf("%s lacks %q:\n%s", what, p, out)
			}
		}
	}
	read := func(rel string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(booksDir, rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	run("", "books", "init", "--nip", "5555555555", "--lang", "en", "--health-mode", "current-year", "--zus-type", "full", "--sickness", "--start", "2026-09",
		"--vat-method", "accrual", "--first-name", "Jan", "--surname", "Kowalski", "--birth-date", "1985-04-12", "--tax-office", "1471")
	// the zus block, added by hand as BOOKS.md says
	settingsPath := filepath.Join(booksDir, "inputs", "settings.json")
	data, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	var settings map[string]any
	if err := json.Unmarshal(data, &settings); err != nil {
		t.Fatal(err)
	}
	settings["zus"] = map[string]any{"pesel": "85041201234", "regon": "123456785", "short_name": "Kowalski Uslugi IT"}
	if data, err = json.MarshalIndent(settings, "", "  "); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsPath, append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	run("", "books", "replay", "--reason", "zus block")
	invoice := fmt.Sprintf(`{"schema":"sale-invoice/v1","number":"FV/2026/09/001","issue_date":"2026-10-02",
		"service_period":{"from":"2026-09-01","to":"2026-09-30"},"currency":"EUR",
		"seller":{"name":"Jan Kowalski","nip":"5555555555"},
		"buyer":{"name":"Example","country":"LT","vat_id":"LT123456789"},
		"items":[{"name":"Software development","quantity":"1","unit":"service","net_price":"5000.00"}],"net_total":"5000.00","vat_treatment":"reverse_charge",
		"source":{"file":"invoice.pdf","sha256":"%x"}}`, sha256.Sum256([]byte("FV/2026/09/001")))
	run(invoice, "books", "import", "-", "--yes", "--ksef-number", "5555555555-20261002-0A1B2C3D4E5F-01")
	run("", "books", "fx-fetch")

	// September: the file written before filing, confirmed by its close
	want("aga next", run("", "next"), "aga books zus-dra 2026-09 --validate   # if you file the DRA from aga: the file to import in ePłatnik",
		"aga books zus-dra 2026-09 --html --compare FILE.xml   # or compare aga's DRA with another program's file")
	want("zus-dra --check", run("", "books", "zus-dra", "2026-09", "--check"), "✓ ZUS_DRA_2026-09.xml: DRA 01 09 2026", "(not recorded)")
	if _, err := os.Stat(filepath.Join(booksDir, "zus")); err == nil {
		t.Error("--check wrote into the books")
	}
	want("zus-dra", run("", "books", "zus-dra", "2026-09", "--validate", "--output", "import.xml"),
		"✓ zus-dra 2026-09 v1 (commit ", "  zus/2026/ZUS_DRA_2026-09.xml: DRA 01 09 2026; to pay ", "  valid against the KEDU 5.7 schema",
		"  import it by 2026-10-20 in eZUS → ePłatnik → Dokumenty ubezpieczeniowe → Import KEDU (or in the Płatnik program), sign it there and send it",
		"  after filing it: aga books period close 2026-09")
	file := read("zus/2026/ZUS_DRA_2026-09.xml")
	want("the KEDU file", file, `<KEDU xmlns="http://www.zus.pl/2026/KEDU_5_7" wersja_schematu="1">`, "<producent>Agnieszka (aga)</producent>",
		"<p3>85041201234</p3>", "<p1>0510</p1>")
	imported, err := os.ReadFile(filepath.Join(work, "import.xml"))
	if err != nil || string(imported) != file {
		t.Errorf("--output is not the file kept in the books: %v", err)
	}
	want("rerun", run("", "books", "zus-dra", "2026-09"), "zus/2026/ZUS_DRA_2026-09.xml (written on 2026-10-12) is up to date")

	// the file as its form, and compared with another program's file of the
	// month, recording nothing
	want("zus-dra --html", run("", "books", "zus-dra", "2026-09", "--html", "--output", "dra.html"), "dra.html written")
	page, err := os.ReadFile(filepath.Join(work, "dra.html"))
	if err != nil {
		t.Fatal(err)
	}
	want("the page", string(page), "DEKLARACJA ROZLICZENIOWA", "KOWALSKI USLUGI IT", "and not filed, is what the books would write")
	theirs := strings.Replace(file, "<p6>KOWALSKI USLUGI IT</p6>", "<p6>KOWALSKI IT</p6>", 1)
	if err := os.WriteFile(filepath.Join(work, "eplatnik.xml"), []byte(theirs), 0o600); err != nil {
		t.Fatal(err)
	}
	want("aga view --compare", run("", "view", "import.xml", "--compare", "eplatnik.xml", "--output", "view.html"),
		"ZUSDRA 09 2026: 1 field(s) differ", "view.html written")
	want("zus-dra --html --compare", run("", "books", "zus-dra", "2026-09", "--html", "--compare", "eplatnik.xml", "--output", "compared.html"),
		"ZUSDRA 09 2026: 1 field(s) differ", "compared.html written")
	want("clean after the previews", run("", "books", "verify"), "")

	want("close", run("", "books", "period", "close", "2026-09"), "zus/2026/ZUS_DRA_2026-09.xml (v1) recorded as filed")
	want("the record", read("zus/2026/ZUS_DRA_2026-09.json"), `"status": "filed"`, `"filed_by": "close"`)

	// a holiday ZUS granted after the close: the korekta 02 with its RCAs
	t.Setenv("AGA_TODAY", "2026-10-25")
	run("", "books", "zus-holiday", "2026-09", "--sickness", "exempt", "--reason", "ZUS granted it after the DRA was filed")
	want("aga next after the holiday", run("", "next"), "aga books zus-dra 2026-09 --validate   # the DRA korekta to file", `aga books period amend YYYY-MM --reason "DRA korekta filed"`)
	want("the korekta", run("", "books", "zus-dra", "2026-09", "--validate"),
		"  zus/2026/ZUS_DRA_2026-09.v2.xml: DRA 02 09 2026, 2 RCA (wakacje składkowe); to pay ", "social 0.00", "Fundusz Pracy 0.00",
		`  after filing it: aga books period amend 2026-09 --reason "DRA korekta filed"`)
	want("the korekta file", read("zus/2026/ZUS_DRA_2026-09.v2.xml"), "<ZUSRCA id_dokumentu=\"2\">", "<p1>0514</p1>", "<p1>02</p1>")
	want("amend", run("", "books", "period", "amend", "2026-09", "--reason", "DRA korekta filed"), "zus/2026/ZUS_DRA_2026-09.v2.xml (v2) recorded as filed")

	// the holiday withdrawn: the korekta 03 cancels the holiday's RCA
	run("", "books", "zus-holiday", "2026-09", "--cancel", "--reason", "ZUS withdrew it")
	want("the cancelling korekta", run("", "books", "zus-dra", "2026-09", "--validate"),
		"  zus/2026/ZUS_DRA_2026-09.v3.xml: DRA 03 09 2026, an RCA cancelling code 0514; to pay ")
	run("", "books", "period", "amend", "2026-09", "--reason", "DRA korekta filed")
	want("verify", run("", "books", "verify"), "")
}

// noEscapes fails the test when aga printed a colour code: its output here is
// a pipe, which gets plain text
func noEscapes(t *testing.T, out []byte) {
	t.Helper()
	if bytes.Contains(out, []byte("\x1b")) {
		t.Fatalf("printed an escape code into a pipe: %q", out)
	}
}

// takeOverBooks are trial books on a fake KSeF with FV/2026/10/001 issued
// through it; run and must run aga, git runs git in the books
func takeOverBooks(t *testing.T) (ksefFake *fake.Server, dir string, run func(...string) (string, error), must func(...string) string, git func(...string) string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	isolateHome(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")

	const nip, token = "5555555555", "e2e-token"
	ksefFake = fake.New(t, nip, token)
	ksefFake.Now = time.Now().UTC()
	t.Setenv(ksef.BaseURLEnv, ksefFake.URL)
	agaBin := getAgaBinary()
	dir = filepath.Join(t.TempDir(), "books")
	t.Setenv("AGA_BOOKS_DIR", dir)
	run = func(args ...string) (string, error) {
		out, err := exec.Command(agaBin, append([]string{"--lang", "en"}, args...)...).CombinedOutput()
		noEscapes(t, out)
		return string(out), err
	}
	must = func(args ...string) string {
		t.Helper()
		out, err := run(args...)
		if err != nil {
			t.Fatalf("aga %s failed: %v\n%s", strings.Join(args, " "), err, out)
		}
		return out
	}
	git = func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=e2e", "-c", "user.email=e2e@example.com"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, out)
		}
		return strings.TrimSpace(string(out))
	}

	must("books", "init", "--nip", nip, "--lang", "en", "--health-mode", "current-year", "--start", "2026-09", "--zus-type", "full")
	must("ksef", "config", "--token", token, "--env", "test")
	must("books", "params", "2026")
	must("invoice", "setup", "--from", "internal/fa3/testdata/real/infakt.xml", "--client-id", "uab")
	must("invoice", "new", "--client", "uab", "--period", "2026-09", "--issue-date", "2026-10-05")
	must("invoice", "issue", "FV/2026/10/001", "--yes")
	return ksefFake, dir, run, must, git
}

// TestE2E_TakeOverAfterRevert is the reported repro: the issue commit
// reverted with git loses the record of the send; invoice issue takes the
// invoice over from KSeF instead of sending it again
func TestE2E_TakeOverAfterRevert(t *testing.T) {
	ksefFake, _, _, must, git := takeOverBooks(t)
	git("revert", "--no-edit", "HEAD")
	if out := must("invoice", "list", "--format", "json"); !strings.Contains(out, `"state": "draft"`) {
		t.Fatalf("the reverted invoice should show as a draft:\n%s", out)
	}
	must("books", "verify")

	out := must("invoice", "issue", "FV/2026/10/001", "--yes")
	if !strings.Contains(out, "aga takes it over from KSeF; nothing is sent.") || ksefFake.Count("POST /sessions/online") != 1 {
		t.Fatalf("the invoice must be taken over, not sent again:\n%s", out)
	}
	ksefNumber := ksefFake.Invoices()[0].KSeFNumber
	if subject := git("log", "-1", "--format=%s"); subject != "invoice: issue FV/2026/10/001 (KSeF "+ksefNumber+"), taken over from KSeF" {
		t.Errorf("subject: %s", subject)
	}
	if out := must("invoice", "show", "FV/2026/10/001"); !strings.Contains(out, "Outstanding:   8000.00 EUR") {
		t.Errorf("the invoice is not booked:\n%s", out)
	}
	must("books", "verify")
	if out := must("revert", "--force"); !strings.Contains(out, "stays: sent to KSeF") {
		t.Errorf("aga revert must keep the takeover:\n%s", out)
	}
}

// TestE2E_TakeOverWithoutDraft reverts the draft too: fetch holds the
// invoice, invoice book makes its draft again and books it, and it can be
// corrected as any invoice aga issued
func TestE2E_TakeOverWithoutDraft(t *testing.T) {
	_, _, _, must, git := takeOverBooks(t)
	draft := git("log", "--diff-filter=A", "--format=%H", "--", "invoices/sales/2026/FV-2026-10-001.json")
	git("revert", "--no-edit", "HEAD", draft)

	out := must("invoice", "fetch")
	if !strings.Contains(out, "written by aga, and the books have neither its draft nor the record of its send") {
		t.Fatalf("fetch should hold the invoice aga wrote:\n%s", out)
	}
	out = must("invoice", "book", "FV/2026/10/001", "--yes")
	if !strings.Contains(out, "aga takes it over") {
		t.Errorf("invoice book should take it over:\n%s", out)
	}
	if out := must("invoice", "show", "FV/2026/10/001"); !strings.Contains(out, "Outstanding:   8000.00 EUR") {
		t.Errorf("the invoice is not booked:\n%s", out)
	}
	must("invoice", "correct", "FV/2026/10/001", "--cause", "later", "--qty", "0.5", "--reason", "half the month, as agreed")
	must("books", "verify")
}

// TestE2E_DocumentsPutBack removes the documents of an issued invoice, as a
// copy without documents/ would: verify fails, fetch puts them back
func TestE2E_DocumentsPutBack(t *testing.T) {
	_, dir, run, must, git := takeOverBooks(t)
	for _, ext := range []string{".xml", ".ksef.json", ".upo.xml"} {
		if err := os.Remove(filepath.Join(dir, "documents", "sales", "2026", "FV-2026-10-001"+ext)); err != nil {
			t.Fatal(err)
		}
	}
	git("commit", "--quiet", "-am", "a copy without documents")
	if out, err := run("books", "verify"); err == nil {
		t.Fatalf("verify should miss the documents:\n%s", out)
	}

	out := must("invoice", "fetch")
	if !strings.Contains(out, "its documents were missing: aga took its XML and KSeF number over from KSeF") {
		t.Fatalf("fetch should put the documents back:\n%s", out)
	}
	must("books", "verify")
}

// TestE2E_SideBySide runs aga next to another program that issues the
// invoices: read-only KSeF access drafts and sends nothing, the sale inFakt
// issued comes in from KSeF, invoicing is set up from it and the invoice is
// compared with aga's, the month's JPK_V7M and VAT-UE are compared with the
// other program's files and the month closes as filed by hand; then a token
// that can issue is the switch
func TestE2E_SideBySide(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	if _, err := exec.LookPath("xmllint"); err != nil {
		t.Skip("xmllint not installed")
	}
	isolateHome(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("AGA_LANG", "en")
	t.Setenv("AGA_NBP_URL", fakeNBP(t))
	t.Setenv("AGA_TODAY", "2026-10-20")
	const nip, token = "5555555555", "e2e-token"
	ksefFake := fake.New(t, nip, token)
	ksefFake.Now = time.Now().UTC()
	t.Setenv(ksef.BaseURLEnv, ksefFake.URL)

	work := t.TempDir()
	booksDir := filepath.Join(work, "books")
	t.Setenv("AGA_BOOKS_DIR", booksDir)
	agaBin := getAgaBinary()
	call := func(args ...string) (string, error) {
		t.Helper()
		cmd := exec.Command(agaBin, args...)
		cmd.Dir = work
		out, err := cmd.CombinedOutput()
		noEscapes(t, out)
		return string(out), err
	}
	run := func(args ...string) string {
		t.Helper()
		out, err := call(args...)
		if err != nil {
			t.Fatalf("aga %s failed: %v\n%s", strings.Join(args, " "), err, out)
		}
		return out
	}
	want := func(what, out string, parts ...string) {
		t.Helper()
		for _, p := range parts {
			if !strings.Contains(out, p) {
				t.Errorf("%s lacks %q:\n%s", what, p, out)
			}
		}
	}
	refused := func(what string, args ...string) {
		t.Helper()
		out, err := call(args...)
		if err == nil || !strings.Contains(out, "KSeF access of these books is read-only: another program issues your invoices") {
			t.Errorf("%s must be refused under read-only (err %v):\n%s", what, err, out)
		}
	}

	run("books", "init", "--nip", nip, "--lang", "en", "--health-mode", "current-year", "--zus-type", "full", "--start", "2026-09",
		"--vat-method", "accrual", "--first-name", "Jan", "--surname", "Kowalski", "--birth-date", "1985-04-12", "--tax-office", "1471")
	run("books", "params", "2026")
	want("ksef config --read-only", run("ksef", "config", "--read-only", "--token", token, "--env", "test"),
		"Read-only: aga reads KSeF and drafts and sends nothing")

	// no sales yet: aga next fetches them, never offers to issue one
	out := run("next")
	want("aga next", out, "Bring in your first invoice", "$ aga invoice fetch")
	if strings.Contains(out, "aga invoice setup") || strings.Contains(out, "aga invoice new") {
		t.Errorf("aga next offers to issue under read-only:\n%s", out)
	}
	refused("invoice new", "invoice", "new", "--client", "uab")
	refused("invoice issue", "invoice", "issue", "FV/2026/10/001", "--yes")
	refused("ksef send", "ksef", "send", "invoice.xml", "--yes")
	if n := ksefFake.Count("POST /sessions/online"); n != 0 {
		t.Errorf("%d send sessions opened under read-only", n)
	}

	// the sale inFakt issued for September comes in from KSeF
	const inFakt = "5555555555-20261005-5FDCC580000C-C6"
	ksefFake.AddSale(fake.Sale{KSeFNumber: inFakt, InvoiceNumber: "001/092026/1", BuyerName: "UAB Example", BuyerID: "LT123456789",
		Currency: "EUR", IssueDate: time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC), Invoicing: time.Date(2026, 10, 5, 13, 40, 0, 0, time.UTC),
		Net: "8000.00", Gross: "8000.00", XML: elsewhereSale(t, "001/092026/1", "2026-10-05", "8000")})
	want("invoice fetch", run("invoice", "fetch"), "issued elsewhere: book it with aga invoice book 001/092026/1")
	run("invoice", "book", "001/092026/1", "--yes", "--entered-on", "2026-10-05")
	run("books", "fx-fetch")

	// invoicing set up once from the inFakt invoice, read-only as it is; each
	// invoice then compared with the one aga would issue, writing nothing
	sales, err := filepath.Glob(filepath.Join(booksDir, "documents", "sales", "*", "*.xml"))
	if err != nil || len(sales) != 1 {
		t.Fatalf("the sale's XML from KSeF: %v %v", sales, err)
	}
	run("invoice", "setup", "--from", sales[0], "--client-id", "uab", "--numbering", "{nnn}/{mm:service}{yyyy:service}/1")
	head := func() string {
		t.Helper()
		out, err := exec.Command("git", "-C", booksDir, "rev-parse", "HEAD").Output()
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	before := head()
	want("invoice compare", run("invoice", "compare", "001/092026/1"),
		"FA(3) 001/092026/1: 1 field(s) differ, 1 element(s) only in the other invoice; 4 field(s) written differently",
		"  Fa/Adnotacje/P_16 (cash method): aga 2, the other invoice 1",
		"  Fa/FaWiersz[1]/KursWaluty (exchange rate): only in the other invoice, 4.3745")
	if head() != before {
		t.Error("invoice compare made a commit")
	}
	if status, err := exec.Command("git", "-C", booksDir, "status", "--porcelain").Output(); err != nil || len(status) != 0 {
		t.Errorf("invoice compare left the books changed: %v\n%s", err, status)
	}
	if n := ksefFake.Count("POST /sessions/online"); n != 0 {
		t.Errorf("%d send sessions opened under read-only", n)
	}

	// JPK_V7M needs the email and the GTU decision for its file, added by hand
	settingsPath := filepath.Join(booksDir, "inputs", "settings.json")
	data, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	var settings map[string]any
	if err := json.Unmarshal(data, &settings); err != nil {
		t.Fatal(err)
	}
	settings["jpk"].(map[string]any)["email"] = "jan@example.com"
	for _, p := range settings["periods"].([]any) {
		p.(map[string]any)["jpk_gtu"] = []any{}
	}
	if data, err = json.MarshalIndent(settings, "", "  "); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsPath, append(data, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	run("books", "replay", "--reason", "JPK_V7M settings")

	// the other program's files: here aga's own, as a look writes them
	jpk, vatue := filepath.Join(work, "infakt-jpk.xml"), filepath.Join(work, "infakt-vat-ue.xml")
	run("books", "jpk-v7m", "2026-09", "--check", "--output", jpk)
	run("books", "vat-ue", "2026-09", "--check", "--output", vatue)
	want("jpk-v7m --compare", run("books", "jpk-v7m", "2026-09", "--compare", jpk), "JPK_V7M 2026-09: declaration 0 field(s) differ; ledger: 0 rows differ")
	want("vat-ue --compare", run("books", "vat-ue", "2026-09", "--compare", vatue), "VAT-UE 2026-09: 0 buyers differ")

	// a file that differs: a figure of the declaration, a ledger row left out
	data, err = os.ReadFile(jpk)
	if err != nil {
		t.Fatal(err)
	}
	xml := string(data)
	i, j := strings.Index(xml, "<SprzedazWiersz>"), strings.Index(xml, "</SprzedazWiersz>")+len("</SprzedazWiersz>")
	edited := strings.Replace(xml[:i]+xml[j:], "<P_38>0</P_38>", "<P_38>100</P_38>", 1)
	other := filepath.Join(work, "infakt-jpk-other.xml")
	if err := os.WriteFile(other, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}
	want("jpk-v7m --compare, differing", run("books", "jpk-v7m", "2026-09", "--compare", other),
		"JPK_V7M 2026-09: declaration 1 field(s) differ; ledger: 1 sale(s) only in aga's file",
		"  declaration P_38: aga 0, the other file 100",
		"  sale 001/092026/1 (")
	if _, err := os.Stat(filepath.Join(booksDir, "jpk")); err == nil {
		t.Error("a comparison wrote into the books")
	}

	// it matched what was filed: the month closes as filed by hand
	run("books", "period", "close", "2026-09")
	run("books", "verify")

	// the switch: a token that can issue turns issuing on
	want("ksef config --token", run("ksef", "config", "--token", token), "Issuing turned on: aga may draft and send invoices again")
	want("invoice new", run("invoice", "new", "--client", "uab", "--period", "2026-10"), "001/102026/1")
}
