package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/spf13/cobra"
)

// faDraftOptions holds the flags of fa draft
type faDraftOptions struct {
	from      string
	number    string
	issueDate string
	period    string
	dueDate   string
	output    string

	issue books.Date
	month books.Month
	due   books.Date
}

func newFaDraftCmd() *cobra.Command {
	o := &faDraftOptions{}
	cmd := &cobra.Command{
		Use:   "draft",
		Short: "Clone an invoice into a new draft",
		Long: `Write a new invoice-draft/v1 (schemas/invoice-draft.v1.json) from an earlier
draft or FA(3) invoice: the same seller, buyer, items and bank account, with the
number, issue date, service period and due date you give.
The draft is not marked "metoda kasowa" (cash_accounting false), even when the
source was: the cash method does not cover services taxed in the buyer's
country (art. 28b).

The source can be a draft JSON or an FA(3) XML, also one issued by another
program; elements of the XML a draft does not use are listed and skipped. The
service period is the whole month of --period. Without --due-date the due date
keeps the source's gap between issue date and due date.

Edit the JSON when the items change, then write the XML with fa xml. An
invoice to a Polish business is not drafted here: make it with invoice new.`,
		Example: `  aga fa draft --from fv-2026-09.xml --number FV/2026/10/001 \
    --issue-date 2026-10-31 --period 2026-10 -o fv-2026-10.json

  aga fa draft --from fv-2026-10.json --number FV/2026/11/001 \
    --issue-date 2026-11-30 --period 2026-11 --due-date 2026-12-14 -o fv-2026-11.json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := o.parse(); err != nil {
				return err
			}
			return o.run(stdStreams())
		},
	}
	o.bindFlags(cmd)
	return cmd
}

func init() {
	faCmd.AddCommand(newFaDraftCmd())
}

func (o *faDraftOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.from, "from", "", "Draft JSON or FA(3) XML to clone (required)")
	cmd.Flags().StringVar(&o.number, "number", "", "Number of the new invoice (required)")
	cmd.Flags().StringVar(&o.issueDate, "issue-date", "", "Issue date, YYYY-MM-DD (required)")
	cmd.Flags().StringVar(&o.period, "period", "", "Month of the services, YYYY-MM (required)")
	cmd.Flags().StringVar(&o.dueDate, "due-date", "", "Payment due date, YYYY-MM-DD (default: the source's payment term)")
	cmd.Flags().StringVarP(&o.output, "output", "o", "", "File to write the draft to (default: stdout); never overwritten")
}

func (o *faDraftOptions) parse() error {
	for _, req := range []struct{ name, value string }{
		{"--from", o.from}, {"--number", o.number}, {"--issue-date", o.issueDate}, {"--period", o.period},
	} {
		if strings.TrimSpace(req.value) == "" {
			return i18n.NewError("%s is required", req.name)
		}
	}
	var err error
	if o.issue, err = books.ParseDate(o.issueDate); err != nil {
		return i18n.Wrap(err, "--issue-date: %v", err)
	}
	if o.month, err = books.ParseMonth(o.period); err != nil {
		return i18n.Wrap(err, "--period: %v", err)
	}
	if o.dueDate != "" {
		if o.due, err = books.ParseDate(o.dueDate); err != nil {
			return i18n.Wrap(err, "--due-date: %v", err)
		}
	}
	return nil
}

func (o *faDraftOptions) run(s ioStreams) error {
	data, err := os.ReadFile(o.from)
	if err == nil {
		data, err = jsonText(data)
	}
	if err != nil {
		return i18n.Errorf("read %s: %w", o.from, err)
	}
	src, skipped, err := readDraftSource(data)
	if err != nil {
		return err
	}
	if src.PolishBuyer() {
		return i18n.NewError("%s is an invoice to a Polish buyer: make its draft with aga invoice new --client <client>, which takes its VAT and \"metoda kasowa\" from the books; fa draft makes drafts of invoices to EU businesses", o.from)
	}
	for _, path := range skipped {
		cli.FprintWarning(s.errOut, i18n.Sprintf("skipped from %s: %s", o.from, path))
	}

	d := src
	// the cash method (art. 21) covers transactions taxed in Poland; these
	// services are taxed in the buyer's country (art. 28b), so a new invoice
	// does not carry "metoda kasowa" even when its source did
	cash := false
	if src.CashAccounting != nil && *src.CashAccounting {
		cli.FprintWarning(s.errOut, i18n.Sprintf("%s is marked \"metoda kasowa\" (P_16); the draft is not: the cash method does not cover services taxed in the buyer's country (art. 28b). Set cash_accounting to true by hand if your accountant says otherwise", o.from))
	}
	d.CashAccounting = &cash
	d.Number = strings.TrimSpace(o.number)
	d.IssueDate = o.issue
	d.ServicePeriod = books.Period{From: o.month.FirstDay(), To: o.month.LastDay()}
	switch {
	case !o.due.IsZero():
		d.Payment.DueDate = o.due
	case !src.Payment.DueDate.IsZero() && !src.IssueDate.IsZero():
		gap := int(src.Payment.DueDate.Time().Sub(src.IssueDate.Time()).Hours() / 24)
		d.Payment.DueDate = o.issue.AddDays(gap)
	default:
		return i18n.NewError("%s has no payment due date to keep; add --due-date", o.from)
	}
	if probs := d.Validate(); len(probs) > 0 {
		return problemsError(probs)
	}

	out, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	out = append(out, '\n')
	if o.output == "" {
		return cli.FwriteJSON(s.out, out)
	}
	if err := writeNewFile(o.output, out); err != nil {
		return err
	}
	cli.FprintSuccess(s.errOut, i18n.Sprintf("Draft %s written to %s", d.Number, o.output))
	return nil
}

// readDraftSource reads a draft JSON or, for content starting with "<", an
// FA(3) XML; skipped lists what the XML had that a draft does not use
func readDraftSource(data []byte) (fa3.Draft, []string, error) {
	if bytes.HasPrefix(bytes.TrimSpace(data), []byte("<")) {
		return fa3.ToDraft(data)
	}
	d, err := fa3.DecodeDraft(data)
	return d, nil, err
}
