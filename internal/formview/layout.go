package formview

// Kind says how a box prints its value and how a comparison weighs it
type Kind int

const (
	Text   Kind = iota // upper case, as the form prints names
	Code               // as written: a title code, a deadline code
	Count              // a number of people or posts, none and 0 alike
	Amount             // 1 234,56
	Rate               // 1,67
	Date               // dd-mm-rrrr
	Month              // mm rrrr, from rrrr-mm
	Year               // rrrr
	Tick               // X for true or 1
)

// Part is one XML field a box prints, with the kind it prints as
type Part struct {
	Key  string
	Kind Kind
}

// Box is one printed field: the number and Polish label the form prints, the
// XML fields it shows (several for a composite field such as the identifier
// I 02, joined by Sep or a space), and its width on a 12-column grid
type Box struct {
	No, Label string
	Parts     []Part
	Sep       string
	Span      int
}

// Table is a grid of boxes under column headings, such as the financing
// columns of the DRA's block IV
type Table struct {
	Columns []string // the headings over the cells, after the row label's column
	Rows    []TableRow
}

// TableRow is a row of a table: its label and its boxes, one per column
type TableRow struct {
	Label string
	Cells []Box
}

// Item is one line of a block: a heading, a row of boxes or a table
type Item struct {
	Heading string
	Boxes   []Box
	Table   *Table
}

// Block is a block of the form with its Polish title. Key is the path its
// fields start with (IV, III/B), where a field the layout lacks is shown; a
// Repeated block is drawn once per report of an RCA; a Continued block goes
// on from the page before, its heading repeated
type Block struct {
	Key, Title string
	Repeated   bool
	Continued  bool
	Items      []Item
}

// Page is one page of the printed form, its blocks in order
type Page struct{ Blocks []Block }

// Layout is a form as one KEDU namespace maps it: the document it draws, the
// symbol and name its pages carry (ZUS DRA, DEKLARACJA ROZLICZENIOWA) with
// the small print under the name, if any, and its pages
type Layout struct {
	Doc, Namespace         string
	Symbol, Name, Subtitle string
	Pages                  []Page
}

// boxes are all the layout's boxes, tables' cells included, in order
func (l *Layout) boxes() []Box {
	var out []Box
	for _, p := range l.Pages {
		for _, b := range p.Blocks {
			for _, it := range b.Items {
				out = append(out, it.Boxes...)
				if it.Table != nil {
					for _, r := range it.Table.Rows {
						out = append(out, r.Cells...)
					}
				}
			}
		}
	}
	return out
}

// layouts are the forms aga draws, by namespace and document
var layouts = map[string]map[string]*Layout{}

// register adds l to the layouts
func register(l *Layout) {
	if layouts[l.Namespace] == nil {
		layouts[l.Namespace] = map[string]*Layout{}
	}
	layouts[l.Namespace][l.Doc] = l
}

// layoutFor is the layout of document doc in namespace ns, nil when aga has
// none and shows the fields raw
func layoutFor(ns, doc string) *Layout { return layouts[ns][doc] }

// field is a box of one field
func field(no, label string, span int, key string, kind Kind) Box {
	return Box{No: no, Label: label, Span: span, Parts: []Part{{key, kind}}}
}

// composite is a box of several fields joined by sep
func composite(no, label string, span int, sep string, parts ...Part) Box {
	return Box{No: no, Label: label, Span: span, Sep: sep, Parts: parts}
}

// row is an item of boxes
func row(boxes ...Box) Item { return Item{Boxes: boxes} }

// heading is an item of a heading
func heading(text string) Item { return Item{Heading: text} }
