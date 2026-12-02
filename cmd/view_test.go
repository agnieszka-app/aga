package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	keduFull     = "../internal/kedu/testdata/full.xml"
	keduEPlatnik = "../internal/formview/testdata/eplatnik-style.xml"
)

func runView(t *testing.T, path string, args ...string) (string, string, error) {
	t.Helper()
	o := &viewOptions{}
	parseOpts(t, o, args...)
	s, out, errOut := testStreams("")
	err := o.run(path, s)
	return out.String(), errOut.String(), err
}

func TestView_Page(t *testing.T) {
	out, errOut, err := runView(t, keduFull)
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(out, "<!doctype html>"), "only HTML on stdout")
	assert.Contains(t, out, "ZUS DRA")
	assert.Contains(t, out, "KOWALSKI USLUGI IT")
	assert.Empty(t, errOut)

	// to a file, never overwritten
	output := filepath.Join(t.TempDir(), "dra.html")
	out, errOut, err = runView(t, keduFull, "--output", output)
	require.NoError(t, err)
	assert.Empty(t, out)
	assert.Contains(t, errOut, output+" written: open it in a browser, and print it from there")
	page, err := os.ReadFile(output)
	require.NoError(t, err)
	assert.Contains(t, string(page), "DEKLARACJA ROZLICZENIOWA")
	_, _, err = runView(t, keduFull, "--output", output)
	assert.EqualError(t, err, output+" already exists; aga does not overwrite it")
}

// differences are a result: the summary on stderr and exit 0
func TestView_Compare(t *testing.T) {
	out, errOut, err := runView(t, keduFull, "--compare", keduEPlatnik)
	require.NoError(t, err)
	assert.Equal(t, "ZUSDRA 05 2026: 1 field(s) differ, 38 written differently\n", errOut)
	assert.Contains(t, out, `class="box s12 differs"`)
	assert.Contains(t, out, "eplatnik-style.xml: 41")

	// two files of one name are named by their paths
	dir1, dir2 := t.TempDir(), t.TempDir()
	data, err := os.ReadFile(keduFull)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir1, "dra.xml"), data, 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir2, "dra.xml"), data, 0o644))
	out, errOut, err = runView(t, filepath.Join(dir1, "dra.xml"), "--compare", filepath.Join(dir2, "dra.xml"))
	require.NoError(t, err)
	assert.Equal(t, "ZUSDRA 05 2026: equal\n", errOut)
	assert.Contains(t, out, filepath.Join(dir2, "dra.xml"))
}

func TestView_Refused(t *testing.T) {
	dir := t.TempDir()
	jpk := filepath.Join(dir, "jpk.xml")
	require.NoError(t, os.WriteFile(jpk, []byte(`<JPK xmlns="http://crd.gov.pl/wzor/2025/12/19/14090/"/>`), 0o644))
	_, _, err := runView(t, jpk)
	assert.EqualError(t, err, "jpk.xml is not a KEDU file: its root is JPK")

	zipa := filepath.Join(dir, "zipa.xml")
	require.NoError(t, os.WriteFile(zipa, []byte(`<KEDU xmlns="http://www.zus.pl/2026/KEDU_5_7"><naglowek.KEDU/><ZUSZIPA/></KEDU>`), 0o644))
	_, _, err = runView(t, zipa)
	assert.EqualError(t, err, "zipa.xml holds ZUSZIPA, which aga does not show: only ZUSDRA, ZUSRCA and ZUSDRA2")
	_, _, err = runView(t, keduFull, "--compare", zipa)
	assert.EqualError(t, err, "zipa.xml holds ZUSZIPA, which aga does not show: only ZUSDRA, ZUSRCA and ZUSDRA2")

	missing := filepath.Join(dir, "none.xml")
	_, _, err = runView(t, missing)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "read "+missing+":")
}

// another KEDU namespace: a warning on stderr and on the page
func TestView_OtherNamespace(t *testing.T) {
	old := filepath.Join(t.TempDir(), "old.xml")
	require.NoError(t, os.WriteFile(old, []byte(`<KEDU xmlns="http://www.zus.pl/2022/KEDU_5_5"><ZUSDRA><I><p1>6</p1></I></ZUSDRA></KEDU>`), 0o644))
	out, errOut, err := runView(t, old)
	require.NoError(t, err)
	warning := "old.xml is in the namespace http://www.zus.pl/2022/KEDU_5_5, not KEDU 5.7's: aga shows its fields as they are, without the form"
	assert.Contains(t, errOut, "Warning: "+warning)
	assert.Contains(t, out, strings.ReplaceAll(warning, "'", "&#39;"), "on the page's banner too")
}
