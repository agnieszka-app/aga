package books

import (
	"sort"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/nip"

	"github.com/shopspring/decimal"
)

// Converted is an amount in invoice currency with its PLN value at one rate
type Converted struct {
	Amount Money  `json:"amount"`
	Rate   FXRate `json:"rate"`
	PLN    Money  `json:"pln"`
}

// rateDate is the reference date of the portion's rate: its tax point, or
// the issue date of an invoice issued before it (RateDate)
func (p VATPortion) rateDate() Date {
	if !p.RateDate.IsZero() {
		return p.RateDate
	}
	return p.TaxPoint
}

// VATPortion is the part of an invoice that becomes taxable on one date. For
// services to EU businesses there is one portion, at completion (art. 19a
// ust. 1, 3); the list form and Cause stay for the period/v1 contract.
type VATPortion struct {
	TaxPoint Date   `json:"tax_point"`
	Period   Month  `json:"period"`
	Cause    string `json:"cause"` // always completion
	Amount   Money  `json:"amount"`
	// RateDate is the reference date of an np sale's rate when it is not the
	// tax point: its issue date, when the invoice was issued before its
	// services ended (art. 31a ust. 2)
	RateDate Date `json:"rate_date,omitzero"`
	// Rate and PLN are set once a rate is available for the rate's date
	Rate *FXRate `json:"rate,omitempty"`
	PLN  *Money  `json:"pln,omitempty"`
	// Rates are a domestic sale's net and VAT per rate in the portion, in
	// PLN, the currency of every domestic invoice; an np sale has none
	Rates []RateVAT `json:"rates,omitempty"`
}

// Sale is an invoice as replay sees it: the stored facts joined with everything
// recorded about it, and the derived tax periods and PLN amounts
type Sale struct {
	Invoice    SaleInvoice `json:"invoice"`
	Meta       ImportMeta  `json:"meta"`
	KSeFNumber string      `json:"ksef_number,omitempty"`
	// Rates is the item rate record; nil for a legacy sale (see itemRates)
	Rates *SaleRates `json:"-"`
	// BuyerStatus is a domestic sale's buyer on the white list for the day
	// its service ended; nil until recorded
	BuyerStatus *BuyerStatus `json:"-"`
	// ItemRates is the ryczałt rate of every item as the books apply it
	ItemRates []ItemRate `json:"rates,omitempty"`
	Payments  []Payment  `json:"payments"`
	Paid      Money      `json:"paid"`
	// VATPayments are the payments of a Polish sale in another currency's
	// VAT in PLN, apart from Payments, which are in the invoice's currency;
	// PaidVATPLN is their sum
	VATPayments []VATPayment `json:"vat_payments,omitempty"`
	PaidVATPLN  Money        `json:"paid_vat_pln,omitzero"`
	// PITPeriod, PIT and PITByRate are the revenue of an accrual sale; a
	// kasowy PIT sale has PITPortions instead
	PITPeriod Month      `json:"pit_period,omitzero"`
	PIT       *Converted `json:"pit,omitempty"`
	// PITByRate is the PLN revenue of PIT split by ryczałt rate, highest
	// rate first
	PITByRate []RateAmount `json:"pit_by_rate,omitempty"`
	// PITMethod is cash for a sale under kasowy PIT, empty under accrual
	PITMethod string `json:"pit_method,omitempty"`
	// PITPortions are the revenue of a kasowy PIT sale: each payment in the
	// books
	PITPortions []PITPortion `json:"pit_portions,omitempty"`
	VAT         []VATPortion `json:"vat"`
	// LimitNet is an exempt sale's net in PLN as the art. 113 limit counts
	// it: at NBP's rate for its art. 31a day (VATRateDate), as a taxed
	// sale's base would be; nil for another sale and while the rate is missing
	LimitNet *Converted `json:"limit_net,omitempty"`
	// FXDifferences are the realized exchange differences (różnice kursowe),
	// one per payment; they are PIT revenue in the payment month
	FXDifferences []FXDifference `json:"fx_differences"`
	// Corrections are the correction invoices of the sale, in the order they
	// were issued
	Corrections []BookedCorrection `json:"corrections,omitempty"`

	// fxIncomplete is set when a payment's rate is missing, so its difference
	// is unknown
	fxIncomplete map[Month]bool
}

// FXDifference is the realized exchange difference of one payment: the paid
// amount at the rate for the payment date minus the same amount at the rate
// the invoice revenue was converted at
type FXDifference struct {
	PaymentDate Date    `json:"payment_date"`
	Amount      Money   `json:"amount"`
	Rate        *FXRate `json:"rate,omitempty"`
	PLN         *Money  `json:"pln,omitempty"`
	Difference  Money   `json:"difference"`
	// ByRate is the difference split by the invoice's net per ryczałt rate
	ByRate []RateAmount `json:"by_rate,omitempty"`
	// SetBy and Reason come from the payment's stored block: "you" for a
	// difference the user set, which has no rate or PLN value
	SetBy  string `json:"set_by,omitempty"`
	Reason string `json:"reason,omitempty"`
	// Computed is aga's figure for a difference the user set, when it
	// differs
	Computed *Money `json:"computed,omitempty"`
}

// RevenueDate is the end of the service period: the accrual PIT revenue date
// (art. 14 ust. 1e ustawy o PIT for services settled in periods) and the VAT
// tax point of a service to an EU business
func (s Sale) RevenueDate() Date { return s.Invoice.ServicePeriod.To }

// causes of a PIT portion
const (
	PITCompletion = "completion"
	PITPayment    = "payment"
	PITDeadline   = "deadline"
)

// PITPortion is the part of a sale that is PIT revenue on one date: the whole
// invoice at completion under accrual; each payment, and the balance unpaid at
// the two-year deadline, under kasowy PIT. Rate and PLN are nil while the rate
// is missing
type PITPortion struct {
	Date   Date         `json:"date"`
	Period Month        `json:"period"`
	Cause  string       `json:"cause"`
	Amount Money        `json:"amount"`
	Rate   *FXRate      `json:"rate,omitempty"`
	PLN    *Money       `json:"pln,omitempty"`
	ByRate []RateAmount `json:"by_rate,omitempty"`
	// PaymentSeq is the payment a payment portion comes from
	PaymentSeq int `json:"payment_seq,omitempty"`
}

// pitPortions are the parts of the sale that are PIT revenue: under accrual
// one completion portion, without a rate while PIT is not converted
func (s Sale) pitPortions() []PITPortion {
	if s.PITMethod == PITCash {
		return s.PITPortions
	}
	p := PITPortion{Date: s.RevenueDate(), Period: s.PITPeriod, Cause: PITCompletion, Amount: s.Invoice.NetTotal, ByRate: s.PITByRate}
	if s.PIT != nil {
		rate, pln := s.PIT.Rate, s.PIT.PLN
		p.Rate, p.PLN = &rate, &pln
	}
	return []PITPortion{p}
}

// Closed is what replay needs to know about a closed month, taken from its
// latest snapshot: the frozen register entries, the filed VAT rows and the
// expected ZUS DRA
type Closed struct {
	Month       Month
	Version     int
	InputCommit string
	InputsHash  string
	Register    []RegisterEntry
	VATRows     []JPKRow
	ZUS         *ZUSMonth
	// PIT is the filed PPE
	PIT *PITMonth
	// ImportRows and PurchaseRows are the filed purchase rows
	ImportRows   []ImportRow
	PurchaseRows []PurchaseRow
	// P39, P54 and CarriedOut (P_62) are the filed surplus chain
	P39, P54, CarriedOut WholePLN
	// LedgerOnly is a quarterly month 1 or 2: its file has no declaration,
	// so it filed no part of the surplus chain
	LedgerOnly bool
	// Quarter is a quarterly month 3, whose declaration, Declared as filed,
	// is the quarter's: a change in any of its months can move it
	Quarter  bool
	Declared JPKV7MDeclaration
	// VATUE are the VAT-UE part E rows as the snapshot stored them
	VATUE []VATUEService
	// Exempt is the snapshot's vat.exempt: closed exempt from VAT all month,
	// with no JPK_V7M
	Exempt bool
	// VATDue is the VAT to pay the snapshot's JPK_V7M declared (P_51)
	VATDue WholePLN
	// VAT9M is the VAT-9M as the snapshot stored it: nil when it had none,
	// at zero after a korekta to zero
	VAT9M *VAT9MMonth
}

// Ledger is the result of a replay
type Ledger struct {
	// JPKFiled is the latest JPK_EWP file written for each year, set by the
	// caller from jpk/; replay and the derived files never read it
	JPKFiled map[int]JPKFiled
	// JPKV7M are the JPK_V7M files written for each month, oldest version
	// first, set by the caller from jpk/; replay and the derived files never
	// read them
	JPKV7M map[Month][]JPKV7MRecord
	// VATUE are the VAT-UE and VAT-UEK files written for each month, oldest
	// version first, set by the caller from jpk/; replay and the derived
	// files never read them
	VATUE map[Month][]VATUERecord
	// VAT9MRecords are the VAT-9M files written for each month, oldest
	// version first, set by the caller from jpk/; replay and the derived
	// files never read them
	VAT9MRecords map[Month][]VAT9MRecord
	// ZUSDRA are the KEDU files written for each month's ZUS DRA, oldest
	// version first, set by the caller from zus/; replay and the derived
	// files never read them
	ZUSDRA map[Month][]ZUSDRARecord

	Settings  *Settings
	Params    map[int]Params
	Sales     []Sale
	Purchases []Purchase
	// DomesticPurchases are the invoices from Polish suppliers
	DomesticPurchases []DomesticBuy
	// VATRefunds are the refund records by month
	VATRefunds map[Month]VATRefund
	// HealthModes are the health contribution modes by year
	HealthModes map[int]HealthMode
	// HealthDeclared are the health contributions declared for a whole year
	// before the books, by year
	HealthDeclared map[int]HealthDeclared
	// PITMethods are the PIT method records by their first year
	PITMethods  map[int]PITMethod
	ZUS         []ZUSPayment
	Corrections []Correction
	Closed      []Closed
	// Open lists the open months in order: from the month after the last closed
	// one to the latest month any input refers to
	Open       []Month
	Register   map[int][]RegisterEntry
	InputsHash string
	Problems   []Problem
	// Opening is the books start and opening balances; nil when the books
	// cover everything their inputs refer to
	Opening     *Opening
	Adjustments []RegisterAdjustment
	// ZUSStatuses are the zus-status records, ordered by From
	ZUSStatuses []ZUSStatus
	// VATStatuses are the vat-status records, ordered by From; none means
	// active (czynny) from the books' start
	VATStatuses []VATStatus
	// ZUSHolidays are the wakacje składkowe records by year
	ZUSHolidays map[int]ZUSHoliday

	diffs         []difference
	purchaseDiffs []purchaseDifference
	kindDiffs     []kindDifference
	carryDiffs    []carryDifference
	quarterDiffs  []quarterDifference
	vat9MDiffs    []vat9MDifference
	sideDiffs     []sideDifference
	// chain is the carried VAT surplus of each month, computed once
	chain map[Month]vatChain
}

// inBooks reports whether month m is covered by the books: always without an
// opening, else from its start month on
func (l *Ledger) inBooks(m Month) bool {
	return l.Opening == nil || !m.Before(l.Opening.Start)
}

// CheckInBooks refuses a month before the books' first month (the opening's
// start, else the first settings period): its register, its files and its
// figures belong to the earlier bookkeeping, even when the settings cover it
// so that its ZUS DRA is computed
func (l *Ledger) CheckInBooks(m Month) error {
	first := l.booksFirstDay()
	if first.IsZero() || !m.Before(first.Month()) {
		return nil
	}
	return i18n.Errorf("%s is before the books start %s", m, first.Month())
}

// IsClosed reports whether m has a closed snapshot
func (l *Ledger) IsClosed(m Month) bool {
	for _, c := range l.Closed {
		if c.Month == m {
			return true
		}
	}
	return false
}

// Replay derives the ledger from the inputs and the closed months. It reads
// nothing else: no network, no clock, no git.
func Replay(in Inputs, loadProblems []Problem, closed []Closed) *Ledger {
	l := &Ledger{
		Settings:       in.Settings,
		Params:         in.Params,
		ZUS:            sortedZUS(in.ZUS),
		Corrections:    in.Corrections,
		Closed:         sortedClosed(closed),
		InputsHash:     in.Hash,
		Problems:       append([]Problem(nil), loadProblems...),
		Opening:        in.Opening,
		Adjustments:    in.Adjustments,
		ZUSStatuses:    sortedZUSStatuses(in.ZUSStatuses),
		VATStatuses:    sortedVATStatuses(in.VATStatuses),
		VATRefunds:     map[Month]VATRefund{},
		HealthModes:    map[int]HealthMode{},
		HealthDeclared: map[int]HealthDeclared{},
		PITMethods:     map[int]PITMethod{},
		ZUSHolidays:    map[int]ZUSHoliday{},
	}
	for _, h := range in.HealthModes {
		l.HealthModes[h.Year] = h
	}
	for _, h := range in.HealthDeclared {
		l.HealthDeclared[h.Year] = h
	}
	for _, h := range in.ZUSHolidays {
		l.ZUSHolidays[h.Month.Year()] = h
	}
	for _, m := range in.PITMethods {
		l.PITMethods[m.Year] = m
	}
	for _, r := range in.VATRefunds {
		l.VATRefunds[r.Month] = r
	}

	l.joinSales(in)
	l.joinSaleCorrections(in)
	l.checkOverpayments()
	l.checkPITOverrides()
	l.joinPurchases(in)
	taken := map[string]bool{}
	for _, p := range l.Purchases {
		taken[p.ID] = true
	}
	l.joinDomestic(in, taken)
	l.joinPurchasePayments(in)
	l.linkCorrections()
	l.splitDomestic()
	l.splitPurchases()
	l.checkStart()
	l.Open = openMonths(l)
	for i := range l.Sales {
		l.convert(&l.Sales[i], in.FX)
	}
	for i := range l.Purchases {
		l.convertPurchase(&l.Purchases[i], in.FX)
	}
	l.checkSaleCorrections()
	l.buildChain()
	l.checkExemptVAT()
	l.checkVAT9MByHand()
	l.diffs = l.findDifferences()
	l.checkCashMarker()
	l.checkExchangeRate(in.FX)
	l.checkVATInCurrency()
	l.purchaseDiffs = l.findPurchaseDifferences()
	l.kindDiffs = l.findKindDifferences()
	l.carryDiffs = l.findCarryDifferences()
	l.quarterDiffs = l.findQuarterDifferences()
	l.vat9MDiffs = l.findVAT9MDifferences()
	l.sideDiffs = l.findSideDifferences()
	l.Register = buildRegister(l)
	l.checkRateRevenue()
	l.checkZUSStatuses()
	l.checkVATStatuses()
	l.checkVATLimit()
	l.checkVATStatusNotes()
	l.checkZUSHolidays()
	l.previousYearCheck()
	l.healthDeclaredCheck()
	l.checkClosedZUS()
	l.checkClosedPPE()
	l.rescopeProblems()
	l.Problems = sortProblems(l.Problems)
	return l
}

// settingsCashSince is the settings' vat_cash_since; zero without one
func (l *Ledger) settingsCashSince() Month {
	if l.Settings == nil {
		return Month{}
	}
	return l.Settings.VATCashSince
}

// checkStart reports inputs that contradict the books start
func (l *Ledger) checkStart() {
	// the books' first month, the opening's start or else the first settings
	// period, files a whole quarter when it files quarterly
	if first := l.booksFirstDay(); !first.IsZero() {
		start := first.Month()
		if l.Settings != nil && l.Settings.Quarterly(start) && !start.IsQuarterStart() {
			l.problem(KindBeforeStart, i18n.M("settings"), start.String(),
				i18n.M("the books start %s inside a quarter filed quarterly (vat_filing): the quarter's VAT-7K needs its months before the books, which aga does not have; start the quarterly settings period with the next quarter, and file this quarter's declaration with the program that holds its first months", start))
		}
	}
	// vat_cash_since covers months before the books only
	if since := l.settingsCashSince(); !since.IsZero() {
		switch {
		case l.Opening == nil:
			l.problem(KindInvalidInput, i18n.M("settings"), "",
				i18n.M("vat_cash_since %s is for books with an opening (books init --start): it gives the VAT method of months before the books; record the cash method of months in the books as a settings period", since))
		case !since.Before(l.Opening.Start):
			l.problem(KindInvalidInput, i18n.M("settings"), "",
				i18n.M("vat_cash_since %s is not before the books start %s: it gives the VAT method of months before the books; the settings periods give it from %s on", since, l.Opening.Start, l.Opening.Start))
		}
	}
	if l.Opening == nil {
		return
	}
	start := l.Opening.Start
	for _, c := range l.Closed {
		if c.Month.Before(start) {
			l.problem(KindStartAfterClosed, i18n.M("opening"), "", i18n.M("the books start %s is after closed month %s", start, c.Month))
		}
	}
	for _, a := range l.Adjustments {
		if !l.inBooks(a.Date.Month()) {
			l.problem(KindBeforeStart, i18n.M("adjustment %s %s", a.Date, a.Document), start.String(),
				i18n.M("dated before the books start %s", start))
		}
	}
}

// rescopeProblems moves problems of months before the books start to the
// start month, where they can block closing; months before the start are
// never shown or closed
func (l *Ledger) rescopeProblems() {
	if l.Opening == nil {
		return
	}
	for i, p := range l.Problems {
		if p.Period == "" {
			continue
		}
		if m, err := ParseMonth(p.Period); err == nil && !l.inBooks(m) {
			l.Problems[i].Period = l.Opening.Start.String()
		}
	}
}

// lastLP returns the highest register lp used in year before any fresh
// entries: the closed months' entries and, in the start year, the lp carried
// in from bookkeeping kept before the books
func (l *Ledger) lastLP(year int) int {
	last := 0
	for _, c := range l.Closed {
		for _, e := range c.Register {
			if e.RevenueDate.Time().Year() == year && e.LP > last {
				last = e.LP
			}
		}
	}
	if l.Opening != nil && l.Opening.Start.Year() == year && l.Opening.RegisterLastLP > last {
		last = l.Opening.RegisterLastLP
	}
	return last
}

// problem records a problem; subject is a string or an i18n.Msg
func (l *Ledger) problem(kind string, subject any, period string, msg i18n.Msg) {
	l.Problems = append(l.Problems, newProblem(kind, subject, period, msg))
}

// korektaProblem is a problem that only a korekta of closed month m clears
// (period amend). It blocks closing every month, so its period stays empty;
// KorektaOf names m, so the korekta's own JPK_V7M is not blocked by it.
func (l *Ledger) korektaProblem(kind string, subject any, m Month, msg i18n.Msg) {
	p := newProblem(kind, subject, "", msg)
	p.KorektaOf = m.String()
	l.Problems = append(l.Problems, p)
}

// joinSales attaches KSeF numbers and payments to invoices and checks the
// cross-document rules
func (l *Ledger) joinSales(in Inputs) {
	byNumber := map[string]int{}
	for _, stored := range in.Sales {
		inv := stored.Invoice
		if _, dup := byNumber[inv.Number]; dup {
			l.problem(KindDuplicateInvoice, i18n.M("invoice %s", inv.Number), "", i18n.M("imported more than once"))
			continue
		}
		byNumber[inv.Number] = len(l.Sales)
		l.Sales = append(l.Sales, Sale{
			Invoice:       inv,
			Meta:          stored.Meta,
			Rates:         stored.Rates,
			BuyerStatus:   stored.BuyerStatus,
			PITPeriod:     inv.ServicePeriod.To.Month(),
			Paid:          NewMoney(decimal.Zero),
			FXDifferences: []FXDifference{},
		})
		l.checkSeller(inv)
	}

	for _, k := range in.KSeF {
		i, ok := byNumber[k.Invoice]
		if !ok {
			l.problem(KindUnknownInvoice, i18n.M("KSeF number %s", k.KSeFNumber), "", i18n.M("refers to unknown invoice %s", k.Invoice))
			continue
		}
		l.Sales[i].KSeFNumber = k.KSeFNumber
	}

	for _, p := range in.Payments {
		if p.ForPurchase() {
			continue // joinPurchases takes it
		}
		i, ok := byNumber[p.Invoice]
		if !ok {
			l.problem(KindUnknownInvoice, i18n.M("payment %s", p.Date), "", i18n.M("refers to unknown invoice %s", p.Invoice))
			continue
		}
		sale := &l.Sales[i]
		vat := p.Part == PaymentPartVAT
		switch {
		case vat && !sale.Invoice.ForeignCurrency():
			l.problem(KindPaymentCurrency, i18n.M("invoice %s", p.Invoice), "", i18n.M("payment of %s is VAT in PLN (part vat), which only a Polish invoice in another currency than PLN takes", p.Date))
			continue
		case !vat && p.Currency != sale.Invoice.Currency:
			l.problem(KindPaymentCurrency, i18n.M("invoice %s", p.Invoice), "", i18n.M("payment of %s is in %s, the invoice in %s", p.Date, p.Currency, sale.Invoice.Currency))
			continue
		}
		if msg, ok := l.beforeInvoice(sale.Invoice, p.Date); ok {
			l.problem(KindInvalidInput, i18n.M("invoice %s", p.Invoice), p.Date.Month().String(), msg)
			continue
		}
		if vat {
			sale.VATPayments = append(sale.VATPayments, VATPayment{Date: p.Date, Seq: p.Seq, AmountPLN: p.Amount})
			sale.PaidVATPLN = NewMoney(sale.PaidVATPLN.Add(p.Amount.Decimal))
			continue
		}
		sale.Payments = append(sale.Payments, p)
		sale.Paid = NewMoney(sale.Paid.Add(p.Amount.Decimal))
	}

	for i := range l.Sales {
		s := &l.Sales[i]
		sort.Slice(s.Payments, func(a, b int) bool {
			pa, pb := s.Payments[a], s.Payments[b]
			if pa.Date != pb.Date {
				return pa.Date.Before(pb.Date)
			}
			return pa.Seq < pb.Seq
		})
		sort.Slice(s.VATPayments, func(a, b int) bool {
			pa, pb := s.VATPayments[a], s.VATPayments[b]
			if pa.Date != pb.Date {
				return pa.Date.Before(pb.Date)
			}
			return pa.Seq < pb.Seq
		})
	}
	sort.Slice(l.Sales, func(a, b int) bool { return l.Sales[a].Invoice.Number < l.Sales[b].Invoice.Number })
}

func (l *Ledger) checkSeller(inv SaleInvoice) {
	if l.Settings == nil {
		return
	}
	seller, err1 := nip.Validate(inv.Seller.NIP)
	taxpayer, err2 := nip.Validate(l.Settings.TaxpayerNIP)
	if err1 == nil && err2 == nil && seller != taxpayer {
		l.problem(KindForeignSeller, i18n.M("invoice %s", inv.Number), inv.ServicePeriod.To.Month().String(),
			i18n.M("seller NIP %s is not the taxpayer NIP %s", seller, taxpayer))
	}
}

// openMonths runs from the month after the last closed one (or the books
// start, or the earliest month any input refers to) to the latest month any
// input refers to; inputs dated before the books start never open a month
func openMonths(l *Ledger) []Month {
	var months []Month
	add := func(m Month) {
		if l.inBooks(m) {
			months = append(months, m)
		}
	}
	for _, s := range l.Sales {
		add(s.RevenueDate().Month())
		for _, p := range s.allPayments() {
			add(p.Date.Month())
		}
		for _, b := range s.Corrections {
			add(b.Correction.IssueDate.Month())
		}
	}
	for _, p := range l.Purchases {
		add(p.Invoice.IssueDate.Month())
		// payment months, and the service end when an unpaid rest is taxed
		// there; a subscription paid up front opens no later months
		for _, pt := range p.Portions {
			add(pt.Period)
		}
		for _, pay := range p.Payments {
			add(pay.Date.Month())
		}
	}
	for _, d := range l.DomesticPurchases {
		add(d.Invoice.IssueDate.Month())
		for _, pt := range d.Portions {
			add(pt.Period)
		}
	}
	for _, r := range l.VATRefunds {
		add(r.Month)
	}
	for _, z := range l.ZUS {
		add(z.ForMonth)
		add(z.Date.Month())
	}
	for _, c := range l.Corrections {
		add(c.DecidedOn.Month())
	}
	for _, a := range l.Adjustments {
		add(a.Date.Month())
	}
	if len(months) == 0 && len(l.Closed) == 0 && l.Opening == nil {
		return nil
	}

	var first, last Month
	for _, m := range months {
		if first.IsZero() || m.Before(first) {
			first = m
		}
		if last.IsZero() || last.Before(m) {
			last = m
		}
	}
	if l.Opening != nil {
		first = l.Opening.Start
	}
	if n := len(l.Closed); n > 0 && !l.Closed[n-1].Month.Next().Before(first) {
		first = l.Closed[n-1].Month.Next()
	}
	if last.IsZero() || last.Before(first) {
		last = first
	}

	var open []Month
	for m := first; !last.Before(m); m = m.Next() {
		open = append(open, m)
	}
	return open
}

// lastOpen returns the last open month, or the zero month
func (l *Ledger) lastOpen() Month {
	if len(l.Open) == 0 {
		return Month{}
	}
	return l.Open[len(l.Open)-1]
}

// convert fills the PIT conversion and the VAT portions of a sale
func (l *Ledger) convert(s *Sale, fx []FXRates) {
	subject := i18n.M("invoice %s", s.Invoice.Number)
	revenue := s.RevenueDate()

	// a pre-start invoice follows the settings in force when the books start
	settingsMonth := s.PITPeriod
	if !l.inBooks(settingsMonth) {
		settingsMonth = l.Opening.Start
	}
	if _, ok := l.settingsFor(settingsMonth); !ok {
		l.problem(KindMissingSettings, subject, settingsMonth.String(), i18n.M("no settings in force in %s", settingsMonth))
		return
	}

	s.ItemRates = l.itemRates(*s)
	if l.pitMethodOf(*s) == PITCash {
		s.PITMethod, s.PITPeriod = PITCash, Month{}
		l.cashPortions(s, fx)
	} else {
		if l.needsRevenueRate(*s) {
			if rate, prob := l.rate(fx, s.Invoice.Currency, revenue, s.PITPeriod); prob == nil {
				s.PIT = &Converted{Amount: s.Invoice.NetTotal, Rate: rate, PLN: toPLN(s.Invoice.NetTotal, rate)}
				s.PITByRate = convertByRate(rateNets(s.Invoice, s.ItemRates), rate, s.PIT.PLN)
			}
		}
		l.fxDifferences(s, fx)
	}

	s.VAT = l.vatPortions(*s)
	for i := range s.VAT {
		p := &s.VAT[i]
		// tax points beyond the open months are not due yet; their rate may not
		// even be published. Tax points before the books start were settled
		// by the bookkeeping kept before.
		if l.lastOpen().Before(p.Period) || !l.inBooks(p.Period) {
			continue
		}
		// a domestic portion's amount and rates are PLN already, also on an
		// invoice in another currency, whose VAT in PLN is printed
		currency := s.Invoice.Currency
		if s.Invoice.PolishBuyer() {
			currency = "PLN"
		}
		if rate, prob := l.rate(fx, currency, p.rateDate(), p.Period); prob == nil {
			pln := toPLN(p.Amount, rate)
			p.Rate, p.PLN = &rate, &pln
		}
	}
	if m := revenue.Month(); s.Invoice.Exempt() && l.inBooks(m) && !l.lastOpen().Before(m) {
		if rate, prob := l.rate(fx, s.Invoice.Currency, s.Invoice.VATRateDate(false), m); prob == nil {
			s.LimitNet = &Converted{Amount: s.Invoice.NetTotal, Rate: rate, PLN: toPLN(s.Invoice.NetTotal, rate)}
		}
	}
	l.convertCorrections(s)
}

// pitDeadline is the day kasowy PIT revenue arises at the latest: two years
// after the invoice was issued (art. 14c ust. 2 pkt 1); an invoice of 29
// February counts to 28 February
func pitDeadline(issued Date) Date {
	t := issued.Time()
	day := t.Day()
	if t.Month() == time.February && day == 29 {
		day = 28
	}
	return NewDate(t.Year()+2, t.Month(), day)
}

// cashPortions makes each payment of a kasowy PIT sale revenue on its date,
// up to the net total, at the NBP rate of the business day before it (art.
// 14c ust. 2–3, art. 11a ustawy o PIT); such a payment has no exchange
// difference. What is unpaid at the two-year deadline becomes revenue then,
// once the books reach its month, and a later payment of it gives only an
// exchange difference against the deadline rate (art. 24c, applied to
// ryczałt by art. 6 ust. 1c). Payments before the books start lower the
// balance and stay with the bookkeeping kept before
func (l *Ledger) cashPortions(s *Sale, fx []FXRates) {
	subject := i18n.M("invoice %s", s.Invoice.Number)
	weights := rateNets(s.Invoice, s.ItemRates)
	deadline := pitDeadline(s.Invoice.IssueDate)
	// payments count against what the buyer owes; on a domestic invoice
	// each is revenue for its share of the net (revenue excludes the VAT); on
	// one in another currency each is revenue for its net (paymentNets), and
	// what remains is the net
	foreign := s.Invoice.ForeignCurrency()
	remaining := s.Invoice.Gross().Decimal
	shares := netShares{net: s.Invoice.NetTotal.Decimal, gross: remaining, share: s.Invoice.PolishVAT() && !foreign}
	if foreign {
		remaining = s.Invoice.NetTotal.Decimal
	}
	paid := s.cashPaid()
	s.PITPortions = []PITPortion{}
	var late []int
	for i, p := range s.Payments {
		if p.Date.After(deadline) {
			late = append(late, i)
			continue
		}
		if !remaining.IsPositive() {
			continue
		}
		part := decimal.Min(paid[i], remaining)
		remaining = remaining.Sub(part)
		if !part.IsPositive() {
			continue // a payment of VAT alone, beyond the net, is no revenue
		}
		amount := shares.next(part)
		m := p.Date.Month()
		if !l.inBooks(m) {
			continue
		}
		if p.FXDifference != nil && !l.IsClosed(m) {
			l.problem(KindFXStale, subject, m.String(), i18n.M("the payment of %s has a stored exchange difference, but under kasowy PIT a payment is revenue at its own rate and has none (run: aga books fx-fetch, or aga books set-fx %s --payment %s --auto)",
				p.Date, s.Invoice.Number, p.Date))
		}
		portion := PITPortion{Date: p.Date, Period: m, Cause: PITPayment, Amount: amount, PaymentSeq: p.Seq}
		if rate, prob := l.rate(fx, s.Invoice.Currency, p.Date, m); prob == nil {
			pln := toPLN(amount, rate)
			portion.Rate, portion.PLN, portion.ByRate = &rate, &pln, splitByWeights(pln, weights)
		}
		s.PITPortions = append(s.PITPortions, portion)
	}
	if !remaining.IsPositive() {
		return
	}

	// a deadline never opens a month: it waits until the books reach it, or
	// a payment in the books comes after it
	dm := deadline.Month()
	needed := l.inBooks(dm) && !l.lastOpen().Before(dm)
	for _, i := range late {
		needed = needed || l.inBooks(s.Payments[i].Date.Month())
	}
	if !needed {
		return
	}
	unpaid := shares.rest(remaining)
	portion := PITPortion{Date: deadline, Period: dm, Cause: PITDeadline, Amount: unpaid}
	if rate, prob := l.rate(fx, s.Invoice.Currency, deadline, dm); prob == nil {
		pln := toPLN(unpaid, rate)
		portion.Rate, portion.PLN, portion.ByRate = &rate, &pln, splitByWeights(pln, weights)
	}
	s.PITPortions = append(s.PITPortions, portion)

	if s.Invoice.Currency == "PLN" {
		return
	}
	for _, i := range late {
		p := s.Payments[i]
		if !remaining.IsPositive() {
			break
		}
		amount := NewMoney(decimal.Min(paid[i], remaining))
		remaining = remaining.Sub(amount.Decimal)
		if !l.inBooks(p.Date.Month()) {
			continue
		}
		var computed FXDifference
		ok := false
		if portion.Rate != nil {
			computed, ok = fxDifferenceAgainst(*s, fx, p.Date, amount, *portion.Rate)
		}
		l.bookFXDifference(s, fx, p, amount, computed, ok, portion.Rate != nil)
	}
}

// netShares turns the cumulative payments of a domestic invoice into its
// cumulative net, so each payment's revenue is its share of the net and the
// shares add up to the net exactly; an np invoice's payment is all net
type netShares struct {
	net, gross decimal.Decimal
	share      bool
	paid, done decimal.Decimal
}

// next is the net of a payment of paid, after the payments before it
func (n *netShares) next(paid decimal.Decimal) Money {
	if !n.share {
		return NewMoney(paid)
	}
	n.paid = n.paid.Add(paid)
	upTo := n.net
	if n.paid.LessThan(n.gross) {
		upTo = RoundGrosze(n.net.Mul(n.paid).Div(n.gross))
	}
	part := upTo.Sub(n.done)
	n.done = upTo
	return NewMoney(part)
}

// rest is the net of what is still unpaid, remaining of the gross
func (n *netShares) rest(remaining decimal.Decimal) Money {
	if !n.share {
		return NewMoney(remaining)
	}
	return NewMoney(n.net.Sub(n.done))
}

// cashFXDifference is aga's computation for payment p of a kasowy PIT sale:
// only a payment after the two-year deadline has an exchange difference,
// against the deadline rate
func (l *Ledger) cashFXDifference(s Sale, fx []FXRates, p Payment) (PaymentFXDifference, bool) {
	var deadline *PITPortion
	for i := range s.PITPortions {
		if s.PITPortions[i].Cause == PITDeadline {
			deadline = &s.PITPortions[i]
		}
	}
	if deadline == nil || deadline.Rate == nil || !p.Date.After(deadline.Date) || !l.inBooks(p.Date.Month()) {
		return PaymentFXDifference{}, false
	}
	remaining := deadline.Amount.Decimal
	paid := s.cashPaid()
	for i, q := range s.Payments {
		if !q.Date.After(deadline.Date) {
			continue
		}
		if !remaining.IsPositive() {
			return PaymentFXDifference{}, false
		}
		amount := NewMoney(decimal.Min(paid[i], remaining))
		remaining = remaining.Sub(amount.Decimal)
		if q.Date != p.Date || q.Seq != p.Seq {
			continue
		}
		d, ok := fxDifferenceAgainst(s, fx, q.Date, amount, *deadline.Rate)
		if !ok {
			return PaymentFXDifference{}, false
		}
		return PaymentFXDifference{Rate: d.Rate, PLN: d.PLN, Difference: d.Difference, SetBy: SetByApp}, true
	}
	return PaymentFXDifference{}, false
}

// hasPITIn reports whether part of the sale is PIT revenue in m
func (s Sale) hasPITIn(m Month) bool {
	for _, p := range s.pitPortions() {
		if p.Period == m {
			return true
		}
	}
	for _, b := range s.Corrections {
		if b.PIT != nil && b.PIT.Period == m {
			return true
		}
	}
	return false
}

// PaymentWithoutFX reports a payment of a kasowy PIT sale up to the two-year
// deadline: revenue at its own rate, so it has no exchange difference to set
func (l *Ledger) PaymentWithoutFX(number string, date Date) bool {
	for _, s := range l.Sales {
		if s.Invoice.Number == number {
			return s.PITMethod == PITCash && !date.After(pitDeadline(s.Invoice.IssueDate))
		}
	}
	return false
}

// PITMethodOfInvoice is the PIT method an invoice not yet in the books would
// get, with its rate record's override
func (l *Ledger) PITMethodOfInvoice(inv SaleInvoice, rates *SaleRates) string {
	return l.pitMethodOf(Sale{Invoice: inv, Rates: rates})
}

// rate selects a rate, recording a problem scoped to period when there is none
func (l *Ledger) rate(fx []FXRates, currency string, ref Date, period Month) (FXRate, *Problem) {
	if currency == "PLN" {
		return FXRate{Table: "PLN", EffectiveDate: ref, Rate: NewRate(decimal.NewFromInt(1))}, nil
	}
	rate, prob := SelectRate(fx, currency, ref)
	if prob != nil {
		prob.Period = period.String()
		l.Problems = append(l.Problems, *prob)
	}
	return rate, prob
}

func (l *Ledger) settingsFor(m Month) (SettingsPeriod, bool) {
	if l.Settings == nil {
		return SettingsPeriod{}, false
	}
	return l.Settings.For(m)
}

// vatMethodFor is the VAT method of month m and whether aga knows it: a
// settings period covering m decides; a month before the books without one
// is on the cash method from vat_cash_since on, and unknown otherwise
func (l *Ledger) vatMethodFor(m Month) (string, bool) {
	if sp, ok := l.settingsFor(m); ok {
		return sp.VATMethod, true
	}
	if l.cashSince(m) {
		return VATCash, true
	}
	return "", false
}

// cashSince reports a month before the books that vat_cash_since puts on
// the cash method
func (l *Ledger) cashSince(m Month) bool {
	if l.Settings == nil || l.Opening == nil || l.Settings.VATCashSince.IsZero() {
		return false
	}
	return !m.Before(l.Settings.VATCashSince) && m.Before(l.Opening.Start)
}

// vatPortions returns the amount taxable on each date: for a service to an
// EU business the whole net total at completion, whatever the VAT method and
// whenever it is paid; for a domestic sale its net and VAT per rate, as
// printed, by domesticPortions
func (l *Ledger) vatPortions(s Sale) []VATPortion {
	revenue := s.RevenueDate()
	if s.Invoice.Exempt() {
		return nil
	}
	if s.Invoice.PolishBuyer() {
		return l.domesticPortions(s)
	}
	p := VATPortion{TaxPoint: revenue, Period: revenue.Month(), Cause: "completion", Amount: s.Invoice.NetTotal}
	if ref := s.Invoice.VATRateDate(false); ref != revenue {
		p.RateDate = ref
	}
	return []VATPortion{p}
}

// toPLN converts at rate, rounding to grosze once
func toPLN(amount Money, rate FXRate) Money {
	return NewMoney(RoundGrosze(amount.Mul(rate.Rate.Decimal)))
}

func sortedZUSStatuses(list []ZUSStatus) []ZUSStatus {
	out := append([]ZUSStatus(nil), list...)
	sort.Slice(out, func(i, j int) bool { return out[i].From.Before(out[j].From) })
	return out
}

// sortedZUS orders ZUS records by date; within a day a credit comes before a
// payment, as their files are named, and then the month each is for
func sortedZUS(list []ZUSPayment) []ZUSPayment {
	out := append([]ZUSPayment(nil), list...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		switch {
		case a.Date != b.Date:
			return a.Date.Before(b.Date)
		case a.Credit != b.Credit:
			return a.Credit
		}
		return a.ForMonth.Before(b.ForMonth)
	})
	return out
}

func sortedClosed(list []Closed) []Closed {
	out := append([]Closed(nil), list...)
	sort.Slice(out, func(i, j int) bool { return out[i].Month.Before(out[j].Month) })
	return out
}

// NeededFXDates returns, per currency, every reference date the ledger needs a
// rate for: each revenue date and each VAT tax point up to the last open month
func (l *Ledger) NeededFXDates() map[string][]Date {
	seen := map[string]map[string]Date{}
	add := func(cur string, d Date) {
		if cur == "PLN" {
			return
		}
		if seen[cur] == nil {
			seen[cur] = map[string]Date{}
		}
		seen[cur][d.String()] = d
	}
	for _, s := range l.Sales {
		if s.PITMethod != PITCash && l.needsRevenueRate(s) {
			add(s.Invoice.Currency, s.RevenueDate())
		}
		for _, p := range s.PITPortions {
			if p.Cause == PITDeadline {
				add(s.Invoice.Currency, p.Date)
			}
		}
		for _, p := range s.Payments {
			if l.inBooks(p.Date.Month()) {
				add(s.Invoice.Currency, p.Date)
			}
		}
		if s.Invoice.PolishBuyer() {
			// a domestic sale's VAT is PLN; one in another currency needs
			// only NBP's rate its printed rate is compared with, an exempt
			// one the rate the limit counts its net at
			m := s.Invoice.ServicePeriod.To.Month()
			due := l.inBooks(m) && !l.lastOpen().Before(m)
			switch {
			case s.Invoice.ForeignCurrency() && due:
				add(s.Invoice.Currency, s.Invoice.VATRateDate(s.Invoice.CashMethod))
			case s.Invoice.Exempt() && due:
				add(s.Invoice.Currency, s.Invoice.VATRateDate(false))
			}
			continue
		}
		for _, p := range s.VAT {
			if !l.lastOpen().Before(p.Period) && l.inBooks(p.Period) {
				add(s.Invoice.Currency, p.rateDate())
			}
		}
	}
	for _, p := range l.Purchases {
		for _, pt := range p.Portions {
			if !l.lastOpen().Before(pt.Period) && l.inBooks(pt.Period) {
				add(p.Invoice.Currency, pt.TaxPoint)
			}
		}
	}

	out := map[string][]Date{}
	for cur, dates := range seen {
		for _, d := range dates {
			out[cur] = append(out[cur], d)
		}
		sort.Slice(out[cur], func(i, j int) bool { return out[cur][i].Before(out[cur][j]) })
	}
	return out
}

// ChangedClosedMonths lists closed months whose current figures differ from
// their latest snapshot
func (l *Ledger) ChangedClosedMonths() []Month {
	changed := map[Month]bool{}
	for _, d := range l.diffs {
		changed[d.Period] = true
	}
	for _, d := range l.purchaseDiffs {
		changed[d.Period] = true
	}
	for _, d := range l.kindDiffs {
		changed[d.Period] = true
	}
	for _, d := range l.carryDiffs {
		changed[d.Period] = true
	}
	for _, d := range l.quarterDiffs {
		changed[d.Period] = true
	}
	for _, d := range l.vat9MDiffs {
		changed[d.Period] = true
	}
	for _, d := range l.sideDiffs {
		changed[d.Period] = true
	}
	var out []Month
	for m := range changed {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Before(out[j]) })
	return out
}

// fxDifferences takes the exchange difference of each payment of a
// foreign-currency invoice from the payment's stored block, or computes it
// when there is none. Payments beyond the invoice total count only up to it
// (the excess is an overpayment problem). An aga block that no longer
// matches the computation gives way to it: a problem in an open month, the
// correction flow in a closed one.
func (l *Ledger) fxDifferences(s *Sale, fx []FXRates) {
	if s.Invoice.Currency == "PLN" {
		return
	}
	// a payment settles up to the total as the corrections issued by its day
	// left it: a later decrease never changes a realized difference
	nets := s.settledNets()
	for i, p := range s.Payments {
		if !nets[i].IsPositive() {
			continue
		}
		amount := NewMoney(nets[i])
		// a payment before the books start was settled before them
		m := p.Date.Month()
		if !l.inBooks(m) {
			continue
		}
		computed, ok := l.computeFXDifference(*s, fx, p.Date, amount)
		l.bookFXDifference(s, fx, p, amount, computed, ok, s.PIT != nil)
	}
}

// bookFXDifference books the exchange difference of payment p settling amount:
// a difference the user set, aga's stored one while it still matches,
// otherwise the computed one with a problem asking to store it. basisKnown
// tells whether the revenue it is compared with has its rate
func (l *Ledger) bookFXDifference(s *Sale, fx []FXRates, p Payment, amount Money, computed FXDifference, ok, basisKnown bool) {
	m := p.Date.Month()
	open := !l.IsClosed(m)
	subject := i18n.M("invoice %s", s.Invoice.Number)
	b := p.FXDifference
	switch {
	case b != nil && b.SetBy == SetByUser:
		d := FXDifference{PaymentDate: p.Date, Amount: amount, Difference: b.Difference, SetBy: SetByUser, Reason: b.Reason,
			ByRate: splitByWeights(b.Difference, rateNets(s.Invoice, s.ItemRates))}
		if ok && !computed.Difference.Equal(b.Difference.Decimal) {
			d.Computed = &computed.Difference
		}
		if d.Computed != nil && open {
			l.problem(KindFXSetByUserDiffers, subject, m.String(), i18n.M("exchange difference of the payment of %s is set by you to %s; aga computes %s",
				p.Date, b.Difference.StringFixed(2), computed.Difference.StringFixed(2)))
		}
		s.FXDifferences = append(s.FXDifferences, d)
	case b != nil && (!ok || b.Same(PaymentFXDifference{Rate: computed.Rate, PLN: computed.PLN, Difference: computed.Difference, SetBy: SetByApp})):
		s.FXDifferences = append(s.FXDifferences, FXDifference{PaymentDate: p.Date, Amount: amount, Rate: b.Rate, PLN: b.PLN,
			Difference: b.Difference, SetBy: SetByApp, ByRate: splitByWeights(b.Difference, rateNets(s.Invoice, s.ItemRates))})
	case ok:
		if b != nil && open {
			l.problem(KindFXStale, subject, m.String(), i18n.M("exchange difference of the payment of %s is stored as %s; aga now computes %s (run: aga books fx-fetch)",
				p.Date, b.Difference.StringFixed(2), computed.Difference.StringFixed(2)))
		}
		if b == nil && open {
			l.problem(KindFXNotStored, subject, m.String(), i18n.M("exchange difference of the payment of %s not stored yet (run: aga books fx-fetch)", p.Date))
		}
		s.FXDifferences = append(s.FXDifferences, computed)
	default:
		// without the rates no difference can be computed; mark the month,
		// so it is not compared as a correction
		if basisKnown {
			l.rate(fx, s.Invoice.Currency, p.Date, m)
		}
		s.markFXIncomplete(m)
	}
}

// problem kinds of stored exchange differences

// computeFXDifference computes the difference of amount paid on date: at the
// rate for the payment date less at the invoice's revenue rate. It records no
// problem; ok is false without either rate.
func (l *Ledger) computeFXDifference(s Sale, fx []FXRates, date Date, amount Money) (FXDifference, bool) {
	if s.PIT == nil {
		return FXDifference{}, false
	}
	return fxDifferenceAgainst(s, fx, date, amount, s.PIT.Rate)
}

// fxDifferenceAgainst computes the difference of amount paid on date against
// the revenue's basis rate; ok is false without the payment-date rate
func fxDifferenceAgainst(s Sale, fx []FXRates, date Date, amount Money, basis FXRate) (FXDifference, bool) {
	rate, prob := SelectRate(fx, s.Invoice.Currency, date)
	if prob != nil {
		return FXDifference{}, false
	}
	atPayment := toPLN(amount, rate)
	atInvoice := toPLN(amount, basis)
	difference := NewMoney(atPayment.Sub(atInvoice.Decimal))
	return FXDifference{
		PaymentDate: date,
		Amount:      amount,
		Rate:        &rate,
		PLN:         &atPayment,
		Difference:  difference,
		ByRate:      splitByWeights(difference, rateNets(s.Invoice, s.ItemRates)),
	}, true
}

// ComputedFXDifference is aga's computation for payment p of the invoice
// number, as a block to store; ok is false when it cannot be computed or the
// payment yields no difference (before the books, beyond the invoice total)
func (l *Ledger) ComputedFXDifference(fx []FXRates, number string, p Payment) (PaymentFXDifference, bool) {
	for _, s := range l.Sales {
		if s.Invoice.Number != number || s.Invoice.Currency == "PLN" {
			continue
		}
		if s.PITMethod == PITCash {
			return l.cashFXDifference(s, fx, p)
		}
		nets := s.settledNets()
		for i, q := range s.Payments {
			amount := NewMoney(nets[i])
			if q.Date != p.Date || q.Seq != p.Seq {
				continue
			}
			if !amount.IsPositive() {
				return PaymentFXDifference{}, false
			}
			if !l.inBooks(q.Date.Month()) {
				return PaymentFXDifference{}, false
			}
			d, ok := l.computeFXDifference(s, fx, q.Date, amount)
			if !ok {
				return PaymentFXDifference{}, false
			}
			return PaymentFXDifference{Rate: d.Rate, PLN: d.PLN, Difference: d.Difference, SetBy: SetByApp}, true
		}
	}
	return PaymentFXDifference{}, false
}

// pitAmounts returns each invoice's PIT revenue for month m computed from the
// sales: the converted revenue if its revenue date is in m, plus exchange
// differences of payments made in m
func (l *Ledger) pitAmounts(m Month) map[string]pitVec {
	out := map[string]pitVec{}
	for _, s := range l.Sales {
		for _, p := range s.pitPortions() {
			if p.Period == m && p.PLN != nil && l.inBooks(m) {
				out[s.Invoice.Number] = out[s.Invoice.Number].add(p.ByRate)
			}
		}
		for _, d := range s.FXDifferences {
			if d.PaymentDate.Month() == m {
				out[s.Invoice.Number] = out[s.Invoice.Number].add(d.ByRate)
			}
		}
		for _, b := range s.Corrections {
			if p := b.PIT; p != nil && p.Period == m && p.PLN != nil && l.inBooks(m) {
				out[s.Invoice.Number] = out[s.Invoice.Number].add(p.ByRate)
			}
		}
	}
	for _, a := range l.Adjustments {
		if a.Date.Month() == m && l.inBooks(m) {
			r := a.rate(l.Settings)
			// a file without a rate keeps the rate its closed month filed it with
			if filed, ok := l.filedRate(a.Document); ok && a.Rate.IsZero() && l.IsClosed(m) {
				r = filed
			}
			out[a.Document] = out[a.Document].add([]RateAmount{{Rate: r, Amount: a.Amount}})
		}
	}
	return out
}

func (s *Sale) markFXIncomplete(m Month) {
	if s.fxIncomplete == nil {
		s.fxIncomplete = map[Month]bool{}
	}
	s.fxIncomplete[m] = true
}

// needsRevenueRate reports whether the invoice's revenue-date rate matters:
// always for invoices in the books, and for a pre-start invoice only when a
// payment in the books yields an exchange difference against it
func (l *Ledger) needsRevenueRate(s Sale) bool {
	if l.inBooks(s.PITPeriod) {
		return true
	}
	for _, p := range s.Payments {
		// a difference the user set needs no rate
		if l.inBooks(p.Date.Month()) && (p.FXDifference == nil || p.FXDifference.SetBy != SetByUser) {
			return true
		}
	}
	return false
}
