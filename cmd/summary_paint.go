package cmd

import (
	"bytes"
	"fmt"
	"io"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/cli"
)

// fprintLabeled writes a line of a hand-aligned summary ("Invoice:   FV/1,
// issued …") with its label painted and the aga commands in it painted as
// paintProse paints them
func fprintLabeled(w io.Writer, p cli.Painter, line string) {
	fmt.Fprint(w, p.Labeled(paintProse(p, line)))
}

// fprintProse writes text with the aga commands in it painted, on a terminal
func fprintProse(w io.Writer, text string) {
	fmt.Fprint(w, paintProse(cli.PainterFor(w), text))
}

// summaryStyle paints books period show as the other summaries: headings
// bold blue, the ones asking for action yellow, the commands in problems as
// paintProse paints them
func summaryStyle(p cli.Painter) books.SummaryStyle {
	return books.SummaryStyle{Heading: p.Title, Alert: p.Warning,
		Problem: func(t string) string { return paintProse(p, t) }}
}

// fprintTable writes a table as cli.FprintTable lays it out, painted on a
// terminal only after the layout, so no colour code counts as width: the
// header cells bold blue, the aga commands in the cells green
func fprintTable(w io.Writer, headers []string, rows [][]string) {
	var buf bytes.Buffer
	cli.FprintTable(&buf, headers, rows)
	if !cli.Colored(w) {
		buf.WriteTo(w)
		return
	}
	fmt.Fprint(w, paintTable(cli.PainterFor(w), buf.String(), len(headers) > 0))
}

// paintTable paints a rendered table: with a header, the lines before its ├
// rule are the header, whose cell texts are painted as titles between the │
// borders; the other lines get paintProse
func paintTable(p cli.Painter, table string, header bool) string {
	lines := strings.Split(table, "\n")
	for i, l := range lines {
		switch {
		case strings.HasPrefix(l, "├"):
			header = false
		case header && strings.HasPrefix(l, "│"):
			lines[i] = paintCells(l, p.Title)
		case !header:
			lines[i] = paintProse(p, l)
		}
	}
	return strings.Join(lines, "\n")
}

// paintCells paints the text of each cell of a table line, leaving its
// padding and the │ borders as they are
func paintCells(line string, paint func(string) string) string {
	cells := strings.Split(line, "│")
	for i, c := range cells {
		text := strings.TrimSpace(c)
		if text == "" {
			continue
		}
		j := strings.Index(c, text)
		cells[i] = c[:j] + paint(text) + c[j+len(text):]
	}
	return strings.Join(cells, "│")
}

// paintColumns paints text laid out in columns by text/tabwriter: the first
// line, the header, bold blue, and the aga commands in the other lines green
func paintColumns(p cli.Painter, text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if i == 0 {
			lines[i] = p.Title(l)
		} else {
			lines[i] = paintProse(p, l)
		}
	}
	return strings.Join(lines, "\n")
}
