package cmd

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/cli"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sgrCode matches the colour codes the painter writes
var sgrCode = regexp.MustCompile("\x1b\\[[0-9;]*m")

// stripColour removes the colour codes from s
func stripColour(s string) string { return sgrCode.ReplaceAllString(s, "") }

// the styles, as the expected outputs spell them
func prog(s string) string { return "\x1b[1;32m" + s + "\x1b[0m" }
func flg(s string) string  { return "\x1b[36m" + s + "\x1b[0m" }
func ph(s string) string   { return "\x1b[33m" + s + "\x1b[0m" }
func dim(s string) string  { return "\x1b[2m" + s + "\x1b[0m" }

// joinSpans puts spans back together
func joinSpans(spans []span) string {
	var b strings.Builder
	for _, s := range spans {
		b.WriteString(s.text)
	}
	return b.String()
}

// oldSplitCommand is splitCommand as it was before the span scanner, applied
// to a command with its comment cut at the first # as explainArgs did
func oldSplitCommand(c string) []string {
	if i := strings.Index(c, "#"); i >= 0 {
		c = c[:i]
	}
	var words []string
	var cur strings.Builder
	depth, quote := 0, rune(0)
	for _, r := range c {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
			cur.WriteRune(r)
		case r == '"' || r == '\'':
			quote = r
			cur.WriteRune(r)
		case r == '<':
			depth++
			cur.WriteRune(r)
		case r == '>':
			depth--
			cur.WriteRune(r)
		case r == ' ' && depth == 0:
			if cur.Len() > 0 {
				words = append(words, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		words = append(words, cur.String())
	}
	return words
}

func TestScanCommand_CoversTheLine(t *testing.T) {
	lines := append(suggestedCommands(t),
		"cd ~/books && aga next",
		`cd $HOME\books; aga next   # then see what comes after`,
		`cd '/tmp/my #books' && aga next`,
		"aga next   # then see what comes after",
		"",
	)
	for _, c := range lines {
		assert.Equal(t, c, joinSpans(scanCommand(c)), c)
	}
}

func TestSplitCommand_AsBefore(t *testing.T) {
	for _, c := range suggestedCommands(t) {
		assert.Equal(t, oldSplitCommand(c), splitCommand(c), c)
	}
}

func TestScanCommand_Spans(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want []span
	}{
		{"a POSIX quoted path with a space and #", `cd '/tmp/my #books/x' && aga next`,
			[]span{{spanWord, "cd"}, {spanSpace, " "}, {spanWord, `'/tmp/my #books/x'`}, {spanSpace, " "},
				{spanSeparator, "&&"}, {spanSpace, " "}, {spanWord, "aga"}, {spanSpace, " "}, {spanWord, "next"}}},
		{"a POSIX quote inside a quoted path", `cd '/tmp/it'\''s #1' && aga next`,
			[]span{{spanWord, "cd"}, {spanSpace, " "}, {spanWord, `'/tmp/it'\''s #1'`}, {spanSpace, " "},
				{spanSeparator, "&&"}, {spanSpace, " "}, {spanWord, "aga"}, {spanSpace, " "}, {spanWord, "next"}}},
		{"a PowerShell quoted path with a quote and #", `cd 'C:\Users\Jan Kowalski\it''s #b'; aga next`,
			[]span{{spanWord, "cd"}, {spanSpace, " "}, {spanWord, `'C:\Users\Jan Kowalski\it''s #b'`},
				{spanSeparator, ";"}, {spanSpace, " "}, {spanWord, "aga"}, {spanSpace, " "}, {spanWord, "next"}}},
		{"separators inside quotes are text", `aga books replay --reason "a && b; c # d"`,
			[]span{{spanWord, "aga"}, {spanSpace, " "}, {spanWord, "books"}, {spanSpace, " "}, {spanWord, "replay"},
				{spanSpace, " "}, {spanWord, "--reason"}, {spanSpace, " "}, {spanWord, `"a && b; c # d"`}}},
		{"a placeholder with spaces", "aga books set-ksef X <KSeF number>   # later",
			[]span{{spanWord, "aga"}, {spanSpace, " "}, {spanWord, "books"}, {spanSpace, " "}, {spanWord, "set-ksef"},
				{spanSpace, " "}, {spanWord, "X"}, {spanSpace, " "}, {spanWord, "<KSeF number>"}, {spanSpace, "   "},
				{spanComment, "# later"}}},
		{"a # inside a word is text", "aga invoice issue FV#1",
			[]span{{spanWord, "aga"}, {spanSpace, " "}, {spanWord, "invoice"}, {spanSpace, " "}, {spanWord, "issue"},
				{spanSpace, " "}, {spanWord, "FV#1"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, scanCommand(tt.in))
		})
	}
}

func TestPaintCommand(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"aga books import invoice.json --ksef-number <KSeF number> --yes",
			prog("aga") + " " + prog("books") + " " + prog("import") + " invoice.json " + flg("--ksef-number") + " " +
				ph("<KSeF number>") + " " + flg("--yes")},
		{`aga books replay --reason "<what you changed>"`,
			prog("aga") + " " + prog("books") + " " + prog("replay") + " " + flg("--reason") + ` "` + ph("<what you changed>") + `"`},
		{"aga books period show 2026-09 --json   # for a transformer",
			prog("aga") + " " + prog("books") + " " + prog("period") + " " + prog("show") + " 2026-09 " + flg("--json") +
				"   " + dim("# for a transformer")},
		{"aga next   # then see what comes after",
			prog("aga") + " " + prog("next") + "   " + dim("# then see what comes after")},
		{"cd ~/books && aga next",
			"cd ~/books && " + prog("aga") + " " + prog("next")},
		{`cd $HOME\books; aga next   # then see what comes after`,
			`cd $HOME\books; ` + prog("aga") + " " + prog("next") + "   " + dim("# then see what comes after")},
		{`cd '/tmp/my #books' && aga next`,
			`cd '/tmp/my #books' && ` + prog("aga") + " " + prog("next")},
		{"aga invoice setup --from <earlier-invoice.xml>   # profile and client from an FA(3) XML",
			prog("aga") + " " + prog("invoice") + " " + prog("setup") + " " + flg("--from") + " " + ph("<earlier-invoice.xml>") +
				"   " + dim("# profile and client from an FA(3) XML")},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			got := paintCommand(cli.NewPainter(true), tt.in)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.in, stripColour(got))
			assert.Equal(t, tt.in, paintCommand(cli.NewPainter(false), tt.in), "no colour, no change")
		})
	}
}

func TestPaintCommand_StripsBack(t *testing.T) {
	commands := suggestedCommands(t)
	require.NotEmpty(t, commands)
	for _, c := range commands {
		got := paintCommand(cli.NewPainter(true), c)
		assert.Equal(t, c, stripColour(got), c)
		assert.True(t, strings.HasPrefix(got, prog("aga")), "%s: the program is painted", c)
	}
}

func TestCommandPathLen(t *testing.T) {
	tests := map[string]int{
		"aga next":                             2,
		"aga books import invoice.json --yes":  3,
		"aga books period show 2026-09 --json": 4,
		"aga invoice new --client <client>":    3,
		"aga ksef config --token <token>":      3,
		"aga":                                  1,
		"aga nosuch x":                         1,
		"cd ~/books":                           0,
	}
	for c, want := range tests {
		assert.Equal(t, want, commandPathLen(splitCommand(c)), c)
	}
}

func TestPaintProse(t *testing.T) {
	aga := func(words ...string) string {
		painted := []string{prog("aga")}
		for _, w := range words {
			painted = append(painted, prog(w))
		}
		return strings.Join(painted, " ")
	}
	tests := []struct {
		name, in, want string
	}{
		{"a next line, the newline outside the colour", "Next: aga invoice issue FV/2026/10/001\n",
			"Next: " + aga("invoice", "issue") + " FV/2026/10/001\n"},
		{"after filing", "  after filing it: aga books zus-dra 2026-10 --filed\n",
			"  after filing it: " + aga("books", "zus-dra") + " 2026-10 " + flg("--filed") + "\n"},
		{"a group of three words", "file a korekta and run: aga books period amend 2026-09",
			"file a korekta and run: " + aga("books", "period", "amend") + " 2026-09"},
		{"run: in parentheses", "EUR rate for 2026-09-30: not fetched yet (run: aga books fx-fetch)",
			"EUR rate for 2026-09-30: not fetched yet (run: " + aga("books", "fx-fetch") + ")"},
		{"the command right after the parenthesis", "unless paid before (aga books pay)",
			"unless paid before (" + aga("books", "pay") + ")"},
		{"aga as a word of the sentence", "aga needs them", "aga needs them"},
		{"aga books as a verb", "aga books a correction of one", "aga books a correction of one"},
		{"a group alone", "see aga invoice", "see aga invoice"},
		{"a group before a comma", "aga invoice, then book it", "aga invoice, then book it"},
		{"aga in a Polish sentence", "aga zaksięgowało FV/1", "aga zaksięgowało FV/1"},
		{"an unknown command", "aga nosuch x", "aga nosuch x"},
		{"two commands", "book it with aga invoice book X, or skip it with aga invoice skip X --reason …",
			"book it with " + aga("invoice", "book") + " X, or skip it with " + aga("invoice", "skip") + " X " +
				flg("--reason") + " …"},
		{"a second command inside the first", "download it with aga invoice fetch and book it with aga invoice book <number>, or skip it",
			"download it with " + aga("invoice", "fetch") + " and book it with " + aga("invoice", "book") + " " + ph("<number>") + ", or skip it"},
		{"dots for a value", "run: aga books vat-refund 2026-09 --amount ... --reason ...",
			"run: " + aga("books", "vat-refund") + " 2026-09 " + flg("--amount") + " ... " + flg("--reason") + " ..."},
		{"a quoted placeholder", `aga invoice skip X --reason "<why>"`,
			aga("invoice", "skip") + " X " + flg("--reason") + ` "` + ph("<why>") + `"`},
		{"a quoted reason ends with a comma", `after filing it: aga books period amend 2026-09 --reason "JPK_V7M korekta filed", or aga books jpk-v7m 2026-09 --filed when the books have nothing else to amend`,
			"after filing it: " + aga("books", "period", "amend") + " 2026-09 " + flg("--reason") + ` "JPK_V7M korekta filed", or ` +
				aga("books", "jpk-v7m") + " 2026-09 " + flg("--filed") + " when the books have nothing else to amend"},
		{"a comment", "Next: aga next   # what to do now, with example inputs and commands",
			"Next: " + aga("next") + "   " + dim("# what to do now, with example inputs and commands")},
		{"a # in the data", "from Studio #1: book it with aga invoice book X",
			"from Studio #1: book it with " + aga("invoice", "book") + " X"},
		{"an apostrophe before the command", "recorded before ZUS's decision; confirm them: aga books zus-holiday 2026-10 --sickness exempt or --sickness due",
			"recorded before ZUS's decision; confirm them: " + aga("books", "zus-holiday") + " 2026-10 " + flg("--sickness") +
				" exempt or " + flg("--sickness") + " due"},
		{"after a separator", "Language: pl, saved in config.json; aga config language en|pl changes it\n",
			"Language: pl, saved in config.json; " + aga("config", "language") + " en|pl changes it\n"},
		{"the two-line profile hint", "\nAdd a phone number or an e-mail address for the printed copy:\n  aga invoice profile set --phone … --email …\n",
			"\nAdd a phone number or an e-mail address for the printed copy:\n  " + aga("invoice", "profile", "set") + " " +
				flg("--phone") + " … " + flg("--email") + " …\n"},
		{"a placeholder outside a command", "use <number> here", "use <number> here"},
		{"a flag outside a command", "the --filed flag", "the --filed flag"},
		{"no command", "Invoice:   FV/1, issued 2026-10-06\n", "Invoice:   FV/1, issued 2026-10-06\n"},
		{"empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := paintProse(cli.NewPainter(true), tt.in)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.in, stripColour(got))
			assert.Equal(t, tt.in, paintProse(cli.NewPainter(false), tt.in), "no colour, no change")
		})
	}
}

func TestScanSpans_Prose(t *testing.T) {
	assert.Equal(t, []span{{spanWord, "ZUS's"}, {spanSpace, " "}, {spanWord, "#1"}},
		scanSpans("ZUS's #1", true), "an apostrophe and a # are text")
	assert.Equal(t, []span{{spanWord, `"a b",`}, {spanSpace, " "}, {spanWord, "c"}},
		scanSpans(`"a b", c`, true), "a quote at the start of a word")
	assert.Equal(t, []span{{spanWord, "ZUS's #1"}}, scanSpans("ZUS's #1", false), "a command line quotes anywhere")
}

// catalogTexts are the English keys and the translations of the Polish
// catalog: every format aga prints
func catalogTexts(t *testing.T) []string {
	t.Helper()
	var texts []string
	for _, name := range []string{"catalog_pl.go"} {
		f, err := parser.ParseFile(token.NewFileSet(), filepath.Join("..", "internal", "i18n", name), nil, 0)
		require.NoError(t, err)
		ast.Inspect(f, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				s, err := strconv.Unquote(lit.Value)
				require.NoError(t, err)
				texts = append(texts, s)
			}
			return true
		})
	}
	return texts
}

func TestPaintProse_CatalogStripsBack(t *testing.T) {
	texts := catalogTexts(t)
	require.Greater(t, len(texts), 1000)
	painted := 0
	for _, s := range texts {
		got := paintProse(cli.NewPainter(true), s)
		require.Equal(t, s, stripColour(got), s)
		if got != s {
			painted++
		}
		for _, l := range strings.Split(got, "\n") {
			assert.Equal(t, strings.Count(l, "\x1b["), 2*strings.Count(l, "\x1b[0m"), "every colour is closed on its line: %q", l)
		}
	}
	assert.Greater(t, painted, 100, "the commands in hints and problems are painted")
}

func TestPaintCommand_ZUSHolidayWays(t *testing.T) {
	in := `aga books zus-holiday 2026-10 --cancel --reason "ZUS refused the RWS"`
	want := prog("aga") + " " + prog("books") + " " + prog("zus-holiday") + " 2026-10 " + flg("--cancel") + " " + flg("--reason") + ` "ZUS refused the RWS"`
	assert.Equal(t, want, paintCommand(cli.NewPainter(true), in))
	in = "aga books zus-holiday 2026-10 --sickness exempt"
	assert.Equal(t, prog("aga")+" "+prog("books")+" "+prog("zus-holiday")+" 2026-10 "+flg("--sickness")+" exempt", paintCommand(cli.NewPainter(true), in))
}
