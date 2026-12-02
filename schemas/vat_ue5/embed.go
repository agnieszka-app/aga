// Package vatue5schema embeds the official VAT-UE(5) and VAT-UEK(5) XML
// schemas and the CRD schemas they import, with every schemaLocation
// rewritten to the file next to it, so a validator needs no network. See
// README.md for the sources and hashes.
package vatue5schema

import "embed"

// the root schemas: VAT-UE(5) and its correction VAT-UEK(5); the other files
// are their imports
const (
	VATUE  = "vat-ue.xsd"
	VATUEK = "vat-uek.xsd"
)

// FS holds the schema set
//
//go:embed *.xsd
var FS embed.FS
