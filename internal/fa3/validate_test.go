package fa3

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/agnieszka-app/aga/internal/xsd"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func failureOf(t *testing.T, err error) ValidationFailure {
	t.Helper()
	var v *ValidationError
	require.True(t, errors.As(err, &v), "want a *ValidationError behind %v", err)
	return v.Failure
}

func TestValidateGoldens(t *testing.T) {
	requireXmllint(t)
	paths, err := filepath.Glob("testdata/*.xml")
	require.NoError(t, err)
	real, err := filepath.Glob("testdata/real/*.xml")
	require.NoError(t, err)
	paths = append(paths, real...)
	require.NotEmpty(t, paths)
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.NoError(t, Validate(context.Background(), data))
		})
	}
}

func TestValidateInvalidDocuments(t *testing.T) {
	requireXmllint(t)
	tests := map[string]string{
		"wrong-order.xml":       "KodWaluty",
		"wrong-namespace.xml":   "No matching global declaration",
		"choice-conflict.xml":   "KodUE",
		"missing-required.xml":  "P_15",
		"too-many-decimals.xml": "P_13_9",
		"bad-date.xml":          "P_1",
		"bad-nip.xml":           "NIP",
		"not-well-formed.xml":   "Faktura",
	}
	for name, want := range tests {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join("testdata", "invalid", name))
			require.NoError(t, err)
			err = Validate(context.Background(), data)
			require.Error(t, err)
			assert.Equal(t, DocumentInvalid, failureOf(t, err))
			assert.Contains(t, err.Error(), "the XML does not match the FA(3) schema")
			assert.Contains(t, err.Error(), want)
			// temporary paths are not shown
			assert.NotContains(t, err.Error(), os.TempDir())
			assert.NotContains(t, err.Error(), "fails to validate")
		})
	}
}

// a schema that does not compile is reported as the schema's fault, not the
// document's
func TestValidateUnusableSchema(t *testing.T) {
	requireXmllint(t)
	broken := fstest.MapFS{"schemat.xsd": {Data: []byte(
		`<xsd:schema xmlns:xsd="http://www.w3.org/2001/XMLSchema"><xsd:element name="Faktura" type="missing"/></xsd:schema>`)}}
	data, err := os.ReadFile("testdata/one-item.xml")
	require.NoError(t, err)

	err = xsd.Validate(context.Background(), data, xsd.Schema{Name: "FA(3)", FS: broken, Root: "schemat.xsd"})
	require.Error(t, err)
	assert.Equal(t, SchemaUnusable, failureOf(t, err))
	assert.Contains(t, err.Error(), "xmllint could not use the FA(3) schema")
}

func TestValidateWithoutXmllint(t *testing.T) {
	t.Setenv("PATH", "")
	err := Validate(context.Background(), []byte("<Faktura/>"))
	require.Error(t, err)
	assert.Equal(t, XmllintMissing, failureOf(t, err))
	assert.Contains(t, err.Error(), "needs xmllint")
}
