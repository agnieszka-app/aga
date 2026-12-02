package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/ksef"
	"github.com/agnieszka-app/aga/internal/ksef/fake"
)

// walkthroughPurchase is a purchase of testdata/walkthrough/purchases.json
type walkthroughPurchase struct {
	File          string `json:"file"`
	KSeFNumber    string `json:"ksef_number"`
	InvoiceNumber string `json:"invoice_number"`
	SellerNIP     string `json:"seller_nip"`
	SellerName    string `json:"seller_name"`
	IssueDate     string `json:"issue_date"`
	Received      string `json:"received"`
	Net, VAT      string
	Gross         string `json:"gross"`
}

// seedWalkthrough puts the walkthrough's purchases into the fake, each
// received on the day of its KSeF number
func seedWalkthrough(t *testing.T, f *fake.Server) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "walkthrough", "purchases.json"))
	if err != nil {
		t.Fatal(err)
	}
	var list []walkthroughPurchase
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatal(err)
	}
	for _, p := range list {
		xml, err := os.ReadFile(filepath.Join("testdata", "walkthrough", p.File))
		if err != nil {
			t.Fatal(err)
		}
		issued, _ := time.Parse("2006-01-02", p.IssueDate)
		received, _ := time.Parse("20060102", p.Received)
		f.AddPurchase(fake.Purchase{KSeFNumber: p.KSeFNumber, InvoiceNumber: p.InvoiceNumber, SellerNIP: p.SellerNIP,
			SellerName: p.SellerName, Currency: "PLN", IssueDate: issued, Invoicing: received.Add(9 * time.Hour),
			Net: p.Net, VAT: p.VAT, Gross: p.Gross, XML: xml})
	}
}

// the ids the books give the walkthrough's purchases
const (
	wtCoworkOct = "przestrzen-biurowa-sp-z-o-o--PB-0310-2026"
	wtRepairOct = "auto-serwis-kowalczyk-sp-z-o-o--AS-10-112"
	wtCoworkNov = "przestrzen-biurowa-sp-z-o-o--PB-0311-2026"
	wtFuelNov   = "stacja-paliw-mazowsze-sp-z-o-o--FV-2026-11-0815"
	wtBike      = "sklep-rowerowy-szprycha-sp-z-o-o--SR-2026-11-0457"
	wtHotel     = "hotel-pod-lipami-sp-z-o-o--HPL-1108-2026"
	wtLaptop    = "komputery-nowak-sp-z-o-o--KN-2026-11-31"
	wtCoworkKor = "przestrzen-biurowa-sp-z-o-o--PB-K-0311-2026"
	wtRepairKor = "auto-serwis-kowalczyk-sp-z-o-o--AS-K-11-007"
	wtFuelDec   = "stacja-paliw-mazowsze-sp-z-o-o--FV-2026-12-0102"
)

// TestE2E_PurchaseWalkthrough books two months of Polish purchases fetched
// from KSeF: the walk with piped answers, the choices remembered from the
// books, the hints, a correction booked with its lines split, booking again
// and taking out with --replace, and a closed month changed and amended
func TestE2E_PurchaseWalkthrough(t *testing.T) {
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
	seedWalkthrough(t, ksefFake)

	agaBin := getAgaBinary()
	booksDir := filepath.Join(t.TempDir(), "books")
	t.Setenv("AGA_BOOKS_DIR", booksDir)
	call := func(stdin string, args ...string) (string, error) {
		t.Helper()
		cmd := exec.Command(agaBin, append([]string{"--lang", "en"}, args...)...)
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
	expect := func(out string, wants ...string) {
		t.Helper()
		for _, want := range wants {
			if !strings.Contains(out, want) {
				t.Errorf("output lacks %q:\n%s", want, out)
			}
		}
	}
	commits := func() int {
		t.Helper()
		out, err := exec.Command("git", "-C", booksDir, "rev-list", "--count", "HEAD").Output()
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, c := range strings.TrimSpace(string(out)) {
			n = n*10 + int(c-'0')
		}
		return n
	}

	// October: two purchases, the car repair's brakes for a car also used
	// privately; the month filed and closed
	t.Setenv("AGA_TODAY", "2026-10-20")
	run("", "books", "init", "--nip", nip, "--lang", "en", "--health-mode", "current-year", "--start", "2026-10", "--zus-type", "full")
	run("", "ksef", "config", "--token", token, "--env", "test")
	run("", "books", "params", "2026")
	expect(run("", "invoice", "fetch"), "book them one by one: aga invoice book")
	expect(run("y\n1=half\ny\n", "invoice", "book"),
		"Purchase 1 of 2\n", "Purchase:  PB/0310/2026", "Purchase 2 of 2\n",
		"  1. Wymiana klocków hamulcowych, Skoda Octavia WX 12345: net 500.00, VAT 115.00 at 23, half deducted (chosen)\n",
		"✓ booked: 2, skipped: 0; no fetched purchase waits\n")
	t.Setenv("AGA_TODAY", "2026-11-02")
	run("", "books", "zus-paid", "--date", "2026-11-02", "--for", "2026-10", "--as-expected")
	expect(run("", "books", "period", "close", "2026-10"), "tagged period/2026-10")

	// November: the walk through seven purchases, oldest first
	t.Setenv("AGA_TODAY", "2026-11-13")
	expect(run("", "invoice", "fetch"), "book them one by one: aga invoice book")
	before := commits()
	out := run(strings.Join([]string{
		"y",                  // coworking
		"1=half 2=none", "y", // fuel and a hot dog
		"s", "private purchase", // the bike
		"1=none", "y", // the hotel
		"1=asset", "y", // the laptop
		"y",      // the coworking correction, as its invoice
		"y", "N", // the car repair's correction: no default
	}, "\n")+"\n", "invoice", "book")
	expect(out,
		"Purchase 1 of 7\n",
		"  1. Biurko w przestrzeni coworkingowej: net 800.00, VAT 184.00 at 23, deducted in full (as in PB/0310/2026)\n",
		"     hint: line 1 looks like fuel (GTU_02): half if it is for a mixed-use vehicle (art. 86a)\n",
		"     hint: line 1 looks like accommodation (PKWiU 55.10.10.0): none (art. 88 ust. 1 pkt 4), unless bought for resale\n",
		"     hint: line 1 costs 10800.00 PLN net a unit: check whether it is a fixed asset (K_40/K_41)",
		"  1. correction of invoice PB/0310/2026: net -100.00, VAT -23.00 at 23, deducted in full (as in PB/0310/2026)\n",
		"  1. correction of invoice AS/10/112: net -150.00, VAT -34.50 at 23, deduction to choose: 1=full, 1=half or 1=none (the lines of AS/10/112 at 23 differ: Naprawa agregatu prądotwórczego full; Wymiana klocków hamulcowych, Skoda Octavia WX 12345 half)\n",
		"cannot be booked right as one line; book it with its lines split: aga books import-purchase <file>",
		"The books cannot tell some lines; choose first: 1=full, 1=half or 1=none\n",
		"Booked: 5, skipped: 1, left: 1 (aga invoice list --todo):\n  "+wtRepairKor+" (not now)\n")
	order := []string{"PB/0311/2026", "FV/2026/11/0815", "SR/2026/11/0457", "HPL/1108/2026", "KN/2026/11/31", "PB/K/0311/2026", "AS/K/11/007"}
	for i := 1; i < len(order); i++ {
		if strings.Index(out, "Purchase:  "+order[i-1]) > strings.Index(out, "Purchase:  "+order[i]) {
			t.Errorf("%s before %s: the walk goes oldest first", order[i], order[i-1])
		}
	}
	if n := commits() - before; n != 6 {
		t.Errorf("the walk made %d commits, want one per purchase booked or skipped (6)", n)
	}
	if n := strings.Count(out, "problem(s) in the books"); n > 1 {
		t.Errorf("the problems printed %d times, want once at the end:\n%s", n, out)
	}
	expect(run("q\n", "invoice", "book"), "Purchase 1 of 1\n", "left: 1", wtRepairKor+" (stopped)")

	// the car repair's correction lowers line 1 (half) and line 2 (full):
	// booked with its lines split, it lowers the deduction by 11.50 + 11.50
	split := filepath.Join(t.TempDir(), "AS-K-11-007.json")
	if err := os.WriteFile(split, []byte(`{"schema":"domestic-purchase/v1","number":"AS/K/11/007","issue_date":"2026-11-12","sale_date":"2026-10-14",
  "ksef_number":"5213000009-20261112-8B9C0D1E2F3A-77","currency":"PLN",
  "supplier":{"name":"Auto Serwis Kowalczyk Sp. z o.o.","nip":"5213000009"},
  "corrects":{"number":"AS/10/112","issue_date":"2026-10-14"},
  "lines":[{"name":"Wymiana klocków hamulcowych, Skoda Octavia WX 12345","net":"-100.00","vat_rate":"23","vat":"-23.00","deduction":"half"},
    {"name":"Naprawa agregatu prądotwórczego","net":"-50.00","vat_rate":"23","vat":"-11.50"}],
  "net_total":"-150.00","vat_total":"-34.50","gross_total":"-184.50",
  "source":{"file":"AS-K-11-007.pdf","sha256":"`+strings.Repeat("7", 64)+`"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	expect(run("", "books", "import-purchase", split, "--yes"), "Deduction: lowered by 23.00 PLN in 2026-11, the month it was received\n")
	if todo := run("", "invoice", "list", "--todo"); strings.Contains(todo, "AS/K/11/007") {
		t.Errorf("the correction booked with its lines split is still to do:\n%s", todo)
	}
	out, err := call("", "invoice", "book", wtRepairKor, "--yes")
	if err == nil || !strings.Contains(out, "is in the books already") {
		t.Errorf("invoice book of the correction booked with its lines split: %v\n%s", err, out)
	}

	// December: the fuel station's invoice takes November's choices
	t.Setenv("AGA_TODAY", "2026-12-05")
	run("", "invoice", "fetch")
	expect(run("", "invoice", "book", wtFuelDec, "--yes"),
		"  1. Pb95: net 255.00, VAT 58.65 at 23, half deducted (as in FV/2026/11/0815)\n",
		"  2. Hot dog: net 8.13, VAT 0.65 at 8, not deducted (as in FV/2026/11/0815)\n")

	// changing your mind: the hotel booked again and back; the laptop taken
	// out with its payment, then booked again; the bike taken back
	expect(run("", "invoice", "book", wtHotel, "--yes", "--replace", "--reason", "a client paid it back", "--line", "1=full"),
		"deducted in full (chosen), was not deducted", "✓ book "+wtHotel+" again")
	run("", "invoice", "book", wtHotel, "--yes", "--replace", "--reason", "it was not paid back after all", "--line", "1=none")
	run("", "books", "pay", "KN/2026/11/31", "--date", "2026-11-20", "--amount", "13284.00")
	expect(run("", "invoice", "skip", wtLaptop, "--yes", "--replace", "--reason", "bought for another company"),
		"Payment:   13284.00 PLN on 2026-11-20, removed with it\n", "✓ skip "+wtLaptop+" replacing its booking")
	if payments, _ := filepath.Glob(filepath.Join(booksDir, "inputs", "payments", "2026", "purchases", "*KN-2026-11-31*")); len(payments) != 0 {
		t.Errorf("the laptop's payment stays: %v", payments)
	}
	expect(run("", "invoice", "skip", wtLaptop, "--undo"), "do not come back; book it again with aga invoice book "+wtLaptop)
	run("", "invoice", "book", wtLaptop, "--yes", "--line", "1=asset")
	run("", "invoice", "skip", wtBike, "--undo")
	expect(run("q\n", "invoice", "book"), "Purchase 1 of 1\n", "Purchase:  SR/2026/11/0457", wtBike+" (stopped)")

	// the October car repair booked again: closed October changes until it
	// is amended
	out = run("y\n", "invoice", "book", wtRepairOct, "--replace", "--reason", "the generator is in the private garage too", "--line", "2=half")
	expect(out, "This changes a closed month:\n",
		"purchase "+wtRepairOct+" in 2026-10: closed with deduction 126.50 PLN, the inputs now give 92.00 PLN",
		"Correction AS/K/11/007 of this purchase keeps its own choices")
	expect(run("", "next"), "aga books period amend 2026-10")
	run("", "books", "period", "amend", "2026-10", "--reason", "korekta of JPK_V7M filed")

	// the months' VAT: October carries 184.00 + 57.50 + 34.50 into November;
	// November deducts the laptop as a fixed asset and 184.00 + 24.15 - 23.00
	// - 23.00 on the rest; December the fuel's half
	expect(run("", "books", "period", "show", "2026-11"), "P_40 10800  P_41 2484", "P_43 162\n",
		"VAT surplus (nadwyżka) P_53 2922: refund P_54 0, carried to the next month P_62 2922")
	expect(run("", "books", "period", "show", "2026-12"), "P_43 29\n",
		"VAT surplus (nadwyżka) P_53 2951: refund P_54 0, carried to the next month P_62 2951")
	expect(run("", "books", "verify"), "✓ books verify")
}
