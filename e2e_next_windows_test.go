//go:build windows

package main

import (
	"encoding/base64"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/stretchr/testify/assert"
)

// The PowerShell walkthrough types what aga next suggests on Windows into
// Windows PowerShell 5.1, the PowerShell every Windows has, with aga.exe on
// PATH as Scoop puts it there.

// newPowerShellUser is newBooksUser for PowerShell: aga writes PowerShell
// syntax (no MSYSTEM), and aga.exe is on PATH
func newPowerShellUser(t *testing.T) {
	t.Helper()
	for _, tool := range []string{"git", "powershell.exe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not installed", tool)
		}
	}
	home := isolateHome(t)
	t.Setenv("MSYSTEM", "")
	t.Setenv("PATH", filepath.Dir(getAgaBinary())+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("AGA_BOOKS_DIR", filepath.Join(home, "books"))
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("AGA_LANG", "en")
	t.Setenv("AGA_NBP_URL", fakeNBP(t))
}

// powerShell runs line in Windows PowerShell 5.1 in the user's home and
// returns what it printed, with the home shown as ~; a failing line fails the
// test. The line goes encoded, so Go's quoting of arguments never touches it,
// and PowerShell reads aga's output as the UTF-8 it is; without a console,
// PowerShell would print its progress ("Preparing modules for first use") as
// CLIXML into the output.
func powerShell(t *testing.T, line string) string {
	t.Helper()
	home := os.Getenv("USERPROFILE")
	script := "$ProgressPreference = 'SilentlyContinue'\n[Console]::OutputEncoding = New-Object Text.UTF8Encoding $false\n" + line + "\nexit $LASTEXITCODE"
	units := utf16.Encode([]rune(script))
	encoded := make([]byte, 0, 2*len(units))
	for _, u := range units {
		encoded = append(encoded, byte(u), byte(u>>8))
	}
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-EncodedCommand", base64.StdEncoding.EncodeToString(encoded))
	cmd.Dir = home
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("PS> %s\n%v\n%s", line, err, out)
	}
	return strings.ReplaceAll(strings.ReplaceAll(string(out), "\r\n", "\n"), home, "~")
}

func TestE2E_Next_PowerShellFromZero(t *testing.T) {
	newPowerShellUser(t)
	t.Setenv("AGA_TODAY", "2026-01-20")

	assert.Equal(t, `
Next steps:

1. Create your books
   the books directory ~\books (AGA_BOOKS_DIR) does not exist yet: books init creates it with the books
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
`, powerShell(t, `aga next`))
	powerShell(t, `aga books init --nip 5555555555 --start 2026-01 --zus-type preferential --preferential-since 2025-03 --lang en`)

	assert.Equal(t, `Books: ~\books (AGA_BOOKS_DIR)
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
       "source": {"file": "invoice.pdf", "sha256": "<sha256 of the PDF: (Get-FileHash <invoice.pdf>).Hash.ToLower()>"}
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
`, powerShell(t, `aga next`))
	// the certificate and key KSeF gives, and the key's password saved by
	// Notepad: a byte order mark and CRLF
	fixtures := filepath.Join("internal", "ksef", "testdata", "xades")
	for from, to := range map[string]string{"ec.crt": "ksef.crt", "ec-enc.key": "ksef.key"} {
		data, err := os.ReadFile(filepath.Join(fixtures, from))
		if err != nil {
			t.Fatal(err)
		}
		write(t, to, string(data))
	}
	write(t, "key-password.txt", "\xEF\xBB\xBFtest-password\r\n")
	powerShell(t, `aga ksef config --cert ksef.crt --key ksef.key --key-password-file key-password.txt`)

	assert.Equal(t, `Books: ~\books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-01 · preferencyjny ZUS from 2026-01
Open months: 2026-01 · last closed: none · invoices: 0
KSeF: prod · certificate until 2036-10-16 · NIP 5555555555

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
       "source": {"file": "invoice.pdf", "sha256": "<sha256 of the PDF: (Get-FileHash <invoice.pdf>).Hash.ToLower()>"}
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
`, powerShell(t, `aga next`))
	powerShell(t, `aga books health-mode 2026 --mode current-year`)

	// february: january's invoice
	t.Setenv("AGA_TODAY", "2026-02-05")
	assert.Equal(t, `Books: ~\books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-01 · preferencyjny ZUS from 2026-01
Open months: 2026-01 · last closed: none · invoices: 0
KSeF: prod · certificate until 2036-10-16 · NIP 5555555555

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
       "source": {"file": "invoice.pdf", "sha256": "<sha256 of the PDF: (Get-FileHash <invoice.pdf>).Hash.ToLower()>"}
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
`, powerShell(t, `aga next`))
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
  "source": {"file": "invoice.pdf", "sha256": "4f2c3a9d0e1b2c3d4e5f60718293a4b5c6d7e8f90123456789abcdef01234567"}
}
`)
	powerShell(t, `aga books import invoice.json --ksef-number 5555555555-20260205-0A1B2C3D4E5F-01 --yes`)
	powerShell(t, `aga books fx-fetch`)
	assert.Equal(t, `Books: ~\books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-01 · preferencyjny ZUS from 2026-01
Open months: 2026-01 · last closed: none · invoices: 1
KSeF: prod · certificate until 2036-10-16 · NIP 5555555555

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
`, powerShell(t, `aga next`))

	// the payment, ZUS and the close
	t.Setenv("AGA_TODAY", "2026-02-20")
	powerShell(t, `aga books pay FV/2026/01/001 --date 2026-02-16 --amount 5000.00`)
	powerShell(t, `aga books fx-fetch`)
	powerShell(t, `aga books zus-paid --date 2026-02-20 --for 2026-01 --as-expected`)
	assert.Equal(t, `Books: ~\books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-01 · preferencyjny ZUS from 2026-01
Open months: 2026-01 to 2026-02 · last closed: none · invoices: 1
KSeF: prod · certificate until 2036-10-16 · NIP 5555555555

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
`, powerShell(t, `aga next`))
	powerShell(t, `aga books period close 2026-01`)
	assert.Equal(t, `Books: ~\books (AGA_BOOKS_DIR)
taxpayer 5555555555 · books start 2026-01 · preferencyjny ZUS from 2026-01
Open months: 2026-02 · last closed: 2026-01 · invoices: 1
KSeF: prod · certificate until 2036-10-16 · NIP 5555555555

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
`, powerShell(t, `aga next`))
}
