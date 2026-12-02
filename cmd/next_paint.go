package cmd

import (
	"strings"

	"github.com/agnieszka-app/aga/internal/cli"
)

// paintCommand paints a suggested command line span by span, so its text,
// spaces included, stays byte for byte what it was: the words naming an aga
// command (aga books import) as the program, --flags as flags, <placeholders>
// as placeholders and a # comment dim. An aga word after && or ; starts a new
// command, as in cd books && aga next
func paintCommand(p cli.Painter, c string) string {
	spans := scanCommand(c)
	plain := func(s string) string { return s }
	var b strings.Builder
	program, starts := 0, true
	for i, s := range spans {
		switch s.kind {
		case spanSpace:
			b.WriteString(s.text)
		case spanSeparator:
			b.WriteString(s.text)
			starts = true
		case spanComment:
			b.WriteString(p.Dim(s.text))
		case spanWord:
			if starts {
				starts = false
				if s.text == "aga" {
					program = commandPathLen(commandWords(spans[i:]))
				}
			}
			switch {
			case program > 0:
				b.WriteString(p.Program(s.text))
				program--
			case strings.HasPrefix(s.text, "--"):
				b.WriteString(p.Flag(s.text))
			default:
				b.WriteString(p.Placeholders(s.text, plain))
			}
		}
	}
	return b.String()
}

// paintProse paints the aga commands inside sentences, as paintCommand paints
// a command line: hints such as "Next: aga invoice issue FV/1" and problems
// that end "(run: aga books fx-fetch)". It goes line by line, so no colour
// runs over a newline, and changes no byte of text. A command is an aga word
// followed by the words that name a command without subcommands, so "aga
// needs them" and "aga books a correction" stay plain; an aga word inside a
// command that names another starts it ("fetch it with aga invoice fetch and
// book it with aga invoice book X"). A ( before a word and the ),.;: after it
// stay plain, and a word that ends in one ends the command, unless it is all
// punctuation (--amount ...). Inside a command --flags and <placeholders> are
// painted, and a word that starts with # begins a dim comment to the end of
// the line
func paintProse(p cli.Painter, text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = paintProseLine(p, l)
	}
	return strings.Join(lines, "\n")
}

// paintProseLine is paintProse of one line
func paintProseLine(p cli.Painter, line string) string {
	spans := scanSpans(line, true)
	plain := func(s string) string { return s }
	var b strings.Builder
	program, inCommand := 0, false
	for i, s := range spans {
		if s.kind != spanWord {
			if s.kind == spanSeparator {
				inCommand = false
			}
			b.WriteString(s.text)
			continue
		}
		head, core, tail := splitProseWord(s.text)
		if core == "aga" && program == 0 {
			if n := proseCommandLen(spans[i:]); n > 0 {
				program, inCommand = n, true
			}
		}
		if inCommand && program == 0 && strings.HasPrefix(s.text, "#") {
			var rest strings.Builder
			for _, r := range spans[i:] {
				rest.WriteString(r.text)
			}
			b.WriteString(p.Dim(rest.String()))
			break
		}
		b.WriteString(head)
		switch {
		case program > 0:
			b.WriteString(p.Program(core))
			program--
		case inCommand && strings.HasPrefix(core, "--"):
			b.WriteString(p.Flag(core))
		case inCommand:
			b.WriteString(p.Placeholders(core, plain))
		default:
			b.WriteString(core)
		}
		b.WriteString(tail)
		if tail != "" && core != "" {
			inCommand, program = false, 0
		}
	}
	return b.String()
}

// splitProseWord splits a word of a sentence into the ( that opens it, its
// core and the run of ),.;: that closes it
func splitProseWord(w string) (head, core, tail string) {
	core = strings.TrimLeft(w, "(")
	head = w[:len(w)-len(core)]
	trimmed := strings.TrimRight(core, "),.;:")
	return head, trimmed, core[len(trimmed):]
}

// proseCommandLen is how many words of the aga command spans start with
// name it, or 0 when they name no command without subcommands (aga books
// used as a verb, aga invoice alone, aga needs them). The command's words
// end at a separator, before a word that opens with ( and after one that
// closes with punctuation
func proseCommandLen(spans []span) int {
	var words []string
	for _, s := range spans {
		if s.kind == spanSeparator {
			break
		}
		if s.kind != spanWord {
			continue
		}
		head, core, tail := splitProseWord(s.text)
		if head != "" && len(words) > 0 {
			break
		}
		words = append(words, core)
		if tail != "" {
			break
		}
	}
	if len(words) < 2 {
		return 0
	}
	c, rest, err := rootCmd.Find(words[1:])
	if err != nil || c == rootCmd || c.HasSubCommands() {
		return 0
	}
	return len(words) - len(rest)
}

// commandWords are the words of spans up to the end of their command: the
// next separator or the comment
func commandWords(spans []span) []string {
	var words []string
	for _, s := range spans {
		if s.kind == spanSeparator || s.kind == spanComment {
			break
		}
		if s.kind == spanWord {
			words = append(words, s.text)
		}
	}
	return words
}

// commandPathLen is how many of words name the aga command they start with,
// as aga's own command tree resolves them: 2 for aga next, 3 for aga books
// import or aga invoice new, 4 for aga books period show; 0 when words do not
// start with aga
func commandPathLen(words []string) int {
	if len(words) == 0 || words[0] != "aga" {
		return 0
	}
	_, rest, err := rootCmd.Find(words[1:])
	if err != nil {
		return 1
	}
	return len(words) - len(rest)
}
