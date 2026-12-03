package cmd

import (
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/invoices"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParsePurchaseAnswer(t *testing.T) {
	for _, tc := range []struct {
		text string
		walk bool
		want answerKind
	}{
		{"y", false, answerBook}, {"YES", false, answerBook},
		{"s", false, answerSkip}, {"Skip", false, answerSkip},
		{"", false, answerLater}, {"N", false, answerLater}, {"no", false, answerLater}, {"  ", false, answerLater},
		{"q", true, answerStop}, {"quit", true, answerStop},
		{"1=half 2=asset, in=2026-12", false, answerChange},
	} {
		a, err := parsePurchaseAnswer(tc.text, tc.walk)
		require.NoError(t, err, tc.text)
		assert.Equal(t, tc.want, a.kind, tc.text)
	}

	a, err := parsePurchaseAnswer("1=Half  2=asset,in=2026-12", false)
	require.NoError(t, err)
	assert.Equal(t, map[int]string{1: books.DeductHalf}, a.changes.deductions)
	assert.Equal(t, map[int]bool{2: true}, a.changes.assets)
	assert.Equal(t, "2026-12", a.changes.deductIn.String())

	_, err = parsePurchaseAnswer("q", false)
	assert.ErrorContains(t, err, `"q" is not an answer`, "stop only in a walk")
	for _, word := range []string{"д", "п", "н", "стоп"} {
		_, err = parsePurchaseAnswer(word, true)
		assert.ErrorContains(t, err, `"`+word+`" is not an answer`, "Russian is no longer an output language")
	}
	// the answers are the english letters in every output language
	for _, word := range []string{"t", "tak", "p", "pomiń", "nie", "k", "koniec"} {
		_, err = parsePurchaseAnswer(word, true)
		assert.ErrorContains(t, err, `"`+word+`" is not an answer`, "Polish words are not answers")
	}
	_, err = parsePurchaseAnswer("maybe", false)
	assert.ErrorContains(t, err, `"maybe" is not an answer: give y, s, N or changes`)
	_, err = parsePurchaseAnswer("1=half 1=none", false)
	assert.ErrorContains(t, err, "line 1 is given both half and none")
	_, err = parsePurchaseAnswer("in=2026-12 in=earliest", false)
	assert.ErrorContains(t, err, "given both as 2026-12 and as earliest")
}

func TestInvoiceBook_PromptChanges(t *testing.T) {
	r := fetchedBooks(t, string(purchaseFixture(t)))
	out, err := runBook(t, r, purchaseID, "2=half 1=asset\ny\n")
	require.NoError(t, err)
	assert.Equal(t, 2, strings.Count(out, "Purchase:  FV/0412/09/2026"), "the preview is shown again after the changes")
	assert.Equal(t, 2, strings.Count(out, "Book it? y book, s skip, N not now, or changes such as 1=half 2=asset in=YYYY-MM: "))
	assert.Contains(t, out, "half deducted (chosen)\n")
	assert.Contains(t, out, "deducted in full (default), fixed asset (chosen)\n")
	assert.Equal(t, "invoice: book "+purchaseID, lastCommitMessage(t, r))
	p := bookedPurchase(t, r)
	assert.True(t, p.Lines[0].FixedAsset)
	assert.Equal(t, books.DeductHalf, p.Lines[1].Deduct())
	requireClean(t, r)
}

func TestInvoiceBook_PromptAsksAgain(t *testing.T) {
	r := fetchedBooks(t, string(purchaseFixture(t)))
	out, err := runBook(t, r, purchaseID, "maybe\n9=half\n4=half\nin=2027-02\nin=2026-09\n1=none\ny\n")
	require.NoError(t, err)
	assert.Contains(t, out, `"maybe" is not an answer`)
	assert.Contains(t, out, "has no line 9; it has 4")
	assert.Contains(t, out, "line 4 at zw has no VAT to deduct")
	assert.Contains(t, out, "deduct_in 2027-02 is after 2027-01")
	assert.Contains(t, out, "deduct_in 2026-09 is before 2026-10")
	assert.Equal(t, 2, strings.Count(out, "Purchase:  "), "an answer that cannot be taken shows nothing again")
	assert.Equal(t, books.DeductNone, bookedPurchase(t, r).Lines[0].Deduct())
	assert.Nil(t, bookedPurchase(t, r).DeductIn)

	// a month allowed is taken
	r = fetchedBooks(t, string(purchaseFixture(t)))
	_, err = runBook(t, r, purchaseID, "in=2027-01\ny\n")
	require.NoError(t, err)
	assert.Equal(t, "2027-01", bookedPurchase(t, r).DeductIn.String())
}

func TestInvoiceBook_PromptCashMethodMonth(t *testing.T) {
	mk := strings.Replace(string(purchaseFixture(t)), "<P_16>2</P_16>", "<P_16>1</P_16>", 1)
	r := fetchedBooks(t, mk)
	out, err := runBook(t, r, purchaseID, "in=2026-11\n")
	assert.ErrorContains(t, err, "purchase "+purchaseID+" is not booked", "the end of input leaves it")
	assert.Contains(t, out, "deduct_in is not available under the cash method")
	requireClean(t, r)
}

func TestInvoiceBook_PromptSkip(t *testing.T) {
	r := fetchedBooks(t, string(purchaseFixture(t)))
	head := lastCommitMessage(t, r)
	out, err := runBook(t, r, purchaseID, "s\n\n  \nprivate purchase\n")
	require.NoError(t, err)
	assert.Equal(t, 3, strings.Count(out, "Reason: "), "an empty reason is asked again")
	assert.Equal(t, "invoice: skip "+purchaseID+"\n\nReason: private purchase", lastCommitMessage(t, r))
	recs, err := invoices.LoadRecords(r.FS())
	require.NoError(t, err)
	require.NotNil(t, recs.Purchases[0].Skip)
	assert.NotEqual(t, head, lastCommitMessage(t, r))

	// the end of input in the reason skips nothing
	r = fetchedBooks(t, string(purchaseFixture(t)))
	head = lastCommitMessage(t, r)
	_, err = runBook(t, r, purchaseID, "s\n")
	assert.ErrorContains(t, err, "is not booked")
	assert.Equal(t, head, lastCommitMessage(t, r))
	requireClean(t, r)
}

func TestInvoiceBook_PromptLater(t *testing.T) {
	for _, input := range []string{"\n", "N\n", "nie\n", ""} {
		r := fetchedBooks(t, string(purchaseFixture(t)))
		head := lastCommitMessage(t, r)
		_, err := runBook(t, r, purchaseID, input)
		assert.ErrorContains(t, err, "purchase "+purchaseID+" is not booked", "%q", input)
		assert.Equal(t, head, lastCommitMessage(t, r), "%q writes nothing", input)
		requireClean(t, r)
	}
}
