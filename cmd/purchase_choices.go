package cmd

import (
	"io"
	"sort"
	"strconv"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/i18n"
)

// choiceSource is where a choice about a purchase line comes from
type choiceSource int

const (
	// sourceDefault: nothing chose it, so the line is deducted in full and
	// is not a fixed asset
	sourceDefault choiceSource = iota
	// sourceDocument: the imported JSON says it
	sourceDocument
	// sourceBooked: the booking that --replace replaces
	sourceBooked
	// sourceMemory: a line of an earlier purchase from the supplier
	sourceMemory
	// sourceChosen: a flag, or a change typed at the prompt
	sourceChosen
)

// lineChoice is how one line of a purchase is booked: its deduction and its
// fixed-asset mark, each with where it came from
type lineChoice struct {
	// deduction is full, half or none; empty while the line has no default
	// and waits for a choice
	deduction   string
	dedSource   choiceSource
	asset       bool
	assetSource choiceSource
	// from is the document a sourceMemory choice comes from
	from string
	// assetUnset: the line has no default fixed-asset mark and waits for a
	// choice, as deduction "" does
	assetUnset bool
	// why says why the line took nothing from the books, for the preview
	why string
	// booked is the line as it is booked, when --replace books it again
	booked *bookedLine
}

// bookedLine is a line's deduction and fixed-asset mark in the booking that
// --replace replaces
type bookedLine struct {
	deduction string
	asset     bool
}

// purchaseChoices are the choices for every line of a purchase and the month
// it is deducted in
type purchaseChoices struct {
	lines          []lineChoice
	deductIn       *books.Month
	deductInSource choiceSource
	// wasDeducted is the VAT the booking --replace replaces deducts
	wasDeducted *books.Money
	// notes are what the books tell about the purchase as a whole, printed
	// under its lines
	notes []string
	// rows are the FA(3) rows behind the lines, for the hints; nil for a
	// purchase without its XML, whose lines are their own rows
	rows []books.InvoiceRow
}

// defaultChoices are the choices of a purchase of n lines nobody chose yet
func defaultChoices(n int) purchaseChoices {
	c := purchaseChoices{lines: make([]lineChoice, n)}
	for i := range c.lines {
		c.lines[i].deduction = books.DeductFull
	}
	return c
}

// rememberedChoices are the choices of a purchase of n lines from what the
// books remember of it: a line they tell takes their choice, a line they
// cannot tell for a correction has none, and any other line the default
func rememberedChoices(m books.PurchaseMemory) purchaseChoices {
	c := defaultChoices(len(m.Lines))
	for i, l := range m.Lines {
		lc := &c.lines[i]
		if !l.Why.IsZero() {
			lc.why = l.Why.String()
		}
		if l.From != "" {
			lc.asset, lc.assetSource, lc.from = l.FixedAsset, sourceMemory, l.From
			if !l.NoDeduction {
				lc.deduction, lc.dedSource = l.Deduction, sourceMemory
			}
		}
		if l.NoDeduction {
			lc.deduction = ""
		}
		lc.assetUnset = l.NoMark
	}
	for _, n := range m.Notes {
		c.notes = append(c.notes, n.String())
	}
	return c
}

// missing are the changes a book answer still needs, one per line that has
// no choice, as N=full|half|none or N=asset|noasset
func (c purchaseChoices) missing() []string {
	var out []string
	for i, l := range c.lines {
		n := i + 1
		if l.deduction == "" {
			out = append(out, i18n.Sprintf("%d=full, %d=half or %d=none", n, n, n))
		}
		if l.assetUnset {
			out = append(out, i18n.Sprintf("%d=asset or %d=noasset", n, n))
		}
	}
	return out
}

// documentChoices are the choices a purchase document holds, all from source
func documentChoices(p books.DomesticPurchase, source choiceSource) purchaseChoices {
	c := purchaseChoices{lines: make([]lineChoice, len(p.Lines)), deductIn: p.DeductIn}
	for i, l := range p.Lines {
		c.lines[i] = lineChoice{deduction: l.Deduct(), dedSource: source, asset: l.FixedAsset, assetSource: source}
		if source == sourceBooked {
			c.lines[i].booked = &bookedLine{deduction: l.Deduct(), asset: l.FixedAsset}
		}
	}
	if source == sourceBooked {
		was := p.DeductedVAT()
		c.wasDeducted = &was
	}
	if p.DeductIn != nil {
		c.deductInSource = source
	}
	return c
}

// clone is a copy of the choices that changes leave the original as it is
func (c purchaseChoices) clone() purchaseChoices {
	out := c
	out.lines = append([]lineChoice(nil), c.lines...)
	if c.deductIn != nil {
		m := *c.deductIn
		out.deductIn = &m
	}
	return out
}

// applied is a copy of the purchase document with the choices written in
func (c purchaseChoices) applied(p books.DomesticPurchase) books.DomesticPurchase {
	p.Lines = append([]books.PurchaseLine(nil), p.Lines...)
	c.write(&p)
	return p
}

// write puts the choices into the purchase document
func (c purchaseChoices) write(p *books.DomesticPurchase) {
	for i := range p.Lines {
		d := c.lines[i].deduction
		if d == books.DeductFull {
			d = ""
		}
		p.Lines[i].Deduction = d
		p.Lines[i].FixedAsset = c.lines[i].asset
	}
	p.DeductIn = c.deductIn
}

// lineChanges are changes to a purchase's choices, from the flags or from a
// line typed at the prompt; lines are numbered from 1
type lineChanges struct {
	deductions map[int]string
	assets     map[int]bool
	deductIn   *books.Month
	// earliest clears deduct_in: the purchase is deducted in its earliest
	// month
	earliest bool
}

// empty reports whether there is no change
func (c lineChanges) empty() bool {
	return len(c.deductions) == 0 && len(c.assets) == 0 && c.deductIn == nil && !c.earliest
}

// addLine adds one N=full|half|none|asset|noasset; a value given twice for
// one line is taken once, two values of one kind for one line are an error
func (c *lineChanges) addLine(spec string) error {
	n, v, ok := strings.Cut(spec, "=")
	line, err := strconv.Atoi(strings.TrimSpace(n))
	v = strings.ToLower(strings.TrimSpace(v))
	if !ok || err != nil || line < 1 {
		return lineSpecError(spec)
	}
	switch v {
	case books.DeductFull, books.DeductHalf, books.DeductNone:
		if c.deductions == nil {
			c.deductions = map[int]string{}
		}
		if was, dup := c.deductions[line]; dup && was != v {
			return i18n.NewError("line %d is given both %s and %s", line, was, v)
		}
		c.deductions[line] = v
	case "asset", "noasset":
		if c.assets == nil {
			c.assets = map[int]bool{}
		}
		asset := v == "asset"
		if was, dup := c.assets[line]; dup && was != asset {
			return i18n.NewError("line %d is given both asset and noasset", line)
		}
		c.assets[line] = asset
	default:
		return lineSpecError(spec)
	}
	return nil
}

// lineSpecError is the error of a line change aga cannot read
func lineSpecError(spec string) error {
	return i18n.NewError("%q: use N=full, N=half or N=none for the deduction and N=asset or N=noasset for a fixed asset, with lines numbered from 1", spec)
}

// addMonth adds the month to deduct in, YYYY-MM or earliest
func (c *lineChanges) addMonth(v string) error {
	v = strings.TrimSpace(v)
	if strings.EqualFold(v, "earliest") {
		if c.deductIn != nil {
			return i18n.NewError("the month to deduct in is given both as %s and as earliest", c.deductIn.String())
		}
		c.earliest = true
		return nil
	}
	m, err := books.ParseMonth(v)
	if err != nil {
		return i18n.NewError("%q: give the month to deduct in as YYYY-MM, or earliest", v)
	}
	switch {
	case c.earliest:
		return i18n.NewError("the month to deduct in is given both as %s and as earliest", m.String())
	case c.deductIn != nil && *c.deductIn != m:
		return i18n.NewError("the month to deduct in is given both as %s and as %s", c.deductIn.String(), m.String())
	}
	c.deductIn = &m
	return nil
}

// apply checks the changes against the lines of purchase id and applies
// them as chosen
func (c lineChanges) apply(id string, lines []books.PurchaseLine, ch *purchaseChoices) error {
	for _, n := range c.lineNumbers() {
		if n > len(lines) {
			return i18n.NewError("purchase %s has no line %d; it has %d", id, n, len(lines))
		}
		l := lines[n-1]
		d, setD := c.deductions[n]
		a, setA := c.assets[n]
		if !l.Deductible() && ((setD && d != books.DeductFull && d != books.DeductNone) || (setA && a)) {
			return i18n.NewError("line %d at %s has no VAT to deduct: half and asset need a 23, 8 or 5 line", n, l.VATRate)
		}
		if setD {
			ch.lines[n-1].deduction, ch.lines[n-1].dedSource, ch.lines[n-1].from = d, sourceChosen, ""
		}
		if setA {
			ch.lines[n-1].asset, ch.lines[n-1].assetSource, ch.lines[n-1].assetUnset = a, sourceChosen, false
		}
	}
	switch {
	case c.earliest:
		ch.deductIn, ch.deductInSource = nil, sourceChosen
	case c.deductIn != nil:
		m := *c.deductIn
		ch.deductIn, ch.deductInSource = &m, sourceChosen
	}
	return nil
}

// lineNumbers are the lines the changes name, in order
func (c lineChanges) lineNumbers() []int {
	seen := map[int]bool{}
	var out []int
	for n := range c.deductions {
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	for n := range c.assets {
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	sort.Ints(out)
	return out
}

// sourceText names where a choice comes from, for the preview
func (l lineChoice) sourceText(s choiceSource) string {
	switch s {
	case sourceChosen:
		return i18n.T("chosen")
	case sourceBooked:
		return i18n.T("as booked")
	case sourceMemory:
		return i18n.Sprintf("as in %s", l.from)
	}
	if l.why != "" {
		return l.why
	}
	return i18n.T("default")
}

// printPurchaseLine prints line n of a purchase with its choices; a line
// without VAT to deduct shows none, and choices taken from an imported
// document only when they are not the default
func printPurchaseLine(out io.Writer, n int, l books.PurchaseLine, c lineChoice) {
	var note string
	switch {
	case !l.Deductible():
	case c.dedSource == sourceDocument:
		switch c.deduction {
		case books.DeductHalf:
			note = i18n.T(", half deducted (art. 86a)")
		case books.DeductNone:
			note = i18n.T(", not deducted")
		}
		if c.asset {
			note += i18n.T(", fixed asset (K_40/K_41)")
		}
	default:
		switch c.deduction {
		case books.DeductHalf:
			note = i18n.Sprintf(", half deducted (%s)", c.sourceText(c.dedSource))
		case books.DeductNone:
			note = i18n.Sprintf(", not deducted (%s)", c.sourceText(c.dedSource))
		case books.DeductFull:
			note = i18n.Sprintf(", deducted in full (%s)", c.sourceText(c.dedSource))
		case "":
			note = i18n.Sprintf(", deduction to choose: %d=full, %d=half or %d=none (%s)", n, n, n, c.why)
		}
		switch {
		case c.assetUnset:
			note += i18n.Sprintf(", fixed asset to choose: %d=asset or %d=noasset", n, n)
		case c.asset:
			note += i18n.Sprintf(", fixed asset (%s)", c.sourceText(c.assetSource))
		}
		if b := c.booked; b != nil {
			if b.deduction != c.deduction {
				note += i18n.Sprintf(", was %s", deductionWords(b.deduction))
			}
			switch {
			case b.asset && !c.asset:
				note += i18n.T(", was a fixed asset")
			case !b.asset && c.asset:
				note += i18n.T(", was not a fixed asset")
			}
		}
	}
	i18n.Fprintf(out, "  %d. %s: net %s, VAT %s at %s%s\n", n, l.Name, l.Net.StringFixed(2), l.VAT.StringFixed(2), l.VATRate, note)
}

// deductionWords says how a line is deducted
func deductionWords(d string) string {
	switch d {
	case books.DeductHalf:
		return i18n.T("half deducted")
	case books.DeductNone:
		return i18n.T("not deducted")
	}
	return i18n.T("deducted in full")
}
