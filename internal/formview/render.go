package formview

import (
	"bytes"
	_ "embed"
	"html/template"
	"strconv"
	"strings"

	"github.com/agnieszka-app/aga/internal/i18n"
)

//go:embed render.html.tmpl
var renderTemplate string

var pageTemplate = template.Must(template.New("form").Parse(renderTemplate))

// Options are what a page says besides the file: aga's version, and the
// notes for its banner (warnings, the schema's verdict), already translated
type Options struct {
	Version string
	Notes   []string
}

// Render draws f as HTML: each document on its form's layout, page by page,
// or as raw fields when aga has no layout for it; a field the layout lacks is
// shown under "other fields" at the end of its block
func Render(f File, o Options) ([]byte, error) {
	return execute(viewOf(f, o))
}

// RenderComparison draws file A of c as Render does, every field that differs
// from file B marked with B's value beneath it, and every unit only in B
// after A's documents; the page names both files and sums the differences up
func RenderComparison(c Comparison, o Options) ([]byte, error) {
	v := viewOf(c.A, o)
	v.Compare = true
	v.MetaB = metaOf(c.B, Options{})
	v.Legend = []string{i18n.T("differs"), i18n.T("written differently, the same value")}
	if !c.Typed {
		v.Banner = append(v.Banner, i18n.T("the files are not both KEDU 5.7: their fields are compared as text"))
	}
	byDoc := map[int]*docCompare{}
	for i := range c.Pairs {
		p := &c.Pairs[i]
		if p.A == nil {
			continue
		}
		dc := byDoc[p.A.Doc]
		if dc == nil {
			dc = &docCompare{other: c.B.Name, reports: map[int]*sideCompare{}}
			byDoc[p.A.Doc] = dc
		}
		side := &sideCompare{note: pairNote(*p, c.A.Name)}
		if p.B != nil {
			side.fields, side.classes = unitFields(c.B, *p.B), p.Classes
		}
		if p.A.Report == 0 {
			dc.doc = side
			continue
		}
		dc.reports[p.A.Report] = side
		if dc.doc == nil && p.B != nil {
			// the document's own fields compare with the first report's match
			dc.doc = &sideCompare{fields: side.fields, classes: side.classes}
		}
	}
	for i, d := range c.A.Docs {
		v.Docs[i] = docView(c.A, d, i, byDoc[i])
	}
	summary := c.Summary()
	for i, p := range c.Pairs {
		v.Summary = append(v.Summary, viewSummary{Text: summary[i], Anchor: summaryAnchor(p, i), Differs: p.Differ > 0 || p.A == nil || p.B == nil || p.Ambiguous})
		if p.A != nil {
			continue
		}
		// a unit only in B: its document, or its report alone
		d := c.B.Docs[p.B.Doc]
		if p.B.Report > 0 {
			d = reportDocument(d, p.B.Report)
		}
		dv := docView(c.B, d, p.B.Doc, &docCompare{doc: &sideCompare{note: pairNote(p, c.B.Name)}})
		dv.Anchor = summaryAnchor(p, i)
		v.Docs = append(v.Docs, dv)
	}
	return execute(v)
}

func execute(v viewFile) ([]byte, error) {
	var buf bytes.Buffer
	if err := pageTemplate.Execute(&buf, v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// docCompare is a document of file A as the comparison sees it: its own
// fields against the other file's, and each report against its match
type docCompare struct {
	other   string // the other file's name
	doc     *sideCompare
	reports map[int]*sideCompare
}

// sideCompare is a unit's fields in the other file and how each compares,
// or a note when it has no match
type sideCompare struct {
	fields  []Field
	classes map[string]Class
	note    string
}

// pairNote is what a page says of an unmatched unit, "" for a matched one
func pairNote(p Pair, in string) string {
	switch {
	case p.Ambiguous:
		return i18n.Sprintf("not matched: another of %s has the same document, period, payer and insured person", in)
	case p.A == nil || p.B == nil:
		return i18n.Sprintf("only in %s", in)
	}
	return ""
}

func summaryAnchor(p Pair, i int) string {
	if p.A != nil {
		return anchor(p.A.Doc)
	}
	return "only-" + strconv.Itoa(i+1)
}

// reportDocument is RCA d with only its report index
func reportDocument(d Document, index int) Document {
	out := Document{Name: d.Name, Period: d.Period, Fields: fieldsOutsideReports(d)}
	for _, r := range d.Reports {
		if r.Index == index {
			out.Fields = append(out.Fields, r.Fields...)
			out.Reports = []Report{{Index: 1, Fields: r.Fields}}
		}
	}
	return out
}

// the page as the template draws it
type (
	viewFile struct {
		Title   string
		Meta    []viewField
		MetaB   []viewField // the other file's, when comparing
		Banner  []string
		Compare bool
		Legend  []string
		Summary []viewSummary
		Docs    []viewDoc
		// labels of the page frame, translated
		OtherFields, RawFields string
	}
	viewSummary struct {
		Text, Anchor string
		Differs      bool
	}
	viewDoc struct {
		Anchor, Title string
		Note          string
		Pages         []viewPage
		Raw           []viewRawBlock
		Other         []viewOther // fields of no block
	}
	viewPage struct {
		Symbol, Name, Subtitle, Caption string
		Number                          int
		Blocks                          []viewBlock
	}
	viewBlock struct {
		Title  string
		Items  []viewItem
		Other  []viewOther
		key    string // the layout block's key
		report int    // the report it shows, 0 for none
	}
	viewItem struct {
		Heading string
		Boxes   []viewBox
		Table   *viewTable
	}
	viewTable struct {
		Columns []string
		Rows    []viewTableRow
	}
	viewTableRow struct {
		Label string
		Cells []viewBox
	}
	viewBox struct {
		No, Label, Value string
		Span             int
		// when comparing: differs or written, and the other file's value
		Class, Other, OtherName string
	}
	viewRawBlock struct {
		Title  string
		Fields []viewOther
	}
	viewField struct{ Key, Value string }
	// viewOther is a field shown by its key, compared like a box
	viewOther struct {
		Key, Value              string
		Class, Other, OtherName string
	}
)

func metaOf(f File, o Options) []viewField {
	program := strings.TrimSpace(strings.Join([]string{f.HeaderValue("program/producent"), f.HeaderValue("program/symbol"), f.HeaderValue("program/wersja")}, " "))
	out := []viewField{{i18n.T("file"), f.Name}, {i18n.T("program"), program}}
	if c := f.HeaderValue("data_utworzenia_KEDU"); c != "" {
		out = append(out, viewField{i18n.T("created"), format(c, Date)})
	}
	out = append(out, viewField{i18n.T("namespace"), f.Namespace})
	if o.Version != "" {
		out = append(out, viewField{i18n.T("shown by"), "aga " + o.Version})
	}
	return out
}

func viewOf(f File, o Options) viewFile {
	v := viewFile{Title: f.Name, Banner: o.Notes, Meta: metaOf(f, o),
		OtherFields: i18n.T("other fields"), RawFields: i18n.T("fields as the file has them, without the form")}
	for i, d := range f.Docs {
		v.Docs = append(v.Docs, docView(f, d, i, nil))
	}
	return v
}

// side is what a block compares with: the document's or a report's, nil
// when not comparing
func (dc *docCompare) side(report int) *sideCompare {
	if dc == nil {
		return nil
	}
	if report > 0 {
		if s := dc.reports[report]; s != nil {
			return s
		}
		return &sideCompare{}
	}
	if dc.doc == nil {
		return &sideCompare{}
	}
	return dc.doc
}

// docView is one document's pages, or its raw fields; with dc, every box and
// field is compared with the other file's
func docView(f File, d Document, i int, dc *docCompare) viewDoc {
	out := viewDoc{Anchor: anchor(i), Title: d.Name}
	other := ""
	if dc != nil {
		other = dc.other
		if dc.doc != nil {
			out.Note = dc.doc.note
		}
	}
	l := layoutFor(f.Namespace, d.Name)
	if l == nil {
		out.Raw = rawBlocks(d.Fields, dc.side(0), other)
		return out
	}
	out.Title = l.Symbol + " " + l.Name
	used := map[string]bool{}
	docFields := fieldsOutsideReports(d)

	// the pages in order, the run of repeated blocks drawn once per report
	type placed struct {
		page  int
		block Block
	}
	var before, run, after []placed
	for pi, p := range l.Pages {
		for _, b := range p.Blocks {
			switch {
			case b.Repeated:
				run = append(run, placed{pi, b})
			case len(run) == 0:
				before = append(before, placed{pi, b})
			default:
				after = append(after, placed{pi, b})
			}
		}
	}
	// a new page starts where the layout's page changes, and with each
	// report's copy of the repeated blocks after the first, which shares its
	// pages with the blocks around it
	type pageKey struct{ page, report int }
	copyOf := func(index int) int {
		if index <= 1 {
			return 0
		}
		return index
	}
	var last *pageKey
	add := func(k pageKey, b viewBlock) {
		if last == nil || *last != k {
			out.Pages = append(out.Pages, viewPage{})
			last = &k
		}
		p := &out.Pages[len(out.Pages)-1]
		p.Blocks = append(p.Blocks, b)
	}
	for _, p := range before {
		add(pageKey{p.page, 0}, blockView(p.block, docFields, used, 0, false, dc.side(0), other))
	}
	reportsUsed := make([]map[string]bool, len(d.Reports))
	for ri, r := range d.Reports {
		reportsUsed[ri] = map[string]bool{}
		side := dc.side(r.Index)
		for _, p := range run {
			b := blockView(p.block, r.Fields, reportsUsed[ri], r.Index, len(d.Reports) > 1, side, other)
			if side != nil && side.note != "" {
				b.Title = i18n.Sprintf("%s (%s)", b.Title, side.note)
			}
			add(pageKey{p.page, copyOf(r.Index)}, b)
		}
	}
	for _, p := range after {
		add(pageKey{p.page, copyOf(len(d.Reports))}, blockView(p.block, docFields, used, 0, false, dc.side(0), other))
	}
	for n := range out.Pages {
		p := &out.Pages[n]
		p.Symbol, p.Name, p.Subtitle, p.Number = l.Symbol, l.Name, l.Subtitle, n+1
		p.Caption = i18n.Sprintf("%s, page %d of %d", out.Title, n+1, len(out.Pages))
	}

	// what no box showed: at the end of its block, else of the document; when
	// comparing, the other file's fields this one lacks too
	place := func(fields []Field, used map[string]bool, report int, side *sideCompare, mine []Field) {
		for _, fl := range fields {
			if used[fl.Key] {
				continue
			}
			o := otherOf(fl.Key, fl.Value, side, other)
			if !placeOther(out.Pages, o, report) {
				out.Other = append(out.Other, o)
			}
		}
		if side == nil {
			return
		}
		for _, fl := range side.fields {
			if used[fl.Key] || hasKey(mine, fl.Key) || !belongs(fl.Key, report) {
				continue
			}
			o := otherOf(fl.Key, "", side, other)
			if !placeOther(out.Pages, o, report) {
				out.Other = append(out.Other, o)
			}
		}
	}
	place(docFields, used, 0, dc.side(0), docFields)
	for ri, r := range d.Reports {
		place(r.Fields, reportsUsed[ri], r.Index, dc.side(r.Index), r.Fields)
	}
	return out
}

// belongs reports whether a field of the other file goes with the
// document's own fields (report 0) or with a report's
func belongs(key string, report int) bool {
	return strings.HasPrefix(key, "III/") == (report > 0)
}

func hasKey(fields []Field, key string) bool {
	for _, f := range fields {
		if f.Key == key {
			return true
		}
	}
	return false
}

// otherOf is a field shown by its key, compared with side when there is one
func otherOf(key, v string, side *sideCompare, other string) viewOther {
	o := viewOther{Key: key, Value: v}
	if side == nil || side.classes == nil {
		return o
	}
	if cl := side.classes[key]; cl != Same {
		o.Class, o.Other, o.OtherName = className(cl), value(side.fields, key), other
	}
	return o
}

func className(c Class) string {
	switch c {
	case Differs:
		return "differs"
	case Different:
		return "written"
	}
	return ""
}

// blockView fills block b's boxes from fields, marking the keys it shows; a
// report's block names its report when the document has several. With side,
// each box is compared with the other file's fields
func blockView(b Block, fields []Field, used map[string]bool, report int, numbered bool, side *sideCompare, other string) viewBlock {
	out := viewBlock{Title: b.Title, key: b.Key, report: report}
	if b.Continued {
		out.Title = i18n.Sprintf("%s (continued)", b.Title)
	}
	if numbered {
		out.Title = i18n.Sprintf("%s, report %d", out.Title, report)
	}
	fill := func(x Box) viewBox {
		sep := x.Sep
		if sep == "" {
			sep = " "
		}
		join := func(fields []Field) string {
			var vals []string
			for _, p := range x.Parts {
				if s := format(value(fields, p.Key), p.Kind); s != "" {
					vals = append(vals, s)
				}
			}
			return strings.Join(vals, sep)
		}
		vb := viewBox{No: x.No, Label: x.Label, Value: join(fields), Span: x.Span}
		worst := Same
		for _, p := range x.Parts {
			used[p.Key] = true
			if side != nil && side.classes != nil && side.classes[p.Key] > worst {
				worst = side.classes[p.Key]
			}
		}
		if worst != Same {
			vb.Class, vb.Other, vb.OtherName = className(worst), join(side.fields), other
		}
		return vb
	}
	for _, it := range b.Items {
		vi := viewItem{Heading: it.Heading}
		for _, x := range it.Boxes {
			vi.Boxes = append(vi.Boxes, fill(x))
		}
		if t := it.Table; t != nil {
			vt := &viewTable{Columns: t.Columns}
			for _, r := range t.Rows {
				vr := viewTableRow{Label: r.Label}
				for _, x := range r.Cells {
					vr.Cells = append(vr.Cells, fill(x))
				}
				vt.Rows = append(vt.Rows, vr)
			}
			vi.Table = vt
		}
		out.Items = append(out.Items, vi)
	}
	return out
}

// placeOther adds o to the "other fields" of the last block drawn for report
// with the longest key o starts with, and reports whether there was one
func placeOther(pages []viewPage, o viewOther, report int) bool {
	var best *viewBlock
	for pi := range pages {
		for bi := range pages[pi].Blocks {
			b := &pages[pi].Blocks[bi]
			if b.report != report || !(o.Key == b.key || strings.HasPrefix(o.Key, b.key+"/")) {
				continue
			}
			if best == nil || len(b.key) >= len(best.key) {
				best = b
			}
		}
	}
	if best == nil {
		return false
	}
	best.Other = append(best.Other, o)
	return true
}

// fieldsOutsideReports are a document's fields but an RCA's III blocks,
// which its reports hold
func fieldsOutsideReports(d Document) []Field {
	if len(d.Reports) == 0 {
		return d.Fields
	}
	var out []Field
	for _, f := range d.Fields {
		block, _, _ := strings.Cut(f.Key, "/")
		if block == "III" || strings.HasPrefix(block, "III#") {
			continue
		}
		out = append(out, f)
	}
	return out
}

// rawBlocks groups fields by their first path element, in file order; with
// side, the other file's fields this one lacks follow
func rawBlocks(fields []Field, side *sideCompare, other string) []viewRawBlock {
	var out []viewRawBlock
	add := func(o viewOther) {
		block, _, _ := strings.Cut(o.Key, "/")
		for i := range out {
			if out[i].Title == block {
				out[i].Fields = append(out[i].Fields, o)
				return
			}
		}
		out = append(out, viewRawBlock{Title: block, Fields: []viewOther{o}})
	}
	for _, f := range fields {
		add(otherOf(f.Key, f.Value, side, other))
	}
	if side != nil {
		for _, f := range side.fields {
			if !hasKey(fields, f.Key) {
				add(otherOf(f.Key, "", side, other))
			}
		}
	}
	return out
}

func anchor(i int) string { return "doc-" + strconv.Itoa(i+1) }
