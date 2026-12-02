package cli

import (
	"bytes"
	"errors"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sgrCode matches the colour codes the painter writes
var sgrCode = regexp.MustCompile("\x1b\\[[0-9;]*m")

// strip removes the colour codes from s
func strip(s string) string { return sgrCode.ReplaceAllString(s, "") }

// jq's colours, as the expected outputs spell them
func jkey(s string) string   { return "\x1b[1;34m" + s + "\x1b[0m" }
func jstr(s string) string   { return "\x1b[0;32m" + s + "\x1b[0m" }
func jlit(s string) string   { return "\x1b[0;39m" + s + "\x1b[0m" }
func jnull() string          { return "\x1b[0;90mnull\x1b[0m" }
func jpunct(s string) string { return "\x1b[1;39m" + s + "\x1b[0m" }
func jph(s string) string    { return "\x1b[33m" + s + "\x1b[0m" }

func TestPainterJSON(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"key with an escaped quote", `{"a\"b": 1}`,
			jpunct("{") + jkey(`"a\"b"`) + jpunct(":") + " " + jlit("1") + jpunct("}")},
		{"strings ending in an escaped backslash", `{"a\\": "b\\", "c": null}`,
			jpunct("{") + jkey(`"a\\"`) + jpunct(":") + " " + jstr(`"b\\"`) + jpunct(",") + " " +
				jkey(`"c"`) + jpunct(":") + " " + jnull() + jpunct("}")},
		{"three backslashes before a quote", `["x\\\"y"]`,
			jpunct("[") + jstr(`"x\\\"y"`) + jpunct("]")},
		{"nested arrays and objects", `[[1, -2.5e-3], {"x": [true, false]}]`,
			jpunct("[[") + jlit("1") + jpunct(",") + " " + jlit("-2.5e-3") + jpunct("],") + " " +
				jpunct("{") + jkey(`"x"`) + jpunct(":") + " " + jpunct("[") + jlit("true") + jpunct(",") + " " +
				jlit("false") + jpunct("]}]")},
		{"non-ASCII text", `{"name": "Łódź €"}`,
			jpunct("{") + jkey(`"name"`) + jpunct(":") + " " + jstr(`"Łódź €"`) + jpunct("}")},
		{"empty object and array", "{\n  \"a\": {},\n  \"b\": []\n}\n",
			jpunct("{") + "\n  " + jkey(`"a"`) + jpunct(":") + " " + jpunct("{},") + "\n  " +
				jkey(`"b"`) + jpunct(":") + " " + jpunct("[]") + "\n" + jpunct("}") + "\n"},
		{"a key with space before its colon", `{"k" : "v"}`,
			jpunct("{") + jkey(`"k"`) + " " + jpunct(":") + " " + jstr(`"v"`) + jpunct("}")},
		{"a placeholder is plain string text", `{"buyer": "<client>"}`,
			jpunct("{") + jkey(`"buyer"`) + jpunct(":") + " " + jstr(`"<client>"`) + jpunct("}")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := string(NewPainter(true).JSON([]byte(tt.in)))
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.in, strip(got), "stripped, the input comes back")
		})
	}
}

func TestPainterJSON_Off(t *testing.T) {
	in := []byte(`{"a": [1, "x", null]}`)
	assert.Equal(t, in, NewPainter(false).JSON(in))
	assert.Equal(t, `{"<a>": "<b>"}`, NewPainter(false).JSONExample(`{"<a>": "<b>"}`))
}

func TestPainterJSONExample(t *testing.T) {
	in := `{"buyer": "<client>", "note": "plain", "<key>": "x", "sha": "<sha256 of the PDF: shasum -a 256 invoice.pdf>", "id": "FV/<n>/1"}`
	got := NewPainter(true).JSONExample(in)
	want := jpunct("{") + jkey(`"buyer"`) + jpunct(":") + " " + jstr(`"`) + jph("<client>") + jstr(`"`) + jpunct(",") + " " +
		jkey(`"note"`) + jpunct(":") + " " + jstr(`"plain"`) + jpunct(",") + " " +
		jkey(`"<key>"`) + jpunct(":") + " " + jstr(`"x"`) + jpunct(",") + " " +
		jkey(`"sha"`) + jpunct(":") + " " + jstr(`"`) + jph("<sha256 of the PDF: shasum -a 256 invoice.pdf>") + jstr(`"`) + jpunct(",") + " " +
		jkey(`"id"`) + jpunct(":") + " " + jstr(`"FV/`) + jph("<n>") + jstr(`/1"`) + jpunct("}")
	assert.Equal(t, want, got)
	assert.Equal(t, in, strip(got))
}

func TestPainterPlaceholders(t *testing.T) {
	p := NewPainter(true)
	plain := func(s string) string { return s }
	assert.Equal(t, "--nip "+jph("<your NIP>"), p.Placeholders("--nip <your NIP>", plain))
	assert.Equal(t, jph("<a>")+"-"+jph("<b>"), p.Placeholders("<a>-<b>", plain))
	assert.Equal(t, "a < b", p.Placeholders("a < b", plain), "an unclosed < is text")
	assert.Equal(t, "", p.Placeholders("", plain))
}

func TestFprintJSON_PaintedStripsBack(t *testing.T) {
	value := map[string]any{
		"number": "FV/2026/10/001", "amount": 1230.5, "paid": false, "ksef": nil,
		"items": []any{map[string]any{"name": `quote " and backslash \`, "qty": 1}}, "tags": []string{},
	}
	var plain bytes.Buffer
	require.NoError(t, FprintJSON(&plain, value))
	painted := string(NewPainter(true).JSON(plain.Bytes()))
	assert.NotEqual(t, plain.String(), painted)
	assert.Equal(t, plain.String(), strip(painted))
}

func TestFprintJSON_BufferGetsEncoderBytes(t *testing.T) {
	var buf bytes.Buffer
	require.NoError(t, FprintJSON(&buf, map[string]any{"a": []int{1}, "b": "<x>"}))
	assert.Equal(t, "{\n  \"a\": [\n    1\n  ],\n  \"b\": \"\\u003cx\\u003e\"\n}\n", buf.String())
}

func TestFwriteJSON_BufferGetsTheBytes(t *testing.T) {
	data := []byte("{\n  \"a\": \"<b>\"\n}\n")
	var buf bytes.Buffer
	require.NoError(t, FwriteJSON(&buf, data))
	assert.Equal(t, data, buf.Bytes())
}

// failingWriter fails every write
type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestFprintJSON_Errors(t *testing.T) {
	var buf bytes.Buffer
	assert.Error(t, FprintJSON(&buf, make(chan int)), "a value JSON cannot encode")
	assert.Empty(t, buf.String(), "nothing is written when encoding fails")
	assert.EqualError(t, FprintJSON(failingWriter{}, 1), "disk full")
	assert.EqualError(t, FwriteJSON(failingWriter{}, []byte("1\n")), "disk full")
}
