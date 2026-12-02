package cmd

import (
	"context"
	"fmt"
	"io"

	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/types"

	"github.com/spf13/cobra"
)

// ksefShowOptions holds the flags of ksef show
type ksefShowOptions struct {
	json bool
}

func newKSeFShowCmd() *cobra.Command {
	o := &ksefShowOptions{}
	cmd := &cobra.Command{
		Use:     "show <ksef-number>",
		Aliases: []string{"get"},
		Short:   "Show an invoice issued to you in KSeF",
		Long: `Show what KSeF keeps about an invoice issued to your NIP (as the buyer), found
by its KSeF number. Nothing is stored: every run asks KSeF again.`,
		Example: `  aga ksef show 9876543210-20260915-0000000000AB-01
  aga ksef show 9876543210-20260915-0000000000AB-01 --json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return o.run(cmd.Context(), args[0], stdStreams())
		},
	}
	o.bindFlags(cmd)
	return cmd
}

func init() {
	ksefCmd.AddCommand(newKSeFShowCmd())
}

func (o *ksefShowOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().BoolVarP(&o.json, "json", "j", false, "Output in JSON format")
}

// run finds the invoice in KSeF; progress goes to errOut, so --json stays
// clean
func (o *ksefShowOptions) run(ctx context.Context, number string, s ioStreams) error {
	api, err := purchasesAPI(s.errOut)
	if err != nil {
		return err
	}
	invoice, ok, err := api.FindPurchase(ctx, number)
	if err != nil {
		return i18n.Errorf("failed to get KSeF invoice: %w", err)
	}
	if !ok {
		return i18n.Errorf("%s is not among the invoices issued to you in KSeF", number)
	}

	if o.json {
		if err := cli.FprintJSON(s.out, invoice); err != nil {
			return i18n.Errorf("failed to output JSON: %w", err)
		}
		return nil
	}

	printKSeFInvoice(s.out, invoice)
	return nil
}

func printKSeFInvoice(out io.Writer, invoice *types.KSeFInvoice) {
	p := cli.PainterFor(out)
	fmt.Fprintln(out, p.Title("╔══════════════════════════════════════════════════════════╗"))
	i18n.Fprintf(out, "║  KSeF INVOICE\n")
	fmt.Fprintln(out, p.Title("╚══════════════════════════════════════════════════════════╝"))
	fmt.Fprintln(out)

	var head cli.Fields
	head.Add(i18n.T("KSeF Reference"), invoice.KSeFReferenceNumber)
	head.Add(i18n.T("Invoice Number"), invoice.InvoiceNumber)
	head.Add(i18n.T("Type"), invoice.InvoiceType)
	head.Add(i18n.T("Issue Date"), invoice.IssueDate.Format("2006-01-02"))
	head.Fprint(out, "")
	fmt.Fprintln(out)

	// Seller
	fmt.Fprintln(out, p.Title(i18n.T("SELLER (Sprzedawca):")))
	fmt.Fprintf(out, "  %s\n", invoice.SellerName)
	i18n.Fprintf(out, "  NIP: %s\n", invoice.SellerNIP)
	fmt.Fprintln(out)

	// Buyer
	fmt.Fprintln(out, p.Title(i18n.T("BUYER (Nabywca):")))
	fmt.Fprintf(out, "  %s\n", invoice.BuyerName)
	i18n.Fprintf(out, "  NIP: %s\n", invoice.BuyerNIP)
	fmt.Fprintln(out)

	// Summary
	fmt.Fprintln(out, p.Title(i18n.T("SUMMARY (Podsumowanie):")))
	var totals, gross cli.Fields
	totals.Add(i18n.T("Net Amount"), money(invoice.NetAmount, invoice.Currency))
	totals.Add(i18n.T("VAT Amount"), money(invoice.VATAmount, invoice.Currency))
	gross.Add(i18n.T("Gross Amount"), p.Strong(money(invoice.GrossAmount, invoice.Currency)))
	cli.Align(&totals, &gross)
	totals.Fprint(out, "  ")
	fmt.Fprintln(out, "  "+p.Title("─────────────────────────────"))
	gross.Fprint(out, "  ")
	fmt.Fprintln(out)
}
