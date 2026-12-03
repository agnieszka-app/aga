package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/types"

	"github.com/spf13/cobra"
)

// --- next ---

func newNextCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "next",
		Short: "Suggest what to do next in the books, invoicing and KSeF, with example commands",
		Long: `Look at the books directory, the books, their invoices and the stored KSeF
credentials, and list what to do next, most urgent first, each with example
commands or an example input file to write. Start here when setting up aga
from scratch. Nothing is written in the books, and KSeF is not asked.`,
		Example: `  aga next
  aga next --books-dir books`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, _, err := resolveBooksDir()
			if err != nil {
				return err
			}
			defaultToPolish(dir)
			return printNext(cmd.Context(), stdStreams())
		},
	}
}

func init() {
	rootCmd.AddCommand(newNextCmd())
}

// printNext prints the next steps; before there are books it explains how to
// create them
func printNext(ctx context.Context, s ioStreams) error {
	return renderNext(ctx, s, cli.PainterFor(s.out))
}

// renderNext is printNext with the painter given, so tests can paint
func renderNext(ctx context.Context, s ioStreams, p cli.Painter) error {
	dir, source, err := resolveBooksDir()
	if err != nil {
		return err
	}
	r, err := repo.Open(dir)
	if errors.Is(err, repo.ErrNotBooks) {
		writeSteps(s.out, p, []books.Step{notBooksStep(dir, source)})
		return nil
	}
	if err != nil {
		return err
	}

	fmt.Fprint(s.out, p.Labeled(i18n.Sprintf("Books: %s (%s)\n", p.Strong(r.Dir()), source)))
	if w := oneDriveWarning(r.Dir()); w != "" {
		cli.FprintWarning(s.out, w)
	}
	entries, err := r.StatusEntries(ctx)
	if err != nil {
		return err
	}
	var dirty, untracked []string
	for _, e := range entries {
		dirty = append(dirty, e.Path)
		if e.Untracked() {
			untracked = append(untracked, e.Path)
		}
	}
	if number, ok := unfinishedSend(r.Dir(), dirty); ok {
		writeSteps(s.out, p, []books.Step{{
			Title:    i18n.T("Finish sending an invoice"),
			Why:      []string{i18n.Sprintf("the send of invoice %s stopped before it was committed (uncommitted: %s)", number, strings.Join(dirty, ", "))},
			Commands: []string{"aga invoice issue " + number},
		}})
		return nil
	}
	if len(dirty) > 0 {
		writeSteps(s.out, p, dirtySteps(dirty, strayPaths(untracked)))
		return nil
	}

	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	writeBooksOverview(s.out, p, state)
	nip := ""
	if state.ledger.Settings != nil {
		nip = state.ledger.Settings.TaxpayerNIP
	}
	cfg, err := books.LoadConfig(r.FS())
	var creds *types.KSeFCredentials
	if err == nil {
		creds, err = ksefCredentials(r, cfg, nip)
	}
	line, ksefStep := ksefStatus(cfg, creds, err, time.Now())
	if line != "" {
		fmt.Fprintln(s.out, strings.ReplaceAll(p.Labeled(line), " · ", " "+p.Dim("·")+" "))
	}
	var steps []books.Step
	if ksefStep != nil {
		steps = append(steps, *ksefStep)
	}
	fromInvoices, err := invoiceSteps(r, state)
	if err != nil {
		return err
	}
	steps = append(steps, fromInvoices...)
	fromClients, err := clientSteps(r, state)
	if err != nil {
		return err
	}
	steps = append(steps, fromClients...)
	fromAccounts, err := accountSteps(r)
	if err != nil {
		return err
	}
	steps = append(steps, fromAccounts...)
	readOnly := ksefReadOnly(r)
	closeNotes, err := skippedSaleNotes(r)
	if err != nil {
		return err
	}
	steps = append(steps, state.ledger.NextSteps(booksToday(), books.NextOptions{
		Issuing:     r.Exists(invoices.ProfilePath) && !readOnly,
		HashCommand: userShell.sha256(i18n.T("<invoice.pdf>")),
		ReadOnly:    readOnly,
		CloseNotes:  closeNotes,
	})...)
	if len(steps) == 0 {
		i18n.Fprintf(s.out, "\nNothing to do: the books are up to date.\n")
		return nil
	}
	writeSteps(s.out, p, steps)
	return nil
}

// dirtySteps are the steps for uncommitted changes: files put in the books by
// hand are moved out, and the other changes are committed with books replay
func dirtySteps(dirty, strays []string) []books.Step {
	var steps []books.Step
	if len(strays) > 0 {
		title := i18n.T("Move this file out of the books")
		if len(strays) > 1 {
			title = i18n.T("Move these files out of the books")
		}
		steps = append(steps, books.Step{Title: title, Why: []string{strayText(strays)}})
	}
	rest := slices.DeleteFunc(slices.Clone(dirty), func(p string) bool { return slices.Contains(strays, p) })
	if len(rest) > 0 {
		steps = append(steps, books.Step{
			Title:    i18n.T("Commit your edits"),
			Why:      []string{i18n.Sprintf("uncommitted changes: %s", strings.Join(rest, ", "))},
			Commands: []string{fmt.Sprintf(`aga books replay --reason "%s"`, i18n.T("<what you changed>"))},
		})
	}
	return steps
}

// notBooksStep shows how to create books when the chosen directory has none:
// in that directory when it is missing or empty, elsewhere when it holds
// other files, since books init needs a new or empty directory
func notBooksStep(dir, source string) books.Step {
	abs := absPath(dir)
	// books init finds the directory as aga next did; only a --books-dir
	// must be typed again
	dirFlag, next := "", "aga next"
	if source == "--books-dir" {
		dirFlag = userShell.path(abs)
		next += " --books-dir " + dirFlag
	}
	// books init would create the books here, inside OneDrive or not
	why := func(reason string) []string {
		if w := oneDriveWarning(abs); w != "" {
			return []string{reason, w}
		}
		return []string{reason}
	}
	entries, err := os.ReadDir(abs)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return createBooksStep(dirFlag, next, why(i18n.Sprintf("the books directory %s (%s) does not exist yet: books init creates it with the books", abs, source))...)
	case err == nil && len(entries) == 0:
		return createBooksStep(dirFlag, next, why(i18n.Sprintf("the books directory %s (%s) is empty: books init creates the books there", abs, source))...)
	}
	elsewhere := i18n.T("<new-directory>")
	return createBooksStep(elsewhere, userShell.then("cd "+elsewhere, "aga next"),
		i18n.Sprintf("the books directory %s (%s) holds other files, not books: books init needs a new or empty directory", abs, source),
		i18n.Sprintf("create the books in a new, empty directory, then work there (%s) or set %s", "cd "+elsewhere, userShell.assign(booksDirEnv, elsewhere)))
}

// booksInitFormURL is the start page's books init form, which asks about the
// business and builds its books init command: the English page, and the
// Polish one at the site's root for Polish output (booksInitFormURLFor)
const booksInitFormURL = "https://agnieszka.app/en/start/#books-init"

// booksInitFormURLPL is the Polish start page's form
const booksInitFormURLPL = "https://agnieszka.app/start/#books-init"

// booksInitFormURLFor is the form's page in the output language
func booksInitFormURLFor(l i18n.Lang) string {
	if l == i18n.PL {
		return booksInitFormURLPL
	}
	return booksInitFormURL
}

// createBooksStep shows how to create books, in --books-dir dirFlag when it
// is set, and how to go on with next; the books get the language next speaks,
// so a language other than the default Polish is passed on with --lang
func createBooksStep(dirFlag, next string, why ...string) books.Step {
	why = append(why, i18n.Sprintf("the form at %s asks about your business and builds your books init command, saying where to find each value", booksInitFormURLFor(i18n.Current())))
	start := books.NewMonth(booksToday().Time().Year(), 1)
	nip := i18n.T("<your NIP>")
	dirOpt, langOpt := "", ""
	if dirFlag != "" {
		dirOpt = " --books-dir " + dirFlag
	}
	if l := i18n.Current(); l != i18n.PL {
		langOpt = " --lang " + string(l)
	}
	return books.Step{
		Title: i18n.T("Create your books"),
		Why:   why,
		Commands: []string{
			fmt.Sprintf("aga books init%s --nip %s --start %s --zus-type preferential --preferential-since %s%s", dirOpt, nip, start, i18n.T("YYYY-MM"), langOpt),
			fmt.Sprintf("aga books init%s --nip %s --start %s --zus-type full --sickness%s", dirOpt, nip, start, langOpt),
			fmt.Sprintf("aga books init%s --nip %s --zus-type preferential --business-start %s%s   # %s", dirOpt, nip, i18n.T("YYYY-MM-DD"), langOpt, i18n.T("new business")),
			fmt.Sprintf("aga books init%s --nip %s --zus-type start-relief --business-start %s%s   # %s", dirOpt, nip, i18n.T("YYYY-MM-DD"), langOpt, i18n.T("new business, ulga na start")),
			fmt.Sprintf("aga books init%s --nip %s --start %s --register-last-lp 14 --ytd-revenue 126000 --pit-carry 0%s   # %s",
				dirOpt, nip, i18n.T("YYYY-07"), langOpt, i18n.T("mid-year start")),
			fmt.Sprintf("%s   # %s", next, i18n.T("then see what comes after")),
		},
	}
}

// writeBooksOverview prints the taxpayer, start, ZUS status and months
func writeBooksOverview(w io.Writer, p cli.Painter, st *booksState) {
	dot := " " + p.Dim("·") + " "
	l := st.ledger
	var parts []string
	if l.Settings != nil {
		parts = append(parts, i18n.Sprintf("taxpayer %s", l.Settings.TaxpayerNIP))
	}
	if st.inputs.Opening != nil {
		parts = append(parts, i18n.Sprintf("books start %s", st.inputs.Opening.Start))
	}
	if z, ok := l.ZUSStatusFor(booksToday().Month()); ok {
		parts = append(parts, i18n.Sprintf("%s from %s", books.ZUSTypeName(z.Type), z.From))
	}
	if len(parts) > 0 {
		fmt.Fprintln(w, strings.Join(parts, dot))
	}

	open := i18n.T("none")
	if n := len(l.Open); n == 1 {
		open = l.Open[0].String()
	} else if n > 1 {
		open = i18n.Sprintf("%s to %s", l.Open[0], l.Open[n-1])
	}
	closed := i18n.T("none")
	if n := len(l.Closed); n > 0 {
		closed = l.Closed[n-1].Month.String()
	}
	// the separators are inside the translated line, so they are painted
	// after translation
	line := i18n.Sprintf("Open months: %s · last closed: %s · invoices: %d\n", open, closed, len(l.Sales))
	fmt.Fprint(w, strings.ReplaceAll(p.Labeled(line), " · ", dot))
}

// writeSteps prints numbered steps with their reasons, example file and
// commands, then each of their ways under a letter
func writeSteps(w io.Writer, p cli.Painter, steps []books.Step) {
	// the heading is a translated line with its newlines, painted without them
	fmt.Fprintf(w, "\n%s\n", p.Title(strings.Trim(i18n.T("\nNext steps:\n"), "\n")))
	for i, st := range steps {
		fmt.Fprintf(w, "\n%s\n", p.Title(fmt.Sprintf("%d. %s", i+1, st.Title)))
		for _, why := range st.Why {
			fmt.Fprintf(w, "   %s\n", why)
		}
		writeCommands(w, p, st.File, st.Commands)
		for j, way := range st.Ways {
			fmt.Fprintf(w, "\n   %s\n", p.Title(fmt.Sprintf("%c) %s", 'a'+j, way.Title)))
			writeCommands(w, p, way.File, way.Commands)
		}
	}
}

// writeCommands prints an example file, the commands and what their
// arguments mean
func writeCommands(w io.Writer, p cli.Painter, f *books.ExampleFile, commands []string) {
	if f != nil {
		i18n.Fprintf(w, "   Write %s outside the books", p.Strong(f.Path))
		if f.Note != "" {
			fmt.Fprintf(w, " (%s)", f.Note)
		}
		fmt.Fprintln(w, ":")
		content := f.Content
		if strings.HasSuffix(strings.TrimSuffix(f.Path, ">"), ".json") {
			// painted whole, so the scanner sees the JSON; no colour runs
			// across a newline, so the lines split as before
			content = p.JSONExample(content)
		}
		for _, line := range strings.Split(content, "\n") {
			fmt.Fprintf(w, "     %s\n", line)
		}
	}
	for _, c := range commands {
		fmt.Fprintf(w, "   %s %s\n", p.Dim("$"), paintCommand(p, c))
	}
	if args, _ := explainArgs(commands); len(args) > 0 {
		width := 0
		for _, a := range args {
			width = max(width, utf8.RuneCountInString(a.Name))
		}
		// the label is painted without the indent and the newline of its
		// translated line
		heading := i18n.T("   Arguments:\n")
		label := strings.TrimLeft(heading, " ")
		fmt.Fprint(w, heading[:len(heading)-len(label)]+p.Label(strings.TrimSuffix(label, "\n"))+"\n")
		for _, a := range args {
			// padded outside the colour, so the codes do not count
			name := p.Flag(a.Name)
			if strings.HasPrefix(a.Name, "<") {
				name = p.Placeholder(a.Name)
			}
			pad := strings.Repeat(" ", width-utf8.RuneCountInString(a.Name))
			fmt.Fprintf(w, "     %s%s  %s\n", name, pad, a.Help)
		}
	}
}
