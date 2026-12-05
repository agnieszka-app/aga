package cmd

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/invoices"

	"github.com/spf13/cobra"
)

// --- invoice compare ---

func newInvoiceCompareCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "compare <number|id>",
		Short: "Compare an invoice issued elsewhere with the one aga would issue",
		Long: `Put an invoice issued in another program (inFakt, say), which invoice fetch
brought from KSeF, next to the FA(3) invoice aga would issue for the same
sale, element by element, before you issue your invoices from aga.

From the other invoice aga takes its issue date, the month its services end
and the quantity and net price of its lines, as many as the client's template
has; the rest comes from the invoice profile and the client of its buyer, as
invoice new makes a draft: the number from the numbering pattern (as if the
invoices issued after it were not there yet), the due date from the payment
term, the VAT, the split payment and metoda kasowa marks and the bank accounts.
An invoice to a Polish business in another currency than PLN asks NBP for the
rate of its VAT.

The comparison lists the elements whose values differ, those only the other
invoice has, and those only aga's has. An amount or a date written otherwise
(8000 and 8000.00) is no difference, and is shown dimmed. When and by which
program each XML was made is left out.

Nothing is written: the comparison works with KSeF access that only reads.`,
		Example: `  aga invoice compare 1/10/2026
  aga invoice compare 5555555555-20261005-0A1B2C3D4E5F-7C`,
		Args: cobra.ExactArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			return runOnBooks(func(ctx context.Context, r *repo.Repo, s ioStreams) error {
				return runInvoiceCompare(ctx, r, args[0], s)
			})(c, args)
		},
	}
}

func init() {
	invoiceCmd.AddCommand(newInvoiceCompareCmd())
}

// runInvoiceCompare builds aga's invoice for the sale of the invoice arg
// names, issued elsewhere, and prints how the two differ; it writes nothing
func runInvoiceCompare(ctx context.Context, r *repo.Repo, arg string, s ioStreams) error {
	recs, err := invoices.LoadRecords(r.FS())
	if err != nil {
		return err
	}
	k, ok := findKSeFSale(recs, arg)
	if !ok {
		if _, mine := recs.Sale(arg); mine {
			return i18n.Errorf("invoice %s is aga's: there is nothing to compare it with", arg)
		}
		return i18n.Errorf("no invoice %s fetched from KSeF; see aga invoice list, or fetch it with aga invoice fetch", arg)
	}
	if _, mine := recs.Sale(k.Number); mine {
		return i18n.Errorf("invoice %s is aga's: there is nothing to compare it with", k.Number)
	}
	f, err := readFetchedSale(r, k)
	if err != nil {
		return err
	}
	if f.peek.ByAga {
		return i18n.Errorf("invoice %s is aga's: there is nothing to compare it with", k.Number)
	}
	if fa3.IsCorrectionXML(f.xml) {
		return i18n.Errorf("invoice %s is a correction: aga compares invoices only", k.Number)
	}
	other, _, err := fa3.ToDraft(f.xml)
	if err != nil {
		return i18n.Wrap(err, "aga cannot compare invoice %s: %v", k.Number, err)
	}
	profile, err := invoices.LoadProfile(r.FS())
	if errors.Is(err, fs.ErrNotExist) {
		return i18n.Errorf("the books have no invoice profile; set it up from this invoice with aga invoice setup --from %s --numbering \"…\" (your numbering, such as {n}/{mm}/{yyyy})", k.XMLPath())
	}
	if err != nil {
		return err
	}
	client, err := compareClient(r, other.Buyer, k.XMLPath())
	if err != nil {
		return err
	}
	nip, err := booksNIP(r)
	if err != nil {
		return err
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}

	period := f.peek.ServiceEnd.Month()
	o := invoices.SaleOptions{Today: booksToday(), IssueDate: other.IssueDate, Period: &period, Again: true, TakenNumberOK: true,
		CashMethod: state.ledger.VATCash}
	o.Rate = vatRateSource(ctx, o.Today)
	setVATStatus(&o, state.ledger)
	for _, it := range other.Items {
		o.Items = append(o.Items, invoices.ItemChange{Qty: it.Quantity, Price: it.NetPrice})
	}
	rec, err := invoices.NewSale(profile, client, nip, existingSales(recs, state.ledger, laterSales(recs, state.ledger, k)...), o)
	if err != nil {
		return err
	}
	ours, err := fa3.Build(rec.Draft, faNow(), fa3.SystemInfoPrefix+" "+version)
	if err != nil {
		return err
	}
	c, err := fa3.CompareXML(ours, f.xml)
	if err != nil {
		return err
	}

	p := cli.PainterFor(s.out)
	fmt.Fprintln(s.out, p.Labeled(c.Summary(k.Number)))
	if n := rec.Number(); n != k.Number && heldBy(recs, state, n) {
		fmt.Fprintln(s.out, "  "+i18n.Sprintf("aga's numbering gives %s, which another invoice in the books holds", n))
	}
	for _, line := range c.Lines() {
		text := "  " + line.Text
		if line.Written {
			text = p.Dim(text)
		}
		fmt.Fprintln(s.out, text)
	}
	return nil
}

// compareClient is the one client that is the buyer of the invoice at
// xmlPath, refused when none or several are
func compareClient(r *repo.Repo, buyer fa3.Buyer, xmlPath string) (invoices.Client, error) {
	clients, err := invoices.LoadClients(r.FS())
	if err != nil {
		return invoices.Client{}, err
	}
	ids := invoices.MatchClients(clients, buyer)
	switch len(ids) {
	case 0:
		return invoices.Client{}, i18n.Errorf("no client is the buyer %s; add it from this invoice with aga invoice client add --from %s", buyer.Name, xmlPath)
	case 1:
		for _, c := range clients {
			if c.ID == ids[0] {
				return c, nil
			}
		}
	}
	return invoices.Client{}, i18n.Errorf("clients %s are all the buyer %s: aga cannot tell which one this invoice is for", strings.Join(ids, ", "), buyer.Name)
}

// heldBy reports whether a sale of the records or the books holds number
func heldBy(recs invoices.Records, state *booksState, number string) bool {
	for _, e := range existingSales(recs, state.ledger) {
		if e.Number == number {
			return true
		}
	}
	return false
}
