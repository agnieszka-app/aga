package cmd

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/testenv"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// withLanguage restores the process-wide language after a test
func withLanguage(t *testing.T) {
	t.Helper()
	old := i18n.Current()
	t.Cleanup(func() { i18n.Set(old) })
}

func TestDefaultToPolish(t *testing.T) {
	withLanguage(t)
	t.Setenv("AGA_LANG", "")
	empty := t.TempDir()

	i18n.Set(i18n.EN)
	defaultToPolish(empty)
	assert.Equal(t, i18n.PL, i18n.Current(), "nothing chose a language")

	i18n.Set(i18n.EN)
	t.Setenv("AGA_LANG", "en")
	defaultToPolish(empty)
	assert.Equal(t, i18n.EN, i18n.Current(), "AGA_LANG chose it")
	t.Setenv("AGA_LANG", "")

	old := langFlag
	t.Cleanup(func() { langFlag = old })
	langFlag = "en"
	defaultToPolish(empty)
	assert.Equal(t, i18n.EN, i18n.Current(), "--lang chose it")
	langFlag = ""

	r := newTestBooks(t)
	defaultToPolish(r.Dir())
	assert.Equal(t, i18n.EN, i18n.Current(), "the books chose it")
}

func TestLangFromArgs(t *testing.T) {
	assert.Equal(t, "pl", langFromArgs([]string{"next", "--lang", "pl"}))
	assert.Equal(t, "en", langFromArgs([]string{"--lang=en", "next"}))
	assert.Equal(t, "", langFromArgs([]string{"books", "import", "--", "--lang", "pl"}), "after -- it is an argument")
	assert.Equal(t, "", langFromArgs([]string{"next"}))
}

func TestBooksDirFromArgs(t *testing.T) {
	t.Setenv(booksDirEnv, "")
	assert.Equal(t, ".", booksDirFromArgs([]string{"next"}))
	t.Setenv(booksDirEnv, "/env/books")
	assert.Equal(t, "/env/books", booksDirFromArgs([]string{"next"}))
	assert.Equal(t, "/flag/books", booksDirFromArgs([]string{"next", "--books-dir", "/flag/books"}))
	assert.Equal(t, "/flag/books", booksDirFromArgs([]string{"--books-dir=/flag/books", "config", "language"}))
}

// writeConfig writes config.json into the books without committing it
func writeConfig(t *testing.T, r *repo.Repo, content string) {
	t.Helper()
	require.NoError(t, r.WriteFile(books.ConfigFile, []byte(content)))
}

func TestResolveLanguage(t *testing.T) {
	withLanguage(t)
	r := newTestBooks(t)
	writeConfig(t, r, `{"schema":"config/v1","language":"pl"}`)

	warning, err := resolveLanguage([]string{"next"}, "")
	require.NoError(t, err)
	assert.Empty(t, warning)
	assert.Equal(t, i18n.PL, i18n.Current(), "from the books")

	_, err = resolveLanguage(nil, "en")
	require.NoError(t, err)
	assert.Equal(t, i18n.EN, i18n.Current(), "AGA_LANG over the books")

	_, err = resolveLanguage([]string{"--lang", "pl"}, "en")
	require.NoError(t, err)
	assert.Equal(t, i18n.PL, i18n.Current(), "--lang over everything")

	_, err = resolveLanguage([]string{"--lang", "de"}, "")
	assert.EqualError(t, err, `--lang: unsupported language "de": use en or pl`)

	_, err = resolveLanguage([]string{"next", "--books-dir", t.TempDir()}, "")
	require.NoError(t, err)
	assert.Equal(t, i18n.EN, i18n.Current(), "--books-dir names other books, without a language")

	writeConfig(t, r, `{"schema":"config/v1","language":"de"}`)
	warning, err = resolveLanguage(nil, "")
	require.NoError(t, err, "a bad config value does not stop aga")
	assert.Equal(t, `ignoring the language in the books: config.json: language: unsupported language "de": use en or pl`, warning)
	assert.Equal(t, i18n.EN, i18n.Current())

	writeConfig(t, r, `{"schema":"config/v1","language":"ru"}`)
	warning, err = resolveLanguage(nil, "")
	require.NoError(t, err, "books in Russian, which aga no longer speaks")
	assert.Equal(t, `ignoring the language in the books: config.json: language: unsupported language "ru": use en or pl`, warning)
	assert.Equal(t, i18n.EN, i18n.Current())

	writeConfig(t, r, "{broken")
	warning, err = resolveLanguage(nil, "")
	require.NoError(t, err)
	assert.Contains(t, warning, "ignoring the language in the books: config.json: decode config/v1")
}

// aga expands no ~: a books directory given with one names no books, so their
// language is not read (the command then refuses the ~)
func TestResolveLanguage_TildeInBooksDir(t *testing.T) {
	withLanguage(t)
	r := newTestBooks(t)
	writeConfig(t, r, `{"schema":"config/v1","language":"pl"}`)
	testenv.SetHome(t, filepath.Dir(r.Dir()))
	t.Setenv(booksDirEnv, "")
	t.Chdir(t.TempDir())

	_, err := resolveLanguage([]string{"books", "register", "--books-dir", "~/" + filepath.Base(r.Dir())}, "")
	require.NoError(t, err)
	assert.Equal(t, i18n.EN, i18n.Current(), "the home's books are not looked up")

	_, err = resolveLanguage([]string{"books", "register", "--books-dir", r.Dir()}, "")
	require.NoError(t, err)
	assert.Equal(t, i18n.PL, i18n.Current(), "the full path finds them")
}

func TestResolveLanguage_OnlyFromBooks(t *testing.T) {
	withLanguage(t)
	t.Setenv(booksDirEnv, "")
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"language":"pl"}`), 0o600))
	t.Chdir(dir)

	warning, err := resolveLanguage([]string{"ksef", "list"}, "")
	require.NoError(t, err)
	assert.Empty(t, warning, "another program's config.json is not aga's")
	assert.Equal(t, i18n.EN, i18n.Current())
}

func TestConfigLanguage(t *testing.T) {
	withLanguage(t)
	r := newTestBooks(t)
	ctx := context.Background()

	s, out, _ := testStreams("")
	require.NoError(t, setLanguage(ctx, "PL", s))
	assert.Equal(t, "✓ Ustawiono język: pl\n", out.String(), "confirmed in the new language")
	data, err := r.ReadFile(books.ConfigFile)
	require.NoError(t, err)
	assert.Equal(t, "{\n  \"schema\": \"config/v1\",\n  \"language\": \"pl\"\n}\n", string(data))
	assert.Equal(t, "config: language pl", lastCommitMessage(t, r))
	require.NoError(t, r.RequireClean(ctx))

	s, out, _ = testStreams("")
	require.NoError(t, showLanguage(s))
	assert.Equal(t, "Język: pl (źródło: "+filepath.Join(r.Dir(), "config.json")+")\n", out.String())

	before := head(t, r)
	require.NoError(t, setLanguage(ctx, "pl", s))
	assert.Equal(t, before, head(t, r), "the same language again commits nothing")

	t.Setenv("AGA_LANG", "en")
	i18n.Set(i18n.EN)
	s, out, _ = testStreams("")
	require.NoError(t, showLanguage(s))
	assert.Equal(t, "Language: en (from AGA_LANG)\n", out.String())

	s, _, _ = testStreams("")
	assert.EqualError(t, setLanguage(ctx, "de", s), `unsupported language "de": use en or pl`)
}

func TestConfigLanguage_RepairsAndRefuses(t *testing.T) {
	withLanguage(t)
	r := newTestBooks(t)
	ctx := context.Background()
	s, _, _ := testStreams("")

	writeConfig(t, r, "{broken")
	require.NoError(t, setLanguage(ctx, "pl", s), "a broken config.json is replaced, even uncommitted")
	assert.Equal(t, "config: language pl", lastCommitMessage(t, r))

	require.NoError(t, r.WriteFile("inputs/notes.json", []byte("{}")))
	var dirty *repo.DirtyError
	require.ErrorAs(t, setLanguage(ctx, "en", s), &dirty, "other edits are committed first")
	assert.Equal(t, []string{"inputs/notes.json"}, dirty.Paths)

	empty := t.TempDir()
	t.Setenv(booksDirEnv, empty)
	assert.EqualError(t, setLanguage(ctx, "en", s), empty+" (AGA_BOOKS_DIR) is not a books directory: cd into your books, or use --books-dir or AGA_BOOKS_DIR")
}

func TestReplay_ConfigEdit(t *testing.T) {
	r := newTestBooks(t)
	ctx := context.Background()
	s, _, _ := testStreams("")

	writeConfig(t, r, `{"schema":"config/v1","language":"pl"}`)
	require.NoError(t, (&booksReplayOptions{}).run(ctx, r, s), "no --reason: config.json is not an input")
	assert.Equal(t, "books: replay", lastCommitMessage(t, r))
	require.NoError(t, r.RequireClean(ctx))

	writeConfig(t, r, `{"schema":"config/v1","language":"de"}`)
	assert.EqualError(t, (&booksReplayOptions{}).run(ctx, r, s), `config.json: language: unsupported language "de": use en or pl`)

	writeConfig(t, r, `{"schema":"config/v1","ksef":{"environment":"staging"}}`)
	assert.EqualError(t, (&booksReplayOptions{}).run(ctx, r, s), `config.json: ksef.environment: "staging" is not prod, test or demo`)
}

func TestConfigLanguage_KeepsTheKSeFBlock(t *testing.T) {
	withLanguage(t)
	r := newTestBooks(t)
	ctx := context.Background()
	s, _, _ := testStreams("")
	block := `"ksef":{"environment":"test","credentials":"3f9c2e7a1b4d8c06"}`

	writeConfig(t, r, `{"schema":"config/v1","language":"de",`+block+`}`)
	require.NoError(t, setLanguage(ctx, "pl", s), "a bad language is replaced")
	c, err := books.LoadConfig(r.FS())
	require.NoError(t, err)
	assert.Equal(t, "pl", c.Language)
	assert.Equal(t, &books.KSeFConfig{Environment: "test", Credentials: "3f9c2e7a1b4d8c06"}, c.KSeF, "the trial books stay trial books")

	writeConfig(t, r, `{"schema":"config/v1","ksef":{"environment":"staging"}}`)
	assert.EqualError(t, setLanguage(ctx, "en", s),
		`config.json: ksef.environment: "staging" is not prod, test or demo; fix the file (aga books replay checks it)`)
	writeConfig(t, r, `{broken `+block)
	assert.ErrorContains(t, setLanguage(ctx, "en", s), "fix the file (aga books replay checks it)",
		"unreadable, but it held a credentials id")
}
