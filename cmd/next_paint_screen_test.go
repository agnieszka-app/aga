package cmd

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/testenv"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// paintedNext renders aga next with colour on, and checks that without its
// colour codes it is the plain screen byte for byte
func paintedNext(t *testing.T) string {
	t.Helper()
	plain := runNext(t)
	s, out, _ := testStreams("")
	require.NoError(t, renderNext(context.Background(), s, cli.NewPainter(true)))
	painted := out.String()
	assert.NotEqual(t, plain, painted, "something is painted")
	assert.Equal(t, plain, stripColour(painted), "stripped, the plain screen")
	return painted
}

func TestRenderNext_NoBooksPainted(t *testing.T) {
	for _, lang := range []i18n.Lang{i18n.EN, i18n.PL} {
		t.Run(string(lang), func(t *testing.T) {
			withLanguage(t)
			i18n.Set(lang)
			testenv.SetHome(t, t.TempDir())
			t.Chdir(t.TempDir())

			out := paintedNext(t)
			assert.Contains(t, out, "\n"+title("1. "+i18n.T("Create your books"))+"\n")
			assert.Contains(t, out, "   "+dim("$")+" "+prog("aga")+" "+prog("books")+" "+prog("init")+" "+flg("--nip")+" "+ph(i18n.T("<your NIP>")))
			assert.Contains(t, out, prog("aga")+" "+prog("next")+"   "+dim("# "+i18n.T("then see what comes after"))+"\n")
			assert.Contains(t, out, "     "+flg("--business-start")+"      ", "the name is painted, the padding is not")
		})
	}
}

func TestRenderNext_QuotedBooksDirPainted(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	t.Chdir(t.TempDir())
	missing := filepath.Join(t.TempDir(), "my #books dir")
	old := booksDirFlag
	booksDirFlag = missing
	t.Cleanup(func() { booksDirFlag = old })

	quoted := userShell.path(missing)
	require.Equal(t, "'", quoted[:1], "the path is quoted")
	out := paintedNext(t)
	assert.Contains(t, out, flg("--books-dir")+" "+quoted+" "+flg("--nip"), "the quoted path is one plain word, its # no comment")
	assert.Contains(t, out, prog("aga")+" "+prog("next")+" "+flg("--books-dir")+" "+quoted+"   "+dim("# then see what comes after"))
}

func TestRenderNext_PowerShellPainted(t *testing.T) {
	setShell(t, powerShell)
	home := filepath.Join(t.TempDir(), "Jan Kowalski")
	require.NoError(t, os.Mkdir(home, 0o700))
	testenv.SetHome(t, home)
	t.Chdir(t.TempDir())
	other := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(other, "notes.txt"), nil, 0o600))
	t.Setenv(booksDirEnv, other)

	out := paintedNext(t)
	assert.Contains(t, out, dim("$")+` cd `+ph("<new-directory>")+`; `+prog("aga")+" "+prog("next")+"   "+dim("# then see what comes after")+"\n")
}

func TestRenderNext_FirstInvoicePainted(t *testing.T) {
	r := newTestBooks(t)
	out := paintedNext(t)
	assert.Contains(t, out, label("Books:")+" "+bold(r.Dir())+" (", "the label blue, the path bold")
	assert.Contains(t, out, "\n"+label("Open months:")+" ")
	assert.Contains(t, out, " "+dim("·")+" ", "the overview's separators")
	assert.Contains(t, out, "\n"+title("Next steps:")+"\n")
	assert.Contains(t, out, "   "+title("a) issue it through aga")+"\n")
	assert.Contains(t, out, "   Write "+bold("<invoice.json>")+" outside the books (")
	assert.Contains(t, out, "\n   "+label("Arguments:")+"\n", "the label without its indent")
	assert.Contains(t, out, "\x1b[1;34m\"schema\"\x1b[0m", "the example's keys")
	assert.Contains(t, out, "\x1b[0;32m\"\x1b[0m\x1b[33m<client>\x1b[0m\x1b[0;32m\"\x1b[0m", "a placeholder inside a string")
	assert.Contains(t, out, prog("aga")+" "+prog("books")+" "+prog("import")+" "+ph("<invoice.json>")+" "+flg("--ksef-number")+" "+ph("<KSeF number>"))
	assert.Contains(t, out, "     "+ph("<invoice.json>"), "a placeholder in the Arguments block")
}

func TestRenderNext_KSeFLinePainted(t *testing.T) {
	septemberBooks(t)
	setKSeFCredentials(t, "prod")
	out := paintedNext(t)
	assert.Contains(t, out, "\n"+label("KSeF:")+" prod "+dim("·")+" token "+dim("·")+" NIP 5555555555\n")
}
