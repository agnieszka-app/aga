package fa3

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/agnieszka-app/aga/internal/xsd"
	fa3schema "github.com/agnieszka-app/aga/schemas/fa3"
)

func requireXmllint(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("xmllint"); err != nil {
		t.Skip("xmllint not installed")
	}
}

// the README table records the vendored hash of every file; a mismatch means
// the files changed (or git rewrote their line endings) without the table
func TestSchemaFilesMatchREADME(t *testing.T) {
	readme, err := os.ReadFile("../../schemas/fa3/README.md")
	require.NoError(t, err)
	row := regexp.MustCompile("(?m)^\\| `([^`]+\\.xsd)` \\| \\S+ \\| `([0-9a-f]{64})` \\| `([0-9a-f]{64})` \\|$")
	want := map[string]string{}
	for _, m := range row.FindAllStringSubmatch(string(readme), -1) {
		want[m[1]] = m[3]
	}

	names, err := fs.Glob(fa3schema.FS, "*.xsd")
	require.NoError(t, err)
	got := map[string]string{}
	for _, name := range names {
		data, err := fa3schema.FS.ReadFile(name)
		require.NoError(t, err)
		sum := sha256.Sum256(data)
		got[name] = hex.EncodeToString(sum[:])
	}
	assert.Equal(t, want, got)
}

// every import and include points at a file of the set, never at the network
func TestSchemasResolveLocally(t *testing.T) {
	loc := regexp.MustCompile(`schemaLocation="([^"]+)"`)
	names, err := fs.Glob(fa3schema.FS, "*.xsd")
	require.NoError(t, err)
	sort.Strings(names)
	require.Contains(t, names, fa3schema.RootFile)

	for _, name := range names {
		data, err := fa3schema.FS.ReadFile(name)
		require.NoError(t, err)
		for _, m := range loc.FindAllStringSubmatch(string(data), -1) {
			assert.NotContains(t, m[1], "/", "%s imports %s", name, m[1])
			assert.Contains(t, names, m[1], "%s imports %s", name, m[1])
		}
	}
}

func TestExtractSchemas(t *testing.T) {
	dir := t.TempDir()
	root, err := xsd.Extract(Schema, dir)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(dir, fa3schema.RootFile), root)

	names, err := fs.Glob(fa3schema.FS, "*.xsd")
	require.NoError(t, err)
	for _, name := range names {
		want, err := fa3schema.FS.ReadFile(name)
		require.NoError(t, err)
		got, err := os.ReadFile(filepath.Join(dir, name))
		require.NoError(t, err)
		assert.Equal(t, want, got, name)
	}
}

func TestExtractSchemasUnwritableDir(t *testing.T) {
	_, err := xsd.Extract(Schema, filepath.Join(t.TempDir(), "missing"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "write the FA(3) schemas")
}

// the set compiles offline: an empty invoice fails as a document (exit code 3),
// not as a schema that cannot be loaded or compiled (4 or 5)
func TestSchemasCompileOffline(t *testing.T) {
	requireXmllint(t)
	dir := t.TempDir()
	root, err := xsd.Extract(Schema, dir)
	require.NoError(t, err)
	doc := filepath.Join(dir, "empty.xml")
	require.NoError(t, os.WriteFile(doc, []byte(`<?xml version="1.0" encoding="UTF-8"?>
<Faktura xmlns="http://crd.gov.pl/wzor/2025/06/25/13775/"/>
`), 0o600))

	out, err := exec.Command("xmllint", "--nonet", "--noout", "--schema", root, doc).CombinedOutput()
	var exit *exec.ExitError
	require.True(t, errors.As(err, &exit), "xmllint: %v\n%s", err, out)
	assert.Equal(t, 3, exit.ExitCode(), "%s", out)
	assert.True(t, strings.Contains(string(out), "Naglowek"), "%s", out)
}
