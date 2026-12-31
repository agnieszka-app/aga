# Agnieszka - Polish Accounting CLI Tool

Agnieszka is a command-line tool, `aga`, for Polish freelancers on ryczałt who invoice services to
businesses abroad, in the EU and outside it, in any currency NBP publishes in table A, and in
Poland, with Polish VAT, in PLN or another currency, or exempt from VAT under art. 113: git-backed books, FA(3) invoices sent through KSeF 2.0, and the
invoices issued to you in KSeF.

Website: [agnieszka.app](https://agnieszka.app/en/), in Polish at
[agnieszka.app](https://agnieszka.app/).

> **Use at your own risk.** aga is not tax or legal advice and comes with no
> warranty, as far as the law allows. Invoices sent to the production KSeF are
> issued with legal effect.
> Check every figure before you file or pay; you are responsible for what you
> file. See the [Disclaimer](#-disclaimer). aga is licensed for keeping your
> own business's records only; see the [License](#-license).

## ✨ Features

- **Books for ryczałt** - git-backed books for service invoices to clients abroad, in the EU (np II, in JPK_V7M and VAT-UE) and outside it (np I, in JPK_V7M only), in EUR, USD, GBP or any currency on NBP's table A, and to Polish clients in PLN or in another currency (their VAT at 23, 8 or 5%, in PLN, on accrual or the cash method, or exempt under art. 113, with the limit counted by day and VAT-UE filed without JPK_V7M): revenue register, monthly PPE, expected ZUS DRA (full, preferential, ulga na start, Mały ZUS Plus, wakacje składkowe), JPK_V7M (including services bought from abroad, Polish purchase invoices and the VAT surplus carried between months) with the JPK_V7M(3) file to upload and its korekty, or, filed quarterly, the JPK_V7K(3) ledger every month and the quarter's VAT-7K, the VAT-UE(5) file and its VAT-UEK, the VAT-9M(11) of a month exempt from VAT with services bought from abroad and its korekty, the ZUS DRA as a KEDU 5.7 file to import in ePłatnik and its korekty, and JPK_EWP ([docs/BOOKS.md](docs/BOOKS.md))
- **Invoices by number** - `aga invoice`: your seller profile and clients (a Polish client by its NIP, from the MF white list), numbered drafts from a client's template, the send to KSeF 2.0 with its KSeF number and UPO booked in one step (an invoice KSeF has whose record of sending the books lost, after a `git revert` say, is taken over from KSeF, never sent again), and an inFakt-like client copy to print to PDF ([docs/BOOKS.md](docs/BOOKS.md#invoices))
- **Invoices issued to you** - `invoice fetch` brings the purchases KSeF 2.0 has for your NIP into the books with their XML, and the sales issued elsewhere (inFakt, say), to businesses abroad and in Poland, which `invoice book` books from that XML; `ksef list` and `ksef show` ask KSeF directly
- **Next to another program first** - books kept beside inFakt, another program or an accountant: `ksef config --read-only` drafts and sends nothing (a token that may only read invoices is enough), `invoice compare` puts each invoice issued there next to the FA(3) aga would issue for the same sale, writing nothing, and `--compare` the other program's JPK_V7M or JPK_V7K, VAT-UE, JPK_EWP and ZUS DRA next to aga's, so you switch when the invoices and the figures match ([docs/BOOKS.md](docs/BOOKS.md#books-next-to-another-program-read-only-ksef-access))
- **English or Polish** - output, errors and help in your language; Polish tax and ZUS terms stay in Polish ([Language](#language))

### Not yet available
- Filing declarations; `aga books` produces the figures, and you file them
- KSeF invoices other than services to businesses (goods, consumers), a Polish invoice in
  another currency paid in PLN as a whole, invoices to buyers in Greece, Polish invoices issued outside KSeF after your first KSeF invoice,
  corrections of invoices aga did not issue, and offline modes

## 📦 Installation

### macOS and Linux: Homebrew

```bash
brew tap agnieszka-app/aga https://github.com/agnieszka-app/aga
brew install --cask agnieszka-app/aga/aga
brew upgrade --cask agnieszka-app/aga/aga  # later releases
```

The cask lives in this repository (`Casks/aga.rb`), so there is no separate tap repository,
and the full name `agnieszka-app/aga/aga` trusts this one cask rather than everything the tap
holds. It installs the bash, zsh and fish completions. The binaries are not signed, and macOS
refuses to run an unsigned binary that came from a download, so on macOS the cask clears the
download's quarantine flag after installing. Homebrew offers stable versions only. The cask is
written for a current Homebrew: if brew says the cask is invalid, run `brew update` and install
again.

### Windows

aga runs natively on Windows 10 and 11, in Windows PowerShell 5.1 or PowerShell 7. There
`aga next` and the help write their commands for PowerShell (`$env:AGA_BOOKS_DIR`, `;`,
`Get-FileHash`), and for a POSIX shell when you run aga in Git Bash. aga uses no home
directory: it expands no `~` (PowerShell passes `~\books` as typed, and aga refuses it),
so give the books directory's full path or one relative to where you are.

```powershell
winget install Git.Git                     # the books are a git repository
winget install Microsoft.PowerShell        # PowerShell 7, recommended (see below)
# Scoop (https://scoop.sh) installs aga and keeps it up to date
scoop bucket add aga https://github.com/agnieszka-app/aga
scoop install aga
scoop update aga                           # later releases

mkdir $HOME\books; cd $HOME\books
aga next
```

Scoop, like Homebrew, offers stable versions only; a release candidate is on GitHub Releases.

Without Scoop, unzip `aga_<version>_windows_amd64.zip` (`_arm64` on an ARM PC) into
`%LOCALAPPDATA%\Programs\aga` and add that folder to your PATH. The binaries are not signed,
so a download in the browser may get a SmartScreen or Defender warning ("Windows protected your
PC": More info → Run anyway).

- **Keep the books outside OneDrive**, in `$HOME\books` for example. Windows 11 moves Documents
  into OneDrive, which syncs `.git` and can lock its files or make conflicting copies; `aga next`
  and `books init` warn when the books are there.
- **`AGA_BOOKS_DIR` for every new window:**
  `[Environment]::SetEnvironmentVariable('AGA_BOOKS_DIR', "$HOME\books", 'User')`
- **KSeF credentials** go to Windows Credential Manager, as `aga:…` entries
  ([docs/CREDENTIALS.md](docs/CREDENTIALS.md)).
- **Text in Windows PowerShell 5.1:** `>` writes UTF-16, and a pipe between two programs turns
  Polish letters into `?`. aga refuses a UTF-16 JSON file and says what to do; use PowerShell
  7.4+ for pipes and redirects, or `| Out-File -Encoding utf8`, or put
  `$OutputEncoding = [Console]::OutputEncoding = New-Object Text.UTF8Encoding $false` in your
  `$PROFILE`.

### Go

```bash
go install github.com/agnieszka-app/aga@latest
```

`aga` goes into `$GOBIN`, or `$(go env GOPATH)/bin` when `GOBIN` is unset. It needs Go 1.27 or
later, or Go 1.21 or later, which fetches a newer Go itself. Before the first stable release
`@latest` is a release candidate. `aga version` shows the module version and the commit; the
build date stays `unknown`, as Go records none.

### Download a release

Every release tag on [GitHub Releases](https://github.com/agnieszka-app/aga/releases) has
archives for macOS, Linux and Windows, amd64 and arm64
(`aga_<version>_<os>_<arch>.tar.gz`, `.zip` for Windows), with `checksums.txt`. Each holds
`aga` (`aga.exe` on Windows), the completion scripts in `completions/`, the two invoice parsers
in `scripts/` ([docs/BOOKS.md](docs/BOOKS.md#contracts)), LICENSE and the README.
Put `aga` on your PATH.

On macOS the binaries are not signed, and an archive downloaded in a browser is quarantined:
macOS refuses the first run of `aga`. Open System Settings → Privacy & Security, choose Open
Anyway next to the message about `aga`, then run `aga` again and confirm
([Apple's instructions](https://support.apple.com/en-us/102445)). Or clear the flag in the
terminal: `xattr -d com.apple.quarantine ./aga`. A download with `curl` or
`gh release download` is not quarantined.

### Build from Source

```bash
git clone https://github.com/agnieszka-app/aga.git
cd aga
make install    # into $GOBIN, or $GOPATH/bin (~/go/bin) when GOBIN is unset
```

`make build` builds `./aga` in the repository instead. Both stamp
`aga version` with the git commit and build date. On Windows, without make:
`go build -o aga.exe .`

### Shell completions

Homebrew installs the bash, zsh and fish completions. The release archives carry all four
scripts in `completions/` (`aga.bash`, `aga.zsh`, `aga.fish`, `aga.ps1`), and
`aga completion <shell>` writes them for any build; `aga completion <shell> --help` says how to
load them. In PowerShell, add this line to your `$PROFILE`:

```powershell
aga completion powershell | Out-String | Invoke-Expression
```

### Requirements
- Go 1.27+ to build
- git, for the books (Git for Windows on Windows)
- `xmllint` (libxml2) to check FA(3), JPK_V7M, JPK_V7K, VAT-UE, KEDU and JPK_EWP XML against the schemas (optional;
  [PREREQUISITES.md](PREREQUISITES.md) says where to get it)

## 🚀 Quick Start

```bash
mkdir ~/books && cd ~/books
aga next                                        # what to do, with the commands to type
aga books init --nip 5555555555 --zus-type full --start 2026-01
aga next                                        # and again after every step
```

`aga next` reads the books, their invoices and the stored KSeF credentials and lists what to
do, most urgent first, each step with the commands to type: create the books, connect aga to
KSeF, issue each client's invoice when it is due (from the last 7 days of the month; late after
the 15th of the next), book what KSeF has for you, pay ZUS, file and close the month. Where there
are two ways, it shows both: issue through aga, or book an invoice issued elsewhere from KSeF or
its PDF; fetch Polish purchases from KSeF or import a service bought from abroad. It writes
nothing in the books and does not ask KSeF.

On a terminal aga writes in colour: in `aga next` the commands to type stand out in green, with
the `<placeholders>` to replace in yellow and the step titles in blue; the summaries a command prints have blue labels, a green ✓
for what was done and the aga commands in hints and problems standing out as in `aga next`;
`books period show`, the tables and `--help` have their headings in blue; JSON
output (`--json`, `--format json`) is coloured as `jq` colours it. Output piped to another program or redirected to a file has no colour, so
`aga invoice list --format json | jq` and `aga next > steps.txt` get plain text; `NO_COLOR=1`
(or `TERM=dumb`) turns colour off on a terminal too.

## 📖 Command Reference

### Books (ryczałt)

Books live in their own directory, a git repository aga manages; the files you give aga (an `invoice.json`, a purchase JSON, a KSeF key) and the files it writes for you (`--output`) stay outside it, and aga refuses them inside. Invoices come from your own PDF parser as `sale-invoice/v1` JSON. The full workflow, correction handling and the tax rules aga assumes are in [docs/BOOKS.md](docs/BOOKS.md).

```bash
aga books init --nip 5555555555 --zus-type full --start 2026-01
aga next                                        # what to do next, with example inputs
aga revert                                      # aga's changes that can be undone, newest first
aga revert 11fb324                              # undo it and every change after it; KSeF sends stay
aga books import invoice.json --ksef-number <ksef-number>
aga books import invoice.json --item-rate 2=8.5 # an item at another ryczałt rate
aga books set-rate FV/2026/09/001 --rate 8.5 --reason "rental"   # change an invoice's rate later
aga books fx-fetch                              # NBP rates
aga books pay FV/2026/09/001 --date 2026-10-14 --amount 5000
aga books unpay FV/2026/09/001 --date 2026-10-14 --reason "wrong date"   # take a payment recorded wrong out, then pay again
aga books buyer-status FV/2026/10/007           # a Polish buyer's VAT status for its service end (the cash method's 180 days)
aga books import-purchase acme.json             # a service bought from abroad (import usług)
aga books import-purchase paragon.json          # a Polish invoice not in KSeF, such as a paragon z NIP (VAT deducted)
aga books vat-refund 2026-11 --amount 3000      # ask for part of the VAT surplus to be refunded
aga books params 2027 --minimum-wage 4950 --forecast-average-wage 10000 --q4-average-wage 9700   # a year's ZUS figures aga does not ship yet
aga books zus-paid --date 2026-10-18 --for 2026-10 --social 1788.29 --health 498.35
aga books unpay --zus --date 2026-10-18 --reason "mistyped"   # a ZUS payment recorded wrong; --for when the day has several
aga books zus-check                             # which ZUS statuses can be recorded, and from when
aga books pit-method 2026 --method cash         # kasowy PIT from 2026: revenue when paid
aga books zus-status --from 2027-01 --type small-plus   # ulga na start, preferential, Mały ZUS Plus, full
aga books vat-status --from 2027-01-01 --exempt --no-excluded-services   # exempt from VAT (art. 113); --active --cause limit once the limit is passed
aga books vat-limit                             # what the art. 113 limit counts this year and what is left
aga books zus-holiday 2026-12 --sickness exempt # wakacje składkowe ZUS granted: one month a year without social contributions
aga books period show 2026-09                   # figures to file
aga books period show 2026-09 --json            # period/v1 export
aga books register 2026 --json                  # ewidencja przychodów, register/v1 export
aga books jpk-v7m 2026-09 --validate            # the month's JPK_V7M to upload in Klient JPK WEB, kept in the books
aga books jpk-v7k 2026-10 --validate            # filed quarterly: the month's JPK_V7K, with the quarter's VAT-7K in its third month
aga books vat-ue 2026-09 --validate             # the month's VAT-UE to upload and sign in e-Deklaracje, kept in the books
aga books vat-9m 2026-10 --validate             # exempt all month with services bought from abroad: the VAT-9M to upload and sign in e-Deklaracje
aga books zus-dra 2026-09 --validate            # the month's ZUS DRA to import and sign in ePłatnik, kept in the books
aga books zus-dra 2026-09 --html --compare their.xml -o ~/dra.html   # the DRA as its form, compared with another program's
aga books jpk-v7m 2026-09 --compare their.xml   # another program's JPK_V7M next to aga's, records nothing (vat-ue and jpk-ewp too)
aga view their.xml -o ~/their.html              # any ZUS DRA, RCA or DRA cz. II file as its form, no books needed
aga books period close 2026-09                  # after filing; records the JPK_V7M, the VAT-UE, the VAT-9M and the DRA as filed
aga books jpk-ewp 2026 --validate               # the year's register as JPK_EWP XML, kept in the books, by 30 April
```

**Which books:** aga finds the books like git finds a repository. Every
command uses `--books-dir`, else `AGA_BOOKS_DIR`, else the current directory
(only that directory, not its parents). `books init` creates the books in the
same place, which must be new or empty.

```bash
cd ~/books && aga next                          # work inside the books
export AGA_BOOKS_DIR=~/books                    # or from anywhere in this shell
aga next --books-dir ~/books-trial              # or other books for one command
```

### Invoices

`aga invoice` keeps the invoices of the books by number: the ones aga issues
through KSeF and the ones KSeF has for you. The full workflow is in
[docs/BOOKS.md](docs/BOOKS.md#invoices).

```bash
aga invoice setup --from fv-2026-09.xml --client-id northwind   # profile and first client, from an earlier invoice (inFakt's too)
aga invoice profile set --phone 123456789 --issuer "Jan Kowalski"
aga invoice client add --from fv-acme.xml --id acme       # another client
aga invoice numbering                                     # the next invoice number, and the placeholders of a numbering
aga invoice client set acme --numbering "123/{mm:service}{yyyy:service}/{d}"   # its own numbering
aga invoice profile set --currency PLN --bank-account "PL27 1140 2004 0000 3002 0135 5387"   # the account for PLN invoices
aga invoice client add --nip 5260250274 --id kowalscy --item-name "Usługi programistyczne" --item-price 12000 --item-vat-rate 23   # a Polish client, from the MF white list
aga invoice profile set --currency USD --bank-account "PL27 1140 2004 0000 3002 0135 5387"   # the account for USD invoices
aga invoice client add --name "Example Inc." --country US --tax-id 12-3456789 --currency USD --address-line1 "1 Market Street" --item-name "Software development services" --item-price 9000   # a client outside the EU (np I), in USD
aga invoice new --client northwind --price 5000                 # a draft: next number, today, the month after the last invoice
aga invoice new --replace FV/2026/10/001 --price 7480     # make the draft again with a change
aga invoice print FV/2026/10/001 -o ~/preview.html        # PROJEKT / DRAFT copy
aga invoice issue FV/2026/10/001                          # checks, KSeF, UPO and the books, in one commit
aga invoice print FV/2026/10/001 -o ~/fv.html             # the client copy, print it to PDF in a browser
aga invoice correct FV/2026/10/001 --cause mistake --qty 150 --reason "150 h, not 160"   # a correction invoice (KOR)
aga invoice correct FV/2026/10/001 --period 2026-11 --reason "wrong month"   # zero + a new invoice
aga invoice correct FV/2026/11/002 --vat-rate 8 --cause mistake --reason "błędna stawka"   # a Polish invoice's wrong rate
aga invoice issue KOR/2026/11/001                         # the correction, as an invoice
aga invoice fetch                                         # purchases and sales issued elsewhere, from KSeF
aga invoice book                                          # the purchases that wait, one by one: y, s, N, q or 1=half 2=asset
aga invoice book biuro-rachunkowe-sp-z-o-o--FV-0412-09-2026 --line 2=half --yes
aga invoice book biuro-rachunkowe-sp-z-o-o--FV-0412-09-2026 --replace --line 2=none --reason "line 2 was private"
aga invoice book 001/092026/1                             # a sale issued elsewhere, from the XML KSeF has
aga invoice compare 001/092026/1                          # that sale's invoice against the one aga would issue, writing nothing
aga invoice skip allegro--FV-777 --reason "private purchase"
aga invoice skip allegro--FV-777 --replace --reason "booked by mistake"   # take a booked purchase out, with its payments
aga invoice list --todo                                   # every invoice with its state and next step
aga invoice show FV/2026/10/001
```

### KSeF (Krajowy System e-Faktur 2.0)

aga talks to the KSeF 2.0 API with a KSeF token or a KSeF certificate: `invoice issue`
and `ksef send` issue your invoices, `invoice fetch` brings the ones issued to you, and
the sales you issued elsewhere, into the books, `ksef list` and `ksef show` ask KSeF for them without storing anything.

Each books directory has its own KSeF configuration, for the books' NIP: real books on
`prod`, trial books on `test` or `demo`, another taxpayer's books with their own token.
`ksef config` and every KSeF command work on the books aga finds (`--books-dir`,
`AGA_BOOKS_DIR`, the current directory). `config.json` of the books keeps the
environment and an id naming the credentials; the token, certificate and key stay in your
OS keychain. Books on `test` or `demo` are trial books: they issue, fetch and book there,
while books on `prod` refuse invoices from those environments.

> ⚠️ Tested against a fake KSeF built from the official API description; try the
> `test` environment before production.

```bash
# configure the books' credentials (see the note on --token below)
aga ksef config --token <your-token>      # prod, unless the books are on test or demo
aga ksef config --env test --token <your-test-token>   # trial books
aga ksef config --read-only --token <read-only-token>  # books next to another program: aga drafts and sends nothing
# or a KSeF certificate; the key's password is the first line of a file
# (or comes on standard input with --key-password-stdin)
aga ksef config --cert ksef.crt --key ksef.key --key-password-file key-password.txt
aga ksef config                           # show the books' configuration

# issue an invoice outside the invoice records, step by step (invoice issue does all of it)
aga fa draft --from fv-09.xml --number FV/2026/10/001 --issue-date 2026-10-31 --period 2026-10 -o fv-10.json
aga fa xml fv-10.json -o fv-10.xml --validate
aga ksef send fv-10.xml
aga fa view fv-10.xml | scripts/render-invoice.py - -o fv-10.html

# invoices issued to you (default range: first of this month to today)
aga ksef list
aga ksef list --from 2026-01-01 --to 2026-01-31
aga ksef list --format json               # or csv; progress goes to stderr
aga ksef list --mock                      # sample data, no connection
aga ksef show <ksef-number>
```

Getting a token: generate a KSeF token in the KSeF taxpayer application
(Aplikacja Podatnika KSeF) of the environment you use, with the permissions to
issue (write) and read invoices; for books kept next to another program that
issues your invoices, one with only the permission to read them, stored with
`--read-only`. KSeF tokens were scheduled to stop working
after 31 December 2026; a KSeF certificate takes their place.

Getting a certificate: in the same application (Moduł Certyfikatów i
Uprawnień), request a KSeF certificate of the **Authentication** type (not
Offline, which only signs offline invoices), set a password for its private key
and download the `.crt` and `.key` files. Its owner needs the permissions to
issue and read invoices for the NIP. aga checks that the key belongs to the
certificate, stores both in your OS keychain (the key decrypted), signs each
login with it (XAdES), and warns 30 days before the certificate expires (it is
valid for at most 2 years). With a token and a certificate both stored, aga
uses the certificate; `aga ksef config --auth token` switches to the token.
Each flag changes only what it names: a renewed certificate keeps the stored token.
A token or certificate belongs to one environment, so `--env` with another
environment leaves the books' credentials behind; store the new environment's.

A token passed with `--token` is saved in your shell history; clear that entry
afterwards. The stored token is kept in your OS keychain and only its first and
last four characters are ever displayed.

### Language

Output, errors and `--help` come in Polish or English. New books are in Polish:
`books init` saves its `--lang`, else `pl`, in `config.json` of the books.

```bash
aga books init --nip 5555555555 --lang en   # books in English
aga config language pl          # change it later in config.json, committed
aga config language             # show the language and where it comes from
aga next --lang en              # one run in another language
AGA_LANG=en aga next            # or through the environment
```

`--lang` wins over `AGA_LANG`, which wins over `config.json` of the books
aga finds (as above). Without any of them, `aga next` and `books init` speak
Polish, like new books, and suggest no `--lang`; with `--lang en` or `AGA_LANG=en`
the suggested `books init` commands carry `--lang en`. Other commands outside the
books speak English. The system locale is not used.

Polish tax and ZUS terms stay in Polish in every language: names of declarations and systems
(ZUS DRA, KSeF, JPK_V7M, VAT-UE, PPE), the register (ewidencja przychodów) and the ZUS schemes
(pełny ZUS, preferencyjny ZUS, ulga na start, Mały ZUS Plus, wakacje składkowe, Fundusz Pracy). The full list is in
[docs/i18n-glossary.md](docs/i18n-glossary.md).

The language changes only what aga prints. Command names, flags and their values, `--json`
output, every file aga writes (books inputs and derived files), commit messages, command
examples in `--help`, and errors about the language itself stay the same in every language.

### Other Commands

```bash
aga version
aga --help
aga books --help
```

## 📁 Data

Everything aga keeps about your accounting is in the books directory, under
git: inputs, derived files, closed months, the invoice records and KSeF documents,
and `config.json` (the language, the KSeF environment and the id of the books'
KSeF credentials). See [docs/BOOKS.md](docs/BOOKS.md#the-books-directory). There
is no global aga config; only the books' KSeF token, certificate and key live
outside them, in your OS keychain.

## 🔒 Security & Privacy

KSeF credentials are kept in the OS keychain, per books directory (entries
`ksef_credentials.<id>`, `ksef_certificate.<id>`, `ksef_private_key.<id>` of the
service `aga`, the id from `config.json` of the books):

- **macOS**: Keychain Access
- **Windows**: Windows Credential Manager
- **Linux**: Secret Service API (D-Bus)

Credentials of older versions (one global set, entries without an id, or a
`ksef_credentials.json`) are no longer read; store them again in each books
directory and delete the old entries, see
[docs/CREDENTIALS.md](docs/CREDENTIALS.md#deleting-credentials).

For development only, `AGA_INSECURE_STORAGE=true` stores credentials as
plain files in the books' `.credentials/` directory, which their `.gitignore` leaves
out of git. See [docs/CREDENTIALS.md](docs/CREDENTIALS.md). Nothing is read from
`~/.config/aga` any more.

The books hold your tax data: keep the directory private and back it up (it is
a git repository, so `git push` to a private remote works).

## 🏗️ Project Structure

```
aga/
├── cmd/                    # Cobra commands (books, invoice, fa, ksef, view, config, version)
├── internal/
│   ├── books/              # Ryczałt books: replay, figures, corrections, config.json; repo/ git, nbp/ NBP client
│   ├── invoices/           # Invoice records: profile, clients, drafts, numbering, states
│   ├── fa3/                # FA(3) invoices: draft, XML, schema check, readers (sales, purchases), QR code, client copy (HTML)
│   ├── ksef/               # KSeF 2.0 client: token and certificate auth, sending with a journal, queries, downloads; fake/ for tests
│   ├── jpkewp/             # JPK_EWP XML of the revenue register
│   ├── jpkv7m/             # JPK_V7M(3) XML of a month: the VAT ledger and the VAT-7(23) declaration; JPK_V7K(3) with the VAT-7K(17)
│   ├── vatue/              # VAT-UE(5) XML of a month and its correction VAT-UEK(5)
│   ├── kedu/               # KEDU 5.7 file of a month: ZUS DRA, a holiday's RCAs, DRA cz. II
│   ├── formview/           # Any KEDU file as its printed form (HTML), and two compared field by field
│   ├── nip/                # NIP validation
│   ├── zusid/              # PESEL, REGON and ID card validation
│   ├── credentials/        # Keychain / file credential store
│   ├── cli/                # Tables, JSON, CSV and message output
│   ├── i18n/               # Translations (pl) and language selection
│   └── types/              # Dates and KSeF types
├── e2e_test.go             # End-to-end tests against the built binary
├── TESTING.md              # Test guide
├── E2E_TESTING.md          # E2E test guide
├── LICENSE                 # Agnieszka License 1.0: your own records only
├── schemas/                # JSON Schemas of the contracts; fa3/ the official FA(3) XSD
├── docs/ARCHITECTURE.md    # Architecture
└── docs/BOOKS.md           # Books workflow and tax rules
```

## 🐛 Troubleshooting

**"… (current directory) is not a books directory"**
- aga looked for books in the current directory. `cd` into your books, set
  `AGA_BOOKS_DIR`, or pass `--books-dir`. `aga next` shows how to
  create books when there are none yet.

**"… is not empty: run books init in an empty directory"**
- `books init` creates a new git repository; run it in a new or empty directory.

**"no KSeF credentials for the books in …"** (ksef send, list or show, invoice issue or fetch)
- each books directory needs its own; in those books:
```bash
aga ksef config --token <your-token>      # add --env test for trial books
```

## 🤝 Feedback

Bug reports and ideas are welcome as GitHub issues, with the
[bug report and feedback forms](https://github.com/agnieszka-app/aga/issues/new/choose).
Pull requests are not accepted, because the license does not let the project
take in code from others; one that is opened is closed with a note. See
[CONTRIBUTING.md](CONTRIBUTING.md). A security problem goes through private
vulnerability reporting, not an issue: [SECURITY.md](SECURITY.md).

## 📄 License

Agnieszka is source-available under the [Agnieszka License 1.0](LICENSE): you
can read the source, build it and run it for your own records. GitHub shows
"View license" rather than a license name because the license is aga's own.
This is a summary; the LICENSE is what applies.

You may download, build and run aga to keep your own business's records, as
a sole trader, a company or the partners of a spółka cywilna; anyone may try
it with made-up records. Your employees, family members helping in your
business, and contractors you authorize for other work (for example to issue
your invoices) may run it for you. You may not:

- use it for anyone else's records
- have an outside person or firm run it to provide bookkeeping, accounting,
  tax or payroll services to you, whatever their title or contract; they may
  receive and review what aga produces without running it
- sell it, charge for it, or offer it as a service
- modify it, except to fix an error where that is needed to use it as the
  license allows
- distribute copies, changed or not, other than to your own people

Rights that mandatory law gives you, and GitHub's own terms for viewing and
forking the repository, stay unaffected. Your records and what aga produces
from them are yours. If your license ends, you may still run the version you
have to read, print, export or migrate your own records from before the end.

Other uses, including by accounting offices for their clients' books, need the
author's separate written permission: write to dev@agnieszka.app.

## 📝 Disclaimer

aga is a personal tool, provided as is, without warranty of any kind as far
as the law allows. You use it at your own risk.

- **Not tax or legal advice.** The tax and ZUS rules aga assumes are in
  [docs/BOOKS.md](docs/BOOKS.md). They are the author's reading of Polish law
  and may be wrong, incomplete or out of date for your case. Check them with a
  doradca podatkowy or a biuro rachunkowe.
- **You file and pay.** aga works out the figures for PIT, ZUS, JPK_V7M,
  VAT-UE and JPK_EWP, and writes the JPK, VAT-UE and ZUS DRA files, but files nothing. You are responsible for what you file
  and pay, and for the deadlines. Check every figure before you file.
- **KSeF sends are real.** An invoice sent to the production KSeF is issued
  with legal effect and cannot be deleted; a mistake takes a correction
  invoice. Try a new workflow in trial books (`ksef config --env test`) first.
- **Not affiliated.** aga is not affiliated with or endorsed by the Ministry
  of Finance, KAS, KSeF, ZUS or NBP.
- **Keep your records.** The books live only on your machine; back them up
  (see [Security & Privacy](#-security--privacy)).
- **No liability.** As far as the law allows, the authors are not liable for
  any tax, penalty, interest or other loss that comes from using aga.
