# KEDU 5.7 XML schema

ZUS's schema of the Kolekcja Elektronicznych Dokumentów Ubezpieczeniowych (KEDU) for
specification EWD 2.27, valid from 25.04.2026: namespace `http://www.zus.pl/2026/KEDU_5_7`,
`version="5.7.0"`, root `KEDU` with `wersja_schematu="1"`. It holds ZUS DRA, ZUS RCA, ZUS DRA
cz. II (`ZUSDRA2`) and the other insurance documents, as the forms of Dz.U. 2026 poz. 518 that
apply from the April 2026 settlement. Downloaded on 2026-11-06 from BIP ZUS, Wymagania dla
oprogramowania interfejsowego → Dokumenty ubezpieczeniowe
(https://bip.zus.pl/inne/wymagania-dla-oprogramowania-interfejsowego/dokumenty-ubezpieczeniowe),
together with the specification ("EWD Elektroniczna Wymiana Dokumentów. Specyfikacja wejścia -
wyjścia. Wersja 2.27") and its Załącznik nr 1, which give the meaning of every field.

The schema imports the W3C XML Signature schema from
`http://www.w3.org/TR/xmldsig-core/xmldsig-core-schema.xsd`. The only change is that import's
`schemaLocation`, rewritten to `xmldsig-core-schema.xsd` in this directory, so
`xmllint --nonet` validates offline. The W3C schema is vendored unchanged, with its copyright
notice; it is governed by the W3C Software License
(http://www.w3.org/Consortium/Legal/copyright-software-19980720), which allows copying it with
that notice.
Line endings are kept as published (`kedu.xsd` has CRLF); `.gitattributes` marks the files
`-text`.

`testdata/` holds three of ZUS's own sample files from the test data set of the same
specification ("Zestaw danych testowych dla specyfikacji w wersji 2.27"), written by Płatnik:
`DRA.xml`, `DRA2.xml` (a DRA cz. II) and `DRA_RCA.xml`.

`embed.go` exposes the set as `kedu57schema.FS`, with the root `KEDU`.

| File | Source | Upstream SHA-256 | Vendored SHA-256 |
|---|---|---|---|
| `kedu.xsd` | BIP ZUS: "Wersja elektroniczna schematu KEDU dla specyfikacji w wersji 2.27 … ważny od 25.04.2026 r." | `7f853a09c26a5a5d35f03e2eaa310de70a0a21efa7740d9be27e718741bbbaf5` | `370a443456c3c2e612de789ef5fa499292185f1b4cdd88fa688c0e4ef4124bda` |
| `xmldsig-core-schema.xsd` | https://www.w3.org/TR/xmldsig-core/xmldsig-core-schema.xsd | `d102ad3df7664c307e0c2c776ba4a90513b1969974d8a940bae1a77f9f21e15d` | `d102ad3df7664c307e0c2c776ba4a90513b1969974d8a940bae1a77f9f21e15d` |

To refresh after a new specification: download the schema again, rewrite only the xmldsig
`schemaLocation`, update this table and the namespace aga writes, and run
`go test ./schemas/kedu57`, which checks the vendored hashes against this table and validates
the samples.
