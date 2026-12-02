package books

import (
	"sort"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// npPlace is where an np sale's rows of a month put it: its np kind, its
// buyer's country and number as the rows carry them, and its K_12, the
// amount VAT-UE lists
type npPlace struct {
	Kind, Country, Number string
	K12                   decimal.Decimal
}

// inVATUE reports a place VAT-UE lists: np II in another EU member state
func (p npPlace) inVATUE() bool { return p.Kind == NPII && EUBuyerCountry(p.Country) }

// text names the place as a problem shows it: "np II LT 123456789"
func (p npPlace) text() string {
	if p.Number == "" {
		return "np " + p.Kind + " " + i18n.Sprintf("%s, no tax ID", p.Country)
	}
	return "np " + p.Kind + " " + p.Country + " " + p.Number
}

// kindDifference is an np sale whose place in a closed month's rows changed
// whatever its K_11: its np kind (a GB buyer with a vat_id, np II before 3a,
// is np I), or its buyer's country or number. The K_11 differences
// (findDifferences) cover what the sale amounts to; this is where it goes,
// in K_12 and VAT-UE, so it needs no books correct decision: the month is
// amended, as for a purchase
type kindDifference struct {
	Period         Month
	Invoice        string
	Filed, Current npPlace
}

// declarations are the declarations the change corrects: JPK always (its
// ledger row), VAT-UE when either place is in it
func (d kindDifference) declarations() []string {
	if d.Filed.inVATUE() || d.Current.inVATUE() {
		return []string{DeclJPK, DeclVATUE}
	}
	return []string{DeclJPK}
}

// npPlaces sums rows per invoice, a correction's rows under the invoice it
// corrects, keeping the order of their first row
func npPlaces(rows []JPKRow) (map[string]npPlace, []string) {
	places := map[string]npPlace{}
	var order []string
	for _, r := range rows {
		if r.Domestic() {
			continue
		}
		inv := r.rowInvoice()
		p, seen := places[inv]
		if !seen {
			order = append(order, inv)
		}
		p.Kind, p.Country, p.Number = r.NPKind(), r.BuyerCountry, r.BuyerVATID
		p.K12 = p.K12.Add(r.K12.Decimal)
		places[inv] = p
	}
	return places, order
}

// findKindDifferences compares every closed month's np rows with the rows
// the sales give now and reports each sale whose place changed as
// closed_vat_changed, naming the JPK korekta, and the VAT-UE when either
// place is in it
func (l *Ledger) findKindDifferences() []kindDifference {
	var diffs []kindDifference
	for _, c := range l.Closed {
		filed, order := npPlaces(c.VATRows)
		if len(order) == 0 {
			continue
		}
		rows, _, _ := l.salesRows(c.Month)
		current, _ := npPlaces(rows)
		for _, inv := range order {
			now, ok := current[inv]
			was := filed[inv]
			if !ok || was.Kind == now.Kind && was.Country == now.Country && was.Number == now.Number {
				// rows gone are a K_11 difference
				continue
			}
			d := kindDifference{Period: c.Month, Invoice: inv, Filed: was, Current: now}
			diffs = append(diffs, d)
			form := JPKForm(l.JPKStructure(c.Month))
			subject := i18n.M("invoice %s in %s", inv, c.Month)
			if len(d.declarations()) > 1 {
				l.korektaProblem(KindClosedVATChanged, subject, c.Month,
					i18n.M("closed as %s, the invoice is %s now; file a %s korekta and the month's VAT-UE as it is now (aga books vat-ue %s), then run: aga books period amend %s",
						was.text(), now.text(), form, c.Month, c.Month))
				continue
			}
			l.korektaProblem(KindClosedVATChanged, subject, c.Month,
				i18n.M("closed as %s, the invoice is %s now; file a %s korekta and run: aga books period amend %s", was.text(), now.text(), form, c.Month))
		}
	}
	sort.SliceStable(diffs, func(i, j int) bool { return diffs[i].Period.Before(diffs[j].Period) })
	return diffs
}

// DocumentNPKind marks a korekta of a sale whose np kind or buyer number
// changed in a closed month; its old and new PLN are its K_12, the amount
// VAT-UE lists, as filed and now
const DocumentNPKind = "np_kind"

// DocumentNPVAT marks a korekta of an np sale whose K_11 alone changed in a
// closed month, with no PIT to correct; its old and new PLN are its K_11
const DocumentNPVAT = "np_vat"

// kindKorekty are the korekty an amend of closed month m records for its
// kind differences
func (l *Ledger) kindKorekty(m Month, reason string) []Korekta {
	var out []Korekta
	for _, d := range l.kindDiffs {
		if d.Period != m {
			continue
		}
		out = append(out, Korekta{
			Period: m, Invoice: d.Invoice, Document: DocumentNPKind, Target: CorrectOriginal,
			Declarations: d.declarations(),
			OldPLN:       NewMoney(d.Filed.K12), NewPLN: NewMoney(d.Current.K12), Reason: reason,
		})
	}
	return out
}
