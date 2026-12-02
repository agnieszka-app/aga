// Package vat9m11schema embeds the official VAT-9M(11) XML schema and the CRD
// schemas it imports, with every schemaLocation rewritten to the file next to
// it, so a validator needs no network. See README.md for the sources and
// hashes.
package vat9m11schema

import "embed"

// VAT9M is the VAT-9M(11) schema; the other files are its imports
const VAT9M = "vat-9m.xsd"

// FS holds the schema set
//
//go:embed *.xsd
var FS embed.FS
