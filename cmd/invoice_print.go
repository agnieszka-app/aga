package cmd

import (
	"context"
	"os"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/invoices"

	"github.com/shopspring/decimal"
	"github.com/spf13/cobra"
)

// invoicePrintOptions holds the flags of invoice print
type invoicePrintOptions struct {
	output string
}

func newInvoicePrintCmd() *cobra.Command {
	o := &invoicePrintOptions{}
	cmd := &cobra.Command{
		Use:   "print <number>",
		Short: "Write the client copy of an invoice as HTML, to print to PDF",
		Long: `Write the client copy of an invoice aga issues as one A4 page of HTML, in the
layout of an inFakt invoice, Polish and English; open it in a browser and print
it to PDF. A draft is marked PROJEKT / DRAFT and has no QR code; an invoice KSeF
is still checking carries OFFLINE under the code; an accepted one has its KSeF
number and verification code. Once booked, the copy shows what was paid.

The copy is not kept in the books (the XML is the invoice), so --output must be
outside the books directory. Invoices issued elsewhere are printed where they
were issued.`,
		Example: `  aga invoice print FV/2026/10/001 -o <fv-2026-10-001.html>
  aga invoice print FV/2026/10/001 > preview.html`,
		Args: cobra.ExactArgs(1),
	}
	o.bindFlags(cmd)
	cmd.RunE = func(c *cobra.Command, args []string) error {
		return runOnBooks(func(ctx context.Context, r *repo.Repo, s ioStreams) error {
			return o.run(r, args[0], s)
		})(c, args)
	}
	return cmd
}

func init() {
	invoiceCmd.AddCommand(newInvoicePrintCmd())
}

func (o *invoicePrintOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVarP(&o.output, "output", "o", "", "File to write the HTML to, outside the books (default: stdout)")
}

func (o *invoicePrintOptions) run(r *repo.Repo, number string, s ioStreams) error {
	if o.output != "" {
		if err := outputOutsideBooks(r, o.output); err != nil {
			return err
		}
	}
	recs, err := invoices.LoadRecords(r.FS())
	if err != nil {
		return err
	}
	rec, ok := recs.Sale(number)
	if !ok {
		return notPrintable(recs, number)
	}
	view, err := saleView(r, rec)
	if err != nil {
		return err
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	paid := books.NewMoney(decimal.Zero)
	var owedVATPLN *books.Money
	if sale, ok := (invoiceBooks{state.ledger}).Sale(number, view.KSeF.Number); ok {
		paid = sale.Paid
		if view.VATPayableInPLN {
			owed := sale.OwedVATPLN
			owedVATPLN = &owed
		}
	}
	issuer, err := issuerName(r, state)
	if err != nil {
		return err
	}
	html, err := fa3.RenderHTML(view.WithBooks(issuer, paid, owedVATPLN))
	if err != nil {
		return err
	}
	if o.output == "" {
		_, err := s.out.Write(html)
		return err
	}
	if err := os.WriteFile(o.output, html, 0o644); err != nil {
		return i18n.Errorf("write %s: %w", o.output, err)
	}
	cli.FprintSuccess(s.errOut, i18n.Sprintf("The %s copy of invoice %s written to %s; open it in a browser and print it to PDF", view.KSeF.Status, number, o.output))
	return nil
}

// saleView is the client copy of rec: from its XML and KSeF journal once
// sent, else from its draft, as a draft
func saleView(r *repo.Repo, rec invoices.SaleRecord) (fa3.InvoiceView, error) {
	name := books.FileStem(rec.Number()) + ".xml"
	journal, err := saleJournal(r, rec)
	if err != nil {
		return fa3.InvoiceView{}, err
	}
	if journal == nil {
		xml, err := fa3.Build(rec.Draft, faNow(), fa3.SystemInfoPrefix+" "+version)
		if err != nil {
			return fa3.InvoiceView{}, err
		}
		return fa3.View(xml, name, nil, fa3.ViewAllowDraft)
	}
	xml, err := r.ReadFile(books.DocumentPath(rec.Year(), rec.Number(), ".xml"))
	if err != nil {
		return fa3.InvoiceView{}, i18n.Errorf("read the XML of invoice %s: %w", rec.Number(), err)
	}
	return fa3.View(xml, name, journal, fa3.ViewAllowDraft)
}

// issuerName is the name under the issuer's signature: the profile's, else
// the name in the jpk block of the settings, else the seller
func issuerName(r *repo.Repo, state *booksState) (string, error) {
	p, err := invoices.LoadProfile(r.FS())
	if err != nil {
		return "", err
	}
	if p.Issuer != "" {
		return p.Issuer, nil
	}
	if st := state.inputs.Settings; st != nil && st.JPK != nil && st.JPK.FirstName != "" {
		return strings.TrimSpace(st.JPK.FirstName + " " + st.JPK.Surname), nil
	}
	return p.Seller.Name, nil
}

// notPrintable explains why number has no copy to print
func notPrintable(recs invoices.Records, number string) error {
	for _, k := range recs.KSeFSales {
		if k.Number == number {
			return i18n.Errorf("invoice %s was issued elsewhere; print it there", number)
		}
	}
	for _, p := range recs.Purchases {
		if p.Number == number || p.ID() == number {
			return i18n.Errorf("%s is a purchase; aga prints the invoices it issues", number)
		}
	}
	return i18n.Errorf("there is no invoice %s that aga issues; see invoice list", number)
}
