package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/spf13/cobra"
)

// booksImportPurchaseOptions holds the flags of books import-purchase
type booksImportPurchaseOptions struct {
	yes     bool
	replace string
	reason  string

	// set by invoice book, which books a purchase fetched from KSeF
	prefix  string // commit subject prefix, empty: books:
	subject string // commit subject, empty: import-purchase <id>
	// choices are the lines' choices and where each came from; nil: as the
	// document says
	choices *purchaseChoices
}

func newBooksImportPurchaseCmd() *cobra.Command {
	o := &booksImportPurchaseOptions{}
	cmd := &cobra.Command{
		Use:   "import-purchase <file|->",
		Short: "Import a purchase from its JSON: a service from abroad, or a Polish invoice not in KSeF",
		Long: `Import a purchase from the JSON your invoice parser wrote; - reads it from
stdin. It takes two formats.

A service bought from abroad (import usług, reverse charge), in
purchase-invoice/v1 (schemas/purchase-invoice.v1.json): you self-assess Polish
VAT on it and, when "deductible" is not false, deduct the same amount in the
same month: both show in JPK_V7M. It does not change the ryczałt revenue, ZUS
or VAT-UE. The tax point is the date of each payment made before the service
ends, and the service end for the unpaid rest.

A purchase from a Polish supplier, in domestic-purchase/v1
(schemas/domestic-purchase.v1.json): an invoice that is not in KSeF, such as a
paragon z NIP, or a correction KSeF has, booked with its lines split (one line
for each line of its invoice it changes, with its KSeF number), which invoice
book cannot do from the XML. Each line has its "deduction" (full, half or
none) and "fixed_asset"; the preview shows them, with the hints of its lines.
An invoice KSeF has is booked from its XML with aga invoice book.

Payments printed on the document (for example paid by card) go into its
"payments"; otherwise record them later with aga books pay.

Importing the same document again (same source.sha256) does nothing. To fix an
imported purchase, import the corrected JSON with --replace and --reason.`,
		Example: `  parse-invoice Acme-receipt-0912.pdf > acme.json
  aga books import-purchase acme.json                  # a service from abroad
  aga books import-purchase paragon-orlen-1104.json    # a paragon z NIP
  aga books import-purchase kor-0412-split.json        # a correction, its lines split

  aga books import-purchase fixed.json --replace INV-2026-0912 --reason "amount misread"`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := o.parse(); err != nil {
				return err
			}
			r, err := openBooks()
			if err != nil {
				return err
			}
			if err := inputOutsideBooks(cmd.Context(), r, args[0]); err != nil {
				return err
			}
			return o.run(cmd.Context(), r, args[0], stdStreams())
		},
	}
	o.bindFlags(cmd)
	return cmd
}

func init() {
	booksCmd.AddCommand(newBooksImportPurchaseCmd())
}

func (o *booksImportPurchaseOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().BoolVarP(&o.yes, "yes", "y", false, "Import without asking for confirmation")
	cmd.Flags().StringVar(&o.replace, "replace", "", "Number (or id) of an imported purchase this one replaces")
	cmd.Flags().StringVar(&o.reason, "reason", "", "Why the purchase is replaced (required with --replace)")
}

func (o *booksImportPurchaseOptions) parse() error {
	if o.replace != "" && strings.TrimSpace(o.reason) == "" {
		return i18n.Errorf("--replace needs --reason")
	}
	return nil
}

// purchaseDoc is what importing needs of either kind of purchase document
type purchaseDoc struct {
	id, number, supplier, sha256, sourceFile string
	issueYear                                int
	problems                                 []books.Problem
	// domestic is the document of a Polish purchase, nil for a service
	// bought from abroad
	domestic *books.DomesticPurchase
	// preview prints the document for confirmation, with a note when the
	// books start after it
	preview func(out io.Writer, state *booksState)
}

// decodePurchaseDoc decodes a foreign or a Polish purchase by its schema;
// choices are a Polish purchase's choices for the preview, nil for the ones
// the document holds
func decodePurchaseDoc(data []byte, choices *purchaseChoices) (purchaseDoc, error) {
	if books.PurchaseSchema(data) == books.SchemaDomesticPurchase {
		inv, err := books.Decode[books.DomesticPurchase](data)
		if err != nil {
			return purchaseDoc{}, err
		}
		c := documentChoices(inv, sourceDocument)
		if choices != nil {
			c = *choices
		}
		return purchaseDoc{
			id: inv.ID(), number: inv.Number, supplier: inv.Supplier.Name, sha256: inv.Source.SHA256, sourceFile: inv.Source.File,
			issueYear: inv.IssueDate.Time().Year(), problems: inv.Validate(), domestic: &inv,
			preview: func(out io.Writer, state *booksState) { printDomesticToImport(out, cli.PainterFor(out), state, inv, c) },
		}, nil
	}
	inv, err := books.Decode[books.PurchaseInvoice](data)
	if err != nil {
		return purchaseDoc{}, err
	}
	return purchaseDoc{
		id: inv.ID(), number: inv.Number, supplier: inv.Supplier.Name, sha256: inv.Source.SHA256, sourceFile: inv.Source.File,
		issueYear: inv.IssueDate.Time().Year(), problems: inv.Validate(),
		preview: func(out io.Writer, state *booksState) {
			p := cli.PainterFor(out)
			printPurchaseToImport(out, p, inv)
			if op := state.inputs.Opening; op != nil && allBefore(inv.TaxPoints(), op.Start) {
				fprintLabeled(out, p, i18n.Sprintf("Note: every tax point is before the books start (%s): no JPK_V7M rows.\n", op.Start))
			}
		},
	}, nil
}

func (o *booksImportPurchaseOptions) run(ctx context.Context, r *repo.Repo, source string, s ioStreams) error {
	if source == "-" && !o.yes {
		return i18n.Errorf("reading the invoice from stdin leaves no input for the confirmation; add --yes")
	}
	data, err := readImportSource(source, s.in)
	if err != nil {
		return err
	}
	sourceFile := ""
	if source != "-" {
		sourceFile = filepath.Base(source)
	}
	return o.importData(ctx, r, data, sourceFile, s)
}

// importData imports the purchase document data; sourceFile names where it
// came from, empty for the file the document names
func (o *booksImportPurchaseOptions) importData(ctx context.Context, r *repo.Repo, data []byte, sourceFile string, s ioStreams) error {
	imp, err := o.prepare(ctx, r, data, sourceFile)
	if err != nil {
		if errors.Is(err, errAlreadyImported) {
			fmt.Fprintln(s.out, err)
			return nil
		}
		return err
	}
	imp.doc.preview(s.out, imp.state)
	imp.printImpact(s.out)
	if !o.yes && !confirm(s, i18n.T("Import this purchase? [y/N] ")) {
		return i18n.Errorf("import cancelled")
	}
	return o.record(ctx, r, s, imp)
}

// purchaseImport is a purchase document checked against the books, ready to
// be shown and recorded
type purchaseImport struct {
	doc        purchaseDoc
	data       []byte
	sourceFile string
	state      *booksState
	// old is the purchase it replaces, nil for none
	old *storedPurchase
}

// prepare decodes data and checks it against the books, which must be
// clean; a document already in the books is errAlreadyImported
func (o *booksImportPurchaseOptions) prepare(ctx context.Context, r *repo.Repo, data []byte, sourceFile string) (*purchaseImport, error) {
	doc, err := decodePurchaseDoc(data, o.choices)
	if err != nil {
		return nil, err
	}
	if len(doc.problems) > 0 {
		return nil, problemsError(doc.problems)
	}
	if err := r.RequireClean(ctx); err != nil {
		return nil, err
	}
	state, err := loadBooks(r)
	if err != nil {
		return nil, err
	}
	old, err := o.checkAgainstBooks(state, doc)
	if err != nil {
		return nil, err
	}
	return &purchaseImport{doc: doc, data: data, sourceFile: sourceFile, state: state, old: old}, nil
}

// record writes the prepared purchase and commits it
func (o *booksImportPurchaseOptions) record(ctx context.Context, r *repo.Repo, s ioStreams, imp *purchaseImport) error {
	subject := "import-purchase " + imp.doc.id
	if imp.old != nil {
		subject = commitf("import-purchase %s replacing %s", imp.doc.id, imp.old.id)
	}
	if o.subject != "" {
		subject = o.subject
	}
	return recordBooksChange(ctx, r, s, booksChange{
		subject: subject,
		reason:  o.reason,
		prefix:  o.prefix,
		write:   func() error { return o.write(r, imp.old, imp.doc, imp.data, imp.sourceFile) },
	})
}

// checkAgainstBooks applies the import rules in order: an explicit
// replacement, then a re-import of the same document, then a purchase already
// in the books; it returns the purchase being replaced
func (o *booksImportPurchaseOptions) checkAgainstBooks(state *booksState, doc purchaseDoc) (*storedPurchase, error) {
	if state.inputs.Settings == nil {
		return nil, i18n.Errorf("books have no settings (inputs/settings.json)")
	}
	all := state.purchases()

	var old *storedPurchase
	if o.replace != "" {
		matches := state.findPurchases(o.replace, "")
		if len(matches) == 0 {
			return nil, i18n.Errorf("--replace %s: no such purchase in the books", o.replace)
		}
		if len(matches) > 1 {
			return nil, i18n.Errorf("--replace %s: several purchases have this number; give the id instead: %s", o.replace, purchaseIDs(matches))
		}
		old = &matches[0]
	} else {
		for _, existing := range all {
			if existing.sha256 == doc.sha256 {
				return nil, i18n.Errorf("%w: this document is purchase %s in the books", errAlreadyImported, existing.id)
			}
		}
	}

	for _, existing := range all {
		if old != nil && existing.path == old.path {
			continue
		}
		if existing.id != doc.id {
			continue
		}
		if existing.number == doc.number && existing.supplier == doc.supplier {
			return nil, i18n.Errorf("purchase %s from %s is already imported; to fix it use --replace %s --reason ...", doc.number, doc.supplier, doc.id)
		}
		return nil, i18n.Errorf("purchase %s from %s would be stored as %s, already used by %s from %s",
			doc.number, doc.supplier, doc.id, existing.number, existing.supplier)
	}
	return old, nil
}

// write stores the purchase exactly as the parser produced it, with aga's
// import record next to it
func (o *booksImportPurchaseOptions) write(r *repo.Repo, old *storedPurchase, doc purchaseDoc, data []byte, sourceFile string) error {
	replaces := ""
	if old != nil {
		for _, rel := range []string{old.path, strings.TrimSuffix(old.path, ".json") + ".meta.json"} {
			if err := r.RemoveFile(rel); err != nil {
				return err
			}
		}
		replaces = old.id
	}

	if !bytes.HasSuffix(data, []byte("\n")) {
		data = append(data, '\n')
	}
	if err := r.WriteFile(books.PurchasePath(doc.issueYear, doc.id), data); err != nil {
		return err
	}
	if sourceFile == "" {
		sourceFile = doc.sourceFile
	}
	meta := books.ImportMeta{
		Schema:     books.SchemaImportMeta,
		Invoice:    doc.number,
		ImportedOn: booksToday(),
		SourceFile: sourceFile,
		Replaces:   replaces,
		Reason:     o.reason,
	}
	return writeDocument(r, books.PurchaseMetaPath(doc.issueYear, doc.id), meta, meta.Validate())
}

// storedPurchase is what the commands need of a stored purchase of either
// kind
type storedPurchase struct {
	id, number, supplier, currency, sha256, path string
	// onDocument: the document lists its payments
	onDocument bool
}

// purchases lists the stored purchases of both kinds
func (st *booksState) purchases() []storedPurchase {
	var out []storedPurchase
	for _, p := range st.inputs.Purchases {
		inv := p.Invoice
		out = append(out, storedPurchase{inv.ID(), inv.Number, inv.Supplier.Name, inv.Currency, inv.Source.SHA256, p.Path, len(inv.Payments) > 0})
	}
	for _, p := range st.inputs.DomesticPurchases {
		inv := p.Invoice
		out = append(out, storedPurchase{inv.ID(), inv.Number, inv.Supplier.Name, inv.Currency, inv.Source.SHA256, p.Path, len(inv.Payments) > 0})
	}
	return out
}

// findPurchases returns the stored purchases with number (or id), of the
// supplier when one is given (name or slug)
func (st *booksState) findPurchases(number, supplier string) []storedPurchase {
	var out []storedPurchase
	for _, p := range st.purchases() {
		if p.number != number && p.id != number {
			continue
		}
		if supplier != "" && books.Slug(supplier) != books.Slug(p.supplier) {
			continue
		}
		out = append(out, p)
	}
	return out
}

func purchaseIDs(list []storedPurchase) string {
	var ids []string
	for _, p := range list {
		ids = append(ids, p.id)
	}
	return strings.Join(ids, ", ")
}

func allBefore(portions []books.PurchasePortion, start books.Month) bool {
	for _, p := range portions {
		if !p.Period.Before(start) {
			return false
		}
	}
	return len(portions) > 0
}

func printPurchaseToImport(out io.Writer, p cli.Painter, inv books.PurchaseInvoice) {
	fprintLabeled(out, p, i18n.Sprintf("Purchase:  %s, issued %s, received %s\n", inv.Number, inv.IssueDate, inv.Received()))
	fprintLabeled(out, p, i18n.Sprintf("Service:   %s .. %s\n", inv.ServicePeriod.From, inv.ServicePeriod.To))
	vatID := inv.Supplier.VATID
	if vatID == "" {
		vatID = inv.Supplier.Country
	}
	fprintLabeled(out, p, i18n.Sprintf("Supplier:  %s (%s)\n", inv.Supplier.Name, vatID))
	for _, item := range inv.Items {
		fmt.Fprintf(out, "  %s: %s × %s %s\n", item.Name, item.Quantity.String(), item.NetPrice.StringFixed(2), inv.Currency)
	}
	fprintLabeled(out, p, i18n.Sprintf("Net total: %s %s (%s)\n", inv.NetTotal.StringFixed(2), inv.Currency, books.VATTreatmentName(inv.VATTreatment)))
	deduct := i18n.T("deducted in the same month")
	if !inv.IsDeductible() {
		deduct = i18n.T("not deducted")
	}
	fprintLabeled(out, p, i18n.Sprintf("VAT:       %s%%, %s\n", inv.Rate(), deduct))
	for _, pay := range inv.Payments {
		fprintLabeled(out, p, i18n.Sprintf("Paid:      %s %s on %s\n", pay.Amount.StringFixed(2), inv.Currency, pay.Date))
	}
	for _, tp := range inv.TaxPoints() {
		if tp.Cause == books.CausePayment {
			fprintLabeled(out, p, i18n.Sprintf("Tax point: %s, payment of %s %s\n", tp.TaxPoint, tp.Amount.StringFixed(2), inv.Currency))
		} else {
			fprintLabeled(out, p, i18n.Sprintf("Tax point: %s, service end, for %s %s unless paid before (aga books pay)\n", tp.TaxPoint, tp.Amount.StringFixed(2), inv.Currency))
		}
	}
}

// shownLineName is a line's name in the output language: the name aga gives
// each line of a correction read from KSeF is stored in English and shown
// translated; a name from the invoice or the file is shown as it is
func shownLineName(inv books.DomesticPurchase, l books.PurchaseLine) string {
	if inv.Corrects != nil {
		if m := fa3.CorrectionLineName(inv.Corrects.Number); l.Name == m.English() {
			return m.String()
		}
	}
	return l.Name
}

// printDomesticToImport shows a Polish purchase invoice and how it would be
// deducted
func printDomesticToImport(out io.Writer, p cli.Painter, state *booksState, inv books.DomesticPurchase, choices purchaseChoices) {
	fprintLabeled(out, p, i18n.Sprintf("Purchase:  %s, issued %s, received %s\n", inv.Number, inv.IssueDate, inv.Received()))
	if inv.Corrects != nil {
		fprintLabeled(out, p, i18n.Sprintf("Corrects:  %s of %s\n", inv.Corrects.Number, inv.Corrects.IssueDate))
	}
	fprintLabeled(out, p, i18n.Sprintf("Delivered: %s\n", inv.Sale()))
	fprintLabeled(out, p, i18n.Sprintf("Supplier:  %s (NIP %s)\n", inv.Supplier.Name, inv.Supplier.NIP))
	if inv.KSeFNumber != "" {
		fprintLabeled(out, p, i18n.Sprintf("KSeF:      %s\n", inv.KSeFNumber))
	} else {
		fprintLabeled(out, p, i18n.Sprintf("KSeF:      none (BFK)\n"))
	}
	if inv.CashMethod {
		i18n.Fprintf(out, "           the supplier is on the metoda kasowa (MK)\n")
	}
	hints := books.PurchaseHints(inv, choices.rows)
	for i, l := range inv.Lines {
		l.Name = shownLineName(inv, l)
		printPurchaseLine(out, i+1, l, choices.lines[i])
		for _, h := range hints {
			if h.Line == i {
				fmt.Fprintf(out, "     %s\n", paintProse(p, i18n.Sprintf("hint: %s", h.Text())))
			}
		}
	}
	for _, note := range choices.notes {
		fmt.Fprintf(out, "  %s\n", paintProse(p, note))
	}
	fprintLabeled(out, p, i18n.Sprintf("Totals:    net %s, VAT %s, gross %s %s\n", inv.NetTotal.StringFixed(2), inv.VATTotal.StringFixed(2), inv.GrossTotal.StringFixed(2), inv.Currency))
	if inv.PLN != nil {
		i18n.Fprintf(out, "           printed: rate %s, VAT %s PLN\n", inv.PLN.Rate.String(), inv.PLN.VATTotal.StringFixed(2))
	}
	for _, pay := range inv.Payments {
		fprintLabeled(out, p, i18n.Sprintf("Paid:      %s %s on %s\n", pay.Amount.StringFixed(2), inv.Currency, pay.Date))
	}

	if choices.wasDeducted != nil {
		fprintLabeled(out, p, i18n.Sprintf("Booked:    %s PLN deducted\n", choices.wasDeducted.StringFixed(2)))
	}
	month, cash, notBefore, lowers := state.ledger.DeductionPlan(inv)
	vat := inv.DeductedVAT().StringFixed(2)
	switch {
	case inv.DeductedVAT().IsZero():
		fprintLabeled(out, p, i18n.Sprintf("Deduction: none\n"))
	case lowers:
		fprintLabeled(out, p, i18n.Sprintf("Deduction: lowered by %s PLN in %s, the month it was received\n", inv.DeductedVAT().Neg().StringFixed(2), month))
	case cash:
		fprintLabeled(out, p, i18n.Sprintf("Deduction: %s PLN as paid (cash method), not before %s (aga books pay)\n", vat, notBefore))
	default:
		fprintLabeled(out, p, i18n.Sprintf("Deduction: %s PLN in %s\n", vat, month))
	}
	if op := state.inputs.Opening; op != nil && !cash && month.Before(op.Start) {
		fprintLabeled(out, p, i18n.Sprintf("Note: the deduction month is before the books start (%s): no JPK_V7M row.\n", op.Start))
	}
}
