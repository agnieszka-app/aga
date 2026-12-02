package books

import (
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/agnieszka-app/aga/internal/i18n"
)

// SummaryStyle paints the parts of a printed summary on a terminal; the zero
// value paints nothing, as a file or a pipe needs. Each function gets the
// text without its newlines
type SummaryStyle struct {
	Heading func(string) string // a section heading
	Alert   func(string) string // a heading that asks for action: KOREKTA NEEDED, PROBLEMS
	Problem func(string) string // a problem line
}

// apply is f(s), or s when f is not set
func apply(f func(string) string, s string) string {
	if f == nil {
		return s
	}
	return f(s)
}

// heading writes a translated heading line with paint applied to its text
// and its newlines outside
func heading(w io.Writer, line string, paint func(string) string) {
	text := strings.Trim(line, "\n")
	i := strings.Index(line, text)
	fmt.Fprint(w, line[:i]+apply(paint, text)+line[i+len(text):])
}

// WriteSummary prints a readable summary of an export: the figures to type
// into the government services, with deadlines and anything still missing
func WriteSummary(w io.Writer, e PeriodExport) { WriteSummaryStyled(w, e, SummaryStyle{}) }

// WriteSummaryStyled is WriteSummary painted by st
func WriteSummaryStyled(w io.Writer, e PeriodExport, st SummaryStyle) {
	status := i18n.T(e.Status)
	if e.Version > 1 {
		status = i18n.Sprintf("%s, v%d", status, e.Version)
	}
	heading(w, i18n.Sprintf("%s (%s)\n", e.Period, status), st.Heading)

	for _, fx := range e.FX {
		i18n.Fprintf(w, "rate NBP %s %s: %s %s/PLN (%s)\n", fx.Table, fx.EffectiveDate, fx.Rate.Text(), fx.Currency, strings.Join(fx.UsedFor, ", "))
	}

	heading(w, i18n.Sprintf("\nEWIDENCJA PRZYCHODÓW\n"), st.Heading)
	if len(e.Register) == 0 {
		i18n.Fprintf(w, "  no entries\n")
	}
	for _, r := range e.Register {
		i18n.Fprintf(w, "  %3d  %s  %-20s  %s  %12s  %s\n", r.LP, r.RevenueDate, r.Document,
			r.ratesLabel(), r.Amount.StringFixed(2), r.Notes)
	}
	for _, s := range e.Sales {
		for _, d := range s.FXDifferences {
			if d.SetBy != SetByUser || d.PaymentDate.Month() != e.Period {
				continue
			}
			figure := i18n.T("none")
			if !d.Difference.IsZero() {
				figure = d.Difference.StringFixed(2)
			}
			line := i18n.Sprintf("exchange difference of %s (payment %s) set by you: %s — %s", s.Invoice.Number, d.PaymentDate, figure, d.Reason)
			if d.Computed != nil {
				line += i18n.Sprintf(" (aga computes %s)", d.Computed.StringFixed(2))
			}
			fmt.Fprintf(w, "  %s\n", line)
		}
	}

	p := e.PIT
	heading(w, i18n.Sprintf("\nPPE %s (due %s)\n", e.Period, p.Due), st.Heading)
	pit := [][2]string{
		{i18n.T("revenue"), p.Revenue.StringFixed(2)},
		{i18n.T("- social contributions paid"), p.SocialPaid.StringFixed(2)},
		{i18n.T("- 50% of health contribution paid"), p.HealthPaidHalf.StringFixed(2)},
	}
	if !p.CarryIn.IsZero() {
		pit = append(pit, [2]string{i18n.T("- carried over"), p.CarryIn.StringFixed(2)})
	}
	switch {
	case p.Status == PITUnavailable:
		pit = append(pit, [2]string{i18n.T("tax"), i18n.T("unavailable (see the problems)")})
	case len(p.ByRate) > 1:
		for _, r := range p.ByRate {
			pit = append(pit, [2]string{i18n.Sprintf("base %s%%", r.Rate.Shift(2).String()), r.Base.StringFixed(0)},
				[2]string{i18n.Sprintf("tax %s%%", r.Rate.Shift(2).String()), r.Tax.String()})
		}
		pit = append(pit, [2]string{i18n.T("tax due"), p.Tax.StringFixed(0)})
	default:
		pit = append(pit, [2]string{i18n.T("base"), p.Base.StringFixed(0)},
			[2]string{i18n.Sprintf("tax %s%%", p.Rate.Shift(2).String()), p.Tax.StringFixed(0)})
	}
	if !p.CarryOut.IsZero() {
		pit = append(pit, [2]string{i18n.T("carry to next month"), p.CarryOut.StringFixed(2)})
	}
	width := labelWidth(pit)
	for _, row := range pit {
		fmt.Fprintf(w, "  %-*s  %12s\n", width, row[0], row[1])
	}

	writeZUSBlock(w, st, e.Period, e.ZUS)

	v := e.VAT
	switch {
	case v.Exempt:
		heading(w, i18n.Sprintf("\nVAT %s: exempt under art. 113 all month, no JPK_V7M\n", e.Period), st.Heading)
	case v.LedgerOnly():
		heading(w, i18n.Sprintf("\nJPK_V7K %s, the ledger only (due %s)\n", e.Period, v.Due), st.Heading)
	case v.Quarter != nil:
		heading(w, i18n.Sprintf("\nJPK_V7K %s with the VAT-7K of %s (due %s)\n", e.Period, e.Period.QuarterLabel(), v.Due), st.Heading)
	default:
		heading(w, i18n.Sprintf("\nJPK_V7M %s (due %s)\n", e.Period, v.Due), st.Heading)
	}
	inCurrency := map[string]SaleInvoice{}
	for _, s := range e.Sales {
		if s.Invoice.ForeignCurrency() {
			inCurrency[s.Invoice.Number] = s.Invoice
		}
	}
	for _, r := range v.Rows {
		if r.Domestic() {
			i18n.Fprintf(w, "  NIP %s  %s  %s  KSeF %s  sale %s  %s%s%s\n", r.BuyerVATID, r.BuyerName, r.Invoice,
				ksefOrMarker(r), r.SaleDate, r.domestic(), domesticCause(r), currencyNote(inCurrency, r))
			continue
		}
		if r.NPKind() == NPI {
			buyer := r.BuyerCountry + " " + r.BuyerVATID
			if r.BuyerVATID == "" {
				buyer = i18n.Sprintf("%s, no tax ID", r.BuyerCountry)
			}
			i18n.Fprintf(w, "  %s  %s  %s  KSeF %s  sale %s  np I  K_11 %s, not in VAT-UE\n", buyer, r.BuyerName, r.Invoice,
				ksefOrMarker(r), r.SaleDate, r.K11.StringFixed(2))
			continue
		}
		i18n.Fprintf(w, "  %s%s  %s  %s  KSeF %s  sale %s  K_11 %s  K_12 %s\n", r.BuyerCountry, r.BuyerVATID, r.BuyerName, r.Invoice,
			ksefOrMarker(r), r.SaleDate, r.K11.StringFixed(2), r.K12.StringFixed(2))
	}
	writePurchaseVAT(w, v)
	if v.Exempt {
		// nothing declared: VAT-UE below still lists the services to EU
		// businesses
	} else if v.LedgerOnly() {
		i18n.Fprintf(w, "  no declaration and no VAT to pay this month: the quarter %s is declared with %s, from the surplus of %s PLN carried into it\n",
			e.Period.QuarterLabel(), e.Period.QuarterEnd(), v.Carry.StringFixed(0))
	} else {
		if v.Quarter != nil {
			i18n.Fprintf(w, "  the declaration's figures are the quarter's, %s to %s; the rows above are this month's\n", v.Quarter.From, v.Quarter.To)
		}
		i18n.Fprintf(w, "  P_11 %s  P_12 %s  VAT due %s\n", v.P11.StringFixed(0), v.P12.StringFixed(0), v.VATDue.StringFixed(0))
		if d := (DomesticVAT{v.P15.Decimal, v.P16.Decimal, v.P17.Decimal, v.P18.Decimal, v.P19.Decimal, v.P20.Decimal}); !d.IsZero() {
			i18n.Fprintf(w, "  domestic sales: %s\n", d.declarationString())
		}
		if !v.P38.IsZero() || !v.P48.IsZero() {
			i18n.Fprintf(w, "  P_38 %s  P_39 %s  P_48 %s  P_51 %s\n", v.P38.StringFixed(0), v.P39.StringFixed(0), v.P48.StringFixed(0), v.P51.StringFixed(0))
		}
		if !v.P53.IsZero() {
			i18n.Fprintf(w, "  VAT surplus (nadwyżka) P_53 %s: refund P_54 %s, carried to the next month P_62 %s\n",
				v.P53.StringFixed(0), v.P54.StringFixed(0), v.P62.StringFixed(0))
		}
	}

	writeVAT9M(w, st, e.Period, e.VAT9M)

	heading(w, i18n.Sprintf("\nVAT-UE %s part E (due %s)\n", e.Period, e.VATUE.Due), st.Heading)
	if len(e.VATUE.Services) == 0 {
		i18n.Fprintf(w, "  no services\n")
	}
	for _, s := range e.VATUE.Services {
		i18n.Fprintf(w, "  %s  %s  %s\n", s.Country, s.VATID, s.Amount.StringFixed(0))
	}

	if len(e.KorektaNeeded) > 0 {
		heading(w, i18n.Sprintf("\nKOREKTA NEEDED\n"), st.Alert)
		for _, k := range e.KorektaNeeded {
			i18n.Fprintf(w, "  %s %s (%s): %s, %s -> %s PLN\n", k.Period, k.Invoice, k.Target, strings.Join(k.Declarations, ", "), k.OldPLN.StringFixed(2), k.NewPLN.StringFixed(2))
			if len(k.Corrections) > 0 {
				i18n.Fprintf(w, "    by %s\n", strings.Join(k.Corrections, ", "))
			}
		}
	}

	var problems, notes []Problem
	for _, pr := range e.Problems {
		if nonBlockingKinds[pr.Kind] {
			notes = append(notes, pr)
		} else {
			problems = append(problems, pr)
		}
	}
	if len(notes) > 0 {
		heading(w, i18n.Sprintf("\nNOTES\n"), st.Heading)
		for _, pr := range notes {
			i18n.Fprintf(w, "  %s\n", ProblemText(pr))
		}
	}
	if len(problems) > 0 {
		heading(w, i18n.Sprintf("\nPROBLEMS\n"), st.Alert)
		for _, pr := range problems {
			i18n.Fprintf(w, "  %s\n", apply(st.Problem, ProblemText(pr)))
		}
	}
}

// domesticCause says why a domestic row is taxed in its month, when it is
// not the completion of the service or a correction: a payment (under the
// cash method, or before completion), or the rest unpaid on day 180
// currencyNote is how a row of a Polish sale in another currency got its
// PLN: the VAT in PLN as printed, the base at the invoice's rate; empty for
// a PLN sale
func currencyNote(inCurrency map[string]SaleInvoice, r JPKRow) string {
	inv, ok := inCurrency[r.rowInvoice()]
	if !ok {
		return ""
	}
	if inv.ExchangeRate == nil {
		return i18n.Sprintf("  (%s: the VAT in PLN as printed, no rate printed)", inv.Currency)
	}
	return i18n.Sprintf("  (%s at %s: the VAT in PLN as printed)", inv.Currency, inv.ExchangeRate.Text())
}

func domesticCause(r JPKRow) string {
	switch r.Cause {
	case VATCausePayment:
		return i18n.Sprintf("  paid on %s", r.TaxPoint)
	case VATCauseCap:
		return i18n.Sprintf("  day 180, %s: the rest unpaid", r.TaxPoint)
	}
	return ""
}

// writePurchaseVAT prints the import of services rows, the deduction rows and
// their totals
// writeVAT9M writes the VAT-9M of a month exempt all month with an import of
// services: each import, and the fields to file
func writeVAT9M(w io.Writer, st SummaryStyle, m Month, v *VAT9MMonth) {
	if v == nil {
		return
	}
	heading(w, i18n.Sprintf("\nVAT-9M %s, the imports of services of a month of the exemption (due %s)\n", m, v.Due), st.Heading)
	for _, r := range v.Rows {
		vatField := "P_11"
		if r.Field == FieldVAT9MEU {
			vatField = "P_13"
		}
		i18n.Fprintf(w, "  %s  %s  %s  tax point %s  %s %s  %s %s\n", r.SupplierCountry, r.SupplierName, r.Document,
			r.TaxPoint, r.Field, r.Net.StringFixed(2), vatField, r.VAT.StringFixed(2))
	}
	i18n.Fprintf(w, "  P_10 %s  P_11 %s  P_12 %s  P_13 %s  P_18 %s\n", v.P10.StringFixed(0), v.P11.StringFixed(0),
		v.P12.StringFixed(0), v.P13.StringFixed(0), v.P18.StringFixed(0))
	i18n.Fprintf(w, "  VAT to pay %s PLN (P_18), with no right to deduct it, by %s, to your tax micro-account (mikrorachunek podatkowy)\n", v.P18.StringFixed(0), v.Due)
}

func writePurchaseVAT(w io.Writer, v VATMonth) {
	if len(v.ImportRows) == 0 && len(v.PurchaseRows) == 0 {
		return
	}
	if len(v.ImportRows) > 0 {
		i18n.Fprintf(w, "  import of services (import usług)\n")
	}
	for _, r := range v.ImportRows {
		vatField := "K_28"
		if r.Field == FieldImportEU {
			vatField = "K_30"
		}
		i18n.Fprintf(w, "    %s%s  %s  %s  tax point %s  %s %s  %s %s\n", r.SupplierCountry, r.SupplierVATID, r.SupplierName, r.Document,
			r.TaxPoint, r.Field, r.Net.StringFixed(2), vatField, r.VAT.StringFixed(2))
	}
	if len(v.PurchaseRows) > 0 {
		i18n.Fprintf(w, "  deduction (VAT naliczony)\n")
		for _, r := range v.PurchaseRows {
			if r.SupplierCountry != "PL" {
				i18n.Fprintf(w, "    %s%s  %s  %s  tax point %s  K_42 %s  K_43 %s\n", r.SupplierCountry, r.SupplierVATID, r.SupplierName, r.Document,
					r.TaxPoint, r.K42.StringFixed(2), r.K43.StringFixed(2))
				continue
			}
			ksef := r.KSeFNumber
			if ksef == "" {
				ksef = r.KSeFMarker
			}
			if r.DocumentType != "" {
				ksef += " " + r.DocumentType
			}
			i18n.Fprintf(w, "    NIP %s  %s  %s  KSeF %s  from %s  K_40 %s  K_41 %s  K_42 %s  K_43 %s\n", r.SupplierVATID, r.SupplierName, r.Document,
				ksef, r.TaxPoint, r.K40.StringFixed(2), r.K41.StringFixed(2), r.K42.StringFixed(2), r.K43.StringFixed(2))
		}
	}
	if v.LedgerOnly() {
		return
	}
	i18n.Fprintf(w, "  P_27 %s  P_28 %s  P_29 %s  P_30 %s  P_40 %s  P_41 %s  P_42 %s  P_43 %s\n", v.P27.StringFixed(0), v.P28.StringFixed(0),
		v.P29.StringFixed(0), v.P30.StringFixed(0), v.P40.StringFixed(0), v.P41.StringFixed(0), v.P42.StringFixed(0), v.P43.StringFixed(0))
}

func ksefOrMarker(r JPKRow) string {
	if r.KSeFNumber == "" && r.Marker != "" {
		return r.Marker
	}
	return orDash(r.KSeFNumber)
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// WriteZUSStatus explains a status whose base is not a fixed share of a wage,
// or a first month whose base is reduced to the days of business
func WriteZUSStatus(w io.Writer, z ZUSMonth) {
	if pm := z.PartialMonth; pm != nil {
		days := daysInMonth(z.Period)
		start := z.Period.LastDay().AddDays(1 - pm.InsuredDays)
		i18n.Fprintf(w, "  partial first month from %s: %s × %d/%d = %s\n", start, pm.FullMonthBase.StringFixed(2), pm.InsuredDays, days, z.SocialBase.StringFixed(2))
	}
	switch z.ZUSType {
	case ZUSStartRelief:
		if z.ReliefEnds != nil {
			i18n.Fprintf(w, "  ulga na start until %s, no social contributions\n", z.ReliefEnds)
		}
	case ZUSSmallPlus:
		sp := z.SmallPlus
		if sp == nil {
			i18n.Fprintf(w, "  Mały ZUS Plus: no contribution base, the income figures are missing\n")
			break
		}
		if sp.AnnualRevenue == nil {
			// a snapshot frozen before annual_revenue
			i18n.Fprintf(w, "  Mały ZUS Plus: %d income %s (%s), %d days (%s), computed base %s\n",
				sp.IncomeYear, sp.AnnualIncome.StringFixed(2), sp.IncomeSource, sp.BusinessDays, sp.DaysSource, sp.ComputedBase.StringFixed(2))
			break
		}
		i18n.Fprintf(w, "  Mały ZUS Plus: %d revenue %s (%s), income %s, %d days (%s), computed base %s\n",
			sp.IncomeYear, sp.AnnualRevenue.StringFixed(2), sp.IncomeSource, sp.AnnualIncome.StringFixed(2), sp.BusinessDays, sp.DaysSource, sp.ComputedBase.StringFixed(2))
	}
	writeZUSHoliday(w, z)
}

// writeZUSHoliday explains a wakacje składkowe month: the social contributions
// the state budget finances, the Fundusz Pracy that is waived, and sickness
// insurance that stays due because it was not in force in the two months
// before
func writeZUSHoliday(w io.Writer, z ZUSMonth) {
	h := z.Holiday
	if h == nil {
		return
	}
	if h.Exempt.LabourFund.IsZero() {
		i18n.Fprintf(w, "  wakacje składkowe: social contributions %s financed by the state budget\n", h.Exempt.SocialTotal.StringFixed(2))
	} else {
		i18n.Fprintf(w, "  wakacje składkowe: social contributions %s financed by the state budget, Fundusz Pracy %s waived\n",
			h.Exempt.SocialTotal.StringFixed(2), h.Exempt.LabourFund.StringFixed(2))
	}
	if z.Expected.Sickness.IsPositive() {
		i18n.Fprintf(w, "  sickness insurance (chorobowe) %s stays due: the exemption needs it in both %s and %s\n",
			z.Expected.Sickness.StringFixed(2), addMonths(z.Period, -2), addMonths(z.Period, -1))
	}
}

// labelWidth is the width of the longest label in rows, in runes, so a block
// of label and value lines stays aligned in every language
func labelWidth(rows [][2]string) int {
	width := 0
	for _, r := range rows {
		width = max(width, utf8.RuneCountInString(r[0]))
	}
	return width
}

// writeZUSBlock prints a month's expected ZUS DRA next to what was paid
func writeZUSBlock(w io.Writer, st SummaryStyle, period Month, z ZUSMonth) {
	heading(w, i18n.Sprintf("\nZUS DRA %s (due %s)\n", period, z.Due), st.Heading)
	if z.ZUSType != "" {
		i18n.Fprintf(w, "  %s, contribution base (podstawa wymiaru) %s\n", ZUSTypeName(z.ZUSType), z.SocialBase.StringFixed(2))
		WriteZUSStatus(w, z)
		labels := [][2]string{{i18n.T("social contributions (składki społeczne)")}, {i18n.T("Fundusz Pracy")}, {i18n.T("health contribution (składka zdrowotna)")}}
		width := labelWidth(labels)
		zusLine := func(label string, expected, paid Money, note string) {
			i18n.Fprintf(w, "  %-*s  expected %10s  paid %10s%s\n", width, label, expected.StringFixed(2), paid.StringFixed(2), note)
		}
		zusLine(labels[0][0], z.Expected.SocialTotal, z.Paid.Social, "")
		zusLine(labels[1][0], z.Expected.LabourFund, z.Paid.LabourFund, "")
		basis := i18n.Sprintf("  (revenue less social contributions, YTD %s)", z.HealthBracket.Basis.StringFixed(2))
		if y := z.HealthBracket.BasisYear; y != 0 {
			basis = i18n.Sprintf("  (revenue less social contributions, %d: %s)", y, z.HealthBracket.Basis.StringFixed(2))
		}
		zusLine(labels[2][0], z.Expected.Health, z.Paid.Health, basis)
		if r := z.HealthReconciliation; r != nil {
			i18n.Fprintf(w, "  rozliczenie roczne %d: %s months × %s%% bracket (revenue less social contributions %s) = %s, declared %s\n",
				r.Year, strconv.Itoa(r.Months), r.BaseFraction.Shift(2).String(), r.Basis.StringFixed(2), r.Annual.StringFixed(2), r.Declared.StringFixed(2))
			switch {
			case r.Difference.IsPositive():
				i18n.Fprintf(w, "    to pay with this DRA: %s\n", r.Difference.StringFixed(2))
			case r.Difference.IsNegative():
				i18n.Fprintf(w, "    overpaid: %s (to be refunded or credited)\n", r.Difference.Neg().StringFixed(2))
			}
		}
	}
}

// PreStartExport is the ZUS DRA of the month before the books start: filed
// in the start month, and paid then, so the books need its figures
type PreStartExport struct {
	Period   Month     `json:"period"`
	Status   string    `json:"status"`
	ZUS      ZUSMonth  `json:"zus"`
	Problems []Problem `json:"problems"`
}

// StatusBeforeStart marks the month before the books start
const StatusBeforeStart = "before_start"

// PreStartMonth returns the month before the books start
func (l *Ledger) PreStartMonth() (Month, bool) {
	if l.Opening == nil {
		return Month{}, false
	}
	return l.Opening.Start.FirstDay().AddDays(-1).Month(), true
}

// PreStart returns the ZUS DRA of the month before the books start
func (l *Ledger) PreStart() (PreStartExport, bool) {
	m, ok := l.PreStartMonth()
	if !ok {
		return PreStartExport{}, false
	}
	z, probs := l.ExpectedZUS(m)
	if probs == nil {
		probs = []Problem{}
	}
	return PreStartExport{Period: m, Status: StatusBeforeStart, ZUS: z, Problems: sortProblems(probs)}, true
}

// WritePreStartSummary prints the ZUS DRA of the month before the books start
func WritePreStartSummary(w io.Writer, e PreStartExport) {
	WritePreStartSummaryStyled(w, e, SummaryStyle{})
}

// WritePreStartSummaryStyled is WritePreStartSummary painted by st
func WritePreStartSummaryStyled(w io.Writer, e PreStartExport, st SummaryStyle) {
	heading(w, i18n.Sprintf("%s (before the books start: ZUS DRA only)\n", e.Period), st.Heading)
	writeZUSBlock(w, st, e.Period, e.ZUS)
	if len(e.Problems) > 0 {
		heading(w, i18n.Sprintf("\nPROBLEMS\n"), st.Alert)
		for _, pr := range e.Problems {
			i18n.Fprintf(w, "  %s\n", apply(st.Problem, ProblemText(pr)))
		}
	}
}
