package kedu57schema

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/xsd"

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

// the one import points at the file of the set, never at the network
func TestSchemasResolveLocally(t *testing.T) {
	loc := regexp.MustCompile(`schemaLocation="([^"]+)"`)
	data, err := FS.ReadFile(KEDU)
	require.NoError(t, err)
	imports := loc.FindAllStringSubmatch(string(data), -1)
	require.Len(t, imports, 1)
	assert.Equal(t, "xmldsig-core-schema.xsd", imports[0][1])
	assert.Contains(t, string(data), `targetNamespace="http://www.zus.pl/2026/KEDU_5_7"`)

	dsig, err := FS.ReadFile("xmldsig-core-schema.xsd")
	require.NoError(t, err)
	assert.NotContains(t, string(dsig), "schemaLocation=", "the W3C schema imports nothing")
}

// ZUS's own samples, written by Płatnik, validate offline; a broken one does
// not
func TestSamplesValidate(t *testing.T) {
	if _, err := exec.LookPath("xmllint"); err != nil {
		t.Skip("xmllint not installed")
	}
	ctx := context.Background()
	s := xsd.Schema{Name: "KEDU 5.7", FS: FS, Root: KEDU}
	for _, name := range []string{"DRA.xml", "DRA2.xml", "DRA_RCA.xml"} {
		data, err := os.ReadFile("testdata/" + name)
		require.NoError(t, err)
		assert.NoError(t, xsd.Validate(ctx, data, s), name)
	}

	data, err := os.ReadFile("testdata/DRA.xml")
	require.NoError(t, err)
	broken := strings.Replace(string(data), "<p3>1.67</p3>", "<p3>1.6</p3>", 1)
	require.NotEqual(t, string(data), broken)
	err = xsd.Validate(ctx, []byte(broken), s)
	require.Error(t, err, "the accident rate takes two decimals")
	assert.Contains(t, err.Error(), "p3")
}
