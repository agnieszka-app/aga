package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/ksef"
	"github.com/agnieszka-app/aga/internal/types"

	"github.com/shopspring/decimal"
	"github.com/spf13/cobra"
)

// ksefListOptions holds the flags of ksef list
type ksefListOptions struct {
	fromDate string
	toDate   string
	format   string
	mock     bool
}

func newKSeFListCmd() *cobra.Command {
	o := &ksefListOptions{}
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List the invoices issued to you in KSeF",
		Long: `Ask KSeF for the invoices issued to your NIP (as the buyer) by issue date, the
current month so far unless --from and --to say otherwise, and list them.
Nothing is stored: every run asks KSeF again. The KSeF token needs the
permission to read invoices.`,
		Example: `  aga ksef list
  aga ksef list --from 2026-09-01 --to 2026-09-30
  aga ksef list --format json
  aga ksef list --mock`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			format, err := parseOutputFormat(o.format)
			if err != nil {
				return err
			}
			return o.run(cmd.Context(), format, types.Today(), stdStreams())
		},
	}
	o.bindFlags(cmd)
	return cmd
}

func init() {
	ksefCmd.AddCommand(newKSeFListCmd())
}

func (o *ksefListOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.fromDate, "from", "", "Start date (YYYY-MM-DD, default: first day of current month)")
	cmd.Flags().StringVar(&o.toDate, "to", "", "End date (YYYY-MM-DD, default: today)")
	cmd.Flags().StringVarP(&o.format, "format", "f", "table", "Output format (table/json/csv)")
	cmd.Flags().BoolVar(&o.mock, "mock", false, "Use mock data for testing (no KSeF connection)")
}

// run lists the invoices KSeF has for the range in the given (already
// validated) format; progress goes to errOut, so json and csv stay clean
func (o *ksefListOptions) run(ctx context.Context, format string, now time.Time, s ioStreams) error {
	from, to, err := o.dateRange(now)
	if err != nil {
		return err
	}
	var invoices []*types.KSeFInvoice
	if o.mock {
		invoices, err = fetchMockInvoices(ctx, now, from, to, s.errOut)
	} else {
		invoices, err = fetchKSeFInvoices(ctx, from, to, s.errOut)
	}
	if err != nil {
		return err
	}

	switch format {
	case formatJSON:
		if err := cli.FprintJSON(s.out, nonNil(invoices)); err != nil {
			return i18n.Errorf("failed to output JSON: %w", err)
		}
	case formatCSV:
		if err := printKSeFInvoicesCSV(s.out, invoices); err != nil {
			return i18n.Errorf("failed to output CSV: %w", err)
		}
	default:
		printKSeFInvoicesTable(s.out, invoices, from, to)
	}
	return nil
}

// dateRange parses --from and --to, defaulting to the current month so far
func (o *ksefListOptions) dateRange(now time.Time) (from, to time.Time, err error) {
	from, to = defaultListRange(now)
	if o.fromDate != "" {
		from, err = time.Parse("2006-01-02", o.fromDate)
		if err != nil {
			return time.Time{}, time.Time{}, i18n.Errorf("invalid from date: %w", err)
		}
	}
	if o.toDate != "" {
		to, err = time.Parse("2006-01-02", o.toDate)
		if err != nil {
			return time.Time{}, time.Time{}, i18n.Errorf("invalid to date: %w", err)
		}
	}
	return from, to, nil
}

// defaultListRange returns the range ksef list uses without --from/--to: the
// first day of now's month through today, as calendar dates
func defaultListRange(now time.Time) (from, to time.Time) {
	today := types.StartOfDay(now)
	return time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC), today
}

func fetchMockInvoices(ctx context.Context, now, from, to time.Time, out io.Writer) ([]*types.KSeFInvoice, error) {
	cli.FprintWarning(out, i18n.T("Using mock data (--mock flag)"))
	invoices, err := ksef.NewMockClient(now).GetInvoices(ctx, from, to)
	if err != nil {
		return nil, i18n.Errorf("failed to get mock invoices: %w", err)
	}
	return invoices, nil
}

// fetchKSeFInvoices queries KSeF 2.0 for the invoices issued to the
// configured NIP in the range
func fetchKSeFInvoices(ctx context.Context, from, to time.Time, out io.Writer) ([]*types.KSeFInvoice, error) {
	api, err := purchasesAPI(out)
	if err != nil {
		i18n.Fprintf(out, "Or use --mock flag for testing:\n")
		fmt.Fprintf(out, "  aga ksef list --mock\n")
		return nil, err
	}
	i18n.Fprintf(out, "📋 Querying invoices...\n")
	invoices, err := api.GetInvoices(ctx, from, to)
	if err != nil {
		return nil, i18n.Errorf("failed to fetch invoices: %w", err)
	}
	return invoices, nil
}

// purchasesAPI connects to KSeF with the credentials of the books aga finds
// to read the invoices issued to them; without credentials it says how to
// store them
func purchasesAPI(out io.Writer) (*ksef.API, error) {
	r, err := openBooks()
	if err != nil {
		return nil, err
	}
	i18n.Fprintf(out, "🔐 Connecting to KSeF API...\n")
	creds, err := booksKSeF(r)
	if err != nil {
		if errors.Is(err, ksef.ErrNoCredentials) {
			fmt.Fprintln(out)
			i18n.Fprintf(out, "Configure KSeF credentials first:\n")
			fmt.Fprintf(out, "  aga ksef config --token %s\n", i18n.T("<token>"))
			fmt.Fprintln(out)
		}
		return nil, i18n.Errorf("failed to load credentials: %w", err)
	}
	env, err := ksef.ParseEnvironment(creds.Environment)
	if err != nil {
		return nil, err
	}
	auth, err := ksefAuthenticator(out, creds, time.Now(), ksefReadOnly(r))
	if err != nil {
		return nil, err
	}
	i18n.Fprintf(out, "Environment: %s\n", env)
	i18n.Fprintf(out, "NIP: %s\n", creds.NIP)
	fmt.Fprintln(out)
	return newKSeFAPI(env, auth), nil
}

func printKSeFInvoicesCSV(out io.Writer, invoices []*types.KSeFInvoice) error {
	headers := []string{
		"KSeF Reference", "Invoice Number", "Issue Date", "Seller NIP", "Seller Name",
		"Buyer NIP", "Net", "VAT", "Gross", "Type",
	}
	var rows [][]string
	for _, inv := range invoices {
		rows = append(rows, []string{
			inv.KSeFReferenceNumber,
			inv.InvoiceNumber,
			inv.IssueDate.Format("2006-01-02"),
			inv.SellerNIP,
			inv.SellerName,
			inv.BuyerNIP,
			inv.NetAmount.StringFixed(2),
			inv.VATAmount.StringFixed(2),
			inv.GrossAmount.StringFixed(2),
			inv.InvoiceType,
		})
	}
	return cli.FprintCSV(out, headers, rows)
}

func printKSeFInvoicesTable(out io.Writer, invoices []*types.KSeFInvoice, from, to time.Time) {
	if len(invoices) == 0 {
		i18n.Fprintf(out, "No invoices issued to you in KSeF from %s to %s\n", from.Format(time.DateOnly), to.Format(time.DateOnly))
		return
	}

	fmt.Fprint(out, i18n.N("KSeF Invoices (%d total)\n\n", len(invoices), len(invoices)))

	headers := []string{i18n.T("KSeF Reference"), i18n.T("Invoice #"), i18n.T("Issue Date"), i18n.T("Seller"), i18n.T("Buyer"), i18n.T("Gross Amount")}
	var rows [][]string

	totals := map[string]decimal.Decimal{}
	var currencies []string
	for _, inv := range invoices {
		rows = append(rows, []string{
			inv.KSeFReferenceNumber,
			inv.InvoiceNumber,
			inv.IssueDate.Format("2006-01-02"),
			shortName(inv.SellerName),
			shortName(inv.BuyerName),
			money(inv.GrossAmount, inv.Currency),
		})

		if _, seen := totals[inv.Currency]; !seen {
			currencies = append(currencies, inv.Currency)
		}
		totals[inv.Currency] = totals[inv.Currency].Add(inv.GrossAmount)
	}

	fprintTable(out, headers, rows)

	parts := make([]string, len(currencies))
	for i, c := range currencies {
		parts[i] = money(totals[c], c)
	}
	fmt.Fprintln(out)
	p := cli.PainterFor(out)
	fprintLabeled(out, p, i18n.Sprintf("Total Gross: %s\n", p.Strong(strings.Join(parts, ", "))))
}

// money is an amount in the invoice's currency
func money(amount decimal.Decimal, currency string) string {
	return amount.StringFixed(2) + " " + currency
}

// shortName fits a company name into the table column. It truncates by runes,
// so Polish names such as "Spółdzielnia" are never cut mid-character.
func shortName(name string) string {
	const limit = 25
	if utf8.RuneCountInString(name) <= limit {
		return name
	}
	return string([]rune(name)[:limit-3]) + "..."
}
