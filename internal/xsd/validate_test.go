package xsd

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	fa3schema "github.com/agnieszka-app/aga/schemas/fa3"
	jpkewp4schema "github.com/agnieszka-app/aga/schemas/jpk_ewp4"
)

func requireXmllint(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("xmllint"); err != nil {
		t.Skip("xmllint not installed")
	}
}

// without xmllint the error says where each system gets it
func TestValidate_WithoutXmllint(t *testing.T) {
	t.Setenv("PATH", "")
	err := Validate(context.Background(), []byte("<x/>"), Schema{Name: "FA(3)", FS: fa3schema.FS, Root: fa3schema.RootFile})
	var verr *ValidationError
	require.ErrorAs(t, err, &verr)
	assert.Equal(t, XmllintMissing, verr.Failure)
	for _, system := range []string{"macOS ships it", "on Linux install libxml2-utils", "on Windows see PREREQUISITES.md"} {
		assert.ErrorContains(t, err, system)
	}
}

func TestXmllintDetail(t *testing.T) {
	out := "/tmp/d/document.xml:7: element P_1: Schemas validity error : bad\n/tmp/d/document.xml fails to validate\n"
	assert.Equal(t, "  line 7: element P_1: Schemas validity error : bad", xmllintDetail(out, "/tmp/d/document.xml", "/tmp/d"))

	// as xmllint 2.15 (MSYS2) prints it on Windows, the temp path as given
	dir := `C:\Users\Jan Kowalski\AppData\Local\Temp\aga-xsd-1`
	doc := dir + `\document.xml`
	out = doc + `:12: Schemas validity error : Element '{http://crd.gov.pl/wzor/2025/06/25/13775/}NIP': [facet 'pattern'] The value '52602502' is not accepted by the pattern '[1-9]((\d[1-9])|([1-9]\d))\d{7}'.` + "\n" +
		doc + " fails to validate\n"
	assert.Equal(t, `  line 12: Schemas validity error : Element '{http://crd.gov.pl/wzor/2025/06/25/13775/}NIP': [facet 'pattern'] The value '52602502' is not accepted by the pattern '[1-9]((\d[1-9])|([1-9]\d))\d{7}'.`, xmllintDetail(out, doc, dir))
}

// the exit codes of libxml2 2.9 (macOS) and 2.15 (MSYS2 on Windows): a
// document that is not well-formed exits 1 with the one, 4 with the other
func TestXmllintFailure(t *testing.T) {
	for code, want := range map[int]ValidationFailure{1: DocumentInvalid, 3: DocumentInvalid, 4: DocumentInvalid, 2: SchemaUnusable, 5: SchemaUnusable} {
		assert.Equal(t, want, xmllintFailure(code), "exit code %d", code)
	}
}

// both embedded sets compile offline: an empty root element fails as a
// document (exit code 3), not as a schema that cannot be loaded (5)
func TestSchemasCompileOffline(t *testing.T) {
	requireXmllint(t)
	sets := map[string]struct {
		schema Schema
		doc    string
	}{
		"FA(3)":      {Schema{Name: "FA(3)", FS: fa3schema.FS, Root: fa3schema.RootFile}, `<Faktura xmlns="http://crd.gov.pl/wzor/2025/06/25/13775/"/>`},
		"JPK_EWP(4)": {Schema{Name: "JPK_EWP(4)", FS: jpkewp4schema.FS, Root: jpkewp4schema.RootFile}, `<JPK xmlns="http://jpk.mf.gov.pl/wzor/2024/10/30/10301/"/>`},
	}
	for name, set := range sets {
		t.Run(name, func(t *testing.T) {
			err := Validate(context.Background(), []byte(`<?xml version="1.0" encoding="UTF-8"?>`+"\n"+set.doc+"\n"), set.schema)
			require.Error(t, err)
			var v *ValidationError
			require.True(t, errors.As(err, &v), "%v", err)
			assert.Equal(t, DocumentInvalid, v.Failure, "%v", err)
			assert.Contains(t, err.Error(), "the XML does not match the "+name+" schema")
			assert.Contains(t, err.Error(), "Naglowek")
			assert.NotContains(t, err.Error(), os.TempDir())
		})
	}
}

func TestExtractUnwritableDir(t *testing.T) {
	_, err := Extract(Schema{Name: "JPK_EWP(4)", FS: jpkewp4schema.FS, Root: jpkewp4schema.RootFile}, filepath.Join(t.TempDir(), "missing"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "write the JPK_EWP(4) schemas")
}
