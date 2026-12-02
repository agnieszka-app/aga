package cli

import "strings"

// the SGR attributes of jq 1.7.1's default colours,
// JQ_COLORS="0;90:0;39:0;39:0;39:0;32:1;39:1;39:1;34"
const (
	jsonNull    = "0;90"
	jsonLiteral = "0;39" // true, false and numbers
	jsonString  = "0;32"
	jsonPunct   = "1;39" // brackets, commas and colons, in the colour of their array or object
	jsonKey     = "1;34"
)

// jsonPunctuation are the bytes painted as structure
const jsonPunctuation = "{}[],:"

// jsonSpace is the whitespace JSON allows between tokens
const jsonSpace = " \t\n\r"

// JSON paints well-formed JSON, such as an encoder's output, in jq's default
// colours; when the painter is off it returns b as it is
func (p Painter) JSON(b []byte) []byte {
	if !p.on {
		return b
	}
	return []byte(p.paintJSON(string(b), false))
}

// JSONExample paints an example JSON file like JSON, and the <placeholder>
// spans inside its string values as placeholders; keys are never
// placeholders
func (p Painter) JSONExample(s string) string {
	if !p.on {
		return s
	}
	return p.paintJSON(s, true)
}

// Placeholders paints the <placeholder> spans of s as placeholders and the
// text around them with rest
func (p Painter) Placeholders(s string, rest func(string) string) string {
	var b strings.Builder
	for s != "" {
		open := strings.IndexByte(s, '<')
		if open < 0 {
			break
		}
		end := strings.IndexByte(s[open:], '>')
		if end < 0 {
			break
		}
		end += open + 1
		b.WriteString(rest(s[:open]))
		b.WriteString(p.Placeholder(s[open:end]))
		s = s[end:]
	}
	b.WriteString(rest(s))
	return b.String()
}

// paintJSON walks s once, token by token; bytes it does not paint (the
// whitespace) are copied as they are
func (p Painter) paintJSON(s string, placeholders bool) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '"':
			end := stringEnd(s, i)
			str := s[i:end]
			switch {
			case isKey(s, end):
				b.WriteString(p.paint(jsonKey, str))
			case placeholders:
				b.WriteString(p.Placeholders(str, func(t string) string { return p.paint(jsonString, t) }))
			default:
				b.WriteString(p.paint(jsonString, str))
			}
			i = end
		case strings.IndexByte(jsonPunctuation, c) >= 0:
			end := i + 1
			for end < len(s) && strings.IndexByte(jsonPunctuation, s[end]) >= 0 {
				end++
			}
			b.WriteString(p.paint(jsonPunct, s[i:end]))
			i = end
		case strings.IndexByte(jsonSpace, c) >= 0:
			b.WriteByte(c)
			i++
		default:
			// a number, true, false or null: up to the next delimiter
			end := i + 1
			for end < len(s) && strings.IndexByte(jsonPunctuation+jsonSpace+`"`, s[end]) < 0 {
				end++
			}
			lit := s[i:end]
			if lit == "null" {
				b.WriteString(p.paint(jsonNull, lit))
			} else {
				b.WriteString(p.paint(jsonLiteral, lit))
			}
			i = end
		}
	}
	return b.String()
}

// stringEnd returns the index just after the closing quote of the string
// that opens at s[start]; a backslash always takes the byte after it, so a
// run of backslashes of any length ends where it should
func stringEnd(s string, start int) int {
	for i := start + 1; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '"':
			return i + 1
		}
	}
	return len(s)
}

// isKey reports whether the string that ends just before s[end] is an object
// key: the next byte after any whitespace is a colon
func isKey(s string, end int) bool {
	for end < len(s) && strings.IndexByte(jsonSpace, s[end]) >= 0 {
		end++
	}
	return end < len(s) && s[end] == ':'
}
