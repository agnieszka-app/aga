package cli

import (
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// Fields collects "label: value" lines and prints them with the values
// aligned, whatever the length of the (translated) labels
type Fields struct {
	rows [][2]string
	// minWidth aligns these fields with others, see Align
	minWidth int
}

// Align makes all the given field blocks use the same label width, for blocks
// printed apart (around a separator line) that should still line up
func Align(blocks ...*Fields) {
	width := 0
	for _, b := range blocks {
		width = max(width, b.width())
	}
	for _, b := range blocks {
		b.minWidth = width
	}
}

func (f *Fields) width() int {
	width := f.minWidth
	for _, r := range f.rows {
		width = max(width, utf8.RuneCountInString(r[0])+1)
	}
	return width
}

// Add appends a line; label is shown followed by a colon
func (f *Fields) Add(label, value string) { f.rows = append(f.rows, [2]string{label, value}) }

// Fprint writes the lines, each starting with indent, the labels painted on
// a terminal
func (f *Fields) Fprint(w io.Writer, indent string) { f.FprintWith(w, PainterFor(w), indent) }

// FprintWith writes the lines with the labels painted by p; the padding stays
// outside the colour, so the plain lines are what "%-*s" gives
func (f *Fields) FprintWith(w io.Writer, p Painter, indent string) {
	width := f.width()
	for _, r := range f.rows {
		label := r[0] + ":"
		pad := strings.Repeat(" ", max(0, width-utf8.RuneCountInString(label)))
		fmt.Fprintf(w, "%s%s%s %s\n", indent, p.Label(label), pad, r[1])
	}
}
