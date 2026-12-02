package books

import (
	"sort"
	"strings"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// purchaseFigures are one purchase's JPK_V7M amounts in one month: the net
// and VAT of its import of services rows and of its deduction rows
type purchaseFigures struct {
	Net, VAT, K40, K41, K42, K43 decimal.Decimal
	// Domestic is set for a Polish invoice, whose korekta is about its
	// deduction rather than self-assessed VAT
	Domestic bool
}

func (a purchaseFigures) equal(b purchaseFigures) bool {
	return a.Net.Equal(b.Net) && a.VAT.Equal(b.VAT) && a.K40.Equal(b.K40) && a.K41.Equal(b.K41) &&
		a.K42.Equal(b.K42) && a.K43.Equal(b.K43)
}

// deducted is the VAT deducted, K_41 + K_43
func (a purchaseFigures) deducted() decimal.Decimal { return a.K41.Add(a.K43) }

// purchaseDifference is a purchase whose figures for a closed month no longer
// match what was filed. Import VAT is only ever corrected in its own month, so
// there is no decision to record: the month is amended.
type purchaseDifference struct {
	Purchase string
	Period   Month
	Filed    purchaseFigures
	Current  purchaseFigures
}

// filedPurchaseFigures sums a snapshot's purchase rows by purchase
func filedPurchaseFigures(imports []ImportRow, deductions []PurchaseRow) map[string]purchaseFigures {
	out := map[string]purchaseFigures{}
	for _, r := range imports {
		f := out[r.Purchase]
		f.Net, f.VAT = f.Net.Add(r.Net.Decimal), f.VAT.Add(r.VAT.Decimal)
		out[r.Purchase] = f
	}
	for _, r := range deductions {
		f := out[r.Purchase]
		f.K40, f.K41 = f.K40.Add(r.K40.Decimal), f.K41.Add(r.K41.Decimal)
		f.K42, f.K43 = f.K42.Add(r.K42.Decimal), f.K43.Add(r.K43.Decimal)
		f.Domestic = f.Domestic || r.SupplierCountry == "PL"
		out[r.Purchase] = f
	}
	return out
}

// currentPurchaseFigures sums the ledger's purchase portions in month m by
// purchase; incomplete lists purchases with a portion in m still without a
// rate
func (l *Ledger) currentPurchaseFigures(m Month) (out map[string]purchaseFigures, incomplete map[string]bool) {
	out, incomplete = map[string]purchaseFigures{}, map[string]bool{}
	// as purchaseRows has them: nothing in a month exempt all month, no
	// deduction on a day of the exemption
	exemptMonth := l.AllExempt(m)
	for _, p := range l.Purchases {
		for _, pt := range p.Portions {
			if pt.Period != m || exemptMonth {
				continue
			}
			if pt.VAT == nil {
				incomplete[p.ID] = true
				continue
			}
			f := out[p.ID]
			f.Net, f.VAT = f.Net.Add(pt.NetPLN.Decimal), f.VAT.Add(pt.VAT.Decimal)
			if p.Invoice.IsDeductible() && !l.StatusOn(pt.TaxPoint).Exempt {
				f.K42, f.K43 = f.K42.Add(pt.NetPLN.Decimal), f.K43.Add(pt.VAT.Decimal)
			}
			out[p.ID] = f
		}
	}
	for _, d := range l.DomesticPurchases {
		for _, pt := range d.Portions {
			if pt.Period != m || exemptMonth || l.deductionLost(d.Invoice, pt.Date) {
				continue
			}
			f := out[d.ID]
			f.K40, f.K41 = f.K40.Add(pt.K40.Decimal), f.K41.Add(pt.K41.Decimal)
			f.K42, f.K43 = f.K42.Add(pt.K42.Decimal), f.K43.Add(pt.K43.Decimal)
			f.Domestic = true
			out[d.ID] = f
		}
	}
	return out, incomplete
}

// findPurchaseDifferences compares every closed month's purchase rows with
// the current figures and reports each change as closed_vat_changed. It
// affects every month, so nothing closes until the input is reverted or the
// month amended.
func (l *Ledger) findPurchaseDifferences() []purchaseDifference {
	var diffs []purchaseDifference
	for _, c := range l.Closed {
		filed := filedPurchaseFigures(c.ImportRows, c.PurchaseRows)
		current, incomplete := l.currentPurchaseFigures(c.Month)
		ids := map[string]bool{}
		for id := range filed {
			ids[id] = true
		}
		for id := range current {
			ids[id] = true
		}
		for id := range ids {
			// a missing rate is already a problem; comparing would invent a change
			if incomplete[id] || filed[id].equal(current[id]) {
				continue
			}
			diffs = append(diffs, purchaseDifference{Purchase: id, Period: c.Month, Filed: filed[id], Current: current[id]})
		}
	}
	sort.Slice(diffs, func(i, j int) bool {
		if diffs[i].Period != diffs[j].Period {
			return diffs[i].Period.Before(diffs[j].Period)
		}
		return diffs[i].Purchase < diffs[j].Purchase
	})
	for _, d := range diffs {
		subject := i18n.M("purchase %s in %s", d.Purchase, d.Period)
		form := JPKForm(l.JPKStructure(d.Period))
		if d.Filed.Domestic || d.Current.Domestic {
			l.korektaProblem(KindClosedVATChanged, subject, d.Period,
				i18n.M("closed with deduction %s PLN, the inputs now give %s PLN; revert the change, move a late invoice to an open month with deduct_in (up to 3 months after the first possible one), or file a %s korekta and run: aga books period amend %s",
					d.Filed.deducted().StringFixed(2), d.Current.deducted().StringFixed(2), form, d.Period))
			continue
		}
		l.korektaProblem(KindClosedVATChanged, subject, d.Period,
			i18n.M("closed with VAT %s and deduction %s PLN, the inputs now give VAT %s and deduction %s PLN; revert the change or file a %s korekta and run: aga books period amend %s",
				d.Filed.VAT.StringFixed(2), d.Filed.K43.StringFixed(2), d.Current.VAT.StringFixed(2), d.Current.K43.StringFixed(2), form, d.Period))
	}
	return diffs
}

// carryDifference is a closed month whose carried surplus (P_39) or refund
// (P_54) no longer matches the chain recomputed from the inputs, because an
// earlier month or the refund record changed
type carryDifference struct {
	Period             Month
	FiledP39, FreshP39 decimal.Decimal
	FiledP54, FreshP54 decimal.Decimal
}

// freshChain recomputes the surplus chain from the inputs alone, ignoring
// what the snapshots filed, so every closed month a change ripples into is
// known at once
func (l *Ledger) freshChain() map[Month]vatChain { return l.computeChain(false) }

// findCarryDifferences reports each closed month whose filed P_39 or P_54
// differs from the fresh chain as closed_vat_changed
func (l *Ledger) findCarryDifferences() []carryDifference {
	if len(l.Closed) == 0 {
		return nil
	}
	fresh := l.freshChain()
	var diffs []carryDifference
	for _, c := range l.Closed {
		link, ok := fresh[c.Month]
		if !ok || c.LedgerOnly {
			// a quarterly month 1 or 2 filed no carry: the quarter's
			// declaration takes the change
			continue
		}
		d := carryDifference{Period: c.Month, FiledP39: c.P39.Decimal, FreshP39: link.P39, FiledP54: c.P54.Decimal, FreshP54: link.P54}
		if d.FiledP39.Equal(d.FreshP39) && d.FiledP54.Equal(d.FreshP54) {
			continue
		}
		diffs = append(diffs, d)
		l.korektaProblem(KindClosedVATChanged, i18n.M("VAT carried into %s", c.Month), c.Month,
			i18n.M("closed with P_39 %s and refund P_54 %s, the inputs now give P_39 %s and P_54 %s; amend %s after the months before it: aga books period amend %s",
				d.FiledP39.StringFixed(0), d.FiledP54.StringFixed(0), d.FreshP39.StringFixed(0), d.FreshP54.StringFixed(0), c.Month, c.Month))
	}
	return diffs
}

// unresolvedVATBefore returns the earliest closed month before m with a
// purchase or carry change, if any
func (l *Ledger) unresolvedVATBefore(m Month) (Month, bool) {
	var first Month
	for _, d := range l.purchaseDiffs {
		if d.Period.Before(m) && (first.IsZero() || d.Period.Before(first)) {
			first = d.Period
		}
	}
	for _, d := range l.carryDiffs {
		if d.Period.Before(m) && (first.IsZero() || d.Period.Before(first)) {
			first = d.Period
		}
	}
	for _, d := range l.quarterDiffs {
		if d.Period.Before(m) && (first.IsZero() || d.Period.Before(first)) {
			first = d.Period
		}
	}
	// a month that changed sides changes the surplus chain
	for _, d := range l.sideDiffs {
		if d.Period.Before(m) && (first.IsZero() || d.Period.Before(first)) {
			first = d.Period
		}
	}
	return first, !first.IsZero()
}

// quarterDifference is a closed quarterly month 3 whose VAT-7K, as filed,
// no longer matches the quarter's figures from the rows: a change in one of
// the quarter's months moved a whole-PLN field of the declaration
type quarterDifference struct {
	Period       Month
	Filed, Fresh JPKV7MDeclaration
}

// balance is a declaration's VAT position: the VAT to pay, or the surplus as
// a negative amount
func (d JPKV7MDeclaration) balance() decimal.Decimal { return d.P51.Sub(d.P53.Decimal) }

// quarterFields are the fields of a declaration the quarter's rows give, by
// name; P_39 and the refund are the carry differences'
func quarterFields(d JPKV7MDeclaration) []struct {
	name  string
	value WholePLN
} {
	return []struct {
		name  string
		value WholePLN
	}{{"P_11", d.P11}, {"P_12", d.P12}, {"P_15", d.P15}, {"P_16", d.P16}, {"P_17", d.P17}, {"P_18", d.P18},
		{"P_19", d.P19}, {"P_20", d.P20}, {"P_27", d.P27}, {"P_28", d.P28}, {"P_29", d.P29}, {"P_30", d.P30},
		{"P_37", d.P37}, {"P_38", d.P38}, {"P_40", d.P40}, {"P_41", d.P41}, {"P_42", d.P42}, {"P_43", d.P43}}
}

// sameQuarterFigures reports whether two declarations agree on the fields
// the quarter's rows give
func sameQuarterFigures(a, b JPKV7MDeclaration) bool {
	filed, fresh := quarterFields(a), quarterFields(b)
	for i := range filed {
		if !filed[i].value.Equal(fresh[i].value.Decimal) {
			return false
		}
	}
	return true
}

// quarterChanges names the fields where two declarations differ, as filed
// and as now: "P_12 21415", "P_12 400"
func quarterChanges(a, b JPKV7MDeclaration) (filed, fresh string) {
	was, now := quarterFields(a), quarterFields(b)
	var f, n []string
	for i := range was {
		if !was[i].value.Equal(now[i].value.Decimal) {
			f = append(f, was[i].name+" "+was[i].value.StringFixed(0))
			n = append(n, now[i].name+" "+now[i].value.StringFixed(0))
		}
	}
	return strings.Join(f, ", "), strings.Join(n, ", ")
}

// findQuarterDifferences reports each closed quarterly month 3 whose filed
// VAT-7K differs from the quarter's figures now as closed_vat_changed: the
// month's ledger korekta, if any, comes with the months before it; this one
// is the declaration's
func (l *Ledger) findQuarterDifferences() []quarterDifference {
	var diffs []quarterDifference
	for _, c := range l.Closed {
		if !c.Quarter {
			continue
		}
		v, _ := l.VAT(c.Month)
		fresh := JPKV7MModelOf(c.Month, v, nil).Declaration
		if sameQuarterFigures(c.Declared, fresh) {
			continue
		}
		diffs = append(diffs, quarterDifference{Period: c.Month, Filed: c.Declared, Fresh: fresh})
		subject := i18n.M("the VAT-7K of %s", c.Month.QuarterLabel())
		if c.Declared.P38.Equal(fresh.P38.Decimal) && c.Declared.P48.Equal(fresh.P48.Decimal) {
			// the VAT position stands: name what moved, such as P_12 when a
			// sale's np kind changed
			was, now := quarterChanges(c.Declared, fresh)
			l.korektaProblem(KindClosedVATChanged, subject, c.Month,
				i18n.M("filed with %s, the quarter's months now give %s; write the korekta of its declaration (aga books jpk-v7k %s), file it, and run: aga books period amend %s",
					was, now, c.Month, c.Month))
			continue
		}
		l.korektaProblem(KindClosedVATChanged, subject, c.Month,
			i18n.M("filed with P_38 %s and P_48 %s, the quarter's months now give P_38 %s and P_48 %s; write the korekta of its declaration (aga books jpk-v7k %s), file it, and run: aga books period amend %s",
				c.Declared.P38.StringFixed(0), c.Declared.P48.StringFixed(0), fresh.P38.StringFixed(0), fresh.P48.StringFixed(0), c.Month, c.Month))
	}
	return diffs
}

// DocumentVATQuarter marks a korekta of a quarter's VAT-7K
const DocumentVATQuarter = "vat_quarter"

// quarterKorekta is the JPK_V7K korekta an amend of closed month m records
// when its quarter's declaration changed: the VAT position, to pay or
// carried as surplus, as filed and now
func (l *Ledger) quarterKorekta(m Month, reason string) (Korekta, bool) {
	for _, d := range l.quarterDiffs {
		if d.Period == m {
			return Korekta{
				Period: m, Invoice: "VAT-7K " + m.QuarterLabel(), Document: DocumentVATQuarter, Target: CorrectOriginal,
				Declarations: []string{DeclJPK},
				OldPLN:       NewMoney(d.Filed.balance()), NewPLN: NewMoney(d.Fresh.balance()), Reason: reason,
			}, true
		}
	}
	return Korekta{}, false
}

// carryKorekta is the JPK_V7M korekta an amend of closed month m records when
// its carried surplus changed
func (l *Ledger) carryKorekta(m Month, closed Closed, newP62 WholePLN, reason string) (Korekta, bool) {
	for _, d := range l.carryDiffs {
		if d.Period == m {
			return Korekta{
				Period: m, Invoice: "VAT carry", Document: DocumentVATCarry, Target: CorrectOriginal,
				Declarations: []string{DeclJPK},
				OldPLN:       NewMoney(closed.CarriedOut.Decimal), NewPLN: NewMoney(newP62.Decimal), Reason: reason,
			}, true
		}
	}
	return Korekta{}, false
}

// DocumentVATCarry marks a korekta of a month's carried VAT surplus
const DocumentVATCarry = "vat_carry"

// purchaseKorekty are the JPK_V7M korekty an amend of closed month m records
// for its changed purchases
func (l *Ledger) purchaseKorekty(m Month, reason string) []Korekta {
	var out []Korekta
	for _, d := range l.purchaseDiffs {
		if d.Period != m {
			continue
		}
		old, now := d.Filed.VAT, d.Current.VAT
		if d.Filed.Domestic || d.Current.Domestic {
			old, now = d.Filed.deducted(), d.Current.deducted()
		}
		out = append(out, Korekta{
			Period: m, Invoice: d.Purchase, Document: DocumentPurchase, Target: CorrectOriginal,
			Declarations: []string{DeclJPK},
			OldPLN:       NewMoney(old), NewPLN: NewMoney(now), Reason: reason,
		})
	}
	return out
}
