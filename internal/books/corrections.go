package books

import (
	"fmt"
	"sort"
	"strings"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// declarations a correction can require
const (
	DeclPPE    = "ppe"
	DeclJPK    = "jpk_v7m"
	DeclVATUE  = "vat_ue"
	DeclZUSDRA = "zus_dra"
	DeclVAT9M  = "vat_9m"
)

// difference is an invoice whose figures for a closed month no longer match
// what was filed
type difference struct {
	Invoice    string
	Period     Month
	FiledPIT   pitVec
	CurrentPIT pitVec
	FiledVAT   decimal.Decimal
	CurrentVAT decimal.Decimal
	// FiledDomestic and CurrentDomestic are a domestic sale's net and VAT
	// per rate (K_15 to K_20); FiledVAT and CurrentVAT stay an np sale's K_11
	FiledDomestic   DomesticVAT
	CurrentDomestic DomesticVAT
	// FiledUE and CurrentUE report an np sale in VAT-UE: np II to another EU
	// member state in the closed rows, and now; an np I sale is in K_11 only
	FiledUE, CurrentUE bool
	Decision           *Correction
	// npVATOnly is an np sale whose closed month changed in K_11 alone, with
	// no PIT to correct: it needs no books correct decision, only the
	// korekta and the amend (an invoice issued before its services ended,
	// converted at the rate before its issue date since plan 3b, or an
	// issue date edited)
	npVATOnly bool
	// explanation is what the month's mistake correction invoices, and the
	// new invoices following a correction to zero, change: corrected in the
	// closed month by themselves (target original)
	explanation
}

// explanation is the part of a closed month's difference that correction
// invoices explain, with the register lines its amend writes
type explanation struct {
	ExplainedPIT pitVec
	ExplainedVAT decimal.Decimal
	// ExplainedDomestic is the part of a domestic sale's change its mistake
	// correction invoices explain
	ExplainedDomestic DomesticVAT
	// Documents are those corrections and new invoices, Lines their lines
	Documents []string
	Lines     []RegisterEntry
	reasons   []string
	booked    Date
}

func (d difference) pitDiff() pitVec          { return d.CurrentPIT.minus(d.FiledPIT) }
func (d difference) vatDiff() decimal.Decimal { return d.CurrentVAT.Sub(d.FiledVAT) }

// domesticDiff is the change of a domestic sale's figures, restDomestic the
// part no correction invoice explains
func (d difference) domesticDiff() DomesticVAT { return d.CurrentDomestic.sub(d.FiledDomestic) }
func (d difference) restDomestic() DomesticVAT { return d.domesticDiff().sub(d.ExplainedDomestic) }

// restPIT and restVAT are the change no correction invoice explains, which
// needs a books correct decision
func (d difference) restPIT() pitVec          { return d.pitDiff().minus(d.ExplainedPIT) }
func (d difference) restVAT() decimal.Decimal { return d.vatDiff().Sub(d.ExplainedVAT) }

// explainedOnly reports a difference that correction invoices explain whole
func (d difference) explainedOnly() bool {
	return len(d.Documents) > 0 && d.restPIT().isZero() && d.restVAT().IsZero() && d.restDomestic().IsZero()
}

// sharesOnly reports a PIT difference that only moves revenue between rates:
// a misclassification of the closed month, corrected there
func (d difference) sharesOnly() bool {
	return !d.restPIT().isZero() && d.restPIT().total().IsZero()
}

// originalPIT is the PIT change corrected in the closed month itself: what
// correction invoices explain, and the rest when decided with target original
func (d difference) originalPIT() pitVec {
	out := pitVec{}.add(d.ExplainedPIT.parts())
	if d.Decision != nil && d.Decision.Target == CorrectOriginal && !d.explainedOnly() {
		out = out.add(d.restPIT().parts())
	}
	return out
}

// pitVec is PIT revenue per ryczałt rate, keyed by the rate
type pitVec map[string]RateAmount

// add adds parts to v, creating it when nil
func (v pitVec) add(parts []RateAmount) pitVec {
	if v == nil {
		v = pitVec{}
	}
	for _, p := range parts {
		key := p.Rate.String()
		ra, ok := v[key]
		if !ok {
			ra = RateAmount{Rate: p.Rate, Amount: NewMoney(decimal.Zero)}
		}
		ra.Amount = NewMoney(ra.Amount.Add(p.Amount.Decimal))
		v[key] = ra
	}
	return v
}

// minus returns v − o per rate
func (v pitVec) minus(o pitVec) pitVec {
	out := pitVec{}.add(v.parts())
	for _, p := range o.parts() {
		out = out.add([]RateAmount{{Rate: p.Rate, Amount: NewMoney(p.Amount.Neg())}})
	}
	return out
}

func (v pitVec) total() decimal.Decimal {
	t := decimal.Zero
	for _, p := range v {
		t = t.Add(p.Amount.Decimal)
	}
	return t
}

func (v pitVec) isZero() bool {
	for _, p := range v {
		if !p.Amount.IsZero() {
			return false
		}
	}
	return true
}

// parts returns the non-zero amounts, highest rate first
func (v pitVec) parts() []RateAmount {
	var out []RateAmount
	for _, p := range v {
		if !p.Amount.IsZero() {
			out = append(out, p)
		}
	}
	sortRates(out)
	return out
}

// pitChange formats filed and current PIT for messages: "a -> b" with one
// rate, "12% a -> b, 8.5% c -> d" with several
func pitChange(filed, current pitVec) string {
	rates := pitVec{}.add(filed.parts()).add(current.parts())
	if len(rates) <= 1 {
		return fmt.Sprintf("%s -> %s", NewMoney(filed.total()).StringFixed(2), NewMoney(current.total()).StringFixed(2))
	}
	var list []RateAmount
	for _, r := range rates {
		list = append(list, r)
	}
	sortRates(list)
	out := make([]string, len(list))
	for i, r := range list {
		k := r.Rate.String()
		out[i] = fmt.Sprintf("%s%% %s -> %s", r.Rate.Shift(2).String(), filed[k].Amount.StringFixed(2), current[k].Amount.StringFixed(2))
	}
	return strings.Join(out, ", ")
}

// korekta is a Korekta with the open month it is reported in
type korekta struct {
	Korekta
	enteredIn Month
}

// findDifferences compares, for every closed month, the current figures of
// each invoice with what its snapshots record, and attaches the latest
// correction decision for that invoice and month
func (l *Ledger) findDifferences() []difference {
	var diffs []difference
	filed := l.filedDocuments()
	for _, c := range l.Closed {
		explained := l.explainedIn(c.Month, filed)
		filedPIT := map[string]pitVec{}
		filedVAT := map[string]decimal.Decimal{}
		currentPIT := map[string]pitVec{}
		currentVAT := map[string]decimal.Decimal{}
		filedDomestic := map[string]DomesticVAT{}
		currentDomestic := map[string]DomesticVAT{}
		filedUE, currentUE := map[string]bool{}, map[string]bool{}
		invoices := map[string]bool{}

		// a closed month's PIT figures can be corrected by lines in later
		// closed months (target current), so look at every snapshot
		for _, other := range l.Closed {
			for _, e := range other.Register {
				if e.corrects() == c.Month {
					filedPIT[e.invoice()] = filedPIT[e.invoice()].add(e.Parts())
					invoices[e.invoice()] = true
				}
			}
		}
		for _, r := range c.VATRows {
			if r.Domestic() {
				filedDomestic[r.rowInvoice()] = filedDomestic[r.rowInvoice()].add(r.domestic())
			} else {
				filedVAT[r.rowInvoice()] = filedVAT[r.rowInvoice()].Add(r.K11.Decimal)
				filedUE[r.rowInvoice()] = filedUE[r.rowInvoice()] || r.NPKind() == NPII && EUBuyerCountry(r.BuyerCountry)
			}
			invoices[r.rowInvoice()] = true
		}

		incomplete := map[string]bool{}
		for inv, amount := range l.pitAmounts(c.Month) {
			currentPIT[inv] = amount
			invoices[inv] = true
		}
		for _, s := range l.Sales {
			currentUE[s.Invoice.Number] = s.Invoice.NPKind() == NPII
			if s.pitIncompleteIn(c.Month) || s.fxIncomplete[c.Month] {
				invoices[s.Invoice.Number] = true
				incomplete[s.Invoice.Number] = true
			}
			if d := s.domesticIn(c.Month); !d.IsZero() {
				invoices[s.Invoice.Number] = true
				currentDomestic[s.Invoice.Number] = d
			}
			for _, p := range l.npVATIn(s, c.Month) {
				invoices[s.Invoice.Number] = true
				if p == nil {
					incomplete[s.Invoice.Number] = true
				} else {
					currentVAT[s.Invoice.Number] = currentVAT[s.Invoice.Number].Add(p.Decimal)
				}
			}
		}

		for inv := range invoices {
			// a missing rate is already a problem; comparing would invent a change
			if incomplete[inv] {
				continue
			}
			d := difference{Invoice: inv, Period: c.Month,
				FiledPIT: filedPIT[inv], CurrentPIT: currentPIT[inv],
				FiledVAT: filedVAT[inv], CurrentVAT: currentVAT[inv],
				FiledDomestic: filedDomestic[inv], CurrentDomestic: currentDomestic[inv],
				FiledUE: filedUE[inv], CurrentUE: currentUE[inv]}
			if x, ok := explained[inv]; ok {
				d.explanation = *x
			}
			if d.pitDiff().isZero() && d.vatDiff().IsZero() && d.domesticDiff().IsZero() {
				continue
			}
			d.Decision = l.decisionFor(inv, c.Month)
			if d.explainedOnly() {
				d.Decision = &Correction{Schema: SchemaCorrection, Invoice: inv, Period: c.Month, Target: CorrectOriginal,
					DecidedOn: d.booked, Reason: strings.Join(d.reasons, "; ")}
			}
			if d.domesticDiff().IsZero() && d.restPIT().isZero() && !d.restVAT().IsZero() {
				// a decision recorded for it stays valid and is not needed
				d.npVATOnly = true
				d.Decision = &Correction{Schema: SchemaCorrection, Invoice: inv, Period: c.Month, Target: CorrectOriginal,
					DecidedOn: c.Month.LastDay(), Reason: i18n.Sprintf("K_11 changed with no change of PIT")}
			}
			diffs = append(diffs, d)
		}
	}

	sort.Slice(diffs, func(i, j int) bool {
		if diffs[i].Period != diffs[j].Period {
			return diffs[i].Period.Before(diffs[j].Period)
		}
		return diffs[i].Invoice < diffs[j].Invoice
	})
	for _, d := range diffs {
		if d.explainedOnly() {
			continue
		}
		subject := i18n.M("invoice %s in %s", d.Invoice, d.Period)
		domestic := !d.restDomestic().IsZero()
		resplit, byVAT := l.resplitBy(d.Invoice, d.Period)
		if d.npVATOnly {
			form := JPKForm(l.JPKStructure(d.Period))
			if d.FiledUE || d.CurrentUE {
				l.korektaProblem(KindClosedVATChanged, subject, d.Period,
					i18n.M("closed with K_11 %s PLN, it is %s PLN now, with no change of PIT; file a %s korekta and the month's VAT-UE as it is now (aga books vat-ue %s), then run: aga books period amend %s",
						NewMoney(d.FiledVAT).StringFixed(2), NewMoney(d.CurrentVAT).StringFixed(2), form, d.Period, d.Period))
				continue
			}
			l.korektaProblem(KindClosedVATChanged, subject, d.Period,
				i18n.M("closed with K_11 %s PLN, it is %s PLN now, with no change of PIT; file a %s korekta and run: aga books period amend %s",
					NewMoney(d.FiledVAT).StringFixed(2), NewMoney(d.CurrentVAT).StringFixed(2), form, d.Period))
			continue
		}
		switch {
		case domestic && d.Decision == nil:
			l.problem(KindUnresolvedCorrection, subject, "",
				i18n.M("changed since %s was closed (PIT %s PLN, domestic VAT %s -> %s); its VAT is corrected in %s itself, by a JPK korekta; record a decision: aga books correct %s --period %s --target original --reason ...",
					d.Period, pitChange(d.FiledPIT, d.CurrentPIT), d.FiledDomestic, d.CurrentDomestic, d.Period, d.Invoice, d.Period))
		case domestic && d.Decision.Target == CorrectCurrent:
			l.problem(KindUnresolvedCorrection, subject, "",
				i18n.M("the domestic VAT changed since %s was closed (%s -> %s), and it is corrected in %s itself, by a JPK korekta, not in the current month; record a new decision: aga books correct %s --period %s --target original --reason ...",
					d.Period, d.FiledDomestic, d.CurrentDomestic, d.Period, d.Invoice, d.Period))
		case d.Decision == nil && d.sharesOnly():
			l.problem(KindUnresolvedCorrection, subject, "",
				i18n.M("changed since %s was closed (PIT %s PLN, VAT %s -> %s PLN): only the ryczałt rates changed; record a decision: aga books correct %s --period %s --target original --reason ...",
					d.Period, pitChange(d.FiledPIT, d.CurrentPIT), d.FiledVAT.StringFixed(2), d.CurrentVAT.StringFixed(2), d.Invoice, d.Period))
		case d.Decision == nil && byVAT && !domestic:
			l.problem(KindUnresolvedCorrection, subject, "",
				i18n.M("changed since %s was closed (PIT %s PLN): the VAT paid in PLN on %s re-split the invoice's payments, so a payment in %s is more of its net than the books said then; record a decision: aga books correct %s --period %s --target original|current --reason ...",
					d.Period, pitChange(d.FiledPIT, d.CurrentPIT), resplit, d.Period, d.Invoice, d.Period))
		case d.Decision == nil:
			l.problem(KindUnresolvedCorrection, subject, "",
				i18n.M("changed since %s was closed (PIT %s PLN, VAT %s -> %s PLN); record a decision: aga books correct %s --period %s --target original|current --reason ...",
					d.Period, pitChange(d.FiledPIT, d.CurrentPIT), d.FiledVAT.StringFixed(2), d.CurrentVAT.StringFixed(2), d.Invoice, d.Period))
		case d.Decision.Target == CorrectCurrent && d.sharesOnly():
			l.problem(KindUnresolvedCorrection, subject, "",
				i18n.M("only the ryczałt rates changed (PIT %s PLN), which corrects %s itself; record a new decision: aga books correct %s --period %s --target original --reason ...",
					pitChange(d.FiledPIT, d.CurrentPIT), d.Period, d.Invoice, d.Period))
		}
	}
	return diffs
}

// decisionFor returns the latest correction decision for an invoice and month
func (l *Ledger) decisionFor(invoice string, m Month) *Correction {
	var found *Correction
	for i, c := range l.Corrections {
		if c.Invoice == invoice && c.Period == m && (found == nil || found.DecidedOn.Before(c.DecidedOn)) {
			found = &l.Corrections[i]
		}
	}
	return found
}

// currentCorrectionEntries are register lines in the first open month for PIT
// differences decided with target current
func (l *Ledger) currentCorrectionEntries() []RegisterEntry {
	if len(l.Open) == 0 || l.Settings == nil {
		return nil
	}
	firstOpenDay := l.Open[0].FirstDay()
	var entries []RegisterEntry
	for _, d := range l.diffs {
		if d.Decision == nil || d.Decision.Target != CorrectCurrent || d.restPIT().isZero() || d.sharesOnly() {
			continue
		}
		revenue := d.Decision.DecidedOn
		if revenue.Before(firstOpenDay) {
			revenue = firstOpenDay
		}
		period := d.Period
		entries = append(entries, RegisterEntry{
			EntryDate:      d.Decision.DecidedOn,
			RevenueDate:    revenue,
			Document:       d.Invoice,
			Notes:          fmt.Sprintf("korekta %s z %s", d.Invoice, d.Period),
			CorrectsPeriod: &period,
		}.withParts(d.restPIT().parts()))
	}
	return entries
}

// korekty lists the declarations of closed months that need correcting,
// reported in the first open month
func (l *Ledger) korekty() []korekta {
	if len(l.Open) == 0 {
		return nil
	}
	var out []korekta
	for _, d := range l.diffs {
		if d.Decision == nil {
			continue
		}
		if d.Decision.Target == CorrectCurrent && d.sharesOnly() {
			continue // reported as a problem
		}
		var decls []string
		// a revenue change never corrects the month's own DRA: in the
		// current-year mode it is counted in the next DRA and the rozliczenie
		// roczne, in the previous-year mode the month's DRA does not depend on
		// it; DRAs that do change show closed_zus_changed (zusKorektaNeeded)
		if original := d.originalPIT(); !original.isZero() {
			decls = append(decls, DeclPPE)
		}
		switch {
		case !d.vatDiff().IsZero():
			decls = append(decls, DeclJPK)
			if d.FiledUE || d.CurrentUE {
				// an np I sale is in K_11 only, never in VAT-UE
				decls = append(decls, DeclVATUE)
			}
		case !d.domesticDiff().IsZero():
			// a domestic sale is never in VAT-UE
			decls = append(decls, DeclJPK)
		}
		if len(decls) == 0 {
			continue
		}
		oldPLN, newPLN := d.FiledPIT.total(), d.CurrentPIT.total()
		var byRate []KorektaRate
		switch {
		case d.pitDiff().isZero() && !d.domesticDiff().IsZero():
			oldPLN, newPLN = d.FiledDomestic.VAT(), d.CurrentDomestic.VAT()
		case d.pitDiff().isZero():
			oldPLN, newPLN = d.FiledVAT, d.CurrentVAT
		default:
			byRate = korektaRates(d.FiledPIT, d.CurrentPIT)
		}
		document := ""
		if d.npVATOnly {
			document = DocumentNPVAT
		}
		out = append(out, korekta{
			Korekta: Korekta{
				Period: d.Period, Invoice: d.Invoice, Document: document, Target: d.Decision.Target, Declarations: decls,
				OldPLN: NewMoney(oldPLN), NewPLN: NewMoney(newPLN), ByRate: byRate, Reason: d.Decision.Reason,
				Corrections: d.Documents,
			},
			enteredIn: l.Open[0],
		})
	}
	return out
}

// amendLines are the correction lines an amend of closed month m adds to its
// register: the lines of its correction invoices and of the new invoices
// following a correction to zero, and PIT differences decided with target
// original
func (l *Ledger) amendLines(m Month) []RegisterEntry {
	var lines []RegisterEntry
	for _, d := range l.diffs {
		if d.Period != m || d.Decision == nil {
			continue
		}
		lines = append(lines, d.Lines...)
		if d.explainedOnly() || d.Decision.Target != CorrectOriginal || d.restPIT().isZero() {
			continue
		}
		period := m
		lines = append(lines, RegisterEntry{
			EntryDate:      d.Decision.DecidedOn,
			RevenueDate:    m.LastDay(),
			Document:       d.Invoice,
			Notes:          fmt.Sprintf("korekta %s z %s", d.Invoice, m),
			CorrectsPeriod: &period,
		}.withParts(d.restPIT().parts()))
	}
	return lines
}

// filedDocuments are the documents closed months filed: register lines and
// JPK_V7M rows
func (l *Ledger) filedDocuments() map[string]bool {
	out := map[string]bool{}
	for _, c := range l.Closed {
		for _, e := range c.Register {
			out[e.Document] = true
		}
		for _, r := range c.VATRows {
			out[r.Invoice] = true
		}
	}
	return out
}

// explainedIn finds, by invoice, what closed month m's mistake correction
// invoices and the new invoices following a correction to zero change, of
// those the month has not filed yet
func (l *Ledger) explainedIn(m Month, filed map[string]bool) map[string]*explanation {
	out := map[string]*explanation{}
	get := func(invoice string) *explanation {
		if out[invoice] == nil {
			out[invoice] = &explanation{}
		}
		return out[invoice]
	}
	note := func(x *explanation, doc, reason string, booked Date) {
		x.Documents = append(x.Documents, doc)
		x.reasons = append(x.reasons, reason)
		if x.booked.Before(booked) {
			x.booked = booked
		}
	}
	followed := map[string]SaleCorrection{}
	period := m
	for _, s := range l.Sales {
		for _, b := range s.Corrections {
			c := b.Correction
			if c.FollowedBy != "" {
				followed[c.FollowedBy] = c
			}
			if c.Cause != CauseMistake || filed[c.Number] {
				continue
			}
			var x *explanation
			if p := b.PIT; p != nil && p.Period == m && p.PLN != nil {
				x = get(s.Invoice.Number)
				x.ExplainedPIT = x.ExplainedPIT.add(p.ByRate)
				line := correctionEntry(s, b)
				line.CorrectsPeriod = &period
				x.Lines = append(x.Lines, line)
			}
			if p := b.VAT; p != nil && p.Period == m && p.PLN != nil {
				x = get(s.Invoice.Number)
				if len(p.Rates) > 0 {
					x.ExplainedDomestic = x.ExplainedDomestic.add(domesticOf(p.Rates))
				} else {
					x.ExplainedVAT = x.ExplainedVAT.Add(p.PLN.Decimal)
				}
			}
			if x != nil {
				note(x, c.Number, c.Reason, c.BookedOn)
			}
		}
	}
	for _, s := range l.Sales {
		c, ok := followed[s.Invoice.Number]
		if !ok || filed[s.Invoice.Number] {
			continue
		}
		var x *explanation
		for _, p := range s.pitPortions() {
			if p.Period == m && p.PLN != nil {
				x = get(s.Invoice.Number)
				x.ExplainedPIT = x.ExplainedPIT.add(p.ByRate)
				line := pitEntry(s, p)
				line.CorrectsPeriod = &period
				x.Lines = append(x.Lines, line)
			}
		}
		for _, p := range s.VAT {
			if p.Period == m && p.PLN != nil {
				x = get(s.Invoice.Number)
				if len(p.Rates) > 0 {
					x.ExplainedDomestic = x.ExplainedDomestic.add(domesticOf(p.Rates))
				} else {
					x.ExplainedVAT = x.ExplainedVAT.Add(p.PLN.Decimal)
				}
			}
		}
		if x != nil {
			note(x, s.Invoice.Number, c.Reason, s.Meta.EntryDate())
		}
	}
	return out
}

// korektaRates lists filed and current PIT per rate when a korekta involves
// more than one rate
func korektaRates(filed, current pitVec) []KorektaRate {
	rates := pitVec{}.add(filed.parts()).add(current.parts())
	if len(rates) <= 1 {
		return nil
	}
	var list []RateAmount
	for _, r := range rates {
		list = append(list, r)
	}
	sortRates(list)
	out := make([]KorektaRate, len(list))
	for i, r := range list {
		k := r.Rate.String()
		out[i] = KorektaRate{Rate: r.Rate, OldPLN: NewMoney(filed[k].Amount.Decimal), NewPLN: NewMoney(current[k].Amount.Decimal)}
	}
	return out
}

// SharesOnlyDifference reports whether the change of invoice in closed month m
// only moves its revenue between ryczałt rates
func (l *Ledger) SharesOnlyDifference(invoice string, m Month) bool {
	for _, d := range l.diffs {
		if d.Invoice == invoice && d.Period == m {
			return d.sharesOnly()
		}
	}
	return false
}
