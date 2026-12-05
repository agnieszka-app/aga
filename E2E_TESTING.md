# E2E Testing Guide

End-to-end tests in `e2e_test.go` run the real `aga` binary the way a user
would and check its output and the files it writes.

## Running

```bash
# everything, e2e included
go test ./...

# e2e only
go test -v -run TestE2E .

# one test
go test -v -run TestE2E_Books$ .
```

No setup is needed. `TestMain` builds the binary into a temporary directory
before the tests run and removes it afterwards.

## Isolation

Every e2e test calls `isolateHome(t)`, which points the home (`HOME`, and for Windows
`USERPROFILE`, `HOMEDRIVE` and `HOMEPATH`) at a fresh `t.TempDir()`, and keeps its books in its own temp directory, named by
`AGA_BOOKS_DIR` (the walkthroughs use `~/books` in their home). `TestMain`
clears an `AGA_BOOKS_DIR` of your own, so no test touches your real books;
aga keeps nothing outside the books but KSeF credentials, which every test
stores as files in its books' `.credentials/` (left out of git by their `.gitignore`):
`TestMain` sets `AGA_INSECURE_STORAGE=true`, so neither a test nor the binary it runs
reads your keychain. The temp home is for git and the shell; aga itself reads none.

## Environment variables

### AGA_BIN

Use a prebuilt binary instead of building one. Relative paths are resolved to
absolute before the tests start.

```bash
go build -o /tmp/aga .
AGA_BIN=/tmp/aga go test -v -run TestE2E .
```

### AGA_KSEF_URL, AGA_NBP_URL

Point the binary at a fake KSeF 2.0 API and a fake NBP API. The tests that issue
invoices or fetch rates set them to servers they start themselves; you never
need to set them by hand.

### AGA_TODAY

Pin the date the binary takes as today (`YYYY-MM-DD`), so output that depends
on it, such as `aga next`, is the same every day. The walkthrough tests set it
step by step; `TestMain` clears it so the other tests run on the real clock. A
malformed value stops aga with `AGA_TODAY: …`.

## Available tests

### TestE2E_KSeFPurchases

`ksef list --format json` and `ksef show` against the fake KSeF with one invoice issued to you,
logging in with the credentials `ksef config --env test` stored for trial books
(`newE2EBooks`): the JSON on stdout alone, the details, and an unknown number refused.
`TestE2E_KSeFCertificateLogin` does the same with a certificate.

### TestE2E_IssueThroughKSeF

Issuing an invoice end to end against the fake KSeF: trial books with their parameters,
`ksef config --env test`, `fa draft`
from the example draft, `fa xml --validate` (when xmllint is installed), a
second `fa xml` refusing to overwrite, `ksef send`, a second send that sends
nothing, `fa view`, `books import` of the XML with its documents, the register
with the KSeF number, `books verify`.

### TestE2E_InvoiceCorrection

Correction invoices end to end against the fake KSeF, with `AGA_TODAY` moving from issue to
correction: an invoice for September issued and September closed, then `invoice correct --cause
mistake` and `invoice issue` of the correction, `aga next` asking for the korekta, `period amend`
of September and `books verify`; a discount agreed later, booked in the correction's month; and an
invoice of the wrong month replaced by a correction to zero and a new invoice in one `invoice
issue`, with the states `invoice list` shows.

### TestE2E_BooksJPKEWP

A 2026 year kept the way books are filled in later (`AGA_TODAY` 2027-01-20): a January start
with the `jpk` taxpayer flags, last December's invoice paid in January (an exchange difference),
an invoice at two rates entered in an earlier register (`--entered-on`), a December invoice,
every month closed, then `books jpk-ewp 2026 --validate` (validation when xmllint is
installed). Checks the summary and the rows: the internal document without a counterparty,
the entry date, the 8.5% row, the KSeF number and the split buyer VAT ID. Around it, `aga next`
asks for the file, `--check` records nothing, the file lands in `books/jpk/2026/`, and after
`books set-entered` on the December invoice `aga next` asks for a correction, which the second
run writes as `JPK_EWP_2026.v2.xml` (`CelZlozenia` 2).

### TestE2E_BooksJPKV7M

Books from September 2026 on the accrual method with the `jpk` block, its email and `jpk_gtu`
added by hand. September: `aga next` names `books jpk-v7m`, `--check` records nothing, the file
kept in the books has the bytes of `--output`, and the close records it as filed. In December,
November is written while October is open and recorded with `--filed`; a late October purchase
changes October's surplus, so November's close asks for its korekta, a declaration-only
`JPK_V7M_2026-11.v2.xml` (`P_39` 2300, no `Ewidencja`) that the close then records. A late
September purchase gives a korekta of both parts, recorded by `period amend`; `books verify`
passes. Needs xmllint.

### TestE2E_BooksVATUE

Books from September 2026 on the accrual method with the `jpk` block, for JPK_V7M and VAT-UE.
September has a Lithuanian and a German buyer: `aga next` names `books jpk-v7m` and `books
vat-ue`, `--check` records nothing, the VAT-UE kept in the books has the bytes of `--output`
(both buyers, `VAT-UE (5)` 2-0E), and the close records both files as filed in one commit. The
Lithuanian invoice is then replaced (misread) and decided in September: `aga next` names the
JPK_V7M korekta and the VAT-UEK, `VAT-UEK_2026-09.v2.xml` carries that buyer's BYŁO and JEST
and not the German one, and `period amend` records both. October has no services, so `books
vat-ue` writes nothing, in English and in Polish. November is written while October is open and
recorded with `--filed`; October and then November close, and `books verify` passes. Needs
xmllint.

### TestE2E_BooksZUSDRA

Books from September 2026 on pełny ZUS with sickness, with the `jpk` block and a `zus` block
added by hand.

- **September:**
  - `aga next` names `books zus-dra` as optional, and the comparison;
  - `--check` records nothing;
  - the file kept in the books has the bytes of `--output`, holding KEDU 5.7, the payer's PESEL
    and title code 0510;
  - an unchanged rerun names the same file;
  - `--html --output` saves the form of that file, saying it is what the books would write;
  - `aga view --compare` and `books zus-dra --html --compare`, against a copy with another short
    name, both find one field that differs, and `books verify` finds the books clean after them;
  - the close records it as filed.
- **A wakacje składkowe ZUS grants after the close:**
  - `aga next` names the DRA korekta and the amend;
  - `books zus-dra` writes the korekta 02 with its two RCA (code 0514), with nothing social to pay;
  - the amend records it as filed.
- **The holiday withdrawn:** the korekta 03 cancels the holiday's RCA, and the amend records it.

A Mały ZUS Plus first month with its cz. II, the April rozliczenie roczne and late revenue in a
closed current-year month are covered by the books tests and the `internal/kedu` golden files. The
forms' pages and the comparison are covered by the `internal/formview` golden pages, built from
those files and from ZUS's own Płatnik samples.

### TestE2E_Holiday* (`e2e_holiday_test.go`)

Books from September 2026 on pełny ZUS with sickness, with a `zus` block added by hand.

- **TestE2E_HolidayLatePath**, an RWS ZUS answers after the month's DRA went out:
  - `books zus-holiday --check` on 2026-09-10 names October as the month to apply for now, its
    window open, August before the first status as an assumption, the estimate, and the
    `--applied` command; `books verify` finds nothing written;
  - `--applied` records the RWS; `aga next` reminds of it with ZUS's three answers as Ways and
    explains `--sickness`, in English and in Polish;
  - from 1 November the reminder asks for October's ordinary DRA by the usual deadline; the DRA is
    written, paid and closed, and the guidance goes;
  - the grant after the close names the korekta and the amend, and the overpayment as a preview;
    the korekta 02 carries the two RCA, and the amend shows the overpayment as filed, as does
    `period show` (in Polish too), never `--json`;
  - November's social contributions and Fundusz Pracy are recorded with `zus-paid --credit`, the
    health contribution in cash on the same day; `period show` names the credit, and November
    closes.
- **TestE2E_HolidayGrantOpenMonth:** a grant in an open month whose DRA was recorded with
  `zus-dra --filed`: the korekta, recorded as filed by the close.
- **TestE2E_HolidayRefused:** a pending RWS cancelled after its month closed with the ordinary
  DRA: no korekta and no amend, the reminder gone, `books verify` clean.

### TestE2E_Next_* (`e2e_next_test.go`)

Walkthroughs of `aga next`: each runs `aga next`, asserts its whole output,
then types the suggested command with the placeholders filled in, as a shell
line in the user's home (`~/books` and quoting work as in a terminal). Example
files are written in the test as the user would save them. Only the output of
`aga next` is asserted; the other commands must just succeed.

- `FromZero`: no books yet → preferential init → "Connect aga to KSeF", typed as
  `ksef config --token …` → 2026 parameters (via "Commit your edits") → health mode →
  January's invoice, payment and DRA → January closed. The other walkthroughs store prod KSeF
  credentials right after `books init`, so their header carries the `KSeF:` line
- `MidYear`: a July start with the register and revenue carried in → July's
  invoice and DRA → July closed
- `StartRelief`: a new business on ulga na start → February's health-only DRA
  before any invoice → February closed
- `NewBusiness`: a new business on preferential ZUS from 16 May → only `current-year` health
  mode → May's DRA with social contributions for 16 of 31 days before any invoice → May ready
  to close
- `Recovery`: a missing KSeF number, a hand edit to commit, a NIP typo to fix, a short ZUS
  transfer paid up with `zus-paid --as-expected` → September closed
- `YearRollover`: December 2026 books in January 2027 → the 2027 parameters
  and health mode → December closed
- `ClientInvoice`: an invoice profile from an inFakt FA(3) XML and the client's September
  invoice booked → no client step on 20 October, "Issue your clients' invoices" for October on
  28 October, late on 20 November → `invoice new --client uab` hands over to "Issue the
  drafts". Only that step is asserted (`Contains`), not the whole output

To change an expected output, run the step and paste what `aga next` prints;
the expected text is never generated.

### TestE2E_Next_PowerShellFromZero (`e2e_next_windows_test.go`, Windows only)

The same kind of walkthrough typed into Windows PowerShell 5.1, the PowerShell every Windows
has: `aga.exe` first on `PATH`, as Scoop puts it there, and `MSYSTEM` cleared, so aga
writes its suggestions in PowerShell syntax (`$env:AGA_BOOKS_DIR`, `;`, `Get-FileHash`). Each line goes to
`powershell.exe -NoProfile -NonInteractive -EncodedCommand`, so Go's argument quoting never
touches it; the script sets `[Console]::OutputEncoding` to UTF-8, as PowerShell otherwise
reads aga's output in the console code page, and turns progress off, as PowerShell without a
console prints it as CLIXML into the output.

No books → `books init` → `ksef config --cert ksef.crt --key ksef.key --key-password-file
key-password.txt`, the password file saved as Notepad saves it (a byte order mark and CRLF) →
health mode → January's invoice, its rate, the payment and the DRA → January closed. The
expected outputs come from a run on Windows: `go test -run TestE2E_Next_PowerShellFromZero .`

### TestE2E_Books*, TestE2E_Languages, TestE2E_HelpText

The monthly books workflow, purchases from abroad and from Polish suppliers, a later books
start, ZUS status changes and items at two ryczałt rates; the language from `--lang`,
`AGA_LANG` and `config.json` of the books (set with `config language`), with files and `--json`
the same in every language; the root help without removed commands.

## CI

`.github/workflows/test.yml` runs the whole suite, e2e included, with xmllint, and `go vet`
for Linux, macOS and Windows. With the repository variable `FULL_CI` set to `true` it runs on
every push to main and on a `v*` tag, through the release workflow, on Linux (`libxml2-utils`),
macOS (which ships xmllint) and Windows (MSYS2's xmllint, as PREREQUISITES.md names it); without
it, by hand on ubuntu-24.04-arm only, and the suite on macOS runs locally, and on Windows in a
Windows VM before a release. On Windows
`TestMain` builds `aga.exe` and sets `MSYSTEM=MINGW64`, so the binary writes its suggestions in
POSIX syntax as in Git Bash, and the POSIX walkthroughs skip (they type their lines into `sh`);
the PowerShell walkthrough runs there instead.

## Troubleshooting

**Build fails in TestMain**: the error output from `go build` is printed before
any test runs. Fix the build error, or set `AGA_BIN` to a working binary.

**A temp directory cleanup fails with "directory not empty"**: git sometimes still
writes in the books' `.git` while the test cleans up; rerun the test.
