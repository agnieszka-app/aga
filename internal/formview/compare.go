package formview

import (
	"strings"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// Class is how a field of one file compares with the other's
type Class int

const (
	Same      Class = iota // as the other file writes it
	Different              // written differently, the value the same: 0.00 against none, 100.0 against 100.00, true against 1
	Differs                // another value
)

// Unit is what a comparison matches: a DRA, a DRA cz. II, or one report of
// an RCA with its document's other fields, however the file packs reports
type Unit struct {
	Doc    int    // the document's place in its file
	Report int    // the RCA report's index in it, 0 for a DRA and a cz. II
	Label  string // what the summary calls it: ZUSDRA 05 2026, …
	key    string // what it is matched on
}

// Pair is a unit of each file matched, or of one file only (the other nil)
type Pair struct {
	A, B      *Unit
	Ambiguous bool             // its key is shared by another unit of its file
	Classes   map[string]Class // by field key, the fields of both files
	// Counts of the fields that differ and of those written differently
	Differ, Written int
}

// Comparison is file A compared with file B, unit by unit
type Comparison struct {
	A, B  File
	Pairs []Pair
	Typed bool // both files' fields were weighed by their kind
}

// Compare matches the units of a and b and weighs every field of each pair
// by its kind: amounts as decimals (none and 0.00 alike), dates as dates,
// ticks as yes or no, text trimmed and in any case. Units are matched on
// their document, period, payer and, for an RCA report, the insured person
// and title code; a key two units of one file share is not matched; one
// unit of a kind left on each side is matched all the same, its differing
// key fields then showing
func Compare(a, b File) Comparison {
	c := Comparison{A: a, B: b, Typed: a.Mapped() && b.Mapped() && a.Namespace == b.Namespace}
	ua, ub := units(a), units(b)
	dupA, dupB := duplicates(ua), duplicates(ub)
	ambiguous := func(u Unit) bool { return dupA[u.key] || dupB[u.key] }
	pairs := make([]Pair, len(ua))
	usedB := make([]bool, len(ub))
	for i := range ua {
		pairs[i] = Pair{A: &ua[i], Ambiguous: ambiguous(ua[i])}
		if pairs[i].Ambiguous {
			continue
		}
		if j := findUnit(ub, usedB, ua[i].key); j >= 0 {
			usedB[j] = true
			pairs[i] = c.pair(&ua[i], &ub[j])
		}
	}
	// one unit of a kind left on each side: matched all the same
	for i := range pairs {
		if pairs[i].B != nil || pairs[i].Ambiguous {
			continue
		}
		kind := kindOf(ua[i])
		var leftA, leftB []int
		for k := range pairs {
			if pairs[k].B == nil && !pairs[k].Ambiguous && kindOf(ua[k]) == kind {
				leftA = append(leftA, k)
			}
		}
		for k := range ub {
			if !usedB[k] && !ambiguous(ub[k]) && kindOf(ub[k]) == kind {
				leftB = append(leftB, k)
			}
		}
		if len(leftA) == 1 && len(leftB) == 1 {
			usedB[leftB[0]] = true
			pairs[i] = c.pair(&ua[i], &ub[leftB[0]])
		}
	}
	c.Pairs = pairs
	for j := range ub {
		if !usedB[j] {
			c.Pairs = append(c.Pairs, Pair{B: &ub[j], Ambiguous: ambiguous(ub[j])})
		}
	}
	return c
}

// units are a file's documents and RCA reports, in file order
func units(f File) []Unit {
	var out []Unit
	for i, d := range f.Docs {
		payer := d.Value("II/p1")
		if payer == "" {
			payer = d.Value("II/p3")
		}
		switch d.Name {
		case DocRCA:
			for _, r := range d.Reports {
				title := strings.Join([]string{r.Value("III/B/p1/p1"), r.Value("III/B/p1/p2"), r.Value("III/B/p1/p3")}, " ")
				who := strings.TrimSpace(r.Value("III/A/p3") + " " + r.Value("III/A/p4"))
				out = append(out, Unit{Doc: i, Report: r.Index,
					Label: d.Name + " " + format(d.Period, Month) + ", " + title + ", " + who,
					key:   strings.Join([]string{d.Name, d.Period, payer, r.Value("III/A/p3"), r.Value("III/A/p4"), title}, "|")})
			}
		case DocDRA2:
			out = append(out, Unit{Doc: i, Label: d.Name + " " + d.Period, key: d.Name + "|" + d.Period + "|" + payer})
		default:
			out = append(out, Unit{Doc: i, Label: d.Name + " " + format(d.Period, Month), key: d.Name + "|" + d.Period + "|" + payer})
		}
	}
	return out
}

func kindOf(u Unit) string { k, _, _ := strings.Cut(u.key, "|"); return k }

// duplicates are the keys more than one unit has
func duplicates(us []Unit) map[string]bool {
	seen, out := map[string]int{}, map[string]bool{}
	for _, u := range us {
		seen[u.key]++
		if seen[u.key] > 1 {
			out[u.key] = true
		}
	}
	return out
}

func findUnit(us []Unit, used []bool, key string) int {
	for j, u := range us {
		if !used[j] && u.key == key {
			return j
		}
	}
	return -1
}

// unitFields are a unit's fields: a document's, or an RCA's fields outside
// its reports with the report's
func unitFields(f File, u Unit) []Field {
	d := f.Docs[u.Doc]
	if u.Report == 0 {
		return d.Fields
	}
	out := append([]Field(nil), fieldsOutsideReports(d)...)
	for _, r := range d.Reports {
		if r.Index == u.Report {
			out = append(out, r.Fields...)
		}
	}
	return out
}

// pair weighs every field of a and b
func (c Comparison) pair(a, b *Unit) Pair {
	p := Pair{A: a, B: b, Classes: map[string]Class{}}
	fa, fb := unitFields(c.A, *a), unitFields(c.B, *b)
	kinds := map[string]Kind{}
	if c.Typed {
		if l := layoutFor(c.A.Namespace, c.A.Docs[a.Doc].Name); l != nil {
			for _, x := range l.boxes() {
				for _, part := range x.Parts {
					kinds[part.Key] = part.Kind
				}
			}
		}
	}
	va, vb := map[string]string{}, map[string]string{}
	var keys []string
	for _, f := range fa {
		va[f.Key] = f.Value
		keys = append(keys, f.Key)
	}
	for _, f := range fb {
		if _, ok := va[f.Key]; !ok {
			keys = append(keys, f.Key)
		}
		vb[f.Key] = f.Value
	}
	for _, k := range keys {
		x, inA := va[k]
		y, inB := vb[k]
		kind, ok := kinds[k]
		if !ok {
			kind = Text
		}
		cl := classify(x, inA, y, inB, kind)
		p.Classes[k] = cl
		switch cl {
		case Differs:
			p.Differ++
		case Different:
			p.Written++
		}
	}
	return p
}

// Weigh is how value x of one file compares with y of another, either absent
// (inA, inB false), weighed by kind as the forms' comparison weighs them:
// amounts as decimals (none and 0.00 alike), ticks as yes or no, dates as
// dates, text trimmed and in any case. The JPK files' comparisons use it
func Weigh(x string, inA bool, y string, inB bool, k Kind) Class { return classify(x, inA, y, inB, k) }

// classify weighs value x of file A against y of file B, either absent
func classify(x string, inA bool, y string, inB bool, k Kind) Class {
	if inA && inB && x == y {
		return Same
	}
	same := false
	switch k {
	case Amount, Rate, Count:
		dx, okx := decimalOrZero(x)
		dy, oky := decimalOrZero(y)
		same = okx && oky && dx.Equal(dy)
	case Tick:
		tx, okx := tickOf(x)
		ty, oky := tickOf(y)
		same = okx && oky && tx == ty
	case Date:
		same = sameTime("2006-01-02", x, y)
	case Month:
		same = sameTime("2006-01", x, y)
	default:
		same = strings.EqualFold(strings.TrimSpace(x), strings.TrimSpace(y))
	}
	if same {
		return Different
	}
	return Differs
}

// decimalOrZero is an amount, none for an empty one; false when it is no amount
func decimalOrZero(s string) (decimal.Decimal, bool) {
	if strings.TrimSpace(s) == "" {
		return decimal.Zero, true
	}
	d, err := decimal.NewFromString(s)
	return d, err == nil
}

// tickOf is a tick box's state, unticked when empty; false when it is no tick
func tickOf(s string) (bool, bool) {
	switch s {
	case "true", "1":
		return true, true
	case "false", "0", "":
		return false, true
	}
	return false, false
}

func sameTime(layout, x, y string) bool {
	tx, ex := time.Parse(layout, x)
	ty, ey := time.Parse(layout, y)
	return ex == nil && ey == nil && tx.Equal(ty)
}

// Summary is one line per pair, as the terminal prints it
func (c Comparison) Summary() []string {
	var out []string
	for _, p := range c.Pairs {
		u, in := p.A, c.A.Name
		if u == nil {
			u, in = p.B, c.B.Name
		}
		switch {
		case p.Ambiguous:
			out = append(out, i18n.Sprintf("%s in %s: another of its file has the same document, period, payer and insured person, so it is not matched", u.Label, in))
		case p.A == nil || p.B == nil:
			out = append(out, i18n.Sprintf("%s: only in %s", u.Label, in))
		case p.Differ == 0 && p.Written == 0:
			out = append(out, i18n.Sprintf("%s: equal", u.Label))
		case p.Differ == 0:
			out = append(out, i18n.N("%s: equal, %d field(s) written differently", p.Written, u.Label, p.Written))
		case p.Written == 0:
			out = append(out, i18n.N("%s: %d field(s) differ", p.Differ, u.Label, p.Differ))
		default:
			out = append(out, i18n.N("%s: %d field(s) differ", p.Differ, u.Label, p.Differ)+
				i18n.N(", %d written differently", p.Written, p.Written))
		}
	}
	return out
}
