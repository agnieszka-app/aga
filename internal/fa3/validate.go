package fa3

import (
	"context"

	"github.com/agnieszka-app/aga/internal/xsd"
	fa3schema "github.com/agnieszka-app/aga/schemas/fa3"
)

// Schema is the official FA(3) schema set
var Schema = xsd.Schema{Name: "FA(3)", FS: fa3schema.FS, Root: fa3schema.RootFile}

// the failure kinds of Validate, kept here for callers of fa3
type (
	ValidationFailure = xsd.ValidationFailure
	ValidationError   = xsd.ValidationError
)

const (
	XmllintMissing  = xsd.XmllintMissing
	SchemaUnusable  = xsd.SchemaUnusable
	DocumentInvalid = xsd.DocumentInvalid
)

// Validate checks xml against the official FA(3) schema with xmllint, offline.
// It fails when xmllint is missing, the schema set cannot be used or the XML
// is invalid; the error unwraps to a *ValidationError
func Validate(ctx context.Context, xml []byte) error {
	return xsd.Validate(ctx, xml, Schema)
}
