package fa3

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/ksef"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// printView is the view of the contact golden in a KSeF state, with the
// issuer and a partial payment from the books
func printedView(t *testing.T, status ViewStatus) InvoiceView {
	t.Helper()
	xml := []byte(golden(t, "with-contact"))
	var sub *ksef.Submission
	mode := ViewAllowDraft
	switch status {
	case ViewAccepted:
		sub = acceptedSubmission(xml)
	case ViewPending:
		sub = ksef.NewSubmission(ksef.EnvTest, "5555555555", "FV/2026/10/004", xml)
		sub.Status, mode = ksef.StatusPending, ViewAllowPending
	}
	v, err := View(xml, "fv.xml", sub, mode)
	require.NoError(t, err)
	require.Equal(t, status, v.KSeF.Status)
	return v.WithBooks("Jan Kowalski", books.NewMoney(decimal.RequireFromString("3000")), nil)
}

func TestRenderHTMLGolden(t *testing.T) {
	for _, status := range []ViewStatus{ViewDraft, ViewPending, ViewAccepted} {
		t.Run(string(status), func(t *testing.T) {
			got, err := RenderHTML(printedView(t, status))
			require.NoError(t, err)
			path := filepath.Join("testdata", "print-"+string(status)+".html")
			if *update {
				require.NoError(t, os.WriteFile(path, got, 0o644))
			}
			want, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, string(want), string(got))
		})
	}
}

func TestRenderHTMLContents(t *testing.T) {
	html, err := RenderHTML(printedView(t, ViewAccepted))
	require.NoError(t, err)
	page := string(html)
	for _, want := range []string{
		"Nr KSeF<span class=\"en\">/KSeF number</span>: <strong>5555555555-20261031-0123456789AB-01</strong>",
		"Nr<span class=\"en\">/No.</span> <strong>FV/2026/10/004</strong>",
		"<div class=\"name\">UAB Example</div>",
		"Gedimino pr. 1, 01103 Vilnius",
		"Numer telefonu<span class=\"en\">/Phone number</span>:</span> 123456789",
		"E-mail:</span> jan@example.com",
		"<span class=\"account\">PL61 1090 1014 0000 0712 1981 2874</span>",
		"<td class=\"num\">8 000,00</td>",
		"<td class=\"num\">np./na.</td>",
		"Razem do zapłaty<span class=\"en\">/Total due</span>:</td><td>8 000,00 EUR</td>",
		"Zapłacono<span class=\"en\">/Paid</span>:</td><td>3 000,00 EUR</td>",
		"Pozostało do zapłaty<span class=\"en\">/Outstanding</span>:</td><td>5 000,00 EUR</td>",
		"osiem tysięcy EUR 0/100<span class=\"en\"> / Eight thousand EUR 0/100</span>",
		"Odwrotne obciążenie / Reverse charge",
		"<svg",
		"<div class=\"who\">Jan Kowalski</div>",
	} {
		assert.Contains(t, page, want)
	}
	assert.NotContains(t, page, "PROJEKT / DRAFT")
	assert.NotContains(t, page, "metoda kasowa<span", "only an invoice marked so says it")

	draft, err := RenderHTML(printedView(t, ViewDraft))
	require.NoError(t, err)
	assert.Contains(t, string(draft), "PROJEKT / DRAFT")
	assert.Contains(t, string(draft), "This is a preview, not an invoice.")
	assert.NotContains(t, string(draft), "<svg")

	pending, err := RenderHTML(printedView(t, ViewPending))
	require.NoError(t, err)
	assert.Contains(t, string(pending), "<div class=\"code-label\">OFFLINE</div>")
	assert.Contains(t, string(pending), "KSeF has not assigned a number to this invoice yet.")
}

func TestRenderHTMLCashAndEscaping(t *testing.T) {
	v := printedView(t, ViewAccepted)
	v.Notes = append(v.Notes, noteCash)
	v.Buyer.Name = `Example <b>&</b> "Co"`
	v.Paid, v.Outstanding = nil, nil
	html, err := RenderHTML(v)
	require.NoError(t, err)
	page := string(html)
	assert.Contains(t, page, "<div class=\"cash\">metoda kasowa<span class=\"en\">/cash accounting</span></div>")
	assert.NotContains(t, page, noteCash, "under the title, not among the notes")
	assert.Contains(t, page, "Example &lt;b&gt;&amp;&lt;/b&gt; &#34;Co&#34;")
	assert.NotContains(t, page, "Zapłacono", "without what the books say, no payments")
}

func TestPolishMoney(t *testing.T) {
	for in, want := range map[string]string{
		"0": "0,00", "5.5": "5,50", "999.99": "999,99", "1000": "1 000,00",
		"6382": "6 382,00", "1234567.8": "1 234 567,80", "-120.5": "-120,50",
	} {
		assert.Equal(t, want, plMoney(books.NewMoney(decimal.RequireFromString(in))), in)
	}
	assert.Equal(t, "PL21 1940 1076 6283 5199 0000 0000", groupAccount("PL21194010766283519900000000"))
	assert.Equal(t, "LT12 1000 0111 0100 1000", groupAccount("LT121000011101001000"))
	assert.Equal(t, "1234", groupAccount("1234"))
}

// correctionPrinted is the view of a correction golden, accepted in KSeF,
// with the issuer from the books
func correctionPrinted(t *testing.T, name string) InvoiceView {
	t.Helper()
	xml := []byte(golden(t, name))
	v, err := View(xml, "kor.xml", acceptedSubmission(xml), ViewAllowDraft)
	require.NoError(t, err)
	return v.WithBooks("Jan Kowalski", books.NewMoney(decimal.Zero), nil)
}

func TestRenderHTMLCorrectionGolden(t *testing.T) {
	got, err := RenderHTML(correctionPrinted(t, "correction-decrease"))
	require.NoError(t, err)
	path := filepath.Join("testdata", "print-correction.html")
	if *update {
		require.NoError(t, os.WriteFile(path, got, 0o644))
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, string(want), string(got))
}

func TestRenderHTMLCorrectionContents(t *testing.T) {
	html, err := RenderHTML(correctionPrinted(t, "correction-decrease"))
	require.NoError(t, err)
	page := string(html)
	for _, want := range []string{
		"<title>Faktura korygująca KOR/2026/11/001</title>",
		"<h1>Faktura korygująca<span class=\"en\">/Correction invoice</span></h1>",
		"Dotyczy faktury<span class=\"en\">/Corrects invoice</span> <strong>FV/2026/10/001</strong> z dnia<span class=\"en\">/of</span> 2026-10-31",
		"Nr KSeF faktury korygowanej<span class=\"en\">/KSeF number of the corrected invoice</span>: " + exampleKSeF,
		"Przyczyna korekty<span class=\"en\">/Reason for the correction</span>:</span> 150 h, not 160",
		"Przed korektą<span class=\"en\">/Before the correction</span>",
		"Po korekcie<span class=\"en\">/After the correction</span>",
		"<td class=\"num\">8\u00a0000,00</td>",
		"<td class=\"num\">7\u00a0500,00</td>",
		"Różnica<span class=\"en\">/Difference</span>:</td>",
		"Do zwrotu<span class=\"en\">/To be refunded</span>:</td><td>500,00 EUR</td>",
		"pięćset EUR 0/100<span class=\"en\"> / Five hundred EUR 0/100</span>",
	} {
		assert.Contains(t, page, want)
	}
	assert.NotContains(t, page, "Numer konta", "a decrease asks for no payment")
	assert.NotContains(t, page, "Zapłacono")

	increase, err := RenderHTML(correctionPrinted(t, "correction-increase"))
	require.NoError(t, err)
	assert.Contains(t, string(increase), "Do zapłaty<span class=\"en\">/To pay</span>:</td><td>400,00 EUR</td>")
	assert.Contains(t, string(increase), "Numer konta")

	buyer, err := RenderHTML(correctionPrinted(t, "correction-buyer"))
	require.NoError(t, err)
	assert.Contains(t, string(buyer), "Przed korektą<span class=\"en\">/Before the correction</span>:</span> UAB Example, Gedimino pr. 1, 01103 Vilnius")
}
