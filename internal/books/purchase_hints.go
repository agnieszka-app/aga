package books

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// InvoiceRow is one FA(3) row of a purchase as the hints read it: its name,
// its codes and its unit net price in PLN, with the booked line it maps to.
// A purchase priced net books row i as line i; one priced gross, and a
// correction, book every row at a rate into the line of that rate.
type InvoiceRow struct {
	// Line is the index of the booked line, -1 for none
	Line           int
	Name           string
	GTU, PKWiU, CN string
	UnitNetPLN     *Money
	Correction     bool
}

// HintKind is what a line looks like
type HintKind int

const (
	HintFuel HintKind = iota
	HintVehicle
	HintAccommodation
	HintRestaurant
	HintFixedAsset
)

// Hint is a condition aga notes under a booked line: what the line looks
// like and why; aga never applies it
type Hint struct {
	Line    int
	Kind    HintKind
	Signals []string
	// UnitNetPLN is the price that gives a fixed-asset hint
	UnitNetPLN Money
}

// FixedAssetThreshold is the unit net price above which aga asks whether a
// line is a fixed asset: a round number of aga's, not a VAT rule
var FixedAssetThreshold = decimal.NewFromInt(10000)

// the words that make a line look like fuel, accommodation or a restaurant,
// matched at the start of a word, in lowercase
var hintWords = map[HintKind][]string{
	HintFuel:          {"paliw", "benzyn", "olej napędowy", "pb95", "pb98", "lpg", "diesel"},
	HintAccommodation: {"nocleg", "hotel", "zakwaterowan"},
	HintRestaurant:    {"restaurac", "gastronomi", "posił"},
}

// PurchaseHints are the hints of p's lines from rows, the FA(3) rows behind
// them; with no rows (an imported document) each line is a row of its own,
// with its name and price and no codes. A line gets a hint only when every
// row booked into it gives it, and not when its choice already is the one
// the hint points to.
func PurchaseHints(p DomesticPurchase, rows []InvoiceRow) []Hint {
	if rows == nil {
		rows = lineRows(p)
	}
	byLine := map[int][]InvoiceRow{}
	for _, r := range rows {
		if r.Line >= 0 && r.Line < len(p.Lines) {
			byLine[r.Line] = append(byLine[r.Line], r)
		}
	}
	var out []Hint
	for i, l := range p.Lines {
		rs := byLine[i]
		if !l.Deductible() || len(rs) == 0 {
			continue
		}
		for _, kind := range []HintKind{HintFuel, HintVehicle, HintAccommodation, HintRestaurant, HintFixedAsset} {
			if hinted(l, kind) {
				continue
			}
			h := Hint{Line: i, Kind: kind}
			all := true
			for _, r := range rs {
				signal, price, ok := rowSignal(r, kind)
				if !ok {
					all = false
					break
				}
				if !containsString(h.Signals, signal) {
					h.Signals = append(h.Signals, signal)
				}
				if price.GreaterThan(h.UnitNetPLN.Decimal) {
					h.UnitNetPLN = NewMoney(price)
				}
			}
			if all {
				out = append(out, h)
			}
		}
	}
	return out
}

// hinted reports whether line l's choice already is the one a hint of kind
// points to
func hinted(l PurchaseLine, kind HintKind) bool {
	switch kind {
	case HintFuel, HintVehicle:
		return l.Deduct() == DeductHalf
	case HintAccommodation, HintRestaurant:
		return l.Deduct() == DeductNone
	}
	return l.FixedAsset
}

// rowSignal is what makes row r look like kind, and for a fixed asset its
// price; ok is false when nothing does
func rowSignal(r InvoiceRow, kind HintKind) (signal string, price decimal.Decimal, ok bool) {
	gtu := strings.ToUpper(strings.TrimSpace(r.GTU))
	cn := strings.ReplaceAll(strings.TrimSpace(r.CN), " ", "")
	pkwiu := strings.TrimSpace(r.PKWiU)
	switch kind {
	case HintFuel:
		switch {
		case gtu == "GTU_02":
			return gtu, price, true
		case strings.HasPrefix(cn, "2710"), strings.HasPrefix(cn, "2711"):
			return "CN " + cn, price, true
		}
	case HintVehicle:
		switch {
		case gtu == "GTU_07":
			return gtu, price, true
		case strings.HasPrefix(cn, "8703"):
			return "CN " + cn, price, true
		}
		return "", price, false
	case HintAccommodation:
		if strings.HasPrefix(pkwiu, "55.") || pkwiu == "55" {
			return "PKWiU " + pkwiu, price, true
		}
	case HintRestaurant:
		// catering (56.21, 56.29) gets no hint: whether it is a gastronomic
		// service depends on what was bought, which is aga's assumption
		if strings.HasPrefix(pkwiu, "56.10") || strings.HasPrefix(pkwiu, "56.30") {
			return "PKWiU " + pkwiu, price, true
		}
	case HintFixedAsset:
		if r.Correction || r.UnitNetPLN == nil || !r.UnitNetPLN.GreaterThan(FixedAssetThreshold) {
			return "", price, false
		}
		return "", r.UnitNetPLN.Decimal, true
	}
	if w, ok := hintWord(r.Name, hintWords[kind]); ok {
		return w, price, true
	}
	return "", price, false
}

// hintWord finds one of words at the start of a word of name, ignoring case
func hintWord(name string, words []string) (string, bool) {
	lower := strings.ToLower(name)
	for _, w := range words {
		for from := 0; from < len(lower); {
			i := strings.Index(lower[from:], w)
			if i < 0 {
				break
			}
			i += from
			if prev, _ := utf8.DecodeLastRuneInString(lower[:i]); i == 0 || !(unicode.IsLetter(prev) || unicode.IsDigit(prev)) {
				return w, true
			}
			from = i + len(w)
		}
	}
	return "", false
}

// lineRows are p's lines as rows of their own, for a purchase without its
// XML: names and prices, no codes
func lineRows(p DomesticPurchase) []InvoiceRow {
	rows := make([]InvoiceRow, len(p.Lines))
	for i, l := range p.Lines {
		rows[i] = InvoiceRow{Line: i, Name: l.Name, Correction: p.IsCorrection()}
		unit := l.Net.Decimal
		switch {
		case l.NetPrice != nil:
			unit = l.NetPrice.Decimal
		case l.Quantity != nil && l.Quantity.IsPositive():
			unit = l.Net.Div(l.Quantity.Decimal)
		}
		if p.Currency != "" && p.Currency != "PLN" {
			if p.PLN == nil {
				continue
			}
			unit = unit.Mul(p.PLN.Rate.Decimal)
		}
		m := NewMoney(unit.Round(2))
		rows[i].UnitNetPLN = &m
	}
	return rows
}

// Text is the hint as the preview prints it
func (h Hint) Text() string {
	n := h.Line + 1
	signals := strings.Join(sortedCopy(h.Signals), ", ")
	switch h.Kind {
	case HintFuel:
		return i18n.Sprintf("line %d looks like fuel (%s): half if it is for a mixed-use vehicle (art. 86a)", n, signals)
	case HintVehicle:
		return i18n.Sprintf("line %d looks like a vehicle or its parts (%s): half if the vehicle is mixed-use (art. 86a)", n, signals)
	case HintAccommodation:
		return i18n.Sprintf("line %d looks like accommodation (%s): none (art. 88 ust. 1 pkt 4), unless bought for resale", n, signals)
	case HintRestaurant:
		return i18n.Sprintf("line %d looks like a restaurant or bar service (%s): none (art. 88 ust. 1 pkt 4)", n, signals)
	}
	return i18n.Sprintf("line %d costs %s PLN net a unit: check whether it is a fixed asset (K_40/K_41); 10,000 PLN is aga's round threshold for asking", n, h.UnitNetPLN.StringFixed(2))
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func sortedCopy(list []string) []string {
	out := append([]string(nil), list...)
	sort.Strings(out)
	return out
}
