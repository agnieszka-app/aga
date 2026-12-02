package jpkv7m3schema

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"regexp"
	"sort"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// the README table records the vendored hash of every file; a mismatch means
// the files changed (or git rewrote their line endings) without the table
func TestSchemaFilesMatchREADME(t *testing.T) {
	readme, err := os.ReadFile("README.md")
	require.NoError(t, err)
	row := regexp.MustCompile("(?m)^\\| `([^`]+\\.xsd)` \\| .+ \\| `([0-9a-f]{64})` \\| `([0-9a-f]{64})` \\|$")
	want := map[string]string{}
	for _, m := range row.FindAllStringSubmatch(string(readme), -1) {
		want[m[1]] = m[3]
	}

	names, err := fs.Glob(FS, "*.xsd")
	require.NoError(t, err)
	got := map[string]string{}
	for _, name := range names {
		data, err := FS.ReadFile(name)
		require.NoError(t, err)
		sum := sha256.Sum256(data)
		got[name] = hex.EncodeToString(sum[:])
	}
	assert.Equal(t, want, got)
}

// every import and include points at a file of the set, never at the network
func TestSchemasResolveLocally(t *testing.T) {
	loc := regexp.MustCompile(`schemaLocation="([^"]+)"`)
	names, err := fs.Glob(FS, "*.xsd")
	require.NoError(t, err)
	sort.Strings(names)
	require.Contains(t, names, RootFile)

	imports := 0
	for _, name := range names {
		data, err := FS.ReadFile(name)
		require.NoError(t, err)
		for _, m := range loc.FindAllStringSubmatch(string(data), -1) {
			imports++
			assert.NotContains(t, m[1], "/", "%s imports %s", name, m[1])
			assert.Contains(t, names, m[1], "%s imports %s", name, m[1])
		}
	}
	assert.Equal(t, 3, imports, "schemat.xsd imports the three CRD schemas")
}
