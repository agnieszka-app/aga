// Package jpkv7m3schema embeds the official JPK_V7M(3) XML schema and the CRD
// schemas it imports, with every schemaLocation rewritten to the file next to
// it, so a validator needs no network. See README.md for the sources and
// hashes.
package jpkv7m3schema

import "embed"

// RootFile is the JPK_V7M(3) schema; the other files are its imports
const RootFile = "schemat.xsd"

// FS holds the schema set
//
//go:embed *.xsd
var FS embed.FS
