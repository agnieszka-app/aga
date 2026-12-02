// Package xsd validates XML against an embedded official schema set with
// xmllint, offline
package xsd

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/agnieszka-app/aga/internal/i18n"
)

// Schema is an embedded schema set: its name in messages ("FA(3)"), its
// files, and the root schema among them
type Schema struct {
	Name string
	FS   fs.FS
	Root string
}

// ValidationFailure says why Validate failed
type ValidationFailure int

const (
	// XmllintMissing: the xmllint binary is not on PATH
	XmllintMissing ValidationFailure = iota + 1
	// SchemaUnusable: xmllint could not load or compile the schema set
	SchemaUnusable
	// DocumentInvalid: the XML is not well-formed or does not match the schema
	DocumentInvalid
)

// ValidationError is the cause behind every error of Validate; find it with
// errors.As to tell the failures apart
type ValidationError struct {
	Failure ValidationFailure
}

func (e *ValidationError) Error() string {
	switch e.Failure {
	case XmllintMissing:
		return "xmllint-missing"
	case SchemaUnusable:
		return "schema-unusable"
	default:
		return "document-invalid"
	}
}

// xmllint exit codes (see xmllint(1)); a document aga wrote always exists,
// so 1 means it is not well-formed, as does 4 ("error in reading file"),
// which newer libxml2 (2.15) gives where 2.9 gave 1
const (
	xmllintNotWellFormed = 1
	xmllintInvalid       = 3
	xmllintReadError     = 4
)

// xmllintFailure is what xmllint's exit code says failed: the document, or
// the schema set
func xmllintFailure(code int) ValidationFailure {
	switch code {
	case xmllintNotWellFormed, xmllintInvalid, xmllintReadError:
		return DocumentInvalid
	default:
		return SchemaUnusable
	}
}

// Validate checks xml against the schema set with xmllint, offline. It fails
// when xmllint is missing, the schema set cannot be used or the XML is
// invalid; the error unwraps to a *ValidationError
func Validate(ctx context.Context, xml []byte, s Schema) error {
	tool, err := exec.LookPath("xmllint")
	if err != nil {
		return i18n.Wrap(&ValidationError{Failure: XmllintMissing},
			"XML schema validation needs xmllint, which was not found on PATH (macOS ships it; on Linux install libxml2-utils; on Windows see PREREQUISITES.md in the aga repository)")
	}

	dir, err := os.MkdirTemp("", "aga-xsd-")
	if err != nil {
		return i18n.Errorf("validate the %s XML: %w", s.Name, err)
	}
	defer os.RemoveAll(dir)
	root, err := Extract(s, dir)
	if err != nil {
		return err
	}
	doc := filepath.Join(dir, "document.xml")
	if err := os.WriteFile(doc, xml, 0o600); err != nil {
		return i18n.Errorf("validate the %s XML: %w", s.Name, err)
	}

	out, err := exec.CommandContext(ctx, tool, "--nonet", "--noout", "--schema", root, doc).CombinedOutput()
	if err == nil {
		return nil
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return i18n.Errorf("validate the %s XML: %w", s.Name, err)
	}
	detail := xmllintDetail(string(out), doc, dir)
	if xmllintFailure(exit.ExitCode()) == DocumentInvalid {
		return i18n.Wrap(&ValidationError{Failure: DocumentInvalid}, "the XML does not match the %s schema:\n%s", s.Name, detail)
	}
	return i18n.Wrap(&ValidationError{Failure: SchemaUnusable}, "xmllint could not use the %s schema:\n%s", s.Name, detail)
}

// Extract writes the *.xsd files of the set into dir and returns the path of
// the root schema, for tools that read schemas from disk
func Extract(s Schema, dir string) (string, error) {
	names, err := fs.Glob(s.FS, "*.xsd")
	if err != nil {
		return "", i18n.Errorf("write the %s schemas: %w", s.Name, err)
	}
	for _, name := range names {
		data, err := fs.ReadFile(s.FS, name)
		if err != nil {
			return "", i18n.Errorf("write the %s schemas: %w", s.Name, err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			return "", i18n.Errorf("write the %s schemas: %w", s.Name, err)
		}
	}
	return filepath.Join(dir, s.Root), nil
}

// xmllintDetail keeps xmllint's messages without the temporary paths and
// without its closing "fails to validate" line
func xmllintDetail(out, doc, dir string) string {
	var lines []string
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if line == doc+" fails to validate" {
			continue
		}
		line = strings.ReplaceAll(line, doc+":", "line ")
		line = strings.ReplaceAll(line, dir+string(filepath.Separator), "")
		lines = append(lines, "  "+line)
	}
	return strings.Join(lines, "\n")
}
