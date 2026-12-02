# VAT-UE(5) and VAT-UEK(5) XML schemas

The official schemas of the summary information on intra-EU transactions, VAT-UE(5)
(`kodSystemowy="VAT-UE (5)"`, `wersjaSchemy="2-0E"`, namespace
`http://crd.gov.pl/wzor/2021/01/12/10293/`), and of its correction, VAT-UEK(5)
(`kodSystemowy="VATUEK (5)"`, `wersjaSchemy="2-1E"`, namespace
`http://crd.gov.pl/wzor/2021/01/26/10316/`), with the CRD schemas they import, downloaded on
2026-11-05 from crd.gov.pl. Both forms cover years from 2021; MF's forms page
(https://podatki.gov.pl/podatki-firmowe/vat/formularze-vat) names VAT-UE (5) and VAT-UEK (5) as
current.

The 2-0E and 2-1E versions replaced the 1-0E ones of 2020 (`/2020/07/03/9690/`, `/9689/`), which
import `KodyKrajowUE_v2-0E`; services take `TKodKrajuUEUslugi` (no XI). VAT-UEK 2-1E replaced
2-0E (`/2021/01/12/10294/`) only to restrict the JEST country to that list.
`KodyUrzedowSkarbowych_v6-0E.xsd` lists the same tax office codes as the v8-0E list in
`schemas/jpk_ewp4`, which the `jpk` settings are checked against (a test keeps it so).

The only change is `schemaLocation`: absolute `http://crd.gov.pl/...` URLs are rewritten to the
file names in this directory, so `xmllint --nonet` validates offline. Line endings are kept as
published (`KodyKrajow_v6-0E.xsd` has CRLF); `.gitattributes` marks the files `-text`.

`embed.go` exposes the set as `vatue5schema.FS`, with the roots `VATUE` and `VATUEK`.

| File | Source | Upstream SHA-256 | Vendored SHA-256 |
|---|---|---|---|
| `vat-ue.xsd` | http://crd.gov.pl/wzor/2021/01/12/10293/schemat.xsd | `26ef2a26f17754f522531521d483a0a6644e6e97b58ab71a21d217ceaba5b2f7` | `34d0b25ffa9c084662601c2844e8eecb433ac922d5378298b0ac05b9ac35f8f8` |
| `vat-uek.xsd` | http://crd.gov.pl/wzor/2021/01/26/10316/schemat.xsd | `6461c8b764cb206d77e362986b98d5ef32493eff8a9af7258e2a6be48a5e5a39` | `689482492f5681849e72d2ae2851df812784e0d48830120c1774e9354217b390` |
| `StrukturyDanych_v6-0E.xsd` | http://crd.gov.pl/xml/schematy/dziedzinowe/mf/2020/03/11/eD/DefinicjeTypy/StrukturyDanych_v6-0E.xsd | `9102df97681d999091dcc2ae523497de9b65a6933078552192e92fd8d5ab2a08` | `5929fc2945d613881a0ec92c78d74d58ca289b0deb86ccf7fc8348daf8393b8b` |
| `ElementarneTypyDanych_v6-0E.xsd` | http://crd.gov.pl/xml/schematy/dziedzinowe/mf/2020/03/11/eD/DefinicjeTypy/ElementarneTypyDanych_v6-0E.xsd | `6dde449a89e2515d622ae23c0804d08d5e1c1fcd2b51ef5c342314744e7e9886` | `bf1fb4e39444519fe66d0860f864f0ebe84cdd56d125e38af76476c1dc54a0b1` |
| `KodyKrajow_v6-0E.xsd` | http://crd.gov.pl/xml/schematy/dziedzinowe/mf/2020/03/11/eD/DefinicjeTypy/KodyKrajow_v6-0E.xsd | `ab0be78e7874d819e42ce2c28ac8c46f6eef68110dff3644bb0d8c3fae7d85f8` | `ab0be78e7874d819e42ce2c28ac8c46f6eef68110dff3644bb0d8c3fae7d85f8` |
| `KodyUrzedowSkarbowych_v6-0E.xsd` | http://crd.gov.pl/xml/schematy/dziedzinowe/mf/2020/03/11/eD/DefinicjeTypy/KodyUrzedowSkarbowych_v6-0E.xsd | `e6c8f205620ae9f84a468f5f61bd78c332e0a37f8af462d2bab6cf6eb06b8e48` | `e6c8f205620ae9f84a468f5f61bd78c332e0a37f8af462d2bab6cf6eb06b8e48` |
| `KodyKrajowUE_v3-0E.xsd` | http://crd.gov.pl/xml/schematy/dziedzinowe/mf/2021/01/04/eD/KodyUE/KodyKrajowUE_v3-0E.xsd | `443b082a889f9569beaef52219e8021366f86989b1b79ca57b5adc08a1d2fd25` | `443b082a889f9569beaef52219e8021366f86989b1b79ca57b5adc08a1d2fd25` |

To refresh after a schema update: download the closure again, rewrite only the
`schemaLocation` attributes, update this table, and run `go test ./schemas/vat_ue5`, which
checks the vendored hashes against this table.
