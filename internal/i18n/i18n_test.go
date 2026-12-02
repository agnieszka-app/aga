package i18n

import (
	"bytes"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// withLang sets the language for one test
func withLang(t *testing.T, l Lang) {
	t.Helper()
	old := current
	Set(l)
	t.Cleanup(func() { Set(old) })
}

// withEntries adds catalog entries for one test
func withEntries(t *testing.T, entries catalog) {
	t.Helper()
	for k, v := range entries {
		old, had := pl[k]
		pl[k] = v
		t.Cleanup(func() {
			if had {
				pl[k] = old
			} else {
				delete(pl, k)
			}
		})
	}
}

func TestParse(t *testing.T) {
	for in, want := range map[string]Lang{"en": EN, "PL": PL, " pl ": PL} {
		got, err := Parse(in)
		require.NoError(t, err, in)
		assert.Equal(t, want, got)
	}
	_, err := Parse("pl_PL")
	assert.EqualError(t, err, `unsupported language "pl_PL": use en or pl`)
}

func TestResolve(t *testing.T) {
	tests := []struct {
		name, flag, env, config string
		want                    Lang
		warning, err            string
	}{
		{"default", "", "", "", EN, "", ""},
		{"config", "", "", "pl", PL, "", ""},
		{"env over config", "", "en", "pl", EN, "", ""},
		{"flag over env", "pl", "en", "en", PL, "", ""},
		{"ru is refused", "ru", "", "", EN, "", `--lang: unsupported language "ru": use en or pl`},
		{"bad flag", "de", "", "", EN, "", `--lang: unsupported language "de": use en or pl`},
		{"bad env", "", "de", "", EN, "", `AGA_LANG: unsupported language "de": use en or pl`},
		{"bad config only warns", "", "", "de", EN, `ignoring language in the books config: unsupported language "de": use en or pl`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, warning, err := Resolve(tt.flag, tt.env, tt.config)
			if tt.err != "" {
				assert.EqualError(t, err, tt.err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
			assert.Equal(t, tt.warning, warning)
		})
	}
}

func TestTranslate(t *testing.T) {
	withEntries(t, catalog{"no entries\n": "brak wpisów\n", "VAT rate 23%": "stawka VAT 23%"})

	withLang(t, EN)
	assert.Equal(t, "no entries\n", Sprintf("no entries\n"))

	withLang(t, PL)
	assert.Equal(t, "brak wpisów\n", Sprintf("no entries\n"))
	assert.Equal(t, "missing key\n", Sprintf("missing key\n"), "falls back to English")
	assert.Equal(t, "stawka VAT 23%", T("VAT rate 23%"), "T does not format")

	var buf bytes.Buffer
	_, err := Fprintf(&buf, "no entries\n")
	require.NoError(t, err)
	assert.Equal(t, "brak wpisów\n", buf.String())
}

func TestNumbersUnchanged(t *testing.T) {
	key := "year %d, amount %.2f, lp %3d"
	withEntries(t, catalog{key: "rok %d, kwota %.2f, lp %3d"})
	for l, want := range map[Lang]string{
		EN: "year 2026, amount 1234.50, lp   7",
		PL: "rok 2026, kwota 1234.50, lp   7",
	} {
		withLang(t, l)
		assert.Equal(t, want, Sprintf(key, 2026, 1234.5, 7), l)
	}
}

func TestPlural(t *testing.T) {
	key := "%d problem(s)"
	withEntries(t, catalog{key: Plural{One: "%d problem", Few: "%d problemy", Many: "%d problemów", Other: "%d problemu"}})

	want := map[Lang]map[int]string{
		PL: {1: "1 problem", 2: "2 problemy", 5: "5 problemów", 12: "12 problemów", 21: "21 problemów", 22: "22 problemy", 1001: "1001 problemów"},
		EN: {1: "1 problem(s)", 5: "5 problem(s)"},
	}
	for l, cases := range want {
		withLang(t, l)
		for n, s := range cases {
			assert.Equal(t, s, N(key, n, n), "%s %d", l, n)
		}
	}
}

func TestErrorf(t *testing.T) {
	base := errors.New("disk full")
	withEntries(t, catalog{"save %s: %w": "zapis %s: %w"})
	withLang(t, PL)

	err := Errorf("save %s: %w", "settings.json", base)
	assert.EqualError(t, err, "zapis settings.json: disk full")
	assert.ErrorIs(t, err, base, "%w still wraps")
}

func TestMsgAndError(t *testing.T) {
	withEntries(t, catalog{
		"ulga na start runs until %s": "ulga na start trwa do %s",
		"after %s from %s: %v":        "po %s od %s: %v",
		"invoice %s belongs at %s":    "faktura %s powinna być w %s",
		"cannot read %s":              "nie można odczytać %s",
		"save %s: %w":                 "zapis %s: %w",
	})
	inner := M("ulga na start runs until %s", "2026-08-31")
	outer := M("after %s from %s: %v", "start_relief", "2026-02", NewError("ulga na start runs until %s", "2026-08-31"))

	withLang(t, PL)
	assert.Equal(t, "ulga na start runs until 2026-08-31", inner.English(), "files stay English")
	assert.Equal(t, "ulga na start trwa do 2026-08-31", inner.String())
	assert.Equal(t, "after start_relief from 2026-02: ulga na start runs until 2026-08-31", outer.English())
	assert.Equal(t, "po start_relief od 2026-02: ulga na start trwa do 2026-08-31", outer.String(), "nested errors translate too")
	assert.Equal(t, "zapis: po start_relief od 2026-02: ulga na start trwa do 2026-08-31",
		Sprintf("zapis: %v", outer), "a Msg argument of Sprintf is translated")

	err := NewError("invoice %s belongs at %s", "FV/1", "inputs/sales/2026/FV-1.json")
	assert.EqualError(t, err, "invoice FV/1 belongs at inputs/sales/2026/FV-1.json")
	assert.Equal(t, "faktura FV/1 powinna być w inputs/sales/2026/FV-1.json", Localize(err))
	assert.Equal(t, "plain", Localize(errors.New("plain")))
	assert.Equal(t, "faktura FV/1 powinna być w inputs/sales/2026/FV-1.json", Localize(wrapper{err}), "behind a wrapper without text")
	assert.Equal(t, "ctx: invoice FV/1 belongs at inputs/sales/2026/FV-1.json", Localize(fmt.Errorf("ctx: %w", err)), "a wrapper with its own text stays as it is")

	base := errors.New("permission denied")
	wrapped := Wrap(base, "cannot read %s", "x.json")
	assert.ErrorIs(t, wrapped, base)
	assert.Equal(t, "nie można odczytać x.json", Localize(wrapped))
	sentinel := NewError("cannot read %s", "x")
	wrapped2 := Errorf("save %s: %w", "a", sentinel)
	assert.ErrorIs(t, wrapped2, sentinel, "an Error passed to %w still wraps")
	assert.Equal(t, "zapis a: nie można odczytać x", wrapped2.Error())
	assert.True(t, Msg{}.IsZero())
	assert.Equal(t, "100% done", Text("100% done").String(), "verbatim: no formatting")
	assert.Equal(t, "x: 100% done", M("x: %v", Text("100% done")).English())
	assert.Equal(t, "x", fmt.Sprint(M("x")))
}

// wrapper wraps an error without adding text, like cmd's runError
type wrapper struct{ err error }

func (w wrapper) Error() string { return w.err.Error() }
func (w wrapper) Unwrap() error { return w.err }
