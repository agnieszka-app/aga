# Books: ryczałt with service invoices

`aga books` keeps the books of a sole trader (JDG) on ryczałt who invoices services to businesses:
in another EU country, in a foreign currency under reverse charge, and in Poland, in PLN with
Polish VAT at 23, 8 or 5% (see [Invoices to Polish businesses](#invoices-to-polish-businesses)).
For each month it produces the figures for the filings you make by hand:

- **Ewidencja przychodów**, the revenue register
- **PPE**, the monthly ryczałt advance
- **ZUS DRA**: the expected contributions, next to what you paid
- **JPK_V7M** sales rows and totals; the import of services rows for services you buy from
  abroad (see [Purchases](#purchases-import-of-services)); the deduction rows of invoices from
  Polish suppliers (see [Polish purchases](#polish-purchases-input-vat)); and the surplus carried
  from month to month, with refunds you ask for; from February 2026 also the file to upload and
  its korekty (see [JPK_V7M: the monthly file](#jpk_v7m-the-monthly-file))
- **VAT-UE** part E (services)

aga files no declarations: it writes the JPK_V7M and JPK_EWP files you upload. It issues your sale invoices in KSeF (FA(3) XML, sent with your
KSeF token or certificate), books them with their KSeF number, prints the client copy, and
fetches the invoices KSeF has for you; see [Invoices](#invoices). Invoices issued elsewhere
(inFakt, the KSeF taxpayer application) are booked from the XML KSeF has (`invoice fetch`,
`invoice book`), or imported from your parser's JSON with their KSeF number, as before.

> **Check the rules with your accountant.** Every tax rule aga applies is listed under
> [Rules aga assumes](#rules-aga-assumes), including the questions still open.

## The books directory

`aga books init` creates a git repository that aga manages. Every books command finds it
the way git finds a repository: `--books-dir`, else `AGA_BOOKS_DIR`, else the current directory
(only that directory, not its parents). `books init` creates it in the same place, which must be
new or empty; nothing about the books is kept outside the directory but their KSeF token or
certificate, in your OS keychain. aga uses no home directory: the directory is used as given, and
a leading `~` that your shell did not expand is refused. It holds three kinds of file, and aga's
own `config.json`:

```
inputs/                                   source of truth; the only thing you or aga edit
  settings.json                           settings/v1 (effective from a month)
  zus-status/2026-09.json                 zus-status/v1 (ZUS status from a month on)
  zus-holiday/2026.json                   zus-holiday/v1 (wakacje składkowe: the month of a year)
  vat-status/2027-01-01.json              vat-status/v1 (VAT exemption under art. 113 or active, from a day on)
  pit-method/2026.json                    pit-method/v1 (PIT method from a year on; none: accrual)
  params/2026.json                        params/v1 (yearly ZUS figures, from aga or written by you)
  sales/2026/FV-2026-09-001.json          sale-invoice/v1, exactly as your parser wrote it
  sales/2026/FV-2026-09-001.meta.json     import-meta/v1 (import date, source, reason)
  sales/2026/FV-2026-09-001.rates.json    sale-rates/v1 (ryczałt rate of each item)
  sale-corrections/2026/KOR-2026-11-001.json   sale-correction/v1 (a correction invoice aga issued; year: the original's services)
  purchases/2026/acme-software-inc--INV-0912.json       purchase-invoice/v1 (issue year)
  purchases/2026/acme-software-inc--INV-0912.meta.json  import-meta/v1
  purchases/2026/biuro-rachunkowe-sp-z-o-o--FV-0412-09-2026.json   domestic-purchase/v1
  vat-refunds/2026-11.json                vat-refund/v1 (written by books vat-refund)
  ksef/FV-2026-09-001.json                ksef-number/v1
  payments/2026/2026-10-14_FV-2026-09-001_01.json   payment/v1, with its stored exchange difference
  payments/2026/purchases/2026-10-05_cloud-ireland-ltd--IE-5501_01.json   payment/v1 for a purchase
  zus/2026/2026-10-18.json                zus-payment/v1
  zus/2026/2026-10-18_2026-09.json        zus-payment/v1, a further one of that day, for another month
  zus/2027/2027-03-08.credit.json         zus-payment/v1 with "credit": true (a part ZUS settled from an overpayment)
  fx/nbp/EUR/2026-09-29_2026-09-29.json   fx-rates/v1 (the rate used for a date, and the days after it without a table)
  corrections/2026-11-03_FV-2026-09-001_2026-09.json correction/v1
invoices/                                 the invoice records; replay never reads them (see Invoices)
  profile.json                            invoice-profile/v1 (you as the seller, bank, numbering)
  clients/uab-example.json                client/v1 (a buyer and the items of its invoices)
  sales/2026/FV-2026-10-001.json          invoice-sale/v1 (a draft and its booking choices; year: service end)
  purchases/2026/biuro-rachunkowe-sp-z-o-o--FV-0412-09-2026.json   invoice-purchase/v1 (fetched from KSeF)
  ksef-sales/2026/123-092026-5.json       ksef-sale/v1 (a sale KSeF has that aga did not issue; year: issue)
documents/                                legal documents of invoices in KSeF, kept byte for byte
  sales/2026/FV-2026-09-001.xml           the FA(3) invoice as sent
  sales/2026/FV-2026-09-001.upo.xml       its UPO (urzędowe poświadczenie odbioru)
  sales/2026/FV-2026-09-001.ksef.json     ksef-submission/v1, the record of sending it
  sales/2026/123-092026-5.xml             a sale issued elsewhere as KSeF gave it (year: its services' end)
  purchases/2026/biuro-rachunkowe-sp-z-o-o--FV-0412-09-2026.xml    a purchase as KSeF gave it
derived/                                  regenerated by every command, never edited
  register/2026.csv                       the ewidencja for the year
  periods/2026-10.json                    period/v1 for each open month
jpk/                                      files for the tax office: books jpk-ewp, jpk-v7m, vat-ue and vat-9m
  2026/JPK_EWP_2026.xml                   the year's JPK_EWP as sent, .v2.xml for a correction
  2026/JPK_EWP_2026.json                  jpk-ewp/v1, the record of the file
  2026/JPK_V7M_2026-09.xml                the month's JPK_V7M to upload, .v2.xml for a korekta
  2026/JPK_V7M_2026-09.json               jpk-v7m/v1: what the file holds, generated or filed
  2026/JPK_V7K_2026-10.xml                a month's JPK_V7K, in books filing VAT quarterly, .v2.xml for a korekta
  2026/VAT-9M_2026-10.xml                 the VAT-9M of a month exempt all month with an import, .v2.xml for a korekta
  2026/VAT-9M_2026-10.json                vat-9m/v1: the figures it carries, generated or filed
zus/                                      files for ZUS: books zus-dra (not inputs/zus/, the payments)
  2026/ZUS_DRA_2026-09.xml                the month's KEDU file to import in ePłatnik, .v2.xml for a korekta
  2026/ZUS_DRA_2026-09.json               zus-dra/v1: the documents it holds, identifiers, generated or filed
periods/                                  closed months, written once, git-tagged
  2026-09.json                            tag period/2026-09
  2026-09.v2.json                         tag period/2026-09-v2 (after an amend)
config.json                               config/v1: the output language and the KSeF block
.gitignore                                /.credentials/ and .DS_Store, kept out of git
.credentials/                             only with AGA_INSECURE_STORAGE=true: the KSeF secrets, never committed
```

Nothing else belongs in the directory. A file you write for aga (an `invoice.json` for `books
import`, a purchase JSON, a draft for `invoice new --from`, a KSeF key) stays outside it, and so does
a file aga writes for you (`--output` of `jpk-v7m`, `vat-ue`, `vat-9m`, `zus-dra`, `jpk-ewp`, `invoice print`,
`view`): every command that commits refuses while an untracked file is in the books, so aga refuses
an untracked input file there before reading it, and an `--output` there before writing it. A file
put there anyway gets a hint in the uncommitted-changes error, and a step in `aga next`: move it
out. aga's own files, such as a sale's XML under `documents/`, are read as they are.

`config.json` and `invoices/` are not inputs: replay never reads them. `books init` writes it with
the language (`--lang`, else `pl`), `aga config language` changes and commits it; after a hand
edit, `books replay` checks and commits it, as it does a hand edit under `invoices/`.

Its `ksef` block says where the books log in to KSeF, for their own NIP:

```json
"ksef": {"environment": "prod", "credentials": "3f9c2e7a1b4d8c06"}
```

`environment` is `prod`, `test` or `demo` (no block: `prod`); `credentials` is the id of the
keychain entries holding the books' token, certificate and key. `aga ksef config` writes the
block and commits it when it changes (a first id, another environment), and stores the secrets in
the keychain. **Trial books** are books on `test` or `demo`: they issue, fetch and book there,
while books on `prod` refuse an invoice from those environments, whose invoices are no legal
invoices. A token or certificate belongs to one environment, so `--env` with another environment
gives the books a new id: a copy of real books turned into trial books never touches the real
books' token. See [docs/CREDENTIALS.md](CREDENTIALS.md).

Each aga command makes one git commit that holds the input change together with the derived
files it produced. `git log` is the audit trail, and `git show <commit>` shows both the change and
its effect. For an off-site backup, push the books to a private remote.

The replay that produces `derived/` reads only these files. It uses no network, no clock and no
git, so the same inputs always give the same output. `aga books verify` checks this.

**Rates.** `aga books fx-fetch` looks up the rate of each date the books need: the NBP table A rate
of the last business day before it. aga keeps no calendar of holidays, so it asks NBP for the ten
days before the date in one request, and stores only the table it uses, with the days after it up
to the day before the date, which had no table. A payment on Monday 2026-11-16 gets
`inputs/fx/nbp/EUR/2026-11-13_2026-11-15.json`: Friday's table, and a weekend NBP published nothing
on. `fx-fetch` prints the date of each rate it stores (`EUR rate of 2026-11-13: 4.2436 (table
317/A/NBP/2026)`). Files from earlier versions hold every table of the ten days and keep working.

## Contracts

| Schema | File | Used by |
|---|---|---|
| `sale-invoice/v1` | `schemas/sale-invoice.v1.json` | your PDF parser → `books import` |
| `purchase-invoice/v1` | `schemas/purchase-invoice.v1.json` | your PDF parser → `books import-purchase` |
| `domestic-purchase/v1` | `schemas/domestic-purchase.v1.json` | your PDF parser → `books import-purchase`; `invoice book` writes it from a fetched FA(3) |
| `period/v1` | `schemas/period.v1.json` | `books period show --json` → your transformers (ZUS DRA, …) |
| `register/v1` | `schemas/register.v1.json` | `books register --json` → your renderer (a printable ewidencja przychodów) |
| `invoice-draft/v1` | `schemas/invoice-draft.v1.json` | `fa draft` or you → `fa xml` |
| `ksef-submission/v1` | `schemas/ksef-submission.v1.json` | `ksef send` → `books import`, kept in `documents/` |
| `invoice-view/v1` | `schemas/invoice-view.v1.json` | `fa view` → `scripts/render-invoice.py` or your renderer (the client copy); `invoice print` renders it itself |
| `invoice-profile/v1` | `schemas/invoice-profile.v1.json` | `invoice setup`, `invoice profile set` → `invoice new` |
| `client/v1` | `schemas/client.v1.json` | `invoice setup`, `invoice client add` → `invoice new` |
| `invoice-sale/v1` | `schemas/invoice-sale.v1.json` | `invoice new` → `invoice issue`, `invoice print` |
| `invoice-purchase/v1` | `schemas/invoice-purchase.v1.json` | `invoice fetch` → `invoice book`, `invoice skip` |
| `ksef-sale/v1` | `schemas/ksef-sale.v1.json` | `invoice fetch` → `invoice list`, the close of a month |
| `vat-status/v1` | `schemas/vat-status.v1.json` | `books init --vat-status`, `books vat-status` → the books (see [VAT exemption](#vat-exemption-art-113)) |

`scripts/parse-invoice.py` is a ready parser for sale invoices in the "Invoice No. / Seller / Buyer"
layout (needs `pip install pypdf`): `scripts/parse-invoice.py fv.pdf > fv.json`. The service period
comes from a note like "Payment for December 2025" (or `--period YYYY-MM`), the unit is `service`
(`--unit`).

`scripts/parse-infakt-invoice.py` parses invoices issued in inFakt (the "Nr KSeF / Seller: /
Buyer:" layout, English or Polish/English): `scripts/parse-infakt-invoice.py fv.pdf > fv.json`.
The service period is printed on the invoice. The KSeF number goes to stderr, to pass as
`--ksef-number`.

Both parsers read invoices to businesses in another EU country, in EUR, under reverse charge,
and refuse any other. The release archives carry them in `scripts/`, next to `aga`; Homebrew
and Scoop leave them in the folder they install aga into, off your PATH.

Money values are decimal strings (`"5000.00"`), never JSON numbers. The parser output holds only
facts printed on the invoice. aga derives everything else, such as PLN amounts, rates and
periods.

## Setup

Output follows the language in `config.json`: Polish unless `books init --lang en` chose
English (`aga config language pl|en` changes it later, see the README),
while every file in the books directory, commit messages and `--json` stay in English, so `books
verify` gives the same result in every language.

Not sure where you are? `aga next` checks the books directory, the books, their invoices and
the stored KSeF credentials, and lists what to do next, each step with an example command or input
file and an explanation of every argument the commands use. It writes nothing in the books and
does not ask KSeF. Its header shows how aga logs in to KSeF (`KSeF: prod · certificate until
2028-10-19 · NIP …`, with a note for trial books); it asks you to connect aga to KSeF when
nothing is stored for these books, and to renew a KSeF certificate 30 days before it expires.

Where a step has two ways, it shows both: the first invoice is issued through aga (`invoice
setup`, `invoice new`, `invoice issue`) or one issued elsewhere is booked from KSeF (`invoice
fetch`, `invoice book`) or from its PDF (`books import`), and a month's purchases come from KSeF (`invoice fetch`, Polish purchases) or are
imported (`books import-purchase`, a service bought from abroad, never in KSeF). Once the books
have an invoice profile, `aga next` asks for each client's invoice itself (see [the clients'
invoices in aga next](#the-clients-invoices-in-aga-next)).

```bash
mkdir ~/books && cd ~/books
aga books init --nip 5555555555 --zus-type full --sickness --from 2026-01
```

Or name the directory: `aga books init --books-dir ~/books ...`, then `cd ~/books` or
`export AGA_BOOKS_DIR=~/books` for the commands that follow.

| Flag | Default | Meaning |
|---|---|---|
| `--ryczalt-rate` | `12` | default ryczałt rate in percent: 17, 15, 14, 12.5, 12, 10, 8.5, 5.5 or 3; see [Ryczałt rates](#ryczałt-rates) |
| `--name`, `--address` | none | your name or business name and address, for the header of the printed register; for existing books add `taxpayer_name` and `taxpayer_address` to `settings.json` and run `books replay` |
| `--first-name`, `--surname`, `--birth-date`, `--tax-office` | none | you as JPK files name you, written to the `jpk` block of `settings.json`; see [JPK_V7M](#jpk_v7m-the-monthly-file), which also needs your email, and [JPK_EWP](#jpk_ewp-the-annual-register-file) |
| `--vat-method` | `accrual` | `accrual`, or `cash` (metoda kasowa) once you have notified the tax office; for services to EU businesses it changes nothing, see [Rules](#rules-aga-assumes) |
| `--vat-filing` | `monthly` | `monthly` (JPK_V7M) or `quarterly` (JPK_V7K), from a quarter's first month; see [JPK_V7K](#jpk_v7k-the-quarterly-form) |
| `--vat-registration` | none | the month of your VAT registration (`YYYY-MM`), from which the 12 months of monthly filing under art. 99 ust. 3a run; with the cash method aga says when they end and reminds you before then |
| `--vat-cash-since` | none | with `--start` and `--vat-method cash`: the month your cash method began (`YYYY-MM`), when before `--start`, written as `vat_cash_since`; invoices from before the books paid in them follow the cash method; refused with `--business-start` (see [`vat_cash_since`](#jpk_v7k-the-quarterly-form)) |
| `--vat-status` | `active` | your VAT status on the books' first day: `active` (czynny), or `exempt` under art. 113 (zwolnienie podmiotowe), which needs `--no-excluded-services`; see [VAT exemption (art. 113)](#vat-exemption-art-113) |
| `--no-excluded-services` | off | with `--vat-status exempt`: your statement that you provide none of the services art. 113 ust. 13 excludes |
| `--pit-method` | | `accrual` or `cash` (kasowy PIT) from the first year of the books, written as `inputs/pit-method/<year>.json`; see [Kasowy PIT](#kasowy-pit) |
| `--zus-type` | `full` | the first ZUS status: `full`, `preferential`, `start-relief` or `small-plus`, see [ZUS status](#zus-status) |
| `--sickness` | off | voluntary sickness insurance (chorobowe) |
| `--from` | January this year | books without `--start` only: their first month, where the settings and the ZUS status take effect; refused with `--start` |
| `--prev-month-zus` | off | with `--start`: your ZUS status was the same in the month before, so the status, its health modes and parameters begin then and aga computes that month's DRA, paid in the books' first month; the settings still begin with `--start` (see [Starting books](#starting-books)) |
| `--business-start` | | the date the business started, on `full`, `preferential` or `start-relief`: the settings and the first ZUS status start in its month; so do the books (an opening with nothing carried in, so the first DRA is due before the first invoice), or at `--start` when that is later (see [A business that started before the books](#a-business-that-started-before-the-books)) |
| `--lang` | `pl` | the language of the books, saved in `config.json`; `aga next` passes on a `--lang` other than `pl` |
| `--preferential-since` | | `preferential` only: its first full month, when it began before the books; written as `since` in the ZUS status |
| `--revenue`, `--days` | | `small-plus` only: last year's revenue (przychód) and business days, when the books do not hold that year; aga computes the income from the revenue |

The ZUS status goes to `inputs/zus-status/<first month>.json`, not to the settings.

`books init` also writes the yearly ZUS figures, `inputs/params/<year>.json`, for every year the
books need that aga knows (2025 and 2026 in this version); check them against the ZUS
announcements. Only three figures change from year to year:

| Figure | Field | Flag | Published |
|---|---|---|---|
| minimum wage | `minimum_wage` | `--minimum-wage` | Rada Ministrów regulation in Dziennik Ustaw, by 15 September of the year before |
| forecast average wage | `forecast_average_wage` | `--forecast-average-wage` | the budget act; ZUS announces it with the year's contributions |
| average wage in the enterprise sector including profit payouts, Q4 of the year before | `q4_average_wage_prev_year` | `--q4-average-wage` | Prezes GUS notice, around 20 January |

The rest comes from the law: the social rates and bases, the health contribution rate and brackets
(9% of 60% / 100% / 180% of the Q4 wage, for revenue up to 60 000 zł / up to 300 000 zł / above),
and the Mały ZUS Plus revenue limit (the highest revenue of the previous year that still allows
it), 120 000 zł unless `--small-plus-revenue-limit` gives another.

For a later year, `aga books params <year>` writes and commits aga's figures; `aga next`
suggests it. For a year aga does not know yet, give the three wages. The Q4 average wage is out
only after 20 January, so in January `aga next` lists this step after the months to file and says
to wait for the notice: December's DRA uses the old year's figures, and the first DRA that needs
the new ones is January's, due 20 February.

```bash
aga books params 2026
aga books params 2027 --minimum-wage 4950 --forecast-average-wage 10000 --q4-average-wage 9700
```

`books params` never overwrites a file with other figures: it lists the differences and writes only
with `--replace`. The file it writes for 2026:

```json
{
  "schema": "params/v1",
  "year": 2026,
  "minimum_wage": "4806.00",
  "forecast_average_wage": "9420.00",
  "q4_average_wage_prev_year": "9228.64",
  "social_rates": {
    "pension": "0.1952",
    "disability": "0.08",
    "sickness": "0.0245",
    "accident": "0.0167",
    "labour_fund": "0.0245"
  },
  "social_bases": {
    "full": "0.6",
    "preferential": "0.3"
  },
  "health": {
    "rate": "0.09",
    "brackets": [
      {
        "up_to": "60000.00",
        "base_fraction": "0.6"
      },
      {
        "up_to": "300000.00",
        "base_fraction": "1"
      },
      {
        "base_fraction": "1.8"
      }
    ]
  },
  "small_plus_revenue_limit": "120000.00"
}
```

### Overriding aga's figures

When the law changes a figure before aga knows it, new health brackets from some year say:

- `aga books params <year> --health-brackets 70000:0.6,350000:1,:1.8`, with `--replace` for a
  year already written; the brackets are `UP_TO:FRACTION` items, the last one `:FRACTION`
- or edit `inputs/params/<year>.json` and run `aga books replay --reason "..."`

`books params` without `--replace` never undoes such an override; it lists the differences. A
closed month the change affects shows a ZUS change: record a correction, or file a DRA korekta and
run `books period amend`. Once aga knows the change, `aga books params <year> --replace` brings
a year written earlier in line. A change within a year, or of the shape of the contribution (a
share of revenue instead of brackets, say), needs a new aga.

## Ryczałt rates

Every item of a sale invoice has a ryczałt rate. The invoice does not print it, so the books add
it at import, from the first of:

1. `--item-rate N=RATE` for item N (items are numbered from 1, in the order of the invoice)
2. `--rate RATE` for every item of the invoice
3. a rule in `settings.json` whose `name_contains` appears in the item name (ignoring case and
   extra spaces); two matching rules with different rates make the import fail and ask for 1 or 2
4. the settings `ryczalt_rate`

```json
"rate_rules": [{"id": "rental", "name_contains": "najem", "rate": "0.085"}]
```

```bash
aga books import fv.json --item-rate 2=8.5
aga books set-rate FV/2026/09/001 --item 2 --rate 8.5 --reason "item 2 is rental of equipment"
```

The result is written next to the invoice (`.rates.json`), with each item's name, quantity and
price, its rate and where it came from (`default`, `rule:<id>`, `invoice` or `item`). Rules and
the default apply only at import: editing the settings later never changes an imported invoice.
`books set-rate` changes it deliberately, with a reason; a rate for the whole invoice replaces
earlier item rates. `books import --replace` resolves the rates of the new invoice again, keeps
the rates you chose for items that did not change, and shows old and new rates in the preview.
If the record no longer matches its invoice's items, aga reports it rather than guessing.

Invoices imported before rate records existed have none: their items follow the settings
`ryczalt_rate` in an open month and keep the rate their closed month was filed with.
`books set-rate` pins them. `books adjust --rate` gives a manual register line its rate, and
`adjust` always stores the rate it used.

aga classifies by rate only and assumes every invoice is business revenue (działalność
gospodarcza). Private rental (najem prywatny) is a separate source and does not belong in these
books.

An invoice with items at several rates is one register line whose `amount` is split in
`by_rate`: each rate's net is converted at the invoice's rate, and a grosz of rounding goes to the
largest part. Its exchange differences are split in the proportion of the invoice's net per rate,
which assumes a payment settles all items alike.

## Starting books

Your business probably existed before aga. Start the books at a month, usually January, and
leave everything earlier with your previous bookkeeping:

```bash
aga books init --nip 5555555555 --zus-type full --start 2026-01
```

This writes `inputs/opening.json` next to the settings, and the settings take effect from the
start month. Months before the start are never opened, shown or closed. Some things from before
the start still reach the books months:

- **An invoice issued before the start and paid after it**, for example December's invoice paid
  in January. Import it like any other invoice. Its revenue was booked before aga, so it gets
  no register line. Its January payment gives January's exchange difference, compared against
  December's rate. Its VAT belongs to December and stays with your previous bookkeeping.
  `fx-fetch` fetches December's rate for the comparison. A part paid before the start only
  reduces what is left to pay.
- **Invoices from before you used KSeF** need no KSeF number. aga treats KSeF use as starting
  with the earliest-issued invoice that has a number. Earlier invoices are marked `BFK` in their
  JPK_V7M rows, and later ones must have a number before their month closes.
- **ZUS paid in January for December** is recorded with `zus-paid --for 2025-12`. It reduces
  January's PPE, because deductions count in the month paid. December's expected DRA is computed
  only when the ZUS status starts in December (`--prev-month-zus`, see
  [the month before the start](#starting-books) below); otherwise the DRA stays with your previous
  bookkeeping, and `aga next` asks you to record the payment as you made it.
- **A korekta of a month before the start** that you decide to carry into the current period is
  added with `books adjust`. It becomes a register line that counts in its month's PPE and does
  not affect VAT:

  ```bash
  aga books adjust --date 2026-01-15 --document FV/2025/11/003 --amount -120 \
    --reason "korekta FV/2025/11/003 carried to January"
  ```

  VAT korekty of months before the start stay with your previous bookkeeping.

**Starting mid-year** works the same way. Also give the balances of your earlier bookkeeping:

```bash
aga books init --nip 5555555555 --start 2026-07 \
  --register-last-lp 14 --ytd-revenue 126000 --pit-carry 0
```

| Flag | Effect |
|---|---|
| `--register-last-lp` | register numbering continues after it |
| `--ytd-revenue` | counts towards the health-contribution bracket |
| `--pit-carry` | unused PPE deductions, used from the start month |
| `--ytd-social-paid` | social contributions paid this year before the start; they reduce the revenue the health contribution follows |
| `--ytd-health-declared` | health contributions declared this year for the months aga does not compute; for the April rozliczenie roczne |
| `--domestic-sales-ytd` | sales to Polish businesses this year before the start, net, in PLN: the art. 113 limit counts them (see [VAT exemption](#vat-exemption-art-113)) |

With a January start all of them are 0, because nothing carries across tax years; unused
deductions of the previous year go to PIT-28.

**The month before the start.** Its DRA is filed and paid in the start month, so aga computes
it too, with that month's own yearly figures (`inputs/params/<year>.json`), whenever a ZUS status
is in force in it; `aga next` then asks for that year's parameters and health mode.
`--prev-month-zus` says the status was the same then: the ZUS status, with its health modes and
parameters, begins a month early, while the settings begin with `--start` (or give
`--business-start`, below). For a January start give the previous year's revenue less the social
contributions paid in it, which chooses December's health bracket (here 250000 − 20000):

```bash
aga books init --nip 5555555555 --zus-type full --start 2026-01 --prev-month-zus \
  --health-mode current-year --prev-year-revenue-after-social 230000 \
  --prev-year-health-declared 9233.16     # the whole of 2025, for the April rozliczenie
aga books period show 2025-12        # ZUS DRA only; --json prints the zus block
aga books zus-paid --date 2026-01-15 --for 2025-12 --social ... --health ...
```

Books made for a switch on 1 January come before December's DRA, which is aga's, so the whole
year's health declared is not known yet: leave `--prev-year-health-declared` out. Once December's
DRA is filed or paid, `aga next` asks for the year, printing aga's December, and `aga books
health-declared 2025 <amount>` records it (see [Health declared before the
books](#health-declared-before-the-books)).

For a mid-year start the month before uses `--ytd-revenue` and `--ytd-social-paid`. Nothing else of that month is in the
books: no register, PPE, JPK_V7M, JPK_V7K, VAT-UE or VAT-9M (`books jpk-v7m`, `jpk-v7k`, `vat-ue` and `vat-9m`
refuse every month before the books, "2026-03 is before the books start 2026-04", even when the
settings start there or earlier, with `--business-start`), and it is never closed. A quarterly
filer gives the same `--prev-month-zus` (`--vat-filing quarterly --start 2026-04 --prev-month-zus`):
the books start with the quarter, and the month before files nothing of theirs. December's
contributions paid in January reduce January's PPE; `aga next` asks you to record them until
January is closed.

Without a ZUS status in the month before, aga cannot compute its DRA, but the payment still
lowers the first month's PPE. Until that month is closed `aga next` asks for it conditionally
("If you paid ZUS for 2025-12 in 2026-01, record the payment"), with the date and amounts of
your transfer, split as on the DRA your previous bookkeeping filed:

```bash
aga books zus-paid --date 2026-01-15 --for 2025-12 --social 1788.29 --labour-fund 138.47 --health 498.35
```

Any payment recorded for that month ends the reminder, and a business known to have started
after it (a ZUS status's or an exempt VAT record's business start) gets none.

**`--from` with `--start`** is refused: `--from` is the first month of books without `--start`.
`--prev-month-zus` replaces `--from <month before> --start <month>` for the ZUS status, and
`--vat-cash-since` the other thing such a `--from` gave, a cash method in force before the books.
A `--from` further back that stood for preferencyjny's first counted month (aga counts the 24
months from the first status's month when it has no `since`) is `--preferential-since` now.
Books made before keep their settings and replay as they did.

**Books created without `--start`:** add `inputs/opening.json` by hand and run
`aga books replay --reason "books start 2026-01"`:

```json
{"schema": "opening/v1", "start": "2026-01", "register_last_lp": 0, "ytd_revenue": "0.00", "pit_carry": "0.00"}
```

The start must not be after a month you have already closed. aga does not detect a change to
`opening.json` made after the start month is closed, so set it before your first close.

### A business that started before the books

Give the business start with `--start` for the books:

```bash
aga books init --nip 5555555555 --zus-type preferential \
  --business-start 2025-05-12 --start 2026-01 --health-mode current-year
```

The settings and the first ZUS status then start in the business's month (2025-05, the status
carrying `business_start`), the opening at `--start`. Months before the books are not computed,
but aga knows when the business began: `previous-year` health mode is offered only for a year
after a full year of business, Mały ZUS Plus counts the days from the start, the rozliczenie
roczne skips the months before it (so the health declared for 2025 is the year from the start:
May to December, December's DRA being aga's), and preferential ZUS counts its 24 months from the
first full month, so it
needs no `since`. `--health-mode` is written for the year of the month before the books and the
books' year.

This suits one ZUS status from the start. If it changed before the books (ulga na start, then
preferential), record the later status with `books zus-status --from <month>`, before your first
close. The month before the books has a status in force, so its DRA is computed (see above).

The VAT method you give applies from the business's month too, so `--vat-cash-since` is refused
with `--business-start`. A method changed between the business start and the books is recorded
as two settings periods in `inputs/settings.json`, followed by `books replay`.

## ZUS status

The ZUS status is a record per change, `inputs/zus-status/<from>.json`. Each applies from its
`from` month until the next record. `books init` writes the first one; record a change with:

```bash
aga books zus-check                                          # what can be recorded, and from when
aga books zus-status --from 2026-09 --type preferential --reason "ulga na start ended"
```

The four types:

```jsonc
// full ZUS
{"schema": "zus-status/v1", "from": "2029-01", "type": "full", "sickness_insurance": true}

// preferential ZUS (mały ZUS); "since" only when it began before the books
{"schema": "zus-status/v1", "from": "2026-09", "type": "preferential", "since": "2025-08"}

// preferential ZUS of a business that starts with the books
{"schema": "zus-status/v1", "from": "2026-05", "type": "preferential", "business_start": "2026-05-01"}

// ulga na start, from the month the business started; no sickness insurance
{"schema": "zus-status/v1", "from": "2026-02", "type": "start_relief", "business_start": "2026-02-16"}

// Mały ZUS Plus for one calendar year; the revenue and days only when the books lack that year
{"schema": "zus-status/v1", "from": "2027-01", "type": "small_plus", "sickness_insurance": true,
 "small_plus": {"income_year": 2026, "annual_revenue": "84000.00", "business_days": 319}}
```

| Field | Meaning |
|---|---|
| `from` | first month of the status; also the file name |
| `type` | `full`, `preferential`, `start_relief` (ulga na start) or `small_plus` (Mały ZUS Plus) |
| `sickness_insurance` | voluntary sickness insurance on the same base; never with `start_relief` |
| `business_start` | the date the business started, in the `from` month; only on the first status, never with `small_plus`. Required for `start_relief`: the ulga ends on the last day of the 6th full calendar month after it (2026-02-16 → 2026-08-31). For `full` and `preferential` a start after the 1st makes that month a partial first month (see [Partial first month](#partial-first-month)); `preferential` counts its 24 months from its first full month, so its run takes no `since`. The health-mode step and the rozliczenie roczne skip the months before it |
| `since` | `preferential`: its first full month, when it began before the books (for a start on the 16th, the next month), so aga can tell when the 24 months end. Refused where the records show when the run began: after a `business_start` or after ulga na start |
| `small_plus.income_year` | the year before `from` |
| `small_plus.annual_revenue`, `business_days` | last year's revenue (przychód) and days of business; see below |
| `small_plus.annual_income` | written by aga before `annual_revenue` existed; it may hold the revenue or the income, so a year the books do not hold needs `annual_revenue` instead (see below) |

### Partial first month

A business that starts on `full` or `preferential` after the 1st pays social contributions for
the days from its start to the month end only: the minimum base × those days ÷ the calendar days
of the month, rounded to grosze once (preferential from 2026-05-16: 1441.80 × 16/31 = 744.15).
The Labour Fund is due when the full-month base reaches the minimum wage, so pełny ZUS pays it on
the reduced base. Health is the full monthly amount. The ZUS block shows
`partial first month from 2026-05-16: 1441.80 × 16/31 = 744.15`, and `period/v1` adds
`"partial_month": {"full_month_base": "1441.80", "insured_days": 16}`. Preferential ZUS then
runs 24 full months, June 2026 to May 2028.

### Allowed transitions

Only these changes are accepted. `zus-status` refuses any other, and a hand-written record that
breaks them is a problem on replay.

| From | To | When |
|---|---|---|
| nothing yet | any type | |
| `start_relief` | `preferential`, `small_plus`, `full` | exactly the month after the ulga ends |
| `preferential` | `preferential` (sickness change), `small_plus`, `full` | the sickness change only within the 24 months; preferential never comes back once left |
| `small_plus` | `small_plus` | the next January, with the new income year |
| `small_plus` | `full` | any month |
| `full` | `small_plus` | January only |
| `full` | `full` (sickness change) | any month |

`start_relief` can only be the first status, only the first status carries `business_start`,
and `full` or `small_plus` never go back to `preferential`. In books made before ZUS status records, the settings' `zus_type` counts as the
status before the first record.

`aga books zus-check [--from YYYY-MM] [--type T] [--json]` shows each type as allowed or not,
why, and the earliest month it becomes allowed. The type already in force shows as allowed with
the note "sickness change only", since recording it again can only switch sickness insurance; a
Mały ZUS Plus of an earlier year shows the renewal for the new one instead. The revenue limit of a
year without figures yet is the one set by law. With `--type` it fails when the type is not
allowed. It writes nothing.

When a status runs out (an ulga that ended, month 25 of preferencyjny, a Mały ZUS Plus of last
year), `aga next` says so from the first day of the month it no longer covers, and prints one
command for each type aga accepts from that month, with `--sickness` as you had it.

In January, for a payer on `full`, `aga next` also says that Mały ZUS Plus can start only now, with
the date to register for it in ZUS (31 January). It says so only when the books hold the whole
year before, or all of it since the business started (for books begun during the year, with
`--ytd-revenue`), and that year's revenue, days of business and
the 36 months in 60 allow it. It cannot see the other conditions and names them. The registration
in ZUS comes first, and is yours to make; `books zus-status` only records it.

### Contributions

| Status | Social base | Labour Fund | Sickness |
|---|---|---|---|
| `full` | 60% of the forecast average wage | due | if insured |
| `preferential` | 30% of the minimum wage | not due | if insured |
| `start_relief` | none: no social contributions | not due | never |
| `small_plus` | 50% × (income ÷ days × 30), income = revenue × 0.5, held between the preferential and the full base | due when the base reaches the minimum wage | if insured |

The health contribution is the ryczałt bracket under every status.

### Health contribution mode

Each year's health contribution (składka zdrowotna) follows the mode you declared in that
year's first DRA (art. 81 ust. 2h ustawy o świadczeniach). Record it for every year the books
compute, including the start year; without it aga computes no health contribution in that
year and its months cannot close. `aga next` asks for it from 1 January, with the due date of the
DRA you declare it in (20 February for January's); December closes without it.

```bash
aga books health-mode 2026 --mode current-year     # or: books init --health-mode current-year
aga books health-mode 2027 --mode previous-year
```

| Mode | Each month's bracket is chosen by |
|---|---|
| `current-year` | the year's revenue from January through the month, less the social contributions paid in that time; the contribution rises from the month a threshold is crossed |
| `previous-year` | the previous year's revenue less the social contributions paid in it, the same for every month; only for a business run through the whole previous year |

The revenue is the register's; before the books it comes from `opening.json`: `ytd_revenue` and
`ytd_social_paid` for the start year up to the start, `prev_year_revenue_after_social` for the
year before (the revenue less the social contributions paid in it, never below 0). Books made
before that field hold `prev_year_revenue` and `prev_year_social_paid`, read as their difference;
an opening with both forms is a problem. An aga older than the field refuses an opening that has
it.

**Rozliczenie roczne.** The April DRA of the next year (due 20 May) settles the year in either
mode: the year's revenue less its social contributions choose the bracket for all the year's
months, against the sum of the monthly contributions declared (a closed month's as its
snapshot filed it, an open month's as aga computes it). `period show` prints the
settlement under that DRA, with the amount to pay or the overpayment. For months before the
books it needs what your earlier bookkeeping declared: for the start year `ytd_health_declared` in
`opening.json` (`books init --ytd-health-declared`), added to aga's months; for the year before the
books the whole year's record, used alone, as typed (see [Health declared before the
books](#health-declared-before-the-books)).

**Rounding, as ZUS rounds.**

- **Monthly:** the base (fraction × Q4 average wage) is rounded to grosze first, and the
  contribution is 9% of that base. In 2026: 5537.18 → 498.35, 9228.64 → 830.58, 16 611.55 →
  1495.04.
- **Annual:** the base is the months × fraction × wage, rounded once (2025: 61 554,10,
  102 590,16, 184 662,29), and the annual contribution is 9% of it.
- **The difference:** twelve rounded monthly contributions can add up to a few groszy more than
  the annual one. So a year declared at its own bracket can show a few groszy overpaid; in 2025
  at 100% that is 9233.16 against 9233.11.

### Health declared before the books

The rozliczenie roczne of the year before the books is in their April DRA when aga writes that
DRA: books that start by April, or in May with April computed (`--prev-month-zus`, or a
`--business-start` before May). It needs the health contributions declared for that whole year,
December included, kept in `inputs/health-declared/<year>.json`:

```bash
aga books init ... --prev-year-health-declared 9233.16   # at init, or later:
aga books health-declared 2025 9233.16
aga books health-declared 2025 9420.12 --reason "December's DRA corrected"   # another figure
```

The figure is block XII field 25 of the April DRA when your earlier program filed that DRA, else
the health contribution of every DRA of the year added up, the DRA for December that aga made
included. aga uses it as typed and adds nothing of its own. `aga next` asks for it at once; when
aga makes December's DRA (a January start), once that DRA is filed or paid, printing December's
amount.

The year's months count from the business start. A figure that is exactly the health
contributions of one month fewer than the year has (January to November, say) is refused by
`books init` and `books health-declared`, and is a problem in books that hold it; with the shipped
parameters no number of months adds up to the same total as another number. A business that
started in December of that year, with books from January, has its only month computed by aga
and needs no record. A record for any other year, or for books whose April DRA aga does not
write, is a problem. Changing the record after April is closed needs a DRA korekta (`books period
amend 2026-04`).

Books made before the record held `prev_year_health_declared` in `opening.json`, for a January
start the months up to November; aga refuses to read them: make them again with `books init`.

### Mały ZUS Plus figures

The base follows art. 18c ustawy o systemie ubezpieczeń społecznych:

- the revenue is last year's przychód;
- under ryczałt the income (dochód) is the revenue × 0.5, rounded to grosze (ust. 12, 13);
- the average monthly income is the income ÷ the days of business × 30, rounded to grosze;
- the base is half of that, rounded to grosze, then held between the preferential and the full
  base;
- the revenue limit (`small_plus_revenue_limit`) applies in full to a whole year. For a shorter
  year it is the limit × the days of business ÷ the days of the year, rounded to grosze (ust. 7).

When the books hold all of last year's revenue, aga takes the revenue and business days from
them. That is the case when `opening.json` starts in or before that year, or, without
`opening.json`, when the first books month is January of that year (or the month of the
business start). The revenue is the register revenue of the year plus the opening
year-to-date revenue; the days run from 1 January, or the business start, to 31 December.
`--days` overrides the count, for example after a suspension. A different `--revenue` is
reported as a problem.

When the books do not hold the year, give `--revenue` and `--days` from your own records; aga
then checks the limit against that revenue.

**Records written before `annual_revenue`.** They gave last year's figure as `annual_income`,
and aga took it as the income although the base needs half the revenue. aga can't tell which
one such a number holds:

- when the books hold the year, the books' revenue is used, and the old number is accepted if
  it equals that revenue or the income from it;
- when they don't, the record is a problem that blocks the months it covers until you add
  `"annual_revenue"` to it and run `aga books replay`. aga never halves or doubles the old
  number.

After upgrading, a closed Mały ZUS Plus month whose base was not held at the preferential base
shows `closed_zus_changed`: its DRA was computed on the whole revenue. File a DRA korekta and
run `aga books period amend` (see [Closed months](#closed-months)).

Problems that block closing: an ulga that has ended, month 25 of preferential, a Mały ZUS Plus
record for another year, more than 36 Mały ZUS Plus months in 60, fewer than 60 business days,
last year's revenue above `small_plus_revenue_limit`, and missing figures.

### Wakacje składkowe

Once a calendar year you may take one month free of your own social contributions (art. 17a and
17b ustawy o systemie ubezpieczeń społecznych, in force since 1 November 2024). aga follows it
from before the application to what ZUS does with the money already paid:

1. Check the month before you apply: `aga books zus-holiday 2027-01 --check`.
2. File the RWS in eZUS during the month before the holiday, and record the day you filed it:
   `aga books zus-holiday 2027-01 --applied 2026-12-05`. Until ZUS answers, the month is ordinary:
   file its DRA and pay as usual.
3. Record ZUS's answer, from your eZUS payer account (Wnioski i korespondencja):

```bash
aga books zus-holiday 2027-01 --sickness exempt                          # granted, chorobowe exempt
aga books zus-holiday 2027-01 --sickness due                             # granted, chorobowe left to pay
aga books zus-holiday 2027-01 --cancel --reason "ZUS refused the RWS"    # refused
```

4. A grant after the month's DRA went out needs a DRA korekta, and what you paid for the month
   beyond it is an overpayment, which ZUS sets against your next contributions unless you ask for
   a refund. A part it settled for another month is recorded with `zus-paid --credit` (see
   [Paying the DRA](#paying-the-dra)).

It writes `inputs/zus-holiday/<year>.json`, one file per year: a filed RWS, then the same record
once ZUS granted it:

```jsonc
{"schema": "zus-holiday/v1", "month": "2027-01", "recorded_on": "2026-12-05", "applied_on": "2026-12-05"}
{"schema": "zus-holiday/v1", "month": "2027-01", "recorded_on": "2026-12-05", "applied_on": "2026-12-05", "granted_on": "2027-01-12", "sickness": "exempt"}
```

| Field | Meaning |
|---|---|
| `applied_on` | the day you filed the RWS in eZUS; without `granted_on` the RWS is pending |
| `granted_on` | the day aga recorded ZUS's grant |
| `sickness` | the decision on chorobowe: `exempt` (the budget pays it) or `due` (you pay it) |

An aga older than `applied_on` refuses books that carry it, as it reads the inputs strictly.

**The check.** `--check` reports on a month and records nothing; without a month it reports on
next month, the only one you can apply for now. It shows:

- the RWS window, the month before the holiday: open, to come or passed;
- the year's record: an RWS pending or a holiday granted, for this month or another (one a year);
- insurance two months before the holiday, from the ZUS status: none under ulga na start or with
  no status; a month before the first status is assumed insured, and it says so;
- an estimate of what the holiday takes off, the social contributions and Fundusz Pracy of the
  month's status (with the Mały ZUS Plus base), from the year's figures; never the health
  contribution, which stays due. Without the year's figures it says what is missing;
- what only you can check, each with where to find it (see When it is allowed);
- the command that records the RWS, when it fits, and a verdict: you can apply as far as the books
  show, to confirm, ruled out by the books, the window passed, an RWS pending, or granted.

**A pending RWS.** A record with `applied_on` and no `granted_on` changes nothing in the month: its
DRA, its PPE and `zus-dra` stay ordinary. `--applied` takes a day of the month before the holiday
(ZUS considers no other) that is not in the future; recording another day for it needs
`--reason`. `aga next` reminds you of each pending RWS, oldest first: where ZUS answers, from
the 1st of the next month the ordinary DRA by the usual deadline (until aga knows it is filed), a
doubt the books raise about insurance two months before, and ZUS's three answers as
alternatives, with `--reason` when the month is closed.

**A refusal.** `--cancel --reason` clears aga's record of a pending RWS; the month's DRA was
ordinary all along, so nothing needs correcting, even in a closed month. An RWS ZUS has not decided
yet is withdrawn in eZUS (Wycofanie wniosku), not by cancelling it in aga. A refusal is a decyzja
you can appeal; meanwhile the month stays ordinary, and a later reversal is a late grant.

**A late grant.** ZUS may answer after the month's DRA went out. The grant's own output says what
that DRA needs, by its state:

- not written yet: `zus-dra` writes it with the holiday;
- written by aga and not sent: write it again with `--replace`; if you sent it, record that with
  `--filed` first and then write the korekta;
- recorded as filed in an open month (`zus-dra --filed`): write the korekta with `zus-dra
  --validate`; closing the month records it;
- in a closed month: the grant needs `--reason`, then the korekta and `aga books period amend`;
- a closed month whose DRA was filed outside aga: correct it in eZUS, or write the korekta with
  `--identifier` (the next after the last one sent);
- books without a `zus` block: correct the DRA in eZUS.

The korekta sends the DRA and the holiday's two RCA again (see [ZUS DRA: the monthly
file](#zus-dra-the-monthly-file)).

**The overpayment.** After a grant, what you paid for the holiday month beyond what its DRA with
the holiday asks is an overpayment. aga counts it per fund, from the holiday's share: what was
paid less what the corrected DRA asks, never below zero and never more than the holiday takes
off. The corrected figures are a closed month's filed ones once they have the holiday, else aga's
own. Until aga knows the DRA with the holiday is filed (a korekta recorded by `period amend`, or
the DRA recorded as filed), it is shown as a preview. It is computed when shown and never stored:
in `period show` (closed months and the month before the books too, never in `--json`), after the
grant and after `period amend`, and as a line of `aga next`'s korekta step. ZUS applies it to
arrears and to the next contributions unless you ask for a refund (RZS-P in eZUS); your eZUS
balance shows what it did, and RD-3 lists it.

In that month's DRA:

| Part | |
|---|---|
| emerytalne, rentowe, wypadkowe | financed by the state budget (art. 16 ust. 4a) |
| chorobowe | as ZUS's decision says (`sickness`); the books alone would exempt it when you had it in the month the RWS is filed and in the month before it, and aga says when the decision differs |
| Fundusz Pracy and FS | waived (art. 32 ust. 2): none due, and the budget pays none either |
| health | due as usual |

The base is the one your status gives (pełny, preferencyjny or Mały ZUS Plus), never reduced for
part of a month. `period show` prints what was taken off, and `period/v1` adds
`"holiday": {"exempt": {...}}` with the same parts as `expected`. `zus-paid --as-expected`
records health only.

The waived amounts are tax-free income (art. 21 ust. 1 pkt 160 ustawy o PIT, applied to ryczałt
by art. 10 ustawy o zryczałtowanym podatku), so the register shows nothing for them. PPE and the
health bracket count only what you paid: the PPE of the month you pay the holiday's DRA deducts
half of its health and no social contributions.

**When it is allowed.** The RWS goes in on eZUS during the month before the holiday; ZUS considers
no other month. You must have been insured in emerytalne, rentowe and wypadkowe for at least a
day of the month before that, two months before the holiday. aga checks that against the ZUS
status: ulga na start has no social contributions, so a holiday is refused under it and in the
two months after it (with the ulga to 2026-08-31, 2026-11 is the earliest), and in the first
two months of a business that starts with the books (`business_start`). For months before the first ZUS status aga assumes you were
insured, with that status's sickness insurance, and `zus-holiday` says so. A record the books show
is not allowed is a `zus_holiday_not_allowed` problem that blocks closing its month; the DRA
stays in full until you cancel it.

aga cannot check the rest: the RWS asks you to declare it, and `--check` lists each with where to
find it:

- at most 10 persons insured, you included, two months before the holiday (eZUS: the insured on
  your payer account);
- revenue of at most 2 mln EUR in one of the two years before the year you file, or none in both,
  at NBP's euro rate of the last working day of the year before you file (your revenue registers
  of those years). The ryczałt limit converts at another rate, so being on ryczałt does not prove
  it;
- no business, in the year you file and the year before, for a former employer whose work you did
  as their employee in the year you started or the year before;
- de minimis aid of the last three years (300 000 EUR) that leaves room for the month's social
  contributions, counted from the certificates of the bodies that granted it, not from a SUDOP
  printout;
- the main PKD and any linked enterprises, which go on the form (CEIDG shows your PKD): PKD 2025
  codes, PKD 2007 only on an RWS filed by 31 December 2026; and the enterprise size, which you
  choose on the form.

ZUS's decision settles them.

**Records made before the decision.** Earlier versions of aga recorded the month and then asked
for the RWS, so a record with neither `applied_on` nor `granted_on` may predate the decision. It
still counts in the expected DRA, with chorobowe as the books show it. But aga writes no DRA file
from it until you confirm it once with ZUS's decision: `aga books zus-holiday 2026-12 --sickness
exempt` (or `due`).

**Changing it.** One record a year: another month, pending or granted, is refused until you cancel
the record with `--cancel --reason ...`. Changing a recorded decision needs `--reason`. If ZUS later
withdraws a grant, cancel the record with `--cancel --reason ...`, and the full DRA is due again.
In a closed month, recording or cancelling a holiday needs `--reason`, then a DRA korekta and
`aga books period amend` (see [Closed months](#closed-months)); a pending RWS cancelled there needs
neither.

### Paying the DRA

`zus-paid --as-expected` records the rest of the month's expected DRA without typing amounts:
everything when nothing is recorded yet, else what is still missing per part. aga writes the
amounts into the payment, so if the expected DRA changes later (an invoice imported late moves
the health bracket), the payment no longer matches and aga says so. In April the health due
includes the rozliczenie roczne surcharge of the previous year; an overpaid year is refunded or
credited and does not lower April's payment.

`aga next` leaves `--date` as `YYYY-MM-DD` for the day you paid, never the due date: ZUS counts
in the PPE of the month you paid it and in the health bracket of that year, so a late payment
recorded on the 20th would lower the wrong month.

A recorded payment that falls short of the expected DRA in any part (`zus_underpaid`) blocks
closing its month: pay and record the rest, or take a payment recorded wrong out with
`aga books unpay --zus` and record it again. A month with nothing recorded is not paid yet:
`period close` closes it and warns, as it warns about an overpaid part. Closed months are not
checked, so arrears paid after a close are just payments. Existing books with a short open month
get the problem on the next `books replay`, which also refreshes the derived files `books
verify` compares.

**A credit from an overpayment.** When ZUS settled part of a month's contributions from an
overpayment (a holiday granted late, or any month paid beyond its DRA), record that part with
`--credit`, dated the day ZUS applied it, the amounts per part as your eZUS balance shows them;
`--as-expected` then records what you paid in cash:

```bash
aga books zus-paid --date 2027-03-08 --for 2027-02 --credit --social 1803.48 --labour-fund 139.65 --health 0.00
aga books zus-paid --date 2027-03-08 --for 2027-02 --as-expected
```

A credit has a file of its own, `inputs/zus/<year>/<date>.credit.json` with `"credit": true`, so a
credit and a payment can share a day. It counts towards the month's dues, so it settles a
`zus_underpaid` like a payment, but no money was paid: it lowers neither the PPE nor the revenue
the health bracket and the rozliczenie roczne follow. The payment that became the overpayment
stays deducted in the month you made it (see [Open questions for your
accountant](#open-questions-for-your-accountant)). `--credit` refuses `--as-expected`, and more
than the overpayments the books show for the other months, over all funds, less the credits
already recorded; it checks that once, when you record it, so a holiday cancelled later leaves the
credit as it is. `period show` names the month's credits, computed when shown like the
overpayment, and `aga next`'s step to pay the rest of a month names `--credit` when another month
shows an overpayment. An aga older than `credit` refuses books that carry one.

**Two records on one day.** Arrears and the current month paid together are two records: the
day's first keeps the date's name, a further one for another month has the month in its name,
`inputs/zus/<year>/<date>_<YYYY-MM>.json` (a credit: `<date>_<YYYY-MM>.credit.json`). Both
count for their months and both are deducted in the month you paid. One date, month and kind
twice is refused, judged by the records loaded whatever their files are named: when you paid a
month twice in one day, take the record out and record the sum. An older aga reads such a file
and counts it the same way.

**A ZUS payment recorded wrong.** `books unpay --zus` takes it out, after showing it and asking
(`--yes` does not), with your reason in the git log; record it again with `zus-paid`:

```bash
aga books unpay --zus --date 2026-10-18 --reason "the health was mistyped"
aga books unpay --zus --date 2026-10-18 --for 2026-09 --reason "for the wrong month"   # the day has several
aga books unpay --zus --date 2027-03-08 --credit --reason "ZUS took it back"
```

`--for` is needed when the day has records for several months; aga lists them. A credit taken
out leaves the month short, which `zus_underpaid` then says. When the month the payment was for
is closed and the payment's own month is not, aga says that the closed month keeps what it was
closed with. A payment dated in a closed month changes that month's PPE (below).

### Closed months

A closed month's DRA is filed, so a change behind it that ZUS wants corrected is a
`closed_zus_changed` problem until you revert it, or file a DRA korekta and run
`aga books period amend YYYY-MM`. `books verify` lists it too. That covers:

- a ZUS status change: a hand-written record, an edited record, a register change that moves a
  Mały ZUS Plus base;
- a wakacje składkowe record added or cancelled;
- a rate or a parameter;
- the health mode;
- in the `previous-year` mode, the previous year's revenue, even when the bracket stays;
- the April rozliczenie roczne.

**Revenue found late in the `current-year` mode needs no DRA korekta.** ZUS counts it in the
next DRA of the year and in the rozliczenie roczne ("Zasady korygowania składki zdrowotnej
wykazanej w dokumentach miesięcznych i w rocznym rozliczeniu"). So:

- a closed month keeps the health contribution it was filed with, even when its bracket would
  move now;
- an amend for its PPE or VAT keeps the month's ZUS figures as filed;
- the next open month's bracket counts the revenue, and the rozliczenie roczne sums the monthly
  contributions as filed.

Revenue stays in its own year: a December invoice found in January counts in the year it
belongs to and its settlement, never in the next year's bracket.

**ZUS paid in a closed month.** The PPE deducts the ZUS paid in its month, so a payment dated in
a closed month, recorded late, taken out or edited, changes what that PPE filed. That is a
`closed_ppe_deductions_changed` problem, blocking like `closed_zus_changed`: it shows the old and
new social and health deductions, the base, the tax and the carry. Take the change back (a
payment recorded by mistake: `aga books unpay --zus`), or file the korekta of PPE and record it:

```bash
aga books period amend 2026-09 --reason "korekta of PPE filed"
```

The amend records the new deductions, and its snapshot has no such problem. A snapshot from an
aga that kept only the deducted half of the health contribution compares that half. `books
verify` lists the problem and still passes, as for `closed_zus_changed`; `aga next` gives the
amend command. aga takes the payment into its own month's PPE, a korekta; whether a deduction
missed there may be taken in a later month of the year instead is in [Open questions for your
accountant](#open-questions-for-your-accountant).

**The carry.** Deductions a month cannot use carry into the next month of the year, so an
amended month can change what the closed months after it carried in. A closed month whose carry
in differs from the month before's filed carry out is a `closed_ppe_carry_changed` problem, with
the same remedy: file the korekta of PPE and amend it. January carries nothing in; the books'
first month carries `opening.pit_carry`, and a changed `pit_carry` names it. The months along
the carry are amended earliest first: an amend waits while an earlier month of the year has a
deductions or carry change, or an invoice difference not yet amended, decided or not, and each
amend brings the next month's problem. An invoice correction with `--target original` that
moves the carry reaches the later months the same way.

**The previous-year health mode.** There the health basis of the year is last year's revenue
less the social contributions paid in it, so a social payment of last year recorded late or
taken out moves this year's filed DRAs too: `closed_zus_changed` on those months, beside the
PPE's problem in the month paid. Each amend clears its own: the month paid after the korekta of
PPE, each DRA month after its DRA korekta. In the `current-year` mode a moved bracket is left to
the next DRA, as above.

## Invoices

aga issues three kinds of invoice for services: to a business in another EU country, VAT reverse
charged (`np II`, `P_13_9`, "odwrotne obciążenie"); to a business outside the EU (`np I`,
`P_13_8`, see [Invoices to businesses outside the EU](#invoices-to-businesses-outside-the-eu)),
both in EUR or any other currency NBP publishes in table A; and in PLN to a business in Poland,
with Polish VAT (see [Invoices to Polish businesses](#invoices-to-polish-businesses)). `aga invoice`
keeps them by number, together with the invoices KSeF has for you:

```bash
# once: the books' credentials for KSeF (the token, or the certificate's owner, needs the
# permissions to issue and read invoices); a KSeF certificate instead of the token:
#   aga ksef config --cert ksef.crt --key ksef.key --key-password-file key-password.txt
aga ksef config --token "…"                         # trial books: --env test
# books next to another program that issues your invoices: KSeF access that only reads
#   aga ksef config --read-only --token "…"          # a token that may only read invoices

# once: you as the seller and your first client, from an invoice you issued before (inFakt's too)
aga invoice setup --from fv-2026-09.xml --client-id northwind
aga invoice profile set --phone 123456789 --issuer "Jan Kowalski"

# every month
aga invoice new --client northwind --price 5000            # the draft: number, dates, items
aga invoice print FV/2026/10/001 -o ~/preview.html  # PROJEKT / DRAFT copy, to check
aga invoice issue FV/2026/10/001                    # KSeF, UPO and the books, in one commit
aga invoice print FV/2026/10/001 -o ~/fv.html       # the client copy, print it to PDF
aga invoice fetch                                   # purchases and sales issued elsewhere
aga invoice list --todo                             # what waits for you
```

The records live under `invoices/`, beside the inputs: the replay never reads them, and booking
an invoice writes the inputs `books import` writes. Legal bytes stay in `documents/`, where
`books import` keeps them, so booking moves nothing.

### The profile, the clients and the numbers

- **Profile** (`invoices/profile.json`): your name, address, phone and e-mail (printed, and written
  to the XML as `DaneKontaktowe`), the name under the issuer's signature, the bank account, the
  payment term and the numbering pattern. The NIP is the one in `settings.json`.
  `invoice profile set` changes it; `invoice profile` shows it.
- **Clients** (`invoices/clients/<id>.json`): the buyer's name, its EU VAT ID (outside the EU its
  own tax ID or none, in Poland its NIP), its address and currency, its own payment term, the
  items its invoices start from, and a numbering pattern of its own when its invoices, or its
  corrections, are numbered differently. `invoice client add|set|list`; a template with several items
  is edited in the file and committed with `books replay`.
- **Numbers** follow the client's numbering pattern (`invoice client set <id> --numbering …`, `""`
  goes back), else the profile's, `FV/{yyyy}/{mm}/{nnn}` by default.

#### Numbering patterns

A pattern is text with placeholders in braces; `aga invoice numbering` lists them, with examples,
under the next number of each numbering you use:

| Placeholder | Is | Issued 2026-01-05 for December 2025 |
|---|---|---|
| `{yyyy}` `{yy}` | the year of the issue date | `2026`, `26` |
| `{mm}` `{m}` | its month, padded or not | `01`, `1` |
| `{dd}` `{d}` | its day, padded or not | `05`, `5` |
| `{yyyy:service}` `{yy:service}` `{mm:service}` `{m:service}` | the month the services end in | `2025`, `25`, `12`, `12` |
| `{n}` `{nnn}` | a counter, zero-padded to the number of `n` | `1`, `001` |

- A pattern needs a year (of the issue date or of the services), or its numbers would repeat
  every year. Each placeholder at most once.
- The counter is optional. It restarts per month when the pattern shows a month, else per year;
  `{nnn:year}` and `{nnn:month}` say it outright. Its year and month are the ones the number
  shows: the issue date's, else the service month's. The next value is the highest counter among
  the numbers this pattern writes in the records and the books' sales (inFakt's too) of the same
  year (and month), plus one; nothing is stored, so deleting a draft frees its number. Two
  clients with the same pattern share its counter: give a client's pattern a prefix of its own
  for a series of its own.
- Without a counter the number is made from the dates alone, such as a supplier id, the service
  month and the issue day: `123/{mm:service}{yyyy:service}/{d}` gives `123/122025/5`.
- Two placeholders whose digits vary in number (`{m}`, `{d}`, `{m:service}`, a counter) need something
  between them other than digits, or their numbers could not be read back: `{m}{d}` is refused,
  `{mm:service}{yyyy:service}` is fine.
- A number already used is refused: give another with `--number`. `--number` always wins.

The month of issue or of the work: they differ when you invoice after the month ends. December's
work invoiced on 2 January 2027 is `1/01/2027` with `{n}/{mm}/{yyyy}` and `1/12/2026` with
`{n}/{mm:service}/{yyyy:service}`. Take the year from the same date as the month: `{mm:service}`
with `{yyyy}` would give 12/2027.

#### The next number

`aga invoice numbering` shows the number the next invoice gets, as `invoice new` would give it,
without making a draft; it works under a read-only KSeF access too:

```
Next number of an invoice issued today (2026-12-31):
  4/2026          {n}/{yyyy}: northwind, uab-example
                  after 3/2026; one count, so whichever you draft first takes it
  123/122026/31   123/{mm:service}{yyyy:service}/{d}: acme, for 2026-12
                  made from the dates alone, without a count
  KOR/2/2026      KOR/{n}/{yyyy}: corrections, for every client
                  after KOR/1/2026
```

- There is a line for each numbering, not for each client: clients with the same pattern share its
  count. The profile's numbering is shown also when no client follows it yet (`new clients`).
- `no 2027 number like this in these books yet` means the count begins. If you have issued such an
  invoice, the books do not hold it: `aga invoice fetch` brings it, or `--number` gives the draft
  its number.
- `--issue-date 2027-01-02` shows the numbers of another day, `--period 2026-12` those for the
  services of another month.
- `invoice profile set` and `invoice client set` with `--numbering` or `--correction-numbering`
  end with the same line for the numbering they set. A new pattern begins its own count: numbers
  another pattern wrote are not counted.

#### Patterns in use elsewhere

inFakt's formats as patterns: `{n}/{mm}/{yyyy}` (nr faktury / miesiąc / rok), `{yyyy}/{mm}/{n}`,
`{mm}/{n}/{yyyy}`, `{n}/{yyyy}` (nr faktury w roku / rok), `{yyyy}/{n}`, and
`{n:year}/{mm}/{yyyy}` (nr faktury w roku / miesiąc / rok).

`invoice setup --from` and `invoice client add --from` compare the number of the earlier invoice
with the one aga would give it. When the pattern in force writes another, they show the pattern
that goes on with the invoice's numbering, what each placeholder is in its number, and the command
that sets it; nothing is changed until you run it:

```
Invoice 7/04/2026 is numbered another way: aga would number it FV/2026/04/001.
To go on with its numbering, run one of these:
  aga invoice profile set --numbering "{n}/{mm}/{yyyy}"            # for every client without a numbering of its own
  aga invoice client set northwind --numbering "{n}/{mm}/{yyyy}"   # for this client only
    {n}     7     the count, starting again every month
    {mm}    04    the month of issue
    {yyyy}  2026  the year of issue
If your numbers go on differently, use instead:
  --numbering "{n:year}/{mm}/{yyyy}"              # {n:year} the count, starting again every year
  --numbering "{n}/{mm:service}/{yyyy:service}"   # {mm:service} the month of the work (when the services end)
```

- **One number seldom settles the pattern.** The sales the books hold from the other program
  (booked, or brought by `invoice fetch`) decide where they can: a pattern has to write most of
  them, a count begun again in a later month is monthly, and one going on from month to month is
  yearly. What they leave open is listed as another reading.
- **What aga does not guess:** a number without a year, or with digits that are neither a date's
  nor clearly the counter (`001/092026/1`), gets the command with `"…"` to fill in. So does a
  number with the day next to what may be a count or the client's number (`123/122026/31`),
  unless your other invoices show which it is.
- **Corrections follow the invoices' numbering.** `--numbering`, of the profile or of a client,
  sets their pattern too: `KOR/{n}/{mm}/{yyyy}` for `{n}/{mm}/{yyyy}`, and `KOR/123/{mm}{yyyy}/{n}`
  for `123/{mm:service}{yyyy:service}/{d}`, with a count in place of the day, as two corrections
  may be issued on one day. Two things stop it: a pattern you gave them yourself with
  `--correction-numbering`, and corrections of the other program in the books that are numbered
  another way. aga then leaves the pattern as it is and shows the command that changes it.
- **Which command:** `invoice setup` shows both, for the profile and for the client it adds;
  `invoice client add` shows `invoice client set <id> --numbering`, or the profile's when none
  of the other program's sales in the books follows the profile's numbering and aga has issued none.
- **The count goes on only from invoices the books hold.** When the earlier invoice is not one of
  them and the next number depends on it, aga says so: run `invoice fetch` first, or give the first
  draft its number with `--number`.

### Drafts

`invoice new --client northwind` makes a draft from the profile and the client's template: issued today,
for the month after the client's latest invoice when that is this month or the last (else this
month), due after the payment term. `--price`, `--qty` (with `--item N` for an invoice with
several items), `--period`, `--issue-date`, `--due-date` and `--number` change it; `--rate`,
`--item-rate` and `--pit` are the booking choices of `books import`, kept in the record. A second
invoice for the same client and month needs `--again`. `--from draft.json` takes a one-off draft
(`schemas/examples/invoice-draft.json`) as it is.

A draft is never edited: `invoice new --replace FV/2026/10/001 --price 7480` makes it again, with
the seller, bank and buyer of today's profile and client and the old items, number and dates
unless the flags change them. When `--issue-date` or `--period` changes a date the number shows
(a pattern of the issue day, say), a number the pattern made follows the new dates ("Renumbered
from …"); a number typed with `--number` that the pattern does not write stays. `invoice delete`
drops it. Both work only before KSeF has the
invoice, or after KSeF rejected it.

### Issuing

`invoice issue FV/2026/10/001` checks everything before KSeF sees the invoice (the KSeF
credentials are for the books' NIP and production, the number is free, the rates resolve, the
service month is open), shows the invoice and asks (`--yes` not to), writes its FA(3) XML to
`documents/sales/<year>/`, validates it when xmllint is installed, sends it, waits for the KSeF
number, fetches the UPO and books it, all in one commit (`invoice: issue FV/2026/10/001 (KSeF …)`).
The entry date is the day of the issue; the revenue date is still the end of the service.

- **Sending twice is impossible.** The send is recorded beside the XML before every step that
  changes KSeF's state. If aga stops before its commit, every other command says to run
  `invoice issue` again, which continues where it stopped.
- **When the books lose the record of a send** (a plain `git revert` of the issue commit, lost
  files, a copy of the books without `documents/`), KSeF still has the invoice: it cannot be
  withdrawn, and reverting the books does not take it out of KSeF. `aga revert` keeps sends and
  never leaves this state (see [Undoing changes](#undoing-changes)). aga takes the invoice over
  instead of sending it again:
  - `invoice issue` asks KSeF before it sends. An invoice of the draft's number and issue date
    that aga wrote and that reads as the draft is taken over: KSeF's XML (the bytes once sent), a
    send record rebuilt from KSeF (`taken_over_at`; a UPO only when KSeF's 440 named the original
    session) and the booking, in one commit (`invoice: issue FV/2026/10/001 (KSeF …), taken over
    from KSeF`). When the books refuse the booking now (a closed month), it is committed not
    booked, and `invoice book` books it later.
  - One that differs from the draft, or a number another program used, is not sent: aga names
    what differs. Give the draft another number (`invoice new --replace FV/2026/10/001 --number
    …`) or delete it; then `invoice fetch` and `invoice book` bring KSeF's invoice back, and
    `invoice correct` changes it.
  - `invoice fetch` takes over a draft's invoice too, in a commit of its own, and puts back the
    documents of a booked invoice that lacks them when KSeF's bytes are the ones it was booked from
    (a closed month needs `--from`).
  - An invoice aga wrote with neither its draft nor its send record in the books is held by
    `fetch` until `invoice book` makes its draft again from KSeF's XML (with the client of its
    buyer's VAT ID; a correction from the state of its invoice before it) and books it. The new
    invoice after a correction to zero taken over this way cannot be booked into a closed month:
    the correction no longer names it.
- **Every outcome is committed.** An invoice KSeF is still checking (`pending`) or whose answer
  was lost (`unresolved`) is committed as it is: run `invoice issue` again later, with `--resend`
  for an unresolved one. A rejected one leaves its number unused in KSeF: fix the draft with
  `invoice new --replace` and issue it again. A booking that fails after KSeF accepted the invoice
  commits the documents and names `invoice book`.
- **Test and demo KSeF:** an invoice sent there is no legal invoice. `issue` and `fetch` talk to the
  books' environment; trial books (`aga ksef config --env test`) issue, fetch and book there,
  while books on `prod` refuse to book an invoice from those environments.
- `--no-book` stops after the send; `invoice book FV/2026/10/001` books it later.

### The client copy

`invoice print FV/2026/10/001 -o ~/fv.html` writes the copy as one A4 page of HTML in the layout of
an inFakt invoice, Polish and English: the KSeF number, the dates, buyer and seller with the
company stamp box, the bank account, the items with their VAT and gross columns, the totals per
rate, total due, paid and outstanding, the amount in words, the annotations, the KSeF verification
code and the signature boxes. Open it in a browser and print it to PDF. A draft is marked
PROJEKT / DRAFT without a QR code, an invoice KSeF is checking has OFFLINE under the code. The
copy comes from the XML, apart from what was paid (the books) and the issuer's name (the
profile); it is not kept in the books, so `-o` must point outside them.

### Corrections of issued invoices

An invoice in KSeF cannot be edited, cancelled or deleted, and the nota korygująca is gone (art.
106k uchylony): it changes only with a correction invoice (faktura korygująca, FA(3) `KOR`, art.
106j ustawy o VAT). `invoice correct` makes its draft for an invoice aga issued, KSeF accepted
and the books hold; `invoice print` and `invoice issue` take it as they take an invoice:

```bash
aga invoice correct FV/2026/10/001 --cause mistake --qty 150 --reason "150 h, not 160"
aga invoice correct FV/2026/10/001 --cause later --price 45 --reason "discount for the delay"
aga invoice correct FV/2026/10/001 --zero --reason "issued twice"
aga invoice correct FV/2026/10/001 --name "Development, contract 7/2026" --reason "the contract number"
aga invoice correct FV/2026/10/001 --buyer --reason "the client's new name"   # from invoice client set
aga invoice correct FV/2026/10/001 --period 2026-11 --reason "wrong month"   # zero + new
aga invoice print KOR/2026/11/001 -o ~/kor.html
aga invoice issue KOR/2026/11/001
```

- **Numbers** follow the client's `correction_numbering` (`invoice client set <id>
  --correction-numbering`, `""` goes back), else the profile's (`invoice profile set
  --correction-numbering`), `KOR/{yyyy}/{mm}/{nnn}` by default, with the placeholders of invoice
  numbers; `--number` wins. A change of `--numbering` changes it too, unless you set it yourself
  (see [Patterns in use elsewhere](#patterns-in-use-elsewhere)).
- **What the XML says:** every element is the state after the correction, the KOR's own number and
  issue date, the original's service period. `PrzyczynaKorekty` is `--reason`; `DaneFaKorygowanej`
  names the original by number, date and KSeF number; each changed item is written twice, the row
  before (`StanPrzed`) and the row after; `P_13_9` and `P_15` are the difference; `Platnosc` only
  when the correction raises the amount due. A correction starts from the invoice as its latest
  correction left it, and always names the original.
- **The cause** of a change of amounts is required: `--cause mistake` for an error on the invoice
  (`TypKorekty` 1), booked in the invoice's month; `--cause later` for a change agreed after the
  sale, such as a discount (`TypKorekty` 2), booked in the month of the correction's issue date.
  A change of text only (`--name`, `--buyer`) has no figures and no cause.
- **Zero + new:** a wrong service month (`--period`) or a buyer VAT ID or country changed in the
  client record (`--buyer`) cannot be corrected in place (the buyer's identifier never is,
  `Podmiot2K`): `invoice correct` makes a correction to zero and the new invoice for the right
  month or buyer, numbered by the client's pattern, and `invoice issue` of the correction sends the
  new invoice once KSeF accepted the correction and aga booked it. A new invoice for a closed
  month is booked into it, with the correction.
- **One at a time:** a second correction waits until the first is issued; `--replace KOR/…` makes a
  correction draft, or one KSeF rejected, again; `invoice delete KOR/…` deletes it with its new
  invoice draft. Invoices issued elsewhere, and invoices booked under kasowy PIT, are corrected
  elsewhere.

In the books a correction is a document of its own, `sale-correction/v1`: the net amount of
each changed item before and after, at the ryczałt rates the items were booked at, converted at
the original's NBP rate (art. 31b ust. 1 ustawy o VAT), rounded once:

| Cause | The original's month | Register line | JPK_V7M row, VAT-UE |
|---|---|---|---|
| mistake | open | in that month, on the original's revenue date | that month |
| mistake | closed | written by `period amend` of that month, after the korekta | korekta of that month |
| later | any | in the month of the correction, on its issue date | that month |

The register line and the JPK_V7M row carry the correction's own number and KSeF number
(`corrects` names the original). A mistake in a closed month decides its own korekta, target
original: the first open month lists PPE, JPK_V7M and VAT-UE/K (never the month's ZUS DRA: see
[Closed months](#closed-months)), `aga next` asks to file them and `period amend` writes the line; any other change of
the same invoice still needs `books correct`. The original's corrected total is what is owed:
`invoice list` shows a sale paid more than a decrease left of it as overpaid, with what is owed
back (refunds are settled outside aga), and an exchange difference stays as it was realized,
since a payment counts against the total of the corrections issued by its day.

### Invoices to Polish businesses

A client with a NIP is a business in Poland, invoiced in PLN (or in another currency, see [Polish
businesses in another currency](#polish-businesses-in-another-currency)) with Polish VAT on every
line, or, while you are exempt from VAT under art. 113, with none ("zw", see [VAT exemption
(art. 113)](#vat-exemption-art-113)):

```bash
# once: the account PLN invoices are paid to, beside the one for EUR invoices
aga invoice profile set --currency PLN --bank-account "PL27 1140 2004 0000 3002 0135 5387"
# the client, from the MF white list (wykaz podatników VAT): its name, address and VAT status
aga invoice client add --nip 5260250274 --id acme \
    --item-name "Usługi programistyczne" --item-price 12000 --item-vat-rate 23
aga invoice new --client acme
aga invoice issue FV/2026/11/001
```

- **The client.** `invoice client add --nip` asks the white list for the day, shows the name, the
  address and the status it finds, and asks before writing them (`--yes` does not ask); the flags
  give what the register does not list, or the whole client when the register does not answer or
  the NIP is not on it. An address without a Polish postcode needs `--seat PL`: the buyer is seated
  in Poland, or the service is for its fixed establishment here; a foreign company with a Polish
  NIP is added by its EU VAT ID instead and invoiced reverse charge. Each item has its rate
  (`--item-vat-rate 23`, `8` or `5`) and `--item-annex-15` for a service listed in annex 15 to the
  VAT act. A client keeps its NIP: a buyer under another NIP is another client.
- **The account.** The profile keeps an account per currency: the one for EUR invoices, and
  `--currency PLN` for PLN invoices, never one for the other. `invoice profile set` asks the white
  list whether the PLN account is on your entry and warns when it is not: a Polish buyer paying more
  than 15,000 PLN to an unlisted account loses the cost deduction and shares the liability for the
  VAT. The common case is a sole trader's private account, reported as the business account in
  CEIDG or on NIP-8. It is a warning, never a refusal.
- **The draft.** `invoice new` writes each line's rate, the VAT per rate (the rate's nets summed,
  then rounded once, as `P_13_x`/`P_14_x` print it), the gross (`P_15`) and the gross as the amount
  due. "mechanizm podzielonej płatności" (`P_18A`) goes on an invoice whose gross is above 15,000
  PLN with a line in annex 15; "metoda kasowa" (`P_16`) follows the books' VAT method of the month
  the services end, not the profile's `cash_accounting`, which is for EU invoices only. Both are
  printed in Polish whatever the copy's language. An invoice issued more than 60 days before its
  services end is warned of (art. 106i ust. 7).
- **The issue.** `invoice issue` refuses a draft whose "metoda kasowa" no longer follows the
  settings (make it again with `invoice new --replace`), asks the white list about the buyer for
  the day its services end (for the issue day when they end later) and whether the invoice's
  account is on your entry, shows both answers and stores them in the invoice's record
  (`white_list`). A buyer that is not an active VAT payer, or an unlisted account, is warned of; a
  lookup the register does not answer is stored as not checked and never stops the send.
- **The buyer's status.** When the invoice is booked, an answer for the service-end day becomes
  the books' buyer status (`inputs/sales/<year>/<number>.buyer-status.json`). The cash method needs
  it: the VAT of an unpaid invoice to a buyer that is not an active VAT payer is due on day 180
  (see [Rules aga assumes](#rules-aga-assumes)), and a buyer without a recorded status is treated so.
  `aga books buyer-status <number>` records it later, for an invoice issued before its services
  ended, taken over from KSeF, imported, or whose lookup the register did not answer; `aga next`
  asks for it once the services have ended.
- **Corrections.** `invoice correct --vat-rate 8` corrects a wrong rate; the correction prints
  the rows before and after with their rates, the net and VAT differences per rate and the gross
  difference. Once its VAT is booked, a correction that lowers the base and the VAT is a decrease
  in its own month whatever its cause (`TypKorekty` 2); one that raises them follows its cause, a
  mistake in the original's month (1) and a later change in the correction's (2); one that raises
  the one and lowers the other is refused: issue two. Before any of the invoice's VAT is booked a
  correction changes its figures and makes no row of its own (no `TypKorekty`). After part of it
  was taxed, by a payment before the services ended or under the cash method by any payment or day
  180, aga does not correct its amounts yet. A new NIP is a correction to zero and a new invoice.
- **What aga sends to MF.** The white list is asked for the buyer's NIP with a day, and for your
  NIP with your account and a day; nothing else, and the program names itself only as aga. The
  register keeps the request's id, which aga stores as the proof of the answer.

`fa draft`, `fa xml` and `ksef send` stay for EU invoices: a Polish invoice is made with
`invoice new` and sent with `invoice issue` (`ksef send` still finishes a send `invoice issue`
started). A Polish invoice issued in another program is booked from the XML KSeF has (see
[Invoices KSeF has for you](#invoices-ksef-has-for-you)).

A domestic invoice whose "metoda kasowa" (`P_16`) disagrees with the books' settings of the month
its services end (before the books, with `vat_cash_since`), an invoice from another program or one of aga's issued before a settings edit,
is a note, not a problem: the VAT follows the settings, and the note says both ways out (fix
`vat_method` if the settings are wrong; if the invoice is, its buyer may deduct the VAT at the
wrong time, and the program that issued it corrects it). It shows in the booking preview,
`period show` (under NOTES) and the month's close step, which is the last place it is said: a
closed month carries it only beside a VAT difference of that sale.

### Polish businesses in another currency

A Polish client may be invoiced in EUR, or in any currency on NBP's table A, with its VAT still Polish
and in PLN beside it, as art. 106e ust. 11 asks:

```bash
aga invoice client add --nip 5260250274 --id acme-eur --currency EUR --vat-in-pln \
    --item-name "Usługi programistyczne" --item-price 3000 --item-vat-rate 23
aga invoice new --client acme-eur
aga invoice issue FV/2026/10/002
aga books pay FV/2026/10/002 --date 2026-11-10 --amount 3000       # the net in EUR
aga books pay FV/2026/10/002 --date 2026-11-12 --vat-pln 2937.12   # the VAT in PLN
```

- **Where the VAT is paid.** A Polish client in another currency says it once, when it is added:
  `--vat-in-pln`, its VAT payable in PLN to your PLN account, which the invoice prints beside the
  account in the currency (described "VAT w PLN"), or `--no-vat-in-pln`, the whole gross in the
  currency. Split payment (`P_18A`) always makes the VAT payable in PLN, and needs a PLN business
  account with a VAT account attached: a sole trader's private account cannot take one.
- **The rate.** One rate per invoice: NBP's table A, the last before the earlier of the issue date
  and the first tax point (art. 31a ust. 1 and 2). On accrual an invoice issued after its services
  end takes the rate before their end, one issued earlier the rate before its issue date; under the
  cash method always the rate before the issue date, as its tax points are payments after it.
  `invoice new` asks NBP for the rate and refuses a draft whose rate is not published yet, or when
  NBP does not answer. PIT keeps its own rate (art. 11a: before the revenue date, or before each
  payment under kasowy PIT), so one invoice can have two. The ECB's rate and art. 31a ust. 2a (the
  income-tax rules for VAT) are lawful and not offered.
- **The VAT in PLN.** `P_14_xW` is the VAT in the currency × the rate, rounded; the JPK's base is
  the net × the rate. Split payment (an annex 15 line, the gross above 15,000 PLN) takes the gross
  at the same rate (art. 108a ust. 1a). A currency whose NBP rate has more than six decimals (IDR)
  is not issued: FA(3)'s `KursWaluty` holds six.
- **The send day.** KSeF takes an invoice as issued on the day it is sent (art. 106na ust. 1). When
  the rule with that day as the issue date gives another rate than the draft's, `invoice issue`
  refuses and names `invoice new --replace … --issue-date <today>`; a weekend between, or an invoice
  issued after its services end on accrual, makes no difference. A correction is never refused for
  it.
- **Payments.** In the currency with `books pay --amount`, the VAT in PLN with `books pay
  --vat-pln`, up to the VAT in PLN still unpaid. Under the cash method each payment taxes its share
  of the gross, a payment in PLN the share its VAT in PLN pays, whatever the client said. PIT counts
  each payment's net. With the VAT payable in PLN a payment in the currency is net first: two
  instalments of 615 EUR on a 1,230 EUR invoice paid wholly in EUR are 615 and 385 of net, where a
  share of each would be 500 and 500, and what is beyond the net is VAT paid in the currency, which
  aga notes. Without it each payment's net is its share of what is still payable in the currency,
  so a later payment of the VAT in PLN splits the earlier payments again; when one of them is in a
  closed month, aga asks for a decision (`books correct`, see [Corrections](#corrections)). A
  payment before the issue date under the cash method is not booked, and a payment of the whole
  gross in PLN is not either.
- **Corrections.** At the corrected invoice's rate (art. 31b ust. 1): each rate's VAT in PLN after
  it less the one printed before, so a correction to zero leaves nothing. A correction of the rate
  alone is not issued.
- **Issued elsewhere.** `KursWaluty` may be missing, or on some lines only; the lines that carry it
  must agree. A printed rate that is not NBP's for the rule's date (judged by the invoice's own
  "metoda kasowa"), one that does not give the printed VAT in PLN, or none at all, is booked as
  printed with a note: the VAT in PLN is the figure the invoice must carry, and the base follows from
  it then. The XML cannot say whether the VAT is payable in PLN: `invoice book <id> --vat-in-pln`
  says it.

### Invoices to businesses outside the EU

A service to a business outside the EU (the UK and Northern Ireland, XI, included) is taxed where
the buyer is (art. 28b), like one to an EU business, but it is not an art. 100 ust. 1 pkt 4
service: its invoice is `np I`, and it goes in JPK_V7M's `K_11` only, never in `K_12` or VAT-UE.

```bash
aga invoice profile set --currency USD --bank-account "PL27 1140 2004 0000 3002 0135 5387"   # the account for USD invoices
aga invoice client add --name "Example Inc." --country US --tax-id 12-3456789 --currency USD \
  --address-line1 "1 Market Street" --address-line2 "San Francisco, CA 94105" \
  --item-name "Software development services" --item-price 9000
aga invoice new --client example-inc
aga invoice issue FV/2026/10/001
```

- **The buyer** has its own tax ID as its invoices print it (`--tax-id`, FA(3) `KodKraju` and
  `NrID`), or none (`BrakID`): the JPK row then says `BRAK`. It has no EU VAT ID; one by mistake
  is refused. aga takes it to be a business on your word.
- **The currency** is any code NBP publishes in table A: `invoice client add`, `client set
  --currency` and `invoice new` ask NBP's table A, and only warn when NBP does not answer; XDR is
  refused. NBP's rate is the only rule aga offers (art. 31a also allows the ECB's), and table B
  currencies are out. A currency NBP no longer publishes (BGN since Bulgaria joined the euro)
  still replays from the rates the books stored. Rates keep every decimal NBP gives (a JPY or IDR
  rate has 6 or 8); amounts keep 2.
- **"Odwrotne obciążenie"** (`P_18`) is 1 on every np I invoice aga issues, as on np II: whether
  the buyer settles the tax is its country's law (a question for your accountant).
- **The books**: the sale's row has `K_11`, its net in PLN, and `K_12` 0, marked `np: "I"` in the
  month's snapshot; `P_11` counts it, `P_12` does not. Its month is the one the service is
  completed, also on the cash method: art. 109 ust. 3a applies art. 19a ust. 1-3 and 8 to every
  art. 28b service, not art. 21. The close step of a month with np I sales says how many, and names
  VAT-UE only when the month has one to file.
- **Sales issued elsewhere** with `P_13_8` are booked as np I, also to a buyer with an EU VAT ID
  when the invoice says np I; `P_18` may be 1 or 2, as printed. An XI or Greek VAT number, a Polish
  NIP, and np II (`P_13_9`) to a buyer without an EU VAT ID are refused.
- **A JSON input** (`sale-invoice/v1`) writes the buyer's `tax_id`, and `np` only when it differs
  from what the buyer's country gives: np II in another EU member state, np I elsewhere. A buyer
  outside the EU stored with a `vat_id`, as books kept before, is np I, its `vat_id` read as its tax
  number: a closed month that filed it in K_12 shows the change, a JPK korekta only, as VAT-UE could
  never list it.
- **Not yet**: invoices to buyers in Greece, to consumers, and np I to an EU business (art. 28e and
  similar) from aga.

### Invoices KSeF has for you

`invoice fetch` asks KSeF for the invoices of your NIP it accepted from the first open month to
today (`--from`, `--to`), by the date it assigned their number, which for a purchase is also the
date you received it (art. 106na ust. 3):

- **Purchases** are downloaded, their XML checked against the hash KSeF gives, into
  `documents/purchases/` with a record. `invoice book` without an id walks through the purchases
  that wait, oldest first by the day KSeF received them: each is shown as it would be booked as a
  Polish purchase (see [Polish purchases](#polish-purchases-input-vat)) and asked about, each one
  booked or skipped is a commit of its own, and the books' problems are listed once, at the end,
  with what is left. `invoice book <id>` decides one. The preview numbers the lines, each with its
  deduction and fixed-asset mark and where they came from, the hints under them, and the closed
  months the booking would change. The answers: `y` books it, `s` skips it (aga asks the reason),
  `N` or an empty line leaves it waiting, `q` stops the walk; changes such as
  `1=half 2=none 3=asset 4=noasset in=2026-12` (`in=earliest` for the first possible month) change
  the lines and show the purchase again. The answers are the same in every output language:
  Polish output names them too (`y`, `s`, `N`, `q`), and a yes/no question asks `[y/N]`, where
  only `y` or `yes` is yes. For one purchase the same changes are flags,
  `--line N=full|half|none|asset|noasset`, `--fixed-asset N`, `--deduct-in YYYY-MM|earliest`, and
  `--yes` books it as shown; the walk takes neither, and piped answers drive it. The end of input
  leaves the purchase and ends the walk. Advance and settlement invoices, the margin scheme and
  rates the books do not take (0 WDT, 0 EX, oo, np I, np II) cannot be booked: the walk names
  each with its command and goes on, and `invoice skip <id> --reason …` leaves one out.
- **A purchase in the books** is found by its id or its KSeF number, so one booked from another
  document (a correction imported with its lines split) counts. `invoice book` refuses it, naming
  `--replace`. `invoice book <id> --replace --reason …` books it again from its XML, starting
  from the choices and `deduct_in` it was booked with; its payments stay. Only a booking made from
  that XML (its `source.sha256`) is booked again this way; another one changes with
  `books import-purchase --replace`. The preview marks what changes (`was deducted in full`),
  lists the closed months it changes, and names the booked corrections of the purchase, which
  keep their own choices. `invoice skip <id> --replace --reason …` takes a purchase out of the
  books: its booking and the payments recorded for it with `books pay` (matched by supplier and
  number) are listed, then removed in one commit with the skip; its XML and record stay. It is
  refused while a booked correction refers to the purchase. `invoice skip <id> --undo` takes a
  skip back, so the purchase waits again; it does not bring a booking or payments back:
  `aga revert <change>` of the skip does, and `--undo` names that change.
- **Sales issued elsewhere** (inFakt) are downloaded the same way, their XML checked against the
  hash KSeF gives, into `documents/sales/` by the year their services end (the record, by the year
  of issue, keeps that date and the hash). `invoice book <number>` books one as `books import`
  books an invoice, with the same `--rate`, `--item-rate`, `--entered-on` and `--pit`, and the
  KSeF number from the record; the preview shows a line booked as 1 × its net amount (a discount,
  another program's rounding, or a price with more than 2 decimals), the elements the books
  leave out that carry information (a note, a footer, a payment marked as made: payments still
  come from `books pay`), and a metoda kasowa (P_16) the invoice profile does not share. A sale
  recorded by an earlier fetch without its XML gets it on the next run.
- **A Polish sale issued elsewhere** is one whose amounts are per Polish rate (`P_13_1` to
  `P_13_3`): its lines at 23, 8 or 5%, the buyer by its NIP, each rate's net and VAT as printed
  (the VAT within a grosz per line of the rate's net times the rate, as other programs may sum the
  lines' VAT), the gross, "metoda kasowa" and "mechanizm podzielonej płatności" as printed. The
  fetch line and `invoice list` give its gross. The preview says its annotations, a metoda kasowa
  that disagrees with the books' settings (above), a split payment that does not fit its annex 15
  lines and gross, and that aga books it as a service (an annex 15 line lists mostly goods). No
  white list is asked: under the cash method `aga next` asks for `books buyer-status` once its
  services have ended.
- **What aga does not book from the XML** it says, naming each element, and points to the PDF
  (`books import fv.json --ksef-number …`) or `invoice skip`: a correction, an advance or a
  settlement, amounts other than np II services or Polish VAT at 23, 8 or 5% (0%, `zw`, the
  domestic reverse charge `oo`), on an np II sale a buyer without an EU VAT ID (or in Poland,
  Greece or XI) and split payment, on a Polish sale a buyer without a NIP, a JST or VAT group
  (`GV`) buyer, a price from the gross (`P_9B`, `P_11A`) and a currency other than PLN, an
  exemption, the margin scheme, an additional buyer (`Podmiot3`, role 4).
- **A sale the books cannot hold** has `invoice skip` as its only way, from the XML or a JSON: np
  II to a buyer identified by a Polish NIP, Polish VAT to a buyer identified by an EU VAT ID (a
  fixed establishment), a NIP buyer with an address abroad, a line with a CN code (goods). aga
  says that its JPK, PIT and JPK_EWP figures of the month will miss the sale, to be filed from
  other bookkeeping or added there by hand, and the month's close step says it again once the
  sale is skipped. A GTU code, a procedure (`Procedura`) or TP is refused too: the books
  carry no JPK_V7M markers, so the PDF route loses them the same way; book such a sale from its
  PDF, and file that month's JPK_V7M from another program: `books jpk-v7m` refuses a month with
  such a sale. Every element of FA(3) is read, refused
  or left out by a label (`internal/fa3/sale_paths.go`), so nothing is dropped unseen.
- **A send of `ksef send`** (`fa xml`, `ksef send`) that `fetch` sees before `books import fv.xml`
  is not a sale issued elsewhere: aga wrote it (its `SystemInfo`). `fetch` holds it and names both
  ways: `books import <its XML>`, which brings its KSeF record and UPO, or, when those are lost,
  `invoice book`, which takes it over (see [Issuing](#issuing)).
- **Fixing one:** a sale booked from its KSeF XML is not replaced (`--replace`) nor its KSeF number
  set by hand; it changes only by a correction, which aga does not book for invoices issued
  elsewhere. Its booking choices change with `books set-rate`, `set-pit` and `set-entered`.
- Invoices the books or the records know are skipped, so `fetch` can run any time. When KSeF asks
  to slow down (HTTP 429), what came in is committed and the next run fetches the rest.

**A Polish invoice outside KSeF.** KSeF is mandatory from 1 February 2026 for taxpayers whose 2024
sales were above 200 mln zł and from 1 April 2026 for the rest; until the end of 2026 an invoice
may stay outside it while the gross of such invoices in a month is at most 10,000 zł (the right is
lost from the invoice that crosses it). An invoice issued before the books' first invoice in KSeF
is booked from a sale-invoice/v1 JSON you write (`books import`): the buyer with `country` "PL"
and its `nip`, no `vat_id`; each item's `vat_rate` ("23", "8" or "5") and `annex_15` when
marked; `vat`, one `{rate, net, vat}` per rate as printed; `gross_total`; `vat_treatment`
"domestic"; `cash_method` and `split_payment` when the invoice says "metoda kasowa" and
"mechanizm podzielonej płatności"; the currency PLN. From the date of the books' first KSeF
invoice every sale needs a KSeF number before its month closes, and `books import` warns at once
when one has none; a Polish invoice issued outside KSeF from that date is not in phase 1.

`invoice list` (`--todo`, `--sales`, `--purchases`, `--month`, `--year`, `--format json|csv`) shows
every invoice of the records and the books with its state and the command that takes it further;
`invoice show <number|id>` one of them with its documents and payments. `aga next` lists the
same to-dos.

### Books next to another program: read-only KSeF access

Books kept next to the program that issues your invoices today (inFakt, another program, or an
accountant's), to compare aga's figures with what was filed before you rely on them, take KSeF
access that only reads:

```bash
aga ksef config --read-only --token "…"     # a token that may only read invoices
aga ksef config --read-only                 # the access already stored, marked read-only
aga ksef config --token "…"                 # the switch: a token that can issue turns issuing on
```

- **What it refuses:** `invoice new` (`--replace` too), `invoice correct`, `invoice issue`
  (`--resend` too) and `ksef send` refuse before doing anything, naming `ksef config --token` (or
  `--cert --key`) as the way to start issuing. `aga next` offers `invoice fetch` and `invoice
  book` in place of drafts, sends and the first invoice, and marks its KSeF line read-only.
- **What still works:** `invoice fetch`, `invoice book`, `invoice skip`, `invoice list`, `show` and
  `print`, `invoice setup` and `invoice client` (to have the profile ready for the switch),
  `invoice compare`, `ksef list` and `ksef show`, and every `books` command.
- **The token:** one with only the permission to read invoices (`InvoiceRead`), made in the
  Aplikacja Podatnika KSeF, is enough; KSeF then refuses a send itself, with HTTP 403 when the
  send opens its session (`POST /sessions/online`), so nothing is sent even if aga had a bug.
  Checked against the KSeF test environment on 2026-11-09: such a token queries and downloads
  sales and purchases, and a send gets 403.
- **The setting** is `"read_only": true` in the `ksef` block of `config.json`, committed as its own
  change (`config: ksef prod read-only`). `--env` keeps it. Storing a token or certificate without
  `--read-only` turns issuing on again (`config: ksef prod issuing`), as does `--read-only=false`;
  the output says so each time. Under read-only, the warning that the certificate expires names
  `--read-only` with the new certificate.
- **When it is refused:** without stored credentials (store the token with it), and while the books
  hold an invoice aga drafted and has not finished sending: a draft, a send pending or unresolved,
  or one accepted without its UPO. Finish each with `invoice issue` or delete the draft first.

Each invoice the other program issued compares with the one aga would issue for the same sale,
once invoicing is set up from one of its invoices (`invoice setup --from documents/sales/…xml
--numbering …`, with the other program's numbering): `aga invoice compare <number|id>` makes aga's
FA(3) in memory, from the invoice's issue date, the month its services end and the quantities and
net prices of its lines (as many as the client's template has), with the profile and the client of
its buyer, numbered as if the invoices issued after it were not there yet (a number another invoice
holds is said), and lists the elements whose values differ, those only the other invoice has and
those only aga's has. An amount or a date written otherwise (8000 and 8000.00) is no difference,
only dimmed; when and by which program each XML was made is left out. It writes nothing, and refuses
aga's own invoices and corrections.

Each month's files compare with the other program's: `books jpk-v7m`, `books vat-ue` and `books
jpk-ewp` with `--compare` (see their sections), `books zus-dra --html --compare` (see [Seeing the
form, and comparing](#seeing-the-form-and-comparing)). Close a month in aga only when it matches
what was filed: it then closes as filed by hand, since the other program filed it.

### The clients' invoices in aga next

With an invoice profile, `aga next` asks for the invoice each client is due for, from the
client's latest invoice in the records, the books or KSeF (matched by client id or VAT ID):

- a client invoiced for September is due for October from the last 7 days of October
  (25–31 October) to the end of November; after 15 November, the invoicing deadline of art. 106i
  ust. 1, the step says the invoice is late. After November `aga next` takes the client as
  paused and stops asking, until its next invoice
- a client with no invoice yet is due at once
- a draft, a send or a rejected invoice for the month counts as its invoice: "Issue the drafts" or
  "Finish the sends to KSeF" takes over
- a sale issued elsewhere that KSeF has (fetched, not skipped) and dated from the month's last 7
  days on covers the month; a client whose only invoice is such a sale is not due until you book
  it, which gives the month

The step suggests `invoice new --client <id>` (its default period is that month), then `invoice
issue`, or `invoice book` (or `books import` from its PDF) for an invoice issued elsewhere.

### What keeps a month from closing

`period close` refuses a month while a sale aga issued for it is still with KSeF (sending,
pending, unresolved) or accepted there and not in the books, and while a sale issued elsewhere,
issued by the 15th of the next month (the invoicing deadline of art. 106i ust. 1), is neither
booked nor skipped. Purchases never block a close: a deduction may come up to three months later.
`books verify` also checks the records: each send's journal against its XML, each fetched
purchase and sale against the hash its record keeps, and no document without an invoice. A sale
booked from the XML fetch stored has no KSeF record of a send: its XML must be the one KSeF gave
and the one the books took, filed by the year its services end, and aga must still read it.

### Issuing without records: fa and ksef send

The steps `invoice issue` takes are commands of their own, for invoices you keep outside the
books. Each reads files and writes files:

```bash
aga fa draft --from fv-2026-09.xml --number FV/2026/10/001 --issue-date 2026-10-31 --period 2026-10 -o fv-2026-10.json
aga fa xml fv-2026-10.json -o fv-2026-10.xml --validate
aga ksef send fv-2026-10.xml
aga fa view fv-2026-10.xml | scripts/render-invoice.py - -o fv-2026-10.html
aga books import fv-2026-10.xml
```

The draft (`schemas/examples/invoice-draft.json` is a complete one) has no net total: the XML
carries the sum of the items. `fa draft` never marks the new invoice "metoda kasowa": the cash
method does not cover services taxed in the buyer's country (see
[Rules aga assumes](#rules-aga-assumes)); set `cash_accounting` by hand if your accountant
says otherwise.

- **The XML is the invoice.** `fa xml` never overwrites a file, because writing it again gives
  other bytes. Everything later works from the exact bytes and their SHA-256: the send, the QR
  code, the books.
- **Sending twice is impossible.** `ksef send` writes `fv-2026-10.ksef.json` next to the XML before
  every step that changes KSeF's state. Running it again continues where it stopped (waiting for
  KSeF, closing the session, fetching the UPO) or shows the result. When the connection broke and
  aga cannot tell whether KSeF got the invoice, the record says `unresolved`; run the command
  later, or `--resend`. KSeF rejects a second invoice with the same number (440), and aga then
  records the original if it is the same XML. The takeover of [Issuing](#issuing) is for the
  invoices of the books: on a 440 of other bytes, `ksef send` still says to give the invoice a new
  number.
- **Numbers:** give each invoice a number no other invoice of yours used in KSeF, inFakt's
  included.
- **The client copy:** `fa view` refuses an invoice without a KSeF number unless `--pending`
  (OFFLINE under the QR code, as KSeF prescribes while it checks) or `--draft` (a preview marked
  PROJEKT / DRAFT, no QR code).
- **Booking:** `books import fv.xml` reads the invoice aga wrote from the XML and the KSeF number
  from the record next to it, and stores the XML, the record and the UPO under `documents/`. It refuses an
  invoice KSeF has not accepted, one whose XML changed after sending, and, in books on `prod`, one
  sent to the test or demo environment (trial books take it). An invoice issued through KSeF
  cannot be replaced with `--replace` (it changes only with a correction invoice: `invoice correct`)
  and its KSeF number cannot be changed with `set-ksef`; a PDF-imported invoice can be replaced by
  its FA(3) XML. An XML another program wrote is booked with `invoice fetch` and `invoice book`,
  and `books import` of it says so. `ksef send` refuses a correction invoice: aga sends those with `invoice issue`. `books verify` checks the documents against the books.
- **Tokens after 2026:** KSeF tokens go on after 2026, for a limited time (Dz.U. 2026 poz. 1771): one
  made before 1 January 2027 works until 30 November 2027, one of the same kind made from 1 January
  to 30 September 2027 for 90 days, and a token of the new kind for the time you choose, at most 365
  days (90 when you choose none). aga does not know when a token ends. A KSeF certificate lasts
  longer, and aga logs in with either: request an Authentication certificate in the KSeF taxpayer
  application (Moduł Certyfikatów i Uprawnień), download its `.crt` and `.key`, and store them
  with `aga ksef config --cert --key --key-password-file` in the books; the stored token stays.
  The certificate is valid for at most 2 years; `ksef send` warns, and `aga next` asks to renew
  it, 30 days before it expires.

## A month, step by step

For September's work, invoiced on 6 October:

```bash
# 1. issue the invoice through aga, which books it (see Invoices),
#    or issue it elsewhere and book it from the XML KSeF has, or from your parsed PDF
#    (add --item-rate N=RATE for an item not at your usual rate)
aga invoice new --client northwind --period 2026-09 --price 5000
aga invoice issue FV/2026/10/001
aga invoice fetch
aga invoice book 001/092026/1
parse-invoice FV_2026_09_001.pdf > fv.json
aga books import fv.json --ksef-number 5555555555-20261006-0A1B2C3D4E5F-01

#    and book the purchases KSeF has for you (the same fetch brought them)
aga invoice book biuro-rachunkowe-sp-z-o-o--FV-0412-09-2026

# 2. fetch the NBP rates the books now need
aga books fx-fetch

# 3. record ZUS when you pay it, and the client's payment when it arrives
#    (the payment also produces the exchange difference for that month;
#    run fx-fetch again for its rate, which also stores the difference)
aga books zus-paid --date 2026-10-18 --for 2026-09 --as-expected   # or --social … --labour-fund … --health …
aga books pay FV/2026/09/001 --date 2026-10-14 --amount 5000

# 4. read the figures and file: PPE and DRA by the 20th, JPK_V7M and VAT-UE by the 25th
aga books period show 2026-09
aga books period show 2026-09 --json > 2026-09.json   # for a transformer
aga books jpk-v7m 2026-09 --validate                  # the JPK_V7M to upload in Klient JPK WEB
aga books vat-ue 2026-09 --validate                   # the VAT-UE to upload in e-Deklaracje
aga books zus-dra 2026-09 --validate                  # the DRA to import in ePłatnik

# 5. after filing, close the month, which records the JPK_V7M, the VAT-UE and the DRA as filed
aga books period close 2026-09
```

- **Reading from stdin:** `import -` reads the invoice from stdin and needs `--yes`, because
  stdin is then not free for the confirmation prompt.
- **Before KSeF:** an invoice issued before your first invoice with a KSeF number needs none (see
  [Rules aga assumes](#rules-aga-assumes)).
- **Re-importing:** importing the same document again (same `source.sha256`) does nothing.
- **KSeF number later:** `set-ksef` adds the number when you get it after the import.

`period show` lists anything still missing, such as a rate, the yearly parameters or a KSeF
number. A month can close only after it ends and when nothing is missing, and months close in order.

**Filing quarterly.** In books whose settings file VAT quarterly (see
[JPK_V7K](#jpk_v7k-the-quarterly-form)), step 4 writes `aga books jpk-v7k 2026-10 --validate`
instead: the ledger only in a quarter's first two months, and in its third the ledger with the
quarter's VAT-7K, whose VAT is due on the 25th after the quarter. PPE, DRA and VAT-UE stay
monthly, and every month still closes on its own.

### Printing the register

`books register` shows the ewidencja przychodów month by month, with each month's total per
ryczałt rate and the revenue of the year to date. `--json` prints `register/v1` for a
script that renders it, for example as HTML to print to PDF:

```bash
aga books register 2026 --json > register-2026.json    # the year, every month of the books in it
aga books register 2026-09 --json > register-09.json   # one month
aga books register 2026-09 --json --entry-date revenue  # revenue dates as entry dates
```

`scripts/render-register.py` turns the export into a printable HTML page per month, in the layout
of the official register (KSeF number, document, buyer's tax ID, one column per ryczałt rate) with
the month's totals and PPE. It needs only Python; open the result in a browser and print to PDF:

```bash
aga books register 2026 --json | scripts/render-register.py - -o ewidencja-2026.html
```

A year export lists every month of the books in that year, from the first one to the latest, with
empty months included. A month export holds only that month, but its `ytd_total` still counts
the months before it. In the year the books start, `opening` carries the last lp and the revenue
kept by the earlier bookkeeping, and `ytd_total` includes that revenue. Closed months show their
filed lines. The header has `taxpayer_nip`, and `taxpayer_name` and `taxpayer_address` when the
settings have them.

Each line has a `kind`, which tells the renderer how to fill the document columns:

| `kind` | `document` | `ksef_number`, `buyer_tax_id` |
|---|---|---|
| `invoice` | the invoice number | the invoice's KSeF number (once recorded) and the buyer's VAT ID |
| `fx_difference` | the internal document `DW/RK/P/<invoice>`; `invoice` names the invoice | none |
| `adjustment` | the document given to `books adjust` | none |
| `correction` | a correction invoice, with `corrects` naming the original; or, after `books correct`, the corrected invoice, with `corrects_period` the closed month | the correction invoice's KSeF number and the buyer's VAT ID; none after `books correct` |

Every line has `by_rate`, its amount per ryczałt rate; a line with several rates has no single
`rate`. Months closed before internal documents existed keep the invoice number in `document` of their
exchange-difference lines; they are still `fx_difference`. The KSeF number and the buyer come
from the current sale, so a closed month shows a KSeF number recorded after it closed.

`entry_date` is when the line entered the register: the import date of an invoice, the payment
date of an exchange difference. When you kept the register elsewhere before aga, record the
real date of an invoice's entry with `books import --entered-on YYYY-MM-DD`, or later with
`books set-entered <invoice> YYYY-MM-DD`; it shows in every month, closed ones included, since the
entry date is no filed figure. An entry is due by the 20th of the month after its revenue month
(§ 6 of the ewidencja regulation, Dz.U. 2025 poz. 1294): `books import` and `books set-entered`
warn when an invoice's line enters the register later, and on import point to `set-entered`
when the invoice could have been entered on time elsewhere. The warning stores nothing and blocks
nothing; it is not given for an invoice before the books start or one imported into a closed
month, which gets no line of its own. Books filled in later without that show late entry dates;
`--entry-date revenue` prints the revenue date instead, as other bookkeeping programs do, and
`entry_dates` in the export says which one it holds. The books keep the recorded date either way.

Each month also carries `pit`, the PPE printed under its lines: revenue, social contributions
paid, the whole health contribution paid (`health_paid`) and the half deducted, the carry from
earlier months, the base, the tax per rate before rounding (`by_rate[].tax`) and `tax_due`
rounded to whole złoty. A closed month shows the PPE it was filed with (`status: filed`), even if
its ZUS payments were edited later; an open month shows the computed one (`status: computed`).
Months closed before aga recorded `health_paid` leave it out. `by_rate` gives the PPE per rate:
the deductions applied to it, its base and its tax; with several rates the deductions are split
in the ratio of the month's revenue per rate (see [Rules](#rules-aga-assumes)). A month with a
negative revenue at a rate in a year with several rates has `status: unavailable` and no base or
tax: it cannot close until your accountant says how to book it.

This is the ryczałt register. The KPiR (księga przychodów i rozchodów) of the other tax forms is
planned as a separate export.

### JPK_V7M: the monthly file

From February 2026 aga writes the month's JPK_V7M(3), the VAT ledger (`Ewidencja`) with the
VAT-7(23) declaration (`Deklaracja`), for you to upload in Klient JPK WEB. Write it after the
month ends and before you file it; closing the month after filing records it as filed:

```bash
aga books jpk-v7m 2026-09 --check --output ~/look.xml   # look at it first, records nothing
aga books jpk-v7m 2026-09 --validate                    # the file to upload, kept in the books
aga books period close 2026-09                          # after filing: records the file as filed
```

The file is kept in the books with a record of what it holds, and committed (`books: jpk-v7m
2026-09 v1`):

```
jpk/2026/JPK_V7M_2026-09.xml       the file to upload (v1)
jpk/2026/JPK_V7M_2026-09.json      jpk-v7m/v1: version, purpose, parts, status, filed_by, sha256, digests
jpk/2026/JPK_V7M_2026-09.v2.xml    a korekta
```

**What it needs.** The `jpk` block of `settings.json` with your email, which JPK_V7M requires
(JPK_EWP does not), and the GTU decision of the settings period in force: `"jpk_gtu": []` when no
GTU code applies to your sales, or the codes that do (`GTU_01` to `GTU_13`), which go on the rows
of your own invoices; a service bought from abroad never takes one. Add them by hand and run
`books replay`:

```json
"jpk": {"first_name": "Jan", "surname": "Kowalski", "birth_date": "1985-04-12",
        "tax_office_code": "1471", "email": "jan@example.com"},
"periods": [{"from": "2026-09", "vat_method": "accrual", "eu_services_vat_tax_point": "completion",
             "jpk_gtu": []}]
```

**What stops it.** Only what touches the file: a problem that touches the VAT figures (a missing
rate, an undecided correction, a refund term the month does not have, a purchase behind a closed
month) in the month or in an earlier open month, whose surplus the month carries; a sale without
the KSeF number it needs; an invoice aga issued, or a sale issued elsewhere, not yet in the books;
a sale whose FA(3) carries a GTU code, TP or a procedure, which aga does not write: file such a
month's JPK_V7M from another program. A ZUS or PPE problem never stops it, so a correct JPK_V7M
can go out on time; closing the month still needs everything clear.

**Written, then filed.** A file is *generated* until it is recorded as *filed*. `period close`
records the month's current file as filed when it says what the month freezes, and refuses one
that no longer does, naming the part that differs; a month without a file aga wrote closes as
before. Run the command again after the books changed and before you filed: with the same
figures it writes nothing; with others it refuses, as you may have uploaded that file, and
`--replace` writes the new one. If you did file it, record that first with `--filed`, and the
next run writes its korekta. `--filed` also records a month filed while an earlier one is still
open, which cannot close yet; when the earlier month then closes with another surplus (`P_62`),
the later month's close asks for its korekta. `aga next` names the file in the close step of books
with a `jpk` block, with what the block still lacks.

**Korekty.** A korekta (`CelZlozenia` 2) carries only the parts that changed: the declaration,
the ledger, or both, each compared with the last filed file that carried it, as the MF brochure
asks. A month closed before aga wrote its files was filed by hand: aga compares with its closed
snapshot and says so, as it has neither the file you filed nor its GTU codes. A month filed
elsewhere while still open takes `--correction`: both parts. `period amend` records the korekta as
filed when the amendment changes the month's JPK_V7M; an amendment of PPE or ZUS alone needs no
file. A new email or phone alone is no reason for a korekta: the stored file is what was filed.

**What aga does not do.** It does not send the file nor read the UPO: Klient JPK WEB does. Months
before February 2026 use JPK_V7M(2) or an older structure, which aga does not write. `books
verify` checks that every file still has the bytes its record names.

**Comparing with another program's file.** `--compare` puts another program's JPK_V7M(3) of the
month next to aga's, for books kept next to that program
(see [read-only KSeF access](#books-next-to-another-program-read-only-ksef-access)):

```bash
aga books jpk-v7m 2026-09 --compare ~/Downloads/infakt/JPK_V7M_2026-09.xml
```

```
JPK_V7M 2026-09: declaration 1 field(s) differ; ledger: 1 sale(s) only in aga's file
  declaration P_38: aga 0, the other file 100
  sale 001/092026/1 (123456789): only in aga's file
```

The declaration is compared position by position; the ledger row by row, matched on the KSeF
number when both rows carry the same one, else on the document number and the counterparty's
number (with or without its country prefix). A field present in either file is compared, aga
writing it or not; the rows' numbers (Lp), the header and the control totals are not. The same
value written differently (0 against an empty position, a name in other capitals or
punctuation, a VAT number with its country prefix) is shown dimmed and not counted. The command
records nothing and needs neither the `jpk` block nor `xmllint`; it ends without an error, as
differences are a result. aga's side is the month as the books give it now, as a first file;
the other file may be a korekta (its purpose is named) or carry one part only. It keeps what
makes aga's figures final: the month has ended and nothing stops the file (a missing rate, a
sale issued elsewhere not booked, a GTU code); a month whose settings have not decided the GTU
codes is compared as if none applied, with a warning. A JPK_V7K is compared by `books jpk-v7k
--compare`, in a month filed quarterly; JPK_V7M(2) is refused, naming it.

### JPK_V7K: the quarterly form

A small taxpayer on the cash method files VAT for quarters (art. 99 ust. 2 ustawy o VAT), as
JPK_V7K: a ledger file every month, and with the quarter's third month also the VAT-7K(17)
declaration of the whole quarter. Monthly filing applies instead only in the cases of art. 99
ust. 3a: the 12 months from the month of VAT registration, annex 15 supplies above 50,000 zł net,
an import under art. 33a, a breach of the payment-terminal duty. Other small taxpayers may file
quarterly by choice (ust. 3). aga writes JPK_V7K(3) for periods from February 2026, the structure
published with JPK_V7M(3); it differs only in its form codes, its namespace and the quarter the
VAT-7K names.

**The settings.** The form is a fact of a settings period, apart from the method:

```json
"vat_registration": "2024-05",
"periods": [{"from": "2026-01", "vat_method": "cash", "eu_services_vat_tax_point": "completion", "jpk_gtu": []},
            {"from": "2026-10", "vat_method": "cash", "eu_services_vat_tax_point": "completion", "jpk_gtu": [],
             "vat_filing": "quarterly"}]
```

- `vat_filing` is `monthly` or `quarterly`; absent is monthly, so books from before it read as they
  did. A change of form starts with a quarter's first month, and a quarter filed quarterly must
  lie inside the books: its declaration needs all three months. The ZUS status may start a month
  before books that start with a quarter (`--prev-month-zus`: its ZUS DRA is computed, its VAT is
  the earlier bookkeeping's), and with `--business-start` the first settings period starts with
  the business; the books' first month, the opening's start or else the first settings period, is
  what must begin a quarter, and `books init` refuses a quarterly start inside one.
- `vat_registration` (optional) is the month of your registration as a czynny VAT payer.
  `books init --vat-registration` writes it.
- `vat_cash_since` (optional) is the month your cash method began, when before the books;
  `books init --vat-cash-since` writes it. A month before the books that no settings period
  covers is then on the cash method from it on: a domestic sale whose services ended then, or a
  purchase whose deduction month was then, follows the cash method when paid in the books (its
  VAT in the payment's month, day 180 for a buyer that is not a czynny VAT payer). A settings
  period covering a month always decides it. It needs an opening and must be before its start.
  An older aga refuses books that carry it, as it reads the settings strictly.
- aga checks the pair, as warnings in `books jpk-v7m`, `books jpk-v7k` and `aga next`, never as
  problems: the cash method filed monthly after the 12 months from the registration, or without a
  registration month; quarterly filing inside the 12 months. It cannot verify the other cases of
  ust. 3a, and a registration month can be a re-registration. In the last two of the 12 months
  `aga next` reminds you that they end.
- aga never decides from which quarter you file quarterly: the settings period's `from` carries
  your answer (see [Open questions](#open-questions-for-your-accountant)).

**The files.**

```bash
aga books jpk-v7k 2026-10 --check --output <look.xml>   # look at it first, records nothing
aga books jpk-v7k 2026-10 --validate                    # month 1: the ledger only
aga books jpk-v7k 2026-12 --validate                    # month 3: December's ledger and the VAT-7K of 2026-Q4
aga books period close 2026-12                          # after filing: records the file as filed
```

```
jpk/2026/JPK_V7K_2026-10.xml       the ledger of October (v1)
jpk/2026/JPK_V7K_2026-10.json      jpk-v7m/v1 with "structure": "JPK_V7K(3)" and its parts
jpk/2026/JPK_V7K_2026-12.json      the same, with the quarter its declaration covers
```

The command takes the flags of `books jpk-v7m`, and refuses a month the settings file monthly, as
`books jpk-v7m` refuses one filed quarterly, naming the other command. A month's files are of one
form: a JPK_V7M written for a month before its settings said quarterly, and never filed, is
replaced only with `--replace`, and the JPK_V7K takes its version; a month filed as JPK_V7M is
refused (see the open question on past periods).

**The figures.** Months 1 and 2 keep their rows in `period/v1` with `vat.filing: "quarterly"`
and the surplus they pass on (`vat.carry`), but no declaration fields and no VAT to pay. Month 3
carries `vat.quarter` and the quarter's declaration: each field summed from the three months'
rows in groszy and rounded to whole PLN once, never the sum of three rounded months; `P_39` is
the `P_62` of the declaration before the quarter, a monthly one or a quarter's. VAT-UE, PPE and the
DRA stay monthly. A refund (`books vat-refund`) is the quarter's, recorded for its third month.

**Korekty.**

- A change in month 1 or 2 while month 3 is open: the month's ledger korekta only; the quarter's
  declaration takes the change when written.
- The quarter filed, and the change moves no whole-PLN figure of its VAT-7K: the ledger korekta
  only.
- The quarter filed, and a figure moves: the month's ledger korekta, then the korekta of the
  month-3 file with the declaration part, each amended in month order (`the VAT-7K of 2026-Q4:
  filed with P_38 … and P_48 …, the quarter's months now give …`).

**Another program's file.** `--compare` puts another program's JPK_V7K of the month next to
aga's, as for JPK_V7M: the ledger's rows, and in month 3 the VAT-7K's positions.

**A past quarter's figures.** `--figures` on a quarter's third month prints the VAT-7K fields
from its three closed months, also of months filed monthly, for refiling that quarter in another
program; it records nothing and asks for no refund.

```bash
aga books jpk-v7k 2026-09 --figures
```

### VAT-UE: the monthly file

aga writes the month's VAT-UE(5), the summary information on your services to buyers in other EU
member states (part E, one row per buyer VAT ID, in whole PLN), for you to upload in the
e-Deklaracje XML tool. A correction is the separate form VAT-UEK(5). The lifecycle is JPK_V7M's:
write the file after the month ends and before you file it, and close the month after filing:

```bash
aga books vat-ue 2026-09 --check --output ~/look.xml   # look at it first, records nothing
aga books vat-ue 2026-09 --validate                    # the file to upload, kept in the books
aga books period close 2026-09                         # after filing: records the file as filed
```

```
jpk/2026/VAT-UE_2026-09.xml        the file to upload (v1)
jpk/2026/VAT-UE_2026-09.json       vat-ue/v1: form, version, status, rows after it, digests
jpk/2026/VAT-UEK_2026-09.v2.xml    a correction
```

**Uploading and signing.** Upload the XML at
https://klient-eformularz.mf.gov.pl/declaration-client/upload. The tool asks for the signature in
the browser (dane autoryzujące, Profil Zaufany or a qualified signature, as the server offers
for the form) and then sends it; MF's forms page offers dane autoryzujące for both VAT-UE (5) and
VAT-UEK (5). The status and the UPO are at
https://klient-eformularz.mf.gov.pl/declaration-client/status. The file carries no timestamp:
the same figures always give the same bytes.

**What it needs.** The `jpk` block with your name, birth date and tax office code; VAT-UE needs no
email and no GTU decision. A month without services to EU buyers has no VAT-UE: the command says
so and writes nothing. A Greek buyer's country is EL, as in its VAT ID; a buyer outside the other
member states (PL, GB, XI, the rest of the world) cannot be listed.

**What stops it.** Only what touches the month's sales: every invoice and correction counted in the
month needs its PLN amount and you as the seller, wherever the original's own month is; then the
month's problems that may change a sale (an invalid input, an undecided correction, a missing
setting), and an invoice aga issued, or a sale issued elsewhere, not yet in the books. A missing
KSeF number, a purchase, a refund, an earlier open month, ZUS and PPE never stop it.

**Rows at 0 or below.** An invoice cancelled in its own month (its mistake corrections bring it to
exactly zero in the invoice currency) is left out of its buyer's total. Any other buyer total is
written as it is: at 0 when it nets or rounds to zero, below 0 when a later decrease lands in a
month of its own (see the open questions). The command warns about each such row, naming the
invoices behind it, every time it runs.

**Written, then filed.** As with JPK_V7M: a file is *generated* until `period close`, `period
amend` or `--filed` records it as *filed*; a rerun with the same figures writes nothing, and with
others refuses until `--replace` (or `--filed`, if you filed it). A candidate left in a month that
now has nothing to file is removed with `--replace`. A corrected name or tax office makes an unfiled
candidate another file; once filed, the file is what was filed, and a header change alone asks for
no correction.

**VAT-UEK.** Once a VAT-UE was filed for a month, the next file is a VAT-UEK with the buyers that
differ from what was filed: the row as filed (BYŁO) and as it is now (JEST) for a changed amount,
BYŁO alone for a buyer that is gone, JEST alone for a new one. A buyer whose VAT ID changed is a
deletion and an addition. It is measured against the rows of the last filed file, so a VAT-UEK that
left the month empty still counts as filed. A month closed before aga wrote its files was filed by
hand: aga takes the rows its closed snapshot lists. When that snapshot lists a buyer at 0 PLN, aga
cannot tell whether you typed that row into the form, and the answer decides between a VAT-UE and
a VAT-UEK, so it asks once:

```bash
aga books vat-ue 2026-09 --hand-filed all       # you filed the rows, those at 0 included
aga books vat-ue 2026-09 --hand-filed nonzero   # you filed them without the rows at 0
aga books vat-ue 2026-09 --hand-filed none      # you filed no VAT-UE for 2026-09
```

The answer is kept in the file's record, so later runs reuse it. `aga next` names the file in the
close step and the VAT-UEK, or the question, before an amend; when a korekta of the month leaves
its whole-PLN rows as filed, it says no VAT-UEK is needed. A month filed elsewhere while still open
gets no VAT-UEK from aga, which does not know what was filed.

**What aga does not do.** It does not sign or send the file nor read the UPO, and it writes only part
E: goods (parts C, D) and call-off stock (F) are not in the books. Years before 2021 use an older
VAT-UE. `books verify` checks every file's bytes.

**Comparing with another program's file.** `--compare` puts another program's VAT-UE(5) of the
month next to aga's rows:

```bash
aga books vat-ue 2026-09 --compare ~/Downloads/infakt/VAT-UE_2026-09.xml
```

A buyer is matched on its country and VAT ID, with or without the country prefix, and its
amount weighed in whole PLN (4203.00 against 4203 is written differently, not counted); buyers of
one file only are named, and rows of parts C, D and F are named as not in aga's books. It records
nothing, needs neither the `jpk` block nor `xmllint`, and ends without an error. A VAT-UEK(5) is
refused: compare the month's VAT-UE.

### VAT-9M: the declaration of an exempt month's imports

A month exempt from VAT (art. 113) all month files no JPK_V7M, but a service bought from abroad
in it (an import of services, art. 28b: a SaaS subscription from the EU or the US) has its VAT
due from you (art. 17 ust. 1 pkt 4), with no right to deduct it. It is declared on VAT-9M by the
25th of the next month and paid by then (art. 99 ust. 9). aga writes the month's VAT-9M(11) for
you to upload in the e-Deklaracje XML tool, with the lifecycle of VAT-UE:

```bash
aga books vat-9m 2026-10 --check --output <VAT-9M_2026-10.xml>   # look at it first, records nothing
aga books vat-9m 2026-10 --validate                              # the file to upload, kept in the books
aga books period close 2026-10                                   # after filing: records the file as filed
```

```
jpk/2026/VAT-9M_2026-10.xml        the file to upload (v1)
jpk/2026/VAT-9M_2026-10.json       vat-9m/v1: version, status, purpose, the figures it carries
jpk/2026/VAT-9M_2026-10.v2.xml     a korekta
```

**The fields.** Each import of the month, net and VAT in PLN as a JPK_V7M row has them, goes to
`P_10`/`P_11` (from outside the EU) or `P_12`/`P_13` (from an EU business, art. 28b), split by the
supplier's country as `K_27`/`K_29` are; each field is its groszy summed and rounded once, and
`P_18`, the VAT to pay, is `P_11` + `P_13`. `P_14` to `P_17` (goods and services of art. 17
ust. 1 pkt 5 and 8, which the books do not hold) are written as 0. The file carries no email,
phone or date (`P_22` to `P_24`) and no `P_19` (art. 108d), so the same figures always give the
same bytes. `period/v1` has the month's `vat_9m`, `period show` a VAT-9M section, and the
deadlines a VAT-9M line in place of JPK_V7M's.

**Which month has one.** A month with no day of Polish VAT and an import taxed in it. A month
part exempt (the month of the loss) declares its imports in its JPK_V7M; a month with no import
has no VAT-9M, and an exempt month with neither files nothing but PPE, DRA and VAT-UE. A quarter
filed quarterly while exempt has a VAT-9M for each month with an import, as monthly books do.

**Uploading and paying.** Upload the XML at
https://klient-eformularz.mf.gov.pl/declaration-client/upload, sign it there (dane
autoryzujące, Profil Zaufany or a qualified signature) and send it; pay `P_18` to your tax
micro-account (mikrorachunek podatkowy) by the same 25th. An import from an EU business needs
your registration for VAT-UE before it (art. 97 ust. 3 pkt 1): the close step reminds you of the
VAT-R update.

**What it needs, what stops it.** The `jpk` block with your name, birth date and tax office code;
no email and no GTU decision. Without the block, the close step gives the figures and the 25th
to file by hand. It waits for every import of the month to have its rate, and for the month's
problems that can change an import (an invalid input, a missing setting, a purchase before the
books); a problem of the VAT status (`vat_limit_exceeded`, `vat_status_mismatch`,
`vat_status_invalid`) stops it from its own month onward, since its way out can be a record that
takes the month off the exemption. Sales, payments, ZUS and PPE never stop it.

**Written, then filed.** As with VAT-UE: a file is *generated* until `period close`, `period
amend` or `--filed` records it as *filed*; a rerun with the same figures writes nothing, and with
others refuses until `--replace` (or `--filed`, if you filed it); a candidate left in a month that
has nothing to file is removed with `--replace`. A close refuses a written file that no longer
says what the books say. A month closed with no file aga wrote was filed by hand: aga takes the
figures its snapshot keeps.

**The korekta.** Once a VAT-9M was filed for a month, the next file is its korekta (CelZlozenia
2) with all the month's figures as they are now; a korekta needs no ORD-ZU justification (art. 81
Ordynacji podatkowej, since 2016). A late import, one removed or re-dated in a closed exempt
month is a `closed_vat_changed` problem naming `books vat-9m`, never a JPK_V7M korekta. When the
month's only import goes, the korekta is to zero, and the amended snapshot keeps its `vat_9m` at
zero, so a later import gives a korekta again, not a first VAT-9M. The command says what the
korekta adds to the VAT filed, to pay with interest for late payment (odsetki za zwłokę) from
the day after the 25th, or what it takes off, an overpayment (nadpłata).

**A closed month changing sides.** A late sale can move the day of the loss back into months
closed as exempt (the `limit` record's day, written again), or a correction move it later. aga
finds this by the VAT status, month by month: a month closed exempt all month that now has a day
of Polish VAT owes its first JPK_V7M (CelZlozenia 1, also with no rows: art. 99 ust. 1) and, when
its snapshot has a VAT-9M, that VAT-9M's korekta to zero; its imports and deductions go into that
JPK_V7M. Each such month is amended in order, the surplus chain carried. The reverse, a month
closed with a JPK_V7M that the status now makes exempt all month, is `vat_status_side`: aga does
not write its JPK_V7M korekta to zero nor its first VAT-9M (Not in phase 1); file them by hand,
then `period amend` clears it.

**What aga does not do.** It does not sign or send the file nor read the UPO. VAT-9M(11) covers
periods from March 2025 (Dz.U. 2025 poz. 131): an import in an exempt month before it is a note
(`vat_9m_by_hand`) with the figures to file on VAT-9M(10) by hand, and the month closes. `books
verify` checks every file's bytes.

### ZUS DRA: the monthly file

aga writes the month's ZUS DRA, the deklaracja rozliczeniowa of a payer who pays only for
themselves, as a KEDU 5.7 file (specification EWD 2.27, valid from 25.04.2026) for you to import
in eZUS. The lifecycle is JPK_V7M's: write the file after the month ends and before you file it,
and close the month after filing:

```bash
aga books zus-dra 2026-09 --html --output ~/dra.html    # the form to look at, records nothing
aga books zus-dra 2026-09 --check --output ~/look.xml   # the XML to look at, records nothing
aga books zus-dra 2026-09 --validate                    # the file to import, kept in the books
aga books period close 2026-09                          # after filing: records the file as filed
```

Writing the file is optional: a month closes without one. If you file the DRA from ePłatnik or
another program, compare that program's file with aga's instead (see
[Seeing the form, and comparing](#seeing-the-form-and-comparing)).

```
zus/2026/ZUS_DRA_2026-09.xml       the KEDU file to import (v1)
zus/2026/ZUS_DRA_2026-09.json      zus-dra/v1: documents, DRA and cz. II identifiers, model, digests
zus/2026/ZUS_DRA_2026-09.v2.xml    a korekta
```

**What the file holds.**

- **Every month:** the ZUS DRA:
  - block III: one insured and the accident rate; under ulga na start no accident contribution
    is due, so the rate is left empty, as ePłatnik's own DRA leaves it;
  - your contributions in the columns of the insured;
  - health as block XI's ryczałt bracket;
  - Fundusz Pracy when due;
  - block X with the title code (05 10 pełny, 05 70 preferencyjny, 05 40 ulga na start, 05 90
    Mały ZUS Plus) and the bases.
- **A wakacje składkowe month ZUS granted:** the DRA and two ZUS RCA:
  - one under the holiday code (05 14, 05 74, 05 94) with the contributions the state budget
    pays;
  - one under your own code with the health contribution, the taxation and any chorobowe the
    decision leaves due.
- **The first month of a Mały ZUS Plus record** (January, or the month it starts): a ZUS DRA cz.
  II, with last year's revenue and income (half the revenue under ryczałt) and the year's social
  base.
- **April:** block XII, the rozliczenie roczne of the year before. A top-up is added to the
  health to pay; an overpayment is shown and refunded on request. In an April holiday month the
  RCA under your own code carries it instead.

**Importing and signing.** In eZUS: ePłatnik → Dokumenty ubezpieczeniowe → Import KEDU, then sign
(Profil Zaufany, a qualified signature or the ZUS certificate) and send. The Płatnik program
imports it too. Fields the forms say not to fill are left out; real zeros are written. ePłatnik's
own files also put 0.00 in the other empty amount fields, but it imports and verifies aga's file
without them. The file names aga as the program that wrote it.

**What it needs.** A `zus` block in `settings.json`, added by hand followed by `aga books replay`:

```jsonc
"zus": {"pesel": "85041201234", "regon": "123456785", "short_name": "KOWALSKI USLUGI IT"}
```

ZUS asks a sole trader paying only for themselves for the NIP, REGON and PESEL. `short_name` is
the nazwa skrócona of your registration, at most 31 characters. aga checks the PESEL and REGON
check digits, and that the PESEL's date is the `jpk` block's `birth_date`. Of the `jpk` block the
DRA takes only `first_name`, `surname` and `birth_date`. ePłatnik takes a first name of letters,
spaces and apostrophes, and a surname that may also hold hyphens, so aga refuses any other
character in them. Replay never checks the block, so a typo does not block closing a month. The
first month aga writes is April 2026, the first settlement on the forms of Dz.U. 2026 poz. 518;
earlier months are filed with Płatnik or ePłatnik.

**The identity document.** When your ZUS registration names an identity document (a foreigner
registers with a passport, for one), add it to the `zus` block as `id_document`. `type` is
`passport` or `id_card` (dowód osobisty); `number` is its series and number, at most 9 letters and
digits:

```jsonc
"id_document": {"type": "passport", "number": "AB1234567"}
```

ePłatnik refuses a series and number that does not fit the type. For an ID card aga checks the
form of a dowód osobisty: three letters, then six digits, the first of them a check digit. A
passport number is checked only for its letters, digits and length, since passports differ from
country to country.

A file without `id_document` comes with a warning, as aga cannot know whether your registration
names one. ePłatnik compares block II of every document it imports with your registration as it
stands that day. When they differ (the document left out, or a passport since replaced), it drafts a ZUS ZIPA,
a change of the payer's identification data, next to the DRA. Do not send that ZIPA: delete it,
correct `id_document` and write the file again with `--replace`. A korekta of an earlier month
carries the current document too; a new passport changes no filed DRA.

**What stops it.**

- a DRA aga cannot compute;
- an undated wakacje składkowe record, which an older aga wrote before ZUS's decision (confirm it
  with `aga books zus-holiday M --sickness exempt|due`); a pending RWS stops nothing, as the DRA
  stays ordinary until the grant;
- a sale without its PLN revenue in a month that feeds the DRA: the month, January to it (the
  bracket), and the year before in the previous-year mode, for a cz. II and in April;
- the problems of those months that can change revenue or the ZUS figures.

A payment, VAT, a purchase's missing rate and an earlier open month never stop it.

**Written, then filed.**

- As with JPK_V7M: a file is *generated* until `period close`, `period amend` or `--filed` records
  it as *filed*.
- A rerun with the same figures writes nothing. With other figures it refuses until `--replace`
  (or `--filed`, if you filed it).
- A changed short name, PESEL or identity document makes an unfiled candidate another file.

**The korekta.**

- **Its number:** a DRA korekta is the whole set again with a higher identifier: 01, then 02, up
  to 39. An unfiled candidate keeps its number when replaced.
- **What it holds:** a holiday month's korekta sends the DRA and both RCA again. A holiday
  withdrawn, or under another code, adds an RCA under the old code with its amounts at 0.00, which
  cancels it.
- **The cz. II:** it has its own number and goes alone when only its figures changed (a base held
  at the preferential or the full base).
- **A DRA filed outside aga:** a month closed without an aga file, or corrected outside aga after
  one, has a number aga cannot count. Give it with `--identifier 02`; aga keeps it and counts on
  from it.
- **What asks for one:** see [Closed months](#closed-months): late revenue in the current-year mode
  needs none.
- **In `aga next`:** it names the file in the close step as optional, with the comparison, and the
  korekta before an amend when a closed month's ZUS figures changed. A file written that no longer
  says what the books say must be written again or recorded as filed before the close.

**Seeing the form, and comparing.** `--html` shows the month's file as the printed form, page by
page (the ZUS DRA of Dz.U. 2026 poz. 518 and, when the file has them, the RCA and the cz. II), as a
page to open in a browser or print. It records nothing, and it takes the settings as they are: what
the `zus` or `jpk` block lacks is a warning on the page and in the terminal, and its fields are left
empty, so you can look at the figures before the block is complete. A DRA aga cannot compute is
refused, as there are no figures to show. Which file the page shows:

| The month | The page |
|---|---|
| no file written | what aga would write |
| a file written, not filed, that the books agree with | that file |
| a file written, not filed, that the books no longer agree with | what `--replace` would write |
| a filed file the books agree with | that file |
| closed with no file in the books (filed by hand) | its closed figures, the identifier left empty |
| a korekta whose identifier aga cannot count | its figures, the identifier left empty until `--identifier` gives it |

`--validate` adds the schema's verdict to the page; without it the page says the XML was not
checked. `--check` takes the settings the same way, but stays the XML check it was: a file the
schema refuses is an error.

`--compare` puts another program's KEDU file of the month next to aga's: an export from ePłatnik,
Płatnik or inFakt. Every field that differs is marked on the page, with the other file's value
beneath it. A field written differently with the same value (0.00 against an empty field, 100.0
against 100.00, `true` against `1`) is marked in grey and not counted. The terminal sums each
document up (`ZUSDRA 09 2026: 1 field(s) differ, 38 written differently`), and the command ends
without an error, as differences are a result. The DRA and the cz. II are matched by their period
and payer, each RCA report by the insured person and the six digits of its title code, however
the files pack the reports; one file holding two reports of the same person and title is not
matched, and the page says so.

```bash
aga books zus-dra 2026-09 --html --compare eplatnik.xml --output ~/compared.html
aga view eplatnik.xml --output ~/eplatnik.html            # any KEDU file, no books needed
aga view ours.xml --compare eplatnik.xml                  # two files, no books needed
```

The JPK_V7M, the VAT-UE and the JPK_EWP compare in the terminal with `--compare` of their
commands (see [Comparing with another program's file](#jpk_v7m-the-monthly-file) in each).

`aga view` does the same for any two files, without books. It reads a KEDU file holding the ZUS
DRA, the ZUS RCA and the ZUS DRA cz. II; a file holding anything else (a ZUS ZIPA, an RSA) is
refused. The layouts are those of KEDU 5.7, whatever month the file is for, as KEDU 5.7 numbers the
fields the same way for every month; a file in another KEDU namespace (an older export) is shown
as its raw fields, with a warning, and compared as text. Every field of the file shows, the ones
the form has no box for under "other fields". The page saved with `--output` names both files,
their programs and aga's version, so it is the thing to send when you ask someone why the two
files differ; it holds your PESEL and names, as the files do.

**What aga does not do.**

- It does not sign or send the file nor read ZUS's confirmation (UPD).
- It writes no RCA, RSA or RPA for other insured persons, and shows none of their forms but the RCA.
- It writes no title code for a right to a pension or a disability: the last two digits are
  always 0 0.

`books verify` checks every file's bytes.

### JPK_EWP: the annual register file

> **Not final.** MF publishes the structure of JPK_EWP(4) (the XSD and an information brochure) and
> answers to single questions (FAQ), but no official instructions on how an ewidencja przychodów
> becomes the file's rows. The mapping below is aga's reading of those documents; check the file
> (for example with your accountant or the MF test gateway) before filing, and expect changes when
> MF publishes more.
>
> Legal basis and sources:
> - art. 15 ust. 12 and art. 21 ust. 2 pkt 2 ustawy z 20 listopada 1998 r. o zryczałtowanym podatku
>   dochodowym od niektórych przychodów osiąganych przez osoby fizyczne (Dz.U. 2025 poz. 843): the
>   ewidencja is sent as a JPK file by the PIT-28 deadline;
> - art. 66 ust. 1 ustawy z 29 października 2021 r. (Dz.U. 2021 poz. 2105): the first tax years
>   covered (2026 for JPK_V7M filers, 2027 for the others);
> - rozporządzenie Ministra Finansów w sprawie prowadzenia ewidencji przychodów (Dz.U. 2025
>   poz. 1294): the columns of the ewidencja, entries by the 20th of the next month (§ 6), no
>   counterparty for revenue on an internal document (annex);
> - the JPK_EWP(4) structure: XSD `Schemat_JPK_EWP(4)_v1-0` and the brochure of October 2025
>   (https://www.gov.pl/web/kas/struktury-jpk-w-podatkach-dochodowych);
> - MF FAQ on JPK in income taxes, questions 118 (no split into periods) and 144 (several rates in
>   one entry) (https://podatki.gov.pl/podatki-firmowe/jednolity-plik-kontrolny/jpk_pd/pytania-i-odpowiedzi-jpk_pd).

From 2026 a ryczałt taxpayer who files JPK_V7M sends the revenue register once a year as JPK_EWP(4)
XML, by the PIT-28 deadline (30 April 2027 for 2026; art. 15 ust. 12 and art. 21 ust. 2 pkt 2 of
the ryczałt act); quarterly filers follow from 2027. aga writes the file and you upload it in
Klient JPK WEB:

```
aga books jpk-ewp 2026 --check --output JPK_EWP_2026.xml   # look at it first, records nothing
aga books jpk-ewp 2026 --validate                         # when you send it
```

The file is kept in the books with a record of what it held, and committed (`books: jpk-ewp 2026
v1`): writing it means sending it, so run the command when you send the file, and look at it
before with `--check`, which builds and validates it (and writes the `--output` copy) without
recording anything.

```
jpk/2026/JPK_EWP_2026.xml        the file as sent (v1)
jpk/2026/JPK_EWP_2026.json       jpk-ewp/v1: year, version, purpose, written_on, rows, total
jpk/2026/JPK_EWP_2026.v2.xml     a correction
jpk/2026/JPK_EWP_2026.v2.json
```

When the register of a year already written changes (a month amended, `set-ksef`, `set-entered`,
a replaced invoice), aga compares the rows now with the rows of the latest file, and `books
next` asks for a correction, naming the invoices: the next run writes `JPK_EWP_2026.v2.xml` with
`CelZlozenia` 2. With nothing changed, a run is refused. A change in how a later aga maps the
register shows the same way, as a change of the rows. `--correction` is for a year first sent
from outside aga: its first file in the books is then a correction.

`aga next` asks for the file once every month of a covered year is closed: "Send the 2026
JPK_EWP by 2027-04-30" (after the deadline: "due 2027-04-30, late"; the deadline is not moved for
weekends, as elsewhere), with the missing `jpk` fields when the block is incomplete and the reason
when the rows cannot be built. It shows nothing while a month of the year is open, while the books
have problems, or for a year taken over mid-year.

The header names you from the `jpk` block of `settings.json` (`books init --first-name --surname
--birth-date --tax-office`, or add it by hand and run `books replay`):

```json
"jpk": {"first_name": "Jan", "surname": "Kowalski", "birth_date": "1985-04-12",
        "tax_office_code": "1471", "email": "jan@example.com", "phone": "+48123456789"}
```

The block is checked only when a file is written, so a typo never blocks closing a month. The
tax office code must be in the official dictionary; email and phone are optional here (JPK_V7M
requires the email).

aga writes the file only when every month of the year in the books is closed and the books
have no problems, from 2026 on. The file covers the whole year and cannot be split (MF FAQ 118),
so books that took over a register kept elsewhere during the year (an opening carrying an lp or
revenue) are refused: aga has none of those lines. Start such books in January and import the
earlier invoices instead. A business that started during the year needs only its own months.
Corrections booked inside the year are rows of the first file; `CelZlozenia` 2 is only for a file
that replaces one already sent.

Each register line becomes one row per ryczałt rate (MF FAQ 144: K_1 to K_7 and K_10 repeat):

| Field | Invoice | Exchange difference | Correction | Adjustment |
|---|---|---|---|---|
| K_2 data wpisu | the entry date above | the payment date | the day aga booked a correction invoice, else the decision date | its date |
| K_4 document | invoice number | `DW/RK/P/…` | the correction invoice, else the corrected invoice | its document |
| K_5 KSeF number | the invoice's | none | the correction invoice's, else the invoice's | none |
| K_6/K_7 buyer | country and VAT ID | none | the invoice's buyer | none |
| K_10 notes | its notes | `różnice kursowe …` | `korekta …`, else `korekta … z …` | its notes |

A VAT ID loses its country prefix (`EL` is Greece, `GR`); a Polish buyer's NIP gets `PL`; an ID
aga cannot split goes to K_7 as it is, with a warning. aga refuses a KSeF number that does not
match the official pattern, naming the invoice (fix it with `books set-ksef`).

**Comparing with another program's file.** `--compare` puts another program's JPK_EWP(4) of the
year next to aga's rows, for books kept next to that program through the whole year:

```bash
aga books jpk-ewp 2026 --compare ~/Downloads/infakt/JPK_EWP_2026.xml
```

Rows are matched on the document number (K_4), the rate (K_9, 12 and 12.0 alike) and the revenue
date (K_3), then the rows left on the document and the rate alone, since a correction without a
correction invoice carries the corrected invoice's number; K_2, K_3, K_5 to K_8 and K_10 are
compared, the lp (K_1) is not. It records nothing, needs neither the `jpk` block nor `xmllint`,
and keeps the year's conditions: every month closed, and the books holding the whole year (books
that took over a register during the year are refused, as for the file itself).

## Purchases (import of services)

A service you buy from a supplier outside Poland, such as a US SaaS subscription or a Google
Workspace plan billed from Ireland, comes without VAT. You self-assess Polish VAT on it (import
usług, VAT należny) and, with the right to deduct, deduct the same amount (VAT naliczony) in the
same month. The VAT to pay stays 0, but both sides are JPK_V7M rows. A purchase does not change
the revenue register, PPE, ZUS or VAT-UE.

```bash
parse-invoice Acme-receipt-0912.pdf > acme.json
aga books import-purchase acme.json
aga books pay IE-5501 --date 2026-10-05 --amount 20     # a payment not printed on the document
aga books fx-fetch
aga books period show 2026-09
```

Your parser writes `purchase-invoice/v1`: the facts printed on the document, as for a sale,
with the `supplier` (name, country, and the VAT ID for an EU supplier), optional
`received_date` (default: the issue date) and `payments` printed on the document (a receipt paid
by card). You add two fields when they apply: `"deductible": false` for a purchase whose VAT you
may not deduct, and `"vat_rate"` (`"23"` by default; `"8"`, `"5"` or `"0"`).

- **Identity:** a purchase is its supplier and number, so two suppliers may both send `INV-1`. Its
  id, also its file name, is the supplier slug and the number: `acme-software-inc--INV-0912`.
  It is stored under the year of its issue date.
- **Payments:** either on the document or with `books pay`, never both. When a number belongs to
  a sale and a purchase, add `--sale` or `--purchase`; when two suppliers used it, `--supplier`.
- **Tax point:** each payment made before the service ends is taxable on its date, for the amount
  paid (art. 19a ust. 8); the unpaid rest at the end of the service period (art. 19a ust. 1, 3).
  An annual subscription paid up front is all in the month you paid it. An unpaid service running
  longer than a year is not supported yet.
- **Amounts:** net × the NBP rate of the last business day before the tax point, in grosze; VAT
  = net PLN × the rate, in grosze.
- **JPK_V7M:** `import_rows` (`K_27`/`K_28` from outside the EU, `K_29`/`K_30` from the EU) and,
  for deductible purchases, `purchase_rows` (`K_42`/`K_43`), with `P_27` to `P_30`, `P_42` and
  `P_43` in whole PLN. A deduction above the VAT due is a surplus, carried as described under
  [VAT surplus and refunds](#vat-surplus-and-refunds). Without purchases none of these fields
  appear.
- **Closed months:** a purchase that changes a closed month (imported late, or paid in it later)
  is a `closed_vat_changed` problem until you revert it, or file a JPK_V7M korekta and run
  `aga books period amend YYYY-MM`. Import VAT is corrected only in its own month, so there is
  no `books correct` decision; the amended snapshot lists the korekta.

## Polish purchases (input VAT)

An invoice from a Polish supplier carries Polish VAT, which you deduct: `K_40`/`K_41` for fixed
assets, `K_42`/`K_43` for everything else. Your sales add no VAT due, so the deduction usually
leaves a surplus (see the next section).

```bash
parse-invoice FV_0412.pdf > biuro.json
aga books import-purchase biuro.json
aga books pay FV/0412/09/2026 --date 2026-10-03 --amount 15498.00   # under the cash method
aga books period show 2026-10
```

Your parser writes `domestic-purchase/v1`: the facts printed on the invoice, line by line
with net, VAT rate (`23`, `8`, `5`, `0`, `zw`, `np`) and VAT, the supplier's NIP, the KSeF number,
the delivery date (`sale_date`) and the `metoda kasowa` marker (`cash_method`). Quantity, unit
and unit price are optional: invoices priced gross often lack an exact unit net price. Line VAT
may differ from the rate applied to the line nets by a grosz per rate. You add, per line,
`deduction` (`full` by default, `half` for mixed-use car costs under art. 86a, `none` for what you
may not deduct, such as accommodation and restaurant services under art. 88 ust. 1 pkt 4) and
`fixed_asset`, and per invoice an optional `deduct_in`.

An invoice in KSeF needs no parser: `invoice fetch` downloads it and `invoice book` writes the
same document from its FA(3) XML, decided at the prompt (see
[Invoices KSeF has for you](#invoices-ksef-has-for-you)). `books import-purchase` takes the
others: an invoice not in KSeF, such as a paragon z NIP, and a correction booked with its lines
split.

- **Two choices per line:** the deduction (`full`, `half`, `none`) and the fixed-asset mark
  (`K_40`/`K_41`), independent of each other. The preview shows each with where it came from:
  chosen (a flag or the prompt), as booked (`--replace`), as in an earlier invoice (read from the
  books), the document (an imported JSON), or the default: in full, not a fixed asset.
- **Choices read from the books:** aga stores no decisions of its own. A line of an invoice takes
  the deduction and the mark of the line named like it in the latest decided purchase of the same
  supplier NIP that is not a correction (by receipt date, ties by id, the purchase itself left
  out). Names are compared in lowercase, spaces collapsed, punctuation trimmed from their ends,
  digits kept, so `Rata leasingowa 10/36` is not `Rata leasingowa 11/36`. Lines of that name
  booked differently, a line without a name and no match give the default, with the reason in
  the preview; when no line matches and the earlier invoice had choices other than the default, a
  note names them. A skip as the latest gives a note (`last time: skipped …`) and no choices. The
  limits: the books keep outcomes, not decisions, so a stored `full` may have been the default;
  the latest by receipt date wins, so booking an older purchase again does not change what a
  newer one is remembered as; `deduct_in` and the cash method are not remembered.
- **Corrections from KSeF** are booked as one line per rate. A line takes its original's choices
  at its rate (the original found by supplier and number) when every line of the original at that
  rate has the same ones. It has no default when they differ, when the original has no line at the
  rate, or when the original is not in the books: a book answer then asks for its choice (the mark
  too when the marks differ), and `--yes` is refused unless `--line` gives it. A correction that
  changes lines of both kinds within one rate cannot be booked right as one line: two reductions
  of 100 net and 23 VAT, one deducted in half and one in full, lower the deduction by 34.50, while
  one line of −46 VAT allows only 0, 23 or 46. Book such a correction with `books import-purchase`
  of a `domestic-purchase/v1` with `corrects`, its KSeF number and one line for each line it
  changes; `invoice book` and `invoice list --todo` then find it booked by its KSeF number.
- **Hints** under a line are conditions, never applied: fuel (`GTU_02`, CN 2710 or 2711, or the
  words `paliw…`, `benzyn…`, `olej napędowy`, `pb95`, `pb98`, `lpg`, `diesel`) and a vehicle or its
  parts (`GTU_07`, CN 8703) may be `half` when the vehicle is mixed-use (art. 86a); accommodation
  (PKWiU 55, `nocleg…`, `hotel…`, `zakwaterowan…`) and restaurant or bar services (PKWiU 56.10,
  56.30, `restaurac…`, `gastronomi…`, `posił…`) may be `none` (art. 88 ust. 1 pkt 4); a unit net
  price above 10,000 PLN (in PLN at the invoice's rate) asks whether the line is a fixed asset,
  never on a correction. Words match at the start of a word, ignoring case. A booked line made of
  several rows (an invoice priced gross, a correction) gets a hint only when every row behind it
  gives it, and no hint shows when the line's choice already is the hinted one. A purchase
  imported without its XML gets the word and price hints of its own lines.

- **Receipt:** an invoice in KSeF is received on the date of its KSeF number (art. 106na ust. 3);
  aga takes `received_date` from it and rejects a different one. Without a KSeF number the
  invoice row carries the `BFK` marker.
- **Deduction month:** the month of the later of the delivery and the receipt (art. 86 ust. 10,
  10b pkt 1). `deduct_in` moves it up to 3 months later (art. 86 ust. 11); later than that needs
  a korekta, which aga does not do.
- **Cash method:** when you settle VAT by the cash method (`vat_method: cash`, from
  `books init --vat-method cash`) or the supplier does (`cash_method`, the row's `MK` marker), each payment's share of the
  gross total is deducted in the month it is paid, never before the receipt; an unpaid rest is
  not deducted (art. 86 ust. 10e). Payments come from the document or from `books pay`, gross.
  `deduct_in` is not available then.
- **Foreign currency:** a Polish invoice in EUR must carry the rate and PLN VAT printed on it
  (`pln`); aga converts the nets at that rate and splits the printed VAT across the lines.
- **Corrections** (faktury korygujące) are documents of their own with `corrects` and the
  differences as lines. One lowering the deduction lowers it in the month it is received (art. 86
  ust. 19a); one raising it is deducted like an invoice.
- **Closed months:** an invoice changing a closed month's deduction is `closed_vat_changed` until
  you revert it, move a late invoice to an open month with `deduct_in`, or file a JPK_V7M korekta
  and amend the month.

## VAT surplus and refunds

Each month's VAT figures continue the previous month's:

| Field | Value |
|---|---|
| `P_38` | output VAT, `P_28` + `P_30` |
| `P_39` | the previous month's `P_62`; at the books start `vat_carry_in` from `books init --vat-carry-in` |
| `P_48` | input VAT, `P_39` + `P_41` + `P_43` |
| `P_51` (`vat_due`) | VAT to pay, max(0, `P_38` − `P_48`) |
| `P_53` | surplus, max(0, `P_48` − `P_38`) |
| `P_54` | refund you asked for, with its term: 40 or 180 days (`P_560`/`P_58`) from February 2026, 60 or 180 days (`P_57`/`P_58`) before |
| `P_62` | carried to the next month, `P_53` − `P_54` |

aga never asks for a refund on its own: the whole surplus is carried unless you record a
refund for that month. `aga next` reminds you of a carried surplus. In books filing quarterly the
quarter's declaration carries these fields, so its refund is recorded for the quarter's third
month; a quarter's first two months pass the surplus on (see [JPK_V7K](#jpk_v7k-the-quarterly-form)).

```bash
aga books vat-refund 2026-11 --amount 3000 --days 40   # the shorter term by default
```

The month must be open and the refund at most its surplus. JPK_V7M(3) has no 60-day refund: an
open month from February 2026 with a 60-day record is a `vat_refund_term` problem until you
record it again; a closed month keeps the term it was filed with. A later change that leaves a filed
refund above the surplus is a `vat_refund_exceeds` problem; file a korekta of the refund and
record the new amount with `--reason`.

A month after a closed one always starts from the `P_62` filed in its snapshot. When a change in
a closed month alters what it carries, every later closed month whose `P_39` would change is
flagged at once (`VAT carried into ...`). Amend them in month order: aga refuses to amend a
month while an earlier one is still changed. `books verify` reports such a month as "carried VAT
changed", not as a logic change.

## VAT exemption (art. 113)

A business whose sales in Poland stay within the art. 113 limit may be exempt from VAT
(zwolnienie podmiotowe): its invoices to Polish businesses carry no VAT, and it files no
JPK_V7M. Services to businesses abroad (np II in the EU, np I outside it) are taxed in the
buyer's country, so they neither count toward the limit (art. 2 pkt 22: "sprzedaż" is on the
territory of Poland) nor change with the status: they stay np, and VAT-UE lists the EU ones as
before. Books without a VAT status record are active (czynny), as every book before this was.

```bash
aga books init --nip 5555555555 --from 2027-01 --vat-status exempt --no-excluded-services
aga books vat-status                                     # the records and today's status
aga books vat-limit                                      # what the limit counts this year
aga books vat-status --from 2027-11-30 --active --cause limit
aga books vat-status --from 2029-01-01 --exempt --no-excluded-services   # back to it
```

**The record.** Each change is a record, `inputs/vat-status/<from>.json`, in force from its day
until the next one:

```jsonc
// exempt from the books' first day; a business started that year adds "business_start"
{"schema": "vat-status/v1", "from": "2027-01-01", "status": "exempt", "no_excluded_services": true}
// the limit passed on 2027-11-30: active from that day, which may still have exempt sales
{"schema": "vat-status/v1", "from": "2027-11-30", "status": "active", "cause": "limit"}
```

| Field | Meaning |
|---|---|
| `from` | the first day of the status; also the file name |
| `status` | `exempt` or `active` |
| `cause` | why the status changes: `limit`, `resigned`, `excluded` (the exemption ends), `return` (it comes back); absent only on a record of the books' first day |
| `no_excluded_services` | required `true` on an exempt record: your statement that you provide none of the services art. 113 ust. 13 pkt 2 excludes (legal, advisory, jewellery, debt collection and factoring). It is true on the day you give it, and nothing renews it |
| `business_start` | on an exempt record, the first day of a business started that year: the year's limit is prorated (ust. 9) and its invoices cite ust. 9 |
| `reason` | free text |

The causes and their days, checked for every record:

| Cause | Day | |
|---|---|---|
| `limit` | the day of the sale that passed the limit (ust. 5, 10) | that day may still have exempt sales that fit: you choose which of the day's sales was first |
| `resigned` | the 1st of a month, after a written notice before it (ust. 4) | |
| `excluded` | the day a service ust. 13 excludes starts being performed, by your word | not checked against the sales |
| `return` | not before 1 January of the second year after the year of the loss or the giving up (ust. 11) | in 2026 also after a 2025 loss by the limit, when 2025's sales stayed within 240 000 zł (the act of 24 June 2025); with no loss in the books aga prints the rule and takes your word |

`books vat-status --exempt` refuses without `--no-excluded-services` and lists the excluded
services; IT consulting is often taken for doradztwo, a question for your accountant. A settings
period that marks the sales `GTU_12` beside an exempt record gets a note. aga does not ask the
white list about your own status: registration is optional for an exempt seller (art. 96
ust. 3), though VAT-UE needs it when you serve or buy from EU businesses (art. 97 ust. 3); the
command reminds you of the VAT-R update. A quarter filed quarterly is all exempt or all active
in aga: a return in one must be on its first day, and a loss inside one is a problem until the
settings file the quarter monthly from the loss month.

**The limit.** 200 000 zł until 2025 and 240 000 zł from 2026, net, for the previous year and
the current one alike (ust. 1); in the year a business starts, the amount times the days from
its start to 31 December, over the days of the year (ust. 9). `books vat-limit [YEAR]` lists
what it counts; `period show` and the close step of an exempt month say what is left:

- every sale to a Polish business, exempt or taxed, net in PLN, on the day its services end (a
  sale in another currency at NBP's rate for its art. 31a day, as a taxed one's base would be);
- a correction of a mistake on the corrected sale's day, one of a later cause (a discount) on its
  own day, so a January discount never reaches back to last year;
- with books started mid-year, `--domestic-sales-ytd`, the sales before them;
- no np sale, no purchase.

Replay checks every day with exempt sales: every domestic sale completed before it, plus that
day's exempt sales, within the limit. The first day that passes it is a `vat_limit_exceeded`
problem naming the record to write and the way out: `books vat-status --from <day> --active
--cause limit`, then each exempt sale of that day that no longer fits corrected to zero
(`invoice correct <number> --zero --reason ...`) and issued again with VAT (`invoice new`). The
same check refuses the invoice at `invoice issue`, as an early warning; a sale booked later that
completed earlier can still push an earlier one over. An exempt record is refused when the books
hold its previous year above the limit of its own year.

**Invoices.** A Polish client's draft follows the status of the day its services end:
`invoice new` makes it exempt on a day of the exemption (its items without a rate, no VAT, no
PLN account, no "metoda kasowa"), taxed on an active day, and on the day the limit is passed
taxed unless you add `--exempt`. The FA(3) XML has "zw" on every line, the net as `P_13_7` and
`P_15`, and `Zwolnienie/P_19` with `P_19A` citing "art. 113 ust. 1 ustawy o VAT" (ust. 9 in the
start year); the print shows "zw./ex." and the note. `invoice issue` asks the white list about
the buyer, never about your own account, and stores no buyer status (the cash method's 180 days
do not concern an exempt sale). `invoice setup --from` an exempt invoice needs `--item-vat-rate`,
the rate the client's items carry on a day of Polish VAT. An invoice issued elsewhere is booked
from its XML when its lines are "zw", its net `P_13_7` and its `P_19A` names art. 113 (in any
wording; ust. 1 and ust. 9 alike); art. 43, `P_19B` and `P_19C` stay refused. A sale whose
treatment its day does not allow (exempt on an active day, taxed on an exempt one) is a
`vat_status_mismatch` problem, its way out the record or the correction to zero. A payment of
an exempt sale in a month before its services end is refused.

**VAT.** A month exempt all month files no JPK_V7M (art. 99 ust. 7, art. 109 ust. 3): `books
jpk-v7m` refuses it, `period/v1` marks its `vat` `"exempt": true` with no rows, and the VAT
surplus chain skips it. VAT-UE is filed as before. Nothing is deducted on a day of the
exemption: a Polish purchase bought or deducted then, or an import of services taxed then, keeps
its VAT (a `vat_deduction_lost` note; `deduct_in` moves the month, never the day). An import of
services taxed in a month exempt all month owes its VAT on a VAT-9M by the 25th of the next month
(art. 99 ust. 9), with no right to deduct it: `books vat-9m` writes it (see "VAT-9M: the
declaration of an exempt month's imports").

**The month of the loss** has a JPK_V7M for the days from the loss on: an exempt sale and an np
sale completed before the loss day are not in it (no `K_10`, no `K_11`), VAT-UE lists the whole
month, and the imports of the whole month are in it, those of the days before the loss not
deducted. The record sets the month of the registration as czynny for the 12 months of art. 99
ust. 3a pkt 1 (monthly filing), over `vat_registration` in the settings, which gets a note when
it differs.

**A return** to the exemption is checked where it can fail later:

- VAT of a sale still pending under the cash method on the day of the return refuses it, as no
  declaration would take it (Not in phase 1);
- a VAT surplus carried into a month of the exemption is a `vat_status_carry` problem: refund the
  whole surplus with the last declaration before it. When that month is closed, `books
  vat-refund <month> --amount N --reason ...` records the refund for it (only then, with the month
  after it exempt), the month is reported for its korekta, and `period amend` clears it. A
  surplus brought in with `--vat-carry-in` into an exempt first month is the same problem;
- the correction of VAT deducted on assets still used (art. 91 ust. 7) is noted at every return:
  aga keeps no list of assets.

## Exchange differences of payments

Each payment for a sale invoice in a foreign currency stores its exchange difference in its own
file, as `fx_difference`:

```json
"fx_difference": {
  "rate": {"table": "199/A/NBP/2026", "effective_date": "2026-10-13", "rate": "4.2013"},
  "pln": "21006.50",
  "difference": "-8.00",
  "set_by": "app"
}
```

aga writes it once it can compute it: `books pay` when the rate is already stored, else
`books fx-fetch`. Until then `aga next` asks for fx-fetch, and the month cannot close. aga
keeps its own figure current: `pay`, `fx-fetch`, `import --replace` and `books replay` rewrite
a block the computation no longer gives, and remove one aga cannot compute any more. Replay
also checks them: a stale block of an open month is a problem (`fx_stale`, run fx-fetch); in a
closed month the computation counts, so a real change still reaches [Corrections](#corrections).

Books from before this was stored need one `aga books fx-fetch` (or `books replay`): it stores
every payment's difference with the figure aga computed before, so nothing changes. Until
then `books verify` reports the derived files as changed.

### Your own exchange difference

When aga's difference is not the one to book, set your own. It is stored with `set_by: user`
and your reason, and aga never changes it:

```bash
# record a payment without a difference
aga books pay FV/2026/09/001 --date 2026-10-14 --amount 5000 --no-fx-difference \
  --reason "booked by the previous bookkeeping"

# change a payment already recorded: none, your own amount in PLN, or back to aga
aga books set-fx FV/2026/09/001 --payment 2026-10-14 --none --reason "booked elsewhere"
aga books set-fx FV/2026/09/001 --payment 2026-10-14 --difference -14.20 --reason "bank conversion rate"
aga books set-fx FV/2026/09/001 --payment 2026-10-14 --auto
```

- **None** books no register line; the invoice still counts as paid.
- **Your amount** is an ordinary `DW/RK/P/…` line, split across the invoice's ryczałt rates by
  its net. It is your figure, outside the computation of art. 24c below: keep what it rests on.
- **A note, not a problem:** when aga would compute another figure, `period show` adds
  "(aga computes …)" and `aga next` lists it under "Fix the problems in the books" without a
  command. It never blocks a close.
- **Several payments on one day:** add `--seq N` to `set-fx`.
- **Closed months:** `set-fx` on a payment of a closed month changes what it filed; aga then
  asks how to correct it (`books correct`).
- **Refused:** a PLN invoice, a purchase, a payment before the books start, and with
  `--no-fx-difference` a payment beyond the invoice total.

### A payment into a PLN account

A buyer pays an invoice in EUR (or another currency) into an account kept in PLN: the bank buys
the currency at its own rate and credits złoty. aga computes every difference at NBP's rate for
the payment date, which is right for a payment that stays in the currency. Art. 24c ust. 2 and 3
take the rate the bank actually applied, and NBP's only when there is none (ust. 4), so the
difference of a converted payment is the złoty of the conversion less the same amount at the
invoice's rate. Set it yourself:

```bash
# 1 000 EUR invoiced at NBP 4.3000 (4 300.00 PLN of revenue); the bank bought them at 4.2500
aga books pay FV/2026/10/001 --date 2026-11-05 --amount 1000
aga books set-fx FV/2026/10/001 --payment 2026-11-05 --difference -50.00 \
  --reason "bank conversion: 1000 EUR at 4.2500 = 4250.00 PLN"
```

- **The amount** is what the buyer paid in the currency, so the invoice counts as paid: aga
  takes the payment of an invoice in another currency in that currency (a Polish invoice's VAT
  in PLN aside). Record the amount the buyer sent, also when the bank's fee leaves you less.
- **The invoice's rate** is the NBP rate its revenue was converted at: `books period show` of
  the month its revenue arose lists it with the invoices it was used for. A part payment
  compares its own amount at that rate.
- **The złoty** are the bank's conversion: the amount converted at its rate, as its confirmation
  of the payment shows, before any fee it names on its own. A fee the bank names ("prowizja") is
  no part of the difference, and under ryczałt no cost either. Its margin within the rate is
  part of the rate actually applied: never work a fee out of the gap to NBP's rate. The same
  4 250.00 PLN credited gives −50.00 when the confirmation says 1 000 EUR at 4.2500, and −20.00
  when it says 1 000 EUR at 4.2800, 4 280.00 PLN, less a fee of 30.00. No ruling was found on the
  bank's margin itself. The closest are 0115-KDIT3.4011.316.2026.1.KP, a ryczałt taxpayer whose
  operator's rate had its fee built in (it decided other questions), and
  0112-KDWL.4011.91.2023.2.JK, which compares with the złoty that reach the account.
- **The account** for EUR invoices may be kept in PLN: `invoice profile set --bank-account`
  takes it as given, and aga never asks what currency an account is kept in.
- **Under kasowy PIT** the payment is revenue at NBP's rate and has no difference; `set-fx`
  refuses one. Whether a bank's conversion gives one is an open question (see [Open questions
  for your accountant](#open-questions-for-your-accountant)).

## Kasowy PIT

By default revenue arises at the end of the service period (accrual). With kasowy PIT (art. 14c
ustawy o PIT, from 2025, applied to ryczałt by art. 6 ust. 1g ustawy o zryczałtowanym podatku)
each payment is revenue on its own date instead:

```bash
aga books pit-method 2026 --method cash   # from 2026 on, until another record
aga books init ... --pit-method cash       # new books, from their first year
```

The choice is `inputs/pit-method/<year>.json` (`pit-method/v1`): it holds from its year
until the next record, and books without any record are accrual. Kasowy PIT is chosen by an
oświadczenie to the tax office by 20 February (or the 20th of the month after the business
starts) and needs the previous year's revenue up to 2 000 000 zł (1 000 000 zł for 2025); aga
checks neither.

- **Which invoices:** an invoice follows the method of the year it was issued in (art. 14c ust.
  8–9), also after a switch back to accrual. Invoices issued before 2025, or whose revenue arose
  before 2025, stay accrual (art. 5 of the act of 27 September 2024, Dz.U. 2024 poz. 1593).
- **Switching to cash:** an invoice issued in the cash year for a service that ended in the
  earlier accrual year (December's service invoiced in January) was already revenue at the end
  of the service. The record's `boundary` decides: `keep_accrual` (the default) keeps it there,
  and its payment gives only an exchange difference; `issue_year` (`--boundary issue-year`) makes
  it revenue when paid, and the earlier month changes. The statute settles this only for the
  2025 start; aga's default is its own reading, so agree it with your accountant.
- **One invoice:** `books set-pit <invoice> --method accrual|cash --reason …` (or `books import
  --pit`) overrides the year for one invoice, kept in its rate record: `accrual` for an invoice
  kasowy PIT excludes (a sale to a related party, to a buyer in a tax haven or to a buyer who is
  not a business, a fixed asset: art. 14c ust. 4–6), which aga cannot tell by itself, or either
  for a boundary invoice. `cash` is refused outside a kasowy PIT year.
- **Payments:** each payment, partial payments and advances too, is revenue on its date for the
  amount still unrecognised, converted at the NBP rate of the business day before it (art. 11a),
  with a register line `wpłata <date>` entered on that date. Such a payment has no exchange
  difference: `fx-fetch` removes one stored before the switch, `books set-fx` and `pay
  --no-fx-difference` refuse one. Payments before the books start stay with the bookkeeping kept
  before.
- **Two years:** what is still unpaid two years after the issue date is revenue on that day (art.
  14c ust. 2), at the rate of the business day before, on a line `upływ 2 lat od wystawienia
  <date>`. It appears once the books reach that month (a deadline never opens a month), and
  `aga next` notes deadlines within three months. A later payment of it is no new revenue,
  only an exchange difference against the deadline rate (art. 24c, applied to ryczałt by art. 6
  ust. 1c ustawy o zryczałtowanym podatku), stored like any other; no ruling covers this case, so
  aga applies the general rule.
- **VAT is unaffected:** the VAT tax point, JPK_V7M and VAT-UE stay at the completion of the
  service.
- **Not supported:** revenue on the liquidation of the business (art. 14c ust. 2) and the
  bad-debt relief (art. 11 ust. 20–21 ustawy o zryczałtowanym podatku).

## A payment recorded wrong

`books pay` records a payment in the invoice's currency: another `--currency` is refused, for a
sale and for a purchase (`--vat-pln` stays in PLN). A new payment of a day is numbered after the
day's last, so one recorded again sorts last.

A payment recorded with the wrong date or amount, or entered twice, is taken out with `books
unpay`, then recorded again. aga shows the payment, with your own exchange difference and its
reason when you set one, and asks (`--yes` does not); your reason goes into the git log:

```bash
aga books unpay FV/2026/10/001 --date 2026-11-02 --reason "the date of the invoice, not of the transfer"
aga books pay FV/2026/10/001 --date 2026-11-10 --amount 5000
aga books unpay FV/2026/10/001 --date 2026-11-10 --seq 2 --reason "entered twice"
aga books unpay INV-9 --purchase --date 2026-09-20 --reason "paid in October"   # a purchase
```

With several payments on the date, aga lists them and asks for `--seq`; the others keep their
numbers. The stored exchange differences are refreshed after it, and `aga revert` undoes it
like any change. A purchase whose document lists its payments is refused, as `pay` refuses it.

**Closed months.** A payment can land in a closed month, by `pay` or taken out by `unpay`. When
it needs a rate the books do not have yet, `pay` says so: fetch it with `books fx-fetch`, and aga
then shows what the payment changes there, as for any change of a closed month: decide it with
`books correct` and amend (see [Corrections](#corrections)). A wrong date is taken back with
`books unpay`.

## Corrections

A correction invoice aga issued (`invoice correct`, see
[Corrections of issued invoices](#corrections-of-issued-invoices)) decides where it goes by its
cause; what follows is for any other change of a closed month.

A closed month is never rewritten. Say you later find the September amount was misread:

```bash
aga books import fixed.json --replace FV/2026/09/001 --reason "amount misread"
```

From then on, the replay of September differs from its snapshot. aga lists the difference and
blocks closing any later month until you decide where the correction goes:

```bash
aga books correct FV/2026/09/001 --period 2026-09 --target original --reason "amount misread"
```

- **`original`:** September needs a korekta. The open month lists the declarations to correct
  (PPE, JPK_V7M, VAT-UE/K), with the old and new
  amounts. File them, then record the corrected September:

  ```bash
  aga books period amend 2026-09 --reason "korekta filed 2026-11-05"
  ```

  This writes `periods/2026-09.v2.json`, whose register gains a correction line. The original
  line stays as it was filed.
- **`current`:** the PIT difference becomes a correction line in the current open month, dated
  on the decision date, and that month's PPE absorbs it. VAT is still corrected in September, so
  JPK_V7M and VAT-UE/K for September stay listed until you amend it.

aga compares PIT per invoice and ryczałt rate. A change of an item's rate in a closed month
(`books set-rate`) is a difference even when the invoice total stays the same; it misclassified
that month, so only `--target original` is accepted for it. The korekta lists the old and new
amounts per rate, and the correction line is split by rate. A `current` correction can leave a
negative amount at a rate with no revenue in the current month, which then cannot close (see
[Rules](#rules-aga-assumes)).

`aga books verify` reports any closed month that differs from its snapshot:

- **data change:** its inputs were edited since it closed.
- **logic change:** aga now computes different figures from the same inputs, for example
  after an upgrade. `verify` fails on this; it is a reason to talk to your accountant.

## Undoing changes

`aga revert` lists the changes aga made to the books that can be undone, newest first, and what
stops the list. `aga revert <change>` undoes that change together with every change after it, in one
new commit:

```bash
aga revert                                    # what can be undone, and what stops the list
aga revert 11fb324                            # undo it and everything above it; it asks first
aga revert 11fb324 --yes --reason "booked the wrong payment"
```

A payment recorded wrong under later changes needs no revert: `aga books unpay` (or `unpay --zus`)
takes that one payment out (see [A payment recorded wrong](#a-payment-recorded-wrong)).

It lists the changes it undoes and the ones it keeps, then asks (`--yes` does not). The books go back
to how they were before that change: inputs, invoice records and fetched documents are removed or put
back, and `derived/` is rebuilt. The commit's body records the range and each change (`range:`,
`undone:`, `kept:`), and a later `aga revert` marks those changes "undone by" it. Nothing in the
history is rewritten, so a revert is a change like any other: undo it to bring the changes back.

What stays:

- **Invoices sent to KSeF.** A change that recorded a send (`invoice issue`, a correction's issue, a
  `books import` of an XML sent with `ksef send`, an invoice taken over from KSeF by `invoice issue`,
  `invoice fetch` or `invoice book`) is kept as it was right after the send: its XML, UPO and the
  record of the send, its booking, its draft record, a correction's following draft, its client and
  the profile; a takeover's held `ksef-sale` record stays gone. Undoing the draft of an issued invoice leaves the invoice as it is.
- **The KSeF credentials.** The `ksef` block of `config.json` stays as it is; `ksef config` changes are
  listed, not undone.

What stops the list:

- a closed or amended month (`books: close`, `books: amend`, a `period/` tag): what was filed for it
  stays, and a change of a closed month is a korekta (see [Corrections](#corrections))
- a file recorded as filed (`… filed`), and a JPK_EWP, which is filed when it is written
- the books' start (`books init`)
- a change aga did not make (a hand commit, a merge): `--force` undoes past it
- a change aga does not know, for example one a newer aga made

Refused, with nothing changed:

- uncommitted changes in the books, or a git revert, merge, cherry-pick or rebase left unfinished
- a kept change, and a change an earlier revert undid already (undo that revert instead)
- an `invoice new --replace` or `invoice delete` before a kept send in the range: undo from a change
  after it
- a result in which two records would carry one invoice number, a record `fetch` held included

A file aga wrote and you uploaded, such as a JPK_V7M, is undone like any other change; if you filed it
already, record it as filed (`--filed`) instead.

## Manual edits

You may edit files under `inputs/` by hand, for example to change settings from a given month
(append a new entry to `periods` in `settings.json`) or to add a rate rule. Then run:

```bash
aga books replay --reason "rate rule for rental"
```

A change of `ryczalt_rate` or of the rules applies to new imports, and to invoices imported
before rate records existed while their month is open. It never changes an invoice imported with
a rate record or a closed month; use `books set-rate` for those.

Change the ZUS status with `books zus-status` rather than by hand, so the transition is checked
before anything is written.

All other commands refuse to run while the books directory has uncommitted changes.

## Rules aga assumes

| Rule | As implemented | Basis |
|---|---|---|
| PIT revenue date | accrual: last day of the invoice's service period; kasowy PIT: each payment, at the latest two years after the invoice was issued (see [Kasowy PIT](#kasowy-pit)) | art. 14 ust. 1e ustawy o PIT (services settled in periods); art. 14c (kasowy PIT); applied to ryczałt by art. 6 ust. 1a and 1g ustawy o zryczałtowanym podatku |
| Exchange rate | NBP table A average rate from the last business day **before** the reference date, per currency, for any currency NBP publishes in table A (not XDR); every decimal NBP gives is kept (a JPY or IDR rate has 6 or 8); the ECB's rate, which art. 31a also allows, and table B currencies are not offered | art. 11a ustawy o PIT; art. 31a ustawy o VAT |
| VAT rate date | the reference date of the rate an invoice's VAT is converted at: its issue date when strictly before its first tax point, else that tax point (the end of the services; under the cash method a Polish invoice's tax points are payments after its issue date, so the issue date). An np row keeps its tax point and month. A month closed by the earlier rule (the end of the services, whatever the issue date) whose K_11 moved gets a JPK korekta, and a VAT-UEK for an EU buyer, without a `books correct` decision | art. 31a ust. 1 and 2 ustawy o VAT |
| Polish invoice in another currency | its VAT in PLN as printed (`P_14_xW`), its base the net × its printed rate, or following from the VAT in PLN when the rate does not give it or none is printed; aga writes the VAT × the rate, rounded. Under the cash method a payment in PLN pays the share of the gross its VAT in PLN pays. PIT takes each payment's net: net first with the VAT payable in PLN, else its share of what is payable in the currency, split again by a later payment of the VAT in PLN | art. 106e ust. 11, art. 21 ust. 1, art. 108a ust. 1a ustawy o VAT; art. 14c and 24c ustawy o PIT |
| PLN conversion | net amount × rate, rounded to grosze once per invoice and purpose | |
| VAT tax point (sales abroad) | for np II (EU) and np I (outside the EU) alike: the revenue date (end of the service period), for the whole invoice, also under the cash method; payments never move it. A service completed in August and paid in September is August's JPK_V7M and VAT-UE row. `eu_services_vat_tax_point` must be `completion`; despite its name it covers np I too (the name stays, so settings files stay valid). A correction invoice of a mistake counts at the original's tax point; one of a change agreed later (a discount, a new price) on its own issue date, taken as the date the cause arose | art. 19a ust. 1, 3 and art. 100 ust. 3 ustawy o VAT; for np I art. 109 ust. 3a, which applies art. 19a ust. 1-3 and 8 to every art. 28b service; services to EU businesses are taxed in the buyer's country (art. 28b), so the cash method of art. 21, which covers transactions taxed in Poland, does not apply; corrections: art. 29a ust. 10, 13, 13c (a decrease in the period the KSeF correction is sent), ust. 17 (an increase when its cause arose) |
| VAT tax point (Polish sales) | on accrual the end of the service period, for the whole invoice; a payment received in a month before it taxes its share of the gross, per rate, when it arrives (one in the month the services end is part of the completion row). A payment before the invoice was issued counts when it came in the month the services end or later, as it needed no advance invoice; one in an earlier month is an advance, which aga does not book yet, and the sale stays unpaid for it. One invoice can have rows in several months, each with the invoice's own dates | art. 19a ust. 1, 3 and 8, art. 106b ust. 1a ustawy o VAT |
| Cash method (Polish sales) | the settings of the month the services end decide for the whole invoice; each payment taxes its share of the gross per rate, capped at the gross, the last share taking the exact rest. For a buyer that is not an active VAT payer (white list: exempt, not registered or not listed) the rest unpaid on day 180 is taxed then, the service end counting as day 1; later payments add nothing. A buyer without a recorded status counts as not active. The exclusions of ust. 6 (enforcement sales, single-purpose vouchers, the cases of art. 19a ust. 5 pkt 1 and 2) are assumed not to arise for the services invoiced | art. 21 ust. 1 pkt 1 and 2, ust. 6 ustawy o VAT |
| Correction invoices (Polish VAT) | per rate, base and VAT; classified as a whole: both down or unchanged a decrease, in the correction's month whatever its cause (`TypKorekty` 2); both up or unchanged an increase, by its cause (a mistake in the original's month, `TypKorekty` 1; a later change in its own, 2); opposite signs refused. Before any VAT of the invoice is booked a correction replaces its figures and makes no row (no `TypKorekty`); after part of it was taxed (a payment before completion, or under the cash method any payment or day 180) a change of amounts is refused. PIT follows the rule of every correction, so one correction can have a VAT month and a PIT month that differ | art. 29a ust. 13, 14, 17 ustawy o VAT; art. 106j |
| Closed months of Polish sales | a change of a closed month's Polish VAT (a late payment, day 180, a late correction) is compared per rate, base and VAT, and is a JPK korekta of that month (under JPK_V7K its ledger and the quarter's declaration), never VAT-UE; `books correct --target current` is refused for it | art. 81 Ordynacji podatkowej |
| Metoda kasowa on a Polish invoice | `P_16` from the books' VAT method of the month the services end; the profile's `cash_accounting` is for EU invoices only. An invoice that disagrees (from another program, or after a settings edit) is booked by the settings, with a note that never blocks, raised while its month is open or beside a closed month's VAT difference of the sale | art. 106e ust. 1 pkt 16 ustawy o VAT |
| Split payment | `P_12_Zal_15` on every line marked annex 15; `P_18A` when the invoice's gross is above 15,000 PLN and a line is in annex 15; no JPK marker | art. 106e ust. 1 pkt 18a, art. 108a ust. 1a ustawy o VAT; annex 15 |
| White list | the buyer's status asked for the day its services end, the seller's account for the issue day; the request's id kept; a lookup the register does not answer never blocks | art. 96b ustawy o VAT |
| JST and GV | a Polish buyer is assumed to be neither a local government unit (JST) nor a member of a VAT group (GV): aga writes both as no | FA(3) `Podmiot2/JST`, `GV` |
| Sales | services only, on every invoice aga issues | |
| Correction invoices (PIT) | a mistake (calculation error or obvious mistake) corrects the original month; any other cause the month of the correction invoice; a decrease larger than that month's revenue carries forward | art. 14 ust. 1m ustawy o PIT, applied to ryczałt by art. 6 ust. 1; art. 6 ust. 1e ustawy o zryczałtowanym podatku |
| Correction invoices (rate) | the original invoice's NBP rate, for PIT and VAT; on a Polish invoice in another currency the rate it prints | art. 31b ust. 1 ustawy o VAT; PIT interpretations take the same rate |
| KSeF use | starts at the issue date of the earliest invoice with a KSeF number; invoices issued earlier need none and their JPK_V7M rows carry the `BFK` marker; invoices issued from then on need a number before their month closes | JPK_V7M markers as introduced with KSeF (`BFK`: invoice issued outside KSeF) |
| JPK_V7M | one row per invoice portion: an EU sale's (np II) `K_11` = `K_12` = net PLN (grosze), a sale outside the EU's (np I) `K_11` only, with `P_11` (both) and `P_12` (np II only) in whole PLN and no VAT due; a Polish sale's `K_15`–`K_20` by rate (5, 8, 23%), with `P_15`–`P_20` in whole PLN added to `P_37` and `P_38` | services taxed in the buyer's country (art. 28b), listed in VAT-UE (art. 100 ust. 1 pkt 4) |
| VAT filing period | monthly (JPK_V7M), or quarterly (JPK_V7K) where a settings period says so: a ledger every month, the quarter's VAT-7K with its third month, its fields from the three months' rows rounded once; a change of form starts with a quarter; the method and the form are separate facts, their pairing a warning | art. 99 ust. 1, 2, 3 and 3a ustawy o VAT; XSD `crd.gov.pl/wzor/2025/12/19/14089/schemat.xsd` (JPK_V7K(3), VAT-7K(17)) |
| JPK_V7M file | JPK_V7M(3) for periods from February 2026: the VAT-7(23) declaration and the ledger; `P_38` and `P_51` always, `P_37` = `P_11` + `P_27` + `P_29`; the control sums are the rows' sums to two decimals, `PodatekNaliczony` without `P_39`; a korekta carries only the parts it corrects | XSD `crd.gov.pl/wzor/2025/12/19/14090/schemat.xsd`; MF brochure "JPK_VAT z deklaracją od 1 lutego 2026 r." (a korekta of one part: p. 4) |
| JPK_V7M counterparty | `KodKrajuNadaniaTIN` is the VAT prefix (EL for Greece, which JPK_V7M lists instead of GR) and `NrKontrahenta` the number without it; a buyer outside the EU's tax ID is written whole under its country (a Swiss `CHE…` keeps its CH); `BRAK` and no country without a number | MF brochure pp. 5, 15 |
| JPK_V7M KSeF markers | a row carries its KSeF number, else `BFK`: your invoice issued before your first KSeF invoice, a Polish purchase without a number, a foreign supplier's invoice on both rows of an import of services | MF brochure: `BFK` for an invoice issued outside KSeF where KSeF is not mandatory (pp. 18, 43) |
| GTU | the settings period's `jpk_gtu` on the rows of every invoice of yours in it, EU and Polish alike; none on an import of services | MF brochure p. 21 |
| Import of services | you are the taxpayer for a service bought from abroad: VAT at the Polish rate on net PLN, `K_27`/`K_28` (outside the EU) or `K_29`/`K_30` (EU) | art. 17 ust. 1 pkt 4, art. 28b ustawy o VAT |
| Purchase tax point | each payment before the service ends, for the amount paid; the unpaid rest at the end of the service period | art. 19a ust. 8; art. 19a ust. 1, 3 |
| Purchase deduction | the same VAT in the same month, `K_42`/`K_43`, unless `deductible` is false; also when the month is filed or corrected late | art. 86 ust. 2 pkt 4 lit. a, ust. 10b pkt 3 ustawy o VAT; SLIM VAT 2 (2021) dropped the condition of reporting the VAT within three months, and ust. 10i with it |
| Polish invoice deduction | in the month of the later of delivery and receipt, or up to 3 months later (`deduct_in`); under the cash method (yours or the supplier's) each payment's share when paid, never before receipt | art. 86 ust. 10, 10b pkt 1, 10e, 11 ustawy o VAT |
| KSeF receipt | an invoice in KSeF is received on the date its KSeF number was assigned | art. 106na ust. 3 ustawy o VAT |
| Mixed-use car costs | 50% of net and VAT deducted (`deduction: half`) | art. 86a ustawy o VAT |
| Purchase hints | conditions shown under a line, never applied: fuel and a vehicle may be half, accommodation and restaurant services may be none, an expensive line may be a fixed asset; they are not tax decisions, which stay yours | art. 86a, art. 88 ust. 1 pkt 4 ustawy o VAT |
| Catering | catering (PKWiU 56.21, 56.29) gets no hint: whether it is a gastronomic service excluded from the deduction depends on what was bought, which is aga's assumption | art. 88 ust. 1 pkt 4 ustawy o VAT |
| Fixed-asset question | aga asks about a line whose unit net price is above 10,000 PLN: its own round threshold for asking, not a VAT rule | |
| Corrections lowering a deduction | in the month the correction is received | art. 86 ust. 19a ustawy o VAT |
| VAT status | by day, from `vat-status` records: exempt under art. 113 or active (czynny); no record is active. A Polish buyer's invoice is exempt or taxed by the status of the day its services end, the first day of a loss by the limit allowing both; np sales ignore the status | art. 113 ust. 1, 4, 5, 9–11 ustawy o VAT |
| Exemption limit | 200 000 zł to 2025, 240 000 zł from 2026, net, for the previous and the current year; prorated by days in the year a business starts. It counts every sale to a Polish business, exempt or taxed, on the day its services end, in PLN at the art. 31a rate; a correction of a mistake on the sale's day, a later one on its own; never an np sale (taxed abroad) | art. 113 ust. 1, 2, 9, art. 2 pkt 22 ustawy o VAT; the act of 24 June 2025 |
| Passing the limit | the exemption ends with the sale that passes it: each day's exempt sales must fit with every domestic sale completed before it; the record of the loss is yours to write, and an exempt sale that no longer fits is corrected to zero and issued again with VAT | art. 113 ust. 5, 10 ustawy o VAT |
| Excluded services | an exempt record carries your statement that you provide none of the services ust. 13 pkt 2 excludes (legal, advisory, jewellery, debt collection); starting one ends the exemption on its first day, by your word | art. 113 ust. 13 ustawy o VAT |
| Exempt invoice | every line "zw", the net as `P_13_7`, `Zwolnienie/P_19` with `P_19A` "art. 113 ust. 1 ustawy o VAT" (ust. 9 in the start year), no metoda kasowa, no split payment | art. 106e ust. 1 pkt 19 ustawy o VAT |
| VAT while exempt | no JPK_V7M for a month with no day of Polish VAT; VAT-UE as before; nothing deducted on a day of the exemption (bought or deducted then); an import of services owes its VAT on VAT-9M by the 25th of the next month, with no right to deduct it: `P_10`/`P_11` from outside the EU, `P_12`/`P_13` from EU businesses, each rounded once, `P_18` their VAT; a korekta carries the month's figures as they are now, at zero when no import is left | art. 17 ust. 1 pkt 4, art. 99 ust. 7, 9, art. 109 ust. 3 ustawy o VAT; VAT-9M(11) schema (crd.gov.pl/wzor/2025/02/26/13697), periods from March 2025 |
| Month of the loss | its JPK_V7M lists the sales from the loss day on and every import of the month, those before the loss undeducted; VAT-UE the whole month; monthly filing for 12 months from the loss month | art. 99 ust. 3a pkt 1, art. 109 ust. 3 ustawy o VAT |
| Return to the exemption | not before 1 January of the second year after the loss or giving up (2026 also after a 2025 loss by the limit); refused while VAT of a sale is pending under the cash method; a surplus carried into it refunded with the last declaration before it | art. 113 ust. 11 ustawy o VAT; art. 2 of the act of 24 June 2025 |
| VAT surplus | carried to the next month as `P_39` unless a refund is recorded; refund 40 or 180 days from February 2026, 60 or 180 days before | art. 87 ust. 1, 2 ustawy o VAT; 40 days is the basic term from 1 February 2026, with KSeF; check the consolidated act |
| VAT-UE | part E, per buyer VAT ID, sum of net PLN in whole PLN, rounded once per buyer; an invoice cancelled in its own month (mistake corrections to exactly zero in the invoice currency) is left out, any other total at 0 or below is written; a correction is a VAT-UEK(5) with the buyers that differ from what was filed, as filed and as now | art. 100 ustawy o VAT; VAT-UE(5) and VAT-UEK(5) schemas (crd.gov.pl/wzor/2021/01/12/10293, /2021/01/26/10316) |
| ZUS DRA file | KEDU 5.7: the DRA of a payer paying only for themselves, with a granted holiday's two RCA and a Mały ZUS Plus first month's cz. II; a korekta is the whole set again under a higher identifier (01–39); NIP, REGON and PESEL identify the payer | ZUS, EWD 2.27 and its Załącznik nr 1; ZUS guides "ZUS DRA – deklaracja rozliczeniowa", "Ogólne zasady wypełniania i korygowania dokumentów ubezpieczeniowych", the wakacje składkowe and cz. II instructions |
| Ryczałt rate | per invoice item, from `--item-rate`, `--rate`, a settings rule or `ryczalt_rate`, stored at import; an invoice line is split by rate, each rate's net converted separately and reconciled to the invoice total | art. 12 ust. 1 ustawy o zryczałtowanym podatku (rates); every invoice is assumed to be business revenue |
| Exchange differences (różnice kursowe) | for each payment, paid amount (up to the invoice total) × rate for the payment date − the same amount × the invoice's PIT rate; a register line in the payment month at the invoice's ryczałt rates (split in the proportion of its net per rate), booked on an internal document (dowód wewnętrzny) `DW/RK/P/<invoice>` (`/2`, `/3` for the later payments with a difference; a number filed in a closed month is never reused); negative differences reduce revenue; VAT is not affected; stored with the payment, where you may set your own (see [Exchange differences of payments](#exchange-differences-of-payments)); the rate for the payment date is NBP's, right for a payment that stays in the currency; one the bank converts into PLN takes the rate it actually applied, which you set (see [A payment into a PLN account](#a-payment-into-a-pln-account)); under kasowy PIT none for payments up to the two-year deadline, against the deadline rate for later ones | art. 24c ust. 2–4 ustawy o PIT, applied to ryczałt by art. 6 ust. 1c ustawy o zryczałtowanym podatku |
| PPE base | revenue of the month (register, including correction and exchange-difference lines) − social ZUS **paid** in the month − 50% of health **paid** in the month; deductions larger than the revenue carry to the next months of the year, from the carry a closed month was filed with | art. 11 ust. 1 ustawy o zryczałtowanym podatku |
| Deductions with several rates | split in the ratio of the month's revenue per rate; each rate's base rounded to whole PLN, its tax = base × rate unrounded, the tax due the rounded sum | art. 11 ust. 3 ustawy o zryczałtowanym podatku (ratio in the tax year); the month's ratio as iFirma and inFakt apply it to advances |
| Negative revenue at a rate | in a year with several rates, a month whose revenue at a rate is negative (typically an exchange loss with no new revenue at that rate) has no PPE and cannot close; only the deductions wait. A year with one rate carries a negative month with the deductions, as before | no source settles it; art. 6 ust. 1c sets only the tax year of an exchange loss |
| Excess deductions | carried to the next months of the same year; December's carry-out is in the export for PIT-28 | |
| Rounding | base and tax to whole PLN, below 50 groszy down, from 50 groszy up | art. 63 Ordynacji podatkowej |
| Social ZUS | `full`: 60% of the forecast average wage; `preferential`: 30% of the minimum wage; `small_plus`: 50% × (last year's income ÷ business days × 30), each step rounded to grosze, held between those two; sickness only if insured | ustawa o systemie ubezpieczeń społecznych, art. 18a, 18c |
| Labour Fund | due when the full-month social base is at least the minimum wage, also in a partial first month (on its reduced base) | Labour Fund rules for the self-employed (ustawa o rynku pracy); confirm the current article |
| Ulga na start | no social contributions and no Labour Fund until the last day of the 6th full calendar month after the business start; health is due | art. 18 Prawa przedsiębiorców |
| Partial first month | a business that starts on `full` or `preferential` after the 1st: minimum base × days from the start to the month end ÷ the calendar days of the month, rounded to grosze once; every contribution on that base; health is not reduced | art. 18 ust. 9 and art. 20 ust. 1 ustawy o systemie ubezpieczeń społecznych; art. 259 ust. 1, art. 265 ust. 1 ustawy o rynku pracy i służbach zatrudnienia; art. 79 ust. 2, art. 81 ust. 2f ustawy o świadczeniach |
| Preferential ZUS | at most 24 full calendar months after a partial first month, counted from what the records show (a `business_start`, the end of ulga na start), else from `since` or the first record of an unbroken preferential run | art. 18a ustawy o systemie ubezpieczeń społecznych |
| Mały ZUS Plus | one record per calendar year; at least 60 business days in the income year; revenue of the income year up to `small_plus_revenue_limit` × business days ÷ the days of the year; at most 36 months in 60; for ryczałt, the income is the revenue × 0.5 | art. 18c ust. 1, 7, 12 and 13 ustawy o systemie ubezpieczeń społecznych (Dz.U. 2026 poz. 199); ZUS guide "ZUS DRA cz. II / ZUS RCA cz. II" (45 000 → 22 500) |
| Wakacje składkowe | one month per calendar year (`zus-holiday`); an RWS filed (`--applied`) leaves the month ordinary until ZUS grants it; once granted, emerytalne, rentowe, wypadkowe and Fundusz Pracy off the DRA, chorobowe as the decision says, health due; allowed when insured in emerytalne, rentowe and wypadkowe two months before the holiday; the waived amounts are tax-free and not deducted; a grant after the DRA went out needs a korekta, and what was paid beyond it is an overpayment, per fund at most what the holiday takes off | art. 17a, 17b, 32 ust. 2 ustawy o systemie ubezpieczeń społecznych (Dz.U. 2024 poz. 863); art. 21 ust. 1 pkt 160 ustawy o PIT with art. 10 ustawy o zryczałtowanym podatku; ZUS on the RWS, a refusal and a late grant (PARP event 3495, 2026) |
| ZUS credit | a part of a month's contributions ZUS settled from an overpayment (`zus-paid --credit`): counted for the month's dues, neither deducted in the PPE nor counted in the revenue the health bracket follows; at most the overpayments the books show for other months, less the credits recorded | no ruling aga knows on a credited overpayment; see the open questions |
| Health (ryczałt) | bracket chosen by revenue less the social contributions paid: `current-year` mode from January through the month, `previous-year` mode the whole previous year; amount = rate × (bracket fraction × Q4 average wage of the previous year, rounded to grosze), all from the month's own calendar year: for ryczałt the new GUS figure applies from the January contribution (January 2026 uses Q4 2025), unlike the February–January health year of skala and liniowy; settled in the April DRA of the next year, on an annual base of months × fraction × wage rounded once | art. 79 ust. 1 pkt 4, art. 81 ust. 2h, 2i ustawy o świadczeniach; ZUS guide "ZUS DRA – deklaracja rozliczeniowa" (2026 edition) |
| DRA korekta | a closed month's DRA is corrected for a status, holiday, rate, parameter or health-mode change, a previous-year-mode revenue change, or a changed April settlement; revenue found late in the `current-year` mode is counted in the next DRA and the rozliczenie roczne instead, and the closed month keeps its filed health | ZUS, "Zasady korygowania składki zdrowotnej wykazanej w dokumentach miesięcznych i w rocznym rozliczeniu" |
| Books start | months before `opening.json` `start` are outside the books: their invoices give no register line, but payments from the start on give exchange differences; ZUS paid from the start on is deducted in its payment month; register lp, PPE carry and health basis continue from the opening balances | |
| Deadlines | PPE and DRA on the 20th, JPK_V7M and VAT-UE on the 25th of the next month; not moved for weekends and holidays (`nominal`) | |

### Open questions for your accountant

- **"Odwrotne obciążenie" on np I:** aga writes `P_18` 1 on every invoice of services to a
  business outside the EU, as on one to an EU business; art. 106e ust. 1 pkt 18 asks for it when
  the buyer settles the VAT or a tax of that kind, which its country's law decides. Is 1 right for
  your buyers?
- **A payment before the invoice:** under the cash method aga taxes a payment received after the
  services ended and before the invoice was issued on its own day, before the invoice exists (its
  reading of art. 21 ust. 1); under kasowy PIT it is revenue on that day (art. 14c). Is that
  right?

- **A ZUS deduction missed in a closed month:** aga takes ZUS paid in a closed month into that
  month's PPE, as a korekta. An interpretation of 2007 (IBPB1-415-100/07) allowed a deduction
  left out of one month to be taken in a later month of the same year instead. Which do you follow?

- **The issue date of the rate:** KSeF takes an invoice as issued on the day it is sent (art. 106na
  ust. 1), while its `P_1` may be earlier; for the rate of a Polish invoice in another currency issued
  before its tax point (art. 31a ust. 2) aga takes `P_1` and refuses to send when the send day would
  give another rate. An interpretation (0112-KDIL1-2.4012.611.2022.2.DS) took the send day; the KSeF
  2.0 handbook takes `P_1` by the offline24 route. Which do you follow?
- **Annex 16 from 2027:** the VAT act of 4 September 2026 is reported to make buyers of intangible
  services (software, consulting and others, a new annex 16) jointly liable for the VAT from 2027
  unless they pay by split payment. Is a buyer paying only the VAT of an invoice in another currency
  by split payment, as `--vat-in-pln` lets it, released? aga has read secondary sources only.

- **Day 180 of the cash method:** aga counts the day the services end as day 1, so the rest of an
  invoice for October unpaid on 28 April is taxed then (art. 21 ust. 1 pkt 2). Is it day 0?
- **A correction as a whole:** aga classifies a Polish correction by its base and VAT together,
  and refuses one that raises the one and lowers the other. Is that right, and how is such a
  correction handled?
- **Invoice-date tax point:** rent, leasing, telecom, security and stała obsługa prawna i
  biurowa are taxed at the invoice date (art. 19a ust. 5 pkt 4); aga taxes every Polish sale at
  the end of its services. Does any of your services fall there?

- **Kasowy PIT at a switch and after two years:** the default `keep_accrual` for a December
  service invoiced in a cash January, and the exchange difference of a payment after the two-year
  deadline, are aga's readings of art. 14c, art. 5 of Dz.U. 2024 poz. 1593 and art. 24c; no
  ruling was found for either.
- **A bank's conversion under kasowy PIT:** a payment in the currency that the bank converts into
  PLN is revenue at NBP's rate of the business day before it (art. 11a), and aga books no
  exchange difference. Art. 24c compares the rate the bank actually applied with that rate, and
  they may differ; no ruling was found. Is there a difference, and how is it booked?

- **JPK_EWP rows aga derives:** an exchange difference on an internal document names no
  counterparty and no KSeF number (the 2025 register regulation, Dz.U. 2025 poz. 1294, leaves the
  counterparty empty for revenue on an internal document); a correction invoice's row carries its
  own number and KSeF number and the original's buyer; a `books correct` row carries the corrected
  invoice's number, KSeF number and buyer, because those corrections are per invoice (they may
  include its exchange differences); K_7 holds the VAT ID without its country prefix;
  `LiczbaWierszy` counts XML rows, so a line at two rates counts twice.

- **Deductions with several rates, monthly:** art. 11 ust. 3 sets the ratio "w roku podatkowym";
  aga uses the month's ratio for each advance, as iFirma and inFakt do. The annual PIT-28 split
  on the year's ratio is not computed yet.
- **Negative revenue at one of several rates:** for example an exchange loss at 8.5% in a month
  whose only new invoice is at 12%. aga blocks the month. Candidates: carry the loss to the next
  revenue at the same rate (aga's preferred automation), or net it into the month's other rates.
- **Exchange differences of an invoice with several rates:** aga splits them in the proportion
  of the invoice's net per rate.

- **Health bracket basis for ryczałt:** aga counts the month's own revenue and subtracts the
  social contributions paid (by payment date) from January through the month. The rule lives in
  `healthBasis`. The DRA's block XI 13 (the revenue of the year so far) and XII 22 (the year's
  revenue) carry this basis, the figure the bracket is chosen by; ZUS's examples show plain
  revenue where nothing is deducted.
- **ZUS DRA block XI 14:** aga marks the previous-year declaration in every DRA of a
  previous-year-mode year, not only in the first.
- **ZUS DRA korekta of a holiday month:** aga sends the DRA and both RCA again, and a withdrawn
  holiday's RCA with its amounts at 0.00.
- **Rozliczenie roczne:** aga counts a month when a ZUS status is in force (or, before the
  books, every month); a suspension (zawieszenie) before the books is not known to it.
- **Correction invoices of np services:** art. 29a ust. 13 speaks of an invoice "z wykazanym
  podatkiem"; aga applies its timing (a decrease agreed later in the month of the correction) to
  invoices of art. 28b services, which show no Polish tax. It also takes a later correction's issue
  date as the date its cause arose (ust. 17), and puts a later decrease in VAT-UE of its own month,
  which may then hold a negative sum for the buyer; `books vat-ue` writes it as it is and warns.
  Is a negative `P_Uc` in that month right, or should the decrease go to a VAT-UEK of the
  original month?
- **VAT-UE total at 0:** a buyer whose contributions in a month net or round to zero, other than an
  invoice cancelled in its own month: aga writes the row at 0 and warns. Or should there be no
  row? Separately rounded PLN amounts can also leave a small residual of a true cancellation.
- **Error corrections:** correcting in the original period (art. 14 ust. 1m PIT) or carrying into
  the current month (`books correct --target`).
- **JPK_V7M GTU code:** whether one applies to your service; aga writes what `jpk_gtu` says.
- **`BFK` on an import of services:** the brochure gives `BFK` to an invoice issued outside KSeF
  where KSeF is not mandatory; aga puts it on both rows of a foreign supplier's invoice, the sales
  row of the self-assessed VAT included.
- **Ulga na start:** the end for a business started mid-month (aga: the partial month plus 6
  full months), and giving it up early (aga requires the next status right after it ends).
- **Labour Fund on Mały ZUS Plus:** aga charges it only on a base of at least the minimum wage.
- **Preferential to Mały ZUS Plus:** aga allows it in any month; usually it is January or right
  after the 24 months end.
- **An overpayment after a late holiday grant:** aga deducts social contributions in the month
  you paid them and never deducts a credit, so a payment for a holiday month stays deducted after
  the grant turns it into an overpayment, and the contributions ZUS settles from it for a later
  month are deducted nowhere. Should the overpayment be added back to revenue, when ZUS credits it
  and when it refunds it? No ruling aga knows settles it; aga records no refund.
- **Wakacje składkowe before the books:** for the two months before a holiday that come before the
  first ZUS status, aga assumes you were insured, with that status's sickness insurance; sickness
  insurance counts by whole months.
- **Import of services in JPK_V7M:** `K_27`/`K_28` for services from outside the EU and
  `K_29`/`K_30` for services from EU VAT taxpayers (art. 28b), `K_42`/`K_43` for the deduction;
  the advance-payment tax point for subscriptions paid up front (art. 19a ust. 8).
- **Rounding of P_43:** rounding each total to whole PLN can make `P_43` 1 PLN above `P_28` +
  `P_30`; aga carries that as surplus.
- **Purchase rows in the ewidencja:** the purchase date and receipt date (aga:
  `received_date`), the supplier VAT ID format, and whether a marker applies to imported
  services.
- **Cash method:** aga assumes `vat_method: cash` does not change reverse-charge purchases.
- **Quarterly filing after the 12 months:** whether quarterly filing on the cash method starts
  with the first full quarter after the 12 months of art. 99 ust. 3a pkt 1, or covers the rest of
  the quarter they end in. aga does not decide it: the settings period's `from` carries your
  answer.
- **Past periods filed monthly:** whether months filed as JPK_V7M when JPK_V7K was due are filed
  again as JPK_V7K first filings or as korekty (`CelZlozenia`). aga writes no JPK_V7K over a
  month filed as JPK_V7M; `books jpk-v7k --figures` prints a past quarter's figures for refiling it
  elsewhere.
- **Right to deduct:** aga assumes you are a czynny podatnik VAT with full right to deduct
  unless a purchase says `"deductible": false`.
- **`K_42` for half-deducted lines:** aga puts 50% of the net there, not the full net.
- **Supplier's tax point:** aga uses `sale_date`; rent, telecom and utilities are taxed at the
  invoice date (art. 19a ust. 5 pkt 4), so check their deduction month.
- **Your own cash method:** aga deducts in the payment month (art. 86 ust. 10e) and does not
  offer `deduct_in` then, although art. 86 ust. 11 may allow it.
- **Purchase row markers:** `BFK` for an invoice outside KSeF, `MK` for a supplier on the metoda
  kasowa.
- **Correction lowering a deduction:** aga uses the month it is received (art. 86 ust. 19a).

- **The month the exemption is lost:** aga's JPK_V7M of that month starts with the day the
  exemption ends (art. 109 ust. 3 leaves an exempt taxpayer out of the ledger): the exempt sales
  before it are not `K_10` rows, the np sales completed before it are not in `K_11`/`K_12`, and the
  month's imports of services are all in it (art. 99 ust. 9's VAT-9M is for a month with no
  declaration), those of the exempt days undeducted. None of it moves the tax to pay; ask whether
  the office expects the exempt days' sales in it too.
- **IT consulting under art. 113 ust. 13:** "usługi w zakresie doradztwa" exclude the exemption,
  and IT consulting (PKWiU 62.02) is often taken for doradztwo, programming (62.01) not. aga takes
  your statement on the record; ask whether your services are among them.
- **Corrections and the limit:** aga counts a correction of a mistake on the corrected sale's
  day, one of a later cause (a discount) on its own day. Ask whether the office counts them so.
- **A payment of an exempt sale before its services end:** aga refuses one in an earlier month,
  as it counts an exempt sale on the day its services end. Ask whether such a payment counts
  toward the limit when received.
- **A surplus at a return to the exemption:** aga asks for the whole surplus to be refunded in the
  last declaration before the exemption. Ask whether it may wait for the next active period
  instead.
- **Assets at a return (art. 91 ust. 7):** VAT deducted on equipment still used may have to be
  corrected once the sales are exempt; aga keeps no list of assets.
- **The registration after a loss:** aga takes the change from zwolniony to czynny as the
  registration from which art. 99 ust. 3a pkt 1 keeps the filing monthly for 12 months. Ask
  whether it is one.

## Not in phase 1

- invoices of goods, invoices to consumers, invoices to buyers in Greece, np I to an EU business
  from aga (art. 28e and similar; a sale issued elsewhere np I to an EU VAT ID is booked as it
  says), sales exempt under art. 43, invoices to a JST or a VAT
  group (GV) member, advances and advance invoices, a foreign buyer with a fixed establishment in
  Poland (or a Polish NIP without a seat here, other than reverse charge by its EU VAT ID), a
  Polish invoice in another currency paid in PLN as a whole (an invoice in euro paid in złoty), or
  whose lines convert at different rates, or issued by aga in a currency whose NBP rate has more
  than six decimals (IDR), a correction of the rate alone, the rate of an advance invoice
  (`KursWalutyZ`), a payment of an np service before its invoice (art. 19a ust. 8 through art. 109
  ust. 3a: aga converts the whole invoice at one rate), amount corrections of a Polish sale after part of its VAT
  was taxed (a payment before its services ended, or under the cash method any payment or day 180),
  Polish invoices through `fa draft`, `fa xml` and `ksef send`, a Polish invoice issued outside KSeF
  after the books' first KSeF invoice, a payment of a Polish sale in a month before its services
  ended with no advance invoice before it, sales the books cannot hold (np II to a Polish NIP,
  Polish VAT to an EU VAT ID, a NIP buyer abroad, goods lines), reading a Polish sale's PDF;
  correction invoices (faktury korygujące) of invoices issued elsewhere or booked under kasowy PIT,
  collective corrections (art. 106j ust. 3), recording the refund of an overpayment, and offline
  modes
- VAT-9M(10) for periods before March 2025 (a note gives its figures), `P_19` (art. 108d), and
  `P_14` to `P_17` (goods and services of art. 17 ust. 1 pkt 5 and 8); a month closed with a
  JPK_V7M that the VAT status makes exempt all month later (its JPK_V7M korekta to zero and first
  VAT-9M are filed by hand, `vat_status_side`); the correction of deducted VAT at a return to the
  exemption (art. 91 ust. 7) and the deduction after a loss (ust. 7a–7d); a loss or a return inside
  a quarter filed quarterly; a direct correction of an exempt invoice to a taxed one (correct it to
  zero and issue it again); a payment of an exempt sale in a month before its services end; the
  daily sales record of art. 109 ust. 1 (`books vat-limit` lists what the books hold, not a record
  kept on time); `K_10` rows; the exemption of art. 113a (sellers seated in another member state)
- goods (import, WNT); partial
  deduction by proportion (art. 90); deducting more than 3 months late (korekta, art. 86 ust. 13);
  the domestic reverse charge (`oo`) and `np I`/`np II` lines; correcting the deduction of an
  invoice unpaid after 90 days (art. 89b); the 25-day refund; the
  wykaz środków trwałych and its JPK_ST file; your own faktury korygujące as documents
- JPK_V7M(2) and older structures, for periods before February 2026; sending JPK and VAT-UE files
  and reading their UPO (Klient JPK WEB and the e-Deklaracje XML tool do); VAT-UE parts C, D and F
  (goods, call-off stock)
- PIT-28; moving deadlines for weekends and holidays
- KPiR (księga przychodów i rozchodów) for skala and liniowy: the next feature after the ryczałt
  register
- ZUS: proportional contributions for a partial month other than the business's first (closing,
  suspension), sickness insurance from a day inside a month, DRA title codes for a right to a pension
  or a disability, ZUS documents for other insured persons (RCA, RSA, RPA), sending a KEDU file
  and reading its UPD, filing the RWS, a refund of an overpayment (RZS-P) and adding a refunded
  contribution back to revenue, Labour Fund
  exemptions other than the base rule (age, after parental leave), collaborators
