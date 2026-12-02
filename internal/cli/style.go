package cli

import (
	"io"
	"os"
	"strings"

	"github.com/mattn/go-isatty"
)

// reset closes every style, as jq closes its colours
const reset = "\x1b[0m"

// colorOn is the colour rule: never with NO_COLOR set or TERM=dumb, else
// only on a terminal
func colorOn(noColor, term string, tty bool) bool {
	if noColor != "" || term == "dumb" {
		return false
	}
	return tty
}

// Colored reports whether output written to w gets colour: only when w is a
// terminal that shows it, and never with NO_COLOR set or TERM=dumb. Each
// writer is judged on its own, so stdout and stderr can differ
func Colored(w io.Writer) bool {
	return colorOn(os.Getenv("NO_COLOR"), os.Getenv("TERM"), colorTerminal(w))
}

// colorTerminal reports whether w is a terminal that shows colour: a Cygwin
// or MSYS2 pty (Git Bash), which is a pipe with no console mode, or a
// console with VT processing on
func colorTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok || f == nil {
		return false
	}
	fd := f.Fd()
	if isatty.IsCygwinTerminal(fd) {
		return true
	}
	return isatty.IsTerminal(fd) && vtReady(f)
}

// Painter styles text by what it is; renderers name the thing, never a
// colour. The zero Painter paints nothing
type Painter struct{ on bool }

// NewPainter returns a painter that paints when on is true; PainterFor is
// the one to use for output, NewPainter(true) is for tests
func NewPainter(on bool) Painter { return Painter{on: on} }

// PainterFor returns the painter for output written to w
func PainterFor(w io.Writer) Painter { return NewPainter(Colored(w)) }

// paint wraps s in the SGR attributes sgr, or returns it as it is when the
// painter is off or s is empty
func (p Painter) paint(sgr, s string) string {
	if !p.on || s == "" {
		return s
	}
	return "\x1b[" + sgr + "m" + s + reset
}

// Title paints a heading, bold blue: the step titles of aga next and its
// Next steps:, the headings of ksef show
func (p Painter) Title(s string) string { return p.paint("1;34", s) }

// Strong paints a value that must stand out, bold: a total, the paths after
// Books: and Write, a question that waits for an answer
func (p Painter) Strong(s string) string { return p.paint("1", s) }

// Program paints the words that name an aga command (aga books import), bold
// green, so what to type stands out most
func (p Painter) Program(s string) string { return p.paint("1;32", s) }

// Flag paints a --flag
func (p Painter) Flag(s string) string { return p.paint("36", s) }

// Placeholder paints a <placeholder> the user replaces
func (p Painter) Placeholder(s string) string { return p.paint("33", s) }

// Label paints the label of a "Label: value" line
func (p Painter) Label(s string) string { return p.paint("34", s) }

// Dim paints what matters least: the $ prompt, a # comment, a separator
func (p Painter) Dim(s string) string { return p.paint("2", s) }

// Success paints the mark of a success message
func (p Painter) Success(s string) string { return p.paint("32", s) }

// Warning paints a warning
func (p Painter) Warning(s string) string { return p.paint("33", s) }

// Info paints the mark of an informational message
func (p Painter) Info(s string) string { return p.paint("36", s) }

// Error paints an error
func (p Painter) Error(s string) string { return p.paint("31", s) }

// Marked paints the check mark that opens a line of something done ("✓ …");
// any other line comes back as it is
func (p Painter) Marked(line string) string {
	rest, ok := strings.CutPrefix(line, "✓")
	if !ok {
		return line
	}
	return p.Success("✓") + rest
}

// Labeled paints the label of a hand-aligned summary line, the text up to
// and with its first colon; the padding after it, and newlines before it,
// stay plain. A line that starts with a space (an item or a continuation) or
// has no colon comes back as it is
func (p Painter) Labeled(line string) string {
	body := strings.TrimLeft(line, "\n")
	lead := line[:len(line)-len(body)]
	i := strings.IndexByte(body, ':')
	if i <= 0 || strings.HasPrefix(body, " ") {
		return line
	}
	return lead + p.Label(body[:i+1]) + body[i+1:]
}

// Heading paints a heading line as a title, its newlines outside the colour
func (p Painter) Heading(line string) string {
	text := strings.Trim(line, "\n")
	if text == "" {
		return line
	}
	i := strings.Index(line, text)
	return line[:i] + p.Title(text) + line[i+len(text):]
}
