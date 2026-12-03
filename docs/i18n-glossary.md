# Glossary: Polish terms in English output

aga prints in English or Polish. In English output, Polish tax and ZUS terms stay in Polish
when they name something you will meet in that form: a declaration, a system, a register, a
ZUS scheme, a label on a form. Everything else is translated.

**Status column:** `keep` = printed in Polish in both languages; `translate` = translated in
English; `both` = translated, with the Polish term in parentheses the first time a screen uses
it (for example `health contribution (składka zdrowotna)`).

Command names, flags, JSON fields and values (`--type small-plus`, `"zus_type": "preferential"`)
never change with the language.

## Declarations, registers, systems and identifiers

| Polish | Status | English output | Where aga shows it |
|---|---|---|---|
| ZUS | keep | ZUS | everywhere |
| ZUS DRA | keep | ZUS DRA | period show, zus-check, deadlines |
| KSeF, numer KSeF | keep | KSeF, KSeF number | import, set-ksef, JPK rows |
| NIP | keep | NIP | init, invoices |
| NBP (kurs średni NBP, tabela A) | keep | NBP rate, table A | fx-fetch, period show |
| JPK_V7M (P_11, P_12, K_11, K_12) | keep | JPK_V7M | period show |
| VAT-UE (część E) | keep | VAT-UE part E | period show |
| VAT-UEK (korekta informacji podsumowującej) | keep | VAT-UEK | books vat-ue, aga next |
| VAT-9M (deklaracja podatnika zwolnionego z importem usług) | keep | VAT-9M | books vat-9m, period show, aga next; feminine in Polish, as a deklaracja ("VAT-9M za 2026-10", "złóż ją") |
| BYŁO, JEST (VAT-UEK) | keep | BYŁO, JEST | docs: a row as filed and as it is now |
| e-Deklaracje (narzędzie do wysyłki XML) | keep | the e-Deklaracje XML tool | books vat-ue, aga next |
| KEDU (Kolekcja Elektronicznych Dokumentów Ubezpieczeniowych) | keep | KEDU | books zus-dra |
| ePłatnik (eZUS) | keep | ePłatnik | books zus-dra, aga next |
| ZUS DRA cz. II | keep | DRA cz. II | books zus-dra: Mały ZUS Plus figures of a year |
| ZUS RCA (imienny raport miesięczny) | keep | RCA | books zus-dra: a holiday month's reports |
| ZUS ZIPA (zgłoszenie zmiany danych identyfikacyjnych płatnika) | keep | ZIPA | docs: what ePłatnik drafts when block II differs from the registration |
| identyfikator deklaracji (NN MM RRRR) | translate | identifier | books zus-dra --identifier |
| dane autoryzujące | keep | dane autoryzujące | books vat-ue help |
| PPE (ryczałt od przychodów ewidencjonowanych, zaliczka) | keep | PPE | period show, deadlines |
| PIT-28 | keep | PIT-28 | carry-out note |
| BFK (oznaczenie JPK) | keep | BFK | JPK rows |
| GTU | keep | GTU | docs |
| JDG (jednoosobowa działalność gospodarcza) | keep | JDG | docs, help |
| ewidencja przychodów | keep | ewidencja przychodów | period show heading, register CSV |
| lp. (liczba porządkowa) | keep | lp | register column |

## Tax regime and ZUS schemes

| Polish | Status | English output | Notes |
|---|---|---|---|
| ryczałt (od przychodów ewidencjonowanych) | keep | ryczałt | the tax regime; "lump-sum tax" is not used |
| stawka ryczałtu | both | ryczałt rate | init, PPE line |
| pełny ZUS | keep | pełny ZUS | the `full` type |
| preferencyjny ZUS (mały ZUS) | keep | preferencyjny ZUS | the `preferential` type |
| ulga na start | keep | ulga na start | the `start_relief` type |
| Mały ZUS Plus | keep | Mały ZUS Plus | the `small_plus` type |
| wakacje składkowe | keep | wakacje składkowe | the `zus-holiday` record; plural in every language |
| RWS (wniosek o wakacje składkowe) | keep | RWS | zus-holiday notes |
| ubezpieczenie chorobowe (chorobowe) | both | sickness insurance (chorobowe) | zus-status, zus-check notes |
| składki społeczne | both | social contributions (składki społeczne) | DRA lines, PPE deduction |
| składka zdrowotna | both | health contribution (składka zdrowotna) | DRA lines, PPE deduction |
| Fundusz Pracy | keep | Fundusz Pracy | today printed as "Labour Fund"; under wakacje składkowe it is waived (zwolniony), not financed by the budget |
| podstawa wymiaru składek | both | contribution base (podstawa wymiaru) | "social base" today |
| przeciętne wynagrodzenie, minimalne wynagrodzenie | translate | average wage, minimum wage | params, Mały ZUS Plus base |
| dochód (Mały ZUS Plus) | both | income (dochód) | Mały ZUS Plus figures |
| okres wyczekiwania | keep | okres wyczekiwania | docs only |
| zawieszenie działalności | both | suspension (zawieszenie) | `--days` help |

## Invoices, VAT and corrections

| Polish | Status | English output | Notes |
|---|---|---|---|
| faktura | translate | invoice | everywhere |
| korekta (faktura korygująca, korekta deklaracji) | keep | korekta | correct, amend, korekta_needed |
| przychód | translate | revenue | PPE line, register |
| różnice kursowe | both | exchange differences (różnice kursowe) | register lines, period show |
| odwrotne obciążenie | keep | odwrotne obciążenie | today printed as `reverse_charge` |
| metoda kasowa | both | cash method (metoda kasowa) | init, settings |
| obowiązek podatkowy (moment) | both | tax point (obowiązek podatkowy) | VAT rows |
| import usług | both | import of services (import usług) | JPK_V7M purchase rows |
| VAT naliczony | both | deduction (VAT naliczony) | JPK_V7M purchase rows |
| nadwyżka (podatku naliczonego nad należnym) | both | VAT surplus (nadwyżka) | period show |
| środki trwałe | both | fixed asset (K_40/K_41) | import preview |
| zwrot VAT | both | refund (zwrot) | vat-refund, period show |
| nadwyżka przeniesiona (P_62) | translate | carried to the next month | period show |
| metoda kasowa (purchases) | keep | metoda kasowa (MK) | import preview, purchase rows |
| kwota do zapłaty (P_51) | translate | VAT due | period show; Polish "VAT do zapłaty", not "VAT należny" (output VAT) |
| okres rozliczeniowy, miesiąc | translate | month, period | everywhere |
| termin | translate | due | deadlines |
| odliczenia (od ryczałtu) | translate | deductions | PPE carry |
| VAT płatny w PLN | translate | VAT payable in PLN | the term `vat_in_pln` of a Polish invoice in another currency: client add/set, the draft and its preview; the PLN account's `OpisRachunku` on the invoice is "VAT w PLN" in Polish whatever the copy's language |
| kwota podatku w PLN (P_14_xW) | translate | VAT in PLN | a Polish invoice in another currency: preview, print, period show |
| kurs waluty (KursWaluty) | translate | exchange rate | the rate an invoice in another currency prints for its VAT; NBP's table A |
| przejąć (fakturę z KSeF) | translate | take over (from KSeF) | invoice issue, fetch, book: the books take an invoice KSeF has whose record of sending they lost; aga is neuter: "aga przejęło fakturę z KSeF" |
| zwolnienie podmiotowe z VAT (art. 113) | both | exempt from VAT (art. 113), the exemption | vat-status, vat-limit, the close step; the record's `exempt` never changes |
| podatnik VAT czynny, podatnik VAT zwolniony | both | active (czynny), exempt | vat-status; the VAT-R wording stays Polish ("podatnik VAT czynny") |
| limit zwolnienia | translate | the limit, the art. 113 limit | vat-limit, period show, invoice issue |
| utrata zwolnienia, rezygnacja, powrót | translate | the loss (`limit`, `excluded`), giving up (`resigned`), a return (`return`) | the causes; the values never change |
| zw (P_12) | keep | zw | the invoice line and the print (`zw./ex.`) |
| VAT-R (zgłoszenie rejestracyjne, aktualizacja) | keep | VAT-R | vat-status's next lines |

## Decisions

1. **Fundusz Pracy:** kept in Polish everywhere; "Labour Fund" is no longer printed.
2. **pełny / preferencyjny ZUS:** kept in Polish; "full" and "preferential" stay only as
   command and JSON values.
3. **odwrotne obciążenie:** kept in Polish, as printed on the invoice.
4. **The `both` style:** the Polish term in parentheses the first time a screen uses it.
5. **Scheme names are never declined.** In a sentence where Polish grammar would decline them
   (after "po"), put the noun "status" before the name and decline that: "po statusie pełny
   ZUS".
6. **The program is `aga`, the product is Agnieszka.** Where the program acts or is spoken of
   in output, help or docs, it is `aga`: lowercase, also at the start of a sentence, never
   declined, and neuter in Polish ("aga zaksięgowało", "oddaje je aga, które wylicza").
   Agnieszka appears only where the product itself is named (the root and version help, the
   README, the license, the `SystemInfo` of an invoice, the `program` element of a KEDU file);
   there it declines as a feminine given name in Polish ("kompilacji Agnieszki").
7. **Answers are the same in every language.** A question takes the English letters and words
   in Polish output too: a yes/no question asks `[y/N]` and takes only `y` or `yes` as yes; the
   purchase walk takes `y`, `s`, `N` and `q` (and `yes`, `skip`, `no`, `quit`). The Polish prompt
   names them with Polish words ("y tak, s pomiń, N nie teraz, q koniec"); Polish letters (`t`,
   `p`, `k`) and words (`tak`, `nie`) are not answers. Decided on 2026-12-03 ("must be only yes
   or no"); until then Polish output also took `t`, `tak`, `p`, `pomiń`, `nie`, `k` and `koniec`.

## Adding or changing a string

1. Wrap the English text where it is defined: `i18n.Sprintf`, `i18n.Fprintf`, `i18n.Errorf` for
   output and errors, `i18n.T` for text that is not formatted (labels, help texts),
   `i18n.N` for text with a count (plural forms), and `i18n.M` / `i18n.NewError` for text
   that is also written to a file (it stays English there and shows translated).
2. Add the Polish entry to `internal/i18n/catalog_pl.go`, following this glossary. A count uses `Plural{One, Few, Many, Other}`.
3. Run `go test ./internal/i18n`. It fails on a string without a translation, a translation
   whose format verbs differ from the English, an unused entry, and untranslated text printed
   anywhere in the module. Text that is data (paths, example commands, file names) goes on the
   allow-list in `catalog_test.go`.
