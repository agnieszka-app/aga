// Package i18n translates aga's output into Polish. English format strings
// are the keys; the Polish catalog maps them to Polish formats, and
// formatting itself stays with fmt, so numbers, dates and %w behave the same
// in both languages. Missing translations fall back to English.
package i18n

import (
	"fmt"
	"io"
	"strings"

	"golang.org/x/text/feature/plural"
	"golang.org/x/text/language"
)

// Lang is an output language
type Lang string

// supported languages; English is the default and the source of every key
const (
	EN Lang = "en"
	PL Lang = "pl"
)

// Langs lists the supported languages
var Langs = []Lang{EN, PL}

var current = EN

// Parse accepts en or pl in any case
func Parse(s string) (Lang, error) {
	l := Lang(strings.ToLower(strings.TrimSpace(s)))
	for _, known := range Langs {
		if l == known {
			return l, nil
		}
	}
	return EN, fmt.Errorf("unsupported language %q: use en or pl", s)
}

// Resolve picks the language: the --lang flag, else AGA_LANG, else the
// books config, else English. An invalid flag or environment value is an
// error; an invalid config value only gives a warning and English, so the
// config can always be repaired with aga config language.
func Resolve(flag, env, config string) (Lang, string, error) {
	if flag != "" {
		l, err := Parse(flag)
		if err != nil {
			return EN, "", fmt.Errorf("--lang: %w", err)
		}
		return l, "", nil
	}
	if env != "" {
		l, err := Parse(env)
		if err != nil {
			return EN, "", fmt.Errorf("AGA_LANG: %w", err)
		}
		return l, "", nil
	}
	if config != "" {
		l, err := Parse(config)
		if err != nil {
			return EN, fmt.Sprintf("ignoring language in the books config: %v", err), nil
		}
		return l, "", nil
	}
	return EN, "", nil
}

// Set chooses the output language for the process
func Set(l Lang) { current = l }

// Current returns the output language
func Current() Lang { return current }

// T returns the translation of key without formatting it, for texts that may
// contain % (help texts)
func T(key string) string {
	if current != EN {
		if f, ok := lookup(key, 1); ok {
			return f
		}
	}
	return key
}

// Sprintf formats the translation of key
func Sprintf(key string, args ...any) string {
	return fmt.Sprintf(T(key), localizeArgs(args)...)
}

// Fprintf writes the formatted translation of key to w
func Fprintf(w io.Writer, key string, args ...any) (int, error) {
	return fmt.Fprintf(w, T(key), localizeArgs(args)...)
}

// Errorf returns an error with the formatted translation of key; %w wraps as
// with fmt.Errorf. Use it only for errors shown to the user, never for text
// that ends up in a file (see Msg and Error).
func Errorf(key string, args ...any) error {
	return fmt.Errorf(T(key), localizeArgs(args)...)
}

// N formats the plural form of key that fits n; args are the format
// arguments and usually include n
func N(key string, n int, args ...any) string {
	f := key
	if current != EN {
		if t, ok := lookup(key, n); ok {
			f = t
		}
	}
	return fmt.Sprintf(f, localizeArgs(args)...)
}

// pluralForm picks the Polish CLDR plural category of n
func pluralForm(n int) plural.Form {
	if n < 0 {
		n = -n
	}
	return plural.Cardinal.MatchPlural(language.Polish, n, 0, 0, 0, 0)
}
