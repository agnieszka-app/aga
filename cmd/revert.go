package cmd

import (
	"context"
	"io"
	"strings"

	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/spf13/cobra"
)

// --- revert ---

// revertOptions holds the arguments and flags of aga revert
type revertOptions struct {
	change string
	yes    bool
	reason string
	force  bool
}

func newRevertCmd() *cobra.Command {
	o := &revertOptions{}
	cmd := &cobra.Command{
		Use:   "revert [<change>]",
		Short: "List aga's changes to the books that can be undone, and undo them",
		Long: `List the changes aga made to the books that can be undone, newest first, and
undo one with everything after it: aga revert <change> puts the books back as
they were before that change, in one new commit, after listing what it undoes
and asking. A revert can itself be undone the same way.

Invoices sent to KSeF stay as they are, and so do the books' KSeF credentials.
The list stops at a closed or amended month, a filed file and the books' start:
those were filed with the offices, so a change there is a korekta. A change
made outside aga (a hand commit, a merge) stops it too, unless --force.`,
		Example: `  aga revert
  aga revert 11fb324
  aga revert 11fb324 --yes --reason "booked the wrong payment"`,
		Args: cobra.MaximumNArgs(1),
	}
	cmd.RunE = func(c *cobra.Command, args []string) error {
		if len(args) == 1 {
			o.change = args[0]
		}
		return runOnBooks(o.run)(c, args)
	}
	o.bindFlags(cmd)
	return cmd
}

func (o *revertOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&o.yes, "yes", false, "Undo without asking; the changes are listed first")
	cmd.Flags().StringVar(&o.reason, "reason", "", "Why, in your words; it goes into the git log")
	cmd.Flags().BoolVar(&o.force, "force", false, "Go past changes made outside aga (a hand commit, a merge)")
}

func init() {
	rootCmd.AddCommand(newRevertCmd())
}

func (o *revertOptions) run(ctx context.Context, r *repo.Repo, s ioStreams) error {
	if o.change != "" {
		return o.undo(ctx, r, s)
	}
	w, err := walkRevert(ctx, r, o.force)
	if err != nil {
		return err
	}
	printRevertList(s.out, cli.PainterFor(s.out), w)
	return nil
}

// revertRow is one commit of the books' history as aga revert sees it
type revertRow struct {
	repo.Entry
	kind revertKind
	// prefix and word place the commit in revertWords
	prefix, word string
	// changes are what the commit changed against its first parent, read for
	// the rows above the stop
	changes []repo.Change
	// sends are the send records the commit added or changed
	sends []string
	// undoneBy is the short hash of a later revert that undid this change
	undoneBy string
	// forced is a change made outside aga that --force lets the list pass
	forced bool
}

// nameable reports whether aga revert <change> may start at this row
func (row revertRow) nameable() bool {
	return row.kind == kindUndoable && row.undoneBy == ""
}

// revertWalk is the books' history from HEAD down to what stops it
type revertWalk struct {
	// rows are newest first, above the stop
	rows []revertRow
	// stop ends the list; the books' first commit is always one
	stop *revertRow
	// below is the history under the stop, which no revert reaches
	below []repo.Entry
}

// walkRevert reads the first-parent history from HEAD and sorts each commit,
// down to the first one a revert cannot go past, in two git calls: the
// history, then the changes of the commits above the stop
func walkRevert(ctx context.Context, r *repo.Repo, force bool) (revertWalk, error) {
	history, err := r.History(ctx)
	if err != nil {
		return revertWalk{}, err
	}
	index := map[string]int{}
	for i, e := range history {
		index[e.Hash] = i
	}

	// the first pass sorts each commit by its subject, tags and --force and
	// finds the stop: a send only turns a change kept, which never stops
	var rows []revertRow
	stop := -1
	for i, e := range history {
		row := revertRow{Entry: e}
		row.kind, row.prefix, row.word = subjectKind(e.Subject)
		if hasPeriodTag(e.Tags) {
			row.kind = kindStop
		}
		if row.kind == kindOutside && force {
			row.kind, row.forced = kindUndoable, true
		}
		rows = append(rows, row)
		if row.kind == kindStop || row.kind == kindOutside {
			stop = i
			break
		}
	}
	above := len(rows)
	if stop >= 0 {
		above = stop
	}
	changes, err := r.HistoryChanges(ctx, history[:above])
	if err != nil {
		return revertWalk{}, err
	}

	var w revertWalk
	undoneBy := map[int]string{}
	for i, row := range rows[:above] {
		row.changes = changes[i]
		if row.kind == kindUndoable || (row.kind == kindKept && row.prefix != configPrefix) {
			if row.sends = sendRecords(row.changes); len(row.sends) > 0 {
				row.kind = kindKept
			}
		}
		if row.kind == kindUndoable {
			row.undoneBy = undoneBy[i]
		}
		// a revert that is not itself undone marks the changes it undid
		if row.word == "revert" && row.prefix == booksPrefix && row.undoneBy == "" {
			if from, to, ok := revertRange(row.Body); ok {
				first, okFirst := index[from]
				last, okLast := index[to]
				if okFirst && okLast {
					for j := last; j <= first; j++ {
						if _, marked := undoneBy[j]; !marked {
							undoneBy[j] = row.Short
						}
					}
				}
			}
		}
		w.rows = append(w.rows, row)
	}
	if stop >= 0 {
		w.stop = &rows[stop]
		w.below = history[stop+1:]
	}
	return w, nil
}

// hasPeriodTag reports a close or amend tag on a commit
func hasPeriodTag(tags []string) bool {
	for _, t := range tags {
		if strings.HasPrefix(t, "period/") {
			return true
		}
	}
	return false
}

// sendRecords returns the send records (documents/sales/**/*.ksef.json)
// among a commit's changes that it added or changed: such a commit recorded
// a send to KSeF
func sendRecords(changes []repo.Change) []string {
	var sends []string
	for _, c := range changes {
		if c.Status != 'D' && strings.HasPrefix(c.Path, "documents/sales/") && strings.HasSuffix(c.Path, ".ksef.json") {
			sends = append(sends, c.Path)
		}
	}
	return sends
}

// revertRange reads the range a revert commit undid from its body: the line
// "range: <first undone>..<HEAD before the revert>", full hashes
func revertRange(body string) (from, to string, ok bool) {
	for _, line := range strings.Split(body, "\n") {
		if rest, found := strings.CutPrefix(line, "range: "); found {
			from, to, ok = strings.Cut(strings.TrimSpace(rest), "..")
			return from, to, ok && from != "" && to != ""
		}
	}
	return "", "", false
}

// printRevertList prints what can be undone, newest first, and what stops
// the list
func printRevertList(out io.Writer, p cli.Painter, w revertWalk) {
	nameable := false
	for _, row := range w.rows {
		if row.nameable() {
			nameable = true
		}
	}
	if !nameable {
		if w.stop != nil {
			i18n.Fprintf(out, "Nothing to undo since %s (%s): %s\n", w.stop.Short, revertDate(w.stop.Entry), w.stop.Subject)
		} else {
			i18n.Fprintf(out, "Nothing to undo.\n")
		}
		return
	}

	io.WriteString(out, p.Title(i18n.Sprintf("Changes you can undo, newest first (aga revert <change> undoes it and everything above it):"))+"\n")
	for _, row := range w.rows {
		line := "  " + row.Short + "  " + p.Dim(revertDate(row.Entry)) + "  " + row.Subject
		if note := revertNote(row); note != "" {
			line += "   " + p.Dim(note)
		}
		io.WriteString(out, line+"\n")
	}
	if w.stop != nil {
		i18n.Fprintf(out, "Stops at %s (%s): %s\n", w.stop.Short, revertDate(w.stop.Entry), w.stop.Subject)
		io.WriteString(out, "  "+p.Dim(stopReason(*w.stop))+"\n")
	}
}

// revertDate is when a change was made, in local time
func revertDate(e repo.Entry) string {
	return e.Time.Local().Format("2006-01-02 15:04")
}

// revertNote tells why a listed row is not undone, or that it came from
// outside aga
func revertNote(row revertRow) string {
	switch {
	case row.kind == kindKept && row.prefix == configPrefix:
		return i18n.Sprintf("stays: the books' KSeF credentials")
	case row.kind == kindKept:
		return i18n.Sprintf("stays: sent to KSeF")
	case row.undoneBy != "":
		return i18n.Sprintf("undone by %s", row.undoneBy)
	case row.forced:
		return i18n.Sprintf("made outside aga")
	}
	return ""
}

// stopReason tells why a revert cannot go past a commit
func stopReason(row revertRow) string {
	switch {
	case row.kind == kindOutside:
		return i18n.Sprintf("made outside aga: add --force to undo past it")
	case row.word == "close" || row.word == "amend" || hasPeriodTag(row.Tags):
		return i18n.Sprintf("a closed month is corrected with a korekta (aga books correct)")
	case row.word == "init":
		return i18n.Sprintf("the books' start")
	case row.word == "jpk-ewp" || strings.HasSuffix(row.Subject, " filed"):
		return i18n.Sprintf("it was filed with the offices")
	}
	return i18n.Sprintf("aga does not know this change, so it cannot undo past it")
}
