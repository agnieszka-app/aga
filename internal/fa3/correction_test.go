package fa3

import (
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestKind(t *testing.T) {
	assert.Equal(t, "VAT", Kind([]byte(golden(t, "one-item"))))
	assert.Equal(t, "KOR", Kind([]byte(golden(t, "correction-decrease"))))
	assert.True(t, IsCorrectionXML([]byte(golden(t, "correction-zero"))))
	assert.Empty(t, Kind([]byte("not xml")))
}

func TestParseCorrectionRoundTrip(t *testing.T) {
	for name, d := range correctionDrafts(t) {
		t.Run(name, func(t *testing.T) {
			data, err := Build(d, generatedAt, "Agnieszka (aga) test")
			require.NoError(t, err)
			p, err := ParseCorrection(data, "kor.xml")
			require.NoError(t, err)
			assert.NoError(t, d.MatchesCorrection(p))
			assert.Equal(t, d.Difference().StringFixed(2), p.Difference.StringFixed(2))
			assert.Equal(t, d.Correction.Cause, p.Cause)
			assert.Len(t, p.Rows, len(d.ChangedItems()))
			assert.Equal(t, "kor.xml", p.Source.File)
		})
	}

	p, err := ParseCorrection([]byte(golden(t, "correction-buyer")), "kor.xml")
	require.NoError(t, err)
	require.NotNil(t, p.BuyerBefore)
	assert.Equal(t, "UAB Example", p.BuyerBefore.Name)
	assert.Equal(t, "UAB Example Group", p.Buyer.Name)
	assert.Nil(t, p.Payment, "a correction that raises nothing asks for no payment")

	p, err = ParseCorrection([]byte(golden(t, "correction-increase")), "kor.xml")
	require.NoError(t, err)
	require.NotNil(t, p.Payment)
	assert.Equal(t, "2026-11-18", p.Payment.DueDate.String())

	p, err = ParseCorrection([]byte(golden(t, "correction-second-item")), "kor.xml")
	require.NoError(t, err)
	require.Len(t, p.Rows, 1)
	assert.Equal(t, "10 8", p.Rows[0].Before.Quantity.String()+" "+p.Rows[0].After.Quantity.String())
}

func TestMatchesCorrection_Differences(t *testing.T) {
	p, err := ParseCorrection([]byte(golden(t, "correction-decrease")), "kor.xml")
	require.NoError(t, err)
	d := correctionDrafts(t)["correction-decrease"]
	require.NoError(t, d.MatchesCorrection(p))

	other := d
	c := *d.Correction
	c.Reason = "another reason"
	other.Correction = &c
	other.Items = append([]books.InvoiceItem(nil), d.Items...)
	other.Items[0] = item("Software development services, October 2026", "1", "service", "7000.00")
	assert.ErrorContains(t, other.MatchesCorrection(p), "the XML of correction KOR/2026/11/001 does not match its draft: reason, items, difference")

	assert.ErrorContains(t, exampleDraft(t).MatchesCorrection(p), "FV/2026/10/001 is not a correction draft")
}

func TestParseCorrectionRejects(t *testing.T) {
	platnosc := golden(t, "one-item")
	platnosc = platnosc[strings.Index(platnosc, "    <Platnosc>"):strings.Index(platnosc, "  </Fa>")]
	tests := []struct {
		name, golden, old, new, want string
	}{
		{"TypKorekty 3", "correction-decrease", "<TypKorekty>1</TypKorekty>", "<TypKorekty>3</TypKorekty>", `Fa/TypKorekty is "3", aga reads only 1 or 2`},
		{"no TypKorekty", "correction-decrease", "<TypKorekty>1</TypKorekty>", "", "Fa/TypKorekty is missing on a change of amounts"},
		{"TypKorekty without amounts", "correction-item-name", "<PrzyczynaKorekty>the contract number</PrzyczynaKorekty>",
			"<PrzyczynaKorekty>the contract number</PrzyczynaKorekty><TypKorekty>1</TypKorekty>", "Fa/TypKorekty is given on a correction that changes no amount"},
		{"outside KSeF", "correction-decrease", "<NrKSeF>1</NrKSeF>\n      <NrKSeFFaKorygowanej>" + exampleKSeF + "</NrKSeFFaKorygowanej>",
			"<NrKSeFN>1</NrKSeFN>", "Faktura/Fa/DaneFaKorygowanej/NrKSeFN"},
		{"two corrected invoices", "correction-decrease", "    <FaWiersz>\n      <NrWierszaFa>1</NrWierszaFa>",
			"    <DaneFaKorygowanej><DataWystFaKorygowanej>2026-10-31</DataWystFaKorygowanej><NrFaKorygowanej>FV/2026/10/009</NrFaKorygowanej><NrKSeF>1</NrKSeF><NrKSeFFaKorygowanej>" + exampleKSeF + "</NrKSeFFaKorygowanej></DaneFaKorygowanej>\n    <FaWiersz>\n      <NrWierszaFa>1</NrWierszaFa>",
			"Fa/DaneFaKorygowanej occurs 2 times, expected at most 1"},
		{"a collective correction", "correction-decrease", "</DaneFaKorygowanej>", "</DaneFaKorygowanej><OkresFaKorygowanej>2026</OkresFaKorygowanej>",
			"Faktura/Fa/OkresFaKorygowanej"},
		{"a wrong difference", "correction-decrease", "<P_13_9>-500.00</P_13_9>", "<P_13_9>-400.00</P_13_9>", "Fa/P_13_9 -400.00 is not the difference of the rows -500.00"},
		{"P_15 differs", "correction-decrease", "<P_15>-500.00</P_15>", "<P_15>-400.00</P_15>", "Fa/P_15 -400.00 differs from Fa/P_13_9 -500.00"},
		{"no row before", "correction-decrease", "      <StanPrzed>1</StanPrzed>\n", "", "Fa/FaWiersz[1]/StanPrzed is missing"},
		{"a row after marked", "correction-decrease", "<P_11>7500.00</P_11>\n      <P_12>np II</P_12>",
			"<P_11>7500.00</P_11>\n      <P_12>np II</P_12>\n      <StanPrzed>1</StanPrzed>", "Fa/FaWiersz[2]/StanPrzed: the row after a correction has none"},
		{"payment on a decrease", "correction-decrease", "  </Fa>", platnosc + "  </Fa>", "Fa/Platnosc on a correction that does not raise the amount due"},
		{"another VAT ID before", "correction-buyer", "<NrVatUE>123456789</NrVatUE>\n        <Nazwa>UAB Example</Nazwa>",
			"<NrVatUE>999999999</NrVatUE>\n        <Nazwa>UAB Example</Nazwa>", "Fa/Podmiot2K names LT999999999, Podmiot2 LT123456789: a correction cannot change it"},
		{"an invoice", "one-item", "<RodzajFaktury>VAT</RodzajFaktury>", "<RodzajFaktury>VAT</RodzajFaktury>", `Fa/RodzajFaktury is "VAT", aga reads only "KOR"`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			xml := replaceOnce(t, golden(t, tc.golden), tc.old, tc.new)
			_, err := ParseCorrection([]byte(xml), "kor.xml")
			assert.ErrorContains(t, err, tc.want)
		})
	}
}

func TestToDraftRefusesACorrection(t *testing.T) {
	_, _, err := ToDraft([]byte(golden(t, "correction-decrease")))
	assert.ErrorContains(t, err, "the FA(3) XML is a correction invoice (KOR); a new draft is made from an invoice")
}
