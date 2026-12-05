# Architecture

aga is a Cobra CLI over a git-backed books directory, the invoice records kept
beside it, an FA(3) builder and reader, and a KSeF 2.0 client.

```
┌────────────────────────────────────────────────────┐
│ cmd/  (Cobra commands)                             │
│ books · invoice · fa · ksef · next · config · ver. │
└────────────────────────────────────────────────────┘
          │                    │
          │        ┌──────────────────────────┐
          │        │ internal/invoices        │
          │        │ profile, clients, drafts │
          │        │ numbering, states        │
          │        └──────────────────────────┘
          │           │            │          │
┌──────────────────┐ ┌──────────────────┐ ┌────────────────┐
│ internal/books   │ │ fa3              │ │ ksef           │
│ replay, figures  │ │ FA(3) XML, view, │ │ KSeF 2.0 API   │
│ repo/ (git)      │ │ HTML copy        │ └────────────────┘
│ nbp/  (NBP API)  │ └──────────────────┘
└──────────────────┘
```

There is no global configuration. Every command finds the books by
`--books-dir`, else `AGA_BOOKS_DIR`, else the current directory
(`resolveBooksDir` in `cmd/books.go`); the language comes from `--lang`,
`AGA_LANG` or `config.json` of those books (`resolveLanguage` in
`cmd/root.go`, which runs before cobra parses the flags). Only the books' KSeF
token, certificate and key live outside them (`internal/credentials`), in
keychain entries named with the credentials id of their `config.json`.

Every KSeF command logs in with the configuration of the books it finds:
`booksKSeF` (`cmd/ksef_books.go`) reads the `ksef` block of `config.json`
(`books.KSeFConfig`: environment and credentials id), the secrets stored under
the id (`ksef.LoadCredentials(id)`) and the books' NIP from their settings.
`ksef config` writes the block (`commitConfig` in `cmd/config.go`, a commit only
when it changes) and the secrets (`ksef.SaveCredentials(id, …)`). Books on test
or demo are trial books (`trialBooks`): books on prod refuse invoices from those
environments.

`aga next` (`cmd/next.go`) builds its steps from three sources, in this order: the stored
KSeF credentials (`ksefStatus` in `cmd/next_ksef.go`: the header line, and a step to connect
or renew the certificate), the invoice records (`invoiceSteps` and `clientSteps` in
`cmd/invoice_guards.go`, the latter from `invoices.DueMonth`), and the books
(`Ledger.NextSteps` in `internal/books/next.go`). The books learn one fact from outside,
`books.NextOptions{Issuing}` (the books have an invoice profile), and offer both ways in their
own steps: issue through aga or import, fetch from KSeF or import a purchase. A step's ways
(`books.Way`) are printed under a), b), each with its own example file, commands and arguments. The arguments of
every suggested `books`, `invoice` and `ksef` command are explained by `explainArgs`
(`cmd/next_args.go`); `TestExplainArgs` fails on one without an explanation.

## Packages

| Package | Role |
|---|---|
| `cmd` | Commands, flag parsing, output. `revert.go` and `revert_undo.go` are `aga revert` (the history walk, the list, the undo that keeps sends and the credentials), `revert_kinds.go` the table of aga's commit subjects it sorts by. `ksef_take_over.go` tells what KSeF holds under a draft's number whose send the books have no record of (nothing, an invoice issued elsewhere, the draft's own invoice, one that differs) and writes a takeover (KSeF's XML and a rebuilt send record), for `invoice issue`, `invoice fetch` and `invoice book`. `invoice_compare.go` makes, in memory and never written, the invoice aga would issue for a sale issued elsewhere (its issue date, service month and line prices; the rest from the profile and client, numbered without the sales issued after it, `laterSales`) and compares its FA(3) with the XML KSeF gave. The line prompter for confirmations lives in `prompt.go`, list output format handling in `output_format.go`, the `ioStreams` commands write to in `streams.go`, translated help in `help_i18n.go`. `shell.go` writes what aga suggests typing in the user's shell (`userShell`: PowerShell on Windows, POSIX elsewhere and in Git Bash): absolute paths quoted for the shell (never under the home), variables, `&&` or `;`, and the help examples, written in POSIX and rewritten by `localizeHelp`; `onedrive.go` warns about books inside OneDrive. aga uses no home directory: `--books-dir` and `AGA_BOOKS_DIR` are used as given, and a leading `~` (which PowerShell passes unexpanded) is refused by `resolveBooksDir`. `outside.go` keeps what you give aga and what it writes for you outside the books: an untracked input file there is refused (`inputOutsideBooks`), so is every `--output` (`outputOutsideBooks`, on `Repo.Inside`), and an untracked file outside aga's places gets a hint in the uncommitted-changes error and a step in `aga next` (`strayPaths`). |
| `internal/types` | Calendar dates (`Today`, `AGA_TODAY`) and the KSeF types (`KSeFInvoice`, `KSeFCredentials`). Imports nothing else from aga. |
| `internal/cli` | Output helpers (table, JSON, CSV, aligned fields; `Fprint*` take an `io.Writer`, `Print*` write to stdout) and colour: `Colored(w)` decides per writer (a terminal that shows colour, not with `NO_COLOR` or `TERM=dumb`), a `Painter` (`PainterFor(w)`) paints text by what it is (`Title`, `Flag`, `Placeholder`, `Label`, `Dim`, …), the check mark of a done line (`Marked`), the label of a hand-aligned summary line (`Labeled`), a heading line with its newlines outside the colour (`Heading`) and JSON in jq's default colours; `Fields` paints its labels (`FprintWith` for a given painter), and `SetupConsole`, called first in `Execute`, turns VT processing on for a classic Windows console and restores what it changed (stdout's mode from before fatih/color's init, which tablewriter brings in, is not known). The command painter for `aga next` lives in `cmd` (`next_paint.go`), on the span scanner `explainArgs` uses, beside `paintProse`, which paints the aga commands inside sentences (hints, problems) on the scanner's prose mode; `fprintLabeled` and `fprintProse` (`summary_paint.go`) write the summary and hint lines with them, `fprintTable` and `paintColumns` paint tables after their layout so no colour code counts as width, and `summaryStyle` fills `books.SummaryStyle` for `WriteSummaryStyled` (`internal/books` stays free of `internal/cli`); help goes through aga's own help function (`help_i18n.go`), as cobra's template renders the usage into a buffer. |
| `internal/i18n` | The pl catalog, `T`/`Sprintf`/`Errorf` and translatable errors, language selection (`Resolve`). |
| `internal/nip` | Polish NIP validation (checksum, `PL` prefix and separators accepted), used by the books and FA(3). |
| `internal/credentials` | Secret storage: OS keychain by default, a value over 2560 bytes split over numbered entries behind a `aga-chunks:<n>` entry; `*.cred` files in the books' `.credentials/` when `AGA_INSECURE_STORAGE=true`, which the books' `.gitignore` leaves out of git; `internal/ksef` names the KSeF entries with the books' credentials id. |
| `internal/textfile` | The encoding of text files a user gives aga: a UTF-8 byte order mark is dropped, UTF-16 (Windows PowerShell 5.1's `>`) refused with what to do. |
| `internal/testenv` | Test helpers shared by packages: `SetHome` points `HOME`, `USERPROFILE` and `HOMEDRIVE`/`HOMEPATH` at a directory. |
| `internal/fa3` | FA(3) invoices for EUR reverse-charge services (mapping in `doc.go`): the `invoice-draft/v1` draft, `Build` (XML), `Validate` (`xmllint --nonet` against the embedded schema set), the strict `Parse` (for sending and booking) and the lenient `ToDraft` (for cloning), correction invoices (`KOR`: the draft's `correction` block, before/after rows, the strict `ParseCorrection` and `MatchesCorrection`), `Draft.Differences` (the fields in which an XML says otherwise than its draft, compared as `Build` writes them, never its creation time or `SystemInfo`), the KOD I verification link and QR code, the `invoice-view/v1` client copy with the amount in words (`InWords`, Polish and English), its HTML in the layout of an inFakt invoice (`RenderHTML`, an embedded `html/template`), `ReadPurchase`, which reads an invoice issued to you into `domestic-purchase/v1` and refuses, naming why, what the books do not take, and `CompareXML` (`compare.go`), which sets two invoices side by side element by element: `Leaves` reads each element that holds a value by its path, the schema's repeating elements always numbered, and `paths.go` gives every element aga writes a label and the kind its value is weighed as (`formview.Weigh`). |
| `internal/xsd` | Validation of XML against a schema set with `xmllint`. |
| `schemas/fa3` | The official FA(3) XSD and its CRD imports with local `schemaLocation`s, embedded as `fa3schema.FS`; `README.md` records the sources and hashes. |
| `internal/ksef` | KSeF 2.0 client: environments (`AGA_KSEF_URL` overrides the API), MF public keys and the RSA-OAEP / AES-256-CBC encryption, the `Authenticator` interface with KSeF token and KSeF certificate authentication (the certificate and its key, encrypted PKCS#8 included, read with the standard library; the login request written in its exclusive canonical form and signed with an enveloped XAdES-BES signature, RSA or ECDSA), refresh on 401, `Send` (online session, journal `ksef-submission/v1` saved before every state change, resume, `Resend`, 440 resolved to the original when it is the same XML, else a typed `DuplicateError` the caller tells apart, and `TakeOverDuplicate` when it is the same invoice), `TakenOver` and `Finished` for a record rebuilt from KSeF (`taken_over_at`), `FindIssued` (an invoice of the seller by number, kind and issue date), `QueryMetadata`, `GetInvoices` and `FindPurchase` for `ksef list` and `ksef show`, `Invoices` (either side, by the date KSeF accepted an invoice) and `DownloadInvoice` (checked against the hash in the metadata) for `invoice fetch`, `TooManyRequests` for a 429; a mock client for `ksef list --mock`. Imports neither `fa3` nor `books`. |
| `internal/ksef/fake` | An in-memory KSeF 2.0 server for tests (unit and e2e): its own key pair, logins with a token or a XAdES-signed request (signature value checked, not canonicalization), scripted delays and failures, duplicates, metadata queries, invoices issued to you. |
| `internal/books` | Books for ryczałt with EUR invoices (`aga books`, see `docs/BOOKS.md`): input documents and validation, `LoadInputs` (from any `fs.FS`), the pure `Replay` (no network, clock or git), revenue by accrual or kasowy PIT (each sale's PIT portions), PPE, expected ZUS with the yearly ZUS figures aga ships (`ShippedWages`, the dated statutory figures, `NewParams`), JPK_V7M/VAT-UE figures with the JPK_V7M and VAT-UE models and their `jpk-v7m/v1` and `vat-ue/v1` records on a shared filing core (`filing.go`: the record header, generated or filed, versions), the VAT-UEK entries and the baseline of a month filed by hand, every problem kind in `kinds.go` (with whether it touches JPK_V7M), the `period/v1` export, corrections (correction invoices of sales, `sale-correction/v1`, placed by their cause and deciding their own korekta; `books correct` decisions for other changes), close/amend, verify, and `config.json` (`Config`, not an input). Uses `internal/nip` for NIP validation. |
| `internal/books/repo` | The books directory: layout, atomic writes, and the git repository. `git.go` calls the `git` binary with signing and hooks off; a commit or a tag looks the identity up once per command (not at all when all four `GIT_{AUTHOR,COMMITTER}_{NAME,EMAIL}` are set, which beat git's config) and falls back to `Agnieszka <aga@localhost>`; `-c` values go before the subcommand, so an error names it; `GitCalls` counts the git processes. `refs.go` reads `HEAD`, branches and tags from `.git` (loose files, then `packed-refs`) in plain books and leaves everything else to git: a worktree, a `commondir`, reftable, an `[extensions]` section, a `GIT_DIR`-like variable, and any file git could read otherwise. `history.go` reads the first-parent history (decoration and signature flags pinned, so tags read the same whatever git's config says), the changes of a run of it in one `git log` (`HistoryChanges`), files at a commit, restores paths from a commit, rolls a failed change back to HEAD, and names a git operation left in progress, for `aga revert`. |
| `internal/books/nbp` | NBP table A client for `books fx-fetch`; `AGA_NBP_URL` overrides the API for tests. |
| `internal/jpkewp` | The revenue register of a year as JPK_EWP(4) XML for `books jpk-ewp`. |
| `internal/jpkv7m` | A month's JPK_V7M(3) XML for `books jpk-v7m`, from `books.JPKV7MModel` (the declaration and the ledger, and their digests, which live in `internal/books` so that close, amend and `aga next` can compare them): the VAT-7(23) declaration, the ledger, or only the part a korekta corrects. |
| `internal/vatue` | A month's VAT-UE(5) XML for `books vat-ue`, from `books.VATUEModel`, and its correction VAT-UEK(5) from `books.VATUEEntry`: part E only, with no timestamp, so the same figures give the same bytes. |
| `internal/vat9m` | A month's VAT-9M(11) XML for `books vat-9m`, from `books.VAT9MMonth` (P_10 to P_18, the first declaration or a korekta): no contact fields and no date, so the same figures give the same bytes. |
| `internal/kedu` | A month's KEDU 5.7 file for `books zus-dra`, from `books.ZUSDRAModel` and `books.ZUSDRAContent`: the ZUS DRA, a granted holiday's two ZUS RCA, a korekta's zeroed RCA for a withdrawn holiday, and the ZUS DRA cz. II. It knows EWD 2.27's field numbers and equations, nothing about the books. |
| `internal/formview` | A declaration file shown as its printed form, for `aga view` and `books zus-dra --html`: reads any KEDU file into documents of fields keyed by their XML path (an RCA's III blocks as reports, however the file packs them), draws each document on its form's layout (Go data per form and KEDU namespace: pages, blocks, boxes, tables; the KEDU 5.7 ZUS DRA, ZUS RCA and ZUS DRA cz. II of Dz.U. 2026 poz. 518) as self-contained HTML, and compares two files field by field. A field no box shows still shows, and a namespace without layouts shows as raw fields. It knows nothing about the books. |
| `internal/zusid` | PESEL (with its date of birth), REGON and dowód osobisty check digits, for the `zus` block of the settings. |
| `schemas/kedu57` | ZUS's KEDU 5.7 XSD (EWD 2.27) with the W3C XML Signature schema it imports made local, embedded as `kedu57schema.FS`, and ZUS's own sample files; `README.md` records the sources and hashes. |
| `schemas/vat_ue5` | The official VAT-UE(5) 2-0E and VAT-UEK(5) 2-1E XSDs and their CRD imports with local `schemaLocation`s, embedded as `vatue5schema.FS`; `README.md` records the sources and hashes. |
| `schemas/vat_9m11` | The official VAT-9M(11) 1-0E XSD and its CRD imports with local `schemaLocation`s, embedded as `vat9m11schema.FS`; `README.md` records the sources and hashes (ORD-ZU(3) taken from two mirrors, epuap.gov.pl being unreachable). |
| `internal/invoices` | The invoices of the books beside their inputs, under `invoices/` (the replay never reads it): the seller profile (`invoice-profile/v1`), clients with an items template (`client/v1`), the records of invoices aga issues (`invoice-sale/v1`) and of invoices found in KSeF (`invoice-purchase/v1`, `ksef-sale/v1`), numbering patterns (`Pattern`: tokens of the issue date and of the service month, an optional counter scoped per month or year, read back to find the next counter; a client's own pattern overrides the profile's), `NewSale` / `ReplaceSale`, which build a draft from the profile and a client, `NewCorrection`, which builds a correction draft (and the new invoice of a correction to zero) from an issued invoice as its latest correction left it, `Recreate`, which makes the draft record of an invoice aga wrote again from its XML in KSeF when the books lost it (a correction from the state of its invoice before it), and `DueMonth`, the invoice a client is due for (for `aga next`). A profile and a client are checked as the draft they make. |

## Releases

Where the repository variable `FULL_CI` is `true`, every push to main runs `go vet`, the tests and
govulncheck on Linux, macOS and Windows (`.github/workflows/test.yml`, also by hand), and a `v*`
tag, put on a commit whose run passed, runs `.github/workflows/release.yml`, which does not test
again: GoReleaser (`.goreleaser.yaml`) builds the archives for the three systems, amd64 and arm64,
with the Makefile's version stamps and the bash, zsh, fish and PowerShell completion scripts
(`aga completion`, run by a hook before the builds), publishes them on the GitHub release (a
`-rc` tag as a pre-release), and, for a stable tag only, commits the Scoop manifest to
`bucket/aga.json` and the Homebrew cask to `Casks/aga.rb` on main, which makes the repository a
Scoop bucket and a Homebrew tap. The cask serves macOS and Linux and clears the macOS quarantine
flag after installing, as the binaries are not signed. The module path is
`github.com/agnieszka-app/aga`, so `go install` builds aga too; such a build has no stamps, and
`aga version` takes the version and commit from Go's build info.

## Conventions

- Dates are calendar dates (`YYYY-MM-DD`) held as midnight UTC.
- Money is `decimal.Decimal`, rounded to 2 places, and emitted as JSON numbers.
- Every message is a catalog key with a pl entry; `TestCatalogs` fails on a missing or
  unused key and on untranslated output in the converted packages.

## Adding a command

1. Put the flags in an options struct with a `bindFlags(cmd *cobra.Command)` method;
   that method is the only place flags and their defaults are defined. Build the
   command in a `newXxxCmd()` constructor and register it in the parent
   command's `init()`.
2. Keep `RunE` thin: `o.parse()` for any validation that needs nothing else, then
   `o.run(ctx, ..., stdStreams())` with `cmd.Context()`. Commands taking `--format` call
   `parseOutputFormat` first.
3. `run` writes to `s.out` / `s.errOut`, never `os.Stdout`; progress of a command whose
   output is data (`--json`, `--format csv`) goes to `s.errOut`.
4. For list output, print `[]` for empty JSON (`nonNil`).
5. `books` and `invoice` commands resolve the books directory with `runOnBooks`
   (`openBooks`), then a mutating command goes through `recordBooksChange` (clean tree → write
   input → replay → write `derived/` → one commit). Its `allowDirty` accepts paths the change
   commits along (the documents a KSeF send left, `repo.RequireCleanExcept`), its `prefix` names
   the commit (`books: ` by default, `invoice: ` for the invoice commands). A send that stops
   before its commit leaves a journal; `reportError` and `aga next` name `invoice issue` for it.
   Every path in the books comes from a path helper: `books.SalePath`, `DocumentPath`,
   `PurchaseDocumentPath`, `invoices.SalePath` and the like.
6. Unit-test `parse` and `run`: build options with `parseOpts` (real flag defaults), run against
   test books (`newTestBooks`, which also sets `AGA_BOOKS_DIR`) or the fake KSeF
   (`withFakeKSeF`), and assert on separate `out` / `errOut` buffers. Add an e2e case in
   `e2e_test.go` for new user-facing behavior.

## JSON contracts

`schemas/` holds JSON Schemas for the contracts: `sale-invoice.v1.json` (what an external
invoice parser produces), `period.v1.json` (the monthly export external transformers consume),
`register.v1.json`, `invoice-draft.v1.json` (the input of `fa xml`), `ksef-submission.v1.json` (the
record of a KSeF send), `invoice-view.v1.json` (the client copy renderers consume),
`sale-correction.v1.json` (a correction invoice in the books), and the invoice
records: `invoice-profile.v1.json`, `client.v1.json`, `invoice-sale.v1.json`,
`invoice-purchase.v1.json` and `ksef-sale.v1.json`.
Tests check that the schemas' required fields match the Go types.

Dependencies between the KSeF packages run one way: `internal/fa3` imports `internal/books` and
`internal/ksef`; `internal/ksef` and `internal/books` import neither; `internal/invoices` imports
all three, and only `cmd` imports it. Whatever combines a sale, its XML and its KSeF record
(`books import` of FA(3), the documents check of `books verify`) lives in `cmd` or
`internal/invoices`; the booking of an FA(3) sale (`bookSale`) is the FA(3) path of `books import`,
called with the record's choices. Issued invoices' XML, UPO and record, and fetched purchases' XML,
sit in the books under `documents/`, which `.gitattributes` marks `-text` so git keeps their bytes.
