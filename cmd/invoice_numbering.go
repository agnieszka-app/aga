package cmd

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/invoices"

	"github.com/spf13/cobra"
)

// invoiceNumberingOptions holds the flags of invoice numbering
type invoiceNumberingOptions struct {
	issueDate, period string

	issue books.Date
	month *books.Month
}

func newInvoiceNumberingCmd() *cobra.Command {
	o := &invoiceNumberingOptions{}
	cmd := &cobra.Command{
		Use:   "numbering",
		Short: "Show the next invoice numbers and the placeholders of a numbering",
		Long: `Show the number your next invoice gets in each numbering you use, with the
number it counts on from and the clients it is for, as invoice new would give
it, and list the placeholders a numbering pattern takes, with examples and the
commands that set one. It changes nothing, and works with a read-only KSeF
access too, before you issue invoices from aga.

--issue-date shows the numbers of another day, such as the first one of a new
month or year. Without books only the placeholders are listed.`,
		Example: `  aga invoice numbering
  aga invoice numbering --issue-date 2027-01-02
  aga invoice numbering --issue-date 2027-01-02 --period 2026-12`,
		Args: cobra.NoArgs,
	}
	o.bindFlags(cmd)
	cmd.RunE = func(c *cobra.Command, args []string) error {
		if err := o.parse(); err != nil {
			return err
		}
		r, err := openBooks()
		if errors.Is(err, repo.ErrNotBooks) && !o.needsBooks() {
			r, err = nil, nil
		}
		if err != nil {
			return err
		}
		return o.run(r, stdStreams())
	}
	return cmd
}

func init() {
	invoiceCmd.AddCommand(newInvoiceNumberingCmd())
}

func (o *invoiceNumberingOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.issueDate, "issue-date", "", "Show the numbers of invoices issued on this date, YYYY-MM-DD (default: today)")
	cmd.Flags().StringVar(&o.period, "period", "", "Month of the services, YYYY-MM (default: the month after the client's latest invoice)")
}

func (o *invoiceNumberingOptions) parse() error {
	if o.issueDate != "" {
		d, err := books.ParseDate(o.issueDate)
		if err != nil {
			return i18n.Wrap(err, "%s: %v", "--issue-date", err)
		}
		o.issue = d
	}
	if o.period != "" {
		m, err := books.ParseMonth(o.period)
		if err != nil {
			return i18n.Wrap(err, "--period: %v", err)
		}
		o.month = &m
	}
	return nil
}

// needsBooks reports whether the user means some books: a date to number for,
// or a directory given
func (o *invoiceNumberingOptions) needsBooks() bool {
	return o.issueDate != "" || o.period != "" || booksDirFlag != "" || os.Getenv(booksDirEnv) != ""
}

// run shows the next numbers of the books r, nil without books, and the
// placeholders
func (o *invoiceNumberingOptions) run(r *repo.Repo, s ioStreams) error {
	switch {
	case r == nil:
		fprintProse(s.out, i18n.T("Your next numbers are shown in your books: cd into them, or use --books-dir or AGA_BOOKS_DIR.")+"\n")
	default:
		list, err := nextNumbers(r, o.issue, o.month)
		switch {
		case errors.Is(err, fs.ErrNotExist) && !o.needsProfile():
			fprintProse(s.out, i18n.T("No next number yet: the books have no invoice profile. Create it from an earlier invoice:")+"\n  aga invoice setup --from "+i18n.T("<invoice>")+"\n")
		case err != nil:
			return err
		default:
			printNextNumbers(s.out, list, o.issue)
		}
	}
	fmt.Fprintln(s.out)
	return printPlaceholders(s.out)
}

// needsProfile reports whether the user asked for a number of some date
func (o *invoiceNumberingOptions) needsProfile() bool { return o.issueDate != "" || o.period != "" }

// nextNumbers are the next numbers of every numbering of the books, for an
// invoice issued on issue, today when it is zero
func nextNumbers(r *repo.Repo, issue books.Date, period *books.Month) ([]invoices.NextNumber, error) {
	p, err := invoices.LoadProfile(r.FS())
	if err != nil {
		return nil, err
	}
	clients, err := invoices.LoadClients(r.FS())
	if err != nil {
		return nil, err
	}
	recs, err := invoices.LoadRecords(r.FS())
	if err != nil {
		return nil, err
	}
	state, err := loadBooks(r)
	if err != nil {
		return nil, err
	}
	if issue.IsZero() {
		issue = booksToday()
	}
	return invoices.NextNumbers(p, clients, existingSales(recs, state.ledger), issue, period)
}

// showNextNumbers shows the next numbers a change of a numbering leads to,
// those keep keeps. The change is recorded by then, so books it cannot read
// get none: recording it has said what is wrong with them
func showNextNumbers(r *repo.Repo, s ioStreams, keep func(invoices.NextNumber) bool) {
	list, err := nextNumbers(r, books.Date{}, nil)
	if err != nil {
		return
	}
	list = slices.DeleteFunc(list, func(n invoices.NextNumber) bool { return !keep(n) })
	if len(list) > 0 {
		fmt.Fprintln(s.out)
		printNextNumbers(s.out, list, books.Date{})
	}
}

// printNextNumbers shows each number with its numbering and clients, and on
// the line below what it counts on from; issue is zero for today
func printNextNumbers(w io.Writer, list []invoices.NextNumber, issue books.Date) {
	var b strings.Builder
	if issue.IsZero() || issue == booksToday() {
		b.WriteString(i18n.Sprintf("Next number of an invoice issued today (%s):", booksToday()) + "\n")
	} else {
		b.WriteString(i18n.Sprintf("Next number of an invoice issued on %s:", issue) + "\n")
	}
	width := 0
	for _, n := range list {
		width = max(width, utf8.RuneCountInString(n.Number))
	}
	for _, n := range list {
		who := i18n.T("new clients")
		switch {
		case n.Correction && n.ForAll:
			who = i18n.T("corrections, for every client")
		case n.Correction && n.Profile:
			who = i18n.T("corrections, for every client without a correction numbering of its own")
		case n.Correction:
			who = i18n.Sprintf("corrections, for %s", strings.Join(n.Clients, ", "))
		case len(n.Clients) > 0:
			who = strings.Join(n.Clients, ", ")
		}
		if !n.Month.IsZero() {
			who = i18n.Sprintf("%s, for %s", who, n.Month)
		}
		pad := strings.Repeat(" ", width-utf8.RuneCountInString(n.Number))
		b.WriteString("  " + n.Number + pad + "   " + n.Pattern.String() + ": " + who + "\n")
		b.WriteString("  " + strings.Repeat(" ", width) + "   " + countsOnFrom(n) + "\n")
	}
	fprintProse(w, b.String())
}

// countsOnFrom says where a next number comes from
func countsOnFrom(n invoices.NextNumber) string {
	switch {
	case n.Taken:
		return i18n.T("made from the dates alone, and in these books already: give another with --number")
	case !n.Counted:
		return i18n.T("made from the dates alone, without a count")
	}
	text := i18n.Sprintf("after %s", n.After)
	if n.After == "" {
		scope := strconv.Itoa(n.Year)
		if n.InMonth > 0 {
			scope = fmt.Sprintf("%d-%02d", n.Year, n.InMonth)
		}
		text = i18n.Sprintf("no %s number like this in these books yet", scope)
	}
	switch {
	case len(n.SharedWith) > 0:
		text += "; " + i18n.Sprintf("one count with %s: whichever you draft first takes it", strings.Join(n.SharedWith, ", "))
	case len(n.Clients) > 1 && !n.Correction:
		text += "; " + i18n.T("one count, so whichever you draft first takes it")
	}
	return text
}

// numberingExamples are patterns the list of placeholders shows at work:
// aga's default and inFakt's formats
var numberingExamples = []string{invoices.DefaultNumbering, "{n}/{mm}/{yyyy}", "{n:year}/{mm}/{yyyy}", "{n}/{yyyy}", "{yyyy}/{n}", "123/{mm:service}{yyyy:service}/{d}"}

// printPlaceholders lists the placeholders, the choice between the month of
// issue and the month of the work, and the examples, as invoice 7 has them
func printPlaceholders(w io.Writer) error {
	issue, month := invoices.PlaceholderIssue, invoices.PlaceholderMonth
	examples := func(patterns []string, notes ...string) ([]invoices.TokenNote, error) {
		var list []invoices.TokenNote
		for i, s := range patterns {
			p, err := invoices.ParsePattern(s)
			if err != nil {
				return nil, err
			}
			n := invoices.TokenNote{Token: s, Value: p.Format(issue, month, 7)}
			if i < len(notes) {
				n.Text = notes[i]
			}
			list = append(list, n)
		}
		return list, nil
	}
	months, err := examples([]string{"{n}/{mm}/{yyyy}", "{n}/{mm:service}/{yyyy:service}"}, i18n.T("when it was issued"), i18n.T("when the work was done"))
	if err != nil {
		return err
	}
	formats, err := examples(numberingExamples)
	if err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString(i18n.Sprintf("Placeholders, as invoice 7 has them when it is issued on %s for the work of %s:", issue, month) + "\n")
	b.WriteString(invoices.TokenTable(invoices.Placeholders(), "  "))
	b.WriteString("\n" + i18n.T("The month of issue or of the work: they differ when you invoice after the month ends, as here:") + "\n")
	b.WriteString(invoices.TokenTable(months, "  "))
	b.WriteString("\n" + i18n.T("Examples:") + "\n")
	b.WriteString(invoices.TokenTable(formats, "  "))
	b.WriteString("\n" + i18n.T("To set one:") + "\n")
	b.WriteString("  aga invoice profile set --numbering \"…\"              # " + i18n.T("your invoices") + "\n")
	b.WriteString("  aga invoice client set " + i18n.T("<client>") + " --numbering \"…\"      # " + i18n.T("one client's invoices") + "\n")
	b.WriteString("  aga invoice profile set --correction-numbering \"…\"   # " + i18n.T("your corrections; for one client's, the same flag of client set") + "\n")
	fprintProse(w, b.String())
	return nil
}

// numberedSource is the earlier invoice of --from as its number is read. The
// service month of an XML comes from everything that can hold it, as compare
// takes it: a draft reads OkresFa only
func numberedSource(data []byte, src fa3.Draft) invoices.Numbered {
	inv := invoices.Numbered{Number: src.Number, Issue: src.IssueDate}
	end := src.ServicePeriod.To
	if peek, err := fa3.PeekSale(data); err == nil && !peek.ServiceEnd.IsZero() {
		end = peek.ServiceEnd
	}
	if !end.IsZero() {
		inv.Service = end.Month()
	}
	return inv
}

// heldNumbers are the numbers the books hold, as the next invoice is counted
// from them, and the invoices among them that another program issued, with
// what is known of their dates
type heldNumbers struct {
	all       []string
	elsewhere []invoices.Numbered
	// corrections are the correction invoices among them, which are numbered
	// in a series of their own
	corrections []invoices.Numbered
	// buyers are the corrections' buyers, by number
	buyers map[string]books.BuyerRef
	// byAga says aga has drafted or issued invoices in these books
	byAga bool
}

func readHeldNumbers(r *repo.Repo) (heldNumbers, error) {
	h := heldNumbers{buyers: map[string]books.BuyerRef{}}
	recs, err := invoices.LoadRecords(r.FS())
	if err != nil {
		return h, err
	}
	state, err := loadBooks(r)
	if err != nil {
		return h, err
	}
	seen := map[string]bool{}
	for _, e := range existingSales(recs, state.ledger) {
		h.all = append(h.all, e.Number)
	}
	for _, rec := range recs.Sales {
		seen[rec.Number()], h.byAga = true, true
	}
	for _, k := range recs.KSeFSales {
		if seen[k.Number] {
			continue
		}
		seen[k.Number] = true
		inv := invoices.Numbered{Number: k.Number, Issue: k.IssueDate}
		if k.ServiceEnd != nil {
			inv.Service = k.ServiceEnd.Month()
		}
		switch f, err := readFetchedSale(r, k); {
		case err == nil && f.peek.ByAga:
		case err == nil && fa3.IsCorrectionXML(f.xml):
			h.corrections = append(h.corrections, inv)
			h.buyers[inv.Number] = books.BuyerRef{Country: f.peek.BuyerCountry, Number: f.peek.BuyerNumber}
		default:
			h.elsewhere = append(h.elsewhere, inv)
		}
	}
	for _, s := range state.ledger.Sales {
		if inv := s.Invoice; !seen[inv.Number] {
			seen[inv.Number] = true
			h.elsewhere = append(h.elsewhere, invoices.Numbered{Number: inv.Number, Issue: inv.IssueDate, Service: inv.ServicePeriod.To.Month()})
		}
	}
	return h, nil
}

// lastCorrection is the latest correction of the other program, client c's
// only unless c is nil
func (h heldNumbers) lastCorrection(c *invoices.Client) (invoices.Numbered, bool) {
	var last invoices.Numbered
	for _, o := range h.corrections {
		// another client's corrections say nothing of this one's
		if c != nil && !books.SameBuyer(c.Ref(), h.buyers[o.Number]) {
			continue
		}
		if last.Number == "" || o.Issue.Time().After(last.Issue.Time()) {
			last = o
		}
	}
	return last, last.Number != ""
}

// correctionsAfter is invoices.CorrectionsAfter, but keeps corrections when
// the other program's in the books, client c's unless c is nil, are numbered
// another way: correctionHint shows how to go on with theirs
func correctionsAfter(r *repo.Repo, c *invoices.Client, corrections, was, now string) string {
	next := invoices.CorrectionsAfter(corrections, was, now)
	if next == corrections || next == "" {
		return next
	}
	pattern, err := invoices.ParsePattern(next)
	if err != nil {
		return corrections
	}
	held, err := readHeldNumbers(r)
	if err != nil {
		return next // recording the change says what is wrong with the books
	}
	if last, ok := held.lastCorrection(c); ok && !pattern.Wrote(last) {
		return corrections
	}
	return next
}

// profileCorrectionsAfter is correctionsAfter for the profile, which has
// aga's own numbering of corrections as none
func profileCorrectionsAfter(r *repo.Repo, corrections, was, now string) string {
	next := correctionsAfter(r, nil, corrections, was, now)
	if next == invoices.DefaultCorrectionNumbering {
		return ""
	}
	return next
}

// clientCorrectionsAfter is correctionsAfter for client c, whose numbering
// was was: with none of its own, it follows the profile's when that was
// chosen apart from the invoices'
func clientCorrectionsAfter(r *repo.Repo, c invoices.Client, was string) string {
	p, err := invoices.LoadProfile(r.FS())
	if err != nil {
		p = invoices.Profile{} // no profile yet
	}
	if c.CorrectionNumbering == "" && !p.CorrectionsFollow() {
		return ""
	}
	if was == "" {
		was = p.Numbering
	}
	return correctionsAfter(r, &c, c.CorrectionNumbering, was, c.Numbering)
}

// numberingCommand is a command up to the pattern it takes, and whose
// invoices it numbers, in words
type numberingCommand struct {
	command, reach string
}

// profileNumbering sets the numbering of the profile, clientNumbering that of
// one client
func profileNumbering() numberingCommand {
	return numberingCommand{"aga invoice profile set --numbering", i18n.T("for every client without a numbering of its own")}
}

func clientNumbering(id string) numberingCommand {
	return numberingCommand{"aga invoice client set " + id + " --numbering", i18n.T("for this client only")}
}

// profileCorrections and clientCorrections are the same for the numbering of
// correction invoices
func profileCorrections() numberingCommand {
	return numberingCommand{"aga invoice profile set --correction-numbering", i18n.T("for every client without a correction numbering of its own")}
}

func clientCorrections(id string) numberingCommand {
	return numberingCommand{"aga invoice client set " + id + " --correction-numbering", i18n.T("for this client only")}
}

// writeNumberingCommands writes each command with the pattern, one to a line
func writeNumberingCommands(b *strings.Builder, commands []numberingCommand, pattern string) {
	width := 0
	for _, c := range commands {
		width = max(width, len(c.command))
	}
	for _, c := range commands {
		pad := strings.Repeat(" ", width-len(c.command))
		b.WriteString("  " + c.command + ` "` + pattern + `"` + pad + "   # " + c.reach + "\n")
	}
}

// numberingHint tells how the invoice of --from is numbered when the pattern
// in force would number it another way, with the commands that go on with its
// numbering, and warns when aga may give a number used before. commands change
// the pattern: one, or several to choose from; held is what the books hold.
// It returns the patterns that go on with the invoice's numbering, the
// likeliest first, none when aga cannot tell, and whether it named a command
// that changes the numbering
func numberingHint(s ioStreams, held heldNumbers, inv invoices.Numbered, current string, commands ...numberingCommand) (next []invoices.Pattern, differs bool) {
	pattern, err := invoices.ParsePattern(current)
	if err != nil || inv.Number == "" || inv.Issue.IsZero() {
		return nil, false
	}
	next, differs = []invoices.Pattern{pattern}, !pattern.Wrote(inv)
	if differs {
		var b strings.Builder
		month := inv.Service
		if month.IsZero() {
			month = inv.Issue.Month()
		}
		b.WriteString("\n" + i18n.Sprintf("Invoice %s is numbered another way: aga would number it %s.", shownNumber(inv.Number), pattern.Next(inv.Issue, month, held.all)) + "\n")
		if reading, ok := invoices.ReadPattern(inv, held.elsewhere); ok {
			next = writeReading(&b, reading, inv, commands)
		} else {
			next = nil
			b.WriteString(i18n.T("To go on with its numbering, write it with placeholders, a year among them:") + "\n")
			writeNumberingCommands(&b, commands, "…")
		}
		b.WriteString(i18n.T("Every placeholder, with examples:") + "\n  aga invoice numbering\n")
		fprintProse(s.out, b.String())
	}
	if !slices.Contains(held.all, inv.Number) && mayRepeat(next, inv.Number, held.all) {
		fprintProse(s.out, "\n"+i18n.Sprintf("Invoice %s is not in these books, so aga does not count on from it. Before your first draft run aga invoice fetch, or give that draft its number with --number.", shownNumber(inv.Number))+"\n")
	}
	return next, differs
}

// correctionHint tells how to number corrections as the other program's in
// the books are, or, when they hold none, as the invoices numbered by like;
// nothing when current, the pattern in force, does already, or when aga
// cannot tell. c is the client it is for, nil for all; commands change that
// pattern
func correctionHint(s ioStreams, held heldNumbers, c *invoices.Client, numbering, like string, commands ...numberingCommand) {
	current, err := invoices.ParsePattern(numbering)
	if err != nil {
		return
	}
	var b strings.Builder
	if last, ok := held.lastCorrection(c); ok {
		if current.Wrote(last) {
			return
		}
		month := last.Service
		if month.IsZero() {
			month = last.Issue.Month()
		}
		b.WriteString("\n" + i18n.Sprintf("Correction %s is numbered another way: aga would number it %s.", shownNumber(last.Number), current.Next(last.Issue, month, held.all)) + "\n")
		if reading, ok := invoices.ReadPattern(last, held.corrections); ok {
			b.WriteString(i18n.T("To go on with its numbering:") + "\n")
			writeNumberingCommands(&b, commands, reading.Pattern.String())
			b.WriteString(invoices.TokenTable(reading.Pattern.Describe(last.Number), "    "))
		} else {
			b.WriteString(i18n.T("To go on with its numbering, write it with placeholders, a year among them:") + "\n")
			writeNumberingCommands(&b, commands, "…")
		}
		fprintProse(s.out, b.String())
		return
	}
	invoicePattern, err := invoices.ParsePattern(like)
	if err != nil {
		return
	}
	pattern, err := invoices.ParsePattern(invoicePattern.ForCorrections())
	if err != nil || pattern.String() == current.String() {
		return
	}
	today := booksToday()
	b.WriteString("\n" + i18n.Sprintf("The next correction would be %s. To number corrections like these invoices (%s):",
		current.Next(today, today.Month(), held.all), pattern.Next(today, today.Month(), held.all)) + "\n")
	writeNumberingCommands(&b, commands, pattern.String())
	fprintProse(s.out, b.String())
}

// changedNumberingHint is correctionHint after the numbering of invoices
// changed, the profile's or client c's, and the corrections kept their own
func changedNumberingHint(r *repo.Repo, s ioStreams, c *invoices.Client) {
	p, err := invoices.LoadProfile(r.FS())
	if err != nil {
		return
	}
	numbering, command := p.Numbering, profileCorrections()
	if c != nil {
		if c.Numbering == "" {
			return // back to the profile's, whose corrections are its own matter
		}
		numbering, command = c.Numbering, clientCorrections(c.ID)
	}
	held, err := readHeldNumbers(r)
	if err != nil {
		return
	}
	correctionHint(s, held, c, invoices.CorrectionNumberingOf(p, c), numbering, command)
}

// writeReading writes the commands that go on with the numbering of inv, its
// placeholders and the readings the other invoices do not rule out, and
// returns the patterns it named
func writeReading(b *strings.Builder, reading invoices.Reading, inv invoices.Numbered, commands []numberingCommand) []invoices.Pattern {
	p := reading.Pattern
	if len(commands) > 1 {
		b.WriteString(i18n.T("To go on with its numbering, run one of these:") + "\n")
	} else {
		b.WriteString(i18n.T("To go on with its numbering:") + "\n")
	}
	writeNumberingCommands(b, commands, p.String())
	notes := p.Describe(inv.Number)
	b.WriteString(invoices.TokenTable(notes, "    "))
	if reading.PaddingGuessed {
		// the digits of a late month or a long count do not show it
		january := books.NewMonth(inv.Issue.Time().Year()+1, time.January)
		b.WriteString(i18n.Sprintf("The first invoice of January %d will be %s.", january.Year(), p.Format(january.LastDay(), january, 1)) + "\n")
	}

	named := []invoices.Pattern{p}
	var lines []string
	width := 0
	for _, other := range []string{reading.Restart, reading.Service, reading.Other} {
		if other == "" {
			continue
		}
		o, err := invoices.ParsePattern(other)
		if err != nil {
			continue
		}
		named = append(named, o)
		lines = append(lines, other)
		width = max(width, len(other))
	}
	if len(lines) > 0 {
		b.WriteString(i18n.T("If your numbers go on differently, use instead:") + "\n")
		for i, other := range lines {
			pad := strings.Repeat(" ", width-len(other))
			b.WriteString(`  --numbering "` + other + `"` + pad + "   # " + differentTokens(named[i+1], notes, inv.Number) + "\n")
		}
	}
	return named
}

// differentTokens describes the placeholders of o that notes do not have, or
// all of them but the year when only their order differs
func differentTokens(o invoices.Pattern, notes []invoices.TokenNote, number string) string {
	var list, all []string
	for _, n := range o.Describe(number) {
		if strings.HasPrefix(n.Token, "{y") {
			continue
		}
		text := n.Token + " " + n.Text
		all = append(all, text)
		if !slices.ContainsFunc(notes, func(m invoices.TokenNote) bool { return m.Token == n.Token }) {
			list = append(list, text)
		}
	}
	if len(list) == 0 {
		list = all
	}
	return strings.Join(list, ", ")
}

// mayRepeat reports whether one of the patterns counts on from number, which
// the books do not hold: the next invoice, for this month or the one before,
// would have another number if they did
func mayRepeat(patterns []invoices.Pattern, number string, held []string) bool {
	today := booksToday()
	for _, p := range patterns {
		for _, month := range []books.Month{today.Month(), today.Month().Prev()} {
			if p.Next(today, month, held) != p.Next(today, month, append(slices.Clone(held), number)) {
				return true
			}
		}
	}
	return false
}

// shownNumber is a number from a file as it is safe to print
func shownNumber(s string) string {
	if strings.ContainsFunc(s, unicode.IsControl) {
		return strconv.Quote(s)
	}
	return s
}
