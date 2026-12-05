package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// holidayE2E is a walkthrough's books from 2026-09 on pełny ZUS with
// sickness and a zus block, with the helpers to run aga on them
type holidayE2E struct {
	t        *testing.T
	work     string
	booksDir string
}

func newHolidayE2E(t *testing.T) *holidayE2E {
	t.Helper()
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
	t.Setenv("AGA_TODAY", "2026-09-10")
	e := &holidayE2E{t: t, work: t.TempDir()}
	e.booksDir = filepath.Join(e.work, "books")
	t.Setenv("AGA_BOOKS_DIR", e.booksDir)

	e.run("", "books", "init", "--nip", "5555555555", "--lang", "en", "--health-mode", "current-year", "--zus-type", "full", "--sickness", "--start", "2026-09",
		"--vat-method", "accrual", "--first-name", "Jan", "--surname", "Kowalski", "--birth-date", "1985-04-12", "--tax-office", "1471")
	settingsPath := filepath.Join(e.booksDir, "inputs", "settings.json")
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
	e.run("", "books", "replay", "--reason", "zus block")
	return e
}

func (e *holidayE2E) run(stdin string, args ...string) string {
	e.t.Helper()
	cmd := exec.Command(getAgaBinary(), args...)
	cmd.Dir = e.work
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	noEscapes(e.t, out)
	if err != nil {
		e.t.Fatalf("aga %s failed: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

func (e *holidayE2E) want(what, out string, parts ...string) {
	e.t.Helper()
	for _, p := range parts {
		if !strings.Contains(out, p) {
			e.t.Errorf("%s lacks %q:\n%s", what, p, out)
		}
	}
}

func (e *holidayE2E) lacks(what, out string, parts ...string) {
	e.t.Helper()
	for _, p := range parts {
		if strings.Contains(out, p) {
			e.t.Errorf("%s has %q:\n%s", what, p, out)
		}
	}
}

// september imports September's sale and closes it with its DRA, paid
func (e *holidayE2E) september() {
	e.t.Helper()
	invoice := fmt.Sprintf(`{"schema":"sale-invoice/v1","number":"FV/2026/09/001","issue_date":"2026-10-02",
		"service_period":{"from":"2026-09-01","to":"2026-09-30"},"currency":"EUR",
		"seller":{"name":"Jan Kowalski","nip":"5555555555"},
		"buyer":{"name":"Example","country":"LT","vat_id":"LT123456789"},
		"items":[{"name":"Software development","quantity":"1","unit":"service","net_price":"5000.00"}],"net_total":"5000.00","vat_treatment":"reverse_charge",
		"source":{"file":"invoice.pdf","sha256":"%x"}}`, sha256.Sum256([]byte("FV/2026/09/001")))
	e.t.Setenv("AGA_TODAY", "2026-10-12")
	e.run(invoice, "books", "import", "-", "--yes", "--ksef-number", "5555555555-20261002-0A1B2C3D4E5F-01")
	e.run("", "books", "fx-fetch")
	e.run("", "books", "zus-dra", "2026-09", "--validate")
	e.run("", "books", "zus-paid", "--date", "2026-10-12", "--for", "2026-09", "--as-expected")
	e.want("close 2026-09", e.run("", "books", "period", "close", "2026-09"), "zus/2026/ZUS_DRA_2026-09.xml (v1) recorded as filed")
}

// TestE2E_HolidayLatePath walks an RWS ZUS answers after the month's DRA was
// filed and paid: --check, --applied, the reminder, the ordinary DRA, the
// close, the grant, the korekta, the amend, the overpayment, and the next
// month partly settled from it with --credit
func TestE2E_HolidayLatePath(t *testing.T) {
	e := newHolidayE2E(t)

	// before the RWS: October is the month to apply for now
	out := e.run("", "books", "zus-holiday", "--check")
	e.want("--check", out, "wakacje składkowe 2026-10, the month you can apply for now\n", "RWS for 2026-10: in eZUS, 2026-09-01–2026-09-30: open now\n",
		"  ! aga cannot see 2026-08, before the first ZUS status", "  emerytalne 1103.27, rentowe 452.16, wypadkowe 94.39\n",
		"Once you have filed the RWS in eZUS: aga books zus-holiday 2026-10 --applied YYYY-MM-DD\n", "Verdict: to confirm, as the lines above say\n")
	e.want("--check records nothing", e.run("", "books", "verify"), "")

	e.want("--applied", e.run("", "books", "zus-holiday", "2026-10", "--applied", "2026-09-10"),
		"RWS for 2026-10 recorded as filed on 2026-09-10: the month stays ordinary until ZUS grants it")
	e.want("the reminder", e.run("", "next"), "Check the RWS for 2026-10 in eZUS", "RWS filed on 2026-09-10; ZUS answers in your eZUS payer account",
		"if ZUS has not answered when you file the DRA of 2026-10, file the ordinary DRA and pay as usual",
		"aga books zus-holiday 2026-10 --sickness exempt", "aga books zus-holiday 2026-10 --sickness due",
		`aga books zus-holiday 2026-10 --cancel --reason "ZUS refused the RWS"`,
		"ZUS's answer on chorobowe: exempt when the grant exempts it, due when it leaves it to pay")

	t.Setenv("AGA_LANG", "pl")
	e.want("the reminder in Polish", e.run("", "next"), "Sprawdź RWS na 2026-10 w eZUS", "przyznane, ze zwolnieniem ze składki chorobowej",
		`aga books zus-holiday 2026-10 --cancel --reason "ZUS odmówił RWS"`, "odpowiedź ZUS co do składki chorobowej")
	t.Setenv("AGA_LANG", "en")

	e.september()

	// October: no answer yet, so the ordinary DRA, filed and paid, and the close
	t.Setenv("AGA_TODAY", "2026-11-05")
	e.want("the reminder after October", e.run("", "next"),
		"if ZUS has not answered, file the DRA of 2026-10 by the usual deadline (2026-11-20) as an ordinary DRA and pay as usual")
	e.want("the ordinary DRA", e.run("", "books", "zus-dra", "2026-10", "--validate"), "zus/2026/ZUS_DRA_2026-10.xml: DRA 01 10 2026; to pay ")
	e.run("", "books", "zus-paid", "--date", "2026-11-10", "--for", "2026-10", "--as-expected")
	e.run("", "books", "period", "close", "2026-10")
	e.lacks("aga next after the close", e.run("", "next"), "file the DRA of 2026-10")

	// the grant after the close: the korekta, the amend, the overpayment
	t.Setenv("AGA_TODAY", "2026-11-25")
	out = e.run("", "books", "zus-holiday", "2026-10", "--sickness", "exempt", "--reason", "ZUS granted it after the DRA was filed")
	e.want("the grant", out, "file the DRA korekta of 2026-10: aga books zus-dra 2026-10 --validate, then run: aga books period amend 2026-10\n",
		"overpaid for 2026-10 once the DRA with the holiday is filed (a preview): 1926.76 PLN (social 1788.29, Fundusz Pracy 138.47)",
		"RZS-P in eZUS")
	e.want("the korekta", e.run("", "books", "zus-dra", "2026-10", "--validate"), "zus/2026/ZUS_DRA_2026-10.v2.xml: DRA 02 10 2026, 2 RCA (wakacje składkowe)")
	e.want("amend", e.run("", "books", "period", "amend", "2026-10", "--reason", "DRA korekta filed"),
		"zus/2026/ZUS_DRA_2026-10.v2.xml (v2) recorded as filed", "overpaid for 2026-10: 1926.76 PLN (social 1788.29, Fundusz Pracy 138.47)")
	e.want("period show", e.run("", "books", "period", "show", "2026-10"), "overpaid for 2026-10: 1926.76 PLN")
	e.lacks("the export", e.run("", "books", "period", "show", "2026-10", "--json"), "overpaid")
	t.Setenv("AGA_LANG", "pl")
	e.want("the note in Polish", e.run("", "books", "period", "show", "2026-10"), "nadpłata za 2026-10: 1926.76 PLN")
	t.Setenv("AGA_LANG", "en")

	// November: ZUS settles its social contributions and Fundusz Pracy from
	// the overpayment; the health contribution is paid in cash
	t.Setenv("AGA_TODAY", "2026-12-10")
	e.run("", "books", "zus-dra", "2026-11", "--validate")
	e.want("the credit", e.run("", "books", "zus-paid", "--date", "2026-12-10", "--for", "2026-11", "--credit", "--social", "1788.29", "--labour-fund", "138.47"),
		"zus-paid 2026-12-10 for 2026-11 (credit)")
	e.want("the cash rest", e.run("", "books", "zus-paid", "--date", "2026-12-10", "--for", "2026-11", "--as-expected"), "recorded for 2026-11: social 0.00, Fundusz Pracy 0.00, health ")
	e.want("period show 2026-11", e.run("", "books", "period", "show", "2026-11"), "ZUS for 2026-11: 1926.76 settled by ZUS from an overpayment, not deducted")
	e.run("", "books", "period", "close", "2026-11")
	e.want("verify", e.run("", "books", "verify"), "")
}

// TestE2E_HolidayGrantOpenMonth grants a month whose DRA was recorded as
// filed with zus-dra --filed before its close: the korekta, recorded by the
// close
func TestE2E_HolidayGrantOpenMonth(t *testing.T) {
	e := newHolidayE2E(t)
	invoice := fmt.Sprintf(`{"schema":"sale-invoice/v1","number":"FV/2026/09/001","issue_date":"2026-10-02",
		"service_period":{"from":"2026-09-01","to":"2026-09-30"},"currency":"EUR",
		"seller":{"name":"Jan Kowalski","nip":"5555555555"},
		"buyer":{"name":"Example","country":"LT","vat_id":"LT123456789"},
		"items":[{"name":"Software development","quantity":"1","unit":"service","net_price":"5000.00"}],"net_total":"5000.00","vat_treatment":"reverse_charge",
		"source":{"file":"invoice.pdf","sha256":"%x"}}`, sha256.Sum256([]byte("FV/2026/09/001")))
	t.Setenv("AGA_TODAY", "2026-10-05")
	e.run(invoice, "books", "import", "-", "--yes", "--ksef-number", "5555555555-20261002-0A1B2C3D4E5F-01")
	e.run("", "books", "fx-fetch")
	e.run("", "books", "zus-dra", "2026-09", "--validate")
	e.run("", "books", "zus-dra", "2026-09", "--filed")

	e.want("the grant", e.run("", "books", "zus-holiday", "2026-09", "--sickness", "exempt"),
		"file the DRA korekta of 2026-09: aga books zus-dra 2026-09 --validate; closing the month records it\n")
	e.want("the korekta", e.run("", "books", "zus-dra", "2026-09", "--validate"), "zus/2026/ZUS_DRA_2026-09.v2.xml: DRA 02 09 2026, 2 RCA (wakacje składkowe)")
	e.want("close", e.run("", "books", "period", "close", "2026-09"), "zus/2026/ZUS_DRA_2026-09.v2.xml (v2) recorded as filed")
	e.want("verify", e.run("", "books", "verify"), "")
}

// TestE2E_HolidayRefused cancels a pending RWS after its month was closed
// with the ordinary DRA: nothing to correct
func TestE2E_HolidayRefused(t *testing.T) {
	e := newHolidayE2E(t)
	e.run("", "books", "zus-holiday", "2026-10", "--applied", "2026-09-10")
	e.september()
	t.Setenv("AGA_TODAY", "2026-11-05")
	e.run("", "books", "zus-dra", "2026-10", "--validate")
	e.run("", "books", "zus-paid", "--date", "2026-11-10", "--for", "2026-10", "--as-expected")
	e.run("", "books", "period", "close", "2026-10")

	t.Setenv("AGA_TODAY", "2026-11-25")
	out := e.run("", "books", "zus-holiday", "2026-10", "--cancel", "--reason", "ZUS refused the RWS")
	e.want("the cancel", out, "aga's record of the RWS for 2026-10 is cleared; the month's DRA was ordinary all along",
		"If you meant to withdraw an RWS ZUS hasn't decided yet, choose Wycofanie wniosku in eZUS.")
	e.lacks("the cancel", out, "korekta", "period amend")
	e.lacks("aga next", e.run("", "next"), "Check the RWS", "zus-dra 2026-10")
	e.want("verify", e.run("", "books", "verify"), "")
}
