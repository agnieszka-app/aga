package cmd

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/spf13/cobra"
)

// configCmd groups the commands that change aga's settings in the books
var configCmd = &cobra.Command{
	Use:   "config",
	Short: "Show or change aga settings kept in the books (config.json)",
}

func newConfigLanguageCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "language [en|pl]",
		Short: "Show or set the output language",
		Long: `Without an argument, show the output language and where it comes from. With
one, save it in config.json of the books and commit it; aga finds the books
as for every books command (--books-dir, AGA_BOOKS_DIR, the current
directory). --lang and AGA_LANG still override it for a single run. Polish
tax and ZUS terms stay in Polish in every language.`,
		Example: `  aga config language
  aga config language pl`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return showLanguage(stdStreams())
			}
			return setLanguage(cmd.Context(), args[0], stdStreams())
		},
	}
}

func init() {
	configCmd.AddCommand(newConfigLanguageCmd())
	rootCmd.AddCommand(groupCommand(configCmd))
}

// showLanguage prints the language in use and its source
func showLanguage(s ioStreams) error {
	var source any = i18n.M("default")
	switch {
	case langFlag != "":
		source = "--lang"
	case os.Getenv("AGA_LANG") != "":
		source = "AGA_LANG"
	default:
		if dir, _, err := resolveBooksDir(); err == nil {
			if lang, file, err := booksLanguage(dir); err == nil && lang != "" {
				source = file
			}
		}
	}
	fprintLabeled(s.out, cli.PainterFor(s.out), i18n.Sprintf("Language: %s (from %s)\n", i18n.Current(), source))
	return nil
}

// setLanguage saves the language in config.json of the books, commits it and
// switches to it. A broken language or a broken file is replaced, so the
// language can always be repaired, unless that would lose the ksef block
func setLanguage(ctx context.Context, value string, s ioStreams) error {
	l, err := i18n.Parse(value)
	if err != nil {
		return err
	}
	r, err := openBooks()
	if err != nil {
		return err
	}
	if err := requireOnlyConfig(ctx, r); err != nil {
		return err
	}
	c, err := repairableConfig(r)
	if err != nil {
		return err
	}
	c.Language = string(l)
	if err := commitConfig(ctx, r, c, "config: language "+string(l)); err != nil {
		return err
	}
	i18n.Set(l)
	fmt.Fprint(s.out, cli.PainterFor(s.out).Marked(i18n.Sprintf("✓ Language set to %s\n", l)))
	return nil
}

// requireOnlyConfig refuses uncommitted changes other than config.json, which
// a commit of config.json would take along
func requireOnlyConfig(ctx context.Context, r *repo.Repo) error {
	_, err := r.RequireCleanExcept(ctx, func(p string) bool { return p == books.ConfigFile })
	return err
}

// commitConfig writes c as config.json and commits it with message, when the
// file changed
func commitConfig(ctx context.Context, r *repo.Repo, c books.Config, message string) error {
	data, err := books.MarshalDocument(c)
	if err != nil {
		return err
	}
	if err := r.WriteFile(books.ConfigFile, data); err != nil {
		return err
	}
	changed, err := r.Status(ctx)
	if err != nil || len(changed) == 0 {
		return err
	}
	_, err = r.Commit(ctx, message)
	return err
}

// repairableConfig is config.json of the books as config language can rewrite
// it: as it is when it is valid; with a bad language, the rest kept; replaced
// when unreadable, unless it has a ksef block, whose credentials id would be
// lost, or that block is the broken part
func repairableConfig(r *repo.Repo) (books.Config, error) {
	c, loadErr := books.LoadConfig(r.FS())
	if loadErr == nil {
		return c, nil
	}
	refuse := func() (books.Config, error) {
		return books.Config{}, i18n.Wrap(loadErr, "%v; fix the file (aga books replay checks it)", loadErr)
	}
	data, err := r.ReadFile(books.ConfigFile)
	if err != nil {
		return books.Config{}, err
	}
	c, err = books.Decode[books.Config](data)
	if err != nil {
		if bytes.Contains(data, []byte(`"ksef"`)) {
			return refuse()
		}
		return books.NewConfig(), nil
	}
	if c.KSeF != nil && c.KSeF.Validate() != nil {
		return refuse()
	}
	return c, nil
}

// defaultToPolish switches to Polish when nothing chose the language: no
// --lang, no AGA_LANG and no language in the books at dir. books init and
// aga next use it, since new books are in Polish
func defaultToPolish(dir string) {
	if langFlag != "" || os.Getenv("AGA_LANG") != "" {
		return
	}
	if lang, _, _ := booksLanguage(dir); lang == "" {
		i18n.Set(i18n.PL)
	}
}

// booksLanguage is the language in config.json of the books at dir, with the
// file's path; nothing when dir holds no books or the file sets no language
func booksLanguage(dir string) (lang, file string, err error) {
	r, err := repo.Open(dir)
	if err != nil {
		return "", "", nil // no books, so no language from them
	}
	c, err := books.LoadConfig(r.FS())
	if err != nil {
		return "", "", err
	}
	return c.Language, filepath.Join(r.Dir(), books.ConfigFile), nil
}
