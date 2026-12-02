package cmd

import (
	"context"
	"io"
	"path/filepath"
	"sort"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/ksef"

	"github.com/spf13/cobra"
)

// invoiceRow is one invoice of invoice list and invoice show
type invoiceRow struct {
	Kind         string         `json:"kind"`
	Number       string         `json:"number"`
	ID           string         `json:"id,omitempty"`
	Counterparty string         `json:"counterparty"`
	IssueDate    books.Date     `json:"issue_date"`
	Period       *books.Month   `json:"period,omitempty"`
	Amount       books.Money    `json:"amount"`
	Currency     string         `json:"currency"`
	KSeFNumber   string         `json:"ksef_number,omitempty"`
	State        invoices.State `json:"state"`
	Detail       string         `json:"detail,omitempty"`
	Outstanding  *books.Money   `json:"outstanding,omitempty"`
	// OutstandingVATPLN is the VAT in PLN still owed on a Polish invoice in
	// another currency whose VAT is payable in PLN
	OutstandingVATPLN *books.Money `json:"outstanding_vat_pln,omitempty"`
	// OwedBack is what an overpaid sale owes the buyer
	OwedBack *books.Money `json:"owed_back,omitempty"`
	// Corrects is the invoice a correction invoice corrects; its Amount is
	// the difference
	Corrects string `json:"corrects,omitempty"`
	Next     string `json:"next,omitempty"`

	todo      bool
	documents []string
	payments  []books.ShownPayment
	// netOnly: Amount is a net where the other rows of its kind give the
	// gross (a fetched sale at Polish VAT whose XML does not read)
	netOnly bool
}

// shownPayments are a purchase's payments, in its currency, as rows show
// them
func shownPayments(payments []books.DocumentPayment, currency string) []books.ShownPayment {
	var out []books.ShownPayment
	for _, p := range payments {
		out = append(out, books.ShownPayment{Date: p.Date, Amount: p.Amount, Currency: currency})
	}
	return out
}

// outstandingText is what a row is still owed, as the list shows it: the
// amount, and beside it the VAT in PLN still owed
func (row invoiceRow) outstandingText() string {
	return row.Outstanding.StringFixed(2) + row.vatOutstandingText()
}

// vatOutstandingText is " + 980.00 PLN (VAT)" for a row with VAT in PLN still
// owed, empty otherwise
func (row invoiceRow) vatOutstandingText() string {
	if row.OutstandingVATPLN == nil {
		return ""
	}
	return " + " + row.OutstandingVATPLN.StringFixed(2) + " PLN" + i18n.T(" (VAT)")
}

// kinds of invoice row
const (
	kindSale     = "sale"
	kindPurchase = "purchase"
)

// key is how a row is named on the command line: a purchase by its id
func (row invoiceRow) key() string {
	if row.ID != "" {
		return row.ID
	}
	return row.Number
}

// invoiceRows are every invoice of the records and of the books in state
func invoiceRows(r *repo.Repo, state *booksState) ([]invoiceRow, error) {
	recs, err := invoices.LoadRecords(r.FS())
	if err != nil {
		return nil, err
	}
	b := invoiceBooks{state.ledger}
	today := booksToday()
	var rows []invoiceRow
	seen := map[string]bool{} // sale numbers shown

	for _, rec := range recs.Sales {
		journal, err := saleJournal(r, rec)
		if err != nil {
			return nil, err
		}
		st := invoices.SaleStatus(rec, journal, b, today)
		amount := rec.Draft.NetTotal()
		if rec.IsCorrection() {
			amount = rec.Draft.Difference()
		}
		row := saleRow(rec.Number(), rec.Draft.Buyer.Name, rec.Draft.IssueDate, rec.Draft.ServicePeriod, amount, rec.Draft.Currency, st)
		row.Corrects = st.Corrects
		if journal != nil {
			row.KSeFNumber = journal.KSeFNumber
		}
		for _, p := range saleDocuments(rec) {
			if r.Exists(p) {
				row.documents = append(row.documents, p)
			}
		}
		row.Next = invoices.NextStep(st, rec.Number())
		rows = append(rows, row)
		seen[rec.Number()] = true
	}
	ksefOf := map[string]string{}
	for _, k := range state.inputs.KSeF {
		ksefOf[k.Invoice] = k.KSeFNumber
	}
	for _, s := range state.ledger.Sales {
		inv := s.Invoice
		if seen[inv.Number] {
			continue
		}
		seen[inv.Number] = true
		sale, _ := b.Sale(inv.Number, "")
		st := invoices.BookedStatus(sale, today)
		row := saleRow(inv.Number, inv.Buyer.Name, inv.IssueDate, inv.ServicePeriod, inv.Gross(), inv.Currency, st)
		row.KSeFNumber = ksefOf[inv.Number]
		row.Next = invoices.NextStep(st, inv.Number)
		row.payments = s.PaymentsShown()
		rows = append(rows, row)
	}
	for _, k := range recs.KSeFSales {
		if _, booked := b.Sale(k.Number, k.KSeFNumber); booked {
			continue // shown from the books
		}
		st, next := fetchedSaleStatus(r, k, b, today)
		row := invoiceRow{Kind: kindSale, Number: k.Number, Counterparty: k.Buyer.Name, IssueDate: k.IssueDate, Amount: k.Net,
			Currency: k.Currency, KSeFNumber: k.KSeFNumber, State: st.State, Detail: st.Detail, todo: st.Todo()}
		// a sale at Polish VAT shows its gross, as a booked one does, when its
		// XML reads; KSeF's net, said as such, when it does not
		if f, err := readFetchedSale(r, k); err == nil && f.read.Domestic {
			if f.refusal == nil {
				row.Amount = f.read.Invoice.Gross()
			} else {
				row.netOnly = true
			}
		}
		row.Next = next
		if p := k.XMLPath(); p != "" && r.Exists(p) {
			row.documents = append(row.documents, p)
		}
		rows = append(rows, row)
	}

	shown := map[string]bool{} // purchase ids shown
	for _, p := range recs.Purchases {
		xmlPath := books.PurchaseDocumentPath(p.IssueDate.Time().Year(), p.ID())
		cannot := ""
		if xml, err := r.ReadFile(xmlPath); err == nil {
			if _, err := fa3.ReadPurchase(xml, p.KSeFNumber, filepath.Base(xmlPath)); err != nil {
				cannot = i18n.Localize(err)
			}
		}
		st := invoices.PurchaseStatus(p, cannot, b)
		row := invoiceRow{Kind: kindPurchase, Number: p.Number, ID: p.ID(), Counterparty: p.Supplier.Name, IssueDate: p.IssueDate,
			Amount: p.Gross, Currency: p.Currency, KSeFNumber: p.KSeFNumber, State: st.State, Detail: st.Detail, todo: st.Todo(),
			documents: []string{xmlPath}}
		row.Next = invoices.NextStep(st, p.ID())
		rows = append(rows, row)
		shown[p.ID()], shown[p.KSeFNumber] = true, true
	}
	for _, p := range state.ledger.DomesticPurchases {
		inv := p.Invoice
		if shown[inv.ID()] || (inv.KSeFNumber != "" && shown[inv.KSeFNumber]) {
			continue
		}
		rows = append(rows, invoiceRow{Kind: kindPurchase, Number: inv.Number, ID: inv.ID(), Counterparty: inv.Supplier.Name,
			IssueDate: inv.IssueDate, Amount: inv.GrossTotal, Currency: inv.Currency, KSeFNumber: inv.KSeFNumber, State: invoices.StateBooked,
			payments: shownPayments(p.Payments, inv.Currency)})
	}
	for _, p := range state.ledger.Purchases {
		inv := p.Invoice
		if shown[p.ID] {
			continue
		}
		rows = append(rows, invoiceRow{Kind: kindPurchase, Number: inv.Number, ID: p.ID, Counterparty: inv.Supplier.Name,
			IssueDate: inv.IssueDate, Amount: inv.NetTotal, Currency: inv.Currency, State: invoices.StateBooked, payments: shownPayments(p.Payments, inv.Currency)})
	}

	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].IssueDate != rows[j].IssueDate {
			return rows[i].IssueDate.Before(rows[j].IssueDate)
		}
		return rows[i].key() < rows[j].key()
	})
	return rows, nil
}

// saleRow is the row of a sale in state st
func saleRow(number, buyer string, issued books.Date, period books.Period, net books.Money, currency string, st invoices.Status) invoiceRow {
	m := period.To.Month()
	row := invoiceRow{Kind: kindSale, Number: number, Counterparty: buyer, IssueDate: issued, Period: &m, Amount: net,
		Currency: currency, State: st.State, Detail: st.Detail, todo: st.Todo()}
	switch st.State {
	case invoices.StateOutstanding, invoices.StateOverdue:
		owed := st.Outstanding
		row.Outstanding = &owed
		if st.OutstandingVATPLN.IsPositive() {
			vat := st.OutstandingVATPLN
			row.OutstandingVATPLN = &vat
		}
	case invoices.StateOverpaid:
		back := st.Outstanding
		row.OwedBack = &back
	}
	return row
}

// stateText is a state as people read it
func stateText(s invoices.State) string {
	switch s {
	case invoices.StateDraft:
		return i18n.T("draft")
	case invoices.StateSending:
		return i18n.T("sending")
	case invoices.StatePending:
		return i18n.T("pending in KSeF")
	case invoices.StateUnresolved:
		return i18n.T("unresolved in KSeF")
	case invoices.StateRejected:
		return i18n.T("rejected by KSeF")
	case invoices.StateAccepted:
		return i18n.T("in KSeF, not booked")
	case invoices.StateInKSeF:
		return i18n.T("in KSeF, issued elsewhere")
	case invoices.StateFetched:
		return i18n.T("fetched, not booked")
	case invoices.StateCannotBook:
		return i18n.T("cannot be booked")
	case invoices.StateSkipped:
		return i18n.T("skipped")
	case invoices.StateBooked:
		return i18n.T("booked")
	case invoices.StatePaid:
		return i18n.T("paid")
	case invoices.StateOutstanding:
		return i18n.T("not paid yet")
	case invoices.StateOverdue:
		return i18n.T("overdue")
	case invoices.StateOverpaid:
		return i18n.T("overpaid, owed back")
	}
	return string(s)
}

// --- invoice list ---

// invoiceListOptions holds the flags of invoice list
type invoiceListOptions struct {
	sales, purchases, todo bool
	month, year            string
	format                 string

	monthOf *books.Month
	yearOf  int
}

func newInvoiceListCmd() *cobra.Command {
	o := &invoiceListOptions{}
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List the invoices with their state and what to do next",
		Long: `List every invoice: the ones aga issues (drafts, sends, booked), the sales and
purchases of the books, and the invoices fetched from KSeF, each with its state
and the command that takes it further. --todo shows only the invoices that wait
for you. --month and --year choose by the issue date, or a sale's service month.`,
		Example: `  aga invoice list --todo
  aga invoice list --sales --month 2026-10
  aga invoice list --format json`,
		Args: cobra.NoArgs,
	}
	o.bindFlags(cmd)
	cmd.RunE = func(c *cobra.Command, args []string) error {
		if err := o.parse(); err != nil {
			return err
		}
		return runOnBooks(func(ctx context.Context, r *repo.Repo, s ioStreams) error { return o.run(r, s) })(c, args)
	}
	return cmd
}

func init() {
	invoiceCmd.AddCommand(newInvoiceListCmd(), newInvoiceShowCmd())
}

func (o *invoiceListOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&o.sales, "sales", false, "Only sales")
	cmd.Flags().BoolVar(&o.purchases, "purchases", false, "Only purchases")
	cmd.Flags().BoolVar(&o.todo, "todo", false, "Only the invoices that wait for you")
	cmd.Flags().StringVar(&o.month, "month", "", "Only the invoices of a month, YYYY-MM")
	cmd.Flags().StringVar(&o.year, "year", "", "Only the invoices of a year, YYYY")
	cmd.Flags().StringVar(&o.format, "format", formatTable, "Output format: table, json or csv")
}

func (o *invoiceListOptions) parse() error {
	format, err := parseOutputFormat(o.format)
	if err != nil {
		return err
	}
	o.format = format
	if o.month != "" {
		m, err := books.ParseMonth(o.month)
		if err != nil {
			return i18n.Wrap(err, "--month: %v", err)
		}
		o.monthOf = &m
	}
	if o.year != "" {
		m, err := books.ParseMonth(o.year + "-01")
		if err != nil {
			return i18n.NewError("--year %q is not a year", o.year)
		}
		o.yearOf = m.FirstDay().Time().Year()
	}
	return nil
}

// keep reports whether the filters let row through
func (o *invoiceListOptions) keep(row invoiceRow) bool {
	switch {
	case o.sales && !o.purchases && row.Kind != kindSale:
		return false
	case o.purchases && !o.sales && row.Kind != kindPurchase:
		return false
	case o.todo && !row.todo:
		return false
	}
	in := func(match func(books.Date) bool) bool {
		return match(row.IssueDate) || (row.Period != nil && match(row.Period.FirstDay()))
	}
	if o.monthOf != nil && !in(func(d books.Date) bool { return d.Month() == *o.monthOf }) {
		return false
	}
	if o.yearOf != 0 && !in(func(d books.Date) bool { return d.Time().Year() == o.yearOf }) {
		return false
	}
	return true
}

func (o *invoiceListOptions) run(r *repo.Repo, s ioStreams) error {
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	all, err := invoiceRows(r, state)
	if err != nil {
		return err
	}
	var rows []invoiceRow
	for _, row := range all {
		if o.keep(row) {
			rows = append(rows, row)
		}
	}
	if o.format == formatJSON {
		return cli.FprintJSON(s.out, nonNil(rows))
	}
	headers := []string{i18n.T("Number"), i18n.T("Counterparty"), i18n.T("Issued"), i18n.T("Amount"), i18n.T("State"), i18n.T("Next")}
	var table [][]string
	for _, row := range rows {
		state := stateText(row.State)
		if row.Outstanding != nil {
			state += " (" + row.outstandingText() + ")"
		}
		if row.OwedBack != nil {
			state += " (" + row.OwedBack.StringFixed(2) + ")"
		}
		if row.Corrects != "" {
			state += ", " + i18n.Sprintf("corrects %s", row.Corrects)
		}
		table = append(table, []string{row.key(), row.Counterparty, row.IssueDate.String(),
			row.Amount.StringFixed(2) + " " + row.Currency, state, row.Next})
	}
	if o.format == formatCSV {
		return cli.FprintCSV(s.out, headers, table)
	}
	if len(table) == 0 {
		if o.todo {
			i18n.Fprintf(s.out, "No invoice waits for you.\n")
		} else {
			i18n.Fprintf(s.out, "No invoices.\n")
		}
		return nil
	}
	fprintTable(s.out, headers, table)
	return nil
}

// --- invoice show ---

func newInvoiceShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show <number|id>",
		Short: "Show one invoice: its facts, state, documents, payments and next step",
		Example: `  aga invoice show FV/2026/10/001
  aga invoice show biuro-rachunkowe-sp-z-o-o--FV-0412-09-2026`,
		Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			return runOnBooks(func(ctx context.Context, r *repo.Repo, s ioStreams) error {
				return showInvoice(r, args[0], s.out)
			})(c, args)
		},
	}
}

func showInvoice(r *repo.Repo, arg string, w io.Writer) error {
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	rows, err := invoiceRows(r, state)
	if err != nil {
		return err
	}
	var matches []invoiceRow
	for _, row := range rows {
		if row.key() == arg || row.Number == arg || (row.KSeFNumber != "" && row.KSeFNumber == arg) {
			matches = append(matches, row)
		}
	}
	switch len(matches) {
	case 0:
		return i18n.Errorf("there is no invoice %s; see invoice list", arg)
	case 1:
	default:
		var keys []string
		for _, m := range matches {
			keys = append(keys, m.Kind+" "+m.key())
		}
		return i18n.Errorf("%s names several invoices; give one of: %s", arg, strings.Join(keys, ", "))
	}
	row := matches[0]
	var f cli.Fields
	kind := i18n.T("Sale")
	if row.Kind == kindPurchase {
		kind = i18n.T("Purchase")
	}
	f.Add(kind, row.Number)
	if row.ID != "" {
		f.Add(i18n.T("ID"), row.ID)
	}
	f.Add(i18n.T("Counterparty"), row.Counterparty)
	f.Add(i18n.T("Issue date"), row.IssueDate.String())
	if row.Period != nil {
		f.Add(i18n.T("Service month"), row.Period.String())
	}
	amount := row.Amount.StringFixed(2) + " " + row.Currency
	if row.netOnly {
		amount += i18n.T(" (net)")
	}
	f.Add(i18n.T("Amount"), amount)
	if row.KSeFNumber != "" {
		f.Add(i18n.T("KSeF number"), row.KSeFNumber)
	}
	status := stateText(row.State)
	if row.Detail != "" {
		status += ": " + row.Detail
	}
	f.Add(i18n.T("State"), status)
	if row.Outstanding != nil {
		f.Add(i18n.T("Outstanding"), row.Outstanding.StringFixed(2)+" "+row.Currency+row.vatOutstandingText())
	}
	if row.OwedBack != nil {
		f.Add(i18n.T("Owed back"), row.OwedBack.StringFixed(2)+" "+row.Currency)
	}
	if row.Corrects != "" {
		f.Add(i18n.T("Corrects"), row.Corrects)
	}
	for _, c := range rows {
		if c.Corrects == row.Number && row.Corrects == "" {
			f.Add(i18n.T("Correction"), c.Number+" "+c.Amount.StringFixed(2)+" "+c.Currency+", "+stateText(c.State))
		}
	}
	for _, p := range row.payments {
		text := p.Date.String() + " " + p.Amount.StringFixed(2) + " " + p.Currency
		if p.VAT {
			text += i18n.T(" (VAT)")
		}
		f.Add(i18n.T("Payment"), text)
	}
	for _, d := range row.documents {
		label := i18n.T("Document")
		if strings.HasSuffix(d, ksef.SubmissionSuffix) {
			label = i18n.T("KSeF record")
		}
		f.Add(label, d)
	}
	if row.Next != "" {
		f.Add(i18n.T("Next"), row.Next)
	}
	f.Fprint(w, "")
	return nil
}
