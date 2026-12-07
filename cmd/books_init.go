package cmd

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
	"github.com/spf13/cobra"
)

// booksInitOptions holds the flags of books init
type booksInitOptions struct {
	zusStatusFlags
	nip         string
	name        string
	address     string
	ryczaltRate string
	from        string
	// prevMonthZUS applies the ZUS status to the month before --start too
	prevMonthZUS bool
	vatMethod    string
	// vatFiling is the VAT filing form, monthly or quarterly; vatRegistration
	// the month of the VAT registration (art. 99 ust. 3a)
	vatFiling       string
	vatRegistration string
	// vatCashSince is the month the cash method began, before --start
	vatCashSince string

	start          string
	registerLastLP int
	ytdRevenue     string
	// vatStatus is the VAT status of the books' first day, exempt or active,
	// and noExcluded the ust. 13 statement an exempt one needs
	vatStatus  string
	noExcluded bool
	// domesticSalesYTD is the start year's sales to Polish businesses before
	// --start, for the art. 113 limit
	domesticSalesYTD string
	pitCarry         string
	vatCarryIn       string
	prevYearAfter    string
	prevYearHealth   string
	ytdHealth        string
	ytdSocialPaid    string
	healthMode       string
	pitMethod        string

	// jpk identifies the taxpayer in JPK files
	firstName string
	surname   string
	birthDate string
	taxOffice string

	// lang is the global --lang, the language saved in config.json
	lang string
}

func newBooksInitCmd() *cobra.Command {
	o := &booksInitOptions{}
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Create a books directory",
		Long: `Create a books directory: a git repository with your settings and ZUS status
as the first inputs. The books go into --books-dir, else AGA_BOOKS_DIR, else
the current directory, which must be new or empty; later commands find them
the same way.

The settings and the ZUS status take effect from --start; without --start, from
--from (default: January of the current year). With --business-start they take
effect from its month, where the books start too, or at --start when that is
later. --prev-month-zus applies the ZUS status to the month before --start as
well: aga computes that month's DRA, paid in the books' first month. Change the
ZUS status later with books zus-status, other settings by editing
inputs/settings.json and running books replay.

With --start the books cover months from then on only. Invoices from before
(for example December's, paid in January) are imported normally: they give
exchange differences for payments in the books, but no register line. For a start in the middle of a year, also pass the balances of
your earlier bookkeeping.

The books keep their output language in config.json: --lang, else Polish;
aga config language changes it later. They also get aga's ZUS parameters
(inputs/params/<year>.json) for the years aga knows; aga books params
writes those of other years.`,
		Example: `  mkdir books && cd books
  aga books init --nip 5555555555 --zus-type full --sickness --start 2026-01

  aga books init --books-dir books --nip 5555555555 --zus-type start-relief --business-start 2026-02-16

  export AGA_BOOKS_DIR=$PWD/books
  aga books init --nip 5555555555 --zus-type preferential --business-start 2026-05-01

  aga books init --nip 5555555555 --start 2026-07 \
    --register-last-lp 14 --ytd-revenue 126000 --pit-carry 0`,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return i18n.Errorf("books init takes no directory argument: name it with --books-dir %s, set AGA_BOOKS_DIR, or run books init in it", args[0])
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, source, err := resolveBooksDir()
			if err != nil {
				return err
			}
			defaultToPolish(dir)
			o.lang = langFlag
			in, err := o.parse()
			if err != nil {
				return err
			}
			return o.run(cmd.Context(), dir, source, in, stdStreams())
		},
	}
	o.bindFlags(cmd)
	return cmd
}

func init() {
	booksCmd.AddCommand(newBooksInitCmd())
}

func (o *booksInitOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.nip, "nip", "", "Your NIP (the seller on your invoices)")
	cmd.MarkFlagRequired("nip")
	cmd.Flags().StringVar(&o.name, "name", "", "Your name or business name, for the header of the printed register")
	cmd.Flags().StringVar(&o.address, "address", "", "Your business address, for the header of the printed register")
	cmd.Flags().StringVar(&o.ryczaltRate, "ryczalt-rate", "12", "Ryczałt rate in percent")
	cmd.Flags().StringVar(&o.from, "from", "", "First month of books without --start: the settings and the ZUS status take effect then (YYYY-MM, default: January this year)")
	cmd.Flags().StringVar(&o.zusType, "zus-type", books.ZUSFull, "ZUS status: full (pełny ZUS), preferential (preferencyjny ZUS), start-relief (ulga na start) or small-plus (Mały ZUS Plus)")
	o.zusStatusFlags.bindFlags(cmd)
	cmd.Flags().StringVar(&o.vatMethod, "vat-method", books.VATAccrual, "VAT method of your business: accrual, or cash (metoda kasowa) once you have notified the tax office; services to businesses abroad (art. 28b) are reported in the month of completion either way")
	cmd.Flags().StringVar(&o.vatFiling, "vat-filing", books.VATFilingMonthly, "VAT filing: monthly (JPK_V7M), or quarterly (JPK_V7K), which the cash method requires after the 12 months from the VAT registration (art. 99 ust. 2, 3a); quarterly starts with a quarter's first month")
	cmd.Flags().StringVar(&o.vatStatus, "vat-status", books.VATStatusActive, "VAT status of the books' first day: active (czynny), or exempt under art. 113 (zwolnienie podmiotowe), with --no-excluded-services")
	cmd.Flags().BoolVar(&o.noExcluded, "no-excluded-services", false, "With --vat-status exempt: your statement that you provide none of the services art. 113 ust. 13 excludes (legal, advisory, jewellery, debt collection)")
	cmd.Flags().StringVar(&o.vatRegistration, "vat-registration", "", "Month of your VAT registration (YYYY-MM), from which the 12 months of monthly filing under art. 99 ust. 3a run")
	cmd.Flags().StringVar(&o.vatCashSince, "vat-cash-since", "", "With --vat-method cash, the month your cash method began (YYYY-MM), when before --start: invoices from before the books paid in them follow it")
	cmd.Flags().StringVar(&o.start, "start", "", "First month the books cover (YYYY-MM); earlier invoices are imported only for their later payments")
	cmd.Flags().BoolVar(&o.prevMonthZUS, "prev-month-zus", false, "Your ZUS status was the same in the month before --start: aga computes that month's DRA, paid in the books' first month")
	cmd.Flags().IntVar(&o.registerLastLP, "register-last-lp", 0, "Last register lp used this year before --start (mid-year start)")
	cmd.Flags().StringVar(&o.ytdRevenue, "ytd-revenue", "0", "Register revenue this year before --start, in PLN (mid-year start)")
	cmd.Flags().StringVar(&o.pitCarry, "pit-carry", "0", "Unused PPE deductions carried into --start, in PLN (mid-year start)")
	cmd.Flags().StringVar(&o.domesticSalesYTD, "domestic-sales-ytd", "", "Sales to Polish businesses this year before --start, net, in PLN, for the art. 113 VAT exemption limit (mid-year start)")
	cmd.Flags().StringVar(&o.vatCarryIn, "vat-carry-in", "0", "VAT surplus your earlier bookkeeping carried into --start (its P_62), in whole PLN")
	cmd.Flags().StringVar(&o.ytdHealth, "ytd-health-declared", "", "Health contributions declared this year before --start for the months aga does not compute, in PLN (mid-year start); for this year's rozliczenie roczne in the April DRA")
	cmd.Flags().StringVar(&o.ytdSocialPaid, "ytd-social-paid", "0", "Social contributions paid this year before --start, in PLN (mid-year start); they reduce the revenue the health contribution follows")
	cmd.Flags().StringVar(&o.prevYearAfter, "prev-year-revenue-after-social", "", "Revenue of the year before --start less the social contributions paid in it, in PLN (the April DRA's block XII 22, or December's block XI 13); for the health contribution (previous-year mode, a January start's December) and that year's rozliczenie roczne")
	cmd.Flags().StringVar(&o.prevYearHealth, "prev-year-health-declared", "", "Health contributions declared for the whole year before --start, in PLN: the April DRA's block XII field 25, or the sum of that year's monthly DRAs; with a January start whose December's DRA aga makes, leave it out and record it later with books health-declared")
	cmd.Flags().StringVar(&o.healthMode, "health-mode", "", "Health contribution mode of the first year(s): current-year or previous-year (otherwise record it with books health-mode)")
	cmd.Flags().StringVar(&o.pitMethod, "pit-method", "", "PIT method from the first year of the books: accrual or cash (kasowy PIT); without it accrual (see books pit-method)")
	cmd.Flags().StringVar(&o.firstName, "first-name", "", "Your first name, for JPK files such as JPK_EWP")
	cmd.Flags().StringVar(&o.surname, "surname", "", "Your surname, for JPK files")
	cmd.Flags().StringVar(&o.birthDate, "birth-date", "", "Your date of birth (YYYY-MM-DD), for JPK files")
	cmd.Flags().StringVar(&o.taxOffice, "tax-office", "", "Code of your tax office (kod urzędu skarbowego, 4 digits), for JPK files")
}

// booksInitInput is what parse builds: the settings, the first ZUS status,
// with --start the opening, with --health-mode the health modes of the first
// years, config.json with the language, and aga's ZUS parameters of the
// years the books need
type booksInitInput struct {
	config      books.Config
	settings    books.Settings
	zus         books.ZUSStatus
	opening     *books.Opening
	healthModes []books.HealthMode
	params      []books.Params
	pitMethod   *books.PITMethod
	// vatStatus is the exempt record of the books' first day; nil when
	// they start active, which needs no record
	vatStatus *books.VATStatus
	// healthDeclared is the whole year's health contributions declared for
	// the year before --start, with --prev-year-health-declared
	healthDeclared *books.HealthDeclared
}

// firstMonth is the books' first month: the opening's start, else the
// settings'
func (in booksInitInput) firstMonth() books.Month {
	if in.opening != nil {
		return in.opening.Start
	}
	return in.settings.Periods[0].From
}

// parse builds and validates the settings and opening documents
func (o *booksInitOptions) parse() (booksInitInput, error) {
	rate, err := books.ParseRatePercent(o.ryczaltRate)
	if err != nil {
		return booksInitInput{}, err
	}

	// --from is the first month of books without --start; the month before
	// --start has its own flag, which moves only the ZUS status
	if o.from != "" && o.start != "" {
		return booksInitInput{}, i18n.Errorf("--from is for books without --start: for the ZUS status of the month before --start give --prev-month-zus, for a VAT cash method begun before --start --vat-cash-since; when --from is --start, leave it out")
	}
	if o.prevMonthZUS {
		switch {
		case o.start == "":
			return booksInitInput{}, i18n.Errorf("--prev-month-zus is for books with --start: it applies the ZUS status to the month before --start too")
		case o.businessStart != "":
			return booksInitInput{}, i18n.Errorf("--business-start already sets where the ZUS status begins; leave out --prev-month-zus")
		}
	}

	opening, err := o.parseOpening()
	if err != nil {
		return booksInitInput{}, err
	}

	// settings start with the books, else January this year
	from := books.NewMonth(booksToday().Time().Year(), 1)
	if opening != nil {
		from = opening.Start
	}
	if o.from != "" {
		if from, err = books.ParseMonth(o.from); err != nil {
			return booksInitInput{}, err
		}
	}
	// the settings and the first ZUS status start with the business: the
	// books too, unless --start puts them later; then the business started
	// before the books and aga still knows when
	if o.businessStart != "" {
		bs, err := books.ParseDate(o.businessStart)
		if err != nil {
			return booksInitInput{}, err
		}
		switch {
		case opening != nil && opening.Start.Before(bs.Month()):
			return booksInitInput{}, i18n.Errorf("the books cannot start before the business (%s is after %s)", bs, opening.Start)
		case o.from == "":
			from = bs.Month()
		case from != bs.Month():
			return booksInitInput{}, i18n.Errorf("the business started in %s (--business-start); --from %s must be that month", bs.Month(), from)
		}
		first, _ := healthModeYears(from, opening)
		if mode, err := healthModeValue(o.healthMode); o.healthMode != "" && err == nil && mode == books.HealthPreviousYear && bs.After(books.NewDate(first-1, time.January, 1)) {
			return booksInitInput{}, i18n.Errorf("--health-mode previous-year needs a full year of business before, but --business-start is %s", bs)
		}
		// nothing comes before a new business, so its first DRA is in the
		// books even before the first invoice
		if opening == nil {
			opening = &books.Opening{Schema: books.SchemaOpening, Start: bs.Month(), YTDRevenue: books.NewMoney(decimal.Zero),
				PITCarry: books.NewMoney(decimal.Zero), VATCarryIn: books.NewWholePLN(decimal.Zero), YTDSocialPaid: books.NewMoney(decimal.Zero)}
		}
	}
	// the ZUS status starts with the settings, or a month before the books
	// with --prev-month-zus, so aga computes the DRA paid in their first month
	zusFrom := from
	if o.prevMonthZUS {
		zusFrom = opening.Start.Prev()
	}

	settings := books.Settings{
		Schema:          books.SchemaSettings,
		TaxpayerNIP:     o.nip,
		TaxpayerName:    strings.TrimSpace(o.name),
		TaxpayerAddress: strings.TrimSpace(o.address),
		RyczaltRate:     rate,
		Periods: []books.SettingsPeriod{{
			From:                  from,
			VATMethod:             o.vatMethod,
			EUServicesVATTaxPoint: books.TaxPointCompletion,
		}},
	}
	switch o.vatFiling {
	case books.VATFilingMonthly, "":
		// absent is monthly, as in books from before the field
	case books.VATFilingQuarterly:
		settings.Periods[0].VATFiling = books.VATFilingQuarterly
		// with --business-start the settings may start before the books,
		// but the books' first month files a whole quarter
		first := from
		if opening != nil {
			first = opening.Start
		}
		if !first.IsQuarterStart() {
			return booksInitInput{}, i18n.Errorf("the books start %s inside a quarter: quarterly VAT filing (--vat-filing quarterly) starts with January, April, July or October, as a quarter is filed whole; start the books with a quarter, or file monthly until the next one", first)
		}
	default:
		return booksInitInput{}, i18n.Errorf("--vat-filing %q must be monthly or quarterly", o.vatFiling)
	}
	if o.vatRegistration != "" {
		if settings.VATRegistration, err = books.ParseMonth(o.vatRegistration); err != nil {
			return booksInitInput{}, i18n.Wrap(err, "--vat-registration: %v", err)
		}
	}
	if o.vatCashSince != "" {
		if settings.VATCashSince, err = o.cashSince(opening); err != nil {
			return booksInitInput{}, err
		}
	}
	if probs := settings.Validate(); len(probs) > 0 {
		return booksInitInput{}, problemsError(probs)
	}
	if settings.JPK, err = o.jpk(); err != nil {
		return booksInitInput{}, err
	}
	zus, err := o.doc(zusFrom)
	if err != nil {
		return booksInitInput{}, err
	}
	if probs := zus.Validate(); len(probs) > 0 {
		return booksInitInput{}, problemsError(probs)
	}
	modes, err := o.parseHealthModes(zusFrom, opening)
	if err != nil {
		return booksInitInput{}, err
	}
	declared, err := o.parseHealthDeclared(opening, zusFrom)
	if err != nil {
		return booksInitInput{}, err
	}
	params, err := initParams(zusFrom, opening, declared != nil)
	if err != nil {
		return booksInitInput{}, err
	}
	var pitMethod *books.PITMethod
	if o.pitMethod != "" {
		first := from.Year()
		if opening != nil {
			first = opening.Start.Year()
		}
		if first < 2025 {
			return booksInitInput{}, i18n.Errorf("--pit-method: the books start in %d, kasowy PIT exists from 2025 (record it later with books pit-method)", first)
		}
		doc, err := pitMethodRecord(first, o.pitMethod, "", "")
		if err != nil {
			return booksInitInput{}, err
		}
		pitMethod = &doc
	}
	// the books are in Polish unless --lang says otherwise
	config := books.NewConfig()
	config.Language = string(i18n.PL)
	if o.lang != "" {
		l, err := i18n.Parse(o.lang)
		if err != nil {
			return booksInitInput{}, fmt.Errorf("--lang: %w", err)
		}
		config.Language = string(l)
	}
	vatStatus, err := o.firstVATStatus(from, opening)
	if err != nil {
		return booksInitInput{}, err
	}
	in := booksInitInput{config: config, settings: settings, zus: zus, opening: opening, healthModes: modes, params: params, pitMethod: pitMethod, vatStatus: vatStatus, healthDeclared: declared}
	if err := in.checkHealthDeclared(); err != nil {
		return booksInitInput{}, err
	}
	return in, nil
}

// parseHealthDeclared records --prev-year-health-declared: the whole year
// before --start, for books that write the April DRA settling it
func (o *booksInitOptions) parseHealthDeclared(opening *books.Opening, zusFrom books.Month) (*books.HealthDeclared, error) {
	if o.prevYearHealth == "" {
		return nil, nil
	}
	// parseOpening refuses the flag without --start, so the opening is there
	d, err := decimal.NewFromString(o.prevYearHealth)
	if err != nil {
		return nil, i18n.Errorf("invalid --%s %q", "prev-year-health-declared", o.prevYearHealth)
	}
	y := opening.Start.Year() - 1
	if !settlesPrevYear(opening.Start, zusFrom) {
		return nil, i18n.Errorf("--prev-year-health-declared is for books that write the April DRA of %d, which settles %d: a start by April, or in May with --prev-month-zus", y+1, y)
	}
	if o.businessStart != "" {
		if bs, err := books.ParseDate(o.businessStart); err == nil && bs.After(books.NewDate(y, time.December, 31)) {
			return nil, i18n.Errorf("--prev-year-health-declared: the business started on %s, after %d", bs, y)
		}
	}
	doc := books.HealthDeclared{Schema: books.SchemaHealthDeclared, Year: y, Amount: books.NewMoney(d), RecordedOn: booksToday()}
	if probs := doc.Validate(); len(probs) > 0 {
		return nil, problemsError(probs)
	}
	return &doc, nil
}

// settlesPrevYear reports whether books from start write the April DRA that
// settles the year before: April is a books month, or the month before a May
// start whose ZUS status is in force from April
func settlesPrevYear(start, zusFrom books.Month) bool {
	april := books.NewMonth(start.Year(), time.April)
	return !april.Before(start) || (start == april.Next() && !april.Before(zusFrom))
}

// checkHealthDeclared replays the books init is about to write and refuses a
// health-declared record their replay finds wrong, such as a year one month
// short, before anything is written
func (in booksInitInput) checkHealthDeclared() error {
	if in.healthDeclared == nil {
		return nil
	}
	inputs := books.Inputs{Settings: &in.settings, Params: map[int]books.Params{}, Opening: in.opening,
		ZUSStatuses: []books.ZUSStatus{in.zus}, HealthModes: in.healthModes, HealthDeclared: []books.HealthDeclared{*in.healthDeclared}}
	if in.vatStatus != nil {
		inputs.VATStatuses = []books.VATStatus{*in.vatStatus}
	}
	if in.pitMethod != nil {
		inputs.PITMethods = []books.PITMethod{*in.pitMethod}
	}
	for _, p := range in.params {
		inputs.Params[p.Year] = p
	}
	var probs []books.Problem
	for _, p := range books.Replay(inputs, nil, nil).Problems {
		if p.Kind == books.KindHealthDeclared {
			probs = append(probs, p)
		}
	}
	if len(probs) > 0 {
		return i18n.Errorf("--prev-year-health-declared: %w", problemsError(probs))
	}
	return nil
}

// cashSince parses --vat-cash-since: the month the cash method began, before
// the books, so invoices from before them paid in them follow it
func (o *booksInitOptions) cashSince(opening *books.Opening) (books.Month, error) {
	since, err := books.ParseMonth(o.vatCashSince)
	if err != nil {
		return books.Month{}, i18n.Wrap(err, "--vat-cash-since: %v", err)
	}
	switch {
	case o.businessStart != "":
		return books.Month{}, i18n.Errorf("with --business-start the VAT method you give applies from the business's month, so leave out --vat-cash-since; if the method changed later, record the periods in inputs/settings.json and run books replay")
	case opening == nil:
		return books.Month{}, i18n.Errorf("--vat-cash-since is for books with --start: it gives the VAT method of the months before them")
	case o.vatMethod != books.VATCash:
		return books.Month{}, i18n.Errorf("--vat-cash-since is for --vat-method cash: it says since when you have been on the cash method")
	case !since.Before(opening.Start):
		return books.Month{}, i18n.Errorf("--vat-cash-since %s is not before --start %s: --vat-method gives the method of the books' months; leave out --vat-cash-since", since, opening.Start)
	}
	return since, nil
}

// firstVATStatus is the exempt record of the books' first day (the
// opening's start, else the settings'), with the business start when it
// falls in that year; nil for active books
func (o *booksInitOptions) firstVATStatus(from books.Month, opening *books.Opening) (*books.VATStatus, error) {
	switch o.vatStatus {
	case books.VATStatusActive, "":
		if o.noExcluded {
			return nil, i18n.Errorf("--no-excluded-services is for --vat-status exempt")
		}
		return nil, nil
	case books.VATStatusExempt:
	default:
		return nil, i18n.Errorf("--vat-status %q must be active or exempt", o.vatStatus)
	}
	if !o.noExcluded {
		return nil, errNoExcludedServices()
	}
	first := from.FirstDay()
	if opening != nil {
		first = opening.Start.FirstDay()
	}
	yes := true
	doc := books.VATStatus{Schema: books.SchemaVATStatus, From: first, Status: books.VATStatusExempt, NoExcludedServices: &yes}
	if o.businessStart != "" {
		b, err := books.ParseDate(o.businessStart)
		if err != nil {
			return nil, err
		}
		if b.Time().Year() == first.Time().Year() {
			doc.BusinessStart = &b
		}
	}
	if probs := doc.Validate(); len(probs) > 0 {
		return nil, problemsError(probs)
	}
	return &doc, nil
}

// initParams are aga's ZUS parameters for the years the new books need:
// those aga computes up to this year, and the year before when the books
// write the April DRA settling it and have that year's figures (the opening's
// revenue, or declared, the health-declared record). Years aga has no wages
// for are left to books params
func initParams(from books.Month, opening *books.Opening, declared bool) ([]books.Params, error) {
	first, last := healthModeYears(from, opening)
	last = max(last, booksToday().Time().Year())
	if o := opening; o != nil && (o.PrevYearRevenueAfterSocial != nil || declared) && settlesPrevYear(o.Start, from) {
		first = min(first, o.Start.Year()-1)
	}
	var params []books.Params
	for y := first; y <= last; y++ {
		w, ok := books.ShippedWages(y)
		if !ok {
			continue
		}
		p, err := books.NewParams(y, w)
		if err != nil {
			return nil, err
		}
		params = append(params, p)
	}
	return params, nil
}

// healthModeYears are the years whose health contribution aga computes:
// from the first ZUS status, or the month before the books when the status
// starts earlier, to the books start
func healthModeYears(from books.Month, opening *books.Opening) (first, last int) {
	first, last = from.Year(), from.Year()
	if opening != nil {
		if pre := opening.Start.FirstDay().AddDays(-1).Month(); pre.Year() > first {
			first = pre.Year()
		}
		if opening.Start.Year() > last {
			last = opening.Start.Year()
		}
	}
	return first, last
}

// parseHealthModes records --health-mode for every year aga computes from
// the first ZUS status to the books start
func (o *booksInitOptions) parseHealthModes(from books.Month, opening *books.Opening) ([]books.HealthMode, error) {
	if o.healthMode == "" {
		return nil, nil
	}
	mode, err := healthModeValue(o.healthMode)
	if err != nil {
		return nil, err
	}
	first, last := healthModeYears(from, opening)
	var out []books.HealthMode
	for y := first; y <= last; y++ {
		h := books.HealthMode{Schema: books.SchemaHealthMode, Year: y, Mode: mode, RecordedOn: booksToday()}
		if probs := h.Validate(); len(probs) > 0 {
			return nil, problemsError(probs)
		}
		out = append(out, h)
	}
	return out, nil
}

// parseOpening builds the opening from --start and the opening balances
func (o *booksInitOptions) parseOpening() (*books.Opening, error) {
	if o.start == "" {
		if o.registerLastLP != 0 || o.ytdRevenue != "0" || o.pitCarry != "0" || o.vatCarryIn != "0" || o.prevYearAfter != "" || o.prevYearHealth != "" || o.ytdHealth != "" || o.ytdSocialPaid != "0" || o.domesticSalesYTD != "" {
			return nil, i18n.Errorf("--register-last-lp, --pit-carry, --vat-carry-in, --domestic-sales-ytd and the --ytd-* and --prev-year-* flags need --start")
		}
		return nil, nil
	}
	start, err := books.ParseMonth(o.start)
	if err != nil {
		return nil, err
	}
	ytd, err := decimal.NewFromString(o.ytdRevenue)
	if err != nil {
		return nil, i18n.Errorf("invalid --ytd-revenue %q", o.ytdRevenue)
	}
	carry, err := decimal.NewFromString(o.pitCarry)
	if err != nil {
		return nil, i18n.Errorf("invalid --pit-carry %q", o.pitCarry)
	}
	vatCarry, err := decimal.NewFromString(o.vatCarryIn)
	if err != nil || !vatCarry.Equal(vatCarry.Truncate(0)) {
		return nil, i18n.Errorf("invalid --vat-carry-in %q: whole PLN", o.vatCarryIn)
	}
	opening := &books.Opening{Schema: books.SchemaOpening, Start: start, RegisterLastLP: o.registerLastLP,
		YTDRevenue: books.NewMoney(ytd), PITCarry: books.NewMoney(carry), VATCarryIn: books.NewWholePLN(vatCarry)}
	amount := func(flag, value string) (*books.Money, error) {
		if value == "" {
			return nil, nil
		}
		d, err := decimal.NewFromString(value)
		if err != nil {
			return nil, i18n.Errorf("invalid --%s %q", flag, value)
		}
		m := books.NewMoney(d)
		return &m, nil
	}
	if opening.PrevYearRevenueAfterSocial, err = amount("prev-year-revenue-after-social", o.prevYearAfter); err != nil {
		return nil, err
	}
	if opening.DomesticSalesYTD, err = amount("domestic-sales-ytd", o.domesticSalesYTD); err != nil {
		return nil, err
	}
	if opening.YTDHealthDeclared, err = amount("ytd-health-declared", o.ytdHealth); err != nil {
		return nil, err
	}
	ytdSocial, err := amount("ytd-social-paid", o.ytdSocialPaid)
	if err != nil {
		return nil, err
	}
	opening.YTDSocialPaid = *ytdSocial
	if probs := opening.Validate(); len(probs) > 0 {
		return nil, problemsError(probs)
	}
	return opening, nil
}

// run creates the books in dir, found through source
func (o *booksInitOptions) run(ctx context.Context, dir, source string, in booksInitInput, s ioStreams) error {
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return i18n.Errorf("%s is not empty: run books init in an empty directory, or name one with --books-dir or AGA_BOOKS_DIR", absPath(dir))
	}
	settings := in.settings
	files := map[string][]byte{}
	data, err := books.MarshalDocument(settings)
	if err != nil {
		return err
	}
	files[books.SettingsFile] = data
	if files[books.ConfigFile], err = books.MarshalDocument(in.config); err != nil {
		return err
	}
	if files[books.ZUSStatusPath(in.zus.From)], err = books.MarshalDocument(in.zus); err != nil {
		return err
	}
	if in.opening != nil {
		if files[books.OpeningFile], err = books.MarshalDocument(in.opening); err != nil {
			return err
		}
	}
	if v := in.vatStatus; v != nil {
		if files[books.VATStatusPath(v.From)], err = books.MarshalDocument(*v); err != nil {
			return err
		}
	}
	for _, h := range in.healthModes {
		if files[books.HealthModePath(h.Year)], err = books.MarshalDocument(h); err != nil {
			return err
		}
	}
	if m := in.pitMethod; m != nil {
		if files[books.PITMethodPath(m.Year)], err = books.MarshalDocument(m); err != nil {
			return err
		}
	}
	if h := in.healthDeclared; h != nil {
		if files[books.HealthDeclaredPath(h.Year)], err = books.MarshalDocument(*h); err != nil {
			return err
		}
	}
	var paramsYears []string
	for _, p := range in.params {
		if files[books.ParamsPath(p.Year)], err = books.MarshalDocument(p); err != nil {
			return err
		}
		paramsYears = append(paramsYears, strconv.Itoa(p.Year))
	}
	// the first commit holds the derived files too, as every later commit
	// does, so books verify passes on books straight from init
	derive := func(r *repo.Repo) (map[string][]byte, error) {
		state, err := loadBooks(r)
		if err != nil {
			return nil, err
		}
		return state.ledger.Derived()
	}
	r, err := repo.InitWith(ctx, dir, files, derive)
	if err != nil {
		return i18n.Errorf("failed to create books: %w", err)
	}

	p := cli.PainterFor(s.out)
	fmt.Fprint(s.out, p.Marked(i18n.Sprintf("✓ Books created at %s\n", r.Dir())))
	if w := oneDriveWarning(r.Dir()); w != "" {
		cli.FprintWarning(s.out, w)
	}
	fprintLabeled(s.out, p, i18n.Sprintf("ZUS status: %s from %s\n", books.ZUSTypeName(in.zus.Type), in.zus.From))
	if v := in.vatStatus; v != nil {
		fprintLabeled(s.out, p, i18n.Sprintf("VAT status: exempt (art. 113) from %s; VAT-UE without JPK_V7M, and aga books vat-status records a change\n", v.From))
	} else if line := vatFilingLine(in.settings, in.firstMonth()); line != "" {
		fprintLabeled(s.out, p, line)
	}
	if sp := in.settings.Periods[0]; in.vatStatus == nil && sp.VATMethod == books.VATCash && in.settings.VATRegistration.IsZero() {
		cli.FprintWarning(s.out, i18n.Sprintf("with the cash method, give the month of your VAT registration (--vat-registration YYYY-MM): a small taxpayer on the cash method files VAT monthly for 12 months from it, and for quarters after them (art. 99 ust. 2, 3a); aga reminds you when they end"))
	}
	fprintLabeled(s.out, p, i18n.Sprintf("Language: %s, saved in config.json; aga config language en|pl changes it\n", in.config.Language))
	if m := in.pitMethod; m != nil {
		fprintLabeled(s.out, p, i18n.Sprintf("PIT method: %s from %d\n", m.Method, m.Year))
	}
	if len(paramsYears) > 0 {
		i18n.Fprintf(s.out, "ZUS parameters %s: aga's figures, check them against the ZUS announcements\n", strings.Join(paramsYears, ", "))
	}
	if in.opening != nil {
		i18n.Fprintf(s.out, "Books start in %s: import earlier invoices only if they are paid from %s on.\n", in.opening.Start, in.opening.Start)
	}
	fmt.Fprintln(s.out)
	if source == "--books-dir" {
		dir := userShell.path(r.Dir())
		i18n.Fprintf(s.out, "Run books commands in %s, or set %s\n", dir, userShell.assign(booksDirEnv, dir))
	}
	fprintProse(s.out, i18n.Sprintf("Next: aga next   # what to do now, with example inputs and commands\n"))
	return nil
}

// problemsError turns validation problems into one error
func problemsError(probs []books.Problem) error {
	var msgs []string
	for _, p := range probs {
		msgs = append(msgs, books.ProblemText(p))
	}
	return i18n.Errorf("invalid input:\n  %s", strings.Join(msgs, "\n  "))
}

// jpk builds the jpk block of the settings from the flags, nil without any
func (o *booksInitOptions) jpk() (*books.JPKTaxpayer, error) {
	if o.firstName == "" && o.surname == "" && o.birthDate == "" && o.taxOffice == "" {
		return nil, nil
	}
	j := &books.JPKTaxpayer{FirstName: strings.TrimSpace(o.firstName), Surname: strings.TrimSpace(o.surname), TaxOfficeCode: o.taxOffice}
	if o.birthDate != "" {
		d, err := books.ParseDate(o.birthDate)
		if err != nil {
			return nil, err
		}
		j.BirthDate = &d
	}
	if err := j.Check(false); err != nil {
		return nil, err
	}
	return j, nil
}

// vatFilingLine says how the books file VAT: quarterly from the books' first
// month (with --business-start the settings may start earlier), or on
// the cash method when the 12 months of monthly filing from the VAT
// registration end; empty for books filing monthly on the accrual method
func vatFilingLine(st books.Settings, first books.Month) string {
	sp := st.Periods[0]
	end := st.VATRegistration.FirstDay().AddMonths(11).Month()
	switch {
	case sp.Filing() == books.VATFilingQuarterly:
		return i18n.Sprintf("VAT filing: quarterly (JPK_V7K) from %s\n", first)
	case sp.VATMethod == books.VATCash && !st.VATRegistration.IsZero():
		return i18n.Sprintf("VAT filing: monthly; with the cash method the 12 months from the VAT registration in %s end with %s, and aga reminds you before then\n", st.VATRegistration, end)
	}
	return ""
}
