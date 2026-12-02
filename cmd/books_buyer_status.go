package cmd

import (
	"context"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/whitelist"

	"github.com/spf13/cobra"
)

// booksBuyerStatusOptions holds the argument of books buyer-status
type booksBuyerStatusOptions struct {
	invoice string
}

func newBooksBuyerStatusCmd() *cobra.Command {
	o := &booksBuyerStatusOptions{}
	cmd := &cobra.Command{
		Use:   "buyer-status <invoice-number>",
		Short: "Record a Polish buyer's VAT status for the day its services ended",
		Long: `Ask the MF white list (wykaz podatników VAT) about the buyer of a sale to a
Polish business, for the day its services ended, and record the answer in the
books (inputs/sales/<year>/<number>.buyer-status.json).

Under the cash method (metoda kasowa) the VAT of such a sale is due as it is
paid; for a buyer that is not an active VAT payer (czynny podatnik VAT), the
VAT still unpaid on day 180 after the services end is due then (art. 21 ust. 1
pkt 2). Until a status is recorded aga treats the buyer as not active, the
side of the earlier tax. invoice issue records the status itself when the
services have ended by the day it sends the invoice; this command records it
for an invoice issued before, imported, or whose lookup the register did not
answer.

A sale with a status already recorded, a sale taxed in the buyer's country and
services that have not ended yet are refused. A lookup the register does not
answer writes nothing: run the command again later.`,
		Example: `  aga books buyer-status FV/2026/10/007`,
		Args:    cobra.ExactArgs(1),
	}
	cmd.RunE = func(c *cobra.Command, args []string) error {
		o.invoice = args[0]
		return runOnBooks(o.run)(c, args)
	}
	return cmd
}

func init() {
	booksCmd.AddCommand(newBooksBuyerStatusCmd())
}

func (o *booksBuyerStatusOptions) run(ctx context.Context, r *repo.Repo, s ioStreams) error {
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	sale, ok := state.findSale(o.invoice)
	if !ok {
		return i18n.Errorf("invoice %s is not in the books", o.invoice)
	}
	inv := sale.Invoice
	end := inv.ServicePeriod.To
	path := books.BuyerStatusPath(end.Time().Year(), inv.Number)
	switch today := booksToday(); {
	case !inv.PolishVAT():
		return i18n.Errorf("invoice %s is taxed in the buyer's country: the VAT status of its buyer does not change its VAT", inv.Number)
	case r.Exists(path):
		return i18n.Errorf("the books hold the VAT status of the buyer of %s already (%s)", inv.Number, path)
	case end.After(today):
		return i18n.Errorf("the services of %s end on %s: ask then, as the register answers about no day ahead", inv.Number, end)
	}

	res, err := whitelist.NewClient().Search(ctx, inv.Buyer.NIP, end)
	if err != nil {
		return i18n.Errorf("%v; nothing is written: run the command again later", i18n.Localize(err))
	}
	status := books.BuyerStatus{Schema: books.SchemaBuyerStatus, Invoice: inv.Number, NIP: res.NIP, ForDate: end,
		AskedOn: res.AskedOn, Status: string(res.State), RequestID: res.RequestID}
	err = recordBooksChange(ctx, r, s, booksChange{
		subject: commitf("buyer-status %s", inv.Number),
		write:   func() error { return writeDocument(r, path, status, status.Validate()) },
	})
	if err != nil {
		return err
	}

	var f cli.Fields
	f.Add(i18n.T("Invoice"), inv.Number)
	f.Add(i18n.T("Buyer"), inv.Buyer.Name+" (NIP "+inv.Buyer.NIP+")")
	f.Add(i18n.T("Status"), i18n.Sprintf("%s on %s (request %s)", status.Status, end, status.RequestID))
	f.Fprint(s.out, "")
	switch {
	case !state.ledger.VATCash(end.Month()):
		fprintProse(s.out, i18n.Sprintf("%s is on accrual: its VAT is due when the services end, whatever the status; the books keep it and need it only under the cash method.\n", inv.Number))
	case res.State == whitelist.StateActive:
		fprintProse(s.out, i18n.Sprintf("An active VAT payer: under the cash method the VAT of %s is due as it is paid, with no limit of 180 days.\n", inv.Number))
	default:
		fprintProse(s.out, i18n.Sprintf("Not an active VAT payer: under the cash method the VAT of %s still unpaid on %s, day 180, is due then (art. 21 ust. 1 pkt 2).\n", inv.Number, end.AddDays(179)))
	}
	return nil
}
