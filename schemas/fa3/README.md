# FA(3) XML schema

The official schema of the structured invoice FA(3) (`kodSystemowy="FA (3)"`,
`wersjaSchemy="1-0E"`, namespace `http://crd.gov.pl/wzor/2025/06/25/13775/`) and the shared CRD
type schemas it imports, downloaded on 2026-10-09. `schemat.xsd` is byte-identical to the copy in
the MF repository https://github.com/CIRFMF/ksef-api (`faktury/schemy/FA/schemat_FA(3)_v1-0E.xsd`).

The only change is `schemaLocation`: absolute `http://crd.gov.pl/...` URLs are rewritten to the
file names in this directory, so `xmllint --nonet` validates offline. Line endings are kept as
published (the CRD files use CR and CRLF); `.gitattributes` marks the files `-text`.

`embed.go` exposes the set as `fa3schema.FS`; `internal/fa3` extracts it for `xmllint`.

| File | Source | Upstream SHA-256 | Vendored SHA-256 |
|---|---|---|---|
| `schemat.xsd` | http://crd.gov.pl/wzor/2025/06/25/13775/schemat.xsd | `b646b6b525f51adf1bb2545f111fc8ca6e7aa6dd2f98948f1667d3695c06d958` | `f01430dbabf3f67646d4f72e84aef984759cd15a3fcd3a4069c25494496eae6d` |
| `StrukturyDanych_v10-0E.xsd` | http://crd.gov.pl/xml/schematy/dziedzinowe/mf/2022/01/05/eD/DefinicjeTypy/StrukturyDanych_v10-0E.xsd | `1137ce6e3c11c2b9ef3f05e4e72d6dcd6b4fa94908ea558f2ba15de0259bb2aa` | `cb08348374598e1e716e086c40d740390fb9e1bfa3aba1f4ec4cba0e1ef6d60f` |
| `ElementarneTypyDanych_v10-0E.xsd` | http://crd.gov.pl/xml/schematy/dziedzinowe/mf/2022/01/05/eD/DefinicjeTypy/ElementarneTypyDanych_v10-0E.xsd | `8a531cb181d3e298d11b28766655ae91fee2d7851440095932ffc82137ed2be1` | `8daf4d3771de200b26b697294cc906a2add3de9acfbbd97f4b1bd4fc0e5ecb2f` |
| `KodyKrajow_v10-0E.xsd` | http://crd.gov.pl/xml/schematy/dziedzinowe/mf/2022/01/05/eD/DefinicjeTypy/KodyKrajow_v10-0E.xsd | `1d41a1b3184188f2d20a51d3afde26204dda182ec5dacf018204dcc9870dc644` | `1d41a1b3184188f2d20a51d3afde26204dda182ec5dacf018204dcc9870dc644` |

To refresh after a schema update in the KSeF changelog: download the closure again, rewrite only
the `schemaLocation` attributes, update this table, and run `go test ./internal/fa3`, which checks
the vendored hashes against this table.
