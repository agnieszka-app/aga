package cmd

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/fa3"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func runFaXML(t *testing.T, source string, args ...string) (string, string, error) {
	t.Helper()
	old := faNow
	faNow = func() time.Time { return time.Date(2026, 10, 31, 9, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { faNow = old })

	o := &faXMLOptions{}
	parseOpts(t, o, args...)
	if err := o.parse(); err != nil {
		return "", "", err
	}
	var out, errOut bytes.Buffer
	err := o.run(context.Background(), source, ioStreams{in: strings.NewReader(""), out: &out, errOut: &errOut})
	return out.String(), errOut.String(), err
}

func TestFaXML_Writes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fv.xml")
	out, errOut, err := runFaXML(t, exampleDraftFile, "-o", path)
	require.NoError(t, err)
	assert.Contains(t, errOut, "Invoice FV/2026/10/001 written to "+path)
	assert.NotContains(t, errOut, "FA(3) schema")

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	sum := sha256.Sum256(data)
	assert.Contains(t, out, hex.EncodeToString(sum[:]))
	assert.Contains(t, string(data), "<DataWytworzeniaFa>2026-10-31T09:00:00Z</DataWytworzeniaFa>")
	assert.Contains(t, string(data), "<SystemInfo>Agnieszka (aga) "+version+"</SystemInfo>")

	inv, err := fa3.Parse(data, "fv.xml")
	require.NoError(t, err)
	assert.Equal(t, "FV/2026/10/001", inv.Number)
}

func TestFaXML_Validate(t *testing.T) {
	if _, err := exec.LookPath("xmllint"); err != nil {
		t.Skip("xmllint not installed")
	}
	path := filepath.Join(t.TempDir(), "fv.xml")
	_, errOut, err := runFaXML(t, exampleDraftFile, "-o", path, "--validate")
	require.NoError(t, err)
	assert.Contains(t, errOut, "The XML matches the FA(3) schema")
}

func TestFaXML_ValidateWithoutXmllintWritesNothing(t *testing.T) {
	t.Setenv("PATH", "")
	path := filepath.Join(t.TempDir(), "fv.xml")
	_, _, err := runFaXML(t, exampleDraftFile, "-o", path, "--validate")
	require.Error(t, err)
	var v *fa3.ValidationError
	require.True(t, errors.As(err, &v))
	assert.Equal(t, fa3.XmllintMissing, v.Failure)
	assert.NoFileExists(t, path)
}

func TestFaXML_Errors(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "existing.xml")
	require.NoError(t, os.WriteFile(existing, []byte("keep"), 0o600))

	greek := filepath.Join(dir, "greek.json")
	draft, err := os.ReadFile(exampleDraftFile)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(greek, bytes.Replace(draft, []byte(`"country": "LT",`), []byte(`"country": "GR",`), 1), 0o600))

	tests := []struct {
		name   string
		source string
		args   []string
		want   string
	}{
		{"no output", exampleDraftFile, nil, "--output is required"},
		{"existing output", exampleDraftFile, []string{"-o", existing}, "already exists"},
		{"missing draft", filepath.Join(dir, "none.json"), []string{"-o", filepath.Join(dir, "a.xml")}, "read "},
		{"not a draft", oneItemXMLFile, []string{"-o", filepath.Join(dir, "b.xml")}, "decode invoice-draft/v1"},
		{"invalid draft", greek, []string{"-o", filepath.Join(dir, "c.xml")}, "Greek VAT IDs start with EL"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := runFaXML(t, tt.source, tt.args...)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
		})
	}
	data, err := os.ReadFile(existing)
	require.NoError(t, err)
	assert.Equal(t, "keep", string(data))
	for _, name := range []string{"a.xml", "b.xml", "c.xml"} {
		assert.NoFileExists(t, filepath.Join(dir, name))
	}
}
