package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/formview"
	"github.com/agnieszka-app/aga/internal/i18n"
)

// viewOptions holds the flags of view
type viewOptions struct {
	compare string
	output  string
}

func newViewCmd() *cobra.Command {
	o := &viewOptions{}
	cmd := &cobra.Command{
		Use:   "view <file.xml>",
		Short: "Show a ZUS declaration file as its form, or compare two",
		Long: `Show a KEDU file (ZUS DRA, ZUS RCA, ZUS DRA cz. II) as HTML laid out like the
printed form, page by page, to open in a browser or print. The file may come
from aga, ePłatnik, Płatnik or any other program; a KEDU file holding other
documents (a ZUS ZIPA, for one) is refused.

--compare marks every field that differs from another file of the same
declaration, with that file's value beneath, and the fields written
differently with the same value (0.00 against an empty field); the terminal
sums each document up. Save the page with --output to keep it or to send it.

It reads no books, and refuses an --output inside the books aga finds
(--books-dir, AGA_BOOKS_DIR, the current directory): the page is not part of
them.`,
		Example: `  aga view ZUS_DRA_2026-09.xml --output <dra.html>
  aga view ZUS_DRA_2026-09.xml --compare eplatnik.xml --output <compared.html>`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return o.run(args[0], stdStreams())
		},
	}
	o.bindFlags(cmd)
	return cmd
}

func init() {
	rootCmd.AddCommand(newViewCmd())
}

func (o *viewOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.compare, "compare", "", "Another KEDU file to compare with: each field that differs is marked, with its value")
	cmd.Flags().StringVarP(&o.output, "output", "o", "", "Write the HTML to this file (never overwritten) instead of stdout")
}

func (o *viewOptions) run(path string, s ioStreams) error {
	if err := freeOutput(o.output); err != nil {
		return err
	}
	if err := viewOutputOutsideBooks(o.output); err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return i18n.Errorf("read %s: %w", path, err)
	}
	return showForm(path, data, o.compare, nil, o.output, s)
}

// viewOutputOutsideBooks refuses an output inside the books aga finds
// (--books-dir, AGA_BOOKS_DIR, the current directory), when they are books:
// view reads none, but a page written there would stop every books command
func viewOutputOutsideBooks(output string) error {
	if output == "" {
		return nil
	}
	dir, _, err := resolveBooksDir()
	if err != nil {
		return nil // no books aga could find, so none to keep the page out of
	}
	r, err := repo.Open(dir)
	if errors.Is(err, repo.ErrNotBooks) {
		return nil
	}
	if err != nil {
		return err
	}
	return outputOutsideBooks(r, output)
}

// freeOutput refuses an output file that exists, before any work
func freeOutput(output string) error {
	if output == "" {
		return nil
	}
	if _, err := os.Lstat(output); err == nil {
		return i18n.Errorf("%s already exists; aga does not overwrite it", output)
	}
	return nil
}

// showForm writes the page of the KEDU file data, read from path, to output
// or stdout: compared with the file at compare when there is one, the
// summary then on stderr. notes go on the page's banner and on stderr, with
// what reading the files warns of
func showForm(path string, data []byte, compare string, notes []string, output string, s ioStreams) error {
	nameA, nameB := filepath.Base(path), filepath.Base(compare)
	if compare != "" && nameA == nameB {
		// two files of one name: the page names them by their paths
		nameA, nameB = path, compare
	}
	a, warnings, err := formview.Read(nameA, data)
	if err != nil {
		return err
	}
	for _, w := range warnings {
		notes = append(notes, w.String())
	}
	page, err := formPage(a, nameB, compare, notes, s)
	if err != nil {
		return err
	}
	if output == "" {
		_, err := s.out.Write(page)
		return err
	}
	if err := writeNewFile(output, page); err != nil {
		return err
	}
	cli.FprintSuccess(s.errOut, i18n.Sprintf("%s written: open it in a browser, and print it from there", output))
	return nil
}

// formPage is the page of a, or of a compared with the file at compare,
// named nameB; the notes and the comparison's summary go to stderr
func formPage(a formview.File, nameB, compare string, notes []string, s ioStreams) ([]byte, error) {
	if compare == "" {
		printNotes(notes, s)
		return formview.Render(a, formview.Options{Version: version, Notes: notes})
	}
	data, err := os.ReadFile(compare)
	if err != nil {
		return nil, i18n.Errorf("read %s: %w", compare, err)
	}
	b, warnings, err := formview.Read(nameB, data)
	if err != nil {
		return nil, err
	}
	for _, w := range warnings {
		notes = append(notes, w.String())
	}
	printNotes(notes, s)
	c := formview.Compare(a, b)
	for _, line := range c.Summary() {
		fmt.Fprintln(s.errOut, line)
	}
	return formview.RenderComparison(c, formview.Options{Version: version, Notes: notes})
}

func printNotes(notes []string, s ioStreams) {
	for _, n := range notes {
		cli.FprintWarning(s.errOut, n)
	}
}
