package books

import (
	"bytes"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func summaryIn(t *testing.T, l i18n.Lang, in Inputs) string {
	t.Helper()
	setLang(t, l)
	var buf bytes.Buffer
	WriteSummary(&buf, Replay(in, nil, nil).Export(september))
	return buf.String()
}

var (
	spaces  = regexp.MustCompile(` {2,}`)
	amounts = regexp.MustCompile(`\d+\.\d{2}`)
)

// squash collapses runs of spaces, so content checks ignore column widths
func squash(s string) string { return spaces.ReplaceAllString(s, " ") }

// block returns the lines after the heading starting with prefix, up to the
// next blank line
func block(out, prefix string) []string {
	var lines []string
	in := false
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, prefix):
			in = true
		case in && line == "":
			return lines
		case in:
			lines = append(lines, line)
		}
	}
	return lines
}

func TestWriteSummary_Polish(t *testing.T) {
	out := squash(summaryIn(t, i18n.PL, testInputs(t)))
	for _, want := range []string{
		"2026-09 (otwarty)\n", "\nEWIDENCJA PRZYCHODÓW\n", "\nPPE 2026-09 (termin 2026-10-20)\n",
		" przychód 21014.50\n", " pełny ZUS, podstawa wymiaru składek 5652.00\n",
		" składki społeczne należne 1788.29 zapłacone 0.00\n", " Fundusz Pracy należne 138.47 zapłacone 0.00\n",
		" P_11 21015 P_12 21015 VAT do zapłaty 0\n", "\nVAT-UE 2026-09 część E (termin 2026-10-25)\n",
	} {
		assert.Contains(t, out, want)
	}
}

func TestWriteSummary_ColumnsAlignInEveryLanguage(t *testing.T) {
	for _, l := range i18n.Langs {
		out := summaryIn(t, l, testInputs(t))
		ppe := block(out, "PPE ")
		require.NotEmpty(t, ppe, l)
		for _, line := range ppe {
			assert.Equal(t, utf8.RuneCountInString(ppe[0]), utf8.RuneCountInString(line), "%s PPE line %q", l, line)
		}
		dra := block(out, "ZUS DRA ")
		require.GreaterOrEqual(t, len(dra), 4, l)
		// where the paid amount (the second amount on the line) ends
		paid := func(line string) int {
			loc := amounts.FindAllStringIndex(line, 2)
			return utf8.RuneCountInString(line[:loc[1][1]])
		}
		for _, line := range dra[1:4] {
			assert.Equal(t, paid(dra[1]), paid(line), "%s DRA line %q", l, line)
		}
	}
}

func TestNextSteps_Translated(t *testing.T) {
	setLang(t, i18n.PL)
	steps := Replay(testInputs(t), nil, nil).NextSteps(mustDate("2026-10-05"), NextOptions{})
	require.NotEmpty(t, steps)
	assert.Equal(t, []string{"Zapisuj wpłaty, gdy przychodzą", "Zapłać ZUS za 2026-09 i zapisz wpłatę", "Rozlicz 2026-09 i zamknij go"}, titles(steps))
	assert.Equal(t, "aga books pay FV/2026/09/001 --date RRRR-MM-DD --amount 5000.00", steps[0].Commands[0], "placeholders in the output language")
}

func TestZUSOptions_Translated(t *testing.T) {
	l := statusLedger(t, noZUSSettingsJSON, month("2026-02"), month("2026-07"),
		zusRecord("2026-02", ZUSStartRelief, `"business_start":"2026-02-16"`))
	setLang(t, i18n.PL)
	full := options(l, "2026-07")[ZUSFull]
	assert.Equal(t, "after ulga na start from 2026-02: ulga na start runs until 2026-08-31, so the next status starts in 2026-09", full.Reason, "JSON stays English")
	assert.Equal(t, "po statusie ulga na start od 2026-02: ulga na start trwa do 2026-08-31, więc następny status zaczyna się w 2026-09", full.ReasonText())
}

func TestNegativeRateRevenue_Translated(t *testing.T) {
	l := rateLedger(map[string]string{"0.12": "1000.00", "0.085": "-50.00"})
	l.checkRateRevenue()
	require.Len(t, l.Problems, 1)
	setLang(t, i18n.PL)
	assert.Contains(t, ProblemText(l.Problems[0]), "przychód według stawki 8.5% wynosi -50.00 w roku z kilkoma stawkami ryczałtu")
	assert.Contains(t, ProblemText(l.Problems[0]), "zapytaj księgowego")
}
