package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestColorOn(t *testing.T) {
	tests := []struct {
		name    string
		noColor string
		term    string
		tty     bool
		want    bool
	}{
		{"terminal", "", "xterm-256color", true, true},
		{"terminal without TERM", "", "", true, true},
		{"not a terminal", "", "xterm-256color", false, false},
		{"NO_COLOR on a terminal", "1", "xterm-256color", true, false},
		{"NO_COLOR with any value", "false", "xterm", true, false},
		{"TERM=dumb on a terminal", "", "dumb", true, false},
		{"NO_COLOR and TERM=dumb", "1", "dumb", true, false},
		{"NO_COLOR off a terminal", "1", "xterm", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, colorOn(tt.noColor, tt.term, tt.tty))
		})
	}
}

func TestColored_NotATerminal(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	t.Setenv("TERM", "xterm-256color")
	assert.False(t, Colored(&bytes.Buffer{}), "a buffer")

	f, err := os.Create(filepath.Join(t.TempDir(), "out.txt"))
	require.NoError(t, err)
	defer f.Close()
	assert.False(t, Colored(f), "a file")

	var nilFile *os.File
	assert.False(t, Colored(nilFile), "a nil file")
}

func TestPainter_Off(t *testing.T) {
	p := NewPainter(false)
	for name, paint := range painterMethods(p) {
		assert.Equal(t, "text", paint("text"), name)
	}
	assert.Equal(t, "x", Painter{}.Title("x"), "the zero painter paints nothing")
}

func TestPainter_On(t *testing.T) {
	want := map[string]string{
		"Title":       "\x1b[1;34mtext\x1b[0m",
		"Strong":      "\x1b[1mtext\x1b[0m",
		"Program":     "\x1b[1;32mtext\x1b[0m",
		"Flag":        "\x1b[36mtext\x1b[0m",
		"Placeholder": "\x1b[33mtext\x1b[0m",
		"Label":       "\x1b[34mtext\x1b[0m",
		"Dim":         "\x1b[2mtext\x1b[0m",
		"Success":     "\x1b[32mtext\x1b[0m",
		"Warning":     "\x1b[33mtext\x1b[0m",
		"Info":        "\x1b[36mtext\x1b[0m",
		"Error":       "\x1b[31mtext\x1b[0m",
	}
	methods := painterMethods(NewPainter(true))
	require.Len(t, methods, len(want))
	for name, paint := range methods {
		assert.Equal(t, want[name], paint("text"), name)
		assert.Equal(t, "", paint(""), "%s leaves empty text alone", name)
	}
}

func TestPainter_Marked(t *testing.T) {
	on := NewPainter(true)
	tests := []struct{ name, line, want string }{
		{"a leading mark", "✓ Booked FV/1 (commit abc1234)\n", "\x1b[32m✓\x1b[0m Booked FV/1 (commit abc1234)\n"},
		{"no mark", "Booked FV/1\n", "Booked FV/1\n"},
		{"a mark later in the line", "done ✓\n", "done ✓\n"},
		{"an empty line", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, on.Marked(tt.line))
			assert.Equal(t, tt.line, strip(on.Marked(tt.line)), "strips back")
			assert.Equal(t, tt.line, NewPainter(false).Marked(tt.line), "off")
		})
	}
}

func TestPainter_Labeled(t *testing.T) {
	on := NewPainter(true)
	tests := []struct{ name, line, want string }{
		{"en", "Invoice:   FV/1, issued 2026-10-06\n", "\x1b[34mInvoice:\x1b[0m   FV/1, issued 2026-10-06\n"},
		{"pl", "Faktura:   FV/1, wystawiona 2026-10-06\n", "\x1b[34mFaktura:\x1b[0m   FV/1, wystawiona 2026-10-06\n"},
		{"a label with a space", "Net total: 100.00 PLN\n", "\x1b[34mNet total:\x1b[0m 100.00 PLN\n"},
		{"only the first colon", "Tax point: 2026-10-06 12:30\n", "\x1b[34mTax point:\x1b[0m 2026-10-06 12:30\n"},
		{"an item line", "  1. Consulting: 100.00\n", "  1. Consulting: 100.00\n"},
		{"a continuation line", "           the supplier is on the list\n", "           the supplier is on the list\n"},
		{"no colon", "Booked FV/1\n", "Booked FV/1\n"},
		{"a colon first", ": x\n", ": x\n"},
		{"newlines before the label", "\nClient northwind: Northwind B.V.\n", "\n\x1b[34mClient northwind:\x1b[0m Northwind B.V.\n"},
		{"an empty line", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, on.Labeled(tt.line))
			assert.Equal(t, tt.line, strip(on.Labeled(tt.line)), "strips back")
			assert.Equal(t, tt.line, NewPainter(false).Labeled(tt.line), "off")
		})
	}
}

func TestPainter_Heading(t *testing.T) {
	on := NewPainter(true)
	assert.Equal(t, "\x1b[1;34mDraft FV/1 for X\x1b[0m\n", on.Heading("Draft FV/1 for X\n"))
	assert.Equal(t, "\n\x1b[1;34mPROBLEMS\x1b[0m\n", on.Heading("\nPROBLEMS\n"), "the newlines outside")
	assert.Equal(t, "\n", on.Heading("\n"))
	assert.Equal(t, "Draft FV/1 for X\n", NewPainter(false).Heading("Draft FV/1 for X\n"))
}

func TestPainterFor_Buffer(t *testing.T) {
	assert.Equal(t, "x", PainterFor(&bytes.Buffer{}).Error("x"))
}

func TestSetupConsole_CleanupTwice(t *testing.T) {
	cleanup := SetupConsole()
	cleanup()
	cleanup()
}

// painterMethods names each style method of p
func painterMethods(p Painter) map[string]func(string) string {
	return map[string]func(string) string{
		"Title": p.Title, "Strong": p.Strong, "Program": p.Program, "Flag": p.Flag,
		"Placeholder": p.Placeholder, "Label": p.Label, "Dim": p.Dim, "Success": p.Success,
		"Warning": p.Warning, "Info": p.Info, "Error": p.Error,
	}
}
