package books

import (
	"bytes"
	"sort"

	"github.com/shopspring/decimal"
)

// DerivedMismatch is a derived file that does not match a fresh replay
type DerivedMismatch struct {
	Path  string `json:"path"`
	Issue string `json:"issue"` // missing, extra or changed
}

// CompareDerived compares a fresh replay's derived files with the files on disk
func CompareDerived(fresh, onDisk map[string][]byte) []DerivedMismatch {
	var out []DerivedMismatch
	for path, want := range fresh {
		got, ok := onDisk[path]
		switch {
		case !ok:
			out = append(out, DerivedMismatch{Path: path, Issue: "missing"})
		case !bytes.Equal(got, want):
			out = append(out, DerivedMismatch{Path: path, Issue: "changed"})
		}
	}
	for path := range onDisk {
		if _, ok := fresh[path]; !ok {
			out = append(out, DerivedMismatch{Path: path, Issue: "extra"})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

// figures are PLN amounts for one month: an invoice's VAT under its number,
// its PIT per ryczałt rate under pitKey, purchases under their own keys
type figures map[string][2]decimal.Decimal

// k12Key is the figures key of an np II invoice's K_12
func k12Key(doc string) string { return "k_12 " + doc }

// pitKey is the figures key of an invoice's PIT at one rate
func pitKey(doc string, rate Fraction) string { return "pit " + doc + " " + rate.String() }

// freshFigures computes each invoice's figures for month m from a ledger's
// sales, whether or not m is closed in it
func freshFigures(l *Ledger, m Month) figures {
	out := figures{}
	for doc, vec := range l.pitAmounts(m) {
		for _, p := range vec.parts() {
			out[pitKey(doc, p.Rate)] = [2]decimal.Decimal{p.Amount.Decimal, decimal.Zero}
		}
	}
	for _, s := range l.Sales {
		addDomesticFigures(out, s.Invoice.Number, s.domesticIn(m))
		f := out[s.Invoice.Number]
		for _, p := range l.npVATIn(s, m) {
			if p != nil {
				f[1] = f[1].Add(p.Decimal)
			}
		}
		if !f[0].IsZero() || !f[1].IsZero() {
			out[s.Invoice.Number] = f
		}
		if s.Invoice.NPKind() == NPII && !f[1].IsZero() {
			// np II's K_12, so a change of np kind shows
			out[k12Key(s.Invoice.Number)] = [2]decimal.Decimal{f[1], decimal.Zero}
		}
	}
	current, _ := l.currentPurchaseFigures(m)
	addPurchaseFigures(out, current)
	if v, ok := l.VAT9M(m); ok {
		addVAT9MFigures(out, v.Rows)
	}
	return out
}

// addDomesticFigures adds a domestic sale's net and VAT of each rate under
// its own key, so a change of rate shows even when the total net does not
func addDomesticFigures(out figures, invoice string, d DomesticVAT) {
	for rate, i := range domesticIndex {
		if d[i].IsZero() && d[i+1].IsZero() {
			continue
		}
		key := "domestic " + invoice + " " + rate
		f := out[key]
		out[key] = [2]decimal.Decimal{f[0].Add(d[i]), f[1].Add(d[i+1])}
	}
}

// addPurchaseFigures adds purchases to figures under their own keys, net and
// VAT of the import rows, net and VAT of the deduction rows
func addPurchaseFigures(out figures, purchases map[string]purchaseFigures) {
	for id, f := range purchases {
		if !f.Net.IsZero() || !f.VAT.IsZero() {
			out["purchase "+id] = [2]decimal.Decimal{f.Net, f.VAT}
		}
		out["deduction "+id] = [2]decimal.Decimal{f.K42, f.K43}
		if !f.K40.IsZero() || !f.K41.IsZero() {
			out["fixed assets "+id] = [2]decimal.Decimal{f.K40, f.K41}
		}
	}
}

// filedFigures returns each invoice's figures as one snapshot recorded them
func filedFigures(e PeriodExport) figures {
	out := figures{}
	for _, r := range e.Register {
		if r.corrects() == e.Period {
			for _, p := range r.Parts() {
				f := out[pitKey(r.invoice(), p.Rate)]
				f[0] = f[0].Add(p.Amount.Decimal)
				out[pitKey(r.invoice(), p.Rate)] = f
			}
		}
	}
	for _, r := range e.VAT.Rows {
		if r.Domestic() {
			addDomesticFigures(out, r.rowInvoice(), r.domestic())
			continue
		}
		f := out[r.rowInvoice()]
		f[1] = f[1].Add(r.K11.Decimal)
		out[r.rowInvoice()] = f
		if !r.K12.IsZero() {
			k := out[k12Key(r.rowInvoice())]
			out[k12Key(r.rowInvoice())] = [2]decimal.Decimal{k[0].Add(r.K12.Decimal), decimal.Zero}
		}
	}
	addPurchaseFigures(out, filedPurchaseFigures(e.VAT.ImportRows, e.VAT.PurchaseRows))
	if e.VAT9M != nil {
		addVAT9MFigures(out, e.VAT9M.Rows)
	}
	return out
}

// addVAT9MFigures adds the imports a VAT-9M lists under their own keys, net
// and VAT
func addVAT9MFigures(out figures, rows []VAT9MRow) {
	for _, r := range rows {
		f := out["vat-9m "+r.Purchase]
		out["vat-9m "+r.Purchase] = [2]decimal.Decimal{f[0].Add(r.Net.Decimal), f[1].Add(r.VAT.Decimal)}
	}
}

func (a figures) equal(b figures) bool {
	keys := map[string]bool{}
	for k := range a {
		keys[k] = true
	}
	for k := range b {
		keys[k] = true
	}
	for k := range keys {
		if !a[k][0].Equal(b[k][0]) || !a[k][1].Equal(b[k][1]) {
			return false
		}
	}
	return true
}

// Change classifies why a closed month no longer matches its snapshot
type Change struct {
	Period Month `json:"period"`
	// Data: the inputs changed since the snapshot was taken
	Data bool `json:"data"`
	// Logic: aga now computes different figures from the very same inputs
	Logic bool `json:"logic"`
	// Carry: the surplus carried into it (P_39) or its refund (P_54) changed,
	// because an earlier month or the refund record changed
	Carry bool `json:"carry,omitempty"`
}

// ClassifyChange compares a closed month's snapshot with the current ledger
// and with atCommit, a replay of the inputs as of the snapshot's input commit
// done with the current code. Logic and data changes are told apart even when
// both happened.
func ClassifyChange(snapshot PeriodExport, current, atCommit *Ledger) Change {
	then := freshFigures(atCommit, snapshot.Period)
	change := Change{
		Period: snapshot.Period,
		Logic:  !then.equal(filedFigures(snapshot)),
		Data:   !freshFigures(current, snapshot.Period).equal(then),
	}
	for _, d := range current.carryDiffs {
		change.Carry = change.Carry || d.Period == snapshot.Period
	}
	return change
}
