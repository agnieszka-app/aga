package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// The aga next walkthroughs start where a user starts, run aga next, check
// everything it prints, then type what it suggests with the placeholders filled
// in, the way a user copies a line from the terminal. The commands run through
// sh in the user's home, so ~/books and quoting work as in a shell.

// newBooksUser gives the test a user of their own: an empty home with
// AGA_BOOKS_DIR at ~/books, git without the developer's config, English
// output and a fake NBP; each test sets the clock with AGA_TODAY
func newBooksUser(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the walkthroughs type POSIX suggestions; the PowerShell walkthrough runs on Windows")
	}
	for _, tool := range []string{"git", "sh"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not installed", tool)
		}
	}
	home := isolateHome(t)
	t.Setenv("AGA_BOOKS_DIR", filepath.Join(home, "books"))
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("AGA_LANG", "en")
	t.Setenv("AGA_NBP_URL", fakeNBP(t))
}

// aga runs "aga <line>" in the user's home and returns what it printed,
// with the home shown as ~; a failing command fails the test, and so does a
// colour code, as the output is a pipe
func aga(t *testing.T, line string) string {
	t.Helper()
	home := os.Getenv("HOME")
	cmd := exec.Command("sh", "-c", `"$AGA_BIN" `+line)
	cmd.Dir = home
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("$ aga %s\n%v\n%s", line, err, out)
	}
	noEscapes(t, out)
	return strings.ReplaceAll(string(out), home, "~")
}

// agaFails runs "aga <line>" like aga, for a command that must fail,
// and returns what it printed; a success fails the test, and so does a colour
// code, as the output is a pipe
func agaFails(t *testing.T, line string) string {
	t.Helper()
	home := os.Getenv("HOME")
	cmd := exec.Command("sh", "-c", `"$AGA_BIN" `+line)
	cmd.Dir = home
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("$ aga %s\nsucceeded, expected a failure\n%s", line, out)
	}
	noEscapes(t, out)
	return strings.ReplaceAll(string(out), home, "~")
}

// write saves a file in the user's home, as the user does with an example
// that aga next shows
func write(t *testing.T, name, content string) {
	t.Helper()
	path := filepath.Join(os.Getenv("HOME"), name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestE2E_Next_FromZero(t *testing.T) {
	newBooksUser(t)

	// january: aga is new
	t.Setenv("AGA_TODAY", "2026-01-20")
	assert.Equal(t, `
Next steps:

1. Create your books
   the books directory ~/books (AGA_BOOKS_DIR) does not exist yet: books init creates it with the books
   the form at https://agnieszka.app/en/start/#books-init asks about your business and builds your books init command, saying where to find each value
   $ aga books init --nip <your NIP> --start 2026-01 --zus-type preferential --preferential-since YYYY-MM --lang en
   $ aga books init --nip <your NIP> --start 2026-01 --zus-type full --sickness --lang en
   $ aga books init --nip <your NIP> --zus-type preferential --business-start YYYY-MM-DD --lang en   # new business
   $ aga books init --nip <your NIP> --zus-type start-relief --business-start YYYY-MM-DD --lang en   # new business, ulga na start
   $ aga books init --nip <your NIP> --start YYYY-07 --register-last-lp 14 --ytd-revenue 126000 --pit-carry 0 --lang en   # mid-year start
   $ aga next   # then see what comes after
   Arguments:
     --nip                 your NIP, 10 digits; must match the seller NIP on your invoices
     --start               first month the books cover (YYYY-MM); earlier months stay with your previous bookkeeping
     --zus-type            your ZUS status from the first month: full (pełny ZUS), preferential (preferencyjny ZUS), start-relief (ulga na start) or small-plus (Mały ZUS Plus)
     --preferential-since  first full month of preferencyjny ZUS, if it began before the books (YYYY-MM; for a start on the 16th, the next month); aga counts the 24 months from it
     --lang                language of the books, saved in config.json: pl (Polish, the default) or en (English); aga config language changes it later
     --sickness            you pay voluntary sickness insurance (chorobowe); leave it out if not
     --business-start      date the business started (YYYY-MM-DD); the books start in its month, or at --start when that is later; ulga na start runs 6 full months from it
     --register-last-lp    mid-year start: last register lp (liczba porządkowa) used this year before --start
     --ytd-revenue         mid-year start: register revenue this year before --start, in PLN
     --pit-carry           mid-year start: PPE deductions not used yet, carried into --start, in PLN
`, aga(t, `next`))
	aga(t, `books init --nip 5555555555 --start 2026-01 --zus-type preferential --preferential-since 2025-03`)

	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-01 · preferencyjny ZUS from 2026-01
Open months: 2026-01 · last closed: none · invoices: 0

Next steps:

1. Connect aga to KSeF
   no KSeF credentials are stored for these books: aga needs them to issue invoices in KSeF (invoice issue) and to fetch the invoices issued to you (invoice fetch)
   a KSeF token or certificate comes from the KSeF taxpayer application (Aplikacja Podatnika KSeF, MCU)
   for trial books on the KSeF test environment add --env test
   $ aga ksef config --token <token>
   $ aga ksef config --cert <ksef.crt> --key <ksef.key> --key-password-file <key-password.txt>
   Arguments:
     --token              a KSeF token generated in the KSeF taxpayer application, with the permissions to issue and read invoices (only to read them, with --read-only)
     --cert               the KSeF certificate file (.crt), requested in the KSeF taxpayer application (MCU), kept outside the books
     --key                the certificate's private key file (.key), kept outside the books
     --key-password-file  a file whose first line is the key's password, kept outside the books

   a) or, while another program issues your invoices, access that only reads: aga drafts and sends nothing
   $ aga ksef config --read-only --token <token>
   Arguments:
     --read-only  access that only reads KSeF, while another program issues your invoices: aga drafts and sends nothing, and a token with only the permission to read invoices is enough
     --token      a KSeF token generated in the KSeF taxpayer application, with the permissions to issue and read invoices (only to read them, with --read-only)

2. Choose the health contribution mode for 2026
   you choose it in the DRA for January 2026, due 2026-02-20; aga computes no składka zdrowotna in 2026 without it
   current-year: each month by this year's revenue less social contributions, rising as thresholds are crossed
   previous-year: the whole year by last year's revenue less social contributions; only if you ran the business all last year
   $ aga books health-mode 2026 --mode current-year
   $ aga books health-mode 2026 --mode previous-year
   Arguments:
     <YYYY>  the year
     --mode  current-year: by this year's revenue, month by month; previous-year: by last year's revenue for the whole year

3. Issue or import your first invoice
   no invoices yet

   a) issue it through aga
   $ aga invoice setup --from <earlier-invoice.xml>   # profile and client from an FA(3) XML
   $ aga invoice new --client <client>
   $ aga invoice issue <number>
   Arguments:
     --from    an FA(3) XML of an invoice you issued earlier (from KSeF or inFakt): the profile and the first client come from it
     --client  id of the client, as invoice client list shows it; the draft starts from its items
     <number>  number of the invoice to send, as invoice new printed it (e.g. FV/2026/10/001)

   b) or import one issued elsewhere, from its PDF
   Write <invoice.json> outside the books (from the invoice PDF or your parser: only what is printed on the invoice):
     {
       "schema": "sale-invoice/v1",
       "number": "FV/2026/01/001",
       "issue_date": "2026-02-05",
       "service_period": {"from": "2026-01-01", "to": "2026-01-31"},
       "currency": "<the invoice's currency, such as EUR>",
       "seller": {"name": "<your name>", "nip": "5555555555"},
       "buyer": {"name": "<client>", "country": "<client's country code>", "vat_id": "<client's EU VAT ID; outside the EU, a tax_id or none>"},
       "items": [{"name": "Software development services", "quantity": "1", "unit": "service", "net_price": "5000.00"}],
       "net_total": "5000.00",
       "vat_treatment": "reverse_charge",
       "source": {"file": "invoice.pdf", "sha256": "<sha256 of the PDF: shasum -a 256 <invoice.pdf>>"}
     }
   $ aga books import <invoice.json> --ksef-number <KSeF number> --yes
   $ aga books fx-fetch   # the NBP rate the invoice needs
   Arguments:
     <invoice.json>  invoice JSON in the sale-invoice/v1 format, kept outside the books; - reads stdin
     --ksef-number   number KSeF gave the invoice; leave it out if you get it later (books set-ksef)
     --yes           import without asking; the summary of the invoice is printed first

4. If you paid ZUS for 2025-12 in 2026-01, record the payment
   ZUS paid in 2026-01 lowers that month's PPE: the social contributions in full, the health contribution by half
   aga does not compute the DRA for 2025-12, as no ZUS status is recorded for it: give the date and amounts of your payment, split as on the DRA your earlier bookkeeping filed
   $ aga books zus-paid --date YYYY-MM-DD --for 2025-12 --social <amount> --labour-fund <amount> --health <amount>
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

5. Record the health contributions declared for 2025
   the rozliczenie roczne of 2025, in the April DRA of 2026, needs the health contributions declared for the whole of 2025
   if the April DRA of 2026 was filed already, take its block XII field 25; else add up the health contributions of the DRAs for 2025-01–2025-12
   $ aga books health-declared 2025 <amount>
   Arguments:
     <YYYY>    the year before the books start
     <amount>  the health contributions declared for the whole year, in PLN: the April DRA's block XII field 25, or the sum of the year's monthly DRAs

6. Wait for 2026-01 to end
   2026-01 ends on 2026-01-31; import its invoices as you issue them and its purchases as you receive them
   $ aga books period show 2026-01
   Arguments:
     <YYYY-MM>  the month

   a) Polish purchases, and sales issued elsewhere: fetch them from KSeF
   $ aga invoice fetch

   b) a service bought from abroad, or a Polish invoice not in KSeF such as a paragon z NIP: import it from its JSON
   $ aga books import-purchase <purchase.json> --yes
   Arguments:
     <purchase.json>  purchase JSON in the purchase-invoice/v1 (from abroad) or domestic-purchase/v1 (Polish) format, kept outside the books; - reads stdin
     --yes            import without asking; the summary of the invoice is printed first
`, aga(t, `next`))
	aga(t, `ksef config --token test-token`)

	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-01 · preferencyjny ZUS from 2026-01
Open months: 2026-01 · last closed: none · invoices: 0
KSeF: prod · token · NIP 5555555555

Next steps:

1. Choose the health contribution mode for 2026
   you choose it in the DRA for January 2026, due 2026-02-20; aga computes no składka zdrowotna in 2026 without it
   current-year: each month by this year's revenue less social contributions, rising as thresholds are crossed
   previous-year: the whole year by last year's revenue less social contributions; only if you ran the business all last year
   $ aga books health-mode 2026 --mode current-year
   $ aga books health-mode 2026 --mode previous-year
   Arguments:
     <YYYY>  the year
     --mode  current-year: by this year's revenue, month by month; previous-year: by last year's revenue for the whole year

2. Issue or import your first invoice
   no invoices yet

   a) issue it through aga
   $ aga invoice setup --from <earlier-invoice.xml>   # profile and client from an FA(3) XML
   $ aga invoice new --client <client>
   $ aga invoice issue <number>
   Arguments:
     --from    an FA(3) XML of an invoice you issued earlier (from KSeF or inFakt): the profile and the first client come from it
     --client  id of the client, as invoice client list shows it; the draft starts from its items
     <number>  number of the invoice to send, as invoice new printed it (e.g. FV/2026/10/001)

   b) or import one issued elsewhere, from its PDF
   Write <invoice.json> outside the books (from the invoice PDF or your parser: only what is printed on the invoice):
     {
       "schema": "sale-invoice/v1",
       "number": "FV/2026/01/001",
       "issue_date": "2026-02-05",
       "service_period": {"from": "2026-01-01", "to": "2026-01-31"},
       "currency": "<the invoice's currency, such as EUR>",
       "seller": {"name": "<your name>", "nip": "5555555555"},
       "buyer": {"name": "<client>", "country": "<client's country code>", "vat_id": "<client's EU VAT ID; outside the EU, a tax_id or none>"},
       "items": [{"name": "Software development services", "quantity": "1", "unit": "service", "net_price": "5000.00"}],
       "net_total": "5000.00",
       "vat_treatment": "reverse_charge",
       "source": {"file": "invoice.pdf", "sha256": "<sha256 of the PDF: shasum -a 256 <invoice.pdf>>"}
     }
   $ aga books import <invoice.json> --ksef-number <KSeF number> --yes
   $ aga books fx-fetch   # the NBP rate the invoice needs
   Arguments:
     <invoice.json>  invoice JSON in the sale-invoice/v1 format, kept outside the books; - reads stdin
     --ksef-number   number KSeF gave the invoice; leave it out if you get it later (books set-ksef)
     --yes           import without asking; the summary of the invoice is printed first

3. If you paid ZUS for 2025-12 in 2026-01, record the payment
   ZUS paid in 2026-01 lowers that month's PPE: the social contributions in full, the health contribution by half
   aga does not compute the DRA for 2025-12, as no ZUS status is recorded for it: give the date and amounts of your payment, split as on the DRA your earlier bookkeeping filed
   $ aga books zus-paid --date YYYY-MM-DD --for 2025-12 --social <amount> --labour-fund <amount> --health <amount>
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

4. Record the health contributions declared for 2025
   the rozliczenie roczne of 2025, in the April DRA of 2026, needs the health contributions declared for the whole of 2025
   if the April DRA of 2026 was filed already, take its block XII field 25; else add up the health contributions of the DRAs for 2025-01–2025-12
   $ aga books health-declared 2025 <amount>
   Arguments:
     <YYYY>    the year before the books start
     <amount>  the health contributions declared for the whole year, in PLN: the April DRA's block XII field 25, or the sum of the year's monthly DRAs

5. Wait for 2026-01 to end
   2026-01 ends on 2026-01-31; import its invoices as you issue them and its purchases as you receive them
   $ aga books period show 2026-01
   Arguments:
     <YYYY-MM>  the month

   a) Polish purchases, and sales issued elsewhere: fetch them from KSeF
   $ aga invoice fetch

   b) a service bought from abroad, or a Polish invoice not in KSeF such as a paragon z NIP: import it from its JSON
   $ aga books import-purchase <purchase.json> --yes
   Arguments:
     <purchase.json>  purchase JSON in the purchase-invoice/v1 (from abroad) or domestic-purchase/v1 (Polish) format, kept outside the books; - reads stdin
     --yes            import without asking; the summary of the invoice is printed first
`, aga(t, `next`))
	aga(t, `books health-mode 2026 --mode current-year`)

	// february: january's invoice is issued
	t.Setenv("AGA_TODAY", "2026-02-05")
	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-01 · preferencyjny ZUS from 2026-01
Open months: 2026-01 · last closed: none · invoices: 0
KSeF: prod · token · NIP 5555555555

Next steps:

1. Issue or import your first invoice
   no invoices yet

   a) issue it through aga
   $ aga invoice setup --from <earlier-invoice.xml>   # profile and client from an FA(3) XML
   $ aga invoice new --client <client>
   $ aga invoice issue <number>
   Arguments:
     --from    an FA(3) XML of an invoice you issued earlier (from KSeF or inFakt): the profile and the first client come from it
     --client  id of the client, as invoice client list shows it; the draft starts from its items
     <number>  number of the invoice to send, as invoice new printed it (e.g. FV/2026/10/001)

   b) or import one issued elsewhere, from its PDF
   Write <invoice.json> outside the books (from the invoice PDF or your parser: only what is printed on the invoice):
     {
       "schema": "sale-invoice/v1",
       "number": "FV/2026/01/001",
       "issue_date": "2026-02-05",
       "service_period": {"from": "2026-01-01", "to": "2026-01-31"},
       "currency": "<the invoice's currency, such as EUR>",
       "seller": {"name": "<your name>", "nip": "5555555555"},
       "buyer": {"name": "<client>", "country": "<client's country code>", "vat_id": "<client's EU VAT ID; outside the EU, a tax_id or none>"},
       "items": [{"name": "Software development services", "quantity": "1", "unit": "service", "net_price": "5000.00"}],
       "net_total": "5000.00",
       "vat_treatment": "reverse_charge",
       "source": {"file": "invoice.pdf", "sha256": "<sha256 of the PDF: shasum -a 256 <invoice.pdf>>"}
     }
   $ aga books import <invoice.json> --ksef-number <KSeF number> --yes
   $ aga books fx-fetch   # the NBP rate the invoice needs
   Arguments:
     <invoice.json>  invoice JSON in the sale-invoice/v1 format, kept outside the books; - reads stdin
     --ksef-number   number KSeF gave the invoice; leave it out if you get it later (books set-ksef)
     --yes           import without asking; the summary of the invoice is printed first

2. If you paid ZUS for 2025-12 in 2026-01, record the payment
   ZUS paid in 2026-01 lowers that month's PPE: the social contributions in full, the health contribution by half
   aga does not compute the DRA for 2025-12, as no ZUS status is recorded for it: give the date and amounts of your payment, split as on the DRA your earlier bookkeeping filed
   $ aga books zus-paid --date YYYY-MM-DD --for 2025-12 --social <amount> --labour-fund <amount> --health <amount>
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

3. Record the health contributions declared for 2025
   the rozliczenie roczne of 2025, in the April DRA of 2026, needs the health contributions declared for the whole of 2025
   if the April DRA of 2026 was filed already, take its block XII field 25; else add up the health contributions of the DRAs for 2025-01–2025-12
   $ aga books health-declared 2025 <amount>
   Arguments:
     <YYYY>    the year before the books start
     <amount>  the health contributions declared for the whole year, in PLN: the April DRA's block XII field 25, or the sum of the year's monthly DRAs

4. Pay ZUS for 2026-01 and record it
   expected DRA for 2026-01 (due 2026-02-20): social contributions 420.86, Fundusz Pracy 0.00, health contribution 498.35
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-01 --as-expected
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-01 --social 420.86 --labour-fund 0.00 --health 498.35   # if you paid other amounts
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --as-expected  record the rest of the expected DRA (all of it when nothing is recorded yet); the amounts are written into the payment
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

5. File 2026-01 and close it
   2026-01 has no invoices: if you issued none, it is complete; PPE and DRA are due on 2026-02-20, JPK_V7M on 2026-02-25
   $ aga invoice fetch                      # first: what KSeF has for the month
   $ aga books period show 2026-01          # the figures to file
   $ aga books period show 2026-01 --json   # for a JPK/VAT-UE transformer
   $ aga books period close 2026-01         # after filing
   Arguments:
     <YYYY-MM>  the month
     --json     print the period/v1 JSON instead of the summary
`, aga(t, `next`))
	write(t, "invoice.json", `{
  "schema": "sale-invoice/v1",
  "number": "FV/2026/01/001",
  "issue_date": "2026-02-05",
  "service_period": {"from": "2026-01-01", "to": "2026-01-31"},
  "currency": "EUR",
  "seller": {"name": "Jan Kowalski", "nip": "5555555555"},
  "buyer": {"name": "UAB Example", "country": "LT", "vat_id": "LT123456789"},
  "items": [{"name": "Software development services", "quantity": "1", "unit": "service", "net_price": "5000.00"}],
  "net_total": "5000.00",
  "vat_treatment": "reverse_charge",
  "source": {"file": "invoice.pdf", "sha256": "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"}
}
`)
	aga(t, `books import invoice.json --ksef-number 5555555555-20260205-0A1B2C3D4E5F-01 --yes`)
	aga(t, `books fx-fetch`)

	// the client pays, ZUS is due
	t.Setenv("AGA_TODAY", "2026-02-20")
	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-01 · preferencyjny ZUS from 2026-01
Open months: 2026-01 · last closed: none · invoices: 1
KSeF: prod · token · NIP 5555555555

Next steps:

1. Record payments when they arrive
   invoice FV/2026/01/001: 5000.00 EUR not paid yet
   $ aga books pay FV/2026/01/001 --date YYYY-MM-DD --amount 5000.00
   Arguments:
     <invoice>  invoice number, as printed on the invoice (e.g. FV/2026/09/001)
     --date     date of the payment (YYYY-MM-DD): when the money arrived on your account, or when you paid a purchase
     --amount   amount paid, in the document currency (gross for a Polish purchase); a part payment is fine

2. If you paid ZUS for 2025-12 in 2026-01, record the payment
   ZUS paid in 2026-01 lowers that month's PPE: the social contributions in full, the health contribution by half
   aga does not compute the DRA for 2025-12, as no ZUS status is recorded for it: give the date and amounts of your payment, split as on the DRA your earlier bookkeeping filed
   $ aga books zus-paid --date YYYY-MM-DD --for 2025-12 --social <amount> --labour-fund <amount> --health <amount>
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

3. Record the health contributions declared for 2025
   the rozliczenie roczne of 2025, in the April DRA of 2026, needs the health contributions declared for the whole of 2025
   if the April DRA of 2026 was filed already, take its block XII field 25; else add up the health contributions of the DRAs for 2025-01–2025-12
   $ aga books health-declared 2025 <amount>
   Arguments:
     <YYYY>    the year before the books start
     <amount>  the health contributions declared for the whole year, in PLN: the April DRA's block XII field 25, or the sum of the year's monthly DRAs

4. Pay ZUS for 2026-01 and record it
   expected DRA for 2026-01 (due 2026-02-20): social contributions 420.86, Fundusz Pracy 0.00, health contribution 498.35
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-01 --as-expected
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-01 --social 420.86 --labour-fund 0.00 --health 498.35   # if you paid other amounts
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --as-expected  record the rest of the expected DRA (all of it when nothing is recorded yet); the amounts are written into the payment
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

5. File 2026-01 and close it
   2026-01 is complete: PPE and DRA are due on 2026-02-20, JPK_V7M and VAT-UE on 2026-02-25
   $ aga invoice fetch                      # first: what KSeF has for the month
   $ aga books period show 2026-01          # the figures to file
   $ aga books period show 2026-01 --json   # for a JPK/VAT-UE transformer
   $ aga books period close 2026-01         # after filing
   Arguments:
     <YYYY-MM>  the month
     --json     print the period/v1 JSON instead of the summary
`, aga(t, `next`))
	aga(t, `books pay FV/2026/01/001 --date 2026-02-16 --amount 5000.00`)

	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-01 · preferencyjny ZUS from 2026-01
Open months: 2026-01 to 2026-02 · last closed: none · invoices: 1
KSeF: prod · token · NIP 5555555555

Next steps:

1. Fetch the NBP exchange rates
   EUR rate for 2026-02-16: not fetched yet (run: aga books fx-fetch)
   $ aga books fx-fetch

2. If you paid ZUS for 2025-12 in 2026-01, record the payment
   ZUS paid in 2026-01 lowers that month's PPE: the social contributions in full, the health contribution by half
   aga does not compute the DRA for 2025-12, as no ZUS status is recorded for it: give the date and amounts of your payment, split as on the DRA your earlier bookkeeping filed
   $ aga books zus-paid --date YYYY-MM-DD --for 2025-12 --social <amount> --labour-fund <amount> --health <amount>
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

3. Record the health contributions declared for 2025
   the rozliczenie roczne of 2025, in the April DRA of 2026, needs the health contributions declared for the whole of 2025
   if the April DRA of 2026 was filed already, take its block XII field 25; else add up the health contributions of the DRAs for 2025-01–2025-12
   $ aga books health-declared 2025 <amount>
   Arguments:
     <YYYY>    the year before the books start
     <amount>  the health contributions declared for the whole year, in PLN: the April DRA's block XII field 25, or the sum of the year's monthly DRAs

4. Pay ZUS for 2026-01 and record it
   expected DRA for 2026-01 (due 2026-02-20): social contributions 420.86, Fundusz Pracy 0.00, health contribution 498.35
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-01 --as-expected
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-01 --social 420.86 --labour-fund 0.00 --health 498.35   # if you paid other amounts
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --as-expected  record the rest of the expected DRA (all of it when nothing is recorded yet); the amounts are written into the payment
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

5. File 2026-01 and close it
   2026-01 is complete: PPE and DRA are due on 2026-02-20, JPK_V7M and VAT-UE on 2026-02-25
   $ aga invoice fetch                      # first: what KSeF has for the month
   $ aga books period show 2026-01          # the figures to file
   $ aga books period show 2026-01 --json   # for a JPK/VAT-UE transformer
   $ aga books period close 2026-01         # after filing
   Arguments:
     <YYYY-MM>  the month
     --json     print the period/v1 JSON instead of the summary
`, aga(t, `next`))
	aga(t, `books fx-fetch`)

	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-01 · preferencyjny ZUS from 2026-01
Open months: 2026-01 to 2026-02 · last closed: none · invoices: 1
KSeF: prod · token · NIP 5555555555

Next steps:

1. If you paid ZUS for 2025-12 in 2026-01, record the payment
   ZUS paid in 2026-01 lowers that month's PPE: the social contributions in full, the health contribution by half
   aga does not compute the DRA for 2025-12, as no ZUS status is recorded for it: give the date and amounts of your payment, split as on the DRA your earlier bookkeeping filed
   $ aga books zus-paid --date YYYY-MM-DD --for 2025-12 --social <amount> --labour-fund <amount> --health <amount>
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

2. Record the health contributions declared for 2025
   the rozliczenie roczne of 2025, in the April DRA of 2026, needs the health contributions declared for the whole of 2025
   if the April DRA of 2026 was filed already, take its block XII field 25; else add up the health contributions of the DRAs for 2025-01–2025-12
   $ aga books health-declared 2025 <amount>
   Arguments:
     <YYYY>    the year before the books start
     <amount>  the health contributions declared for the whole year, in PLN: the April DRA's block XII field 25, or the sum of the year's monthly DRAs

3. Pay ZUS for 2026-01 and record it
   expected DRA for 2026-01 (due 2026-02-20): social contributions 420.86, Fundusz Pracy 0.00, health contribution 498.35
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-01 --as-expected
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-01 --social 420.86 --labour-fund 0.00 --health 498.35   # if you paid other amounts
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --as-expected  record the rest of the expected DRA (all of it when nothing is recorded yet); the amounts are written into the payment
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

4. File 2026-01 and close it
   2026-01 is complete: PPE and DRA are due on 2026-02-20, JPK_V7M and VAT-UE on 2026-02-25
   $ aga invoice fetch                      # first: what KSeF has for the month
   $ aga books period show 2026-01          # the figures to file
   $ aga books period show 2026-01 --json   # for a JPK/VAT-UE transformer
   $ aga books period close 2026-01         # after filing
   Arguments:
     <YYYY-MM>  the month
     --json     print the period/v1 JSON instead of the summary
`, aga(t, `next`))
	aga(t, `books zus-paid --date 2026-02-20 --for 2026-01 --as-expected`)

	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-01 · preferencyjny ZUS from 2026-01
Open months: 2026-01 to 2026-02 · last closed: none · invoices: 1
KSeF: prod · token · NIP 5555555555

Next steps:

1. If you paid ZUS for 2025-12 in 2026-01, record the payment
   ZUS paid in 2026-01 lowers that month's PPE: the social contributions in full, the health contribution by half
   aga does not compute the DRA for 2025-12, as no ZUS status is recorded for it: give the date and amounts of your payment, split as on the DRA your earlier bookkeeping filed
   $ aga books zus-paid --date YYYY-MM-DD --for 2025-12 --social <amount> --labour-fund <amount> --health <amount>
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

2. Record the health contributions declared for 2025
   the rozliczenie roczne of 2025, in the April DRA of 2026, needs the health contributions declared for the whole of 2025
   if the April DRA of 2026 was filed already, take its block XII field 25; else add up the health contributions of the DRAs for 2025-01–2025-12
   $ aga books health-declared 2025 <amount>
   Arguments:
     <YYYY>    the year before the books start
     <amount>  the health contributions declared for the whole year, in PLN: the April DRA's block XII field 25, or the sum of the year's monthly DRAs

3. File 2026-01 and close it
   2026-01 is complete: PPE and DRA are due on 2026-02-20, JPK_V7M and VAT-UE on 2026-02-25
   $ aga invoice fetch                      # first: what KSeF has for the month
   $ aga books period show 2026-01          # the figures to file
   $ aga books period show 2026-01 --json   # for a JPK/VAT-UE transformer
   $ aga books period close 2026-01         # after filing
   Arguments:
     <YYYY-MM>  the month
     --json     print the period/v1 JSON instead of the summary
`, aga(t, `next`))
	aga(t, `books period close 2026-01`)

	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-01 · preferencyjny ZUS from 2026-01
Open months: 2026-02 · last closed: 2026-01 · invoices: 1
KSeF: prod · token · NIP 5555555555

Next steps:

1. Record the health contributions declared for 2025
   the rozliczenie roczne of 2025, in the April DRA of 2026, needs the health contributions declared for the whole of 2025
   if the April DRA of 2026 was filed already, take its block XII field 25; else add up the health contributions of the DRAs for 2025-01–2025-12
   $ aga books health-declared 2025 <amount>
   Arguments:
     <YYYY>    the year before the books start
     <amount>  the health contributions declared for the whole year, in PLN: the April DRA's block XII field 25, or the sum of the year's monthly DRAs

2. Wait for 2026-02 to end
   2026-02 ends on 2026-02-28; import its invoices as you issue them and its purchases as you receive them
   $ aga books period show 2026-02
   Arguments:
     <YYYY-MM>  the month

   a) Polish purchases, and sales issued elsewhere: fetch them from KSeF
   $ aga invoice fetch

   b) a service bought from abroad, or a Polish invoice not in KSeF such as a paragon z NIP: import it from its JSON
   $ aga books import-purchase <purchase.json> --yes
   Arguments:
     <purchase.json>  purchase JSON in the purchase-invoice/v1 (from abroad) or domestic-purchase/v1 (Polish) format, kept outside the books; - reads stdin
     --yes            import without asking; the summary of the invoice is printed first
`, aga(t, `next`))
}

func TestE2E_Next_MidYear(t *testing.T) {
	newBooksUser(t)

	// july: aga takes over from the previous bookkeeping
	t.Setenv("AGA_TODAY", "2026-07-10")
	assert.Equal(t, `
Next steps:

1. Create your books
   the books directory ~/books (AGA_BOOKS_DIR) does not exist yet: books init creates it with the books
   the form at https://agnieszka.app/en/start/#books-init asks about your business and builds your books init command, saying where to find each value
   $ aga books init --nip <your NIP> --start 2026-01 --zus-type preferential --preferential-since YYYY-MM --lang en
   $ aga books init --nip <your NIP> --start 2026-01 --zus-type full --sickness --lang en
   $ aga books init --nip <your NIP> --zus-type preferential --business-start YYYY-MM-DD --lang en   # new business
   $ aga books init --nip <your NIP> --zus-type start-relief --business-start YYYY-MM-DD --lang en   # new business, ulga na start
   $ aga books init --nip <your NIP> --start YYYY-07 --register-last-lp 14 --ytd-revenue 126000 --pit-carry 0 --lang en   # mid-year start
   $ aga next   # then see what comes after
   Arguments:
     --nip                 your NIP, 10 digits; must match the seller NIP on your invoices
     --start               first month the books cover (YYYY-MM); earlier months stay with your previous bookkeeping
     --zus-type            your ZUS status from the first month: full (pełny ZUS), preferential (preferencyjny ZUS), start-relief (ulga na start) or small-plus (Mały ZUS Plus)
     --preferential-since  first full month of preferencyjny ZUS, if it began before the books (YYYY-MM; for a start on the 16th, the next month); aga counts the 24 months from it
     --lang                language of the books, saved in config.json: pl (Polish, the default) or en (English); aga config language changes it later
     --sickness            you pay voluntary sickness insurance (chorobowe); leave it out if not
     --business-start      date the business started (YYYY-MM-DD); the books start in its month, or at --start when that is later; ulga na start runs 6 full months from it
     --register-last-lp    mid-year start: last register lp (liczba porządkowa) used this year before --start
     --ytd-revenue         mid-year start: register revenue this year before --start, in PLN
     --pit-carry           mid-year start: PPE deductions not used yet, carried into --start, in PLN
`, aga(t, `next`))
	aga(t, `books init --nip 5555555555 --start 2026-07 --register-last-lp 14 --ytd-revenue 126000 --pit-carry 0`)
	aga(t, `ksef config --token test-token`)

	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-07 · pełny ZUS from 2026-07
Open months: 2026-07 · last closed: none · invoices: 0
KSeF: prod · token · NIP 5555555555

Next steps:

1. Choose the health contribution mode for 2026
   you chose it in the DRA for January 2026; aga computes no składka zdrowotna in 2026 without it
   current-year: each month by this year's revenue less social contributions, rising as thresholds are crossed
   previous-year: the whole year by last year's revenue less social contributions; only if you ran the business all last year
   $ aga books health-mode 2026 --mode current-year
   $ aga books health-mode 2026 --mode previous-year
   Arguments:
     <YYYY>  the year
     --mode  current-year: by this year's revenue, month by month; previous-year: by last year's revenue for the whole year

2. Issue or import your first invoice
   no invoices yet

   a) issue it through aga
   $ aga invoice setup --from <earlier-invoice.xml>   # profile and client from an FA(3) XML
   $ aga invoice new --client <client>
   $ aga invoice issue <number>
   Arguments:
     --from    an FA(3) XML of an invoice you issued earlier (from KSeF or inFakt): the profile and the first client come from it
     --client  id of the client, as invoice client list shows it; the draft starts from its items
     <number>  number of the invoice to send, as invoice new printed it (e.g. FV/2026/10/001)

   b) or import one issued elsewhere, from its PDF
   Write <invoice.json> outside the books (from the invoice PDF or your parser: only what is printed on the invoice):
     {
       "schema": "sale-invoice/v1",
       "number": "FV/2026/07/001",
       "issue_date": "2026-08-05",
       "service_period": {"from": "2026-07-01", "to": "2026-07-31"},
       "currency": "<the invoice's currency, such as EUR>",
       "seller": {"name": "<your name>", "nip": "5555555555"},
       "buyer": {"name": "<client>", "country": "<client's country code>", "vat_id": "<client's EU VAT ID; outside the EU, a tax_id or none>"},
       "items": [{"name": "Software development services", "quantity": "1", "unit": "service", "net_price": "5000.00"}],
       "net_total": "5000.00",
       "vat_treatment": "reverse_charge",
       "source": {"file": "invoice.pdf", "sha256": "<sha256 of the PDF: shasum -a 256 <invoice.pdf>>"}
     }
   $ aga books import <invoice.json> --ksef-number <KSeF number> --yes
   $ aga books fx-fetch   # the NBP rate the invoice needs
   Arguments:
     <invoice.json>  invoice JSON in the sale-invoice/v1 format, kept outside the books; - reads stdin
     --ksef-number   number KSeF gave the invoice; leave it out if you get it later (books set-ksef)
     --yes           import without asking; the summary of the invoice is printed first

3. If you paid ZUS for 2026-06 in 2026-07, record the payment
   ZUS paid in 2026-07 lowers that month's PPE: the social contributions in full, the health contribution by half
   aga does not compute the DRA for 2026-06, as no ZUS status is recorded for it: give the date and amounts of your payment, split as on the DRA your earlier bookkeeping filed
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-06 --social <amount> --labour-fund <amount> --health <amount>
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

4. Wait for 2026-07 to end
   2026-07 ends on 2026-07-31; import its invoices as you issue them and its purchases as you receive them
   $ aga books period show 2026-07
   Arguments:
     <YYYY-MM>  the month

   a) Polish purchases, and sales issued elsewhere: fetch them from KSeF
   $ aga invoice fetch

   b) a service bought from abroad, or a Polish invoice not in KSeF such as a paragon z NIP: import it from its JSON
   $ aga books import-purchase <purchase.json> --yes
   Arguments:
     <purchase.json>  purchase JSON in the purchase-invoice/v1 (from abroad) or domestic-purchase/v1 (Polish) format, kept outside the books; - reads stdin
     --yes            import without asking; the summary of the invoice is printed first
`, aga(t, `next`))

	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-07 · pełny ZUS from 2026-07
Open months: 2026-07 · last closed: none · invoices: 0
KSeF: prod · token · NIP 5555555555

Next steps:

1. Choose the health contribution mode for 2026
   you chose it in the DRA for January 2026; aga computes no składka zdrowotna in 2026 without it
   current-year: each month by this year's revenue less social contributions, rising as thresholds are crossed
   previous-year: the whole year by last year's revenue less social contributions; only if you ran the business all last year
   $ aga books health-mode 2026 --mode current-year
   $ aga books health-mode 2026 --mode previous-year
   Arguments:
     <YYYY>  the year
     --mode  current-year: by this year's revenue, month by month; previous-year: by last year's revenue for the whole year

2. Issue or import your first invoice
   no invoices yet

   a) issue it through aga
   $ aga invoice setup --from <earlier-invoice.xml>   # profile and client from an FA(3) XML
   $ aga invoice new --client <client>
   $ aga invoice issue <number>
   Arguments:
     --from    an FA(3) XML of an invoice you issued earlier (from KSeF or inFakt): the profile and the first client come from it
     --client  id of the client, as invoice client list shows it; the draft starts from its items
     <number>  number of the invoice to send, as invoice new printed it (e.g. FV/2026/10/001)

   b) or import one issued elsewhere, from its PDF
   Write <invoice.json> outside the books (from the invoice PDF or your parser: only what is printed on the invoice):
     {
       "schema": "sale-invoice/v1",
       "number": "FV/2026/07/001",
       "issue_date": "2026-08-05",
       "service_period": {"from": "2026-07-01", "to": "2026-07-31"},
       "currency": "<the invoice's currency, such as EUR>",
       "seller": {"name": "<your name>", "nip": "5555555555"},
       "buyer": {"name": "<client>", "country": "<client's country code>", "vat_id": "<client's EU VAT ID; outside the EU, a tax_id or none>"},
       "items": [{"name": "Software development services", "quantity": "1", "unit": "service", "net_price": "5000.00"}],
       "net_total": "5000.00",
       "vat_treatment": "reverse_charge",
       "source": {"file": "invoice.pdf", "sha256": "<sha256 of the PDF: shasum -a 256 <invoice.pdf>>"}
     }
   $ aga books import <invoice.json> --ksef-number <KSeF number> --yes
   $ aga books fx-fetch   # the NBP rate the invoice needs
   Arguments:
     <invoice.json>  invoice JSON in the sale-invoice/v1 format, kept outside the books; - reads stdin
     --ksef-number   number KSeF gave the invoice; leave it out if you get it later (books set-ksef)
     --yes           import without asking; the summary of the invoice is printed first

3. If you paid ZUS for 2026-06 in 2026-07, record the payment
   ZUS paid in 2026-07 lowers that month's PPE: the social contributions in full, the health contribution by half
   aga does not compute the DRA for 2026-06, as no ZUS status is recorded for it: give the date and amounts of your payment, split as on the DRA your earlier bookkeeping filed
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-06 --social <amount> --labour-fund <amount> --health <amount>
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

4. Wait for 2026-07 to end
   2026-07 ends on 2026-07-31; import its invoices as you issue them and its purchases as you receive them
   $ aga books period show 2026-07
   Arguments:
     <YYYY-MM>  the month

   a) Polish purchases, and sales issued elsewhere: fetch them from KSeF
   $ aga invoice fetch

   b) a service bought from abroad, or a Polish invoice not in KSeF such as a paragon z NIP: import it from its JSON
   $ aga books import-purchase <purchase.json> --yes
   Arguments:
     <purchase.json>  purchase JSON in the purchase-invoice/v1 (from abroad) or domestic-purchase/v1 (Polish) format, kept outside the books; - reads stdin
     --yes            import without asking; the summary of the invoice is printed first
`, aga(t, `next`))
	aga(t, `books health-mode 2026 --mode current-year`)

	// august: july's invoice is issued
	t.Setenv("AGA_TODAY", "2026-08-05")
	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-07 · pełny ZUS from 2026-07
Open months: 2026-07 · last closed: none · invoices: 0
KSeF: prod · token · NIP 5555555555

Next steps:

1. Issue or import your first invoice
   no invoices yet

   a) issue it through aga
   $ aga invoice setup --from <earlier-invoice.xml>   # profile and client from an FA(3) XML
   $ aga invoice new --client <client>
   $ aga invoice issue <number>
   Arguments:
     --from    an FA(3) XML of an invoice you issued earlier (from KSeF or inFakt): the profile and the first client come from it
     --client  id of the client, as invoice client list shows it; the draft starts from its items
     <number>  number of the invoice to send, as invoice new printed it (e.g. FV/2026/10/001)

   b) or import one issued elsewhere, from its PDF
   Write <invoice.json> outside the books (from the invoice PDF or your parser: only what is printed on the invoice):
     {
       "schema": "sale-invoice/v1",
       "number": "FV/2026/07/001",
       "issue_date": "2026-08-05",
       "service_period": {"from": "2026-07-01", "to": "2026-07-31"},
       "currency": "<the invoice's currency, such as EUR>",
       "seller": {"name": "<your name>", "nip": "5555555555"},
       "buyer": {"name": "<client>", "country": "<client's country code>", "vat_id": "<client's EU VAT ID; outside the EU, a tax_id or none>"},
       "items": [{"name": "Software development services", "quantity": "1", "unit": "service", "net_price": "5000.00"}],
       "net_total": "5000.00",
       "vat_treatment": "reverse_charge",
       "source": {"file": "invoice.pdf", "sha256": "<sha256 of the PDF: shasum -a 256 <invoice.pdf>>"}
     }
   $ aga books import <invoice.json> --ksef-number <KSeF number> --yes
   $ aga books fx-fetch   # the NBP rate the invoice needs
   Arguments:
     <invoice.json>  invoice JSON in the sale-invoice/v1 format, kept outside the books; - reads stdin
     --ksef-number   number KSeF gave the invoice; leave it out if you get it later (books set-ksef)
     --yes           import without asking; the summary of the invoice is printed first

2. If you paid ZUS for 2026-06 in 2026-07, record the payment
   ZUS paid in 2026-07 lowers that month's PPE: the social contributions in full, the health contribution by half
   aga does not compute the DRA for 2026-06, as no ZUS status is recorded for it: give the date and amounts of your payment, split as on the DRA your earlier bookkeeping filed
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-06 --social <amount> --labour-fund <amount> --health <amount>
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

3. Pay ZUS for 2026-07 and record it
   expected DRA for 2026-07 (due 2026-08-20): social contributions 1649.82, Fundusz Pracy 138.47, health contribution 830.58
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-07 --as-expected
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-07 --social 1649.82 --labour-fund 138.47 --health 830.58   # if you paid other amounts
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --as-expected  record the rest of the expected DRA (all of it when nothing is recorded yet); the amounts are written into the payment
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

4. File 2026-07 and close it
   2026-07 has no invoices: if you issued none, it is complete; PPE and DRA are due on 2026-08-20, JPK_V7M on 2026-08-25
   $ aga invoice fetch                      # first: what KSeF has for the month
   $ aga books period show 2026-07          # the figures to file
   $ aga books period show 2026-07 --json   # for a JPK/VAT-UE transformer
   $ aga books zus-dra 2026-07 --html --compare FILE.xml   # or compare aga's DRA with another program's file
   $ aga books period close 2026-07         # after filing
   Arguments:
     <YYYY-MM>  the month
     --json     print the period/v1 JSON instead of the summary
     --html     show the month's DRA as its form in HTML, recording nothing; what the settings lack is a warning, not a refusal
     --compare  another program's KEDU file of the month, an export from ePłatnik for one: every field that differs is marked on the page with its value, and each document is summed up in the terminal
`, aga(t, `next`))
	write(t, "invoice.json", `{
  "schema": "sale-invoice/v1",
  "number": "FV/2026/07/001",
  "issue_date": "2026-08-05",
  "service_period": {"from": "2026-07-01", "to": "2026-07-31"},
  "currency": "EUR",
  "seller": {"name": "Jan Kowalski", "nip": "5555555555"},
  "buyer": {"name": "UAB Example", "country": "LT", "vat_id": "LT123456789"},
  "items": [{"name": "Software development services", "quantity": "1", "unit": "service", "net_price": "5000.00"}],
  "net_total": "5000.00",
  "vat_treatment": "reverse_charge",
  "source": {"file": "invoice.pdf", "sha256": "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"}
}
`)
	aga(t, `books import invoice.json --ksef-number 5555555555-20260805-0A1B2C3D4E5F-01 --yes`)
	aga(t, `books fx-fetch`)

	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-07 · pełny ZUS from 2026-07
Open months: 2026-07 · last closed: none · invoices: 1
KSeF: prod · token · NIP 5555555555

Next steps:

1. Record payments when they arrive
   invoice FV/2026/07/001: 5000.00 EUR not paid yet
   $ aga books pay FV/2026/07/001 --date YYYY-MM-DD --amount 5000.00
   Arguments:
     <invoice>  invoice number, as printed on the invoice (e.g. FV/2026/09/001)
     --date     date of the payment (YYYY-MM-DD): when the money arrived on your account, or when you paid a purchase
     --amount   amount paid, in the document currency (gross for a Polish purchase); a part payment is fine

2. If you paid ZUS for 2026-06 in 2026-07, record the payment
   ZUS paid in 2026-07 lowers that month's PPE: the social contributions in full, the health contribution by half
   aga does not compute the DRA for 2026-06, as no ZUS status is recorded for it: give the date and amounts of your payment, split as on the DRA your earlier bookkeeping filed
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-06 --social <amount> --labour-fund <amount> --health <amount>
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

3. Pay ZUS for 2026-07 and record it
   expected DRA for 2026-07 (due 2026-08-20): social contributions 1649.82, Fundusz Pracy 138.47, health contribution 830.58
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-07 --as-expected
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-07 --social 1649.82 --labour-fund 138.47 --health 830.58   # if you paid other amounts
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --as-expected  record the rest of the expected DRA (all of it when nothing is recorded yet); the amounts are written into the payment
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

4. File 2026-07 and close it
   2026-07 is complete: PPE and DRA are due on 2026-08-20, JPK_V7M and VAT-UE on 2026-08-25
   $ aga invoice fetch                      # first: what KSeF has for the month
   $ aga books period show 2026-07          # the figures to file
   $ aga books period show 2026-07 --json   # for a JPK/VAT-UE transformer
   $ aga books zus-dra 2026-07 --html --compare FILE.xml   # or compare aga's DRA with another program's file
   $ aga books period close 2026-07         # after filing
   Arguments:
     <YYYY-MM>  the month
     --json     print the period/v1 JSON instead of the summary
     --html     show the month's DRA as its form in HTML, recording nothing; what the settings lack is a warning, not a refusal
     --compare  another program's KEDU file of the month, an export from ePłatnik for one: every field that differs is marked on the page with its value, and each document is summed up in the terminal
`, aga(t, `next`))
	aga(t, `books zus-paid --date 2026-08-05 --for 2026-07 --social 1649.82 --labour-fund 138.47 --health 830.58`)
	aga(t, `books period close 2026-07`)

	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-07 · pełny ZUS from 2026-07
Open months: 2026-08 · last closed: 2026-07 · invoices: 1
KSeF: prod · token · NIP 5555555555

Next steps:

1. Record payments when they arrive
   invoice FV/2026/07/001: 5000.00 EUR not paid yet
   $ aga books pay FV/2026/07/001 --date YYYY-MM-DD --amount 5000.00
   Arguments:
     <invoice>  invoice number, as printed on the invoice (e.g. FV/2026/09/001)
     --date     date of the payment (YYYY-MM-DD): when the money arrived on your account, or when you paid a purchase
     --amount   amount paid, in the document currency (gross for a Polish purchase); a part payment is fine

2. Wait for 2026-08 to end
   2026-08 ends on 2026-08-31; import its invoices as you issue them and its purchases as you receive them
   $ aga books period show 2026-08
   Arguments:
     <YYYY-MM>  the month

   a) Polish purchases, and sales issued elsewhere: fetch them from KSeF
   $ aga invoice fetch

   b) a service bought from abroad, or a Polish invoice not in KSeF such as a paragon z NIP: import it from its JSON
   $ aga books import-purchase <purchase.json> --yes
   Arguments:
     <purchase.json>  purchase JSON in the purchase-invoice/v1 (from abroad) or domestic-purchase/v1 (Polish) format, kept outside the books; - reads stdin
     --yes            import without asking; the summary of the invoice is printed first
`, aga(t, `next`))
}

func TestE2E_Next_StartRelief(t *testing.T) {
	newBooksUser(t)

	// a new business, started on 16 february
	t.Setenv("AGA_TODAY", "2026-02-20")
	assert.Equal(t, `
Next steps:

1. Create your books
   the books directory ~/books (AGA_BOOKS_DIR) does not exist yet: books init creates it with the books
   the form at https://agnieszka.app/en/start/#books-init asks about your business and builds your books init command, saying where to find each value
   $ aga books init --nip <your NIP> --start 2026-01 --zus-type preferential --preferential-since YYYY-MM --lang en
   $ aga books init --nip <your NIP> --start 2026-01 --zus-type full --sickness --lang en
   $ aga books init --nip <your NIP> --zus-type preferential --business-start YYYY-MM-DD --lang en   # new business
   $ aga books init --nip <your NIP> --zus-type start-relief --business-start YYYY-MM-DD --lang en   # new business, ulga na start
   $ aga books init --nip <your NIP> --start YYYY-07 --register-last-lp 14 --ytd-revenue 126000 --pit-carry 0 --lang en   # mid-year start
   $ aga next   # then see what comes after
   Arguments:
     --nip                 your NIP, 10 digits; must match the seller NIP on your invoices
     --start               first month the books cover (YYYY-MM); earlier months stay with your previous bookkeeping
     --zus-type            your ZUS status from the first month: full (pełny ZUS), preferential (preferencyjny ZUS), start-relief (ulga na start) or small-plus (Mały ZUS Plus)
     --preferential-since  first full month of preferencyjny ZUS, if it began before the books (YYYY-MM; for a start on the 16th, the next month); aga counts the 24 months from it
     --lang                language of the books, saved in config.json: pl (Polish, the default) or en (English); aga config language changes it later
     --sickness            you pay voluntary sickness insurance (chorobowe); leave it out if not
     --business-start      date the business started (YYYY-MM-DD); the books start in its month, or at --start when that is later; ulga na start runs 6 full months from it
     --register-last-lp    mid-year start: last register lp (liczba porządkowa) used this year before --start
     --ytd-revenue         mid-year start: register revenue this year before --start, in PLN
     --pit-carry           mid-year start: PPE deductions not used yet, carried into --start, in PLN
`, aga(t, `next`))
	aga(t, `books init --nip 5555555555 --zus-type start-relief --business-start 2026-02-16`)
	aga(t, `ksef config --token test-token`)

	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-02 · ulga na start from 2026-02
Open months: 2026-02 · last closed: none · invoices: 0
KSeF: prod · token · NIP 5555555555

Next steps:

1. Choose the health contribution mode for 2026
   you choose it in your first DRA, for 2026-02, due 2026-03-20; aga computes no składka zdrowotna in 2026 without it
   current-year: each month by this year's revenue less social contributions, rising as thresholds are crossed
   $ aga books health-mode 2026 --mode current-year
   Arguments:
     <YYYY>  the year
     --mode  current-year: by this year's revenue, month by month; previous-year: by last year's revenue for the whole year

2. Issue or import your first invoice
   no invoices yet

   a) issue it through aga
   $ aga invoice setup --from <earlier-invoice.xml>   # profile and client from an FA(3) XML
   $ aga invoice new --client <client>
   $ aga invoice issue <number>
   Arguments:
     --from    an FA(3) XML of an invoice you issued earlier (from KSeF or inFakt): the profile and the first client come from it
     --client  id of the client, as invoice client list shows it; the draft starts from its items
     <number>  number of the invoice to send, as invoice new printed it (e.g. FV/2026/10/001)

   b) or import one issued elsewhere, from its PDF
   Write <invoice.json> outside the books (from the invoice PDF or your parser: only what is printed on the invoice):
     {
       "schema": "sale-invoice/v1",
       "number": "FV/2026/02/001",
       "issue_date": "2026-03-05",
       "service_period": {"from": "2026-02-01", "to": "2026-02-28"},
       "currency": "<the invoice's currency, such as EUR>",
       "seller": {"name": "<your name>", "nip": "5555555555"},
       "buyer": {"name": "<client>", "country": "<client's country code>", "vat_id": "<client's EU VAT ID; outside the EU, a tax_id or none>"},
       "items": [{"name": "Software development services", "quantity": "1", "unit": "service", "net_price": "5000.00"}],
       "net_total": "5000.00",
       "vat_treatment": "reverse_charge",
       "source": {"file": "invoice.pdf", "sha256": "<sha256 of the PDF: shasum -a 256 <invoice.pdf>>"}
     }
   $ aga books import <invoice.json> --ksef-number <KSeF number> --yes
   $ aga books fx-fetch   # the NBP rate the invoice needs
   Arguments:
     <invoice.json>  invoice JSON in the sale-invoice/v1 format, kept outside the books; - reads stdin
     --ksef-number   number KSeF gave the invoice; leave it out if you get it later (books set-ksef)
     --yes           import without asking; the summary of the invoice is printed first

3. Wait for 2026-02 to end
   2026-02 ends on 2026-02-28; import its invoices as you issue them and its purchases as you receive them
   $ aga books period show 2026-02
   Arguments:
     <YYYY-MM>  the month

   a) Polish purchases, and sales issued elsewhere: fetch them from KSeF
   $ aga invoice fetch

   b) a service bought from abroad, or a Polish invoice not in KSeF such as a paragon z NIP: import it from its JSON
   $ aga books import-purchase <purchase.json> --yes
   Arguments:
     <purchase.json>  purchase JSON in the purchase-invoice/v1 (from abroad) or domestic-purchase/v1 (Polish) format, kept outside the books; - reads stdin
     --yes            import without asking; the summary of the invoice is printed first
`, aga(t, `next`))

	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-02 · ulga na start from 2026-02
Open months: 2026-02 · last closed: none · invoices: 0
KSeF: prod · token · NIP 5555555555

Next steps:

1. Choose the health contribution mode for 2026
   you choose it in your first DRA, for 2026-02, due 2026-03-20; aga computes no składka zdrowotna in 2026 without it
   current-year: each month by this year's revenue less social contributions, rising as thresholds are crossed
   $ aga books health-mode 2026 --mode current-year
   Arguments:
     <YYYY>  the year
     --mode  current-year: by this year's revenue, month by month; previous-year: by last year's revenue for the whole year

2. Issue or import your first invoice
   no invoices yet

   a) issue it through aga
   $ aga invoice setup --from <earlier-invoice.xml>   # profile and client from an FA(3) XML
   $ aga invoice new --client <client>
   $ aga invoice issue <number>
   Arguments:
     --from    an FA(3) XML of an invoice you issued earlier (from KSeF or inFakt): the profile and the first client come from it
     --client  id of the client, as invoice client list shows it; the draft starts from its items
     <number>  number of the invoice to send, as invoice new printed it (e.g. FV/2026/10/001)

   b) or import one issued elsewhere, from its PDF
   Write <invoice.json> outside the books (from the invoice PDF or your parser: only what is printed on the invoice):
     {
       "schema": "sale-invoice/v1",
       "number": "FV/2026/02/001",
       "issue_date": "2026-03-05",
       "service_period": {"from": "2026-02-01", "to": "2026-02-28"},
       "currency": "<the invoice's currency, such as EUR>",
       "seller": {"name": "<your name>", "nip": "5555555555"},
       "buyer": {"name": "<client>", "country": "<client's country code>", "vat_id": "<client's EU VAT ID; outside the EU, a tax_id or none>"},
       "items": [{"name": "Software development services", "quantity": "1", "unit": "service", "net_price": "5000.00"}],
       "net_total": "5000.00",
       "vat_treatment": "reverse_charge",
       "source": {"file": "invoice.pdf", "sha256": "<sha256 of the PDF: shasum -a 256 <invoice.pdf>>"}
     }
   $ aga books import <invoice.json> --ksef-number <KSeF number> --yes
   $ aga books fx-fetch   # the NBP rate the invoice needs
   Arguments:
     <invoice.json>  invoice JSON in the sale-invoice/v1 format, kept outside the books; - reads stdin
     --ksef-number   number KSeF gave the invoice; leave it out if you get it later (books set-ksef)
     --yes           import without asking; the summary of the invoice is printed first

3. Wait for 2026-02 to end
   2026-02 ends on 2026-02-28; import its invoices as you issue them and its purchases as you receive them
   $ aga books period show 2026-02
   Arguments:
     <YYYY-MM>  the month

   a) Polish purchases, and sales issued elsewhere: fetch them from KSeF
   $ aga invoice fetch

   b) a service bought from abroad, or a Polish invoice not in KSeF such as a paragon z NIP: import it from its JSON
   $ aga books import-purchase <purchase.json> --yes
   Arguments:
     <purchase.json>  purchase JSON in the purchase-invoice/v1 (from abroad) or domestic-purchase/v1 (Polish) format, kept outside the books; - reads stdin
     --yes            import without asking; the summary of the invoice is printed first
`, aga(t, `next`))
	aga(t, `books health-mode 2026 --mode current-year`)

	// march: no client yet, but february's DRA is due
	t.Setenv("AGA_TODAY", "2026-03-05")
	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-02 · ulga na start from 2026-02
Open months: 2026-02 · last closed: none · invoices: 0
KSeF: prod · token · NIP 5555555555

Next steps:

1. Issue or import your first invoice
   no invoices yet

   a) issue it through aga
   $ aga invoice setup --from <earlier-invoice.xml>   # profile and client from an FA(3) XML
   $ aga invoice new --client <client>
   $ aga invoice issue <number>
   Arguments:
     --from    an FA(3) XML of an invoice you issued earlier (from KSeF or inFakt): the profile and the first client come from it
     --client  id of the client, as invoice client list shows it; the draft starts from its items
     <number>  number of the invoice to send, as invoice new printed it (e.g. FV/2026/10/001)

   b) or import one issued elsewhere, from its PDF
   Write <invoice.json> outside the books (from the invoice PDF or your parser: only what is printed on the invoice):
     {
       "schema": "sale-invoice/v1",
       "number": "FV/2026/02/001",
       "issue_date": "2026-03-05",
       "service_period": {"from": "2026-02-01", "to": "2026-02-28"},
       "currency": "<the invoice's currency, such as EUR>",
       "seller": {"name": "<your name>", "nip": "5555555555"},
       "buyer": {"name": "<client>", "country": "<client's country code>", "vat_id": "<client's EU VAT ID; outside the EU, a tax_id or none>"},
       "items": [{"name": "Software development services", "quantity": "1", "unit": "service", "net_price": "5000.00"}],
       "net_total": "5000.00",
       "vat_treatment": "reverse_charge",
       "source": {"file": "invoice.pdf", "sha256": "<sha256 of the PDF: shasum -a 256 <invoice.pdf>>"}
     }
   $ aga books import <invoice.json> --ksef-number <KSeF number> --yes
   $ aga books fx-fetch   # the NBP rate the invoice needs
   Arguments:
     <invoice.json>  invoice JSON in the sale-invoice/v1 format, kept outside the books; - reads stdin
     --ksef-number   number KSeF gave the invoice; leave it out if you get it later (books set-ksef)
     --yes           import without asking; the summary of the invoice is printed first

2. Pay ZUS for 2026-02 and record it
   expected DRA for 2026-02 (due 2026-03-20): social contributions 0.00, Fundusz Pracy 0.00, health contribution 498.35
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-02 --as-expected
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-02 --social 0.00 --labour-fund 0.00 --health 498.35   # if you paid other amounts
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --as-expected  record the rest of the expected DRA (all of it when nothing is recorded yet); the amounts are written into the payment
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

3. File 2026-02 and close it
   2026-02 has no invoices: if you issued none, it is complete; PPE and DRA are due on 2026-03-20, JPK_V7M on 2026-03-25
   $ aga invoice fetch                      # first: what KSeF has for the month
   $ aga books period show 2026-02          # the figures to file
   $ aga books period show 2026-02 --json   # for a JPK/VAT-UE transformer
   $ aga books period close 2026-02         # after filing
   Arguments:
     <YYYY-MM>  the month
     --json     print the period/v1 JSON instead of the summary
`, aga(t, `next`))
	aga(t, `books zus-paid --date 2026-03-05 --for 2026-02 --social 0.00 --labour-fund 0.00 --health 498.35`)

	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-02 · ulga na start from 2026-02
Open months: 2026-02 to 2026-03 · last closed: none · invoices: 0
KSeF: prod · token · NIP 5555555555

Next steps:

1. Issue or import your first invoice
   no invoices yet

   a) issue it through aga
   $ aga invoice setup --from <earlier-invoice.xml>   # profile and client from an FA(3) XML
   $ aga invoice new --client <client>
   $ aga invoice issue <number>
   Arguments:
     --from    an FA(3) XML of an invoice you issued earlier (from KSeF or inFakt): the profile and the first client come from it
     --client  id of the client, as invoice client list shows it; the draft starts from its items
     <number>  number of the invoice to send, as invoice new printed it (e.g. FV/2026/10/001)

   b) or import one issued elsewhere, from its PDF
   Write <invoice.json> outside the books (from the invoice PDF or your parser: only what is printed on the invoice):
     {
       "schema": "sale-invoice/v1",
       "number": "FV/2026/02/001",
       "issue_date": "2026-03-05",
       "service_period": {"from": "2026-02-01", "to": "2026-02-28"},
       "currency": "<the invoice's currency, such as EUR>",
       "seller": {"name": "<your name>", "nip": "5555555555"},
       "buyer": {"name": "<client>", "country": "<client's country code>", "vat_id": "<client's EU VAT ID; outside the EU, a tax_id or none>"},
       "items": [{"name": "Software development services", "quantity": "1", "unit": "service", "net_price": "5000.00"}],
       "net_total": "5000.00",
       "vat_treatment": "reverse_charge",
       "source": {"file": "invoice.pdf", "sha256": "<sha256 of the PDF: shasum -a 256 <invoice.pdf>>"}
     }
   $ aga books import <invoice.json> --ksef-number <KSeF number> --yes
   $ aga books fx-fetch   # the NBP rate the invoice needs
   Arguments:
     <invoice.json>  invoice JSON in the sale-invoice/v1 format, kept outside the books; - reads stdin
     --ksef-number   number KSeF gave the invoice; leave it out if you get it later (books set-ksef)
     --yes           import without asking; the summary of the invoice is printed first

2. File 2026-02 and close it
   2026-02 has no invoices: if you issued none, it is complete; PPE and DRA are due on 2026-03-20, JPK_V7M on 2026-03-25
   $ aga invoice fetch                      # first: what KSeF has for the month
   $ aga books period show 2026-02          # the figures to file
   $ aga books period show 2026-02 --json   # for a JPK/VAT-UE transformer
   $ aga books period close 2026-02         # after filing
   Arguments:
     <YYYY-MM>  the month
     --json     print the period/v1 JSON instead of the summary
`, aga(t, `next`))
	aga(t, `books period close 2026-02`)

	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-02 · ulga na start from 2026-02
Open months: 2026-03 · last closed: 2026-02 · invoices: 0
KSeF: prod · token · NIP 5555555555

Next steps:

1. Issue or import your first invoice
   no invoices yet

   a) issue it through aga
   $ aga invoice setup --from <earlier-invoice.xml>   # profile and client from an FA(3) XML
   $ aga invoice new --client <client>
   $ aga invoice issue <number>
   Arguments:
     --from    an FA(3) XML of an invoice you issued earlier (from KSeF or inFakt): the profile and the first client come from it
     --client  id of the client, as invoice client list shows it; the draft starts from its items
     <number>  number of the invoice to send, as invoice new printed it (e.g. FV/2026/10/001)

   b) or import one issued elsewhere, from its PDF
   Write <invoice.json> outside the books (from the invoice PDF or your parser: only what is printed on the invoice):
     {
       "schema": "sale-invoice/v1",
       "number": "FV/2026/03/001",
       "issue_date": "2026-04-05",
       "service_period": {"from": "2026-03-01", "to": "2026-03-31"},
       "currency": "<the invoice's currency, such as EUR>",
       "seller": {"name": "<your name>", "nip": "5555555555"},
       "buyer": {"name": "<client>", "country": "<client's country code>", "vat_id": "<client's EU VAT ID; outside the EU, a tax_id or none>"},
       "items": [{"name": "Software development services", "quantity": "1", "unit": "service", "net_price": "5000.00"}],
       "net_total": "5000.00",
       "vat_treatment": "reverse_charge",
       "source": {"file": "invoice.pdf", "sha256": "<sha256 of the PDF: shasum -a 256 <invoice.pdf>>"}
     }
   $ aga books import <invoice.json> --ksef-number <KSeF number> --yes
   $ aga books fx-fetch   # the NBP rate the invoice needs
   Arguments:
     <invoice.json>  invoice JSON in the sale-invoice/v1 format, kept outside the books; - reads stdin
     --ksef-number   number KSeF gave the invoice; leave it out if you get it later (books set-ksef)
     --yes           import without asking; the summary of the invoice is printed first

2. Wait for 2026-03 to end
   2026-03 ends on 2026-03-31; import its invoices as you issue them and its purchases as you receive them
   $ aga books period show 2026-03
   Arguments:
     <YYYY-MM>  the month

   a) Polish purchases, and sales issued elsewhere: fetch them from KSeF
   $ aga invoice fetch

   b) a service bought from abroad, or a Polish invoice not in KSeF such as a paragon z NIP: import it from its JSON
   $ aga books import-purchase <purchase.json> --yes
   Arguments:
     <purchase.json>  purchase JSON in the purchase-invoice/v1 (from abroad) or domestic-purchase/v1 (Polish) format, kept outside the books; - reads stdin
     --yes            import without asking; the summary of the invoice is printed first
`, aga(t, `next`))
}

func TestE2E_Next_NewBusiness(t *testing.T) {
	newBooksUser(t)

	// a new business on preferencyjny ZUS, started on 16 may
	t.Setenv("AGA_TODAY", "2026-05-20")
	assert.Equal(t, `
Next steps:

1. Create your books
   the books directory ~/books (AGA_BOOKS_DIR) does not exist yet: books init creates it with the books
   the form at https://agnieszka.app/en/start/#books-init asks about your business and builds your books init command, saying where to find each value
   $ aga books init --nip <your NIP> --start 2026-01 --zus-type preferential --preferential-since YYYY-MM --lang en
   $ aga books init --nip <your NIP> --start 2026-01 --zus-type full --sickness --lang en
   $ aga books init --nip <your NIP> --zus-type preferential --business-start YYYY-MM-DD --lang en   # new business
   $ aga books init --nip <your NIP> --zus-type start-relief --business-start YYYY-MM-DD --lang en   # new business, ulga na start
   $ aga books init --nip <your NIP> --start YYYY-07 --register-last-lp 14 --ytd-revenue 126000 --pit-carry 0 --lang en   # mid-year start
   $ aga next   # then see what comes after
   Arguments:
     --nip                 your NIP, 10 digits; must match the seller NIP on your invoices
     --start               first month the books cover (YYYY-MM); earlier months stay with your previous bookkeeping
     --zus-type            your ZUS status from the first month: full (pełny ZUS), preferential (preferencyjny ZUS), start-relief (ulga na start) or small-plus (Mały ZUS Plus)
     --preferential-since  first full month of preferencyjny ZUS, if it began before the books (YYYY-MM; for a start on the 16th, the next month); aga counts the 24 months from it
     --lang                language of the books, saved in config.json: pl (Polish, the default) or en (English); aga config language changes it later
     --sickness            you pay voluntary sickness insurance (chorobowe); leave it out if not
     --business-start      date the business started (YYYY-MM-DD); the books start in its month, or at --start when that is later; ulga na start runs 6 full months from it
     --register-last-lp    mid-year start: last register lp (liczba porządkowa) used this year before --start
     --ytd-revenue         mid-year start: register revenue this year before --start, in PLN
     --pit-carry           mid-year start: PPE deductions not used yet, carried into --start, in PLN
`, aga(t, `next`))
	aga(t, `books init --nip 5555555555 --zus-type preferential --business-start 2026-05-16`)
	aga(t, `ksef config --token test-token`)

	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-05 · preferencyjny ZUS from 2026-05
Open months: 2026-05 · last closed: none · invoices: 0
KSeF: prod · token · NIP 5555555555

Next steps:

1. Choose the health contribution mode for 2026
   you choose it in your first DRA, for 2026-05, due 2026-06-20; aga computes no składka zdrowotna in 2026 without it
   current-year: each month by this year's revenue less social contributions, rising as thresholds are crossed
   $ aga books health-mode 2026 --mode current-year
   Arguments:
     <YYYY>  the year
     --mode  current-year: by this year's revenue, month by month; previous-year: by last year's revenue for the whole year

2. Issue or import your first invoice
   no invoices yet

   a) issue it through aga
   $ aga invoice setup --from <earlier-invoice.xml>   # profile and client from an FA(3) XML
   $ aga invoice new --client <client>
   $ aga invoice issue <number>
   Arguments:
     --from    an FA(3) XML of an invoice you issued earlier (from KSeF or inFakt): the profile and the first client come from it
     --client  id of the client, as invoice client list shows it; the draft starts from its items
     <number>  number of the invoice to send, as invoice new printed it (e.g. FV/2026/10/001)

   b) or import one issued elsewhere, from its PDF
   Write <invoice.json> outside the books (from the invoice PDF or your parser: only what is printed on the invoice):
     {
       "schema": "sale-invoice/v1",
       "number": "FV/2026/05/001",
       "issue_date": "2026-06-05",
       "service_period": {"from": "2026-05-01", "to": "2026-05-31"},
       "currency": "<the invoice's currency, such as EUR>",
       "seller": {"name": "<your name>", "nip": "5555555555"},
       "buyer": {"name": "<client>", "country": "<client's country code>", "vat_id": "<client's EU VAT ID; outside the EU, a tax_id or none>"},
       "items": [{"name": "Software development services", "quantity": "1", "unit": "service", "net_price": "5000.00"}],
       "net_total": "5000.00",
       "vat_treatment": "reverse_charge",
       "source": {"file": "invoice.pdf", "sha256": "<sha256 of the PDF: shasum -a 256 <invoice.pdf>>"}
     }
   $ aga books import <invoice.json> --ksef-number <KSeF number> --yes
   $ aga books fx-fetch   # the NBP rate the invoice needs
   Arguments:
     <invoice.json>  invoice JSON in the sale-invoice/v1 format, kept outside the books; - reads stdin
     --ksef-number   number KSeF gave the invoice; leave it out if you get it later (books set-ksef)
     --yes           import without asking; the summary of the invoice is printed first

3. Wait for 2026-05 to end
   2026-05 ends on 2026-05-31; import its invoices as you issue them and its purchases as you receive them
   $ aga books period show 2026-05
   Arguments:
     <YYYY-MM>  the month

   a) Polish purchases, and sales issued elsewhere: fetch them from KSeF
   $ aga invoice fetch

   b) a service bought from abroad, or a Polish invoice not in KSeF such as a paragon z NIP: import it from its JSON
   $ aga books import-purchase <purchase.json> --yes
   Arguments:
     <purchase.json>  purchase JSON in the purchase-invoice/v1 (from abroad) or domestic-purchase/v1 (Polish) format, kept outside the books; - reads stdin
     --yes            import without asking; the summary of the invoice is printed first
`, aga(t, `next`))

	// no previous-year: the business did not run in 2025
	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-05 · preferencyjny ZUS from 2026-05
Open months: 2026-05 · last closed: none · invoices: 0
KSeF: prod · token · NIP 5555555555

Next steps:

1. Choose the health contribution mode for 2026
   you choose it in your first DRA, for 2026-05, due 2026-06-20; aga computes no składka zdrowotna in 2026 without it
   current-year: each month by this year's revenue less social contributions, rising as thresholds are crossed
   $ aga books health-mode 2026 --mode current-year
   Arguments:
     <YYYY>  the year
     --mode  current-year: by this year's revenue, month by month; previous-year: by last year's revenue for the whole year

2. Issue or import your first invoice
   no invoices yet

   a) issue it through aga
   $ aga invoice setup --from <earlier-invoice.xml>   # profile and client from an FA(3) XML
   $ aga invoice new --client <client>
   $ aga invoice issue <number>
   Arguments:
     --from    an FA(3) XML of an invoice you issued earlier (from KSeF or inFakt): the profile and the first client come from it
     --client  id of the client, as invoice client list shows it; the draft starts from its items
     <number>  number of the invoice to send, as invoice new printed it (e.g. FV/2026/10/001)

   b) or import one issued elsewhere, from its PDF
   Write <invoice.json> outside the books (from the invoice PDF or your parser: only what is printed on the invoice):
     {
       "schema": "sale-invoice/v1",
       "number": "FV/2026/05/001",
       "issue_date": "2026-06-05",
       "service_period": {"from": "2026-05-01", "to": "2026-05-31"},
       "currency": "<the invoice's currency, such as EUR>",
       "seller": {"name": "<your name>", "nip": "5555555555"},
       "buyer": {"name": "<client>", "country": "<client's country code>", "vat_id": "<client's EU VAT ID; outside the EU, a tax_id or none>"},
       "items": [{"name": "Software development services", "quantity": "1", "unit": "service", "net_price": "5000.00"}],
       "net_total": "5000.00",
       "vat_treatment": "reverse_charge",
       "source": {"file": "invoice.pdf", "sha256": "<sha256 of the PDF: shasum -a 256 <invoice.pdf>>"}
     }
   $ aga books import <invoice.json> --ksef-number <KSeF number> --yes
   $ aga books fx-fetch   # the NBP rate the invoice needs
   Arguments:
     <invoice.json>  invoice JSON in the sale-invoice/v1 format, kept outside the books; - reads stdin
     --ksef-number   number KSeF gave the invoice; leave it out if you get it later (books set-ksef)
     --yes           import without asking; the summary of the invoice is printed first

3. Wait for 2026-05 to end
   2026-05 ends on 2026-05-31; import its invoices as you issue them and its purchases as you receive them
   $ aga books period show 2026-05
   Arguments:
     <YYYY-MM>  the month

   a) Polish purchases, and sales issued elsewhere: fetch them from KSeF
   $ aga invoice fetch

   b) a service bought from abroad, or a Polish invoice not in KSeF such as a paragon z NIP: import it from its JSON
   $ aga books import-purchase <purchase.json> --yes
   Arguments:
     <purchase.json>  purchase JSON in the purchase-invoice/v1 (from abroad) or domestic-purchase/v1 (Polish) format, kept outside the books; - reads stdin
     --yes            import without asking; the summary of the invoice is printed first
`, aga(t, `next`))
	aga(t, `books health-mode 2026 --mode current-year`)

	// june: may's DRA is due, with social contributions for 16 of its 31 days
	t.Setenv("AGA_TODAY", "2026-06-05")
	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-05 · preferencyjny ZUS from 2026-05
Open months: 2026-05 · last closed: none · invoices: 0
KSeF: prod · token · NIP 5555555555

Next steps:

1. Issue or import your first invoice
   no invoices yet

   a) issue it through aga
   $ aga invoice setup --from <earlier-invoice.xml>   # profile and client from an FA(3) XML
   $ aga invoice new --client <client>
   $ aga invoice issue <number>
   Arguments:
     --from    an FA(3) XML of an invoice you issued earlier (from KSeF or inFakt): the profile and the first client come from it
     --client  id of the client, as invoice client list shows it; the draft starts from its items
     <number>  number of the invoice to send, as invoice new printed it (e.g. FV/2026/10/001)

   b) or import one issued elsewhere, from its PDF
   Write <invoice.json> outside the books (from the invoice PDF or your parser: only what is printed on the invoice):
     {
       "schema": "sale-invoice/v1",
       "number": "FV/2026/05/001",
       "issue_date": "2026-06-05",
       "service_period": {"from": "2026-05-01", "to": "2026-05-31"},
       "currency": "<the invoice's currency, such as EUR>",
       "seller": {"name": "<your name>", "nip": "5555555555"},
       "buyer": {"name": "<client>", "country": "<client's country code>", "vat_id": "<client's EU VAT ID; outside the EU, a tax_id or none>"},
       "items": [{"name": "Software development services", "quantity": "1", "unit": "service", "net_price": "5000.00"}],
       "net_total": "5000.00",
       "vat_treatment": "reverse_charge",
       "source": {"file": "invoice.pdf", "sha256": "<sha256 of the PDF: shasum -a 256 <invoice.pdf>>"}
     }
   $ aga books import <invoice.json> --ksef-number <KSeF number> --yes
   $ aga books fx-fetch   # the NBP rate the invoice needs
   Arguments:
     <invoice.json>  invoice JSON in the sale-invoice/v1 format, kept outside the books; - reads stdin
     --ksef-number   number KSeF gave the invoice; leave it out if you get it later (books set-ksef)
     --yes           import without asking; the summary of the invoice is printed first

2. Pay ZUS for 2026-05 and record it
   expected DRA for 2026-05 (due 2026-06-20): social contributions 217.22, Fundusz Pracy 0.00, health contribution 498.35
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-05 --as-expected
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-05 --social 217.22 --labour-fund 0.00 --health 498.35   # if you paid other amounts
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --as-expected  record the rest of the expected DRA (all of it when nothing is recorded yet); the amounts are written into the payment
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

3. File 2026-05 and close it
   2026-05 has no invoices: if you issued none, it is complete; PPE and DRA are due on 2026-06-20, JPK_V7M on 2026-06-25
   $ aga invoice fetch                      # first: what KSeF has for the month
   $ aga books period show 2026-05          # the figures to file
   $ aga books period show 2026-05 --json   # for a JPK/VAT-UE transformer
   $ aga books zus-dra 2026-05 --html --compare FILE.xml   # or compare aga's DRA with another program's file
   $ aga books period close 2026-05         # after filing
   Arguments:
     <YYYY-MM>  the month
     --json     print the period/v1 JSON instead of the summary
     --html     show the month's DRA as its form in HTML, recording nothing; what the settings lack is a warning, not a refusal
     --compare  another program's KEDU file of the month, an export from ePłatnik for one: every field that differs is marked on the page with its value, and each document is summed up in the terminal
`, aga(t, `next`))
	aga(t, `books zus-paid --date 2026-06-05 --for 2026-05 --as-expected`)

	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-05 · preferencyjny ZUS from 2026-05
Open months: 2026-05 to 2026-06 · last closed: none · invoices: 0
KSeF: prod · token · NIP 5555555555

Next steps:

1. Issue or import your first invoice
   no invoices yet

   a) issue it through aga
   $ aga invoice setup --from <earlier-invoice.xml>   # profile and client from an FA(3) XML
   $ aga invoice new --client <client>
   $ aga invoice issue <number>
   Arguments:
     --from    an FA(3) XML of an invoice you issued earlier (from KSeF or inFakt): the profile and the first client come from it
     --client  id of the client, as invoice client list shows it; the draft starts from its items
     <number>  number of the invoice to send, as invoice new printed it (e.g. FV/2026/10/001)

   b) or import one issued elsewhere, from its PDF
   Write <invoice.json> outside the books (from the invoice PDF or your parser: only what is printed on the invoice):
     {
       "schema": "sale-invoice/v1",
       "number": "FV/2026/05/001",
       "issue_date": "2026-06-05",
       "service_period": {"from": "2026-05-01", "to": "2026-05-31"},
       "currency": "<the invoice's currency, such as EUR>",
       "seller": {"name": "<your name>", "nip": "5555555555"},
       "buyer": {"name": "<client>", "country": "<client's country code>", "vat_id": "<client's EU VAT ID; outside the EU, a tax_id or none>"},
       "items": [{"name": "Software development services", "quantity": "1", "unit": "service", "net_price": "5000.00"}],
       "net_total": "5000.00",
       "vat_treatment": "reverse_charge",
       "source": {"file": "invoice.pdf", "sha256": "<sha256 of the PDF: shasum -a 256 <invoice.pdf>>"}
     }
   $ aga books import <invoice.json> --ksef-number <KSeF number> --yes
   $ aga books fx-fetch   # the NBP rate the invoice needs
   Arguments:
     <invoice.json>  invoice JSON in the sale-invoice/v1 format, kept outside the books; - reads stdin
     --ksef-number   number KSeF gave the invoice; leave it out if you get it later (books set-ksef)
     --yes           import without asking; the summary of the invoice is printed first

2. File 2026-05 and close it
   2026-05 has no invoices: if you issued none, it is complete; PPE and DRA are due on 2026-06-20, JPK_V7M on 2026-06-25
   $ aga invoice fetch                      # first: what KSeF has for the month
   $ aga books period show 2026-05          # the figures to file
   $ aga books period show 2026-05 --json   # for a JPK/VAT-UE transformer
   $ aga books zus-dra 2026-05 --html --compare FILE.xml   # or compare aga's DRA with another program's file
   $ aga books period close 2026-05         # after filing
   Arguments:
     <YYYY-MM>  the month
     --json     print the period/v1 JSON instead of the summary
     --html     show the month's DRA as its form in HTML, recording nothing; what the settings lack is a warning, not a refusal
     --compare  another program's KEDU file of the month, an export from ePłatnik for one: every field that differs is marked on the page with its value, and each document is summed up in the terminal
`, aga(t, `next`))
}

func TestE2E_Next_Recovery(t *testing.T) {
	newBooksUser(t)

	// september's books, two invoices issued on the same day, one sent
	// through KSeF before the other got its number
	t.Setenv("AGA_TODAY", "2026-10-08")
	aga(t, `books init --nip 5555555555 --start 2026-09 --zus-type full --sickness`)
	aga(t, `ksef config --token test-token`)
	aga(t, `books health-mode 2026 --mode current-year`)
	write(t, "fv1.json", `{
  "schema": "sale-invoice/v1",
  "number": "FV/2026/09/001",
  "issue_date": "2026-10-06",
  "service_period": {"from": "2026-09-01", "to": "2026-09-30"},
  "currency": "EUR",
  "seller": {"name": "Jan Kowalski", "nip": "5555555555"},
  "buyer": {"name": "UAB Example", "country": "LT", "vat_id": "LT123456789"},
  "items": [{"name": "Software development services", "quantity": "1", "unit": "service", "net_price": "5000.00"}],
  "net_total": "5000.00",
  "vat_treatment": "reverse_charge",
  "source": {"file": "fv1.pdf", "sha256": "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"}
}
`)
	aga(t, `books import fv1.json --yes`)
	write(t, "fv2.json", `{
  "schema": "sale-invoice/v1",
  "number": "FV/2026/09/002",
  "issue_date": "2026-10-06",
  "service_period": {"from": "2026-09-01", "to": "2026-09-30"},
  "currency": "EUR",
  "seller": {"name": "Jan Kowalski", "nip": "5555555555"},
  "buyer": {"name": "SIA Sample", "country": "LV", "vat_id": "LV40003000000"},
  "items": [{"name": "Consulting", "quantity": "1", "unit": "service", "net_price": "1000.00"}],
  "net_total": "1000.00",
  "vat_treatment": "reverse_charge",
  "source": {"file": "fv2.pdf", "sha256": "60303ae22b998861bce3b28f33eec1be758a213c86c93c076dbe9f558c11c752"}
}
`)
	aga(t, `books import fv2.json --ksef-number 5555555555-20261006-0A1B2C3D4E5F-02 --yes`)
	aga(t, `books fx-fetch`)

	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-09 · pełny ZUS from 2026-09
Open months: 2026-09 · last closed: none · invoices: 2
KSeF: prod · token · NIP 5555555555

Next steps:

1. Record the KSeF numbers
   invoice FV/2026/09/001 has no KSeF number; invoices issued from 2026-10-06 on need one
   $ aga books set-ksef FV/2026/09/001 <KSeF number>
   Arguments:
     <invoice>      invoice number, as printed on the invoice (e.g. FV/2026/09/001)
     <KSeF number>  number KSeF gave the invoice when you issued it there

2. Record payments when they arrive
   invoice FV/2026/09/001: 5000.00 EUR not paid yet
   invoice FV/2026/09/002: 1000.00 EUR not paid yet
   $ aga books pay FV/2026/09/001 --date YYYY-MM-DD --amount 5000.00
   $ aga books pay FV/2026/09/002 --date YYYY-MM-DD --amount 1000.00
   Arguments:
     <invoice>  invoice number, as printed on the invoice (e.g. FV/2026/09/001)
     --date     date of the payment (YYYY-MM-DD): when the money arrived on your account, or when you paid a purchase
     --amount   amount paid, in the document currency (gross for a Polish purchase); a part payment is fine

3. If you paid ZUS for 2026-08 in 2026-09, record the payment
   ZUS paid in 2026-09 lowers that month's PPE: the social contributions in full, the health contribution by half
   aga does not compute the DRA for 2026-08, as no ZUS status is recorded for it: give the date and amounts of your payment, split as on the DRA your earlier bookkeeping filed
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-08 --social <amount> --labour-fund <amount> --health <amount>
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

4. Pay ZUS for 2026-09 and record it
   expected DRA for 2026-09 (due 2026-10-20): social contributions 1788.29, Fundusz Pracy 138.47, health contribution 498.35
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-09 --as-expected
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-09 --social 1788.29 --labour-fund 138.47 --health 498.35   # if you paid other amounts
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --as-expected  record the rest of the expected DRA (all of it when nothing is recorded yet); the amounts are written into the payment
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)
`, aga(t, `next`))
	aga(t, `books set-ksef FV/2026/09/001 5555555555-20261006-0A1B2C3D4E5F-01`)

	// fixing the buyer's name by hand, the seller NIP gets a typo
	write(t, "books/inputs/sales/2026/FV-2026-09-002.json", `{
  "schema": "sale-invoice/v1",
  "number": "FV/2026/09/002",
  "issue_date": "2026-10-06",
  "service_period": {"from": "2026-09-01", "to": "2026-09-30"},
  "currency": "EUR",
  "seller": {"name": "Jan Kowalski", "nip": "5260250247"},
  "buyer": {"name": "SIA Sample Baltic", "country": "LV", "vat_id": "LV40003000000"},
  "items": [{"name": "Consulting", "quantity": "1", "unit": "service", "net_price": "1000.00"}],
  "net_total": "1000.00",
  "vat_treatment": "reverse_charge",
  "source": {"file": "fv2.pdf", "sha256": "60303ae22b998861bce3b28f33eec1be758a213c86c93c076dbe9f558c11c752"}
}
`)
	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)

Next steps:

1. Commit your edits
   uncommitted changes: inputs/sales/2026/FV-2026-09-002.json
   $ aga books replay --reason "<what you changed>"
   Arguments:
     --reason  why, in your words; it goes into the git log
`, aga(t, `next`))
	aga(t, `books replay --reason "buyer name of FV/2026/09/002"`)

	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-09 · pełny ZUS from 2026-09
Open months: 2026-09 · last closed: none · invoices: 2
KSeF: prod · token · NIP 5555555555

Next steps:

1. Fix the problems in the books
   inputs/sales/2026/FV-2026-09-002.json: invoice FV/2026/09/002: seller.nip: validation failed for nip: "5260250247" is not a valid Polish NIP (10 digits with a valid checksum)
   $ aga books replay --reason "<what you fixed>"   # after editing files under inputs/
   Arguments:
     --reason  why, in your words; it goes into the git log

2. Record payments when they arrive
   invoice FV/2026/09/001: 5000.00 EUR not paid yet
   invoice FV/2026/09/002: 1000.00 EUR not paid yet
   $ aga books pay FV/2026/09/001 --date YYYY-MM-DD --amount 5000.00
   $ aga books pay FV/2026/09/002 --date YYYY-MM-DD --amount 1000.00
   Arguments:
     <invoice>  invoice number, as printed on the invoice (e.g. FV/2026/09/001)
     --date     date of the payment (YYYY-MM-DD): when the money arrived on your account, or when you paid a purchase
     --amount   amount paid, in the document currency (gross for a Polish purchase); a part payment is fine

3. If you paid ZUS for 2026-08 in 2026-09, record the payment
   ZUS paid in 2026-09 lowers that month's PPE: the social contributions in full, the health contribution by half
   aga does not compute the DRA for 2026-08, as no ZUS status is recorded for it: give the date and amounts of your payment, split as on the DRA your earlier bookkeeping filed
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-08 --social <amount> --labour-fund <amount> --health <amount>
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

4. Pay ZUS for 2026-09 and record it
   expected DRA for 2026-09 (due 2026-10-20): social contributions 1788.29, Fundusz Pracy 138.47, health contribution 498.35
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-09 --as-expected
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-09 --social 1788.29 --labour-fund 138.47 --health 498.35   # if you paid other amounts
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --as-expected  record the rest of the expected DRA (all of it when nothing is recorded yet); the amounts are written into the payment
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)
`, aga(t, `next`))
	write(t, "books/inputs/sales/2026/FV-2026-09-002.json", `{
  "schema": "sale-invoice/v1",
  "number": "FV/2026/09/002",
  "issue_date": "2026-10-06",
  "service_period": {"from": "2026-09-01", "to": "2026-09-30"},
  "currency": "EUR",
  "seller": {"name": "Jan Kowalski", "nip": "5555555555"},
  "buyer": {"name": "SIA Sample Baltic", "country": "LV", "vat_id": "LV40003000000"},
  "items": [{"name": "Consulting", "quantity": "1", "unit": "service", "net_price": "1000.00"}],
  "net_total": "1000.00",
  "vat_treatment": "reverse_charge",
  "source": {"file": "fv2.pdf", "sha256": "60303ae22b998861bce3b28f33eec1be758a213c86c93c076dbe9f558c11c752"}
}
`)
	aga(t, `books replay --reason "seller NIP typo in FV/2026/09/002"`)

	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-09 · pełny ZUS from 2026-09
Open months: 2026-09 · last closed: none · invoices: 2
KSeF: prod · token · NIP 5555555555

Next steps:

1. Record payments when they arrive
   invoice FV/2026/09/001: 5000.00 EUR not paid yet
   invoice FV/2026/09/002: 1000.00 EUR not paid yet
   $ aga books pay FV/2026/09/001 --date YYYY-MM-DD --amount 5000.00
   $ aga books pay FV/2026/09/002 --date YYYY-MM-DD --amount 1000.00
   Arguments:
     <invoice>  invoice number, as printed on the invoice (e.g. FV/2026/09/001)
     --date     date of the payment (YYYY-MM-DD): when the money arrived on your account, or when you paid a purchase
     --amount   amount paid, in the document currency (gross for a Polish purchase); a part payment is fine

2. If you paid ZUS for 2026-08 in 2026-09, record the payment
   ZUS paid in 2026-09 lowers that month's PPE: the social contributions in full, the health contribution by half
   aga does not compute the DRA for 2026-08, as no ZUS status is recorded for it: give the date and amounts of your payment, split as on the DRA your earlier bookkeeping filed
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-08 --social <amount> --labour-fund <amount> --health <amount>
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

3. Pay ZUS for 2026-09 and record it
   expected DRA for 2026-09 (due 2026-10-20): social contributions 1788.29, Fundusz Pracy 138.47, health contribution 498.35
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-09 --as-expected
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-09 --social 1788.29 --labour-fund 138.47 --health 498.35   # if you paid other amounts
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --as-expected  record the rest of the expected DRA (all of it when nothing is recorded yet); the amounts are written into the payment
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

4. File 2026-09 and close it
   2026-09 is complete: PPE and DRA are due on 2026-10-20, JPK_V7M and VAT-UE on 2026-10-25
   $ aga invoice fetch                      # first: what KSeF has for the month
   $ aga books period show 2026-09          # the figures to file
   $ aga books period show 2026-09 --json   # for a JPK/VAT-UE transformer
   $ aga books zus-dra 2026-09 --html --compare FILE.xml   # or compare aga's DRA with another program's file
   $ aga books period close 2026-09         # after filing
   Arguments:
     <YYYY-MM>  the month
     --json     print the period/v1 JSON instead of the summary
     --html     show the month's DRA as its form in HTML, recording nothing; what the settings lack is a warning, not a refusal
     --compare  another program's KEDU file of the month, an export from ePłatnik for one: every field that differs is marked on the page with its value, and each document is summed up in the terminal
`, aga(t, `next`))

	// the bank transfer for ZUS was short
	aga(t, `books zus-paid --date 2026-10-08 --for 2026-09 --social 1788.29 --labour-fund 138.47 --health 432.54`)

	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-09 · pełny ZUS from 2026-09
Open months: 2026-09 to 2026-10 · last closed: none · invoices: 2
KSeF: prod · token · NIP 5555555555

Next steps:

1. Record payments when they arrive
   invoice FV/2026/09/001: 5000.00 EUR not paid yet
   invoice FV/2026/09/002: 1000.00 EUR not paid yet
   $ aga books pay FV/2026/09/001 --date YYYY-MM-DD --amount 5000.00
   $ aga books pay FV/2026/09/002 --date YYYY-MM-DD --amount 1000.00
   Arguments:
     <invoice>  invoice number, as printed on the invoice (e.g. FV/2026/09/001)
     --date     date of the payment (YYYY-MM-DD): when the money arrived on your account, or when you paid a purchase
     --amount   amount paid, in the document currency (gross for a Polish purchase); a part payment is fine

2. If you paid ZUS for 2026-08 in 2026-09, record the payment
   ZUS paid in 2026-09 lowers that month's PPE: the social contributions in full, the health contribution by half
   aga does not compute the DRA for 2026-08, as no ZUS status is recorded for it: give the date and amounts of your payment, split as on the DRA your earlier bookkeeping filed
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-08 --social <amount> --labour-fund <amount> --health <amount>
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

3. Pay the rest of ZUS for 2026-09 and record it
   recorded health 432.54 of 498.35 (65.81 short): pay and record the rest (aga books zus-paid --date YYYY-MM-DD --for 2026-09 --as-expected), or take a payment recorded wrong out (aga books unpay --zus --date YYYY-MM-DD --for 2026-09 --reason …) and record it again
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-09 --as-expected
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-09 --social 0.00 --labour-fund 0.00 --health 65.81   # if you paid other amounts
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --as-expected  record the rest of the expected DRA (all of it when nothing is recorded yet); the amounts are written into the payment
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)
`, aga(t, `next`))

	t.Setenv("AGA_TODAY", "2026-10-09")
	aga(t, `books zus-paid --date 2026-10-09 --for 2026-09 --as-expected`)

	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-09 · pełny ZUS from 2026-09
Open months: 2026-09 to 2026-10 · last closed: none · invoices: 2
KSeF: prod · token · NIP 5555555555

Next steps:

1. Record payments when they arrive
   invoice FV/2026/09/001: 5000.00 EUR not paid yet
   invoice FV/2026/09/002: 1000.00 EUR not paid yet
   $ aga books pay FV/2026/09/001 --date YYYY-MM-DD --amount 5000.00
   $ aga books pay FV/2026/09/002 --date YYYY-MM-DD --amount 1000.00
   Arguments:
     <invoice>  invoice number, as printed on the invoice (e.g. FV/2026/09/001)
     --date     date of the payment (YYYY-MM-DD): when the money arrived on your account, or when you paid a purchase
     --amount   amount paid, in the document currency (gross for a Polish purchase); a part payment is fine

2. If you paid ZUS for 2026-08 in 2026-09, record the payment
   ZUS paid in 2026-09 lowers that month's PPE: the social contributions in full, the health contribution by half
   aga does not compute the DRA for 2026-08, as no ZUS status is recorded for it: give the date and amounts of your payment, split as on the DRA your earlier bookkeeping filed
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-08 --social <amount> --labour-fund <amount> --health <amount>
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

3. File 2026-09 and close it
   2026-09 is complete: PPE and DRA are due on 2026-10-20, JPK_V7M and VAT-UE on 2026-10-25
   $ aga invoice fetch                      # first: what KSeF has for the month
   $ aga books period show 2026-09          # the figures to file
   $ aga books period show 2026-09 --json   # for a JPK/VAT-UE transformer
   $ aga books zus-dra 2026-09 --html --compare FILE.xml   # or compare aga's DRA with another program's file
   $ aga books period close 2026-09         # after filing
   Arguments:
     <YYYY-MM>  the month
     --json     print the period/v1 JSON instead of the summary
     --html     show the month's DRA as its form in HTML, recording nothing; what the settings lack is a warning, not a refusal
     --compare  another program's KEDU file of the month, an export from ePłatnik for one: every field that differs is marked on the page with its value, and each document is summed up in the terminal
`, aga(t, `next`))
	aga(t, `books period close 2026-09`)
}

// a ZUS status that runs out with the year: aga next asks for the next one on
// 1 january, before anything is entered for it, and aga accepts every status
// it suggests
func TestE2E_Next_ZUSStatusRunsOut(t *testing.T) {
	newBooksUser(t)
	tests := []struct{ name, init, why, types string }{
		{"small plus", "--zus-type small-plus --revenue 60000 --days 365",
			"Mały ZUS Plus 2026 does not cover 2027; record the next ZUS status", "full small-plus"},
		{"preferential", "--zus-type preferential --preferential-since 2025-01",
			"preferencyjny ZUS from 2025-01 ended after 24 months in 2026-12; record the next ZUS status", "full small-plus"},
		{"start relief", "--zus-type start-relief --business-start 2026-07-01",
			"ulga na start ended on 2026-12-31; record the next ZUS status", "full preferential small-plus"},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			books := func(n int) {
				t.Setenv("AGA_BOOKS_DIR", filepath.Join(os.Getenv("HOME"), fmt.Sprintf("books-%d-%d", i, n)))
				t.Setenv("AGA_TODAY", "2026-12-10")
				start := " --start 2026-12"
				if strings.Contains(tt.init, "--business-start") {
					start = ""
				}
				aga(t, "books init --nip 5555555555 --health-mode current-year --lang en "+tt.init+start)
				t.Setenv("AGA_TODAY", "2027-01-01")
			}
			books(0)
			out := aga(t, "next")
			assert.Contains(t, out, tt.why)
			assert.Contains(t, out, "$ aga books zus-check --from 2027-01 ")
			var types []string
			for _, line := range strings.Split(out, "\n") {
				cmd, ok := strings.CutPrefix(strings.TrimSpace(line), "$ aga books zus-status ")
				if !ok {
					continue
				}
				types = append(types, strings.Fields(cmd)[3])
				books(len(types))
				aga(t, "books zus-status "+strings.NewReplacer("<amount>", "60000", "<days>", "365").Replace(cmd))
				assert.NotContains(t, aga(t, "next"), "Record your ZUS status", cmd)
			}
			assert.Equal(t, tt.types, strings.Join(types, " "))
		})
	}
}

// the commands of the mały zus plus step run as printed, and it goes away
func TestE2E_Next_SmallPlusInJanuary(t *testing.T) {
	newBooksUser(t)
	t.Setenv("AGA_TODAY", "2026-12-10")
	aga(t, `books init --nip 5555555555 --start 2026-12 --zus-type full --sickness --ytd-revenue 84000 --health-mode current-year --lang en`)
	t.Setenv("AGA_TODAY", "2027-01-05")
	out := aga(t, `next`)
	assert.Contains(t, out, "If you want Mały ZUS Plus in 2027, register for it in ZUS by 2027-01-31")
	assert.Contains(t, out, "the 2026 revenue in the books, 84000.00, is within its limit, 120000.00")
	for _, cmd := range []string{"books zus-check --from 2027-01 --type small-plus", "books zus-status --from 2027-01 --type small-plus --sickness"} {
		assert.Contains(t, out, "$ aga "+cmd+" ")
		aga(t, cmd)
	}
	assert.NotContains(t, aga(t, `next`), "If you want Mały ZUS Plus")
}

// december closes in january without the new year's figures or health mode
func TestE2E_Next_DecemberClosesWithoutTheNewYear(t *testing.T) {
	newBooksUser(t)
	t.Setenv("AGA_TODAY", "2026-12-10")
	aga(t, `books init --nip 5555555555 --start 2026-12 --zus-type full --health-mode current-year --lang en`)
	t.Setenv("AGA_TODAY", "2027-01-05")
	out := aga(t, `next`)
	assert.Contains(t, out, "Choose the health contribution mode for 2027")
	assert.Less(t, strings.Index(out, "File 2026-12 and close it"), strings.Index(out, "Add the 2027 ZUS parameters"), "december's steps first")
	aga(t, `books period close 2026-12`)
	assert.Contains(t, aga(t, `next`), "last closed: 2026-12")
}

func TestE2E_Next_YearRollover(t *testing.T) {
	newBooksUser(t)

	// december 2026: books start in the last month of the year
	t.Setenv("AGA_TODAY", "2026-12-10")
	aga(t, `books init --nip 5555555555 --start 2026-12 --zus-type full --sickness`)
	aga(t, `ksef config --token test-token`)
	aga(t, `books health-mode 2026 --mode current-year`)

	// january 2027: december's invoice is issued, 2027 needs its parameters
	t.Setenv("AGA_TODAY", "2027-01-08")
	write(t, "invoice.json", `{
  "schema": "sale-invoice/v1",
  "number": "FV/2026/12/001",
  "issue_date": "2027-01-05",
  "service_period": {"from": "2026-12-01", "to": "2026-12-31"},
  "currency": "EUR",
  "seller": {"name": "Jan Kowalski", "nip": "5555555555"},
  "buyer": {"name": "UAB Example", "country": "LT", "vat_id": "LT123456789"},
  "items": [{"name": "Software development services", "quantity": "1", "unit": "service", "net_price": "5000.00"}],
  "net_total": "5000.00",
  "vat_treatment": "reverse_charge",
  "source": {"file": "invoice.pdf", "sha256": "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"}
}
`)
	aga(t, `books import invoice.json --ksef-number 5555555555-20270105-0A1B2C3D4E5F-01 --yes`)
	aga(t, `books fx-fetch`)

	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-12 · pełny ZUS from 2026-12
Open months: 2026-12 · last closed: none · invoices: 1
KSeF: prod · token · NIP 5555555555

Next steps:

1. Choose the health contribution mode for 2027
   you choose it in the DRA for January 2027, due 2027-02-20; aga computes no składka zdrowotna in 2027 without it
   current-year: each month by this year's revenue less social contributions, rising as thresholds are crossed
   previous-year: the whole year by last year's revenue less social contributions; only if you ran the business all last year
   $ aga books health-mode 2027 --mode current-year
   $ aga books health-mode 2027 --mode previous-year
   Arguments:
     <YYYY>  the year
     --mode  current-year: by this year's revenue, month by month; previous-year: by last year's revenue for the whole year

2. Record payments when they arrive
   invoice FV/2026/12/001: 5000.00 EUR not paid yet
   $ aga books pay FV/2026/12/001 --date YYYY-MM-DD --amount 5000.00
   Arguments:
     <invoice>  invoice number, as printed on the invoice (e.g. FV/2026/09/001)
     --date     date of the payment (YYYY-MM-DD): when the money arrived on your account, or when you paid a purchase
     --amount   amount paid, in the document currency (gross for a Polish purchase); a part payment is fine

3. If you paid ZUS for 2026-11 in 2026-12, record the payment
   ZUS paid in 2026-12 lowers that month's PPE: the social contributions in full, the health contribution by half
   aga does not compute the DRA for 2026-11, as no ZUS status is recorded for it: give the date and amounts of your payment, split as on the DRA your earlier bookkeeping filed
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-11 --social <amount> --labour-fund <amount> --health <amount>
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

4. Pay ZUS for 2026-12 and record it
   expected DRA for 2026-12 (due 2027-01-20): social contributions 1788.29, Fundusz Pracy 138.47, health contribution 498.35
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-12 --as-expected
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-12 --social 1788.29 --labour-fund 138.47 --health 498.35   # if you paid other amounts
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --as-expected  record the rest of the expected DRA (all of it when nothing is recorded yet); the amounts are written into the payment
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

5. File 2026-12 and close it
   2026-12 is complete: PPE and DRA are due on 2027-01-20, JPK_V7M and VAT-UE on 2027-01-25
   $ aga invoice fetch                      # first: what KSeF has for the month
   $ aga books period show 2026-12          # the figures to file
   $ aga books period show 2026-12 --json   # for a JPK/VAT-UE transformer
   $ aga books zus-dra 2026-12 --html --compare FILE.xml   # or compare aga's DRA with another program's file
   $ aga books period close 2026-12         # after filing
   Arguments:
     <YYYY-MM>  the month
     --json     print the period/v1 JSON instead of the summary
     --html     show the month's DRA as its form in HTML, recording nothing; what the settings lack is a warning, not a refusal
     --compare  another program's KEDU file of the month, an export from ePłatnik for one: every field that differs is marked on the page with its value, and each document is summed up in the terminal

6. Add the 2027 ZUS parameters
   no parameters for 2027 (aga books params 2027)
   aga has no figures for 2027 yet: update aga, or give the three wages
   the Q4 average wage comes in the Prezes GUS notice after 20 January: wait for it, do not enter an estimate
   the figures are first needed for the DRA for 2027-01, due 2027-02-20
   $ aga books params 2027 --minimum-wage <amount> --forecast-average-wage <amount> --q4-average-wage <amount>
   Arguments:
     <YYYY>                   the year
     --minimum-wage           the minimum wage of the year, in PLN: the Rada Ministrów regulation in Dziennik Ustaw, published by 15 September of the year before
     --forecast-average-wage  the forecast average wage of the year, in PLN: the budget act; ZUS announces it with the year's contributions
     --q4-average-wage        the average wage in the enterprise sector including profit payouts in Q4 of the year before, in PLN: the Prezes GUS notice of about 20 January
`, aga(t, `next`))
	aga(t, `books params 2027 --minimum-wage 4950 --forecast-average-wage 9420 --q4-average-wage 8962`)

	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-12 · pełny ZUS from 2026-12
Open months: 2026-12 · last closed: none · invoices: 1
KSeF: prod · token · NIP 5555555555

Next steps:

1. Choose the health contribution mode for 2027
   you choose it in the DRA for January 2027, due 2027-02-20; aga computes no składka zdrowotna in 2027 without it
   current-year: each month by this year's revenue less social contributions, rising as thresholds are crossed
   previous-year: the whole year by last year's revenue less social contributions; only if you ran the business all last year
   $ aga books health-mode 2027 --mode current-year
   $ aga books health-mode 2027 --mode previous-year
   Arguments:
     <YYYY>  the year
     --mode  current-year: by this year's revenue, month by month; previous-year: by last year's revenue for the whole year

2. Record payments when they arrive
   invoice FV/2026/12/001: 5000.00 EUR not paid yet
   $ aga books pay FV/2026/12/001 --date YYYY-MM-DD --amount 5000.00
   Arguments:
     <invoice>  invoice number, as printed on the invoice (e.g. FV/2026/09/001)
     --date     date of the payment (YYYY-MM-DD): when the money arrived on your account, or when you paid a purchase
     --amount   amount paid, in the document currency (gross for a Polish purchase); a part payment is fine

3. If you paid ZUS for 2026-11 in 2026-12, record the payment
   ZUS paid in 2026-12 lowers that month's PPE: the social contributions in full, the health contribution by half
   aga does not compute the DRA for 2026-11, as no ZUS status is recorded for it: give the date and amounts of your payment, split as on the DRA your earlier bookkeeping filed
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-11 --social <amount> --labour-fund <amount> --health <amount>
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

4. Pay ZUS for 2026-12 and record it
   expected DRA for 2026-12 (due 2027-01-20): social contributions 1788.29, Fundusz Pracy 138.47, health contribution 498.35
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-12 --as-expected
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-12 --social 1788.29 --labour-fund 138.47 --health 498.35   # if you paid other amounts
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --as-expected  record the rest of the expected DRA (all of it when nothing is recorded yet); the amounts are written into the payment
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

5. File 2026-12 and close it
   2026-12 is complete: PPE and DRA are due on 2027-01-20, JPK_V7M and VAT-UE on 2027-01-25
   $ aga invoice fetch                      # first: what KSeF has for the month
   $ aga books period show 2026-12          # the figures to file
   $ aga books period show 2026-12 --json   # for a JPK/VAT-UE transformer
   $ aga books zus-dra 2026-12 --html --compare FILE.xml   # or compare aga's DRA with another program's file
   $ aga books period close 2026-12         # after filing
   Arguments:
     <YYYY-MM>  the month
     --json     print the period/v1 JSON instead of the summary
     --html     show the month's DRA as its form in HTML, recording nothing; what the settings lack is a warning, not a refusal
     --compare  another program's KEDU file of the month, an export from ePłatnik for one: every field that differs is marked on the page with its value, and each document is summed up in the terminal
`, aga(t, `next`))
	aga(t, `books health-mode 2027 --mode current-year`)
	aga(t, `books zus-paid --date 2027-01-08 --for 2026-12 --social 1788.29 --labour-fund 138.47 --health 498.35`)
	aga(t, `books period close 2026-12`)

	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-12 · pełny ZUS from 2026-12
Open months: 2027-01 · last closed: 2026-12 · invoices: 1
KSeF: prod · token · NIP 5555555555

Next steps:

1. Record payments when they arrive
   invoice FV/2026/12/001: 5000.00 EUR not paid yet
   $ aga books pay FV/2026/12/001 --date YYYY-MM-DD --amount 5000.00
   Arguments:
     <invoice>  invoice number, as printed on the invoice (e.g. FV/2026/09/001)
     --date     date of the payment (YYYY-MM-DD): when the money arrived on your account, or when you paid a purchase
     --amount   amount paid, in the document currency (gross for a Polish purchase); a part payment is fine

2. Wait for 2027-01 to end
   2027-01 ends on 2027-01-31; import its invoices as you issue them and its purchases as you receive them
   $ aga books period show 2027-01
   Arguments:
     <YYYY-MM>  the month

   a) Polish purchases, and sales issued elsewhere: fetch them from KSeF
   $ aga invoice fetch

   b) a service bought from abroad, or a Polish invoice not in KSeF such as a paragon z NIP: import it from its JSON
   $ aga books import-purchase <purchase.json> --yes
   Arguments:
     <purchase.json>  purchase JSON in the purchase-invoice/v1 (from abroad) or domestic-purchase/v1 (Polish) format, kept outside the books; - reads stdin
     --yes            import without asking; the summary of the invoice is printed first

3. Send the 2026 JPK_EWP by 2027-04-30
   every month of 2026 is closed; the annual register goes to the tax office with PIT-28
   not final: MF gives no official instructions for the rows; check the file before filing
   the jpk block of settings.json: first_name is missing; surname is missing; birth_date is missing; tax_office_code is missing
   add them to the jpk block of settings.json, then commit them with books replay
   $ aga books replay --reason "jpk taxpayer data"
   $ aga books jpk-ewp 2026 --check --output JPK_EWP_2026.xml   # look at it first
   $ aga books jpk-ewp 2026 --validate   # when you send it
   Arguments:
     --reason    why, in your words; it goes into the git log
     <YYYY>      the year
     --check     build and validate the file without recording it in the books
     --output    also write a copy of the file there
     --validate  check the file against the official JPK_EWP(4) schema with xmllint; the file is kept in the books and committed: run it when you send the file
`, aga(t, `next`))
}

// TestE2E_Next_Purchases follows a month with purchases: an import of
// services and a Polish invoice under the cash method leave a VAT surplus,
// carried from March into April and refunded there
func TestE2E_Next_Purchases(t *testing.T) {
	newBooksUser(t)

	// set up as aga next suggests (TestE2E_Next_FromZero shows each step)
	t.Setenv("AGA_TODAY", "2026-03-02")
	aga(t, `books init --nip 5555555555 --start 2026-03 --zus-type full --vat-method cash`)
	aga(t, `ksef config --token test-token`)
	aga(t, `books health-mode 2026 --mode current-year`)

	// march: a sale, a US subscription paid by card and a coworking invoice to pay
	t.Setenv("AGA_TODAY", "2026-03-10")
	write(t, "invoice.json", `{
  "schema": "sale-invoice/v1",
  "number": "FV/2026/03/001",
  "issue_date": "2026-03-10",
  "service_period": {"from": "2026-03-02", "to": "2026-03-06"},
  "currency": "EUR",
  "seller": {"name": "Jan Kowalski", "nip": "5555555555"},
  "buyer": {"name": "UAB Example", "country": "LT", "vat_id": "LT123456789"},
  "items": [{"name": "Software development services", "quantity": "1", "unit": "service", "net_price": "5000.00"}],
  "net_total": "5000.00",
  "vat_treatment": "reverse_charge",
  "source": {"file": "invoice.pdf", "sha256": "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"}
}
`)
	aga(t, `books import invoice.json --ksef-number 5555555555-20260310-0A1B2C3D4E5F-01 --yes`)
	write(t, "saas.json", `{
  "schema": "purchase-invoice/v1",
  "number": "INV-2026-0305",
  "issue_date": "2026-03-05",
  "service_period": {"from": "2026-03-05", "to": "2026-04-04"},
  "currency": "USD",
  "supplier": {"name": "Acme Software Inc.", "country": "US", "vat_id": ""},
  "items": [{"name": "Pro plan, monthly", "quantity": "1", "unit": "service", "net_price": "20.00"}],
  "net_total": "20.00",
  "vat_treatment": "reverse_charge",
  "payments": [{"date": "2026-03-05", "amount": "20.00"}],
  "source": {"file": "Acme-receipt-0305.pdf", "sha256": "1b4f0e9851971998e732078544c96b36c3d01cedf7caa332359d6f1d83567014"}
}
`)
	aga(t, `books import-purchase saas.json --yes`)
	write(t, "cowork.json", `{
  "schema": "domestic-purchase/v1",
  "number": "FV/0031/03/2026",
  "issue_date": "2026-03-09",
  "ksef_number": "1234563218-20260309-0A1B2C3D4E5F-01",
  "currency": "PLN",
  "supplier": {"name": "Cowork Sp. z o.o.", "nip": "1234563218"},
  "lines": [{"name": "Desk, March", "net": "1000.00", "vat_rate": "23", "vat": "230.00"}],
  "net_total": "1000.00",
  "vat_total": "230.00",
  "gross_total": "1230.00",
  "source": {"file": "FV_0031.pdf", "sha256": "60303ae22b998861bce3b28f33eec1be758a213c86c93c076dbe9f558c11c752"}
}
`)
	aga(t, `books import-purchase cowork.json --yes`)
	aga(t, `books fx-fetch`)
	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-03 · pełny ZUS from 2026-03
Open months: 2026-03 · last closed: none · invoices: 1
KSeF: prod · token · NIP 5555555555

Next steps:

1. Record payments when they arrive
   invoice FV/2026/03/001: 5000.00 EUR not paid yet
   purchase FV/0031/03/2026 from Cowork Sp. z o.o.: 1230.00 PLN not paid yet; its VAT is deducted when you pay it (cash method)
   $ aga books pay FV/2026/03/001 --date YYYY-MM-DD --amount 5000.00
   $ aga books pay FV/0031/03/2026 --date YYYY-MM-DD --amount 1230.00
   Arguments:
     <invoice>  invoice number, as printed on the invoice (e.g. FV/2026/09/001)
     --date     date of the payment (YYYY-MM-DD): when the money arrived on your account, or when you paid a purchase
     --amount   amount paid, in the document currency (gross for a Polish purchase); a part payment is fine

2. If you paid ZUS for 2026-02 in 2026-03, record the payment
   ZUS paid in 2026-03 lowers that month's PPE: the social contributions in full, the health contribution by half
   aga does not compute the DRA for 2026-02, as no ZUS status is recorded for it: give the date and amounts of your payment, split as on the DRA your earlier bookkeeping filed
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-02 --social <amount> --labour-fund <amount> --health <amount>
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

3. Record the health contributions declared for 2025
   the rozliczenie roczne of 2025, in the April DRA of 2026, needs the health contributions declared for the whole of 2025
   if the April DRA of 2026 was filed already, take its block XII field 25; else add up the health contributions of the DRAs for 2025-01–2025-12
   $ aga books health-declared 2025 <amount>
   Arguments:
     <YYYY>    the year before the books start
     <amount>  the health contributions declared for the whole year, in PLN: the April DRA's block XII field 25, or the sum of the year's monthly DRAs

4. Wait for 2026-03 to end
   2026-03 ends on 2026-03-31; import its invoices as you issue them and its purchases as you receive them
   $ aga books period show 2026-03
   Arguments:
     <YYYY-MM>  the month

   a) Polish purchases, and sales issued elsewhere: fetch them from KSeF
   $ aga invoice fetch

   b) a service bought from abroad, or a Polish invoice not in KSeF such as a paragon z NIP: import it from its JSON
   $ aga books import-purchase <purchase.json> --yes
   Arguments:
     <purchase.json>  purchase JSON in the purchase-invoice/v1 (from abroad) or domestic-purchase/v1 (Polish) format, kept outside the books; - reads stdin
     --yes            import without asking; the summary of the invoice is printed first
`, aga(t, `next`))

	// april 2: the coworking invoice was paid in March, so its VAT is deducted
	// there; with no VAT due on the sales, March ends with a surplus
	t.Setenv("AGA_TODAY", "2026-04-02")
	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-03 · pełny ZUS from 2026-03
Open months: 2026-03 · last closed: none · invoices: 1
KSeF: prod · token · NIP 5555555555

Next steps:

1. Record payments when they arrive
   invoice FV/2026/03/001: 5000.00 EUR not paid yet
   purchase FV/0031/03/2026 from Cowork Sp. z o.o.: 1230.00 PLN not paid yet; its VAT is deducted when you pay it (cash method)
   $ aga books pay FV/2026/03/001 --date YYYY-MM-DD --amount 5000.00
   $ aga books pay FV/0031/03/2026 --date YYYY-MM-DD --amount 1230.00
   Arguments:
     <invoice>  invoice number, as printed on the invoice (e.g. FV/2026/09/001)
     --date     date of the payment (YYYY-MM-DD): when the money arrived on your account, or when you paid a purchase
     --amount   amount paid, in the document currency (gross for a Polish purchase); a part payment is fine

2. If you paid ZUS for 2026-02 in 2026-03, record the payment
   ZUS paid in 2026-03 lowers that month's PPE: the social contributions in full, the health contribution by half
   aga does not compute the DRA for 2026-02, as no ZUS status is recorded for it: give the date and amounts of your payment, split as on the DRA your earlier bookkeeping filed
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-02 --social <amount> --labour-fund <amount> --health <amount>
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

3. Record the health contributions declared for 2025
   the rozliczenie roczne of 2025, in the April DRA of 2026, needs the health contributions declared for the whole of 2025
   if the April DRA of 2026 was filed already, take its block XII field 25; else add up the health contributions of the DRAs for 2025-01–2025-12
   $ aga books health-declared 2025 <amount>
   Arguments:
     <YYYY>    the year before the books start
     <amount>  the health contributions declared for the whole year, in PLN: the April DRA's block XII field 25, or the sum of the year's monthly DRAs

4. Pay ZUS for 2026-03 and record it
   expected DRA for 2026-03 (due 2026-04-20): social contributions 1649.82, Fundusz Pracy 138.47, health contribution 498.35
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-03 --as-expected
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-03 --social 1649.82 --labour-fund 138.47 --health 498.35   # if you paid other amounts
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --as-expected  record the rest of the expected DRA (all of it when nothing is recorded yet); the amounts are written into the payment
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

5. File 2026-03 and close it
   2026-03 is complete: PPE and DRA are due on 2026-04-20, JPK_V7M and VAT-UE on 2026-04-25
   vat_method is cash and vat_filing is monthly for 2026-03: a small taxpayer on the cash method files VAT for quarters, as JPK_V7K (art. 99 ust. 2 ustawy o VAT), and monthly only in the cases of art. 99 ust. 3a, such as the 12 months from the month of VAT registration; check which form you must file, and give the month of your VAT registration as "vat_registration" in settings.json
   $ aga invoice fetch                      # first: what KSeF has for the month
   $ aga books period show 2026-03          # the figures to file
   $ aga books period show 2026-03 --json   # for a JPK/VAT-UE transformer
   $ aga books period close 2026-03         # after filing
   Arguments:
     <YYYY-MM>  the month
     --json     print the period/v1 JSON instead of the summary
`, aga(t, `next`))
	aga(t, `books pay FV/0031/03/2026 --date 2026-03-25 --amount 1230.00`)
	aga(t, `books pay FV/2026/03/001 --date 2026-03-30 --amount 5000.00`)
	aga(t, `books fx-fetch`)
	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-03 · pełny ZUS from 2026-03
Open months: 2026-03 · last closed: none · invoices: 1
KSeF: prod · token · NIP 5555555555

Next steps:

1. Decide on the VAT surplus: carry it or ask for a refund
   2026-03: a VAT surplus (nadwyżka) of 230 PLN is carried to the next month
   $ aga books vat-refund 2026-03 --amount 230 --days 40   # only if you ask for a refund
   Arguments:
     <YYYY-MM>  the month
     --amount   surplus to refund (P_54), in whole PLN, at most the month's surplus (P_53)
     --days     refund term: 40 or 180 days (60 or 180 before 2026-02)

2. If you paid ZUS for 2026-02 in 2026-03, record the payment
   ZUS paid in 2026-03 lowers that month's PPE: the social contributions in full, the health contribution by half
   aga does not compute the DRA for 2026-02, as no ZUS status is recorded for it: give the date and amounts of your payment, split as on the DRA your earlier bookkeeping filed
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-02 --social <amount> --labour-fund <amount> --health <amount>
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

3. Record the health contributions declared for 2025
   the rozliczenie roczne of 2025, in the April DRA of 2026, needs the health contributions declared for the whole of 2025
   if the April DRA of 2026 was filed already, take its block XII field 25; else add up the health contributions of the DRAs for 2025-01–2025-12
   $ aga books health-declared 2025 <amount>
   Arguments:
     <YYYY>    the year before the books start
     <amount>  the health contributions declared for the whole year, in PLN: the April DRA's block XII field 25, or the sum of the year's monthly DRAs

4. Pay ZUS for 2026-03 and record it
   expected DRA for 2026-03 (due 2026-04-20): social contributions 1649.82, Fundusz Pracy 138.47, health contribution 498.35
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-03 --as-expected
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-03 --social 1649.82 --labour-fund 138.47 --health 498.35   # if you paid other amounts
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --as-expected  record the rest of the expected DRA (all of it when nothing is recorded yet); the amounts are written into the payment
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

5. File 2026-03 and close it
   2026-03 is complete: PPE and DRA are due on 2026-04-20, JPK_V7M and VAT-UE on 2026-04-25
   vat_method is cash and vat_filing is monthly for 2026-03: a small taxpayer on the cash method files VAT for quarters, as JPK_V7K (art. 99 ust. 2 ustawy o VAT), and monthly only in the cases of art. 99 ust. 3a, such as the 12 months from the month of VAT registration; check which form you must file, and give the month of your VAT registration as "vat_registration" in settings.json
   $ aga invoice fetch                      # first: what KSeF has for the month
   $ aga books period show 2026-03          # the figures to file
   $ aga books period show 2026-03 --json   # for a JPK/VAT-UE transformer
   $ aga books period close 2026-03         # after filing
   Arguments:
     <YYYY-MM>  the month
     --json     print the period/v1 JSON instead of the summary
`, aga(t, `next`))
	aga(t, `books zus-paid --date 2026-04-20 --for 2026-03 --as-expected`)

	// March is closed without a refund: the surplus is carried into April
	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-03 · pełny ZUS from 2026-03
Open months: 2026-03 to 2026-04 · last closed: none · invoices: 1
KSeF: prod · token · NIP 5555555555

Next steps:

1. Decide on the VAT surplus: carry it or ask for a refund
   2026-03: a VAT surplus (nadwyżka) of 230 PLN is carried to the next month
   2026-04: a VAT surplus (nadwyżka) of 230 PLN is carried to the next month
   $ aga books vat-refund 2026-03 --amount 230 --days 40   # only if you ask for a refund
   $ aga books vat-refund 2026-04 --amount 230 --days 40   # only if you ask for a refund
   Arguments:
     <YYYY-MM>  the month
     --amount   surplus to refund (P_54), in whole PLN, at most the month's surplus (P_53)
     --days     refund term: 40 or 180 days (60 or 180 before 2026-02)

2. If you paid ZUS for 2026-02 in 2026-03, record the payment
   ZUS paid in 2026-03 lowers that month's PPE: the social contributions in full, the health contribution by half
   aga does not compute the DRA for 2026-02, as no ZUS status is recorded for it: give the date and amounts of your payment, split as on the DRA your earlier bookkeeping filed
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-02 --social <amount> --labour-fund <amount> --health <amount>
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

3. Record the health contributions declared for 2025
   the rozliczenie roczne of 2025, in the April DRA of 2026, needs the health contributions declared for the whole of 2025
   if the April DRA of 2026 was filed already, take its block XII field 25; else add up the health contributions of the DRAs for 2025-01–2025-12
   $ aga books health-declared 2025 <amount>
   Arguments:
     <YYYY>    the year before the books start
     <amount>  the health contributions declared for the whole year, in PLN: the April DRA's block XII field 25, or the sum of the year's monthly DRAs

4. File 2026-03 and close it
   2026-03 is complete: PPE and DRA are due on 2026-04-20, JPK_V7M and VAT-UE on 2026-04-25
   vat_method is cash and vat_filing is monthly for 2026-03: a small taxpayer on the cash method files VAT for quarters, as JPK_V7K (art. 99 ust. 2 ustawy o VAT), and monthly only in the cases of art. 99 ust. 3a, such as the 12 months from the month of VAT registration; check which form you must file, and give the month of your VAT registration as "vat_registration" in settings.json
   $ aga invoice fetch                      # first: what KSeF has for the month
   $ aga books period show 2026-03          # the figures to file
   $ aga books period show 2026-03 --json   # for a JPK/VAT-UE transformer
   $ aga books period close 2026-03         # after filing
   Arguments:
     <YYYY-MM>  the month
     --json     print the period/v1 JSON instead of the summary
`, aga(t, `next`))
	aga(t, `books period close 2026-03`)
	assert.Equal(t, `2026-03 (closed)
rate NBP 64/A/NBP/2026 2026-03-05: 4.2005 EUR/PLN (pit, vat)
rate NBP 86/A/NBP/2026 2026-03-27: 4.2027 EUR/PLN (fx_difference)
rate NBP 63/A/NBP/2026 2026-03-04: 3.2004 USD/PLN (vat)

EWIDENCJA PRZYCHODÓW
    1  2026-03-06  FV/2026/03/001        12%      21002.50  
    2  2026-03-30  DW/RK/P/FV/2026/03/001  12%         11.00  różnice kursowe FV/2026/03/001 (wpłata 2026-03-30)

PPE 2026-03 (due 2026-04-20)
  revenue                                21013.50
  - social contributions paid                0.00
  - 50% of health contribution paid          0.00
  base                                      21014
  tax 12%                                    2522

ZUS DRA 2026-03 (due 2026-04-20)
  pełny ZUS, contribution base (podstawa wymiaru) 5652.00
  social contributions (składki społeczne)  expected    1649.82  paid    1649.82
  Fundusz Pracy                             expected     138.47  paid     138.47
  health contribution (składka zdrowotna)   expected     498.35  paid     498.35  (revenue less social contributions, YTD 21013.50)

JPK_V7M 2026-03 (due 2026-04-25)
  LT123456789  UAB Example  FV/2026/03/001  KSeF 5555555555-20260310-0A1B2C3D4E5F-01  sale 2026-03-06  K_11 21002.50  K_12 21002.50
  import of services (import usług)
    US  Acme Software Inc.  INV-2026-0305  tax point 2026-03-05  K_27 64.01  K_28 14.72
  deduction (VAT naliczony)
    US  Acme Software Inc.  INV-2026-0305  tax point 2026-03-05  K_42 64.01  K_43 14.72
    NIP 1234563218  Cowork Sp. z o.o.  FV/0031/03/2026  KSeF 1234563218-20260309-0A1B2C3D4E5F-01  from 2026-03-25  K_40 0.00  K_41 0.00  K_42 1000.00  K_43 230.00
  P_27 64  P_28 15  P_29 0  P_30 0  P_40 0  P_41 0  P_42 1064  P_43 245
  P_11 21003  P_12 21003  VAT due 0
  P_38 15  P_39 0  P_48 245  P_51 0
  VAT surplus (nadwyżka) P_53 230: refund P_54 0, carried to the next month P_62 230

VAT-UE 2026-03 part E (due 2026-04-25)
  LT  123456789  21003
`, aga(t, `books period show 2026-03`))

	// april: the carried surplus is April's too; the refund is asked for there
	t.Setenv("AGA_TODAY", "2026-04-21")
	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-03 · pełny ZUS from 2026-03
Open months: 2026-04 · last closed: 2026-03 · invoices: 1
KSeF: prod · token · NIP 5555555555

Next steps:

1. Decide on the VAT surplus: carry it or ask for a refund
   2026-04: a VAT surplus (nadwyżka) of 230 PLN is carried to the next month
   $ aga books vat-refund 2026-04 --amount 230 --days 40   # only if you ask for a refund
   Arguments:
     <YYYY-MM>  the month
     --amount   surplus to refund (P_54), in whole PLN, at most the month's surplus (P_53)
     --days     refund term: 40 or 180 days (60 or 180 before 2026-02)

2. Record the health contributions declared for 2025
   the rozliczenie roczne of 2025, in the April DRA of 2026, needs the health contributions declared for the whole of 2025
   if the April DRA of 2026 was filed already, take its block XII field 25; else add up the health contributions of the DRAs for 2025-01–2025-12
   $ aga books health-declared 2025 <amount>
   Arguments:
     <YYYY>    the year before the books start
     <amount>  the health contributions declared for the whole year, in PLN: the April DRA's block XII field 25, or the sum of the year's monthly DRAs

3. Wait for 2026-04 to end
   2026-04 ends on 2026-04-30; import its invoices as you issue them and its purchases as you receive them
   $ aga books period show 2026-04
   Arguments:
     <YYYY-MM>  the month

   a) Polish purchases, and sales issued elsewhere: fetch them from KSeF
   $ aga invoice fetch

   b) a service bought from abroad, or a Polish invoice not in KSeF such as a paragon z NIP: import it from its JSON
   $ aga books import-purchase <purchase.json> --yes
   Arguments:
     <purchase.json>  purchase JSON in the purchase-invoice/v1 (from abroad) or domestic-purchase/v1 (Polish) format, kept outside the books; - reads stdin
     --yes            import without asking; the summary of the invoice is printed first
`, aga(t, `next`))
	aga(t, `books vat-refund 2026-04 --amount 230 --days 40`)
	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-03 · pełny ZUS from 2026-03
Open months: 2026-04 · last closed: 2026-03 · invoices: 1
KSeF: prod · token · NIP 5555555555

Next steps:

1. Record the health contributions declared for 2025
   the rozliczenie roczne of 2025, in the April DRA of 2026, needs the health contributions declared for the whole of 2025
   if the April DRA of 2026 was filed already, take its block XII field 25; else add up the health contributions of the DRAs for 2025-01–2025-12
   $ aga books health-declared 2025 <amount>
   Arguments:
     <YYYY>    the year before the books start
     <amount>  the health contributions declared for the whole year, in PLN: the April DRA's block XII field 25, or the sum of the year's monthly DRAs

2. Wait for 2026-04 to end
   2026-04 ends on 2026-04-30; import its invoices as you issue them and its purchases as you receive them
   $ aga books period show 2026-04
   Arguments:
     <YYYY-MM>  the month

   a) Polish purchases, and sales issued elsewhere: fetch them from KSeF
   $ aga invoice fetch

   b) a service bought from abroad, or a Polish invoice not in KSeF such as a paragon z NIP: import it from its JSON
   $ aga books import-purchase <purchase.json> --yes
   Arguments:
     <purchase.json>  purchase JSON in the purchase-invoice/v1 (from abroad) or domestic-purchase/v1 (Polish) format, kept outside the books; - reads stdin
     --yes            import without asking; the summary of the invoice is printed first
`, aga(t, `next`))

	// may: April closes with the refund and nothing carried
	t.Setenv("AGA_TODAY", "2026-05-04")
	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-03 · pełny ZUS from 2026-03
Open months: 2026-04 · last closed: 2026-03 · invoices: 1
KSeF: prod · token · NIP 5555555555

Next steps:

1. Record the health contributions declared for 2025
   the rozliczenie roczne of 2025, in the April DRA of 2026, needs the health contributions declared for the whole of 2025
   if the April DRA of 2026 was filed already, take its block XII field 25; else add up the health contributions of the DRAs for 2025-01–2025-12
   $ aga books health-declared 2025 <amount>
   Arguments:
     <YYYY>    the year before the books start
     <amount>  the health contributions declared for the whole year, in PLN: the April DRA's block XII field 25, or the sum of the year's monthly DRAs

2. Pay ZUS for 2026-04 and record it
   expected DRA for 2026-04 (due 2026-05-20): social contributions 1649.82, Fundusz Pracy 138.47, health contribution 498.35
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-04 --as-expected
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-04 --social 1649.82 --labour-fund 138.47 --health 498.35   # if you paid other amounts
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --as-expected  record the rest of the expected DRA (all of it when nothing is recorded yet); the amounts are written into the payment
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

3. File 2026-04 and close it
   2026-04 has no invoices: if you issued none, it is complete; PPE and DRA are due on 2026-05-20, JPK_V7M on 2026-05-25
   vat_method is cash and vat_filing is monthly for 2026-04: a small taxpayer on the cash method files VAT for quarters, as JPK_V7K (art. 99 ust. 2 ustawy o VAT), and monthly only in the cases of art. 99 ust. 3a, such as the 12 months from the month of VAT registration; check which form you must file, and give the month of your VAT registration as "vat_registration" in settings.json
   $ aga invoice fetch                      # first: what KSeF has for the month
   $ aga books period show 2026-04          # the figures to file
   $ aga books period show 2026-04 --json   # for a JPK/VAT-UE transformer
   $ aga books zus-dra 2026-04 --html --compare FILE.xml   # or compare aga's DRA with another program's file
   $ aga books period close 2026-04         # after filing
   Arguments:
     <YYYY-MM>  the month
     --json     print the period/v1 JSON instead of the summary
     --html     show the month's DRA as its form in HTML, recording nothing; what the settings lack is a warning, not a refusal
     --compare  another program's KEDU file of the month, an export from ePłatnik for one: every field that differs is marked on the page with its value, and each document is summed up in the terminal
`, aga(t, `next`))
	aga(t, `books zus-paid --date 2026-05-20 --for 2026-04 --as-expected`)
	aga(t, `books period close 2026-04`)
	assert.Equal(t, `2026-04 (closed)

EWIDENCJA PRZYCHODÓW
  no entries

PPE 2026-04 (due 2026-05-20)
  revenue                                    0.00
  - social contributions paid             1649.82
  - 50% of health contribution paid        249.18
  base                                          0
  tax 12%                                       0
  carry to next month                     1899.00

ZUS DRA 2026-04 (due 2026-05-20)
  pełny ZUS, contribution base (podstawa wymiaru) 5652.00
  social contributions (składki społeczne)  expected    1649.82  paid    1649.82
  Fundusz Pracy                             expected     138.47  paid     138.47
  health contribution (składka zdrowotna)   expected     498.35  paid     498.35  (revenue less social contributions, YTD 19363.68)

JPK_V7M 2026-04 (due 2026-05-25)
  P_11 0  P_12 0  VAT due 0
  P_38 0  P_39 230  P_48 230  P_51 0
  VAT surplus (nadwyżka) P_53 230: refund P_54 230, carried to the next month P_62 0

VAT-UE 2026-04 part E (due 2026-05-25)
  no services
`, aga(t, `books period show 2026-04`))
}

// TestE2E_Next_MultiMonth runs January to April for a business older
// than the books: December's DRA paid in January, clients paying the month
// after (exchange differences), the 60,000 PLN health threshold crossed in
// April and the rozliczenie roczne of 2025 in April's DRA
func TestE2E_Next_MultiMonth(t *testing.T) {
	newBooksUser(t)

	// january: the books take over a business running since 2024, so 2025
	// needs its parameters too
	t.Setenv("AGA_TODAY", "2026-01-02")
	aga(t, `books init --nip 5555555555 --start 2026-01 --business-start 2024-06-01 --zus-type full`)
	aga(t, `ksef config --token test-token`)
	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-01 · pełny ZUS from 2024-06
Open months: 2026-01 · last closed: none · invoices: 0
KSeF: prod · token · NIP 5555555555

Next steps:

1. Choose the health contribution mode for 2025
   you chose it in the DRA for January 2025; aga computes no składka zdrowotna in 2025 without it
   current-year: each month by this year's revenue less social contributions, rising as thresholds are crossed
   $ aga books health-mode 2025 --mode current-year
   Arguments:
     <YYYY>  the year
     --mode  current-year: by this year's revenue, month by month; previous-year: by last year's revenue for the whole year

2. Choose the health contribution mode for 2026
   you choose it in the DRA for January 2026, due 2026-02-20; aga computes no składka zdrowotna in 2026 without it
   current-year: each month by this year's revenue less social contributions, rising as thresholds are crossed
   previous-year: the whole year by last year's revenue less social contributions; only if you ran the business all last year
   $ aga books health-mode 2026 --mode current-year
   $ aga books health-mode 2026 --mode previous-year
   Arguments:
     <YYYY>  the year
     --mode  current-year: by this year's revenue, month by month; previous-year: by last year's revenue for the whole year

3. Issue or import your first invoice
   no invoices yet

   a) issue it through aga
   $ aga invoice setup --from <earlier-invoice.xml>   # profile and client from an FA(3) XML
   $ aga invoice new --client <client>
   $ aga invoice issue <number>
   Arguments:
     --from    an FA(3) XML of an invoice you issued earlier (from KSeF or inFakt): the profile and the first client come from it
     --client  id of the client, as invoice client list shows it; the draft starts from its items
     <number>  number of the invoice to send, as invoice new printed it (e.g. FV/2026/10/001)

   b) or import one issued elsewhere, from its PDF
   Write <invoice.json> outside the books (from the invoice PDF or your parser: only what is printed on the invoice):
     {
       "schema": "sale-invoice/v1",
       "number": "FV/2026/01/001",
       "issue_date": "2026-02-05",
       "service_period": {"from": "2026-01-01", "to": "2026-01-31"},
       "currency": "<the invoice's currency, such as EUR>",
       "seller": {"name": "<your name>", "nip": "5555555555"},
       "buyer": {"name": "<client>", "country": "<client's country code>", "vat_id": "<client's EU VAT ID; outside the EU, a tax_id or none>"},
       "items": [{"name": "Software development services", "quantity": "1", "unit": "service", "net_price": "5000.00"}],
       "net_total": "5000.00",
       "vat_treatment": "reverse_charge",
       "source": {"file": "invoice.pdf", "sha256": "<sha256 of the PDF: shasum -a 256 <invoice.pdf>>"}
     }
   $ aga books import <invoice.json> --ksef-number <KSeF number> --yes
   $ aga books fx-fetch   # the NBP rate the invoice needs
   Arguments:
     <invoice.json>  invoice JSON in the sale-invoice/v1 format, kept outside the books; - reads stdin
     --ksef-number   number KSeF gave the invoice; leave it out if you get it later (books set-ksef)
     --yes           import without asking; the summary of the invoice is printed first

4. Wait for 2026-01 to end
   2026-01 ends on 2026-01-31; import its invoices as you issue them and its purchases as you receive them
   $ aga books period show 2026-01
   Arguments:
     <YYYY-MM>  the month

   a) Polish purchases, and sales issued elsewhere: fetch them from KSeF
   $ aga invoice fetch

   b) a service bought from abroad, or a Polish invoice not in KSeF such as a paragon z NIP: import it from its JSON
   $ aga books import-purchase <purchase.json> --yes
   Arguments:
     <purchase.json>  purchase JSON in the purchase-invoice/v1 (from abroad) or domestic-purchase/v1 (Polish) format, kept outside the books; - reads stdin
     --yes            import without asking; the summary of the invoice is printed first
`, aga(t, `next`))
	// 2025 offers only current-year: the business did not run all of 2024
	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-01 · pełny ZUS from 2024-06
Open months: 2026-01 · last closed: none · invoices: 0
KSeF: prod · token · NIP 5555555555

Next steps:

1. Choose the health contribution mode for 2025
   you chose it in the DRA for January 2025; aga computes no składka zdrowotna in 2025 without it
   current-year: each month by this year's revenue less social contributions, rising as thresholds are crossed
   $ aga books health-mode 2025 --mode current-year
   Arguments:
     <YYYY>  the year
     --mode  current-year: by this year's revenue, month by month; previous-year: by last year's revenue for the whole year

2. Choose the health contribution mode for 2026
   you choose it in the DRA for January 2026, due 2026-02-20; aga computes no składka zdrowotna in 2026 without it
   current-year: each month by this year's revenue less social contributions, rising as thresholds are crossed
   previous-year: the whole year by last year's revenue less social contributions; only if you ran the business all last year
   $ aga books health-mode 2026 --mode current-year
   $ aga books health-mode 2026 --mode previous-year
   Arguments:
     <YYYY>  the year
     --mode  current-year: by this year's revenue, month by month; previous-year: by last year's revenue for the whole year

3. Issue or import your first invoice
   no invoices yet

   a) issue it through aga
   $ aga invoice setup --from <earlier-invoice.xml>   # profile and client from an FA(3) XML
   $ aga invoice new --client <client>
   $ aga invoice issue <number>
   Arguments:
     --from    an FA(3) XML of an invoice you issued earlier (from KSeF or inFakt): the profile and the first client come from it
     --client  id of the client, as invoice client list shows it; the draft starts from its items
     <number>  number of the invoice to send, as invoice new printed it (e.g. FV/2026/10/001)

   b) or import one issued elsewhere, from its PDF
   Write <invoice.json> outside the books (from the invoice PDF or your parser: only what is printed on the invoice):
     {
       "schema": "sale-invoice/v1",
       "number": "FV/2026/01/001",
       "issue_date": "2026-02-05",
       "service_period": {"from": "2026-01-01", "to": "2026-01-31"},
       "currency": "<the invoice's currency, such as EUR>",
       "seller": {"name": "<your name>", "nip": "5555555555"},
       "buyer": {"name": "<client>", "country": "<client's country code>", "vat_id": "<client's EU VAT ID; outside the EU, a tax_id or none>"},
       "items": [{"name": "Software development services", "quantity": "1", "unit": "service", "net_price": "5000.00"}],
       "net_total": "5000.00",
       "vat_treatment": "reverse_charge",
       "source": {"file": "invoice.pdf", "sha256": "<sha256 of the PDF: shasum -a 256 <invoice.pdf>>"}
     }
   $ aga books import <invoice.json> --ksef-number <KSeF number> --yes
   $ aga books fx-fetch   # the NBP rate the invoice needs
   Arguments:
     <invoice.json>  invoice JSON in the sale-invoice/v1 format, kept outside the books; - reads stdin
     --ksef-number   number KSeF gave the invoice; leave it out if you get it later (books set-ksef)
     --yes           import without asking; the summary of the invoice is printed first

4. Wait for 2026-01 to end
   2026-01 ends on 2026-01-31; import its invoices as you issue them and its purchases as you receive them
   $ aga books period show 2026-01
   Arguments:
     <YYYY-MM>  the month

   a) Polish purchases, and sales issued elsewhere: fetch them from KSeF
   $ aga invoice fetch

   b) a service bought from abroad, or a Polish invoice not in KSeF such as a paragon z NIP: import it from its JSON
   $ aga books import-purchase <purchase.json> --yes
   Arguments:
     <purchase.json>  purchase JSON in the purchase-invoice/v1 (from abroad) or domestic-purchase/v1 (Polish) format, kept outside the books; - reads stdin
     --yes            import without asking; the summary of the invoice is printed first
`, aga(t, `next`))
	aga(t, `books health-mode 2025 --mode current-year`)
	aga(t, `books health-mode 2026 --mode current-year`)
	// December's DRA, paid in January, needs 2025's revenue for its health
	// contribution
	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-01 · pełny ZUS from 2024-06
Open months: 2026-01 · last closed: none · invoices: 0
KSeF: prod · token · NIP 5555555555

Next steps:

1. Fix the problems in the books
   ZUS 2025-12: the health contribution needs the revenue of 2025 less the social contributions paid in it: add prev_year_revenue_after_social to inputs/opening.json
   $ aga books replay --reason "<what you fixed>"   # after editing files under inputs/
   Arguments:
     --reason  why, in your words; it goes into the git log

2. Issue or import your first invoice
   no invoices yet

   a) issue it through aga
   $ aga invoice setup --from <earlier-invoice.xml>   # profile and client from an FA(3) XML
   $ aga invoice new --client <client>
   $ aga invoice issue <number>
   Arguments:
     --from    an FA(3) XML of an invoice you issued earlier (from KSeF or inFakt): the profile and the first client come from it
     --client  id of the client, as invoice client list shows it; the draft starts from its items
     <number>  number of the invoice to send, as invoice new printed it (e.g. FV/2026/10/001)

   b) or import one issued elsewhere, from its PDF
   Write <invoice.json> outside the books (from the invoice PDF or your parser: only what is printed on the invoice):
     {
       "schema": "sale-invoice/v1",
       "number": "FV/2026/01/001",
       "issue_date": "2026-02-05",
       "service_period": {"from": "2026-01-01", "to": "2026-01-31"},
       "currency": "<the invoice's currency, such as EUR>",
       "seller": {"name": "<your name>", "nip": "5555555555"},
       "buyer": {"name": "<client>", "country": "<client's country code>", "vat_id": "<client's EU VAT ID; outside the EU, a tax_id or none>"},
       "items": [{"name": "Software development services", "quantity": "1", "unit": "service", "net_price": "5000.00"}],
       "net_total": "5000.00",
       "vat_treatment": "reverse_charge",
       "source": {"file": "invoice.pdf", "sha256": "<sha256 of the PDF: shasum -a 256 <invoice.pdf>>"}
     }
   $ aga books import <invoice.json> --ksef-number <KSeF number> --yes
   $ aga books fx-fetch   # the NBP rate the invoice needs
   Arguments:
     <invoice.json>  invoice JSON in the sale-invoice/v1 format, kept outside the books; - reads stdin
     --ksef-number   number KSeF gave the invoice; leave it out if you get it later (books set-ksef)
     --yes           import without asking; the summary of the invoice is printed first

3. Wait for 2026-01 to end
   2026-01 ends on 2026-01-31; import its invoices as you issue them and its purchases as you receive them
   $ aga books period show 2026-01
   Arguments:
     <YYYY-MM>  the month

   a) Polish purchases, and sales issued elsewhere: fetch them from KSeF
   $ aga invoice fetch

   b) a service bought from abroad, or a Polish invoice not in KSeF such as a paragon z NIP: import it from its JSON
   $ aga books import-purchase <purchase.json> --yes
   Arguments:
     <purchase.json>  purchase JSON in the purchase-invoice/v1 (from abroad) or domestic-purchase/v1 (Polish) format, kept outside the books; - reads stdin
     --yes            import without asking; the summary of the invoice is printed first
`, aga(t, `next`))
	write(t, "books/inputs/opening.json", `{
  "schema": "opening/v1",
  "start": "2026-01",
  "register_last_lp": 0,
  "ytd_revenue": "0.00",
  "pit_carry": "0.00",
  "prev_year_revenue_after_social": "231772.12"
}
`)
	aga(t, `books replay --reason "2025 revenue less social contributions"`)
	// December's contributions are paid in January and lower its PPE
	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-01 · pełny ZUS from 2024-06
Open months: 2026-01 · last closed: none · invoices: 0
KSeF: prod · token · NIP 5555555555

Next steps:

1. Issue or import your first invoice
   no invoices yet

   a) issue it through aga
   $ aga invoice setup --from <earlier-invoice.xml>   # profile and client from an FA(3) XML
   $ aga invoice new --client <client>
   $ aga invoice issue <number>
   Arguments:
     --from    an FA(3) XML of an invoice you issued earlier (from KSeF or inFakt): the profile and the first client come from it
     --client  id of the client, as invoice client list shows it; the draft starts from its items
     <number>  number of the invoice to send, as invoice new printed it (e.g. FV/2026/10/001)

   b) or import one issued elsewhere, from its PDF
   Write <invoice.json> outside the books (from the invoice PDF or your parser: only what is printed on the invoice):
     {
       "schema": "sale-invoice/v1",
       "number": "FV/2026/01/001",
       "issue_date": "2026-02-05",
       "service_period": {"from": "2026-01-01", "to": "2026-01-31"},
       "currency": "<the invoice's currency, such as EUR>",
       "seller": {"name": "<your name>", "nip": "5555555555"},
       "buyer": {"name": "<client>", "country": "<client's country code>", "vat_id": "<client's EU VAT ID; outside the EU, a tax_id or none>"},
       "items": [{"name": "Software development services", "quantity": "1", "unit": "service", "net_price": "5000.00"}],
       "net_total": "5000.00",
       "vat_treatment": "reverse_charge",
       "source": {"file": "invoice.pdf", "sha256": "<sha256 of the PDF: shasum -a 256 <invoice.pdf>>"}
     }
   $ aga books import <invoice.json> --ksef-number <KSeF number> --yes
   $ aga books fx-fetch   # the NBP rate the invoice needs
   Arguments:
     <invoice.json>  invoice JSON in the sale-invoice/v1 format, kept outside the books; - reads stdin
     --ksef-number   number KSeF gave the invoice; leave it out if you get it later (books set-ksef)
     --yes           import without asking; the summary of the invoice is printed first

2. Pay ZUS for 2025-12 and record it
   expected DRA for 2025-12 (due 2026-01-20): social contributions 1518.98, Fundusz Pracy 127.49, health contribution 769.43
   $ aga books zus-paid --date YYYY-MM-DD --for 2025-12 --as-expected
   $ aga books zus-paid --date YYYY-MM-DD --for 2025-12 --social 1518.98 --labour-fund 127.49 --health 769.43   # if you paid other amounts
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --as-expected  record the rest of the expected DRA (all of it when nothing is recorded yet); the amounts are written into the payment
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

3. Wait for 2026-01 to end
   2026-01 ends on 2026-01-31; import its invoices as you issue them and its purchases as you receive them
   $ aga books period show 2026-01
   Arguments:
     <YYYY-MM>  the month

   a) Polish purchases, and sales issued elsewhere: fetch them from KSeF
   $ aga invoice fetch

   b) a service bought from abroad, or a Polish invoice not in KSeF such as a paragon z NIP: import it from its JSON
   $ aga books import-purchase <purchase.json> --yes
   Arguments:
     <purchase.json>  purchase JSON in the purchase-invoice/v1 (from abroad) or domestic-purchase/v1 (Polish) format, kept outside the books; - reads stdin
     --yes            import without asking; the summary of the invoice is printed first
`, aga(t, `next`))

	invoice := func(number, from, to, issued string) string {
		return `{
  "schema": "sale-invoice/v1",
  "number": "` + number + `",
  "issue_date": "` + issued + `",
  "service_period": {"from": "` + from + `", "to": "` + to + `"},
  "currency": "EUR",
  "seller": {"name": "Jan Kowalski", "nip": "5555555555"},
  "buyer": {"name": "UAB Example", "country": "LT", "vat_id": "LT123456789"},
  "items": [{"name": "Software development services", "quantity": "1", "unit": "service", "net_price": "5000.00"}],
  "net_total": "5000.00",
  "vat_treatment": "reverse_charge",
  "source": {"file": "invoice.pdf", "sha256": "` + strings.Repeat(number[8:10], 32) + `"}
}
`
	}

	t.Setenv("AGA_TODAY", "2026-01-20")
	aga(t, `books zus-paid --date 2026-01-20 --for 2025-12 --as-expected`)

	// each month is invoiced on the 5th of the next, filed and closed
	t.Setenv("AGA_TODAY", "2026-02-05")
	write(t, "invoice.json", invoice("FV/2026/01/001", "2026-01-01", "2026-01-31", "2026-02-05"))
	aga(t, `books import invoice.json --ksef-number 5555555555-20260205-0A1B2C3D4E5F-01 --yes`)
	aga(t, `books fx-fetch`)
	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-01 · pełny ZUS from 2024-06
Open months: 2026-01 · last closed: none · invoices: 1
KSeF: prod · token · NIP 5555555555

Next steps:

1. Record payments when they arrive
   invoice FV/2026/01/001: 5000.00 EUR not paid yet
   $ aga books pay FV/2026/01/001 --date YYYY-MM-DD --amount 5000.00
   Arguments:
     <invoice>  invoice number, as printed on the invoice (e.g. FV/2026/09/001)
     --date     date of the payment (YYYY-MM-DD): when the money arrived on your account, or when you paid a purchase
     --amount   amount paid, in the document currency (gross for a Polish purchase); a part payment is fine

2. Record the health contributions declared for 2025
   the rozliczenie roczne of 2025, in the April DRA of 2026, needs the health contributions declared for the whole of 2025
   if the April DRA of 2026 was filed already, take its block XII field 25; else add up the health contributions of the DRAs for 2025-01–2025-12
   the DRAs for 2025-01–2025-11 are your earlier bookkeeping's; the one for 2025-12, which aga made, has 769.43
   $ aga books health-declared 2025 <amount>
   Arguments:
     <YYYY>    the year before the books start
     <amount>  the health contributions declared for the whole year, in PLN: the April DRA's block XII field 25, or the sum of the year's monthly DRAs

3. Pay ZUS for 2026-01 and record it
   expected DRA for 2026-01 (due 2026-02-20): social contributions 1649.82, Fundusz Pracy 138.47, health contribution 498.35
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-01 --as-expected
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-01 --social 1649.82 --labour-fund 138.47 --health 498.35   # if you paid other amounts
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --as-expected  record the rest of the expected DRA (all of it when nothing is recorded yet); the amounts are written into the payment
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

4. File 2026-01 and close it
   2026-01 is complete: PPE and DRA are due on 2026-02-20, JPK_V7M and VAT-UE on 2026-02-25
   $ aga invoice fetch                      # first: what KSeF has for the month
   $ aga books period show 2026-01          # the figures to file
   $ aga books period show 2026-01 --json   # for a JPK/VAT-UE transformer
   $ aga books period close 2026-01         # after filing
   Arguments:
     <YYYY-MM>  the month
     --json     print the period/v1 JSON instead of the summary
`, aga(t, `next`))
	aga(t, `books zus-paid --date 2026-02-20 --for 2026-01 --as-expected`)
	aga(t, `books period close 2026-01`)
	// January's PPE deducts December's contributions
	assert.Equal(t, `2026-01 (closed)
rate NBP 30/A/NBP/2026 2026-01-30: 4.2030 EUR/PLN (pit, vat)

EWIDENCJA PRZYCHODÓW
    1  2026-01-31  FV/2026/01/001        12%      21015.00  

PPE 2026-01 (due 2026-02-20)
  revenue                                21015.00
  - social contributions paid             1518.98
  - 50% of health contribution paid        384.72
  base                                      19111
  tax 12%                                    2293

ZUS DRA 2026-01 (due 2026-02-20)
  pełny ZUS, contribution base (podstawa wymiaru) 5652.00
  social contributions (składki społeczne)  expected    1649.82  paid    1649.82
  Fundusz Pracy                             expected     138.47  paid     138.47
  health contribution (składka zdrowotna)   expected     498.35  paid     498.35  (revenue less social contributions, YTD 19496.02)

JPK_V7M 2026-01 (due 2026-02-25)
  LT123456789  UAB Example  FV/2026/01/001  KSeF 5555555555-20260205-0A1B2C3D4E5F-01  sale 2026-01-31  K_11 21015.00  K_12 21015.00
  P_11 21015  P_12 21015  VAT due 0

VAT-UE 2026-01 part E (due 2026-02-25)
  LT  123456789  21015
`, aga(t, `books period show 2026-01`))

	// the client pays a month later, at another rate
	t.Setenv("AGA_TODAY", "2026-02-12")
	aga(t, `books pay FV/2026/01/001 --date 2026-02-12 --amount 5000.00`)
	aga(t, `books fx-fetch`)

	t.Setenv("AGA_TODAY", "2026-03-05")
	write(t, "invoice.json", invoice("FV/2026/02/001", "2026-02-01", "2026-02-28", "2026-03-05"))
	aga(t, `books import invoice.json --ksef-number 5555555555-20260305-0A1B2C3D4E5F-01 --yes`)
	aga(t, `books fx-fetch`)
	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-01 · pełny ZUS from 2024-06
Open months: 2026-02 · last closed: 2026-01 · invoices: 2
KSeF: prod · token · NIP 5555555555

Next steps:

1. Record payments when they arrive
   invoice FV/2026/02/001: 5000.00 EUR not paid yet
   $ aga books pay FV/2026/02/001 --date YYYY-MM-DD --amount 5000.00
   Arguments:
     <invoice>  invoice number, as printed on the invoice (e.g. FV/2026/09/001)
     --date     date of the payment (YYYY-MM-DD): when the money arrived on your account, or when you paid a purchase
     --amount   amount paid, in the document currency (gross for a Polish purchase); a part payment is fine

2. Record the health contributions declared for 2025
   the rozliczenie roczne of 2025, in the April DRA of 2026, needs the health contributions declared for the whole of 2025
   if the April DRA of 2026 was filed already, take its block XII field 25; else add up the health contributions of the DRAs for 2025-01–2025-12
   the DRAs for 2025-01–2025-11 are your earlier bookkeeping's; the one for 2025-12, which aga made, has 769.43
   $ aga books health-declared 2025 <amount>
   Arguments:
     <YYYY>    the year before the books start
     <amount>  the health contributions declared for the whole year, in PLN: the April DRA's block XII field 25, or the sum of the year's monthly DRAs

3. Pay ZUS for 2026-02 and record it
   expected DRA for 2026-02 (due 2026-03-20): social contributions 1649.82, Fundusz Pracy 138.47, health contribution 498.35
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-02 --as-expected
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-02 --social 1649.82 --labour-fund 138.47 --health 498.35   # if you paid other amounts
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --as-expected  record the rest of the expected DRA (all of it when nothing is recorded yet); the amounts are written into the payment
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

4. File 2026-02 and close it
   2026-02 is complete: PPE and DRA are due on 2026-03-20, JPK_V7M and VAT-UE on 2026-03-25
   $ aga invoice fetch                      # first: what KSeF has for the month
   $ aga books period show 2026-02          # the figures to file
   $ aga books period show 2026-02 --json   # for a JPK/VAT-UE transformer
   $ aga books period close 2026-02         # after filing
   Arguments:
     <YYYY-MM>  the month
     --json     print the period/v1 JSON instead of the summary
`, aga(t, `next`))
	aga(t, `books zus-paid --date 2026-03-20 --for 2026-02 --as-expected`)
	aga(t, `books period close 2026-02`)

	t.Setenv("AGA_TODAY", "2026-03-12")
	aga(t, `books pay FV/2026/02/001 --date 2026-03-12 --amount 5000.00`)
	aga(t, `books fx-fetch`)

	t.Setenv("AGA_TODAY", "2026-04-07")
	write(t, "invoice.json", invoice("FV/2026/03/001", "2026-03-01", "2026-03-31", "2026-04-07"))
	aga(t, `books import invoice.json --ksef-number 5555555555-20260407-0A1B2C3D4E5F-01 --yes`)
	aga(t, `books fx-fetch`)
	// April's DRA settles 2025, which needs what was declared for the whole
	// of 2025: asked since December's DRA was paid
	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-01 · pełny ZUS from 2024-06
Open months: 2026-03 · last closed: 2026-02 · invoices: 3
KSeF: prod · token · NIP 5555555555

Next steps:

1. Record payments when they arrive
   invoice FV/2026/03/001: 5000.00 EUR not paid yet
   $ aga books pay FV/2026/03/001 --date YYYY-MM-DD --amount 5000.00
   Arguments:
     <invoice>  invoice number, as printed on the invoice (e.g. FV/2026/09/001)
     --date     date of the payment (YYYY-MM-DD): when the money arrived on your account, or when you paid a purchase
     --amount   amount paid, in the document currency (gross for a Polish purchase); a part payment is fine

2. Record the health contributions declared for 2025
   the rozliczenie roczne of 2025, in the April DRA of 2026, needs the health contributions declared for the whole of 2025
   if the April DRA of 2026 was filed already, take its block XII field 25; else add up the health contributions of the DRAs for 2025-01–2025-12
   the DRAs for 2025-01–2025-11 are your earlier bookkeeping's; the one for 2025-12, which aga made, has 769.43
   $ aga books health-declared 2025 <amount>
   Arguments:
     <YYYY>    the year before the books start
     <amount>  the health contributions declared for the whole year, in PLN: the April DRA's block XII field 25, or the sum of the year's monthly DRAs

3. Pay ZUS for 2026-03 and record it
   expected DRA for 2026-03 (due 2026-04-20): social contributions 1649.82, Fundusz Pracy 138.47, health contribution 498.35
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-03 --as-expected
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-03 --social 1649.82 --labour-fund 138.47 --health 498.35   # if you paid other amounts
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --as-expected  record the rest of the expected DRA (all of it when nothing is recorded yet); the amounts are written into the payment
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

4. File 2026-03 and close it
   2026-03 is complete: PPE and DRA are due on 2026-04-20, JPK_V7M and VAT-UE on 2026-04-25
   $ aga invoice fetch                      # first: what KSeF has for the month
   $ aga books period show 2026-03          # the figures to file
   $ aga books period show 2026-03 --json   # for a JPK/VAT-UE transformer
   $ aga books period close 2026-03         # after filing
   Arguments:
     <YYYY-MM>  the month
     --json     print the period/v1 JSON instead of the summary
`, aga(t, `next`))
	// the whole of 2025: January to November 7540.42 from the earlier
	// bookkeeping and December 769.43 from aga's DRA
	assert.Equal(t, "✓ health-declared 2025 8309.85 (commit ", aga(t, `books health-declared 2025 8309.85`)[:len("✓ health-declared 2025 8309.85 (commit ")])
	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-01 · pełny ZUS from 2024-06
Open months: 2026-03 · last closed: 2026-02 · invoices: 3
KSeF: prod · token · NIP 5555555555

Next steps:

1. Record payments when they arrive
   invoice FV/2026/03/001: 5000.00 EUR not paid yet
   $ aga books pay FV/2026/03/001 --date YYYY-MM-DD --amount 5000.00
   Arguments:
     <invoice>  invoice number, as printed on the invoice (e.g. FV/2026/09/001)
     --date     date of the payment (YYYY-MM-DD): when the money arrived on your account, or when you paid a purchase
     --amount   amount paid, in the document currency (gross for a Polish purchase); a part payment is fine

2. Pay ZUS for 2026-03 and record it
   expected DRA for 2026-03 (due 2026-04-20): social contributions 1649.82, Fundusz Pracy 138.47, health contribution 498.35
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-03 --as-expected
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-03 --social 1649.82 --labour-fund 138.47 --health 498.35   # if you paid other amounts
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --as-expected  record the rest of the expected DRA (all of it when nothing is recorded yet); the amounts are written into the payment
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

3. File 2026-03 and close it
   2026-03 is complete: PPE and DRA are due on 2026-04-20, JPK_V7M and VAT-UE on 2026-04-25
   $ aga invoice fetch                      # first: what KSeF has for the month
   $ aga books period show 2026-03          # the figures to file
   $ aga books period show 2026-03 --json   # for a JPK/VAT-UE transformer
   $ aga books period close 2026-03         # after filing
   Arguments:
     <YYYY-MM>  the month
     --json     print the period/v1 JSON instead of the summary
`, aga(t, `next`))
	aga(t, `books zus-paid --date 2026-04-20 --for 2026-03 --as-expected`)
	aga(t, `books period close 2026-03`)

	// the March invoice is paid at a rate the accountant books by hand: no
	// exchange difference from aga for this payment
	t.Setenv("AGA_TODAY", "2026-04-14")
	aga(t, `books pay FV/2026/03/001 --date 2026-04-14 --amount 5000.00 --no-fx-difference --reason "difference booked by the accountant"`)

	t.Setenv("AGA_TODAY", "2026-05-05")
	write(t, "invoice.json", invoice("FV/2026/04/001", "2026-04-01", "2026-04-30", "2026-05-05"))
	aga(t, `books import invoice.json --ksef-number 5555555555-20260505-0A1B2C3D4E5F-01 --yes`)
	aga(t, `books fx-fetch`)
	// April crosses 60,000 PLN, and its DRA carries the rozliczenie roczne
	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-01 · pełny ZUS from 2024-06
Open months: 2026-04 · last closed: 2026-03 · invoices: 4
KSeF: prod · token · NIP 5555555555

Next steps:

1. Fix the problems in the books
   invoice FV/2026/03/001: exchange difference of the payment of 2026-04-14 is set by you to 0.00; aga computes -8.50

2. Record payments when they arrive
   invoice FV/2026/04/001: 5000.00 EUR not paid yet
   $ aga books pay FV/2026/04/001 --date YYYY-MM-DD --amount 5000.00
   Arguments:
     <invoice>  invoice number, as printed on the invoice (e.g. FV/2026/09/001)
     --date     date of the payment (YYYY-MM-DD): when the money arrived on your account, or when you paid a purchase
     --amount   amount paid, in the document currency (gross for a Polish purchase); a part payment is fine

3. Pay ZUS for 2026-04 and record it
   expected DRA for 2026-04 (due 2026-05-20): social contributions 1649.82, Fundusz Pracy 138.47, health contribution 830.58 + rozliczenie roczne 923.26
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-04 --as-expected
   $ aga books zus-paid --date YYYY-MM-DD --for 2026-04 --social 1649.82 --labour-fund 138.47 --health 1753.84   # if you paid other amounts
   Arguments:
     --date         date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE
     --for          month the contributions are for (YYYY-MM), as on the DRA
     --as-expected  record the rest of the expected DRA (all of it when nothing is recorded yet); the amounts are written into the payment
     --social       social contributions paid (składki społeczne), without Fundusz Pracy
     --labour-fund  Fundusz Pracy paid
     --health       health contribution paid (składka zdrowotna)

4. File 2026-04 and close it
   2026-04 is complete: PPE and DRA are due on 2026-05-20, JPK_V7M and VAT-UE on 2026-05-25
   $ aga invoice fetch                      # first: what KSeF has for the month
   $ aga books period show 2026-04          # the figures to file
   $ aga books period show 2026-04 --json   # for a JPK/VAT-UE transformer
   $ aga books zus-dra 2026-04 --html --compare FILE.xml   # or compare aga's DRA with another program's file
   $ aga books period close 2026-04         # after filing
   Arguments:
     <YYYY-MM>  the month
     --json     print the period/v1 JSON instead of the summary
     --html     show the month's DRA as its form in HTML, recording nothing; what the settings lack is a warning, not a refusal
     --compare  another program's KEDU file of the month, an export from ePłatnik for one: every field that differs is marked on the page with its value, and each document is summed up in the terminal
`, aga(t, `next`))
	aga(t, `books zus-paid --date 2026-05-20 --for 2026-04 --as-expected`)
	aga(t, `books period close 2026-04`)
	assert.Equal(t, `2026-04 (closed)
rate NBP 119/A/NBP/2026 2026-04-29: 4.2029 EUR/PLN (pit, vat)

EWIDENCJA PRZYCHODÓW
    6  2026-04-30  FV/2026/04/001        12%      21014.50  
  exchange difference of FV/2026/03/001 (payment 2026-04-14) set by you: none — difference booked by the accountant (aga computes -8.50)

PPE 2026-04 (due 2026-05-20)
  revenue                                21014.50
  - social contributions paid             1649.82
  - 50% of health contribution paid        249.18
  base                                      19116
  tax 12%                                    2294

ZUS DRA 2026-04 (due 2026-05-20)
  pełny ZUS, contribution base (podstawa wymiaru) 5652.00
  social contributions (składki społeczne)  expected    1649.82  paid    1649.82
  Fundusz Pracy                             expected     138.47  paid     138.47
  health contribution (składka zdrowotna)   expected     830.58  paid    1753.84  (revenue less social contributions, YTD 77572.06)
  rozliczenie roczne 2025: 12 months × 100% bracket (revenue less social contributions 231772.12) = 9233.11, declared 8309.85
    to pay with this DRA: 923.26

JPK_V7M 2026-04 (due 2026-05-25)
  LT123456789  UAB Example  FV/2026/04/001  KSeF 5555555555-20260505-0A1B2C3D4E5F-01  sale 2026-04-30  K_11 21014.50  K_12 21014.50
  P_11 21015  P_12 21015  VAT due 0

VAT-UE 2026-04 part E (due 2026-05-25)
  LT  123456789  21015
`, aga(t, `books period show 2026-04`))
	// February holds January's exchange difference
	assert.Equal(t, `2026-02 (closed)
rate NBP 42/A/NBP/2026 2026-02-11: 4.2011 EUR/PLN (fx_difference)
rate NBP 58/A/NBP/2026 2026-02-27: 4.2027 EUR/PLN (pit, vat)

EWIDENCJA PRZYCHODÓW
    2  2026-02-12  DW/RK/P/FV/2026/01/001  12%         -9.50  różnice kursowe FV/2026/01/001 (wpłata 2026-02-12)
    3  2026-02-28  FV/2026/02/001        12%      21013.50  

PPE 2026-02 (due 2026-03-20)
  revenue                                21004.00
  - social contributions paid             1649.82
  - 50% of health contribution paid        249.18
  base                                      19105
  tax 12%                                    2293

ZUS DRA 2026-02 (due 2026-03-20)
  pełny ZUS, contribution base (podstawa wymiaru) 5652.00
  social contributions (składki społeczne)  expected    1649.82  paid    1649.82
  Fundusz Pracy                             expected     138.47  paid     138.47
  health contribution (składka zdrowotna)   expected     498.35  paid     498.35  (revenue less social contributions, YTD 38850.20)

JPK_V7M 2026-02 (due 2026-03-25)
  LT123456789  UAB Example  FV/2026/02/001  KSeF 5555555555-20260305-0A1B2C3D4E5F-01  sale 2026-02-28  K_11 21013.50  K_12 21013.50
  P_11 21014  P_12 21014  VAT due 0

VAT-UE 2026-02 part E (due 2026-03-25)
  LT  123456789  21014
`, aga(t, `books period show 2026-02`))
	assert.Equal(t, `Books: ~/books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-01 · pełny ZUS from 2024-06
Open months: 2026-05 · last closed: 2026-04 · invoices: 4
KSeF: prod · token · NIP 5555555555

Next steps:

1. Record payments when they arrive
   invoice FV/2026/04/001: 5000.00 EUR not paid yet
   $ aga books pay FV/2026/04/001 --date YYYY-MM-DD --amount 5000.00
   Arguments:
     <invoice>  invoice number, as printed on the invoice (e.g. FV/2026/09/001)
     --date     date of the payment (YYYY-MM-DD): when the money arrived on your account, or when you paid a purchase
     --amount   amount paid, in the document currency (gross for a Polish purchase); a part payment is fine

2. Wait for 2026-05 to end
   2026-05 ends on 2026-05-31; import its invoices as you issue them and its purchases as you receive them
   $ aga books period show 2026-05
   Arguments:
     <YYYY-MM>  the month

   a) Polish purchases, and sales issued elsewhere: fetch them from KSeF
   $ aga invoice fetch

   b) a service bought from abroad, or a Polish invoice not in KSeF such as a paragon z NIP: import it from its JSON
   $ aga books import-purchase <purchase.json> --yes
   Arguments:
     <purchase.json>  purchase JSON in the purchase-invoice/v1 (from abroad) or domestic-purchase/v1 (Polish) format, kept outside the books; - reads stdin
     --yes            import without asking; the summary of the invoice is printed first
`, aga(t, `next`))
}

// TestE2E_Next_Polish follows January 2026 in Polish, from no books to
// the first closed month: every step, argument and refusal as a Polish user
// reads it
func TestE2E_Next_Polish(t *testing.T) {
	newBooksUser(t)
	t.Setenv("AGA_LANG", "pl")

	// january: books, parameters and health mode as suggested
	t.Setenv("AGA_TODAY", "2026-01-02")
	assert.Equal(t, `
Następne kroki:

1. Utwórz swoje księgi
   katalog ksiąg ~/books (AGA_BOOKS_DIR) jeszcze nie istnieje: books init utworzy go razem z księgami
   formularz na https://agnieszka.app/start/#books-init pyta o Twoją działalność i tworzy Twoje polecenie books init, podając, skąd wziąć każdą wartość
   $ aga books init --nip <twój NIP> --start 2026-01 --zus-type preferential --preferential-since RRRR-MM
   $ aga books init --nip <twój NIP> --start 2026-01 --zus-type full --sickness
   $ aga books init --nip <twój NIP> --zus-type preferential --business-start RRRR-MM-DD   # nowa działalność
   $ aga books init --nip <twój NIP> --zus-type start-relief --business-start RRRR-MM-DD   # nowa działalność, ulga na start
   $ aga books init --nip <twój NIP> --start RRRR-07 --register-last-lp 14 --ytd-revenue 126000 --pit-carry 0   # start w trakcie roku
   $ aga next   # potem zobacz, co dalej
   Argumenty:
     --nip                 Twój NIP, 10 cyfr; musi się zgadzać z NIP sprzedawcy na Twoich fakturach
     --start               pierwszy miesiąc ksiąg (RRRR-MM); wcześniejsze miesiące zostają w dotychczasowej księgowości
     --zus-type            Twój status ZUS od pierwszego miesiąca: full (pełny ZUS), preferential (preferencyjny ZUS), start-relief (ulga na start) albo small-plus (Mały ZUS Plus)
     --preferential-since  pierwszy pełny miesiąc preferencyjnego ZUS, jeśli zaczął się przed księgami (RRRR-MM; przy starcie 16. dnia następny miesiąc); od niego aga liczy 24 miesiące
     --sickness            płacisz dobrowolne ubezpieczenie chorobowe; pomiń, jeśli nie
     --business-start      data rozpoczęcia działalności (RRRR-MM-DD); księgi zaczynają się w jej miesiącu albo w --start, gdy jest późniejszy; ulga na start trwa od niej 6 pełnych miesięcy
     --register-last-lp    start w trakcie roku: ostatnia lp w ewidencji w tym roku przed --start
     --ytd-revenue         start w trakcie roku: przychód z ewidencji w tym roku przed --start, w PLN
     --pit-carry           start w trakcie roku: niewykorzystane odliczenia PPE przeniesione na --start, w PLN
`, aga(t, `next`))
	assert.Equal(t, `✓ Księgi utworzone w ~/books
status ZUS: pełny ZUS od 2026-01
Język: pl, zapisany w config.json; aga config language en|pl go zmienia
parametry ZUS 2026: wartości aga, sprawdź je z komunikatami ZUS
Księgi zaczynają się w 2026-01: importuj wcześniejsze faktury tylko wtedy, gdy są opłacane od 2026-01.

Dalej: aga next   # co teraz zrobić, z przykładowymi danymi i poleceniami
`, aga(t, `books init --nip 5555555555 --start 2026-01 --zus-type full`))
	aga(t, `ksef config --token test-token`)
	assert.Equal(t, `Księgi: ~/books (AGA_BOOKS_DIR)
podatnik 5555555555 · początek ksiąg 2026-01 · pełny ZUS od 2026-01
Otwarte miesiące: 2026-01 · ostatni zamknięty: brak · faktury: 0
KSeF: prod · token · NIP 5555555555

Następne kroki:

1. Wybierz tryb składki zdrowotnej na 2026
   wybierasz go w DRA za styczeń 2026, z terminem 2026-02-20; bez niego aga nie liczy składki zdrowotnej w 2026
   current-year: każdy miesiąc według tegorocznego przychodu pomniejszonego o składki społeczne, wyżej po przekroczeniu progu
   previous-year: cały rok według przychodu z poprzedniego roku pomniejszonego o składki społeczne; tylko przy działalności przez cały poprzedni rok
   $ aga books health-mode 2026 --mode current-year
   $ aga books health-mode 2026 --mode previous-year
   Argumenty:
     <RRRR>  rok
     --mode  current-year: według tegorocznego przychodu, miesiąc po miesiącu; previous-year: według przychodu z poprzedniego roku na cały rok

2. Wystaw albo zaimportuj pierwszą fakturę
   jeszcze brak faktur

   a) wystaw ją przez aga
   $ aga invoice setup --from <wcześniejsza-faktura.xml>   # profil i klient z XML FA(3)
   $ aga invoice new --client <klient>
   $ aga invoice issue <numer>
   Argumenty:
     --from    XML FA(3) faktury wystawionej wcześniej (z KSeF albo inFakt): z niego powstają profil i pierwszy klient
     --client  identyfikator klienta, jak pokazuje go invoice client list; szkic zaczyna się od jego pozycji
     <numer>   numer faktury do wysłania, jak wypisało go invoice new (np. FV/2026/10/001)

   b) albo zaimportuj wystawioną gdzie indziej, z jej PDF
   Zapisz <faktura.json> poza księgami (z PDF faktury albo z parsera: tylko to, co jest na fakturze):
     {
       "schema": "sale-invoice/v1",
       "number": "FV/2026/01/001",
       "issue_date": "2026-02-05",
       "service_period": {"from": "2026-01-01", "to": "2026-01-31"},
       "currency": "<waluta faktury, na przykład EUR>",
       "seller": {"name": "<twoje imię i nazwisko>", "nip": "5555555555"},
       "buyer": {"name": "<klient>", "country": "<kod kraju klienta>", "vat_id": "<unijny numer VAT klienta; spoza UE tax_id albo żaden>"},
       "items": [{"name": "Software development services", "quantity": "1", "unit": "service", "net_price": "5000.00"}],
       "net_total": "5000.00",
       "vat_treatment": "reverse_charge",
       "source": {"file": "invoice.pdf", "sha256": "<sha256 pliku PDF: shasum -a 256 <faktura.pdf>>"}
     }
   $ aga books import <faktura.json> --ksef-number <numer KSeF> --yes
   $ aga books fx-fetch   # kurs NBP potrzebny fakturze
   Argumenty:
     <faktura.json>  JSON faktury w formacie sale-invoice/v1, trzymany poza księgami; - czyta ze stdin
     --ksef-number   numer nadany fakturze przez KSeF; pomiń, jeśli dostaniesz go później (books set-ksef)
     --yes           importuj bez pytania; najpierw wypisuje podsumowanie faktury

3. Jeśli ZUS za 2025-12 zapłacono w 2026-01, zapisz wpłatę
   ZUS zapłacony w 2026-01 obniża PPE za ten miesiąc: składki społeczne w całości, składka zdrowotna w połowie
   aga nie wylicza DRA za 2025-12, bo nie ma dla niego zapisanego statusu ZUS: podaj datę i kwoty swojej wpłaty, podzielone jak na DRA złożonej przez wcześniejszą księgowość
   $ aga books zus-paid --date RRRR-MM-DD --for 2025-12 --social <kwota> --labour-fund <kwota> --health <kwota>
   Argumenty:
     --date         data zapłaty ZUS (RRRR-MM-DD); odliczenie liczy się w PPE tego miesiąca
     --for          miesiąc, za który są składki (RRRR-MM), jak na DRA
     --social       zapłacone składki społeczne, bez Funduszu Pracy
     --labour-fund  zapłacony Fundusz Pracy
     --health       zapłacona składka zdrowotna

4. Zapisz składki zdrowotne zadeklarowane za 2025
   rozliczenie roczne 2025, w DRA za kwiecień 2026, wymaga składek zdrowotnych zadeklarowanych za cały 2025
   jeśli DRA za kwiecień 2026 jest już złożona, weź z niej blok XII pole 25; w przeciwnym razie zsumuj składki zdrowotne z DRA za 2025-01–2025-12
   $ aga books health-declared 2025 <kwota>
   Argumenty:
     <RRRR>   rok przed startem ksiąg
     <kwota>  składki zdrowotne zadeklarowane za cały rok, w PLN: DRA za kwiecień, blok XII pole 25, albo suma miesięcznych DRA tego roku

5. Poczekaj na koniec 2026-01
   2026-01 kończy się 2026-01-31; importuj faktury na bieżąco, gdy je wystawiasz, a zakupy, gdy je otrzymujesz
   $ aga books period show 2026-01
   Argumenty:
     <RRRR-MM>  miesiąc

   a) polskie zakupy i sprzedaż wystawiona gdzie indziej: pobierz je z KSeF
   $ aga invoice fetch

   b) usługa kupiona za granicą albo polska faktura spoza KSeF, na przykład paragon z NIP: zaimportuj ją z jej JSON
   $ aga books import-purchase <zakup.json> --yes
   Argumenty:
     <zakup.json>  JSON zakupu w formacie purchase-invoice/v1 (z zagranicy) lub domestic-purchase/v1 (krajowy), trzymany poza księgami; - czyta ze stdin
     --yes         importuj bez pytania; najpierw wypisuje podsumowanie faktury
`, aga(t, `next`))
	aga(t, `books health-mode 2026 --mode current-year`)

	// the month has not ended: closing it is refused
	t.Setenv("AGA_TODAY", "2026-01-28")
	assert.Equal(t, `Księgi: ~/books (AGA_BOOKS_DIR)
podatnik 5555555555 · początek ksiąg 2026-01 · pełny ZUS od 2026-01
Otwarte miesiące: 2026-01 · ostatni zamknięty: brak · faktury: 0
KSeF: prod · token · NIP 5555555555

Następne kroki:

1. Wystaw albo zaimportuj pierwszą fakturę
   jeszcze brak faktur

   a) wystaw ją przez aga
   $ aga invoice setup --from <wcześniejsza-faktura.xml>   # profil i klient z XML FA(3)
   $ aga invoice new --client <klient>
   $ aga invoice issue <numer>
   Argumenty:
     --from    XML FA(3) faktury wystawionej wcześniej (z KSeF albo inFakt): z niego powstają profil i pierwszy klient
     --client  identyfikator klienta, jak pokazuje go invoice client list; szkic zaczyna się od jego pozycji
     <numer>   numer faktury do wysłania, jak wypisało go invoice new (np. FV/2026/10/001)

   b) albo zaimportuj wystawioną gdzie indziej, z jej PDF
   Zapisz <faktura.json> poza księgami (z PDF faktury albo z parsera: tylko to, co jest na fakturze):
     {
       "schema": "sale-invoice/v1",
       "number": "FV/2026/01/001",
       "issue_date": "2026-02-05",
       "service_period": {"from": "2026-01-01", "to": "2026-01-31"},
       "currency": "<waluta faktury, na przykład EUR>",
       "seller": {"name": "<twoje imię i nazwisko>", "nip": "5555555555"},
       "buyer": {"name": "<klient>", "country": "<kod kraju klienta>", "vat_id": "<unijny numer VAT klienta; spoza UE tax_id albo żaden>"},
       "items": [{"name": "Software development services", "quantity": "1", "unit": "service", "net_price": "5000.00"}],
       "net_total": "5000.00",
       "vat_treatment": "reverse_charge",
       "source": {"file": "invoice.pdf", "sha256": "<sha256 pliku PDF: shasum -a 256 <faktura.pdf>>"}
     }
   $ aga books import <faktura.json> --ksef-number <numer KSeF> --yes
   $ aga books fx-fetch   # kurs NBP potrzebny fakturze
   Argumenty:
     <faktura.json>  JSON faktury w formacie sale-invoice/v1, trzymany poza księgami; - czyta ze stdin
     --ksef-number   numer nadany fakturze przez KSeF; pomiń, jeśli dostaniesz go później (books set-ksef)
     --yes           importuj bez pytania; najpierw wypisuje podsumowanie faktury

2. Jeśli ZUS za 2025-12 zapłacono w 2026-01, zapisz wpłatę
   ZUS zapłacony w 2026-01 obniża PPE za ten miesiąc: składki społeczne w całości, składka zdrowotna w połowie
   aga nie wylicza DRA za 2025-12, bo nie ma dla niego zapisanego statusu ZUS: podaj datę i kwoty swojej wpłaty, podzielone jak na DRA złożonej przez wcześniejszą księgowość
   $ aga books zus-paid --date RRRR-MM-DD --for 2025-12 --social <kwota> --labour-fund <kwota> --health <kwota>
   Argumenty:
     --date         data zapłaty ZUS (RRRR-MM-DD); odliczenie liczy się w PPE tego miesiąca
     --for          miesiąc, za który są składki (RRRR-MM), jak na DRA
     --social       zapłacone składki społeczne, bez Funduszu Pracy
     --labour-fund  zapłacony Fundusz Pracy
     --health       zapłacona składka zdrowotna

3. Zapisz składki zdrowotne zadeklarowane za 2025
   rozliczenie roczne 2025, w DRA za kwiecień 2026, wymaga składek zdrowotnych zadeklarowanych za cały 2025
   jeśli DRA za kwiecień 2026 jest już złożona, weź z niej blok XII pole 25; w przeciwnym razie zsumuj składki zdrowotne z DRA za 2025-01–2025-12
   $ aga books health-declared 2025 <kwota>
   Argumenty:
     <RRRR>   rok przed startem ksiąg
     <kwota>  składki zdrowotne zadeklarowane za cały rok, w PLN: DRA za kwiecień, blok XII pole 25, albo suma miesięcznych DRA tego roku

4. Poczekaj na koniec 2026-01
   2026-01 kończy się 2026-01-31; importuj faktury na bieżąco, gdy je wystawiasz, a zakupy, gdy je otrzymujesz
   $ aga books period show 2026-01
   Argumenty:
     <RRRR-MM>  miesiąc

   a) polskie zakupy i sprzedaż wystawiona gdzie indziej: pobierz je z KSeF
   $ aga invoice fetch

   b) usługa kupiona za granicą albo polska faktura spoza KSeF, na przykład paragon z NIP: zaimportuj ją z jej JSON
   $ aga books import-purchase <zakup.json> --yes
   Argumenty:
     <zakup.json>  JSON zakupu w formacie purchase-invoice/v1 (z zagranicy) lub domestic-purchase/v1 (krajowy), trzymany poza księgami; - czyta ze stdin
     --yes         importuj bez pytania; najpierw wypisuje podsumowanie faktury
`, aga(t, `next`))
	assert.Equal(t, `Błąd: nie można zamknąć 2026-01: kończy się 2026-01-31; złóż deklaracje i zamknij go od 2026-02-01
`, agaFails(t, `books period close 2026-01`))

	// february: invoice January, pay ZUS, file and close
	t.Setenv("AGA_TODAY", "2026-02-03")
	write(t, "invoice.json", `{
  "schema": "sale-invoice/v1",
  "number": "FV/2026/01/001",
  "issue_date": "2026-02-03",
  "service_period": {"from": "2026-01-01", "to": "2026-01-31"},
  "currency": "EUR",
  "seller": {"name": "Jan Kowalski", "nip": "5555555555"},
  "buyer": {"name": "UAB Example", "country": "LT", "vat_id": "LT123456789"},
  "items": [{"name": "Software development services", "quantity": "1", "unit": "service", "net_price": "5000.00"}],
  "net_total": "5000.00",
  "vat_treatment": "reverse_charge",
  "source": {"file": "invoice.pdf", "sha256": "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"}
}
`)
	aga(t, `books import invoice.json --ksef-number 5555555555-20260203-0A1B2C3D4E5F-01 --yes`)
	aga(t, `books fx-fetch`)
	assert.Equal(t, `Księgi: ~/books (AGA_BOOKS_DIR)
podatnik 5555555555 · początek ksiąg 2026-01 · pełny ZUS od 2026-01
Otwarte miesiące: 2026-01 · ostatni zamknięty: brak · faktury: 1
KSeF: prod · token · NIP 5555555555

Następne kroki:

1. Zapisuj wpłaty, gdy przychodzą
   faktura FV/2026/01/001: 5000.00 EUR jeszcze niezapłacone
   $ aga books pay FV/2026/01/001 --date RRRR-MM-DD --amount 5000.00
   Argumenty:
     <faktura>  numer faktury, jak na fakturze (np. FV/2026/09/001)
     --date     data płatności (RRRR-MM-DD): wpływu pieniędzy na konto albo zapłaty za zakup
     --amount   zapłacona kwota w walucie dokumentu (brutto dla zakupu krajowego); może być częściowa

2. Jeśli ZUS za 2025-12 zapłacono w 2026-01, zapisz wpłatę
   ZUS zapłacony w 2026-01 obniża PPE za ten miesiąc: składki społeczne w całości, składka zdrowotna w połowie
   aga nie wylicza DRA za 2025-12, bo nie ma dla niego zapisanego statusu ZUS: podaj datę i kwoty swojej wpłaty, podzielone jak na DRA złożonej przez wcześniejszą księgowość
   $ aga books zus-paid --date RRRR-MM-DD --for 2025-12 --social <kwota> --labour-fund <kwota> --health <kwota>
   Argumenty:
     --date         data zapłaty ZUS (RRRR-MM-DD); odliczenie liczy się w PPE tego miesiąca
     --for          miesiąc, za który są składki (RRRR-MM), jak na DRA
     --social       zapłacone składki społeczne, bez Funduszu Pracy
     --labour-fund  zapłacony Fundusz Pracy
     --health       zapłacona składka zdrowotna

3. Zapisz składki zdrowotne zadeklarowane za 2025
   rozliczenie roczne 2025, w DRA za kwiecień 2026, wymaga składek zdrowotnych zadeklarowanych za cały 2025
   jeśli DRA za kwiecień 2026 jest już złożona, weź z niej blok XII pole 25; w przeciwnym razie zsumuj składki zdrowotne z DRA za 2025-01–2025-12
   $ aga books health-declared 2025 <kwota>
   Argumenty:
     <RRRR>   rok przed startem ksiąg
     <kwota>  składki zdrowotne zadeklarowane za cały rok, w PLN: DRA za kwiecień, blok XII pole 25, albo suma miesięcznych DRA tego roku

4. Zapłać ZUS za 2026-01 i zapisz wpłatę
   należne DRA za 2026-01 (termin 2026-02-20): składki społeczne 1649.82, Fundusz Pracy 138.47, składka zdrowotna 498.35
   $ aga books zus-paid --date RRRR-MM-DD --for 2026-01 --as-expected
   $ aga books zus-paid --date RRRR-MM-DD --for 2026-01 --social 1649.82 --labour-fund 138.47 --health 498.35   # jeśli zapłaciłeś inne kwoty
   Argumenty:
     --date         data zapłaty ZUS (RRRR-MM-DD); odliczenie liczy się w PPE tego miesiąca
     --for          miesiąc, za który są składki (RRRR-MM), jak na DRA
     --as-expected  zapisz resztę należnego DRA (całość, gdy nic nie jest jeszcze zapisane); kwoty trafiają do płatności
     --social       zapłacone składki społeczne, bez Funduszu Pracy
     --labour-fund  zapłacony Fundusz Pracy
     --health       zapłacona składka zdrowotna

5. Rozlicz 2026-01 i zamknij go
   2026-01 jest kompletny: PPE i DRA w terminie do 2026-02-20, JPK_V7M i VAT-UE do 2026-02-25
   $ aga invoice fetch                      # najpierw: co KSeF ma za ten miesiąc
   $ aga books period show 2026-01          # kwoty do deklaracji
   $ aga books period show 2026-01 --json   # dla transformatora JPK/VAT-UE
   $ aga books period close 2026-01         # po złożeniu deklaracji
   Argumenty:
     <RRRR-MM>  miesiąc
     --json     wypisz JSON period/v1 zamiast podsumowania
`, aga(t, `next`))
	aga(t, `books zus-paid --date 2026-02-20 --for 2026-01 --as-expected`)
	assert.Contains(t, aga(t, `books period close 2026-01`), "oznaczono tagiem period/2026-01\n")
	assert.Equal(t, `Księgi: ~/books (AGA_BOOKS_DIR)
podatnik 5555555555 · początek ksiąg 2026-01 · pełny ZUS od 2026-01
Otwarte miesiące: 2026-02 · ostatni zamknięty: 2026-01 · faktury: 1
KSeF: prod · token · NIP 5555555555

Następne kroki:

1. Zapisuj wpłaty, gdy przychodzą
   faktura FV/2026/01/001: 5000.00 EUR jeszcze niezapłacone
   $ aga books pay FV/2026/01/001 --date RRRR-MM-DD --amount 5000.00
   Argumenty:
     <faktura>  numer faktury, jak na fakturze (np. FV/2026/09/001)
     --date     data płatności (RRRR-MM-DD): wpływu pieniędzy na konto albo zapłaty za zakup
     --amount   zapłacona kwota w walucie dokumentu (brutto dla zakupu krajowego); może być częściowa

2. Zapisz składki zdrowotne zadeklarowane za 2025
   rozliczenie roczne 2025, w DRA za kwiecień 2026, wymaga składek zdrowotnych zadeklarowanych za cały 2025
   jeśli DRA za kwiecień 2026 jest już złożona, weź z niej blok XII pole 25; w przeciwnym razie zsumuj składki zdrowotne z DRA za 2025-01–2025-12
   $ aga books health-declared 2025 <kwota>
   Argumenty:
     <RRRR>   rok przed startem ksiąg
     <kwota>  składki zdrowotne zadeklarowane za cały rok, w PLN: DRA za kwiecień, blok XII pole 25, albo suma miesięcznych DRA tego roku

3. Poczekaj na koniec 2026-02
   2026-02 kończy się 2026-02-28; importuj faktury na bieżąco, gdy je wystawiasz, a zakupy, gdy je otrzymujesz
   $ aga books period show 2026-02
   Argumenty:
     <RRRR-MM>  miesiąc

   a) polskie zakupy i sprzedaż wystawiona gdzie indziej: pobierz je z KSeF
   $ aga invoice fetch

   b) usługa kupiona za granicą albo polska faktura spoza KSeF, na przykład paragon z NIP: zaimportuj ją z jej JSON
   $ aga books import-purchase <zakup.json> --yes
   Argumenty:
     <zakup.json>  JSON zakupu w formacie purchase-invoice/v1 (z zagranicy) lub domestic-purchase/v1 (krajowy), trzymany poza księgami; - czyta ze stdin
     --yes         importuj bez pytania; najpierw wypisuje podsumowanie faktury
`, aga(t, `next`))
}

// TestE2E_Next_ParamsForOldBooks follows books made before books init
// wrote the ZUS parameters: aga next suggests books params, which writes
// aga's figures
func TestE2E_Next_ParamsForOldBooks(t *testing.T) {
	newBooksUser(t)
	t.Setenv("AGA_TODAY", "2026-01-20")
	aga(t, `books init --nip 5555555555 --start 2026-01 --zus-type full --health-mode current-year`)
	aga(t, `ksef config --token test-token`)
	if err := os.Remove(filepath.Join(os.Getenv("AGA_BOOKS_DIR"), "inputs", "params", "2026.json")); err != nil {
		t.Fatal(err)
	}
	aga(t, `books replay --reason "books from before aga wrote the parameters"`)

	assert.Contains(t, aga(t, `next`), `
1. Add the 2026 ZUS parameters
   no parameters for 2026 (aga books params 2026)
   $ aga books params 2026
   Arguments:
     <YYYY>  the year
`)
	out := aga(t, `books params 2026`)
	assert.Contains(t, out, "✓ params 2026 (commit ")
	assert.Contains(t, out, "ZUS parameters 2026: aga's figures, check them against the ZUS announcements\n")
	assert.NotContains(t, aga(t, `next`), "ZUS parameters")
}

// TestE2E_Next_CashYear follows books under kasowy PIT: an invoice is
// revenue when it is paid, at the rate of the business day before
func TestE2E_Next_CashYear(t *testing.T) {
	newBooksUser(t)
	t.Setenv("AGA_TODAY", "2026-10-07")
	assert.Contains(t, aga(t, `books init --nip 5555555555 --start 2026-09 --zus-type full --sickness --health-mode current-year --pit-method cash`),
		"PIT method: cash from 2026\n")
	write(t, "fv1.json", `{
  "schema": "sale-invoice/v1",
  "number": "FV/2026/09/001",
  "issue_date": "2026-10-06",
  "service_period": {"from": "2026-09-01", "to": "2026-09-30"},
  "currency": "EUR",
  "seller": {"name": "Jan Kowalski", "nip": "5555555555"},
  "buyer": {"name": "UAB Example", "country": "LT", "vat_id": "LT123456789"},
  "items": [{"name": "Software development services", "quantity": "1", "unit": "service", "net_price": "5000.00"}],
  "net_total": "5000.00",
  "vat_treatment": "reverse_charge",
  "source": {"file": "fv1.pdf", "sha256": "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"}
}
`)
	assert.Contains(t, aga(t, `books import fv1.json --yes`), "Note: kasowy PIT: the invoice is revenue when it is paid, each payment on its own date (aga books pay).\n")
	aga(t, `books fx-fetch`)
	sep := aga(t, `books period show 2026-09`)
	assert.Contains(t, sep, "EWIDENCJA PRZYCHODÓW\n  no entries\n", "no revenue at the end of the service")
	assert.Contains(t, sep, "  revenue                                    0.00\n")
	assert.Contains(t, sep, "FV/2026/09/001  KSeF BFK  sale 2026-09-30  K_11 21014.50", "VAT still follows the completion")

	t.Setenv("AGA_TODAY", "2026-10-15")
	aga(t, `books pay FV/2026/09/001 --date 2026-10-14 --amount 2000`)
	aga(t, `books fx-fetch`)
	oct := aga(t, `books period show 2026-10`)
	assert.Contains(t, oct, "    1  2026-10-14  FV/2026/09/001        12%       8402.60  wpłata 2026-10-14\n", "2000 EUR at 4.2013, the rate of 2026-10-13")
	assert.Contains(t, oct, "  revenue                                 8402.60\n")
	assert.Contains(t, aga(t, `next`), "   invoice FV/2026/09/001: 3000.00 EUR not paid yet\n")

	aga(t, `books zus-paid --date 2026-10-15 --for 2026-09 --as-expected`)
	aga(t, `books period close 2026-09`)
	assert.Contains(t, aga(t, `books period show 2026-09`), "2026-09 (closed)")
	assert.Contains(t, aga(t, `books period show 2026-10`), "wpłata 2026-10-14", "the payment stays October's revenue")
}

// TestE2E_Next_ClientInvoice follows a client invoiced every month: from the
// last 7 days of October aga next asks for its October invoice, after
// 15 November it says the invoice is late, and once the draft is made the
// drafts step takes over
func TestE2E_Next_ClientInvoice(t *testing.T) {
	newBooksUser(t)
	xml, err := os.ReadFile("internal/fa3/testdata/real/infakt.xml")
	if err != nil {
		t.Fatal(err)
	}
	write(t, "infakt.xml", string(xml))

	// September's invoice was issued in inFakt and is booked from its PDF
	t.Setenv("AGA_TODAY", "2026-10-20")
	aga(t, `books init --nip 5555555555 --start 2026-09 --zus-type full --sickness`)
	aga(t, `ksef config --token test-token`)
	aga(t, `invoice setup --from infakt.xml --client-id uab`)
	write(t, "invoice.json", `{
  "schema": "sale-invoice/v1",
  "number": "001/092026/1",
  "issue_date": "2026-10-05",
  "service_period": {"from": "2026-09-01", "to": "2026-09-30"},
  "currency": "EUR",
  "seller": {"name": "Jan Kowalski", "nip": "5555555555"},
  "buyer": {"name": "UAB Example", "country": "LT", "vat_id": "LT123456789012"},
  "items": [{"name": "Software development services", "quantity": "1", "unit": "service", "net_price": "8000.00"}],
  "net_total": "8000.00",
  "vat_treatment": "reverse_charge",
  "source": {"file": "invoice.pdf", "sha256": "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"}
}
`)
	aga(t, `books import invoice.json --yes`)
	aga(t, `books fx-fetch`)
	assert.NotContains(t, aga(t, `next`), "Issue your clients' invoices", "October is due from its last 7 days")

	t.Setenv("AGA_TODAY", "2026-10-28")
	assert.Contains(t, aga(t, `next`), `. Issue your clients' invoices
   uab (LT123456789012) for 2026-10: due by 2026-11-15

   a) issue them through aga
   $ aga invoice new --client uab
   $ aga invoice issue <number>   # the number invoice new printed
   Arguments:
     --client  id of the client, as invoice client list shows it; the draft starts from its items
     <number>  number of the invoice to send, as invoice new printed it (e.g. FV/2026/10/001)

   b) or import one issued elsewhere, from its PDF
   $ aga books import <invoice.json> --ksef-number <KSeF number> --yes
   $ aga books fx-fetch   # the NBP rate the invoice needs
   Arguments:
     <invoice.json>  invoice JSON in the sale-invoice/v1 format, kept outside the books; - reads stdin
     --ksef-number   number KSeF gave the invoice; leave it out if you get it later (books set-ksef)
     --yes           import without asking; the summary of the invoice is printed first
`)

	t.Setenv("AGA_TODAY", "2026-11-20")
	assert.Contains(t, aga(t, `next`), `. Issue your clients' invoices
   uab (LT123456789012) for 2026-10: late, it was due by 2026-11-15
`)

	// the user types the suggested line: the draft is for October
	assert.Contains(t, aga(t, `invoice new --client uab`), "Service period: 2026-10-01 – 2026-10-31\n")
	next := aga(t, `next`)
	assert.Contains(t, next, "Issue the drafts\n")
	assert.NotContains(t, next, "Issue your clients' invoices")
}
