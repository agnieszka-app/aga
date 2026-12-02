package i18n

import "golang.org/x/text/feature/plural"

// Plural is a translation that depends on a count, by CLDR category. Polish
// uses one, few and many; other covers fractions.
type Plural struct {
	One, Few, Many, Other string
}

// catalog maps an English key to its translation: a string or a Plural
type catalog map[string]any

// lookup returns the Polish translation of key for count n; English needs
// none, its keys are the text
func lookup(key string, n int) (string, bool) {
	entry, ok := pl[key]
	if !ok {
		return "", false
	}
	switch e := entry.(type) {
	case string:
		return e, true
	case Plural:
		var f string
		switch pluralForm(n) {
		case plural.One:
			f = e.One
		case plural.Few:
			f = e.Few
		case plural.Many:
			f = e.Many
		default:
			f = e.Other
		}
		if f == "" {
			f = e.Other
		}
		return f, f != ""
	}
	return "", false
}
