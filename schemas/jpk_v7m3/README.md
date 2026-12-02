# JPK_V7M(3) XML schema

The official schema of the monthly VAT file JPK_V7M(3) with the VAT-7(23) declaration
(`kodSystemowy="JPK_V7M (3)"`, `wersjaSchemy="1-0E"`, namespace
`http://crd.gov.pl/wzor/2025/12/19/14090/`), required for periods from February 2026, and the CRD
schemas it imports, downloaded on 2026-11-05 from crd.gov.pl (published by MF on 19 December
2025; see https://www.podatki.gov.pl/aktualnosci/nowe-wzory-struktur-jpk_vat-dostepne-na-epuap).
`KodyUrzedowSkarbowych_v8-0E.xsd` is the same file as in `schemas/jpk_ewp4`.
`StrukturyDanych_v12-0E.xsd` imports nothing.

The only change is `schemaLocation`: absolute `http://crd.gov.pl/...` URLs are rewritten to the
file names in this directory, so `xmllint --nonet` validates offline. Line endings are kept as
published (`KodyKrajow_v13-0E.xsd` has CRLF); `.gitattributes` marks the files `-text`.

`embed.go` exposes the set as `jpkv7m3schema.FS`.

| File | Source | Upstream SHA-256 | Vendored SHA-256 |
|---|---|---|---|
| `schemat.xsd` | https://crd.gov.pl/wzor/2025/12/19/14090/schemat.xsd | `1870324001ba1318f0535841b963571e970b45ef32ba5ca3d433f0dc5da412df` | `68fa98b7d377598056abef578b8d0fc0e2877ef5ddccd472f982fbfdda421d16` |
| `KodyKrajow_v13-0E.xsd` | http://crd.gov.pl/xml/schematy/dziedzinowe/mf/2023/09/06/eD/KodyKrajow/KodyKrajow_v13-0E.xsd | `447efc6e1a84de71d433666c60635856b8e01f090e5eedb3410b1afe545f8117` | `447efc6e1a84de71d433666c60635856b8e01f090e5eedb3410b1afe545f8117` |
| `KodyUrzedowSkarbowych_v8-0E.xsd` | http://crd.gov.pl/xml/schematy/dziedzinowe/mf/2022/01/05/eD/KodyUrzedowSkarbowych/KodyUrzedowSkarbowych_v8-0E.xsd | `af27f583ea1ceb44ed37e0ec0d9bfdf2bfda74aadd5841ccbf0fc241175c2e91` | `af27f583ea1ceb44ed37e0ec0d9bfdf2bfda74aadd5841ccbf0fc241175c2e91` |
| `StrukturyDanych_v12-0E.xsd` | http://crd.gov.pl/xml/schematy/dziedzinowe/mf/2022/09/13/eD/DefinicjeTypy/StrukturyDanych_v12-0E.xsd | `01c45f7515f46cfa9bec843feef1409c126af3bee4d4e25f0325ae6323a9d512` | `01c45f7515f46cfa9bec843feef1409c126af3bee4d4e25f0325ae6323a9d512` |

To refresh after a schema update: download the closure again, rewrite only the
`schemaLocation` attributes, update this table, and run `go test ./schemas/jpk_v7m3`, which
checks the vendored hashes against this table.
