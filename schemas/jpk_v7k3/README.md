# JPK_V7K(3) XML schema

The official schema of the quarterly VAT file JPK_V7K(3) with the VAT-7K(17) declaration
(`kodSystemowy="JPK_V7K (3)"`, `wersjaSchemy="1-0E"`, namespace
`http://crd.gov.pl/wzor/2025/12/19/14089/`), required for periods from February 2026, and the CRD
schemas it imports, downloaded on 2026-11-14 from crd.gov.pl (published by MF on 19 December
2025, beside JPK_V7M(3); see https://www.podatki.gov.pl/aktualnosci/nowe-wzory-struktur-jpk_vat-dostepne-na-epuap).
The three imports are the same files as in `schemas/jpk_v7m3`.

The only change is `schemaLocation`: absolute `http://crd.gov.pl/...` URLs are rewritten to the
file names in this directory, so `xmllint --nonet` validates offline. Line endings are kept as
published (`KodyKrajow_v13-0E.xsd` has CRLF); `.gitattributes` marks the files `-text`.

`embed.go` exposes the set as `jpkv7k3schema.FS`.

| File | Source | Upstream SHA-256 | Vendored SHA-256 |
|---|---|---|---|
| `schemat.xsd` | https://crd.gov.pl/wzor/2025/12/19/14089/schemat.xsd | `3e7b70f30debf7ffe35127ac694b465004a45c0786b3267a92d91c7c29595d34` | `e549b1e6a1b773566a0f94c646e54918996ebc7db9b3665ca73feddef63bc1e8` |
| `KodyKrajow_v13-0E.xsd` | http://crd.gov.pl/xml/schematy/dziedzinowe/mf/2023/09/06/eD/KodyKrajow/KodyKrajow_v13-0E.xsd | `447efc6e1a84de71d433666c60635856b8e01f090e5eedb3410b1afe545f8117` | `447efc6e1a84de71d433666c60635856b8e01f090e5eedb3410b1afe545f8117` |
| `KodyUrzedowSkarbowych_v8-0E.xsd` | http://crd.gov.pl/xml/schematy/dziedzinowe/mf/2022/01/05/eD/KodyUrzedowSkarbowych/KodyUrzedowSkarbowych_v8-0E.xsd | `af27f583ea1ceb44ed37e0ec0d9bfdf2bfda74aadd5841ccbf0fc241175c2e91` | `af27f583ea1ceb44ed37e0ec0d9bfdf2bfda74aadd5841ccbf0fc241175c2e91` |
| `StrukturyDanych_v12-0E.xsd` | http://crd.gov.pl/xml/schematy/dziedzinowe/mf/2022/09/13/eD/DefinicjeTypy/StrukturyDanych_v12-0E.xsd | `01c45f7515f46cfa9bec843feef1409c126af3bee4d4e25f0325ae6323a9d512` | `01c45f7515f46cfa9bec843feef1409c126af3bee4d4e25f0325ae6323a9d512` |

## Differences from JPK_V7M(3)

`schemat.xsd` differs from `schemas/jpk_v7m3/schemat.xsd` only in the namespace and these
declarations; the ledger (`Ewidencja`: rows, fields, control sums) and every P_ field of the
declaration are the same:

- the file's `KodFormularza` has `kodSystemowy="JPK_V7K (3)"` (`WariantFormularza` 3 in both)
- the declaration's `KodFormularzaDekl` is `VAT-7K` with `kodSystemowy="VAT-7K (17)"`, and
  `WariantFormularzaDekl` is 17
- the declaration's header has one element more after the variant: `Kwartal` (`etd:TKwartal`, 1
  to 4)
- the file's header keeps `Rok` and `Miesiac`: each file is a month's, and the declaration in the
  quarter's third month's file names its quarter in `Kwartal`
- `Deklaracja` and `Ewidencja` are optional (`minOccurs="0"`) in both, so a month without the
  declaration, and a korekta of one part, are the same shape as in JPK_V7M(3)

To refresh after a schema update: download the closure again, rewrite only the
`schemaLocation` attributes, update this table, and run `go test ./schemas/jpk_v7k3`, which
checks the vendored hashes against this table.
