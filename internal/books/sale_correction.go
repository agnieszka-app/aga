package books

import (
	"fmt"
	"sort"
	"unicode/utf8"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// SchemaSaleCorrection is the schema name of a correction invoice of a sale
const SchemaSaleCorrection = "sale-correction/v1"

// causes of a correction invoice: they decide the month it corrects
const (
	// CauseMistake is an error on the invoice: the original month is
	// corrected (art. 14 ust. 1m PIT; TypKorekty 1)
	CauseMistake = "mistake"
	// CauseLater is a change agreed after the sale, such as a discount: the
	// month of the correction (art. 14 ust. 1m PIT, art. 29a ust. 13, 17
	// ustawy o VAT; TypKorekty 2)
	CauseLater = "later"
)

// maxReasonLen is the limit of FA(3) PrzyczynaKorekty (TZnakowy)
const maxReasonLen = 256

// CorrectedSale names the sale invoice a correction invoice corrects
type CorrectedSale struct {
	Number     string `json:"number"`
	IssueDate  Date   `json:"issue_date"`
	KSeFNumber string `json:"ksef_number"`
	// Period is the month of the original's services, whose year files the
	// correction
	Period Month `json:"period"`
}

// CorrectionItem is the change of one item of the original invoice, by its
// number from 1: its net amount before and after the correction
type CorrectionItem struct {
	Item      int   `json:"item"`
	NetBefore Money `json:"net_before"`
	NetAfter  Money `json:"net_after"`
	// VATRateBefore and VATRateAfter are a domestic line's rates around the
	// correction, equal unless the rate itself is corrected; an np line has
	// neither
	VATRateBefore string `json:"vat_rate_before,omitempty"`
	VATRateAfter  string `json:"vat_rate_after,omitempty"`
}

// delta is the change of the item's net amount
func (c CorrectionItem) delta() decimal.Decimal { return c.NetAfter.Sub(c.NetBefore.Decimal) }

// CorrectionBuyer is the buyer's name and address as a correction of them
// gives them; the VAT ID never changes in a correction
type CorrectionBuyer struct {
	Name    string `json:"name"`
	Address string `json:"address,omitempty"`
}

// SaleCorrection is sale-correction/v1: a correction invoice (faktura
// korygująca) of a sale aga issued through KSeF. Items lists the items
// whose net amount changed; a correction of text only has none
type SaleCorrection struct {
	Schema    string `json:"schema"`
	Number    string `json:"number"`
	IssueDate Date   `json:"issue_date"`
	// BookedOn is the day aga booked the correction: the entry date of its
	// register line
	BookedOn   Date          `json:"booked_on"`
	KSeFNumber string        `json:"ksef_number"`
	Corrects   CorrectedSale `json:"corrects"`
	// Cause is mistake or later when amounts change, empty otherwise
	Cause    string `json:"cause,omitempty"`
	Reason   string `json:"reason"`
	Currency string `json:"currency"`
	// ExchangeRate is the rate a correction of a Polish invoice in another
	// currency than PLN converts its VAT at: the corrected invoice's printed
	// rate (art. 31b ust. 1)
	ExchangeRate *Rate            `json:"exchange_rate,omitempty"`
	Items        []CorrectionItem `json:"items,omitempty"`
	// VATBefore and VATAfter are a domestic sale's net and VAT per rate
	// before and after the correction, as it prints them (StanPrzed and the
	// rows after it); an np correction has neither
	VATBefore []RateVAT `json:"vat_before,omitempty"`
	VATAfter  []RateVAT `json:"vat_after,omitempty"`
	// Renamed are the items, by number, whose text the correction changes
	// without changing their net amount
	Renamed []int `json:"renamed,omitempty"`
	// Buyer is set when the correction changes the buyer's name or address
	Buyer *CorrectionBuyer `json:"buyer,omitempty"`
	// FollowedBy is the new invoice that replaces an invoice corrected to
	// zero, for a wrong month or buyer VAT ID
	FollowedBy string `json:"followed_by,omitempty"`
	Source     Source `json:"source"`
}

func (SaleCorrection) schemaName() string { return SchemaSaleCorrection }

// SaleCorrectionPath returns the path of correction number of a sale whose
// services end in year
func SaleCorrectionPath(year int, number string) string {
	return fmt.Sprintf("inputs/sale-corrections/%d/%s.json", year, FileStem(number))
}

// Path is where the correction lives: by the year of the original's services
func (c SaleCorrection) Path() string { return SaleCorrectionPath(c.Corrects.Period.Year(), c.Number) }

func (c SaleCorrection) subject() any {
	if c.Number == "" {
		return "correction"
	}
	return i18n.M("correction %s", c.Number)
}

// Delta is the change of the net total
func (c SaleCorrection) Delta() Money {
	sum := decimal.Zero
	for _, it := range c.Items {
		sum = sum.Add(it.delta())
	}
	return NewMoney(sum)
}

// Validate checks the correction on its own; its original is checked in
// replay
func (c SaleCorrection) Validate() []Problem {
	p := problems{subject: c.subject()}
	if c.Number == "" || c.IssueDate.IsZero() || c.BookedOn.IsZero() {
		p.add(KindInvalidInput, i18n.M("number, issue_date and booked_on are required"))
	} else if c.BookedOn.Before(c.IssueDate) {
		p.add(KindInvalidInput, i18n.M("booked_on %s is before issue_date %s", c.BookedOn, c.IssueDate))
	}
	if !ksefPattern.MatchString(c.KSeFNumber) {
		p.add(KindInvalidInput, i18n.M("ksef_number %q is not a KSeF number", c.KSeFNumber))
	}
	k := c.Corrects
	if k.Number == "" || k.IssueDate.IsZero() || k.Period.IsZero() {
		p.add(KindInvalidInput, i18n.M("corrects.number, corrects.issue_date and corrects.period are required"))
	} else if c.IssueDate.Before(k.IssueDate) {
		p.add(KindInvalidInput, i18n.M("issued %s, before the invoice it corrects (%s)", c.IssueDate, k.IssueDate))
	}
	if !ksefPattern.MatchString(k.KSeFNumber) {
		p.add(KindInvalidInput, i18n.M("corrects.ksef_number %q is not a KSeF number", k.KSeFNumber))
	}
	if !currencyPattern.MatchString(c.Currency) {
		p.add(KindInvalidInput, i18n.M("currency %q is not a 3-letter code", c.Currency))
	}
	if c.Reason == "" {
		p.add(KindInvalidInput, i18n.M("reason is required"))
	} else if utf8.RuneCountInString(c.Reason) > maxReasonLen {
		p.add(KindInvalidInput, i18n.M("reason is longer than %d characters", maxReasonLen))
	}
	switch {
	case c.Cause != "" && c.Cause != CauseMistake && c.Cause != CauseLater:
		p.add(KindInvalidInput, i18n.M("cause %q must be mistake or later", c.Cause))
	case c.Cause == "" && len(c.Items) > 0:
		p.add(KindInvalidInput, i18n.M("a correction of amounts needs a cause: mistake or later"))
	case c.Cause != "" && len(c.Items) == 0:
		p.add(KindInvalidInput, i18n.M("cause is only for a correction of amounts"))
	}
	if len(c.Items) == 0 && len(c.Renamed) == 0 && c.Buyer == nil {
		p.add(KindInvalidInput, i18n.M("the correction changes nothing: no items and no buyer"))
	}
	for _, n := range c.Renamed {
		if n < 1 {
			p.add(KindInvalidInput, i18n.M("renamed item %d must be 1 or more", n))
		}
	}
	seen := map[int]bool{}
	for i, it := range c.Items {
		switch {
		case it.Item < 1:
			p.add(KindInvalidInput, i18n.M("items[%d].item must be 1 or more", i))
		case seen[it.Item]:
			p.add(KindInvalidInput, i18n.M("item %d is listed twice", it.Item))
		}
		seen[it.Item] = true
		if it.NetBefore.IsNegative() || it.NetAfter.IsNegative() {
			p.add(KindInvalidInput, i18n.M("items[%d]: net amounts cannot be negative", i))
		} else if it.NetBefore.Equal(it.NetAfter.Decimal) && it.VATRateBefore == it.VATRateAfter {
			p.add(KindInvalidInput, i18n.M("items[%d]: the net amount does not change", i))
		}
		_, before := saleVATRates[it.VATRateBefore]
		_, after := saleVATRates[it.VATRateAfter]
		if domestic := len(c.VATBefore) > 0 || len(c.VATAfter) > 0; domestic && (!before || !after) {
			p.add(KindInvalidInput, i18n.M("items[%d]: a domestic correction gives vat_rate_before and vat_rate_after, each 23, 8 or 5", i))
		} else if !domestic && (it.VATRateBefore != "" || it.VATRateAfter != "") {
			p.add(KindInvalidInput, i18n.M("items[%d]: rates are only on a correction with vat_before and vat_after", i))
		}
	}
	if len(c.VATBefore) > 0 || len(c.VATAfter) > 0 {
		c.validateDomestic(&p)
	}
	if c.Buyer != nil && c.Buyer.Name == "" {
		p.add(KindInvalidInput, i18n.M("buyer.name is required"))
	}
	if c.Source.File == "" || !sha256Pattern.MatchString(c.Source.SHA256) {
		p.add(KindInvalidInput, i18n.M("source.file and a lowercase hex source.sha256 are required"))
	}
	return p.list
}

// BookedCorrection is a correction invoice as replay sees it, on the sale it
// corrects: the change it makes to PIT revenue and to the VAT base, each in
// the month it counts in. A correction of text only has neither
type BookedCorrection struct {
	Correction SaleCorrection     `json:"correction"`
	PIT        *CorrectionPortion `json:"pit,omitempty"`
	VAT        *CorrectionPortion `json:"vat,omitempty"`
}

// CorrectionPortion is a correction's change of PIT revenue or of the VAT
// base: in the invoice currency and in PLN at the rate of the original
// invoice (art. 31b ust. 1 ustawy o VAT); Rate and PLN are nil while that
// rate is missing
type CorrectionPortion struct {
	// Date is the revenue date or tax point the change counts on: the
	// original's for a mistake, the correction's issue date for a later cause
	Date   Date    `json:"date"`
	Period Month   `json:"period"`
	Amount Money   `json:"amount"`
	Rate   *FXRate `json:"rate,omitempty"`
	PLN    *Money  `json:"pln,omitempty"`
	// ByRate splits a PIT change by ryczałt rate, highest rate first
	ByRate []RateAmount `json:"by_rate,omitempty"`
	// Rates are a domestic correction's change of net and VAT per rate, in
	// PLN, negative for a decrease
	Rates []RateVAT `json:"rates,omitempty"`
}

// CorrectedTotal is the invoice's net total with every correction booked on it
func (s Sale) CorrectedTotal() Money { return s.totalOn(Date{}) }

// CorrectedGross is what the buyer owes with every correction booked on it:
// an np invoice's corrected net; a domestic invoice's gross after its last
// correction of amounts
func (s Sale) CorrectedGross() Money {
	if !s.Invoice.PolishVAT() {
		return s.CorrectedTotal()
	}
	return NewMoney(s.currentFigures().gross())
}

// totalOn is the net total as the corrections issued on or before day give
// it; a zero day takes every correction
func (s Sale) totalOn(day Date) Money {
	total := s.Invoice.NetTotal.Decimal
	for _, b := range s.Corrections {
		if day.IsZero() || !b.Correction.IssueDate.After(day) {
			total = total.Add(b.Correction.Delta().Decimal)
		}
	}
	return NewMoney(total)
}

// convertCorrections places each correction of the accrual sale s: a mistake
// in the original's month and on its dates, a later cause on the
// correction's issue date, both at the rates the original was converted at
func (l *Ledger) convertCorrections(s *Sale) {
	if s.PITMethod == PITCash {
		return // refused in checkSaleCorrections
	}

	for i := range s.Corrections {
		b := &s.Corrections[i]
		c := b.Correction
		b.PIT, b.VAT = nil, nil
		if len(c.Items) == 0 {
			continue
		}
		delta := c.Delta()
		pit := &CorrectionPortion{Date: s.RevenueDate(), Period: s.PITPeriod, Amount: delta}
		vat := &CorrectionPortion{Date: s.RevenueDate(), Period: s.RevenueDate().Month(), Amount: delta}
		if len(s.VAT) > 0 {
			vat.Date, vat.Period = s.VAT[0].TaxPoint, s.VAT[0].Period
		}
		if c.Cause == CauseLater {
			pit.Date, pit.Period = c.IssueDate, c.IssueDate.Month()
			vat.Date, vat.Period = c.IssueDate, c.IssueDate.Month()
		}
		if s.PIT != nil {
			rate := s.PIT.Rate
			pln := toPLN(delta, rate)
			pit.Rate, pit.PLN = &rate, &pln
			pit.ByRate = convertByRate(correctionNets(*s, c), rate, pln)
		}
		if len(s.VAT) > 0 && s.VAT[0].Rate != nil {
			rate := *s.VAT[0].Rate
			pln := toPLN(delta, rate)
			vat.Rate, vat.PLN = &rate, &pln
		}
		b.PIT, b.VAT = pit, vat
	}
	if s.Invoice.PolishVAT() {
		l.convertDomesticCorrections(s)
	}
}

// correctionNets is the change of each ryczałt rate's net amount by
// correction c of sale s, highest rate first
func correctionNets(s Sale, c SaleCorrection) []RateAmount {
	byRate := map[string]*RateAmount{}
	var out []*RateAmount
	for _, it := range c.Items {
		if it.Item < 1 || it.Item > len(s.ItemRates) {
			continue
		}
		r := s.ItemRates[it.Item-1].Rate
		ra, ok := byRate[r.String()]
		if !ok {
			ra = &RateAmount{Rate: r, Amount: NewMoney(decimal.Zero)}
			byRate[r.String()] = ra
			out = append(out, ra)
		}
		ra.Amount = NewMoney(ra.Amount.Add(it.delta()))
	}
	parts := make([]RateAmount, len(out))
	for i, ra := range out {
		parts[i] = *ra
	}
	sortRates(parts)
	return parts
}

// correctionEntry is the register line of correction b of sale s, entered
// on the day aga booked it
func correctionEntry(s Sale, b BookedCorrection) RegisterEntry {
	c := b.Correction
	return RegisterEntry{
		EntryDate:   c.BookedOn,
		RevenueDate: b.PIT.Date,
		Document:    c.Number,
		Corrects:    s.Invoice.Number,
		Notes:       fmt.Sprintf("korekta %s", s.Invoice.Number),
	}.withParts(b.PIT.ByRate)
}

// correctionByNumber finds a booked correction and the sale it corrects
func (l *Ledger) correctionByNumber(number string) (Sale, BookedCorrection, bool) {
	for _, s := range l.Sales {
		for _, b := range s.Corrections {
			if b.Correction.Number == number {
				return s, b, true
			}
		}
	}
	return Sale{}, BookedCorrection{}, false
}

// checkOverpayments reports a sale paid more than both its original and its
// corrected total; between the two it is overpaid by a correction, which is
// for the buyer and you to settle, not a mistake in the books
func (l *Ledger) checkOverpayments() {
	for _, s := range l.Sales {
		limit := decimal.Max(s.Invoice.Gross().Decimal, s.CorrectedGross().Decimal)
		switch {
		case s.Invoice.ForeignCurrency() && s.overpaidVAT(limit):
			l.problem(KindOverpayment, i18n.M("invoice %s", s.Invoice.Number), "", i18n.M("paid %s %s and %s PLN of its VAT, more than the invoice total %s %s", s.Paid.StringFixed(2), s.Invoice.Currency, s.PaidVATPLN.StringFixed(2), NewMoney(limit).StringFixed(2), s.Invoice.Currency))
		case s.Paid.GreaterThan(limit):
			l.problem(KindOverpayment, i18n.M("invoice %s", s.Invoice.Number), "", i18n.M("paid %s, invoice total %s", s.Paid.StringFixed(2), NewMoney(limit).StringFixed(2)))
		}
	}
}

// joinSaleCorrections attaches each correction to the sale it corrects, in
// the order they were issued, and checks it against the sale and the
// corrections before it
func (l *Ledger) joinSaleCorrections(in Inputs) {
	list := append([]SaleCorrection(nil), in.SaleCorrections...)
	sort.Slice(list, func(a, b int) bool {
		if list[a].IssueDate != list[b].IssueDate {
			return list[a].IssueDate.Before(list[b].IssueDate)
		}
		return list[a].Number < list[b].Number
	})
	byNumber := map[string]int{}
	for i, s := range l.Sales {
		byNumber[s.Invoice.Number] = i
	}
	taken := map[string]bool{}
	for _, c := range list {
		subject := c.subject()
		if _, dup := byNumber[c.Number]; dup || taken[c.Number] {
			l.problem(KindDuplicateInvoice, subject, "", i18n.M("the number is used by another invoice or correction"))
			continue
		}
		taken[c.Number] = true
		i, ok := byNumber[c.Corrects.Number]
		if !ok {
			l.problem(KindUnknownInvoice, subject, "", i18n.M("corrects %s, which is not in the books", c.Corrects.Number))
			continue
		}
		s := &l.Sales[i]
		if l.checkCorrection(*s, c) {
			s.Corrections = append(s.Corrections, BookedCorrection{Correction: c})
		}
	}
}

// checkCorrection reports what contradicts the sale s, and the corrections
// already on it, in correction c; it returns false when c cannot be booked
func (l *Ledger) checkCorrection(s Sale, c SaleCorrection) bool {
	subject := c.subject()
	inv := s.Invoice
	ok := true
	bad := func(msg i18n.Msg) {
		l.problem(KindInvalidInput, subject, "", msg)
		ok = false
	}
	switch {
	case s.KSeFNumber == "":
		bad(i18n.M("corrects %s, which has no KSeF number in the books", inv.Number))
	case s.KSeFNumber != c.Corrects.KSeFNumber:
		bad(i18n.M("corrects %s with KSeF number %s; the books have %s", inv.Number, c.Corrects.KSeFNumber, s.KSeFNumber))
	}
	if c.Corrects.IssueDate != inv.IssueDate {
		bad(i18n.M("corrects %s issued %s; the books have %s", inv.Number, c.Corrects.IssueDate, inv.IssueDate))
	}
	if c.Corrects.Period != s.RevenueDate().Month() {
		bad(i18n.M("corrects.period %s: invoice %s is for %s", c.Corrects.Period, inv.Number, s.RevenueDate().Month()))
	}
	if c.Currency != inv.Currency {
		bad(i18n.M("is in %s, invoice %s in %s", c.Currency, inv.Number, inv.Currency))
	}
	if !l.inBooks(s.RevenueDate().Month()) {
		bad(i18n.M("corrects %s, from before the books start", inv.Number))
	}
	checkDomesticCorrection(s, c, bad)
	nets := s.correctedNets()
	for _, it := range c.Items {
		if it.Item > len(inv.Items) {
			bad(i18n.M("invoice %s has no item %d", inv.Number, it.Item))
			continue
		}
		if have := nets[it.Item-1]; !it.NetBefore.Equal(have) {
			bad(i18n.M("item %d was %s before the correction; the books have %s", it.Item, it.NetBefore.StringFixed(2), NewMoney(have).StringFixed(2)))
		}
	}
	for _, n := range c.Renamed {
		if n > len(inv.Items) {
			bad(i18n.M("invoice %s has no item %d", inv.Number, n))
		}
	}
	if c.FollowedBy != "" {
		zero := true
		for i, n := range nets {
			for _, it := range c.Items {
				if it.Item == i+1 {
					n = it.NetAfter.Decimal
				}
			}
			zero = zero && n.IsZero()
		}
		if !zero {
			bad(i18n.M("followed_by is only for a correction to zero"))
		}
	}
	return ok
}

// correctedNets is the net amount of each item of the sale after the
// corrections booked on it
func (s Sale) correctedNets() []decimal.Decimal {
	nets := make([]decimal.Decimal, len(s.Invoice.Items))
	for i, item := range s.Invoice.Items {
		nets[i] = RoundGrosze(item.Quantity.Mul(item.NetPrice.Decimal))
	}
	for _, b := range s.Corrections {
		for _, it := range b.Correction.Items {
			if it.Item >= 1 && it.Item <= len(nets) {
				nets[it.Item-1] = it.NetAfter.Decimal
			}
		}
	}
	return nets
}

// checkSaleCorrections reports corrections the books cannot place: of a
// kasowy PIT sale, and later ones dated in a month closed without them or
// before the services they correct
func (l *Ledger) checkSaleCorrections() {
	for _, s := range l.Sales {
		for _, b := range s.Corrections {
			c := b.Correction
			subject := c.subject()
			if s.PITMethod == PITCash {
				l.problem(KindInvalidInput, subject, "", i18n.M("invoice %s is booked under kasowy PIT; aga does not book its corrections yet", s.Invoice.Number))
			}
			if c.Cause != CauseLater {
				continue
			}
			if m := c.IssueDate.Month(); l.IsClosed(m) && !l.closedWith(m, c.Number) {
				l.problem(KindInvalidInput, subject, "", i18n.M("a later correction dated %s, in closed month %s", c.IssueDate, m))
			}
			if c.IssueDate.Month().Before(s.RevenueDate().Month()) {
				l.problem(KindInvalidInput, subject, "", i18n.M("a later correction dated %s, before the services it corrects (%s)", c.IssueDate, s.RevenueDate().Month()))
			}
		}
	}
}

// closedWith reports closed month m's snapshot holding document number in
// its register or its VAT rows: a later correction booked while its month
// was open is part of what was filed, not a correction placed after it
func (l *Ledger) closedWith(m Month, number string) bool {
	for _, c := range l.Closed {
		if c.Month != m {
			continue
		}
		for _, e := range c.Register {
			if e.Document == number {
				return true
			}
		}
		for _, r := range c.VATRows {
			if r.Invoice == number {
				return true
			}
		}
	}
	return false
}
