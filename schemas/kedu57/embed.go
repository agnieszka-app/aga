// Package kedu57schema embeds ZUS's KEDU 5.7 XML schema (the Kolekcja
// Elektronicznych Dokumentów Ubezpieczeniowych of specification EWD 2.27) and
// the W3C XML Signature schema it imports, with that import's schemaLocation
// rewritten to the file next to it, so a validator needs no network. See
// README.md for the sources and hashes.
package kedu57schema

import "embed"

// KEDU is the root schema; xmldsig-core-schema.xsd is its import
const KEDU = "kedu.xsd"

// FS holds the schema set
//
//go:embed *.xsd
var FS embed.FS
