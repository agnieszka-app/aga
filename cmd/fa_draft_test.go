package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/fa3"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	exampleDraftFile = "../schemas/examples/invoice-draft.json"
	oneItemXMLFile   = "../internal/fa3/testdata/one-item.xml"
)

func runFaDraft(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	o := &faDraftOptions{}
	parseOpts(t, o, args...)
	if err := o.parse(); err != nil {
		return "", "", err
	}
	var out, errOut bytes.Buffer
	err := o.run(ioStreams{in: strings.NewReader(""), out: &out, errOut: &errOut})
	return out.String(), errOut.String(), err
}

func readDraftFile(t *testing.T, path string) fa3.Draft {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	d, err := fa3.DecodeDraft(data)
	require.NoError(t, err)
	return d
}

func TestFaDraft_FromDraft(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fv-11.json")
	_, errOut, err := runFaDraft(t, "--from", exampleDraftFile, "--number", "FV/2026/11/001",
		"--issue-date", "2026-11-30", "--period", "2026-11", "-o", path)
	require.NoError(t, err)
	assert.Contains(t, errOut, "Draft FV/2026/11/001 written to "+path)

	d := readDraftFile(t, path)
	src := readDraftFile(t, exampleDraftFile)
	assert.Equal(t, "FV/2026/11/001", d.Number)
	assert.Equal(t, "2026-11-30", d.IssueDate.String())
	assert.Equal(t, "2026-11-01", d.ServicePeriod.From.String())
	assert.Equal(t, "2026-11-30", d.ServicePeriod.To.String())
	// the example is due 14 days after its issue date
	assert.Equal(t, "2026-12-14", d.Payment.DueDate.String())
	assert.Equal(t, src.Buyer, d.Buyer)
	assert.Equal(t, src.Items, d.Items)
	assert.Empty(t, d.Validate())
}

func TestFaDraft_FromXMLToStdout(t *testing.T) {
	out, errOut, err := runFaDraft(t, "--from", oneItemXMLFile, "--number", "FV/2026/11/001",
		"--issue-date", "2026-11-30", "--period", "2026-11", "--due-date", "2026-12-31")
	require.NoError(t, err)
	assert.Empty(t, errOut)
	assert.True(t, strings.HasSuffix(out, "}\n") && !strings.HasSuffix(out, "\n\n"), "one newline after the JSON")
	assert.NotContains(t, out, "\x1b", "no colour in a buffer")

	d, err := fa3.DecodeDraft([]byte(out))
	require.NoError(t, err)
	assert.Equal(t, "2026-12-31", d.Payment.DueDate.String())
	assert.Equal(t, "UAB Example", d.Buyer.Name)
}

// a clone of an invoice marked "metoda kasowa" is not marked: the cash method
// does not cover services taxed in the buyer's country
func TestFaDraft_ResetsCashAccounting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fv.json")
	_, errOut, err := runFaDraft(t, "--from", "../internal/fa3/testdata/real/infakt.xml", "--number", "FV/2026/10/001",
		"--issue-date", "2026-10-31", "--period", "2026-10", "-o", path)
	require.NoError(t, err)
	assert.Contains(t, errOut, `is marked "metoda kasowa" (P_16); the draft is not`)
	d := readDraftFile(t, path)
	require.NotNil(t, d.CashAccounting)
	assert.False(t, *d.CashAccounting)

	_, errOut, err = runFaDraft(t, "--from", path, "--number", "FV/2026/11/001",
		"--issue-date", "2026-11-30", "--period", "2026-11")
	require.NoError(t, err)
	assert.NotContains(t, errOut, "metoda kasowa")
}

func TestFaDraft_ListsWhatTheXMLHadExtra(t *testing.T) {
	xml, err := os.ReadFile(oneItemXMLFile)
	require.NoError(t, err)
	src := filepath.Join(t.TempDir(), "infakt.xml")
	require.NoError(t, os.WriteFile(src, bytes.Replace(xml, []byte("    <P_2>"), []byte("    <P_1M>Warszawa</P_1M>\n    <P_2>"), 1), 0o600))

	_, errOut, err := runFaDraft(t, "--from", src, "--number", "FV/2026/11/001",
		"--issue-date", "2026-11-30", "--period", "2026-11")
	require.NoError(t, err)
	assert.Contains(t, errOut, "skipped from "+src+": Faktura/Fa/P_1M")
}

func TestFaDraft_Errors(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "existing.json")
	require.NoError(t, os.WriteFile(existing, []byte("keep"), 0o600))

	xml, err := os.ReadFile(oneItemXMLFile)
	require.NoError(t, err)
	noDue := filepath.Join(dir, "no-due.xml")
	require.NoError(t, os.WriteFile(noDue, bytes.Replace(xml,
		[]byte("      <TerminPlatnosci>\n        <Termin>2026-11-14</Termin>\n      </TerminPlatnosci>\n"), nil, 1), 0o600))

	greek := filepath.Join(dir, "greek.json")
	draft, err := os.ReadFile(exampleDraftFile)
	require.NoError(t, err)
	draft = bytes.Replace(draft, []byte(`"country": "LT",`), []byte(`"country": "GR",`), 1)
	require.NoError(t, os.WriteFile(greek, draft, 0o600))

	base := []string{"--number", "FV/2026/11/001", "--issue-date", "2026-11-30", "--period", "2026-11"}
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"missing --from", base, "--from is required"},
		{"missing --number", []string{"--from", exampleDraftFile, "--issue-date", "2026-11-30", "--period", "2026-11"}, "--number is required"},
		{"bad period", []string{"--from", exampleDraftFile, "--number", "X", "--issue-date", "2026-11-30", "--period", "11/2026"}, "--period"},
		{"bad issue date", []string{"--from", exampleDraftFile, "--number", "X", "--issue-date", "30.11.2026", "--period", "2026-11"}, "--issue-date"},
		{"missing source", append([]string{"--from", filepath.Join(dir, "none.json")}, base...), "read "},
		{"existing output", append([]string{"--from", exampleDraftFile, "-o", existing}, base...), "already exists"},
		{"source without due date", append([]string{"--from", noDue}, base...), "has no payment due date to keep; add --due-date"},
		{"invalid result", append([]string{"--from", greek}, base...), "Greek VAT IDs start with EL"},
		{"due date before the issue date",
			append([]string{"--from", exampleDraftFile, "--due-date", "2026-11-01"}, base...), "is before issue_date"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, _, err := runFaDraft(t, tt.args...)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
		})
	}
	data, err := os.ReadFile(existing)
	require.NoError(t, err)
	assert.Equal(t, "keep", string(data))
}

func TestWriteNewFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.txt")
	require.NoError(t, writeNewFile(path, []byte("one")))
	err := writeNewFile(path, []byte("two"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "already exists")

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "one", string(data))
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 1, "no temporary file is left behind")

	err = writeNewFile(filepath.Join(dir, "missing", "b.txt"), []byte("x"))
	assert.Error(t, err)
}
