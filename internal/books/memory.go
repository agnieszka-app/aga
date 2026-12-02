package books

import (
	"sort"
	"strings"
	"unicode"

	"github.com/agnieszka-app/aga/internal/i18n"
)

// SkippedPurchase is a fetched purchase left out of the books, as the memory
// reads it
type SkippedPurchase struct {
	ID, NIP, Number, Reason string
	Received                Date
	// Correction marks a skipped correction invoice, which the memory
	// passes over as it passes over booked ones
	Correction bool
}

// LineMemory is what the books tell about one line of a purchase
type LineMemory struct {
	// From is the number of the document whose line gives Deduction and
	// FixedAsset; empty when the line takes nothing from the books
	From       string
	Deduction  string
	FixedAsset bool
	// NoDeduction and NoMark mark a line of a correction whose deduction, or
	// fixed-asset mark, the books cannot tell, so it has no default and
	// waits for a choice
	NoDeduction, NoMark bool
	// Why says why the line takes nothing from the books, when it is not
	// plain
	Why i18n.Msg
}

// PurchaseMemory is what the books tell about a purchase about to be booked:
// a choice for each line it can tell, and notes for the preview
type PurchaseMemory struct {
	Lines []LineMemory
	Notes []i18n.Msg
}

// RememberPurchase reads from the books what p's lines were decided as
// before; it stores nothing and reads outcomes, not decisions. An invoice
// takes the choices of the lines named like its own in the latest decided
// purchase of its supplier's NIP that is not a correction (by receipt date,
// ties by id, p itself left out); a correction takes, at each rate, the
// choices its original has at that rate when they agree, and has no default
// when they do not or the books do not have the original.
func RememberPurchase(p DomesticPurchase, booked []StoredDomesticPurchase, skipped []SkippedPurchase) PurchaseMemory {
	m := PurchaseMemory{Lines: make([]LineMemory, len(p.Lines))}
	if p.IsCorrection() {
		rememberCorrection(&m, p, booked)
		return m
	}

	var latest *DomesticPurchase
	var latestSkip *SkippedPurchase
	var latestDate Date
	var latestID string
	later := func(d Date, id string) bool {
		if latestID == "" || latestDate.Before(d) {
			return true
		}
		return d == latestDate && id > latestID
	}
	self := p.ID()
	for i := range booked {
		b := booked[i].Invoice
		if b.Supplier.NIP != p.Supplier.NIP || b.IsCorrection() || b.ID() == self || (p.KSeFNumber != "" && b.KSeFNumber == p.KSeFNumber) {
			continue
		}
		if later(b.Received(), b.ID()) {
			latest, latestSkip, latestDate, latestID = &booked[i].Invoice, nil, b.Received(), b.ID()
		}
	}
	for i := range skipped {
		s := skipped[i]
		if s.NIP != p.Supplier.NIP || s.Correction || s.ID == self {
			continue
		}
		if later(s.Received, s.ID) {
			latest, latestSkip, latestDate, latestID = nil, &skipped[i], s.Received, s.ID
		}
	}

	switch {
	case latestSkip != nil:
		m.Notes = append(m.Notes, i18n.M("last time: skipped %s (%s)", latestSkip.Number, latestSkip.Reason))
		return m
	case latest == nil:
		return m
	}

	remembered := map[string][]PurchaseLine{}
	for _, l := range latest.Lines {
		if k := lineKey(l.Name); k != "" {
			remembered[k] = append(remembered[k], l)
		}
	}
	matched := false
	for i, l := range p.Lines {
		if !l.Deductible() {
			continue
		}
		k := lineKey(l.Name)
		lines := remembered[k]
		switch {
		case k == "":
			m.Lines[i].Why = i18n.M("a line without a name matches no line of %s", latest.Number)
		case len(lines) == 0:
			m.Lines[i].Why = i18n.M("no line of %s is named like this", latest.Number)
		case !sameChoices(lines):
			m.Lines[i].Why = i18n.M("lines of %s named like this were booked differently", latest.Number)
			matched = true
		default:
			m.Lines[i] = LineMemory{From: latest.Number, Deduction: lines[0].Deduct(), FixedAsset: lines[0].FixedAsset}
			matched = true
		}
	}
	if !matched {
		var had []string
		for _, l := range latest.Lines {
			if l.Deductible() && (l.Deduct() != DeductFull || l.FixedAsset) {
				had = append(had, l.Name+" "+choiceWords(l))
			}
		}
		if len(had) > 0 {
			m.Notes = append(m.Notes, i18n.M("%s had: %s; no line here is named like those", latest.Number, strings.Join(had, "; ")))
		}
	}
	return m
}

// rememberCorrection gives each line of the correction p, at its rate, the
// choices of its original at that rate when they agree
func rememberCorrection(m *PurchaseMemory, p DomesticPurchase, booked []StoredDomesticPurchase) {
	originalID := PurchaseID(p.Supplier.Name, p.Corrects.Number)
	var original *DomesticPurchase
	for i := range booked {
		if booked[i].Invoice.ID() == originalID && originalID != p.ID() {
			original = &booked[i].Invoice
			break
		}
	}
	split := false
	for i, l := range p.Lines {
		if !l.Deductible() {
			continue
		}
		if original == nil {
			m.Lines[i] = LineMemory{NoDeduction: true, Why: i18n.M("%s is not in the books", p.Corrects.Number)}
			continue
		}
		var at []PurchaseLine
		for _, o := range original.Lines {
			if o.VATRate == l.VATRate {
				at = append(at, o)
			}
		}
		if len(at) == 0 {
			m.Lines[i] = LineMemory{NoDeduction: true, Why: i18n.M("%s has no line at %s", original.Number, l.VATRate)}
			continue
		}
		deductions, marks := map[string]bool{}, map[bool]bool{}
		for _, o := range at {
			deductions[o.Deduct()], marks[o.FixedAsset] = true, true
		}
		switch {
		case len(marks) > 1:
			m.Lines[i] = LineMemory{NoDeduction: true, NoMark: true, Why: i18n.M("the lines of %s at %s differ: %s", original.Number, l.VATRate, linesChoices(at))}
			split = true
		case len(deductions) > 1:
			m.Lines[i] = LineMemory{NoDeduction: true, FixedAsset: at[0].FixedAsset, From: original.Number, Why: i18n.M("the lines of %s at %s differ: %s", original.Number, l.VATRate, linesChoices(at))}
			split = true
		default:
			m.Lines[i] = LineMemory{From: original.Number, Deduction: at[0].Deduct(), FixedAsset: at[0].FixedAsset}
		}
	}
	if split {
		m.Notes = append(m.Notes, i18n.M("a correction that changes lines of both kinds within one rate cannot be booked right as one line; book it with its lines split: aga books import-purchase <file>, a domestic-purchase/v1 with corrects, its KSeF number and one line for each line of %s it changes", original.Number))
	}
}

// lineKey is the name a line is matched by: lowercase, spaces collapsed,
// punctuation trimmed from its ends; digits are kept, so a rate 10/36 of a
// lease and the 11/36 one are different lines
func lineKey(name string) string {
	key := strings.Join(strings.Fields(strings.ToLower(name)), " ")
	return strings.TrimFunc(key, func(r rune) bool { return unicode.IsPunct(r) || unicode.IsSymbol(r) })
}

// sameChoices reports whether lines all have the same deduction and mark
func sameChoices(lines []PurchaseLine) bool {
	for _, l := range lines[1:] {
		if l.Deduct() != lines[0].Deduct() || l.FixedAsset != lines[0].FixedAsset {
			return false
		}
	}
	return true
}

// choiceWords names a line's choices as the --line grammar does: half,
// none, asset
func choiceWords(l PurchaseLine) string {
	var w []string
	if d := l.Deduct(); d != DeductFull {
		w = append(w, d)
	}
	if l.FixedAsset {
		w = append(w, "asset")
	}
	if len(w) == 0 {
		return DeductFull
	}
	return strings.Join(w, " ")
}

// linesChoices lists lines with their choices, by name
func linesChoices(lines []PurchaseLine) string {
	var out []string
	for _, l := range lines {
		out = append(out, l.Name+" "+choiceWords(l))
	}
	sort.Strings(out)
	return strings.Join(out, "; ")
}
