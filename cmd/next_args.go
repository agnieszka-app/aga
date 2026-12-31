package cmd

import (
	"strings"

	"github.com/agnieszka-app/aga/internal/i18n"
)

// subcommands of aga books that take a second word
var twoWordSubcommands = map[string]bool{"period": true}

// positionalArgs names the positional arguments of each books subcommand,
// and of each invoice and ksef subcommand by its group, in order, as shown in
// the explanations
var positionalArgs = map[string][]string{
	"import":          {"<invoice.json>"},
	"import-purchase": {"<purchase.json>"},
	"pay":             {"<invoice>"},
	"buyer-status":    {"<invoice>"},
	"set-ksef":        {"<invoice>", "<KSeF number>"},
	"set-rate":        {"<invoice>"},
	"correct":         {"<invoice>"},
	"period show":     {"<YYYY-MM>"},
	"period close":    {"<YYYY-MM>"},
	"period amend":    {"<YYYY-MM>"},
	"vat-refund":      {"<YYYY-MM>"},
	"health-mode":     {"<YYYY>"},
	"health-declared": {"<YYYY>", "<amount>"},
	"params":          {"<YYYY>"},
	"jpk-ewp":         {"<YYYY>"},
	"jpk-v7m":         {"<YYYY-MM>"},
	"jpk-v7k":         {"<YYYY-MM>"},
	"vat-ue":          {"<YYYY-MM>"},
	"vat-9m":          {"<YYYY-MM>"},
	"zus-dra":         {"<YYYY-MM>"},
	"zus-holiday":     {"<YYYY-MM>"},
	"invoice issue":   {"<number>"},
	"invoice correct": {"<number>"},
	"invoice book":    {"<number|id>"},
	"invoice skip":    {"<number|id>"},
}

// argHelp explains each argument, by "subcommand arg" first and by the
// argument alone as a fallback; invoice and ksef subcommands carry their group
// ("invoice new --replace"). The texts are catalog keys.
var argHelp = map[string]string{
	// positional
	"import <invoice.json>":           explain("invoice JSON in the sale-invoice/v1 format, kept outside the books; - reads stdin"),
	"import-purchase <purchase.json>": explain("purchase JSON in the purchase-invoice/v1 (from abroad) or domestic-purchase/v1 (Polish) format, kept outside the books; - reads stdin"),
	"<invoice>":                       explain("invoice number, as printed on the invoice (e.g. FV/2026/09/001)"),
	"set-ksef <KSeF number>":          explain("number KSeF gave the invoice when you issued it there"),
	"<YYYY-MM>":                       explain("the month"),

	// books init
	"init --books-dir":      explain("directory for the new books, new or empty; later commands find it the same way: cd into it or set AGA_BOOKS_DIR"),
	"--books-dir":           explain("the books directory; without it aga uses AGA_BOOKS_DIR, else the current directory"),
	"--nip":                 explain("your NIP, 10 digits; must match the seller NIP on your invoices"),
	"--start":               explain("first month the books cover (YYYY-MM); earlier months stay with your previous bookkeeping"),
	"init --zus-type":       explain("your ZUS status from the first month: full (pełny ZUS), preferential (preferencyjny ZUS), start-relief (ulga na start) or small-plus (Mały ZUS Plus)"),
	"--sickness":            explain("you pay voluntary sickness insurance (chorobowe); leave it out if not"),
	"--business-start":      explain("date the business started (YYYY-MM-DD), on its first ZUS status; ulga na start runs 6 full months from it"),
	"init --business-start": explain("date the business started (YYYY-MM-DD); the books start in its month, or at --start when that is later; ulga na start runs 6 full months from it"),
	"--register-last-lp":    explain("mid-year start: last register lp (liczba porządkowa) used this year before --start"),
	"--ytd-revenue":         explain("mid-year start: register revenue this year before --start, in PLN"),
	"--pit-carry":           explain("mid-year start: PPE deductions not used yet, carried into --start, in PLN"),
	"init --lang":           explain("language of the books, saved in config.json: pl (Polish, the default) or en (English); aga config language changes it later"),
	"--preferential-since":  explain("first full month of preferencyjny ZUS, if it began before the books (YYYY-MM; for a start on the 16th, the next month); aga counts the 24 months from it"),
	"--vat-carry-in":        explain("mid-year start: VAT surplus your earlier bookkeeping carried into --start (its P_62), in whole PLN"),

	// books zus-status
	"zus-status --from": explain("first month of the new ZUS status (YYYY-MM); it applies until the next one"),
	"zus-status --type": explain("the new ZUS status: full (pełny ZUS), preferential (preferencyjny ZUS), start-relief (ulga na start) or small-plus (Mały ZUS Plus)"),

	"zus-check --from":            explain("the month the new status would start (YYYY-MM)"),
	"zus-check --type":            explain("the ZUS status to check: full, preferential, small-plus or start-relief"),
	"zus-status --business-start": explain("date the business started (YYYY-MM-DD), in the first month of the status; ulga na start runs 6 full months from it"),
	"zus-status --revenue":        explain("small-plus: last year's whole revenue (przychód), in PLN, which these books do not hold; aga computes the income from it"),
	"zus-status --days":           explain("small-plus: how many days of last year the business ran, 365 for a whole year"),

	// books import
	"--ksef-number": explain("number KSeF gave the invoice; leave it out if you get it later (books set-ksef)"),
	"--rate":        explain("ryczałt rate in percent (17, 15, 14, 12.5, 12, 10, 8.5, 5.5 or 3); by default the settings rate_rules and ryczalt_rate decide"),
	"--as-expected": explain("record the rest of the expected DRA (all of it when nothing is recorded yet); the amounts are written into the payment"),
	"--yes":         explain("import without asking; the summary of the invoice is printed first"),
	"--item-rate":   explain("ryczałt rate of one invoice item as N=RATE, items numbered from 1, e.g. 2=8.5"),

	// books set-rate
	"set-rate --item": explain("number of the item to change, from 1; without it every item changes"),

	// books pay
	"pay --date":    explain("date of the payment (YYYY-MM-DD): when the money arrived on your account, or when you paid a purchase"),
	"--purchase":    explain("the number is a purchase; needed only when a sale invoice has the same number"),
	"pay --amount":  explain("amount paid, in the document currency (gross for a Polish purchase); a part payment is fine"),
	"pay --vat-pln": explain("the VAT in PLN paid for a Polish invoice in another currency, up to what is still unpaid; a part payment is fine"),

	// books zus-paid
	"zus-paid --date": explain("date you paid ZUS (YYYY-MM-DD); the deduction counts in this month's PPE"),
	"--for":           explain("month the contributions are for (YYYY-MM), as on the DRA"),
	"--social":        explain("social contributions paid (składki społeczne), without Fundusz Pracy"),
	"--labour-fund":   explain("Fundusz Pracy paid"),
	"--health":        explain("health contribution paid (składka zdrowotna)"),

	// books health-mode
	"<YYYY>":                   explain("the year"),
	"health-declared <YYYY>":   explain("the year before the books start"),
	"health-declared <amount>": explain("the health contributions declared for the whole year, in PLN: the April DRA's block XII field 25, or the sum of the year's monthly DRAs"),
	"--check":                  explain("build and validate the file without recording it in the books"),
	"jpk-ewp --output":         explain("also write a copy of the file there"),
	"jpk-ewp --validate":       explain("check the file against the official JPK_EWP(4) schema with xmllint; the file is kept in the books and committed: run it when you send the file"),
	"jpk-v7m --validate":       explain("check the file against the official JPK_V7M(3) schema with xmllint; the file is kept in the books and committed: upload it in Klient JPK WEB, then close or amend the month, which records it as filed"),
	"jpk-v7m --replace":        explain("replace the file written before, which you did not file, with one that says what the books say now"),
	"jpk-v7m --filed":          explain("record the file written before as filed, when you filed it"),
	"jpk-v7k --validate":       explain("check the file against the official JPK_V7K(3) schema with xmllint; the file is kept in the books and committed: upload it in Klient JPK WEB, then close or amend the month, which records it as filed"),
	"jpk-v7k --replace":        explain("replace the file written before, which you did not file, with one that says what the books say now, or a JPK_V7M of the month never filed"),
	"jpk-v7k --filed":          explain("record the file written before as filed, when you filed it"),
	"vat-ue --validate":        explain("check the file against the official VAT-UE(5) or VAT-UEK(5) schema with xmllint; the file is kept in the books and committed: upload it in the e-Deklaracje XML tool and sign it there, then close or amend the month, which records it as filed"),
	"vat-ue --replace":         explain("replace the file written before, which you did not file, with one that says what the books say now, or remove it when nothing is left to file"),
	"vat-ue --filed":           explain("record the file written before as filed, when you filed it"),
	"vat-ue --hand-filed":      explain("what you filed by hand for a month whose closed figures list a buyer at 0 PLN: all (the rows, those at 0 included), nonzero (the rows without those at 0) or none (no VAT-UE)"),
	"vat-9m --validate":        explain("check the file against the official VAT-9M(11) schema with xmllint; the file is kept in the books and committed: upload it in the e-Deklaracje XML tool and sign it there, pay its VAT (P_18), then close or amend the month, which records it as filed"),
	"vat-9m --replace":         explain("replace the file written before, which you did not file, with one that says what the books say now, or remove it when nothing is left to file"),
	"vat-9m --filed":           explain("record the file written before as filed, when you filed it"),
	"zus-dra --validate":       explain("check the file against the official KEDU 5.7 schema with xmllint; the file is kept in the books and committed: import it in eZUS (ePłatnik → Dokumenty ubezpieczeniowe → Import KEDU), sign it there and send it, then close or amend the month, which records it as filed"),
	"zus-dra --replace":        explain("replace the file written before, which you did not file, with one that says what the books say now, or remove it when nothing is left to correct"),
	"zus-dra --filed":          explain("record the file written before as filed, when you filed it"),
	"zus-dra --html":           explain("show the month's DRA as its form in HTML, recording nothing; what the settings lack is a warning, not a refusal"),
	"zus-dra --compare":        explain("another program's KEDU file of the month, an export from ePłatnik for one: every field that differs is marked on the page with its value, and each document is summed up in the terminal"),
	"zus-dra --check":          explain("build and validate the file without recording it in the books; what the zus or jpk block lacks is a warning"),
	"zus-dra --identifier":     explain("the identifier of the korekta, 02 to 39: the next number after the last DRA you sent for the month, which aga cannot know when you filed it outside aga"),
	"health-mode --mode":       explain("current-year: by this year's revenue, month by month; previous-year: by last year's revenue for the whole year"),

	// books zus-holiday
	"zus-holiday --sickness": explain("ZUS's answer on chorobowe: exempt when the grant exempts it, due when it leaves it to pay"),
	"zus-holiday --cancel":   explain("remove aga's record of the RWS or of the holiday, when ZUS refused or withdrew it"),

	// books params
	"--minimum-wage":          explain("the minimum wage of the year, in PLN: the Rada Ministrów regulation in Dziennik Ustaw, published by 15 September of the year before"),
	"--forecast-average-wage": explain("the forecast average wage of the year, in PLN: the budget act; ZUS announces it with the year's contributions"),
	"--q4-average-wage":       explain("the average wage in the enterprise sector including profit payouts in Q4 of the year before, in PLN: the Prezes GUS notice of about 20 January"),

	// books vat-refund
	"vat-refund --amount": explain("surplus to refund (P_54), in whole PLN, at most the month's surplus (P_53)"),
	"--days":              explain("refund term: 40 or 180 days (60 or 180 before 2026-02)"),

	// books period show
	"--json": explain("print the period/v1 JSON instead of the summary"),

	// books correct
	"--period": explain("closed month the changed invoice belongs to (YYYY-MM)"),
	"--target": explain("original: correct that month (korekta); current: carry the difference into the open month"),
	"--reason": explain("why, in your words; it goes into the git log"),

	// invoice
	"invoice issue <number>":         explain("number of the invoice to send, as invoice new printed it (e.g. FV/2026/10/001)"),
	"<number|id>":                    explain("the invoice: a sale's number, or a purchase's id, as invoice list shows them"),
	"invoice setup --from":           explain("an FA(3) XML of an invoice you issued earlier (from KSeF or inFakt): the profile and the first client come from it"),
	"invoice new --client":           explain("id of the client, as invoice client list shows it; the draft starts from its items"),
	"invoice new --replace":          explain("number of the draft, or of the invoice KSeF rejected, to make again"),
	"invoice correct --replace":      explain("number of the correction draft, or of the correction KSeF rejected, to make again"),
	"invoice correct --reason":       explain("why the invoice is corrected, printed on the correction"),
	"invoice skip --reason":          explain("why it stays out of the books, in your words; kept in its record"),
	"invoice profile --currency":     explain("the currency of the invoices the account is for: PLN for Polish clients"),
	"invoice profile --bank-account": explain("the account (NRB) the invoices in that currency are paid to; a Polish buyer checks that it is on your entry in the MF white list"),

	// ksef config
	"ksef config --token":             explain("a KSeF token generated in the KSeF taxpayer application, with the permissions to issue and read invoices (only to read them, with --read-only)"),
	"ksef config --cert":              explain("the KSeF certificate file (.crt), requested in the KSeF taxpayer application (MCU), kept outside the books"),
	"ksef config --key":               explain("the certificate's private key file (.key), kept outside the books"),
	"ksef config --key-password-file": explain("a file whose first line is the key's password, kept outside the books"),
	"ksef config --env":               explain("the KSeF environment: prod for real invoices; test and demo only for trial books"),
	"ksef config --auth":              explain("how aga logs in to KSeF: token or certificate"),
	"ksef config --read-only":         explain("access that only reads KSeF, while another program issues your invoices: aga drafts and sends nothing, and a token with only the permission to read invoices is enough"),
}

// explain marks an argument explanation as a catalog key, so the catalog test
// finds it
func explain(s string) string { return s }

// argExplanation is one argument of a suggested command and what it means
type argExplanation struct {
	Name, Help string
}

// explainArgs explains every argument of the given aga commands, each once,
// in the order they first appear; unknown lists arguments without an
// explanation (a test keeps it empty)
func explainArgs(commands []string) (out []argExplanation, unknown []string) {
	seen := map[string]bool{}
	add := func(sub, name string) {
		if seen[name] {
			return
		}
		seen[name] = true
		help, ok := argHelp[sub+" "+name]
		if !ok {
			help, ok = argHelp[name]
		}
		if !ok {
			unknown = append(unknown, sub+" "+name)
			return
		}
		display := name
		if strings.HasPrefix(name, "<") {
			display = i18n.T(name) // a placeholder, shown in the output language
		}
		out = append(out, argExplanation{Name: display, Help: i18n.T(help)})
	}

	for _, c := range commands {
		words := splitCommand(c)
		if len(words) < 3 || words[0] != "aga" {
			continue
		}
		sub, rest := words[2], words[3:]
		switch words[1] {
		case "books":
			if twoWordSubcommands[sub] && len(rest) > 0 {
				sub, rest = sub+" "+rest[0], rest[1:]
			}
		case "invoice", "ksef":
			sub = words[1] + " " + sub
		default:
			continue
		}
		pos := 0
		for i := 0; i < len(rest); i++ {
			w := rest[i]
			if strings.HasPrefix(w, "--") {
				add(sub, w)
				continue
			}
			// a value right after a flag belongs to the flag
			if i > 0 && strings.HasPrefix(rest[i-1], "--") && !isSwitch(sub, rest[i-1]) {
				continue
			}
			if names := positionalArgs[sub]; pos < len(names) {
				add(sub, names[pos])
			}
			pos++
		}
	}
	return out, unknown
}

// isSwitch reports whether a flag of subcommand sub takes no value; --sickness
// is a switch except after zus-holiday, where it takes ZUS's answer
func isSwitch(sub, flag string) bool {
	switch flag {
	case "--sickness":
		return sub != "zus-holiday"
	case "--json", "--yes", "--as-expected", "--cancel":
		return true
	}
	return false
}

// spanKind is what a piece of a suggested command line is
type spanKind int

const (
	spanWord      spanKind = iota
	spanSpace              // a run of spaces between words
	spanSeparator          // && or ; between two commands
	spanComment            // a # starting a word, to the end of the line
)

// span is a piece of a command line, its text exactly as it is there
type span struct {
	kind spanKind
	text string
}

// scanCommand splits a suggested command line into spans that cover it
// exactly, in one walk: words keep quoted strings ('…', "…") and <…>
// placeholders whole; outside them a space ends a word, && and ; separate
// commands, and a # starting a word begins a comment; a backslash outside
// single quotes keeps the byte after it in the word, as in the POSIX way of
// writing a single quote inside a quoted path (close, backslash, quote, open)
func scanCommand(c string) []span { return scanSpans(c, false) }

// scanSpans is scanCommand, or with prose a scan of a sentence that holds a
// command: a # is then text ("Studio #1"), and a quote opens only at the
// start of a word, so an apostrophe (ZUS's, don't) stays text
func scanSpans(c string, prose bool) []span {
	var spans []span
	start, inWord := 0, false
	quote, depth := byte(0), 0
	endWord := func(end int) {
		if inWord {
			spans = append(spans, span{spanWord, c[start:end]})
			inWord = false
		}
	}
	for i := 0; i < len(c); i++ {
		ch := c[i]
		switch {
		case quote != 0:
			if ch == '\\' && quote == '"' {
				i++
			} else if ch == quote {
				quote = 0
			}
			continue
		case depth > 0:
			if ch == '<' {
				depth++
			} else if ch == '>' {
				depth--
			}
			continue
		}
		switch {
		case ch == ' ':
			endWord(i)
			end := i
			for end < len(c) && c[end] == ' ' {
				end++
			}
			spans = append(spans, span{spanSpace, c[i:end]})
			i = end - 1
		case ch == '#' && !inWord && !prose:
			return append(spans, span{spanComment, c[i:]})
		case ch == ';':
			endWord(i)
			spans = append(spans, span{spanSeparator, ";"})
		case ch == '&' && !inWord && i+1 < len(c) && c[i+1] == '&':
			spans = append(spans, span{spanSeparator, "&&"})
			i++
		default:
			first := !inWord
			if first {
				start, inWord = i, true
			}
			switch ch {
			case '\'', '"':
				if first || !prose {
					quote = ch
				}
			case '<':
				depth = 1
			case '\\':
				i++
			}
		}
	}
	endWord(len(c))
	return spans
}

// splitCommand returns the words of a command line before its comment,
// keeping <...> placeholders and quoted strings whole; separators are left
// out
func splitCommand(c string) []string {
	var words []string
	for _, s := range scanCommand(c) {
		if s.kind == spanWord {
			words = append(words, s.text)
		}
	}
	return words
}
