package cmd

import (
	"context"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/testenv"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// numberedDraft is a file with the example draft under another number,
// issued on issue for the month of its services' end
func numberedDraft(t *testing.T, number, issue, from, to string) string {
	t.Helper()
	data := fixture(t, "../../../schemas/examples/invoice-draft.json")
	for _, r := range [][2]string{
		{`"number": "FV/2026/10/001"`, `"number": "` + number + `"`},
		{`"issue_date": "2026-10-31"`, `"issue_date": "` + issue + `"`},
		{`"from": "2026-10-01", "to": "2026-10-31"`, `"from": "` + from + `", "to": "` + to + `"`},
	} {
		require.Contains(t, data, r[0])
		data = strings.Replace(data, r[0], r[1], 1)
	}
	return writeTemp(t, "earlier.json", data)
}

// april is numberedDraft of an invoice issued on the last day of its month
func april(t *testing.T, number string) string {
	return numberedDraft(t, number, "2026-04-30", "2026-04-01", "2026-04-30")
}

// elsewhere stores a sale issued in another program, as invoice fetch does
func elsewhere(t *testing.T, r *repo.Repo, number, issue, end string, hour int) {
	t.Helper()
	xml := fixture(t, "real/infakt.xml")
	for _, s := range [][2]string{
		{"<tns:P_2>001/092026/1</tns:P_2>", "<tns:P_2>" + number + "</tns:P_2>"},
		{"<tns:P_1>2026-10-05</tns:P_1>", "<tns:P_1>" + issue + "</tns:P_1>"},
		{"<tns:P_6_Do>2026-09-30</tns:P_6_Do>", "<tns:P_6_Do>" + end + "</tns:P_6_Do>"},
	} {
		require.Contains(t, xml, s[0])
		xml = strings.Replace(xml, s[0], s[1], 1)
	}
	storeElsewhere(t, r, xml, hour)
}

// hint is what setup and client add say of the source's numbering
func hint(out string) string {
	if i := strings.Index(out, "\nInvoice "); i >= 0 {
		return out[i+1:]
	}
	return ""
}

func TestInvoiceSetup_NumberingHint(t *testing.T) {
	r := newTestBooks(t)
	out, _, err := runInvoiceSetup(t, r, "--from", april(t, "7/04/2026"))
	require.NoError(t, err)
	assert.Equal(t, `Invoice 7/04/2026 is numbered another way: aga would number it FV/2026/04/001.
To go on with its numbering, run one of these:
  aga invoice profile set --numbering "{n}/{mm}/{yyyy}"              # for every client without a numbering of its own
  aga invoice client set uab-example --numbering "{n}/{mm}/{yyyy}"   # for this client only
    {n}     7     the count, starting again every month
    {mm}    04    the month of issue
    {yyyy}  2026  the year of issue
If your numbers go on differently, use instead:
  --numbering "{n:year}/{mm}/{yyyy}"              # {n:year} the count, starting again every year
  --numbering "{n}/{mm:service}/{yyyy:service}"   # {mm:service} the month of the work (when the services end)
Every placeholder, with examples:
  aga invoice numbering

Invoice 7/04/2026 is not in these books, so aga does not count on from it. Before your first draft run aga invoice fetch, or give that draft its number with --number.

Corrections follow the numbering you set, as KOR/{n}/{mm}/{yyyy}.
`, hint(out))
	p, err := invoices.LoadProfile(r.FS())
	require.NoError(t, err)
	assert.Equal(t, invoices.DefaultNumbering, p.Numbering, "it is a suggestion only")

	// the client's command numbers that client's invoices only
	_, err = runClientSet(t, r, "uab-example", "--numbering", "{n}/{mm}/{yyyy}")
	require.NoError(t, err)
	next, err := runNumbering(t, r)
	require.NoError(t, err)
	assert.Contains(t, next, "FV/{yyyy}/{mm}/{nnn}: new clients\n")
	assert.Contains(t, next, "{n}/{mm}/{yyyy}: uab-example\n")
	_, err = runClientSet(t, r, "uab-example", "--numbering", "")
	require.NoError(t, err)

	// the profile's sets the numbering the source has for all
	_, err = runProfileSet(t, r, "--numbering", "{n}/{mm}/{yyyy}")
	require.NoError(t, err)
	p, err = invoices.LoadProfile(r.FS())
	require.NoError(t, err)
	pattern, err := invoices.ParsePattern(p.Numbering)
	require.NoError(t, err)
	assert.Equal(t, "8/04/2026", pattern.Next(books.NewDate(2026, 4, 30), books.NewMonth(2026, 4), []string{"7/04/2026"}))
}

func TestInvoiceSetup_NumberingHint_Cases(t *testing.T) {
	const placeholders = "\nYour next number, and the placeholders to number another way:\n  aga invoice numbering\n"
	tests := []struct {
		name, from     string
		args           []string
		contains, lack []string
	}{
		{"the default writes it", april(t, "FV/2026/04/001"), nil, []string{placeholders}, []string{"numbered another way", "is not in these books", "correction"}},
		{"the pattern given writes it", april(t, "7/04/2026"), []string{"--numbering", "{n}/{mm}/{yyyy}"}, []string{placeholders, "Corrections:   KOR/{n}/{mm}/{yyyy}\n"}, []string{"numbered another way", "is not in these books"}},
		{"the pattern given does not", april(t, "7/04/2026"), []string{"--numbering", "{yyyy}/{mm}/{n}"},
			[]string{"aga would number it 2026/04/1.", `aga invoice profile set --numbering "{n}/{mm}/{yyyy}"`}, []string{placeholders}},
		{"a count over the year goes on", april(t, "7/2026"), []string{"--numbering", "{n}/{yyyy}"}, []string{placeholders, "Invoice 7/2026 is not in these books"}, []string{"numbered another way"}},
		{"zeros it cannot tell", april(t, "12/2026"), nil, []string{`--numbering "{n}/{yyyy}"`, "The first invoice of January 2027 will be 1/2027.\n"}, []string{"use instead"}},
		{"no year", april(t, "A17"), nil, []string{"with placeholders, a year among them:\n  aga invoice profile set --numbering \"…\" ", "\n  aga invoice client set uab-example --numbering \"…\" ", "  aga invoice numbering\n"}, []string{"is not in these books", placeholders, "correction"}},
		{"unsafe in a shell", april(t, "$(id)/7/2026"), nil, []string{`--numbering "…"`}, []string{`--numbering "$`}},
		{"a control character", april(t, `7\u001b[31m/2026`), nil, []string{`Invoice "7\x1b[31m/2026" is numbered another way`, `--numbering "…"`}, []string{"\x1b"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, _, err := runInvoiceSetup(t, newTestBooks(t), append([]string{"--from", tt.from}, tt.args...)...)
			require.NoError(t, err)
			for _, s := range tt.contains {
				assert.Contains(t, out, s)
			}
			for _, s := range tt.lack {
				assert.NotContains(t, out, s)
			}
		})
	}
}

// the sales the books have from the other program settle what one number
// leaves open
func TestInvoiceSetup_NumberingHint_OtherSales(t *testing.T) {
	r := newTestBooks(t)
	elsewhere(t, r, "7/08/2026", "2026-09-02", "2026-08-31", 1)
	elsewhere(t, r, "8/09/2026", "2026-10-02", "2026-09-30", 2)
	out, _, err := runInvoiceSetup(t, r, "--from", numberedDraft(t, "8/09/2026", "2026-10-02", "2026-09-01", "2026-09-30"))
	require.NoError(t, err)
	assert.Equal(t, `Invoice 8/09/2026 is numbered another way: aga would number it FV/2026/10/001.
To go on with its numbering, run one of these:
  aga invoice profile set --numbering "{n:year}/{mm:service}/{yyyy:service}"              # for every client without a numbering of its own
  aga invoice client set uab-example --numbering "{n:year}/{mm:service}/{yyyy:service}"   # for this client only
    {n:year}        8     the count, starting again every year
    {mm:service}    09    the month of the work (when the services end)
    {yyyy:service}  2026  the year of the work (when the services end)
Every placeholder, with examples:
  aga invoice numbering

Corrections follow the numbering you set, as KOR/{n:year}/{mm}/{yyyy}.
`, hint(out), "no other reading, and the books hold the invoice")

	// the real inFakt number, with a fixed part, once another invoice has it too
	r = newTestBooks(t)
	out, _, err = runInvoiceSetup(t, r, "--from", infaktXML)
	require.NoError(t, err)
	assert.Contains(t, hint(out), `--numbering "…"`)
	r = newTestBooks(t)
	elsewhere(t, r, "002/082026/1", "2026-09-04", "2026-08-31", 1)
	out, _, err = runInvoiceSetup(t, r, "--from", infaktXML)
	require.NoError(t, err)
	assert.Contains(t, hint(out), `--numbering "`+infaktNumbering+`"`)
}

// the corrections the other program issued show how it numbers them
func TestInvoiceSetup_CorrectionHint(t *testing.T) {
	kor := func(r *repo.Repo, number string, hour int) {
		xml := strings.Replace(fixture(t, "correction-increase.xml"), "Agnieszka (aga) test", "Inny program", 1)
		old := "<P_2>" + fa3Value(t, xml, "Fa/P_2") + "</P_2>"
		require.Contains(t, xml, old)
		storeElsewhere(t, r, strings.Replace(xml, old, "<P_2>"+number+"</P_2>", 1), hour)
	}
	issue := fa3Value(t, fixture(t, "correction-increase.xml"), "Fa/P_1")
	year, month := issue[:4], issue[5:7]

	r := newTestBooks(t)
	kor(r, "3/K/"+year, 1)
	out, _, err := runInvoiceSetup(t, r, "--from", april(t, "FV/2026/04/001"))
	require.NoError(t, err)
	assert.Contains(t, out, "\nCorrection 3/K/"+year+" is numbered another way: aga would number it KOR/"+year+"/"+month+"/001.\n"+
		"To go on with its numbering:\n"+
		`  aga invoice profile set --correction-numbering "{n}/K/{yyyy}"              # for every client without a correction numbering of its own`+"\n"+
		`  aga invoice client set uab-example --correction-numbering "{n}/K/{yyyy}"   # for this client only`+"\n"+
		"    {n}     3     the count, starting again every year\n")
	assert.NotContains(t, out, "The next correction would be")

	r = newTestBooks(t)
	kor(r, "K17", 1)
	out, _, err = runInvoiceSetup(t, r, "--from", april(t, "FV/2026/04/001"))
	require.NoError(t, err)
	assert.Contains(t, out, `  aga invoice profile set --correction-numbering "…"              # for every client without a correction numbering of its own`)

	r = newTestBooks(t)
	kor(r, "KOR/"+year+"/"+month+"/001", 1)
	out, _, err = runInvoiceSetup(t, r, "--from", april(t, "7/04/2026"))
	require.NoError(t, err)
	assert.NotContains(t, out, "orrection-numbering", "aga's numbering is the one they have")
}

func TestInvoiceClientAdd_NumberingHint(t *testing.T) {
	r := setupBooks(t)
	add := func(id, from string, args ...string) string {
		t.Helper()
		out, err := runClientAdd(t, r, append([]string{"--from", from, "--id", id}, args...)...)
		require.NoError(t, err)
		return hint(out)
	}

	out := add("one", april(t, "7/04/2026"))
	assert.Contains(t, out, `  aga invoice client set one --numbering "{n}/{mm}/{yyyy}"   # for this client only`+"\n")
	assert.Contains(t, out, "aga invoice numbering\n")
	_, err := runClientSet(t, r, "one", "--numbering", "{n}/{mm}/{yyyy}")
	require.NoError(t, err)

	assert.Empty(t, add("two", april(t, "FV/2026/04/001")), "the profile's numbering writes it")
	assert.Empty(t, add("three", april(t, "7/04/2026"), "--numbering", "{n}/{mm}/{yyyy}"), "the client's writes it")
	assert.Contains(t, add("four", april(t, "7/04/2026"), "--numbering", "X/{yyyy}/{n}"), "aga invoice client set four --numbering")

	out, err = runClientAdd(t, r, "--name", "Flags UAB", "--vat-id", "LT111111111111", "--address-line1", "Gedimino pr. 1", "--address-line2", "Vilnius", "--item-name", "x", "--item-price", "1")
	require.NoError(t, err)
	assert.Empty(t, hint(out), "no earlier invoice")
}

// the profile's numbering is the one to change when none of the sales the
// other program issued has it and aga has issued nothing yet
func TestInvoiceClientAdd_NumberingHint_Profile(t *testing.T) {
	r := setupBooks(t)
	elsewhere(t, r, "6/03/2026", "2026-03-31", "2026-03-31", 1)
	out, err := runClientAdd(t, r, "--from", april(t, "1/04/2026"), "--id", "one")
	require.NoError(t, err)
	assert.Contains(t, hint(out), `  aga invoice profile set --numbering "{n}/{mm}/{yyyy}"   # for every client without a numbering of its own`+"\n")

	elsewhere(t, r, "FV/2026/03/001", "2026-03-31", "2026-03-31", 2)
	out, err = runClientAdd(t, r, "--from", april(t, "1/04/2026"), "--id", "two")
	require.NoError(t, err)
	assert.Contains(t, hint(out), "aga invoice client set two --numbering", "the profile's numbering is in use")
}

// a client added before the profile has no numbering to differ from
func TestInvoiceClientAdd_NumberingHint_NoProfile(t *testing.T) {
	out, err := runClientAdd(t, newTestBooks(t), "--from", april(t, "7/04/2026"), "--id", "one")
	require.NoError(t, err)
	assert.Empty(t, hint(out))
}

func runNumbering(t *testing.T, r *repo.Repo, args ...string) (string, error) {
	t.Helper()
	o := &invoiceNumberingOptions{}
	parseOpts(t, o, args...)
	if err := o.parse(); err != nil {
		return "", err
	}
	s, out, _ := testStreams("")
	err := o.run(r, s)
	return out.String(), err
}

func headCommit(t *testing.T, r *repo.Repo) string {
	t.Helper()
	head, err := r.HeadCommit(context.Background())
	require.NoError(t, err)
	return head
}

// nextOf is the part of the output before the placeholders
func nextOf(out string) string {
	next, _, _ := strings.Cut(out, "\nPlaceholders,")
	return next
}

func TestInvoiceNumbering_Placeholders(t *testing.T) {
	out, err := runNumbering(t, nil)
	require.NoError(t, err)
	assert.Equal(t, "Your next numbers are shown in your books: cd into them, or use --books-dir or AGA_BOOKS_DIR.\n", nextOf(out))
	for _, n := range invoices.Placeholders() {
		assert.Contains(t, out, "  "+n.Token)
		assert.Contains(t, out, n.Text+"\n")
	}
	assert.Contains(t, out, `
  {n}/{mm}/{yyyy}                  7/01/2026  when it was issued
  {n}/{mm:service}/{yyyy:service}  7/12/2025  when the work was done
`)
	assert.Contains(t, out, "FV/{yyyy}/{mm}/{nnn}                FV/2026/01/007\n")
	assert.Contains(t, out, "123/{mm:service}{yyyy:service}/{d}  123/122025/5\n")
	assert.Contains(t, out, `aga invoice client set <client> --numbering "…"`)

	old := i18n.Current()
	i18n.Set(i18n.PL)
	t.Cleanup(func() { i18n.Set(old) })
	out, err = runNumbering(t, nil)
	require.NoError(t, err)
	assert.Contains(t, out, "{mm} {m}                     01 1     miesiąc wystawienia\n")
}

func TestInvoiceNumbering_Next(t *testing.T) {
	r := newTestBooks(t)
	out, err := runNumbering(t, r)
	require.NoError(t, err)
	assert.Equal(t, "No next number yet: the books have no invoice profile. Create it from an earlier invoice:\n  aga invoice setup --from <invoice>\n", nextOf(out))
	_, err = runNumbering(t, r, "--issue-date", "2026-11-02")
	require.ErrorContains(t, err, "the books have no invoice profile")

	// another program issues the invoices: no draft can be made, the number
	// is shown, counting on from the sales fetched
	r = newTestBooks(t)
	readOnlyKSeF(t, r)
	_, _, err = runInvoiceSetup(t, r, "--from", infaktXML, "--client-id", "one", "--numbering", "{n}/{yyyy}")
	require.NoError(t, err)
	elsewhere(t, r, "3/2026", "2026-09-30", "2026-09-30", 1)
	head := lastCommitMessage(t, r)
	out, err = runNumbering(t, r)
	require.NoError(t, err)
	assert.Equal(t, "Next number of an invoice issued today (2026-10-06):\n"+
		"  4/2026       {n}/{yyyy}: one\n"+
		"               after 3/2026\n"+
		"  KOR/1/2026   KOR/{n}/{yyyy}: corrections, for every client\n"+
		"               no 2026 number like this in these books yet\n", nextOf(out))

	_, err = runClientAdd(t, r, "--from", april(t, "FV/2026/04/001"), "--id", "two", "--vat-id", "LT111111111111")
	require.NoError(t, err)
	_, err = runClientAdd(t, r, "--from", april(t, "FV/2026/04/001"), "--id", "acme", "--vat-id", "LT222222222222", "--numbering", "123/{mm:service}{yyyy:service}/{d}")
	require.NoError(t, err)
	out, err = runNumbering(t, r, "--issue-date", "2027-01-02", "--period", "2026-12")
	require.NoError(t, err)
	assert.Equal(t, "Next number of an invoice issued on 2027-01-02:\n"+
		"  1/2027             {n}/{yyyy}: one, two\n"+
		"                     no 2027 number like this in these books yet; one count, so whichever you draft first takes it\n"+
		"  123/122026/2       123/{mm:service}{yyyy:service}/{d}: acme, for 2026-12\n"+
		"                     made from the dates alone, without a count\n"+
		"  KOR/1/2027         KOR/{n}/{yyyy}: corrections, for every client without a correction numbering of its own\n"+
		"                     no 2027 number like this in these books yet\n"+
		"  KOR/123/012027/1   KOR/123/{mm}{yyyy}/{n}: corrections, for acme\n"+
		"                     no 2027-01 number like this in these books yet\n", nextOf(out))
	assert.NotEqual(t, head, lastCommitMessage(t, r), "the clients are recorded")
	requireClean(t, r)

	for _, args := range [][]string{{"--issue-date", "2027"}, {"--period", "2027-13"}} {
		_, err = runNumbering(t, r, args...)
		require.ErrorContains(t, err, args[0]+": ")
	}
}

// the command that sets a numbering ends with the number it leads to
func TestInvoiceNumbering_AfterSet(t *testing.T) {
	r := setupBooks(t)
	out, err := runProfileSet(t, r, "--numbering", "{n}/{mm}/{yyyy}")
	require.NoError(t, err)
	assert.True(t, strings.HasSuffix(out, "\nNext number of an invoice issued today (2026-10-06):\n"+
		"  1/10/2026       {n}/{mm}/{yyyy}: uab-example\n"+
		"                  no 2026-10 number like this in these books yet\n"+
		"  KOR/1/10/2026   KOR/{n}/{mm}/{yyyy}: corrections, for every client\n"+
		"                  no 2026-10 number like this in these books yet\n"), out)
	// a command given twice changes nothing and shows the same
	head := headCommit(t, r)
	again, err := runProfileSet(t, r, "--numbering", "{n}/{mm}/{yyyy}")
	require.NoError(t, err)
	assert.Contains(t, again, "Nothing changed: the books have this already\n")
	assert.Contains(t, again, "  1/10/2026       {n}/{mm}/{yyyy}: uab-example\n")
	again, err = runClientSet(t, r, "uab-example", "--numbering", "")
	require.NoError(t, err)
	assert.Contains(t, again, "Nothing changed: the books have this already\n")
	assert.Equal(t, head, headCommit(t, r))
	requireClean(t, r)

	out, err = runProfileSet(t, r, "--correction-numbering", "KOR/{n}/{yyyy}")
	require.NoError(t, err)
	assert.Contains(t, out, "  KOR/1/2026   KOR/{n}/{yyyy}: corrections, for every client\n")
	assert.NotContains(t, out, "1/10/2026", "the invoices' numbering did not change")
	out, err = runProfileSet(t, r, "--phone", "123456789")
	require.NoError(t, err)
	assert.NotContains(t, out, "Next number")

	out, err = runClientSet(t, r, "uab-example", "--numbering", "U/{yyyy}/{n}")
	require.NoError(t, err)
	assert.Contains(t, out, "  U/2026/1     U/{yyyy}/{n}: uab-example\n")
	assert.NotContains(t, out, "1/10/2026")
	out, err = runProfileSet(t, r, "--numbering", "{n}/{yyyy}")
	require.NoError(t, err)
	assert.Contains(t, out, "  1/2026       {n}/{yyyy}: new clients\n")
	assert.NotContains(t, out, "U/2026/1")
	out, err = runClientSet(t, r, "uab-example", "--numbering", "")
	require.NoError(t, err)
	assert.Contains(t, out, "  1/2026       {n}/{yyyy}: uab-example\n", "back to the profile's")
	out, err = runClientSet(t, r, "uab-example", "--term-days", "7")
	require.NoError(t, err)
	assert.NotContains(t, out, "Next number")
}

// the corrections follow a change of the invoices' numbering, the profile's
// or a client's, unless they were given a pattern of their own
func TestInvoiceNumbering_CorrectionsFollow(t *testing.T) {
	r := setupBooks(t)
	profile := func(args ...string) string {
		t.Helper()
		out, err := runProfileSet(t, r, args...)
		require.NoError(t, err)
		return out
	}
	client := func(args ...string) string {
		t.Helper()
		out, err := runClientSet(t, r, "uab-example", args...)
		require.NoError(t, err)
		return out
	}
	corrections := func(wantProfile, wantClient string) {
		t.Helper()
		p, err := invoices.LoadProfile(r.FS())
		require.NoError(t, err)
		assert.Equal(t, wantProfile, p.CorrectionNumbering, "profile")
		c, err := invoices.LoadClient(r.FS(), "uab-example")
		require.NoError(t, err)
		assert.Equal(t, wantClient, c.CorrectionNumbering, "client")
	}

	out := profile("--numbering", "{n}/{mm}/{yyyy}")
	assert.Contains(t, out, "Corrections:   KOR/{n}/{mm}/{yyyy}\n")
	assert.Contains(t, out, "  1/10/2026       {n}/{mm}/{yyyy}: uab-example\n")
	assert.Contains(t, out, "  KOR/1/10/2026   KOR/{n}/{mm}/{yyyy}: corrections, for every client\n")
	assert.NotContains(t, out, "--correction-numbering", "nothing left to set")
	corrections("KOR/{n}/{mm}/{yyyy}", "")
	profile("--numbering", "{n}/{yyyy}")
	corrections("KOR/{n}/{yyyy}", "")
	profile("--phone", "123456789")
	corrections("KOR/{n}/{yyyy}", "")
	profile("--numbering", invoices.DefaultNumbering)
	corrections("", "") // aga's own, as none

	// a client's, with a count in place of the day, and back
	out = client("--numbering", "123/{mm:service}{yyyy:service}/{d}")
	assert.Contains(t, out, "Corrections:  KOR/123/{mm}{yyyy}/{n}\n")
	assert.Contains(t, out, "  KOR/123/102026/1   KOR/123/{mm}{yyyy}/{n}: corrections, for uab-example\n")
	assert.NotContains(t, out, "KOR/2026/10/001")
	corrections("", "KOR/123/{mm}{yyyy}/{n}")
	list, err := runNumbering(t, r)
	require.NoError(t, err)
	assert.Contains(t, list, "  KOR/2026/10/001    KOR/{yyyy}/{mm}/{nnn}: corrections, for every client without a correction numbering of its own\n")
	assert.Contains(t, list, "  KOR/123/102026/1   KOR/123/{mm}{yyyy}/{n}: corrections, for uab-example\n")
	out = client("--numbering", "")
	assert.Contains(t, out, "  KOR/2026/10/001   KOR/{yyyy}/{mm}/{nnn}: corrections, for every client\n")
	corrections("", "")

	// a pattern of their own stays, with the command that changes it
	out = client("--numbering", "{n}/{yyyy}/A", "--correction-numbering", "K/{n}/{yyyy}")
	assert.NotContains(t, out, "--correction-numbering")
	corrections("", "K/{n}/{yyyy}")
	out = client("--numbering", "{n}/{mm}/{yyyy}")
	assert.Contains(t, out, `  aga invoice client set uab-example --correction-numbering "KOR/{n}/{mm}/{yyyy}"   # for this client only`+"\n")
	corrections("", "K/{n}/{yyyy}")
	client("--correction-numbering", "", "--numbering", "")
	corrections("", "")
	profile("--correction-numbering", "K/{n}/{yyyy}")
	out = profile("--numbering", "{n}/{yyyy}")
	assert.Contains(t, out, `  aga invoice profile set --correction-numbering "KOR/{n}/{yyyy}"   # for every client without a correction numbering of its own`+"\n")
	corrections("K/{n}/{yyyy}", "")
	out = client("--numbering", "{n}/{mm}/{yyyy}")
	assert.Contains(t, out, "  K/1/2026    K/{n}/{yyyy}: corrections, for every client\n")
	corrections("K/{n}/{yyyy}", "") // the profile's own counts for the client too

	_, err = runClientSet(t, r, "uab-example", "--correction-numbering", "KOR/{n}")
	require.ErrorContains(t, err, `numbering "KOR/{n}" has no year`)
	_, err = runClientSet(t, r, "uab-example", "--numbering", "{n}")
	require.ErrorContains(t, err, `numbering "{n}" has no year`)

	// a client added with a numbering of its own
	profile("--correction-numbering", "")
	_, err = runClientAdd(t, r, "--from", april(t, "FV/2026/04/001"), "--id", "two", "--vat-id", "LT111111111111", "--numbering", "{n}/{yyyy}/B")
	require.NoError(t, err)
	c, err := invoices.LoadClient(r.FS(), "two")
	require.NoError(t, err)
	assert.Equal(t, "KOR/{n}/{yyyy}/B", c.CorrectionNumbering)
}

// the corrections of another client do not number this one's
func TestInvoiceNumbering_ClientCorrections(t *testing.T) {
	r := setupBooks(t)
	xml := strings.Replace(fixture(t, "correction-increase.xml"), "Agnieszka (aga) test", "Inny program", 1)
	old := "<P_2>" + fa3Value(t, xml, "Fa/P_2") + "</P_2>"
	storeElsewhere(t, r, strings.Replace(xml, old, "<P_2>3/K/2026</P_2>", 1), 1)
	buyer, err := fa3.PeekSale([]byte(xml))
	require.NoError(t, err)
	var c invoices.Client
	saved := func() string {
		t.Helper()
		c, err = invoices.LoadClient(r.FS(), "uab-example")
		require.NoError(t, err)
		return c.CorrectionNumbering
	}

	// its own go on as they are: aga shows the pattern, and sets none
	_, err = runClientSet(t, r, "uab-example", "--vat-id", buyer.BuyerCountry+buyer.BuyerNumber)
	require.NoError(t, err)
	out, err := runClientSet(t, r, "uab-example", "--numbering", "{n}/{yyyy}")
	require.NoError(t, err)
	assert.Contains(t, out, "Correction 3/K/2026 is numbered another way")
	assert.Contains(t, out, `  aga invoice client set uab-example --correction-numbering "{n}/K/{yyyy}"   # for this client only`)
	assert.Empty(t, saved())
	out, err = runProfileSet(t, r, "--numbering", "{n}/{yyyy}")
	require.NoError(t, err)
	assert.Contains(t, out, `  aga invoice profile set --correction-numbering "{n}/K/{yyyy}"`)

	_, err = runClientSet(t, r, "uab-example", "--vat-id", "LT999999999999", "--numbering", "")
	require.NoError(t, err)
	out, err = runClientSet(t, r, "uab-example", "--numbering", "{n}/{mm}/{yyyy}")
	require.NoError(t, err)
	assert.NotContains(t, out, "3/K/2026")
	assert.Equal(t, "KOR/{n}/{mm}/{yyyy}", saved())
}

func TestInvoiceNumbering_Cmd(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	t.Chdir(t.TempDir())
	t.Setenv(booksDirEnv, "")
	run := func(args ...string) error {
		cmd := newInvoiceNumberingCmd()
		cmd.SilenceErrors, cmd.SilenceUsage = true, true
		cmd.SetArgs(append([]string{}, args...))
		return cmd.ExecuteContext(context.Background())
	}
	require.NoError(t, run(), "the placeholders need no books")
	require.ErrorIs(t, run("--issue-date", "2027-01-02"), repo.ErrNotBooks)
	t.Setenv(booksDirEnv, t.TempDir())
	require.ErrorIs(t, run(), repo.ErrNotBooks, "a directory was given")
}
