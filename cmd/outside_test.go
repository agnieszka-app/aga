package cmd

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/agnieszka-app/aga/internal/books/repo"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStrayPaths(t *testing.T) {
	assert.Equal(t, []string{"invoice.json", "notes/a.txt", "inputsx.json"}, strayPaths([]string{
		"invoice.json", "inputs/sales/2026/FV-1.json", "documents/sales/2026/FV-1.xml", "notes/a.txt",
		".credentials/ksef_credentials.0123456789abcdef.cred", "config.json", ".gitignore", "inputsx.json",
	}), "aga's places and nothing else are its own")
	assert.Empty(t, strayPaths(nil))
}

// a file put in the books by hand: the command refuses as before, and the
// error explains the file
func TestStrayHint_RefusedCommand(t *testing.T) {
	r := newTestBooks(t)
	ctx := context.Background()
	before := head(t, r)
	require.NoError(t, os.WriteFile(filepath.Join(r.Dir(), "invoice.json"), []byte("{}"), 0o600))

	zus := &booksZUSPaidOptions{}
	parseOpts(t, zus, "--date", "2026-10-18", "--for", "2026-10", "--social", "1788.29", "--labour-fund", "138.47", "--health", "483.95")
	s, _, _ := testStreams("")
	err := zus.run(ctx, r, s)
	require.Error(t, err)

	var out bytes.Buffer
	reportError(&out, &cobra.Command{Use: "zus-paid"}, runError{err})
	assert.Equal(t, "Error: books directory has uncommitted changes: invoice.json\n"+
		"invoice.json is not part of the books: aga commits only what it writes there, so move it out of the books, and if aga needs it, pass its new path\n", out.String())
	assert.Equal(t, before, head(t, r), "nothing committed")
}

func TestStrayHint_Cases(t *testing.T) {
	report := func(err *repo.DirtyError) string {
		var out bytes.Buffer
		reportError(&out, &cobra.Command{Use: "x"}, runError{err})
		return out.String()
	}
	dir := t.TempDir()

	several := report(&repo.DirtyError{Dir: dir, Paths: []string{"a.pdf", "notes.txt"}, Untracked: []string{"a.pdf", "notes.txt"}})
	assert.Contains(t, several, "a.pdf, notes.txt are not part of the books: aga commits only what it writes there, so move them out of the books, and if aga needs them, pass their new paths\n")

	edited := report(&repo.DirtyError{Dir: dir, Paths: []string{"inputs/settings.json"}})
	assert.Equal(t, "Error: books directory has uncommitted changes: inputs/settings.json\n", edited, "an edited tracked file keeps today's message")

	// a send that stopped leaves its untracked documents: only the send hint
	journal := filepath.Join(dir, "documents/sales/2026/FV-2026-10-001.ksef.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(journal), 0o700))
	require.NoError(t, os.WriteFile(journal, []byte(sendingJournal("FV/2026/10/001")), 0o600))
	paths := []string{"documents/sales/2026/FV-2026-10-001.ksef.json", "documents/sales/2026/FV-2026-10-001.xml"}
	send := report(&repo.DirtyError{Dir: dir, Paths: paths, Untracked: paths})
	assert.Contains(t, send, "finish it with: aga invoice issue FV/2026/10/001\n")
	assert.NotContains(t, send, "not part of the books")
}

// config language commits config.json alone: a stray file stops it with the
// hint too
func TestStrayHint_ConfigLanguage(t *testing.T) {
	r := newTestBooks(t)
	require.NoError(t, os.WriteFile(filepath.Join(r.Dir(), "notes.txt"), []byte("x"), 0o600))
	err := requireOnlyConfig(context.Background(), r)
	require.Error(t, err)
	assert.Equal(t, "notes.txt is not part of the books: aga commits only what it writes there, so move it out of the books, and if aga needs it, pass its new path", strayHint(err))
}

func TestNext_StrayFiles(t *testing.T) {
	r := newTestBooks(t)
	require.NoError(t, os.WriteFile(filepath.Join(r.Dir(), "invoice.json"), []byte("{}"), 0o600))
	out := runNext(t)
	assert.Contains(t, out, "1. Move this file out of the books\n   invoice.json is not part of the books: aga commits only what it writes there")
	assert.NotContains(t, out, "Commit your edits", "a stray alone is not committed with replay")

	require.NoError(t, r.WriteFile("inputs/params/2027.json", []byte("{}\n")))
	out = runNext(t)
	assert.Contains(t, out, "1. Move this file out of the books\n")
	assert.Contains(t, out, "2. Commit your edits\n   uncommitted changes: inputs/params/2027.json\n", "the edit next to the stray")
	assert.NotContains(t, out, "uncommitted changes: inputs/params/2027.json, invoice.json")

	require.NoError(t, os.WriteFile(filepath.Join(r.Dir(), "fv.pdf"), []byte("%PDF"), 0o600))
	assert.Contains(t, runNext(t), "1. Move these files out of the books\n   fv.pdf, invoice.json are not part of the books")
}

func inBooksMessage(path, dir string) string {
	return path + " is inside the books (" + dir + "): aga keeps only what it writes there, so move it out and pass its new path"
}

func TestInputOutsideBooks(t *testing.T) {
	r := newTestBooks(t)
	ctx := context.Background()
	stray := filepath.Join(r.Dir(), "invoice.json")
	require.NoError(t, os.WriteFile(stray, []byte("{}"), 0o600))

	assert.EqualError(t, inputOutsideBooks(ctx, r, stray), inBooksMessage(stray, r.Dir()))
	assert.NoError(t, inputOutsideBooks(ctx, r, filepath.Join(r.Dir(), "inputs", "settings.json")), "a file aga committed")
	assert.NoError(t, inputOutsideBooks(ctx, r, writeInvoice(t, "{}")), "a file outside")
	assert.NoError(t, inputOutsideBooks(ctx, r, "-"), "standard input")
	assert.NoError(t, inputOutsideBooks(ctx, r, filepath.Join(r.Dir(), "missing.json")), "a missing file is for the read to report")

	t.Chdir(r.Dir())
	assert.EqualError(t, inputOutsideBooks(ctx, r, "invoice.json"), inBooksMessage("invoice.json", r.Dir()), "a relative path from inside the books")
}

// runCobra runs a command as aga would, flags and RunE included
func runCobra(cmd *cobra.Command, args ...string) error {
	cmd.SetArgs(args)
	cmd.SetContext(context.Background())
	cmd.SilenceUsage, cmd.SilenceErrors = true, true
	cmd.SetOut(&bytes.Buffer{})
	cmd.SetErr(&bytes.Buffer{})
	return cmd.Execute()
}

// an invoice.json written in the books, as aga next used to invite: refused
// before it is read, and the books stay as they were
func TestBooksImport_InputInsideBooks(t *testing.T) {
	r := newTestBooks(t)
	before := head(t, r)
	inside := filepath.Join(r.Dir(), "invoice.json")
	require.NoError(t, os.WriteFile(inside, []byte(invoiceJSON("FV/2026/09/001", "2026-09-30", "5000.00")), 0o600))

	assert.EqualError(t, runCobra(newBooksImportCmd(), inside, "--yes"), inBooksMessage(inside, r.Dir()))
	assert.Equal(t, before, head(t, r), "nothing committed")
	status, err := r.Status(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []string{"invoice.json"}, status, "the file left where it is, nothing else written")

	// schema errors come after: an unreadable file inside is refused for its place
	bad := filepath.Join(r.Dir(), "bad.json")
	require.NoError(t, os.WriteFile(bad, []byte("{}"), 0o600))
	assert.EqualError(t, runCobra(newBooksImportCmd(), bad, "--yes"), inBooksMessage(bad, r.Dir()))

	outside := filepath.Join(t.TempDir(), "invoice.json")
	require.NoError(t, os.Rename(inside, outside))
	require.NoError(t, os.Remove(bad))
	_, err = runImport(t, r, "", outside, "--yes")
	require.NoError(t, err, "the same file imports from outside")
	assert.NotEqual(t, before, head(t, r))
}

func TestBooksImportPurchase_InputInsideBooks(t *testing.T) {
	r := newTestBooks(t)
	before := head(t, r)
	inside := filepath.Join(r.Dir(), "purchase.json")
	require.NoError(t, os.WriteFile(inside, []byte("{}"), 0o600))
	assert.EqualError(t, runCobra(newBooksImportPurchaseCmd(), inside, "--yes"), inBooksMessage(inside, r.Dir()))
	assert.Equal(t, before, head(t, r))
}

func TestInvoiceSetup_InputInsideBooks(t *testing.T) {
	r := newTestBooks(t)
	data, err := os.ReadFile(infaktXML)
	require.NoError(t, err)

	inside := filepath.Join(r.Dir(), "fv.xml")
	require.NoError(t, os.WriteFile(inside, data, 0o600))
	_, _, err = runInvoiceSetup(t, r, "--from", inside)
	assert.EqualError(t, err, inBooksMessage(inside, r.Dir()))
	require.NoError(t, os.Remove(inside))

	// aga's own file in the books, as the start page sets up from the sale
	// fetch brought: read as it is
	require.NoError(t, r.WriteFile("documents/sales/2026/1-12-2026.xml", data))
	_, err = r.Commit(context.Background(), "invoice: fetch 2026-01-01..2026-01-31")
	require.NoError(t, err)
	_, _, err = runInvoiceSetup(t, r, "--from", filepath.Join(r.Dir(), "documents", "sales", "2026", "1-12-2026.xml"))
	require.NoError(t, err)
	assert.Equal(t, "invoice: setup", lastCommitMessage(t, r))
}

func TestInvoiceNewAndClientAdd_InputInsideBooks(t *testing.T) {
	r := newTestBooks(t)
	inside := filepath.Join(r.Dir(), "draft.json")
	require.NoError(t, os.WriteFile(inside, []byte("{}"), 0o600))

	_, err := runNew(t, r, "--from", inside, "--client", "acme")
	assert.EqualError(t, err, inBooksMessage(inside, r.Dir()))
	_, err = runClientAdd(t, r, "--from", inside)
	assert.EqualError(t, err, inBooksMessage(inside, r.Dir()))
}

func TestKSeFConfig_KeyInsideBooks(t *testing.T) {
	r := newTestBooks(t)
	before := head(t, r)
	data, err := os.ReadFile(certFixture("ec-enc.key"))
	require.NoError(t, err)
	key := filepath.Join(r.Dir(), "ksef.key")
	require.NoError(t, os.WriteFile(key, data, 0o600))

	_, err = runKSeFConfig(t, "test-password\n", configNow, "--cert", certFixture("ec.crt"), "--key", key, "--key-password-stdin")
	assert.EqualError(t, err, inBooksMessage(key, r.Dir()), "a private key is never kept in the books")
	assert.Equal(t, before, head(t, r))
}

func outBooksMessage(path, dir string) string {
	return path + " is inside the books (" + dir + "): write it elsewhere, it is not part of the books"
}

// every file aga writes for you beside the books refuses a place inside them,
// before any work, and writes and records nothing
func TestOutput_InsideBooks(t *testing.T) {
	r := newTestBooks(t)
	before := head(t, r)
	out := func(name string) string { return filepath.Join(r.Dir(), name) }
	tests := []struct {
		name string
		run  func(path string) error
	}{
		{"books jpk-v7m", func(p string) error { _, err := runJPKV7M(t, r, "2026-09", "--check", "--output", p); return err }},
		{"books vat-ue", func(p string) error { _, err := runVATUE(t, r, "2026-09", "--check", "--output", p); return err }},
		{"books zus-dra", func(p string) error { _, err := runZUSDRA(t, r, "2026-09", "--check", "--output", p); return err }},
		{"books zus-dra --html", func(p string) error { _, err := runZUSDRA(t, r, "2026-09", "--html", "--output", p); return err }},
		{"books jpk-ewp", func(p string) error { _, err := runJPKEWP(t, r, 2026, "--check", "--output", p); return err }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := out("look.xml")
			assert.EqualError(t, tt.run(p), outBooksMessage(p, r.Dir()))
			assert.NoFileExists(t, p)
			deeper := out(filepath.Join("jpk", "copy.xml"))
			assert.EqualError(t, tt.run(deeper), outBooksMessage(deeper, r.Dir()), "under one of aga's own directories too")
		})
	}
	assert.Equal(t, before, head(t, r), "nothing recorded")
	requireClean(t, r)
}

func TestView_OutputInsideBooks(t *testing.T) {
	r := newTestBooks(t)
	inside := filepath.Join(r.Dir(), "dra.html")
	_, _, err := runView(t, keduFull, "--output", inside)
	assert.EqualError(t, err, outBooksMessage(inside, r.Dir()))
	assert.NoFileExists(t, inside)

	outside := filepath.Join(t.TempDir(), "dra.html")
	_, _, err = runView(t, keduFull, "--output", outside)
	require.NoError(t, err)
	assert.FileExists(t, outside)

	// no books where aga looks: view writes where it is told, as before
	kedu, err := filepath.Abs(keduFull)
	require.NoError(t, err)
	t.Setenv(booksDirEnv, "")
	plain := t.TempDir()
	t.Chdir(plain)
	_, _, err = runView(t, kedu, "--output", "dra.html")
	require.NoError(t, err)
	assert.FileExists(t, filepath.Join(plain, "dra.html"))
}
