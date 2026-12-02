# JPK_EWP(4) XML schema

The official schema of the annual revenue register JPK_EWP(4) (`kodSystemowy="JPK_EWP (4)"`,
`wersjaSchemy="1-0"`, namespace `http://jpk.mf.gov.pl/wzor/2024/10/30/10301/`) and the CRD
schemas it imports, downloaded on 2026-10-10 from
https://www.gov.pl/web/kas/struktury-jpk-w-podatkach-dochodowych and crd.gov.pl. The three
`DefinicjeTypy` files are the same as in `schemas/fa3` and are copied from there.

The only change is `schemaLocation`: absolute `http://crd.gov.pl/...` URLs are rewritten to the
file names in this directory, so `xmllint --nonet` validates offline. Line endings are kept as
published; `.gitattributes` marks the files `-text`.

`embed.go` exposes the set as `jpkewp4schema.FS`; `TaxOfficeCodes` reads the codes of
`KodyUrzedowSkarbowych_v8-0E.xsd`.

| File | Source | Upstream SHA-256 | Vendored SHA-256 |
|---|---|---|---|
| `schemat.xsd` | https://www.gov.pl/attachment/67b55c59-e05c-42f0-be4c-28afcca460b6 (`Struktura_Schemat_JPK_EWP(4)_v1-0.xsd`) | `0061478a2af63894bf2ea6293eaf6ebd3da18a26ab43076899a20d3c3f32a79b` | `90faa22cec6f0dfc9a1caac5c038245994ab675865e08da53dfadd14473230f3` |
| `KodyUrzedowSkarbowych_v8-0E.xsd` | http://crd.gov.pl/xml/schematy/dziedzinowe/mf/2022/01/05/eD/KodyUrzedowSkarbowych/KodyUrzedowSkarbowych_v8-0E.xsd | `af27f583ea1ceb44ed37e0ec0d9bfdf2bfda74aadd5841ccbf0fc241175c2e91` | `af27f583ea1ceb44ed37e0ec0d9bfdf2bfda74aadd5841ccbf0fc241175c2e91` |
| `StrukturyDanych_v10-0E.xsd` | http://crd.gov.pl/xml/schematy/dziedzinowe/mf/2022/01/05/eD/DefinicjeTypy/StrukturyDanych_v10-0E.xsd | `1137ce6e3c11c2b9ef3f05e4e72d6dcd6b4fa94908ea558f2ba15de0259bb2aa` | `cb08348374598e1e716e086c40d740390fb9e1bfa3aba1f4ec4cba0e1ef6d60f` |
| `ElementarneTypyDanych_v10-0E.xsd` | http://crd.gov.pl/xml/schematy/dziedzinowe/mf/2022/01/05/eD/DefinicjeTypy/ElementarneTypyDanych_v10-0E.xsd | `8a531cb181d3e298d11b28766655ae91fee2d7851440095932ffc82137ed2be1` | `8daf4d3771de200b26b697294cc906a2add3de9acfbbd97f4b1bd4fc0e5ecb2f` |
| `KodyKrajow_v10-0E.xsd` | http://crd.gov.pl/xml/schematy/dziedzinowe/mf/2022/01/05/eD/DefinicjeTypy/KodyKrajow_v10-0E.xsd | `1d41a1b3184188f2d20a51d3afde26204dda182ec5dacf018204dcc9870dc644` | `1d41a1b3184188f2d20a51d3afde26204dda182ec5dacf018204dcc9870dc644` |

To refresh after a schema update: download the closure again, rewrite only the
`schemaLocation` attributes, update this table, and run `go test ./schemas/jpk_ewp4`, which
checks the vendored hashes against this table.
