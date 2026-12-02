package cmd

import (
	"context"
	"encoding/json"
	"io"
	"path"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/invoices"
)

// hexChange is how a change is named: 4 to 40 characters of its hash
var hexChange = regexp.MustCompile(`^[0-9a-fA-F]{4,40}$`)

// undo takes back o.change and every change after it in one commit, keeping
// the sends to KSeF and the books' KSeF credentials
func (o *revertOptions) undo(ctx context.Context, r *repo.Repo, s ioStreams) error {
	if err := r.RequireClean(ctx); err != nil {
		return err
	}
	if op, ok := r.OperationInProgress(ctx); ok {
		return i18n.Errorf("a git %s is in progress in the books: finish it, or run git %s --abort", op, op)
	}
	if !hexChange.MatchString(o.change) {
		return i18n.Errorf("%s is not a change: name one by the hash aga revert lists", o.change)
	}
	w, err := walkRevert(ctx, r, o.force)
	if err != nil {
		return err
	}
	at, err := w.find(o.change)
	if err != nil {
		return err
	}
	target := w.rows[at]
	switch {
	case target.kind == kindKept && target.prefix == configPrefix:
		return i18n.Errorf("%s stays: it is the books' KSeF credentials; name a change above it in the list", target.Short)
	case target.kind == kindKept:
		return i18n.Errorf("%s stays: it was sent to KSeF; name a change above it in the list", target.Short)
	case target.undoneBy != "":
		return i18n.Errorf("%s was undone already by %s: undo %s to bring it back", target.Short, target.undoneBy, target.undoneBy)
	}

	span := w.rows[:at+1]
	var undone, kept []revertRow
	for _, row := range span {
		switch {
		case row.kind == kindKept:
			kept = append(kept, row)
		case row.undoneBy == "":
			undone = append(undone, row)
		}
	}
	if err := checkKeptDrafts(span); err != nil {
		return err
	}

	printUndo(s.out, cli.PainterFor(s.out), undone, kept)
	if !o.yes && !confirm(s, i18n.T("Undo them? [y/N] ")) {
		return i18n.Errorf("revert cancelled; the books are unchanged")
	}

	committed, err := o.restoreAndCommit(ctx, r, s, target, w.rows[0].Hash, undone, kept)
	if err != nil {
		if rollbackErr := r.Rollback(ctx); rollbackErr != nil {
			return i18n.Errorf("%v; putting the books back failed too: %w", err, rollbackErr)
		}
		return err
	}
	if !committed {
		i18n.Fprintf(s.out, "Nothing changes: the books are as they were before %s.\n", target.Short)
	}
	return nil
}

// find returns the row of the list that change names, or why it cannot be
// named
func (w revertWalk) find(change string) (int, error) {
	change = strings.ToLower(change)
	var rows []int
	var all []string
	for i, row := range w.rows {
		if strings.HasPrefix(row.Hash, change) {
			rows = append(rows, i)
			all = append(all, row.Short)
		}
	}
	past := 0
	if w.stop != nil && strings.HasPrefix(w.stop.Hash, change) {
		past++
		all = append(all, w.stop.Short)
	}
	for _, e := range w.below {
		if strings.HasPrefix(e.Hash, change) {
			past++
			all = append(all, e.Short)
		}
	}
	switch {
	case len(all) == 0:
		return 0, i18n.Errorf("%s is not among the books' changes; aga revert lists those it can undo", change)
	case len(all) > 1:
		return 0, i18n.Errorf("%s names several changes (%s): give more of its hash", change, strings.Join(all, ", "))
	case past == 1:
		return 0, i18n.Errorf("%s cannot be undone: the list stops at %s (%s): %s", change, w.stop.Short, w.stop.Subject, stopReason(*w.stop))
	}
	return rows[0], nil
}

// checkKeptDrafts refuses a span where an invoice: replace or delete comes
// before a kept send: the draft that send relies on may not be the one the
// revert would bring back
func checkKeptDrafts(span []revertRow) error {
	for i, row := range span {
		if row.kind != kindKept || row.prefix == configPrefix {
			continue
		}
		for _, older := range span[i+1:] {
			if older.prefix == invoicePrefix && (older.word == "replace" || older.word == "delete") && older.undoneBy == "" {
				return i18n.Errorf("%s (%s) changed a draft before %s sent its invoice to KSeF: undo from a change after %s",
					older.Short, older.Subject, row.Short, older.Short)
			}
		}
	}
	return nil
}

// printUndo lists what the revert undoes and what it keeps
func printUndo(out io.Writer, p cli.Painter, undone, kept []revertRow) {
	io.WriteString(out, p.Title(i18n.Sprintf("Undo these changes:"))+"\n")
	for _, row := range undone {
		io.WriteString(out, "  "+row.Short+"  "+row.Subject+"\n")
	}
	if len(kept) > 0 {
		io.WriteString(out, p.Title(i18n.Sprintf("Keep, as they are:"))+"\n")
		for _, row := range kept {
			io.WriteString(out, "  "+row.Short+"  "+row.Subject+"   "+p.Dim(revertNote(row))+"\n")
		}
	}
	for _, row := range undone {
		if unfiledFile(row) {
			io.WriteString(out, p.Warning(i18n.Sprintf("If you filed what %s wrote already, record it as filed (--filed) instead of undoing it.", row.Short))+"\n")
		}
	}
}

// unfiledFile reports a JPK_V7M, VAT-UE or ZUS DRA that a change wrote and
// nothing recorded as filed
func unfiledFile(row revertRow) bool {
	switch row.word {
	case "jpk-v7m", "vat-ue", "zus-dra":
		return row.prefix == booksPrefix && !strings.HasSuffix(row.Subject, " removed")
	}
	return false
}

// restoreAndCommit puts the books back as they were before target, keeps
// the sends and the credentials, checks the result and commits it; it
// returns false when nothing changed
func (o *revertOptions) restoreAndCommit(ctx context.Context, r *repo.Repo, s ioStreams, target revertRow, head string,
	undone, kept []revertRow) (bool, error) {
	if err := r.Restore(ctx, target.Hash+"^1", ".", ":(exclude)derived", ":(exclude).gitattributes", ":(exclude).gitignore"); err != nil {
		return false, err
	}
	for i := len(kept) - 1; i >= 0; i-- {
		if err := keepSend(ctx, r, kept[i]); err != nil {
			return false, err
		}
	}
	if err := keepCredentials(ctx, r, head); err != nil {
		return false, err
	}
	if err := checkSaleNumbers(r); err != nil {
		return false, err
	}

	subject := "revert " + target.Short
	switch later := len(undone) - 1; {
	case later == 1:
		subject += " and 1 later change"
	case later > 1:
		subject = commitf("revert %s and %d later changes", target.Short, later)
	}
	return commitWithBody(ctx, r, s, booksPrefix, subject, revertBody(target.Hash, head, undone, kept), o.reason, true)
}

// revertBody records what a revert took back: its range, which a later aga
// revert reads, and the subjects undone and kept
func revertBody(from, to string, undone, kept []revertRow) string {
	lines := []string{"range: " + from + ".." + to}
	for _, row := range undone {
		lines = append(lines, "undone: "+row.Short+" "+row.Subject)
	}
	for _, row := range kept {
		lines = append(lines, "kept: "+row.Short+" "+row.Subject)
	}
	return strings.Join(lines, "\n")
}

// keepSend puts back what a kept send wrote, as it was right after the send,
// with what the sent invoice relies on: its draft record, a correction's
// following draft, its client and the seller's profile
func keepSend(ctx context.Context, r *repo.Repo, k revertRow) error {
	if k.prefix == configPrefix {
		return nil
	}
	paths := map[string]bool{}
	var removed []string
	for _, c := range k.changes {
		switch {
		case c.Status == 'D':
			removed = append(removed, c.Path)
		case !strings.HasPrefix(c.Path, "derived/") && c.Path != ".gitattributes":
			paths[c.Path] = true
		}
	}
	for _, send := range k.sends {
		dir, file := path.Split(send)
		stem := strings.TrimSuffix(file, ".ksef.json")
		// the XML and UPO beside the record, which an earlier commit may have
		// written, as a fetch writes the XML of an invoice book takes over
		for _, doc := range []string{dir + stem + ".xml", dir + stem + ".upo.xml"} {
			if r.ExistsAt(ctx, k.Hash, doc) {
				paths[doc] = true
			}
		}
		// the ksef-sale record that held the invoice until the send took it
		// over: gone right after the send, so gone again
		for _, p := range removed {
			if strings.HasPrefix(p, "invoices/ksef-sales/") && path.Base(p) == stem+".json" && r.Exists(p) {
				paths[p] = true
			}
		}
		record := "invoices/sales/" + path.Base(dir) + "/" + stem + ".json"
		if !r.ExistsAt(ctx, k.Hash, record) {
			continue // sent with ksef send: there is no draft
		}
		paths[record] = true
		data, err := r.ReadAt(ctx, k.Hash, record)
		if err != nil {
			return err
		}
		var rec invoices.SaleRecord
		if err := json.Unmarshal(data, &rec); err != nil {
			return i18n.Errorf("read %s as %s had it: %w", record, k.Short, err)
		}
		if rec.FollowedBy != "" {
			files, err := r.FilesAt(ctx, k.Hash, "invoices/sales")
			if err != nil {
				return err
			}
			for _, f := range files {
				if strings.HasSuffix(f, "/"+books.FileStem(rec.FollowedBy)+".json") {
					paths[f] = true
				}
			}
		}
		if client := invoices.ClientPath(rec.Client); rec.Client != "" && !r.Exists(client) && r.ExistsAt(ctx, k.Hash, client) {
			paths[client] = true
		}
		if !r.Exists(invoices.ProfilePath) && r.ExistsAt(ctx, k.Hash, invoices.ProfilePath) {
			paths[invoices.ProfilePath] = true
		}
	}
	if len(paths) == 0 {
		return nil
	}
	list := make([]string, 0, len(paths))
	for p := range paths {
		list = append(list, p)
	}
	sort.Strings(list)
	return r.Restore(ctx, k.Hash, list...)
}

// keepCredentials leaves the ksef block of config.json as it is at head: a
// revert never changes which KSeF credentials the books use
func keepCredentials(ctx context.Context, r *repo.Repo, head string) error {
	if !r.ExistsAt(ctx, head, books.ConfigFile) {
		return nil
	}
	if !r.Exists(books.ConfigFile) {
		return r.Restore(ctx, head, books.ConfigFile)
	}
	data, err := r.ReadAt(ctx, head, books.ConfigFile)
	if err != nil {
		return err
	}
	var atHead books.Config
	if err := json.Unmarshal(data, &atHead); err != nil {
		return err
	}
	now, err := books.LoadConfig(r.FS())
	if err != nil {
		return err
	}
	if reflect.DeepEqual(now.KSeF, atHead.KSeF) {
		return nil
	}
	now.KSeF = atHead.KSeF
	out, err := books.MarshalDocument(now)
	if err != nil {
		return err
	}
	return r.WriteFile(books.ConfigFile, out)
}

// checkSaleNumbers refuses books in which two sale records share a number,
// or a sale record and the ksef-sale record that held its invoice
func checkSaleNumbers(r *repo.Repo) error {
	recs, err := invoices.LoadRecords(r.FS())
	if err != nil {
		return err
	}
	seen := map[string]string{}
	for _, rec := range recs.Sales {
		if other, dup := seen[rec.Number()]; dup {
			return i18n.Errorf("the revert would leave two records of invoice %s (%s and %s); nothing was changed", rec.Number(), other, rec.Path())
		}
		seen[rec.Number()] = rec.Path()
	}
	for _, k := range recs.KSeFSales {
		if other, dup := seen[k.Number]; dup {
			return i18n.Errorf("the revert would leave two records of invoice %s (%s and %s); nothing was changed", k.Number, other, k.Path())
		}
	}
	return nil
}
