package invoices

import (
	"bytes"
	"encoding/json"
	"errors"

	"github.com/agnieszka-app/aga/internal/i18n"
)

// document is implemented by every record type
type document interface {
	schemaName() string
}

// errorMsg is the message of an error aga made, else its text as it is
func errorMsg(err error) i18n.Msg {
	var e *i18n.Error
	if errors.As(err, &e) {
		return e.Msg()
	}
	return i18n.Text(err.Error())
}

// decode strictly decodes a record: unknown fields, trailing data and a
// schema value other than the type's own are errors
func decode[T document](data []byte) (T, error) {
	var doc T
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&doc); err != nil {
		return doc, i18n.Wrap(err, "decode %s: %v", doc.schemaName(), err)
	}
	if dec.More() {
		return doc, i18n.NewError("decode %s: trailing data after the document", doc.schemaName())
	}

	var header struct {
		Schema string `json:"schema"`
	}
	if err := json.Unmarshal(data, &header); err != nil {
		return doc, err
	}
	if header.Schema != doc.schemaName() {
		return doc, i18n.NewError("unsupported schema %q, expected %q", header.Schema, doc.schemaName())
	}
	return doc, nil
}
