# VAT-9M(11) XML schema

The official schema of VAT-9M(11), the VAT declaration of a taxpayer who is not a czynny VAT
payer but owes VAT on an import of services or another purchase it taxes (art. 99 ust. 9)
(`kodSystemowy="VAT-9M (11)"`, `wersjaSchemy="1-0E"`, namespace
`http://crd.gov.pl/wzor/2025/02/26/13697/`), with the CRD schemas it imports. VAT-9M(11) is
in force from 1 April 2025, for periods from March 2025 (Dz.U. 2025 poz. 131, zał. 2); the
form found through e-dek.pl's VAT-9M page. Periods before March 2025 take VAT-9M(10)
(`/wzor/2020/09/22/9927/`), which aga does not write.

`StrukturyDanych_v12-0E.xsd` and `KodyUrzedowSkarbowych_v8-0E.xsd` are the same files as in
`schemas/jpk_v7m3` (a test keeps them so); `StrukturyDanych_v12-0E.xsd` imports nothing.
`ORD-ZU(3)_v10-0E.xsd`, the justification of a korekta, is imported by the form but never
written by aga (a korekta needs no ORD-ZU since 2016, art. 81 Ordynacji podatkowej).

Downloaded on 2026-11-26. crd.gov.pl served `vat-9m.xsd` and `StrukturyDanych_v12-0E.xsd`
itself; for the other two it redirects to epuap.gov.pl, which could not be reached that day.
`KodyUrzedowSkarbowych_v8-0E.xsd` was copied from `schemas/jpk_v7m3`, downloaded from the same
URL on 2026-11-05. `ORD-ZU(3)_v10-0E.xsd` was taken from two unrelated repositories on GitHub
(`wikunia-pura/statement_converter` and `FilipMLipinski/Tax-Assistant`), each of which rewrote
its one `schemaLocation` differently; with the absolute URL restored both give the same
bytes, whose hash is given as the upstream one below. Its line endings are LF as both
repositories have them, which git may have normalized. Replace it with crd.gov.pl's copy when
epuap.gov.pl answers, checking the hash.

The only change is `schemaLocation`: absolute `http://crd.gov.pl/...` URLs are rewritten to the
file names in this directory, so `xmllint --nonet` validates offline. Line endings are kept as
published (`StrukturyDanych_v12-0E.xsd` has CR); `.gitattributes` marks the files `-text`.

`embed.go` exposes the set as `vat9m11schema.FS`, with the root `VAT9M`.

| File | Source | Upstream SHA-256 | Vendored SHA-256 |
|---|---|---|---|
| `vat-9m.xsd` | http://crd.gov.pl/wzor/2025/02/26/13697/schemat.xsd | `2f385fa3152fc3354b45c522cc994eac8113bd3a0c0edc9eeb12a78141a31715` | `6e593ce23a2a19828b6c0423880fa17ab6d760d73ab99175ed27fce71e73c364` |
| `StrukturyDanych_v12-0E.xsd` | http://crd.gov.pl/xml/schematy/dziedzinowe/mf/2022/09/13/eD/DefinicjeTypy/StrukturyDanych_v12-0E.xsd | `01c45f7515f46cfa9bec843feef1409c126af3bee4d4e25f0325ae6323a9d512` | `01c45f7515f46cfa9bec843feef1409c126af3bee4d4e25f0325ae6323a9d512` |
| `KodyUrzedowSkarbowych_v8-0E.xsd` | http://crd.gov.pl/xml/schematy/dziedzinowe/mf/2022/01/05/eD/KodyUrzedowSkarbowych/KodyUrzedowSkarbowych_v8-0E.xsd | `af27f583ea1ceb44ed37e0ec0d9bfdf2bfda74aadd5841ccbf0fc241175c2e91` | `af27f583ea1ceb44ed37e0ec0d9bfdf2bfda74aadd5841ccbf0fc241175c2e91` |
| `ORD-ZU(3)_v10-0E.xsd` | http://crd.gov.pl/xml/schematy/dziedzinowe/mf/2022/09/13/eD/ORDZU/ORD-ZU(3)_v10-0E.xsd | `96a082b43f32dc44a65f0a08fa360e8972aa855b6b38e5168590f257ae2bbcd5` | `7fa3230b46e092fc6f979d708d44def20488b48ab7feac9eaac134b770f51444` |

To refresh after a schema update: download the closure again, rewrite only the
`schemaLocation` attributes, update this table, and run `go test ./schemas/vat_9m11`, which
checks the vendored hashes against this table.
