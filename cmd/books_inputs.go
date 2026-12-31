package cmd

import (
	"context"
	"slices"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
	"github.com/spf13/cobra"
)

// runOnBooks opens the books and runs fn, the shared RunE body of the input
// commands
func runOnBooks(fn func(ctx context.Context, r *repo.Repo, s ioStreams) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		r, err := openBooks()
		if err != nil {
			return err
		}
		return fn(cmd.Context(), r, stdStreams())
	}
}

// --- books set-ksef ---

// booksSetKSeFOptions holds the arguments and flags of books set-ksef
type booksSetKSeFOptions struct {
	invoice    string
	ksefNumber string
	reason     string
}

func newBooksSetKSeFCmd() *cobra.Command {
	o := &booksSetKSeFOptions{}
	cmd := &cobra.Command{
		Use:     "set-ksef <invoice-number> <ksef-number>",
		Short:   "Record the KSeF number of an imported invoice",
		Example: `  aga books set-ksef FV/2026/09/001 5555555555-20261006-0A1B2C3D4E5F-01`,
		Args:    cobra.ExactArgs(2),
	}
	cmd.RunE = func(c *cobra.Command, args []string) error {
		o.invoice, o.ksefNumber = args[0], args[1]
		return runOnBooks(o.run)(c, args)
	}
	o.bindFlags(cmd)
	return cmd
}

func (o *booksSetKSeFOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.reason, "reason", "", "Why an already recorded number is replaced (required then)")
}

func (o *booksSetKSeFOptions) run(ctx context.Context, r *repo.Repo, s ioStreams) error {
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	sale, ok := state.findSale(o.invoice)
	if !ok {
		return i18n.Errorf("invoice %s is not in the books", o.invoice)
	}
	if r.Exists(books.DocumentPath(sale.Invoice.ServicePeriod.To.Time().Year(), o.invoice, ".ksef.json")) {
		return i18n.Errorf("invoice %s was issued through KSeF: its KSeF number comes from its KSeF record", o.invoice)
	}
	if bookedFromXML(sale.Invoice) {
		return i18n.Errorf("invoice %s was booked from its KSeF XML: its KSeF number comes from the record of invoice fetch", o.invoice)
	}
	for _, k := range state.inputs.KSeF {
		if k.Invoice == o.invoice {
			if k.KSeFNumber == o.ksefNumber {
				i18n.Fprintf(s.out, "%s already has KSeF number %s\n", o.invoice, o.ksefNumber)
				return nil
			}
			if strings.TrimSpace(o.reason) == "" {
				return i18n.Errorf("%s already has KSeF number %s; to replace it add --reason", o.invoice, k.KSeFNumber)
			}
		}
	}

	doc := books.KSeFNumber{Schema: books.SchemaKSeFNumber, Invoice: o.invoice, KSeFNumber: o.ksefNumber, RecordedOn: booksToday()}
	return recordBooksChange(ctx, r, s, booksChange{
		subject: commitf("set-ksef %s %s", o.invoice, o.ksefNumber),
		reason:  o.reason,
		write:   func() error { return writeDocument(r, books.KSeFPath(o.invoice), doc, doc.Validate()) },
	})
}

// --- books set-entered ---

// booksSetEnteredOptions holds the arguments of books set-entered
type booksSetEnteredOptions struct {
	invoice string
	date    string
}

func newBooksSetEnteredCmd() *cobra.Command {
	o := &booksSetEnteredOptions{}
	cmd := &cobra.Command{
		Use:   "set-entered <invoice-number> <YYYY-MM-DD>",
		Short: "Record when an imported invoice entered your revenue register",
		Long: `Record the date an invoice entered your revenue register (data wpisu) when you
kept the register before aga and imported the invoice later. The register and
JPK_EWP show it instead of the import date, also for closed months: the entry
date is no filed figure.`,
		Example: `  aga books set-entered FV/2026/03/001 2026-04-15`,
		Args:    cobra.ExactArgs(2),
	}
	cmd.RunE = func(c *cobra.Command, args []string) error {
		o.invoice, o.date = args[0], args[1]
		return runOnBooks(o.run)(c, args)
	}
	return cmd
}

func (o *booksSetEnteredOptions) run(ctx context.Context, r *repo.Repo, s ioStreams) error {
	d, err := books.ParseDate(o.date)
	if err != nil {
		return err
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	sale, ok := state.findSale(o.invoice)
	if !ok {
		return i18n.Errorf("invoice %s is not in the books", o.invoice)
	}
	meta := sale.Meta
	if meta.EnteredOn != nil && *meta.EnteredOn == d {
		i18n.Fprintf(s.out, "%s already entered the register on %s\n", o.invoice, d)
		return nil
	}
	if state.isCash(o.invoice) {
		return i18n.Errorf("invoice %s uses kasowy PIT: its register lines are entered on their payment dates", o.invoice)
	}
	if err := books.CheckEnteredOn(sale.Invoice, meta.ImportedOn, d); err != nil {
		return err
	}
	meta.EnteredOn = &d
	path := books.SaleMetaPath(sale.Invoice.ServicePeriod.To.Time().Year(), o.invoice)
	err = recordBooksChange(ctx, r, s, booksChange{
		subject: commitf("set-entered %s %s", o.invoice, d),
		write:   func() error { return writeDocument(r, path, meta, meta.Validate()) },
	})
	if err != nil {
		return err
	}
	if state.hasInvoiceLine(sale.Invoice) {
		writeLateEntryWarning(s.out, sale.Invoice, d, false)
	}
	return nil
}

// --- books set-rate ---

// booksSetRateOptions holds the arguments and flags of books set-rate
type booksSetRateOptions struct {
	invoice string
	rate    string
	item    int
	reason  string
}

func newBooksSetRateCmd() *cobra.Command {
	o := &booksSetRateOptions{}
	cmd := &cobra.Command{
		Use:   "set-rate <invoice-number>",
		Short: "Change the ryczałt rate of an imported invoice or one of its items",
		Long: `Change the ryczałt rate of every item of an imported sale invoice, or with
--item of one item (items are numbered from 1). The rates are kept in the rate
record next to the invoice; a rate set for the whole invoice replaces the rates
set for single items before.

Changing the rate of an invoice in a closed month is a correction of that month.`,
		Example: `  aga books set-rate FV/2026/09/001 --rate 8.5 --reason "rental of equipment"
  aga books set-rate FV/2026/09/001 --item 2 --rate 8.5 --reason "item 2 is rental"`,
		Args: cobra.ExactArgs(1),
	}
	cmd.RunE = func(c *cobra.Command, args []string) error {
		o.invoice = args[0]
		return runOnBooks(o.run)(c, args)
	}
	o.bindFlags(cmd)
	return cmd
}

func (o *booksSetRateOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.rate, "rate", "", "Ryczałt rate in percent (required)")
	cmd.Flags().IntVar(&o.item, "item", 0, "Item number, from 1 (default: every item)")
	cmd.Flags().StringVar(&o.reason, "reason", "", "Why the rate changes (required)")
}

func (o *booksSetRateOptions) run(ctx context.Context, r *repo.Repo, s ioStreams) error {
	if o.rate == "" {
		return i18n.Errorf("--rate is required")
	}
	rate, err := books.ParseRatePercent(o.rate)
	if err != nil {
		return err
	}
	if strings.TrimSpace(o.reason) == "" {
		return i18n.Errorf("--reason is required")
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	sale, ok := state.findSale(o.invoice)
	if !ok {
		return i18n.Errorf("invoice %s is not in the books", o.invoice)
	}
	current, _ := state.ledger.ItemRates(o.invoice)
	if o.item < 0 || o.item > len(current) {
		return i18n.Errorf("invoice %s has no item %d (items are numbered 1 to %d)", o.invoice, o.item, len(current))
	}

	doc := books.SaleRates{Schema: books.SchemaSaleRates, Invoice: o.invoice, Reason: o.reason}
	if sale.Rates != nil {
		doc.PITMethod = sale.Rates.PITMethod
	}
	changed := false
	for i, it := range current {
		if o.item == 0 || o.item == i+1 {
			source := books.RateSourceInvoice
			if o.item != 0 {
				source = books.RateSourceItem
			}
			changed = changed || !it.Rate.Equal(rate.Decimal) || it.Source != source
			it.Rate, it.Source = rate, source
		}
		doc.Items = append(doc.Items, it)
	}
	if !changed && sale.Rates != nil {
		i18n.Fprintf(s.out, "%s already has these rates\n", o.invoice)
		return nil
	}

	subject := commitf("set-rate %s %s%%", o.invoice, rate.Shift(2).String())
	if o.item != 0 {
		subject = commitf("set-rate %s item %d %s%%", o.invoice, o.item, rate.Shift(2).String())
	}
	path := books.SaleRatesPath(sale.Invoice.ServicePeriod.To.Time().Year(), o.invoice)
	return recordBooksChange(ctx, r, s, booksChange{
		subject: subject,
		reason:  o.reason,
		write:   func() error { return writeDocument(r, path, doc, doc.Validate()) },
	})
}

// --- books pay ---

// booksPayOptions holds the arguments and flags of books pay
type booksPayOptions struct {
	invoice  string
	date     string
	amount   string
	currency string
	sale     bool
	purchase bool
	supplier string
	// noFX records the payment without an exchange difference, for reason
	noFX   bool
	reason string
	// vatPLN is a payment of a Polish invoice in another currency's VAT in
	// PLN, in place of amount
	vatPLN string
}

func newBooksPayCmd() *cobra.Command {
	o := &booksPayOptions{}
	cmd := &cobra.Command{
		Use:   "pay <invoice-number>",
		Short: "Record a payment for a sale or a purchase invoice",
		Long: `Record a payment for an invoice, in the invoice currency: money received for a
sale, or paid for a purchase.

For a sale in a foreign currency the payment gives the exchange difference
(różnice kursowe) in the month it arrives, stored with the payment once its
rate is fetched; --no-fx-difference --reason records it without one. The VAT
of a sale to a business in another EU country stays in the month the service
was completed. A sale to a Polish business is paid gross, in its currency:
under the cash method each payment is the VAT tax point of its share of the
gross; on accrual so is a payment that arrives in a month before the service
ends. A payment before its invoice was issued is booked when it came after the
service ended or in the month it ends; one in an earlier month is an advance,
which aga does not book yet. For a purchase paid before its service ends, the
payment date is the VAT tax point of the amount paid.

A Polish invoice in another currency than PLN may have its VAT paid in PLN:
--vat-pln records such a payment, in place of --amount, up to the VAT in PLN
still unpaid. It pays its share of the gross as any payment does, and is no
revenue and has no exchange difference. Under the cash method a payment before
such an invoice was issued is not booked: the invoice's one rate cannot hold
it.

The number is looked up in sales and purchases. When both have it, add --sale
or --purchase; when two suppliers used it, add --supplier. A purchase whose
document lists its payments cannot be paid here. For a Polish invoice, a sale
or a purchase, the amount is gross; for a purchase it matters under the cash
method, when VAT is deducted as paid.

A payment recorded wrong is taken out with aga books unpay, then recorded
again.`,
		Example: `  aga books pay FV/2026/09/001 --date 2026-10-14 --amount 5000
  aga books pay FV/2026/10/008 --date 2026-11-12 --vat-pln 979.04
  aga books pay IE-5501 --purchase --supplier "Cloud Ireland Ltd" --date 2026-10-05 --amount 20`,
		Args: cobra.ExactArgs(1),
	}
	cmd.RunE = func(c *cobra.Command, args []string) error {
		o.invoice = args[0]
		return runOnBooks(o.run)(c, args)
	}
	o.bindFlags(cmd)
	return cmd
}

func (o *booksPayOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.date, "date", "", "Date the money arrived (YYYY-MM-DD)")
	cmd.MarkFlagRequired("date")
	cmd.Flags().StringVar(&o.amount, "amount", "", "Amount received, in the invoice currency")
	cmd.Flags().StringVar(&o.vatPLN, "vat-pln", "", "VAT in PLN received for a Polish invoice in another currency, in place of --amount")
	cmd.Flags().StringVar(&o.currency, "currency", "", "Currency (default: the invoice currency)")
	cmd.Flags().BoolVar(&o.sale, "sale", false, "The number is a sale invoice (when a purchase has it too)")
	cmd.Flags().BoolVar(&o.purchase, "purchase", false, "The number is a purchase (when a sale invoice has it too)")
	cmd.Flags().StringVar(&o.supplier, "supplier", "", "Supplier of the purchase (when several suppliers used the number)")
	cmd.Flags().BoolVar(&o.noFX, "no-fx-difference", false, "Book no exchange difference for this payment (with --reason)")
	cmd.Flags().StringVar(&o.reason, "reason", "", "Why the payment has no exchange difference (stored with it and in the git log)")
	cmd.MarkFlagsMutuallyExclusive("sale", "purchase")
	cmd.MarkFlagsMutuallyExclusive("sale", "supplier")
	cmd.MarkFlagsRequiredTogether("no-fx-difference", "reason")
	cmd.MarkFlagsOneRequired("amount", "vat-pln")
	cmd.MarkFlagsMutuallyExclusive("amount", "vat-pln")
	cmd.MarkFlagsMutuallyExclusive("vat-pln", "no-fx-difference")
	cmd.MarkFlagsMutuallyExclusive("vat-pln", "purchase")
}

func (o *booksPayOptions) run(ctx context.Context, r *repo.Repo, s ioStreams) error {
	if o.noFX != (strings.TrimSpace(o.reason) != "") {
		return i18n.Errorf("--no-fx-difference and --reason go together")
	}
	switch {
	case (o.amount == "") == (o.vatPLN == ""):
		return i18n.Errorf("give one of --amount and --vat-pln")
	case o.vatPLN != "" && o.noFX:
		return i18n.Errorf("--vat-pln is a payment of VAT, which has no exchange difference: --no-fx-difference does not go with it")
	}
	date, err := books.ParseDate(o.date)
	if err != nil {
		return err
	}
	given := o.amount
	if o.vatPLN != "" {
		given = o.vatPLN
	}
	amount, err := decimal.NewFromString(given)
	if err != nil {
		return i18n.Errorf("invalid amount %q", given)
	}

	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	sale, isSale := state.findSale(o.invoice)
	isSale = isSale && !o.purchase && o.supplier == ""
	var purchases []storedPurchase
	if !o.sale {
		purchases = state.findPurchases(o.invoice, o.supplier)
	}
	switch {
	case isSale && len(purchases) > 0:
		return i18n.Errorf("%s is both a sale invoice and a purchase; add --sale or --purchase", o.invoice)
	case len(purchases) > 1:
		return i18n.Errorf("several purchases have number %s (%s); add --supplier", o.invoice, purchaseIDs(purchases))
	case len(purchases) == 1 && o.noFX:
		return i18n.Errorf("--no-fx-difference is only for a sale invoice in a foreign currency")
	case len(purchases) == 1 && o.vatPLN != "":
		return i18n.Errorf("--vat-pln is for a Polish sale invoice in another currency than PLN")
	case len(purchases) == 1:
		return o.payPurchase(ctx, r, s, state, purchases[0], date, amount)
	case !isSale:
		return i18n.Errorf("invoice %s is not in the books", o.invoice)
	}
	currency := strings.ToUpper(strings.TrimSpace(o.currency))
	if currency == "" {
		currency = sale.Invoice.Currency
	}
	if o.vatPLN == "" && currency != sale.Invoice.Currency {
		return i18n.Errorf("invoice %s is in %s: record the payment in %s", o.invoice, sale.Invoice.Currency, sale.Invoice.Currency)
	}
	part := ""
	if o.vatPLN != "" {
		if err := o.checkVATPLN(state, sale, currency, amount); err != nil {
			return err
		}
		currency, part = "PLN", books.PaymentPartVAT
	}
	if err := state.ledger.PaymentBeforeInvoice(sale.Invoice, date); err != nil {
		return err
	}

	seq := nextPaymentSeq(r, state.inputs, date, func(seq int) string { return books.PaymentPath(date, o.invoice, seq) },
		func(p books.Payment) bool { return !p.ForPurchase() && p.Invoice == o.invoice })
	doc := books.Payment{Schema: books.SchemaPayment, Invoice: o.invoice, Date: date,
		Amount: books.NewMoney(amount), Currency: currency, Seq: seq, Part: part}
	subject := commitf("pay %s %s %s on %s", o.invoice, doc.Amount.StringFixed(2), currency, date)
	if part != "" {
		subject = commitf("pay %s %s PLN of its VAT on %s", o.invoice, doc.Amount.StringFixed(2), date)
	}
	if o.noFX {
		if err := o.checkNoFX(state, sale, date, amount); err != nil {
			return err
		}
		doc.FXDifference = &books.PaymentFXDifference{SetBy: books.SetByUser, Reason: o.reason}
	}

	err = recordBooksChange(ctx, r, s, booksChange{
		subject: subject,
		reason:  o.reason,
		write: func() error {
			if err := writeDocument(r, books.PaymentPath(date, o.invoice, seq), doc, doc.Validate()); err != nil {
				return err
			}
			_, err := refreshFXDifferences(r)
			return err
		},
	})
	if err != nil {
		return err
	}
	return printClosedWithoutRate(r, s, date, currency)
}

// checkVATPLN refuses --vat-pln on any sale but a Polish one in another
// currency than PLN, with --currency other than PLN, and above the VAT in
// PLN still unpaid
func (o *booksPayOptions) checkVATPLN(state *booksState, sale books.StoredSale, currency string, amount decimal.Decimal) error {
	inv := sale.Invoice
	if !inv.ForeignCurrency() {
		return i18n.Errorf("--vat-pln is for a Polish invoice in another currency than PLN; %s is not one", inv.Number)
	}
	if o.currency != "" && currency != "PLN" {
		return i18n.Errorf("--vat-pln is a payment in PLN, not in %s", currency)
	}
	unpaid, _ := state.ledger.VATPLNCap(inv.Number)
	if amount.GreaterThan(unpaid.Decimal) {
		return i18n.Errorf("the VAT in PLN still unpaid on invoice %s is %s PLN; --vat-pln %s is more", inv.Number, unpaid.StringFixed(2), books.NewMoney(amount).StringFixed(2))
	}
	return nil
}

// kasowyNoFXError refuses an exchange difference for a payment of a kasowy
// PIT invoice
func kasowyNoFXError(invoice string) error {
	return i18n.Errorf("invoice %s uses kasowy PIT: each payment is revenue at its own rate and has no exchange difference", invoice)
}

// checkNoFX refuses --no-fx-difference for a payment that would have no
// exchange difference anyway
func (o *booksPayOptions) checkNoFX(state *booksState, sale books.StoredSale, date books.Date, amount decimal.Decimal) error {
	inv := sale.Invoice
	if inv.Currency == "PLN" {
		return i18n.Errorf("--no-fx-difference is only for a sale invoice in a foreign currency")
	}
	if op := state.inputs.Opening; op != nil && date.Month().Before(op.Start) {
		return i18n.Errorf("%s is before the books start %s: the payment has no exchange difference", date, op.Start)
	}
	if state.ledger.PaymentWithoutFX(inv.Number, date) {
		return kasowyNoFXError(inv.Number)
	}
	if net, ok := state.ledger.NewPaymentNet(inv.Number, date, amount); ok {
		if !net.IsPositive() {
			return i18n.Errorf("invoice %s: the payment is beyond its net, VAT paid in %s, which has no exchange difference", inv.Number, inv.Currency)
		}
		return nil
	}
	for _, s := range state.ledger.Sales {
		if s.Invoice.Number == inv.Number && !s.Paid.LessThan(inv.NetTotal.Decimal) {
			return i18n.Errorf("invoice %s is paid in full: the payment has no exchange difference", inv.Number)
		}
	}
	return nil
}

// payPurchase records a payment for a purchase
func (o *booksPayOptions) payPurchase(ctx context.Context, r *repo.Repo, s ioStreams, state *booksState, p storedPurchase, date books.Date, amount decimal.Decimal) error {
	if p.onDocument {
		return i18n.Errorf("purchase %s from %s lists its payments on the document; re-import it with --replace to change them", p.number, p.supplier)
	}
	currency := strings.ToUpper(strings.TrimSpace(o.currency))
	if currency == "" {
		currency = p.currency
	}
	if currency != p.currency {
		return i18n.Errorf("purchase %s from %s is in %s: record the payment in %s", p.number, p.supplier, p.currency, p.currency)
	}
	seq := nextPaymentSeq(r, state.inputs, date, func(seq int) string { return books.PurchasePaymentPath(date, p.id, seq) },
		func(pay books.Payment) bool {
			return pay.ForPurchase() && books.PurchaseID(pay.Supplier, pay.Invoice) == p.id
		})
	doc := books.Payment{Schema: books.SchemaPayment, Invoice: p.number, Date: date, Amount: books.NewMoney(amount),
		Currency: currency, Seq: seq, Document: books.DocumentPurchase, Supplier: books.Slug(p.supplier)}
	err := recordBooksChange(ctx, r, s, booksChange{
		subject: commitf("pay purchase %s %s %s on %s", p.id, doc.Amount.StringFixed(2), currency, date),
		write: func() error {
			return writeDocument(r, books.PurchasePaymentPath(date, p.id, seq), doc, doc.Validate())
		},
	})
	if err != nil {
		return err
	}
	return printClosedWithoutRate(r, s, date, currency)
}

// printClosedWithoutRate says when a payment lands in a closed month and needs
// a rate the books do not have yet: until it is fetched, aga cannot say what
// the payment changes there (the problems after the commit do, once it is)
func printClosedWithoutRate(r *repo.Repo, s ioStreams, date books.Date, currency string) error {
	if currency == "PLN" {
		return nil
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	if !state.ledger.IsClosed(date.Month()) || !slices.Contains(state.ledger.NeededFXDates()[currency], date) ||
		books.RateSettled(state.inputs.FX, currency, date) {
		return nil
	}
	i18n.Fprintf(s.out, "%s is closed: fetch the rate (aga books fx-fetch), then aga says what this payment changes there; a wrong date is taken back with aga books unpay.\n", date.Month())
	return nil
}

// nextPaymentSeq is the seq of a new payment on date: after the highest the
// day has, so a payment recorded again after an unpay sorts after the others
// (the order within a day decides which part settles the invoice)
func nextPaymentSeq(r *repo.Repo, in books.Inputs, date books.Date, path func(int) string, same func(books.Payment) bool) int {
	seq := 0
	for _, p := range in.Payments {
		if p.Date == date && same(p) && p.Seq > seq {
			seq = p.Seq
		}
	}
	seq++
	for r.Exists(path(seq)) {
		seq++
	}
	return seq
}

// --- books zus-paid ---

// booksZUSPaidOptions holds the flags of books zus-paid
type booksZUSPaidOptions struct {
	date       string
	forMonth   string
	social     string
	labourFund string
	health     string
	asExpected bool
	credit     bool
}

func newBooksZUSPaidCmd() *cobra.Command {
	o := &booksZUSPaidOptions{}
	cmd := &cobra.Command{
		Use:   "zus-paid",
		Short: "Record contributions paid to ZUS",
		Long: `Record what you actually paid to ZUS. Social contributions and half of the
health contribution reduce the ryczałt base in the month you paid them; the
Fundusz Pracy does not, so it is recorded separately.

With --as-expected aga records the rest of the month's expected DRA (all of
it when nothing is recorded yet) and writes those amounts into the payment, so
a later change to the expected DRA shows as a difference.

With --credit you record a part ZUS settled from an overpayment, as your eZUS
balance shows it: --date is the day ZUS applied it, the amounts per part as ZUS
settled them. It counts towards the month's dues, but nothing was paid, so it
lowers neither the PPE nor the revenue the health contribution follows. It
cannot exceed the overpayments the books show, less the credits recorded.

A ZUS payment recorded wrong is taken out with aga books unpay --zus, then
recorded again.`,
		Example: `  aga books zus-paid --date 2026-10-18 --for 2026-10 --as-expected
  aga books zus-paid --date 2026-10-18 --for 2026-10 --social 1788.29 --labour-fund 138.47 --health 806.58
  aga books zus-paid --date 2026-11-20 --for 2026-11 --credit --social 1000.00 --labour-fund 0.00 --health 0.00`,
		Args: cobra.NoArgs,
	}
	cmd.RunE = runOnBooks(o.run)
	o.bindFlags(cmd)
	return cmd
}

func (o *booksZUSPaidOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.date, "date", "", "Payment date (YYYY-MM-DD)")
	cmd.MarkFlagRequired("date")
	cmd.Flags().StringVar(&o.forMonth, "for", "", "Month the contributions are for (YYYY-MM)")
	cmd.MarkFlagRequired("for")
	cmd.Flags().StringVar(&o.social, "social", "", "Social contributions paid (składki społeczne, without Fundusz Pracy)")
	cmd.Flags().StringVar(&o.labourFund, "labour-fund", "", "Fundusz Pracy paid")
	cmd.Flags().StringVar(&o.health, "health", "", "Health contribution paid")
	cmd.Flags().BoolVar(&o.asExpected, "as-expected", false, "Record the rest of the expected DRA instead of typed amounts")
	cmd.Flags().BoolVar(&o.credit, "credit", false, "A part ZUS settled from an overpayment, not paid: counted for the month, not deducted")
}

func (o *booksZUSPaidOptions) run(ctx context.Context, r *repo.Repo, s ioStreams) error {
	date, err := books.ParseDate(o.date)
	if err != nil {
		return err
	}
	forMonth, err := books.ParseMonth(o.forMonth)
	if err != nil {
		return err
	}
	if o.credit && o.asExpected {
		return i18n.Errorf("--credit records what ZUS settled, as your eZUS balance shows it: give the amounts; --as-expected records the cash rest after it")
	}
	path, err := o.path(r, date, forMonth)
	if err != nil {
		return err
	}
	doc := books.ZUSPayment{Schema: books.SchemaZUSPayment, Date: date, ForMonth: forMonth, Credit: o.credit}
	if o.asExpected {
		if err := o.restOfDRA(r, &doc, s); err != nil {
			return err
		}
	} else {
		amounts := map[string]books.Money{}
		for name, raw := range map[string]string{"social": o.social, "labour-fund": o.labourFund, "health": o.health} {
			if raw == "" {
				raw = "0"
			}
			d, err := decimal.NewFromString(raw)
			if err != nil {
				return i18n.Errorf("invalid --%s %q", name, raw)
			}
			amounts[name] = books.NewMoney(d)
		}
		doc.Social, doc.LabourFund, doc.Health = amounts["social"], amounts["labour-fund"], amounts["health"]
	}
	subject := commitf("zus-paid %s for %s", date, forMonth)
	if o.credit {
		state, err := loadBooks(r)
		if err != nil {
			return err
		}
		total := doc.Social.Add(doc.LabourFund.Decimal).Add(doc.Health.Decimal)
		if room := state.ledger.ZUSCreditRoom(forMonth); total.GreaterThan(room.Decimal) {
			return i18n.Errorf("ZUS can settle at most %s from the overpayments the books show, not %s; if your eZUS balance says otherwise, record the payment that made the overpayment first", room.StringFixed(2), books.NewMoney(total).StringFixed(2))
		}
		subject = commitf("zus-paid %s for %s (credit)", date, forMonth)
	}
	return recordBooksChange(ctx, r, s, booksChange{
		subject: subject,
		write:   func() error { return writeDocument(r, path, doc, doc.Validate()) },
	})
}

// path is where a new ZUS record of date for forMonth goes: the date's
// first record keeps the date's name, a further one for another month has the
// month in its name. One date, month and kind twice is refused: the records
// loaded are the judge, whatever their files are named.
func (o *booksZUSPaidOptions) path(r *repo.Repo, date books.Date, forMonth books.Month) (string, error) {
	state, err := loadBooks(r)
	if err != nil {
		return "", err
	}
	for _, z := range state.inputs.ZUS {
		if z.Date == date && z.ForMonth == forMonth && z.Credit == o.credit {
			if o.credit {
				return "", i18n.Errorf("a ZUS credit for %s on %s is already recorded; if ZUS settled more that day, take it out (aga books unpay --zus --credit --date %s --for %s --reason …) and record the sum", forMonth, date, date, forMonth)
			}
			return "", i18n.Errorf("a ZUS payment for %s on %s is already recorded; if you paid again that day, take it out (aga books unpay --zus --date %s --for %s --reason …) and record the sum", forMonth, date, date, forMonth)
		}
	}
	first, further := books.ZUSPath(date), books.ZUSPathFor(date, forMonth)
	if o.credit {
		first, further = books.ZUSCreditPath(date), books.ZUSCreditPathFor(date, forMonth)
	}
	for _, p := range []string{first, further} {
		if !r.Exists(p) {
			return p, nil
		}
	}
	return "", i18n.Errorf("%s already exists", further)
}

// restOfDRA fills doc with what is still to pay of the month's expected DRA
// and prints it
func (o *booksZUSPaidOptions) restOfDRA(r *repo.Repo, doc *books.ZUSPayment, s ioStreams) error {
	if o.social != "" || o.labourFund != "" || o.health != "" {
		return i18n.Errorf("--as-expected cannot be combined with --social, --labour-fund or --health")
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	m := doc.ForMonth
	rest, z, err := state.ledger.ZUSRest(m)
	if err != nil {
		return i18n.Errorf("cannot record %s as expected: %v; give the amounts with --social, --labour-fund and --health", m, err)
	}
	if rest.Social.IsZero() && rest.LabourFund.IsZero() && rest.Health.IsZero() {
		return i18n.Errorf("the DRA for %s is already recorded in full (social %s, Fundusz Pracy %s, health %s)",
			m, z.Paid.Social.StringFixed(2), z.Paid.LabourFund.StringFixed(2), z.Paid.Health.StringFixed(2))
	}
	doc.Social, doc.LabourFund, doc.Health = rest.Social, rest.LabourFund, rest.Health
	i18n.Fprintf(s.out, "recorded for %s: social %s, Fundusz Pracy %s, health %s\n",
		m, rest.Social.StringFixed(2), rest.LabourFund.StringFixed(2), rest.Health.StringFixed(2))
	if !z.Paid.Social.IsZero() || !z.Paid.LabourFund.IsZero() || !z.Paid.Health.IsZero() {
		i18n.Fprintf(s.out, "the rest of the DRA: expected social %s, Fundusz Pracy %s, health %s; recorded before social %s, Fundusz Pracy %s, health %s\n",
			z.Expected.SocialTotal.StringFixed(2), z.Expected.LabourFund.StringFixed(2), z.HealthDue().StringFixed(2),
			z.Paid.Social.StringFixed(2), z.Paid.LabourFund.StringFixed(2), z.Paid.Health.StringFixed(2))
	}
	return nil
}

// --- books correct ---

// booksCorrectOptions holds the arguments and flags of books correct
type booksCorrectOptions struct {
	invoice string
	period  string
	target  string
	reason  string
}

func newBooksCorrectCmd() *cobra.Command {
	o := &booksCorrectOptions{}
	cmd := &cobra.Command{
		Use:   "correct <invoice-number>",
		Short: "Decide how a change to a closed month is corrected",
		Long: `When an input changes an invoice of a closed month, aga needs your decision:

  original  correct the original month: PPE korekta for it, then books period amend
  current   carry the PIT difference into the current open month's register and PPE

VAT and VAT-UE are always corrected in the original month.`,
		Example: `  aga books correct FV/2026/09/001 --period 2026-09 --target original --reason "amount misread"`,
		Args:    cobra.ExactArgs(1),
	}
	cmd.RunE = func(c *cobra.Command, args []string) error {
		o.invoice = args[0]
		return runOnBooks(o.run)(c, args)
	}
	o.bindFlags(cmd)
	return cmd
}

func (o *booksCorrectOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.period, "period", "", "Closed month the change is in (YYYY-MM)")
	cmd.MarkFlagRequired("period")
	cmd.Flags().StringVar(&o.target, "target", "", "Where to correct: original (the closed month, with a korekta) or current (carry the difference into the open month)")
	cmd.MarkFlagRequired("target")
	cmd.Flags().StringVar(&o.reason, "reason", "", "Why the change happened")
	cmd.MarkFlagRequired("reason")
}

func (o *booksCorrectOptions) run(ctx context.Context, r *repo.Repo, s ioStreams) error {
	period, err := books.ParseMonth(o.period)
	if err != nil {
		return err
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	if !state.ledger.IsClosed(period) {
		return i18n.Errorf("%s is not closed; changes to open months need no decision", period)
	}
	if o.target == books.CorrectCurrent && state.ledger.SharesOnlyDifference(o.invoice, period) {
		return i18n.Errorf("only the ryczałt rates of %s changed, which corrects %s itself: use --target original", o.invoice, period)
	}

	doc := books.Correction{Schema: books.SchemaCorrection, Invoice: o.invoice, Period: period,
		Target: o.target, DecidedOn: booksToday(), Reason: o.reason}
	path := books.CorrectionPath(doc.DecidedOn, o.invoice, period)
	if r.Exists(path) {
		return i18n.Errorf("a decision for %s in %s was already recorded today; edit %s and run books replay", o.invoice, period, path)
	}
	return recordBooksChange(ctx, r, s, booksChange{
		subject: commitf("correct %s in %s (%s)", o.invoice, period, o.target),
		reason:  o.reason,
		write:   func() error { return writeDocument(r, path, doc, doc.Validate()) },
	})
}

// --- books adjust ---

// booksAdjustOptions holds the flags of books adjust
type booksAdjustOptions struct {
	date     string
	document string
	amount   string
	rate     string
	reason   string
}

func newBooksAdjustCmd() *cobra.Command {
	o := &booksAdjustOptions{}
	cmd := &cobra.Command{
		Use:   "adjust",
		Short: "Add a register line aga cannot derive",
		Long: `Add a line to the revenue register by hand, for example a korekta of a month
kept before the books that you carry into the current period. The line counts
in its month's PPE and does not affect VAT. Its ryczałt rate is --rate, else
the settings ryczalt_rate; the rate is stored with the line.`,
		Example: `  aga books adjust --date 2026-01-15 --document FV/2025/11/003 --amount -120 --reason "korekta FV/2025/11/003 carried to January"`,
		Args:    cobra.NoArgs,
	}
	cmd.RunE = runOnBooks(o.run)
	o.bindFlags(cmd)
	return cmd
}

func (o *booksAdjustOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.date, "date", "", "Date of the register line (YYYY-MM-DD)")
	cmd.MarkFlagRequired("date")
	cmd.Flags().StringVar(&o.document, "document", "", "Document the line refers to")
	cmd.MarkFlagRequired("document")
	cmd.Flags().StringVar(&o.amount, "amount", "", "Amount in PLN, negative to reduce revenue")
	cmd.MarkFlagRequired("amount")
	cmd.Flags().StringVar(&o.reason, "reason", "", "Why the line is added (shown in the register)")
	cmd.MarkFlagRequired("reason")
	cmd.Flags().StringVar(&o.rate, "rate", "", "Ryczałt rate in percent (default: the settings ryczalt_rate)")
}

func (o *booksAdjustOptions) run(ctx context.Context, r *repo.Repo, s ioStreams) error {
	date, err := books.ParseDate(o.date)
	if err != nil {
		return err
	}
	amount, err := decimal.NewFromString(o.amount)
	if err != nil {
		return i18n.Errorf("invalid amount %q", o.amount)
	}
	var rate books.Fraction
	if o.rate != "" {
		if rate, err = books.ParseRatePercent(o.rate); err != nil {
			return err
		}
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	if rate.IsZero() && state.inputs.Settings != nil {
		rate = state.inputs.Settings.RyczaltRate
	}
	if op := state.inputs.Opening; op != nil && date.Month().Before(op.Start) {
		return i18n.Errorf("%s is before the books start %s", date, op.Start)
	}
	if state.ledger.IsClosed(date.Month()) {
		return i18n.Errorf("%s is closed; date the line in an open month", date.Month())
	}
	path := books.AdjustmentPath(date, o.document)
	if r.Exists(path) {
		return i18n.Errorf("an adjustment for %s on %s already exists; edit %s and run books replay", o.document, date, path)
	}

	doc := books.RegisterAdjustment{Schema: books.SchemaAdjustment, Date: date, Document: o.document,
		Amount: books.NewMoney(amount), Rate: rate, Reason: o.reason}
	return recordBooksChange(ctx, r, s, booksChange{
		subject: commitf("adjust %s %s on %s", o.document, doc.Amount.StringFixed(2), date),
		reason:  o.reason,
		write:   func() error { return writeDocument(r, path, doc, doc.Validate()) },
	})
}

func init() {
	booksCmd.AddCommand(newBooksSetKSeFCmd(), newBooksSetEnteredCmd(), newBooksSetRateCmd(), newBooksPayCmd(), newBooksUnpayCmd(), newBooksZUSPaidCmd(), newBooksCorrectCmd(), newBooksAdjustCmd(), newBooksSetFXCmd())
}
