package cmd

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/testenv"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// suggestedCommands are the books, invoice and ksef commands aga next can
// print, taken from the source with sample values for the format verbs; a verb
// glued to a word adds optional flags, such as "init%s", and is left out
func suggestedCommands(t *testing.T) []string {
	t.Helper()
	literal := regexp.MustCompile("[\"`](aga (?:books|invoice|ksef) [^\"`]*)[\"`]")
	glued := regexp.MustCompile(`([a-z])%s`)
	verb := regexp.MustCompile(`%[sd]`)
	var out []string
	for _, f := range []string{"next.go", "next_ksef.go", "invoice_guards.go", "../internal/books/next.go", "../internal/invoices/state.go"} {
		src, err := os.ReadFile(f)
		require.NoError(t, err)
		for _, m := range literal.FindAllStringSubmatch(string(src), -1) {
			c := glued.ReplaceAllString(strings.ReplaceAll(m[1], `\"`, `"`), "$1")
			out = append(out, verb.ReplaceAllString(c, "X"))
		}
	}
	require.Greater(t, len(out), 15, "commands found")
	return out
}

func TestExplainArgs_EveryArgumentIsExplained(t *testing.T) {
	for _, c := range suggestedCommands(t) {
		_, unknown := explainArgs([]string{c})
		assert.Empty(t, unknown, c)
	}
}

func TestExplainArgs(t *testing.T) {
	args, unknown := explainArgs([]string{
		"aga books pay FV/2026/09/001 --date YYYY-MM-DD --amount 5000.00",
		"aga books pay FV/2026/09/002 --date YYYY-MM-DD --amount 10.00",
		"aga books zus-paid --date 2026-10-20 --for 2026-09 --social 1.00 --labour-fund 0.00 --health 2.00",
		"aga books period show 2026-09 --json   # for a transformer",
	})
	require.Empty(t, unknown)
	var names []string
	for _, a := range args {
		names = append(names, a.Name)
	}
	assert.Equal(t, []string{"<invoice>", "--date", "--amount", "--for", "--social", "--labour-fund", "--health", "<YYYY-MM>", "--json"}, names,
		"each argument once, in order; flag values and comments are not arguments")
	assert.Equal(t, "date of the payment (YYYY-MM-DD): when the money arrived on your account, or when you paid a purchase", args[1].Help, "the first command's meaning of --date")

	args, _ = explainArgs([]string{`aga books correct <invoice> --period YYYY-MM --target original --reason "<why it changed>"`})
	assert.Equal(t, "<invoice>", args[0].Name)
	assert.Len(t, args, 4)
	args, _ = explainArgs([]string{"aga books import --yes invoice.json"})
	require.Len(t, args, 2)
	assert.Equal(t, "<invoice.json>", args[1].Name, "--yes takes no value")
	args, _ = explainArgs([]string{"aga books zus-paid --as-expected --date 2026-10-20 --for 2026-09"})
	require.Len(t, args, 3)
	assert.Equal(t, "--date", args[1].Name, "--as-expected takes no value")
	assert.Contains(t, args[0].Help, "record the rest of the expected DRA")
}

func TestExplainArgs_InvoiceCommands(t *testing.T) {
	args, unknown := explainArgs([]string{
		"aga invoice issue FV/2026/10/001",
		"aga invoice new --replace FV/2026/10/002",
		`aga invoice skip biuro--FV-0412-09-2026 --reason "…"`,
		"aga books correct FV/2026/09/001 --period 2026-09 --target current --reason x",
	})
	require.Empty(t, unknown)
	got := map[string]string{}
	var names []string
	for _, a := range args {
		names = append(names, a.Name)
		got[a.Name] = a.Help
	}
	assert.Equal(t, []string{"<number>", "--replace", "<number|id>", "--reason", "<invoice>", "--period", "--target"}, names,
		"--reason is explained once, the first time")
	assert.Equal(t, "number of the invoice to send, as invoice new printed it (e.g. FV/2026/10/001)", got["<number>"])
	assert.Equal(t, "why it stays out of the books, in your words; kept in its record", got["--reason"],
		"invoice skip's reason, not the books one that goes into the git log")

	_, unknown = explainArgs([]string{"aga fa xml draft.json", "aga version"})
	assert.Empty(t, unknown, "other groups are not explained")
}

func TestNext_ExplainsArguments(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	withLanguage(t)

	out := runNext(t)
	assert.Contains(t, out, "   Arguments:\n")
	assert.Contains(t, out, "     --nip                 your NIP, 10 digits; must match the seller NIP on your invoices\n")
	assert.Contains(t, out, "     --preferential-since  first full month of preferencyjny ZUS")
	assert.Contains(t, out, "     --lang                language of the books, saved in config.json: pl (Polish, the default) or en (English); aga config language changes it later")

	i18n.Set(i18n.PL)
	out = runNext(t)
	assert.Contains(t, out, "   Argumenty:\n")
	assert.Contains(t, out, "     --nip                 Twój NIP")
	assert.NotContains(t, out, "--lang", "Polish is the default of books init")
}

// zus-holiday's arguments: the month, its own --sickness (a value, not books
// init's switch), --cancel as a switch
func TestExplainArgs_ZUSHoliday(t *testing.T) {
	args, unknown := explainArgs([]string{
		"aga books zus-holiday 2026-10 --sickness exempt",
		`aga books zus-holiday 2026-10 --cancel --reason "ZUS refused the RWS"`,
	})
	require.Empty(t, unknown)
	var names []string
	got := map[string]string{}
	for _, a := range args {
		names = append(names, a.Name)
		got[a.Name] = a.Help
	}
	assert.Equal(t, []string{"<YYYY-MM>", "--sickness", "--cancel", "--reason"}, names, "exempt is --sickness's value, not a second month")
	assert.Equal(t, "ZUS's answer on chorobowe: exempt when the grant exempts it, due when it leaves it to pay", got["--sickness"])
	assert.NotContains(t, got["--sickness"], "voluntary sickness insurance", "not books init's --sickness")

	args, _ = explainArgs([]string{"aga books init --sickness 2026-01"})
	assert.Equal(t, "--sickness", args[0].Name, "books init's --sickness takes no value")

	assert.False(t, isSwitch("zus-holiday", "--sickness"))
	assert.True(t, isSwitch("init", "--sickness"))
	assert.True(t, isSwitch("zus-holiday", "--cancel"))
	assert.False(t, isSwitch("zus-holiday", "--reason"))
}
