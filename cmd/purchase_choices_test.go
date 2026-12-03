package cmd

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPrompter_OneReaderForEveryQuestion(t *testing.T) {
	s, out, _ := testStreams("y\r\nn\n  yes  \n")
	assert.True(t, confirm(s, "first? "))
	assert.False(t, confirm(s, "second? "), "the second question gets the second line, not what the first one read ahead")
	assert.True(t, confirm(s, "third? "), "CR and spaces are trimmed")
	assert.False(t, confirm(s, "fourth? "), "end of input is no")
	assert.Equal(t, "first? second? third? fourth? \n", out.String())

	// a literal without a prompter still answers its question
	var buf bytes.Buffer
	assert.True(t, confirm(ioStreams{in: strings.NewReader("yes\n"), out: &buf}, "q? "))
}

func TestPrompter_Answer(t *testing.T) {
	var out bytes.Buffer
	p := newPrompter(strings.NewReader("\nabc\n"), &out)
	text, err := p.answer("a: ")
	require.NoError(t, err)
	assert.Empty(t, text, "an empty line is an answer")
	text, err = p.answer("b: ")
	require.NoError(t, err)
	assert.Equal(t, "abc", text)
	_, err = p.answer("c: ")
	assert.ErrorIs(t, err, io.EOF)

	p = newPrompter(iotest.ErrReader(assert.AnError), &out)
	_, err = p.answer("d: ")
	assert.ErrorIs(t, err, assert.AnError, "a read error is not the end of input")
}

// choiceLines are a purchase's lines: two deductible ones and an exempt one
func choiceLines() []books.PurchaseLine {
	money := func(s string) books.Money { return books.NewMoney(decimal.RequireFromString(s)) }
	return []books.PurchaseLine{
		{Name: "Fuel", Net: money("200.00"), VATRate: "23", VAT: money("46.00")},
		{Name: "Laptop", Net: money("10800.00"), VATRate: "23", VAT: money("2484.00")},
		{Name: "Training", Net: money("100.00"), VATRate: "zw", VAT: money("0.00")},
	}
}

func TestLineChanges(t *testing.T) {
	var c lineChanges
	assert.True(t, c.empty())
	for _, spec := range []string{"1=half", "2=asset", "2=full", "1=half", "2=Asset"} {
		require.NoError(t, c.addLine(spec), spec)
	}
	require.NoError(t, c.addMonth("2026-11"))
	require.NoError(t, c.addMonth("2026-11"), "the same month twice is taken once")
	assert.False(t, c.empty())

	ch := defaultChoices(3)
	require.NoError(t, c.apply("p", choiceLines(), &ch))
	assert.Equal(t, lineChoice{deduction: books.DeductHalf, dedSource: sourceChosen}, ch.lines[0])
	assert.Equal(t, lineChoice{deduction: books.DeductFull, dedSource: sourceChosen, asset: true, assetSource: sourceChosen}, ch.lines[1],
		"a line takes a deduction and a fixed-asset mark together")
	assert.Equal(t, lineChoice{deduction: books.DeductFull}, ch.lines[2])
	require.NotNil(t, ch.deductIn)
	assert.Equal(t, "2026-11", ch.deductIn.String())

	p := books.DomesticPurchase{Lines: choiceLines()}
	ch.write(&p)
	assert.Equal(t, books.DeductHalf, p.Lines[0].Deduction)
	assert.Empty(t, p.Lines[1].Deduction, "full is written as the default")
	assert.True(t, p.Lines[1].FixedAsset)
	assert.Equal(t, "2026-11", p.DeductIn.String())

	// earliest clears a month the document had
	var e lineChanges
	require.NoError(t, e.addMonth("earliest"))
	require.NoError(t, e.apply("p", choiceLines(), &ch))
	assert.Nil(t, ch.deductIn)
	assert.Equal(t, sourceChosen, ch.deductInSource)
}

func TestLineChanges_Errors(t *testing.T) {
	var c lineChanges
	require.NoError(t, c.addLine("1=half"))
	assert.ErrorContains(t, c.addLine("1=none"), "line 1 is given both half and none")
	require.NoError(t, c.addLine("2=asset"))
	assert.ErrorContains(t, c.addLine("2=noasset"), "line 2 is given both asset and noasset")
	for _, bad := range []string{"1=some", "0=half", "x=half", "half", "1="} {
		assert.ErrorContains(t, (&lineChanges{}).addLine(bad), "use N=full, N=half or N=none", bad)
	}

	var m lineChanges
	require.NoError(t, m.addMonth("2026-11"))
	assert.ErrorContains(t, m.addMonth("2026-12"), "given both as 2026-11 and as 2026-12")
	assert.ErrorContains(t, m.addMonth("earliest"), "given both as 2026-11 and as earliest")
	assert.ErrorContains(t, (&lineChanges{}).addMonth("11/2026"), "as YYYY-MM, or earliest")

	var out lineChanges
	require.NoError(t, out.addLine("4=half"))
	ch := defaultChoices(3)
	assert.ErrorContains(t, out.apply("orlen--FV-1", choiceLines(), &ch), "purchase orlen--FV-1 has no line 4; it has 3")

	var exempt lineChanges
	require.NoError(t, exempt.addLine("3=half"))
	assert.ErrorContains(t, exempt.apply("p", choiceLines(), &ch), "line 3 at zw has no VAT to deduct")
	exempt = lineChanges{}
	require.NoError(t, exempt.addLine("3=none"))
	assert.NoError(t, exempt.apply("p", choiceLines(), &ch), "none on an exempt line changes nothing")
}

func TestInvoiceBookOptions_ParseChanges(t *testing.T) {
	o := &invoiceBookOptions{}
	parseOpts(t, o, "--line", "2=half", "--fixed-asset", "2", "--line", "2=asset", "--deduct-in", "earliest")
	require.NoError(t, o.parse(), "--fixed-asset N is --line N=asset")
	assert.True(t, o.changes.assets[2])
	assert.True(t, o.changes.earliest)

	o = &invoiceBookOptions{}
	parseOpts(t, o, "--fixed-asset", "1", "--line", "1=noasset")
	assert.ErrorContains(t, o.parse(), "--fixed-asset: line 1 is given both asset and noasset")

	o = &invoiceBookOptions{}
	parseOpts(t, o, "--deduct-in", "2026-13")
	assert.ErrorContains(t, o.parse(), "--deduct-in:")
}

func TestPrintPurchaseLine(t *testing.T) {
	lines := choiceLines()
	var out bytes.Buffer
	printPurchaseLine(&out, 1, lines[0], lineChoice{deduction: books.DeductHalf, dedSource: sourceMemory, from: "FV/98/10/2026"})
	printPurchaseLine(&out, 2, lines[1], lineChoice{deduction: books.DeductFull, asset: true, assetSource: sourceChosen})
	printPurchaseLine(&out, 3, lines[2], lineChoice{deduction: books.DeductFull})
	printPurchaseLine(&out, 1, lines[0], lineChoice{deduction: books.DeductNone, dedSource: sourceBooked})
	printPurchaseLine(&out, 1, lines[0], lineChoice{deduction: books.DeductFull, dedSource: sourceDocument})
	printPurchaseLine(&out, 2, lines[1], lineChoice{deduction: books.DeductHalf, dedSource: sourceDocument, asset: true, assetSource: sourceDocument})
	assert.Equal(t, ""+
		"  1. Fuel: net 200.00, VAT 46.00 at 23, half deducted (as in FV/98/10/2026)\n"+
		"  2. Laptop: net 10800.00, VAT 2484.00 at 23, deducted in full (default), fixed asset (chosen)\n"+
		"  3. Training: net 100.00, VAT 0.00 at zw\n"+
		"  1. Fuel: net 200.00, VAT 46.00 at 23, not deducted (as booked)\n"+
		"  1. Fuel: net 200.00, VAT 46.00 at 23\n"+
		"  2. Laptop: net 10800.00, VAT 2484.00 at 23, half deducted (art. 86a), fixed asset (K_40/K_41)\n",
		out.String())
}

func TestInvoiceBook_PurchasePreviewSources(t *testing.T) {
	r := fetchedBooks(t, string(purchaseFixture(t)))
	out, err := runBook(t, r, purchaseID, "", "--yes", "--line", "2=half", "--fixed-asset", "2")
	require.NoError(t, err)
	assert.Contains(t, out, "  1. ")
	assert.Contains(t, out, "deducted in full (default)\n")
	assert.Contains(t, out, "half deducted (chosen), fixed asset (chosen)\n")
	p := bookedPurchase(t, r)
	assert.Equal(t, books.DeductHalf, p.Lines[1].Deduct())
	assert.True(t, p.Lines[1].FixedAsset, "half and a fixed asset together")
}
