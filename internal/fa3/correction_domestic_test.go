package fa3

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/shopspring/decimal"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// domesticOriginal is the domestic invoice the corrections below correct
func domesticOriginal() Draft {
	return domesticDraft(domesticItem("1000.00", "23"), domesticItem("500.00", "8"), domesticItem("100.00", "5"))
}

// domesticCorrection is a correction of domesticOriginal for cause; change
// edits the items after it
func domesticCorrection(cause string, beforeBooking bool, change func([]books.InvoiceItem)) Draft {
	orig := domesticOriginal()
	d := orig
	d.Number, d.IssueDate = "KOR/2026/11/001", books.NewDate(2026, 11, 20)
	d.Payment.DueDate = books.NewDate(2026, 12, 4)
	d.Items = append([]books.InvoiceItem(nil), orig.Items...)
	change(d.Items)
	d.ComputeDomestic()
	d.Correction = &Correction{Cause: cause, Reason: "błędna stawka", Corrects: Corrected{Number: orig.Number, IssueDate: orig.IssueDate,
		KSeFNumber: "5555555555-20261102-0A1B2C3D4E5F-02"}, ItemsBefore: orig.Items, VATBefore: orig.VAT, BeforeBooking: beforeBooking}
	return d
}

func domesticCorrections() map[string]Draft {
	return map[string]Draft{
		"correction-domestic-wrong-rate": domesticCorrection(books.CauseMistake, false, func(items []books.InvoiceItem) { items[0].VATRate = "8" }),
		"correction-domestic-raise": domesticCorrection(books.CauseMistake, false, func(items []books.InvoiceItem) {
			items[0].NetPrice = books.NewMoney(decimal.RequireFromString("1100.00"))
		}),
		"correction-domestic-unbooked": domesticCorrection(books.CauseLater, true, func(items []books.InvoiceItem) {
			items[0].NetPrice = books.NewMoney(decimal.RequireFromString("900.00"))
		}),
	}
}

func TestBuildGoldenDomesticCorrections(t *testing.T) {
	for name, d := range domesticCorrections() {
		t.Run(name, func(t *testing.T) {
			got, err := Build(d, generatedAt, "Agnieszka (aga) test")
			require.NoError(t, err)
			path := filepath.Join("testdata", name+".xml")
			if *update {
				require.NoError(t, os.WriteFile(path, got, 0o644))
			}
			want, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, string(want), string(got))

			p, err := ParseCorrection(got, name+".xml")
			require.NoError(t, err)
			assert.NoError(t, d.MatchesCorrection(p), "the XML says what its draft says")
			sc := d.SaleCorrection("5555555555-20261120-0A1B2C3D4E5F-09", books.NewDate(2026, 11, 20), p.Source)
			assert.Empty(t, sc.Validate(), "the books take it")
		})
	}
}

// a wrong rate lowers the 23% row and raises the 8% one: a decrease as a
// whole, TypKorekty 2 although its cause is a mistake
func TestDomesticCorrection_WrongRate(t *testing.T) {
	d := domesticCorrections()["correction-domestic-wrong-rate"]
	assert.Equal(t, 2, d.CorrectionTypKorekty())
	assert.Equal(t, "-150.00", d.GrossDifference().StringFixed(2))
	assert.Equal(t, "0.00", d.Difference().StringFixed(2), "the net stays")
	out, err := Build(d, generatedAt, "test")
	require.NoError(t, err)
	xml := string(out)
	for _, want := range []string{"<TypKorekty>2</TypKorekty>", "<P_13_1>-1000.00</P_13_1>", "<P_14_1>-230.00</P_14_1>",
		"<P_13_2>1000.00</P_13_2>", "<P_14_2>80.00</P_14_2>", "<P_13_3>0.00</P_13_3>", "<P_14_3>0.00</P_14_3>", "<P_15>-150.00</P_15>",
		"<StanPrzed>1</StanPrzed>", "<NIP>5260250274</NIP>"} {
		assert.Contains(t, xml, want)
	}
	assert.NotContains(t, xml, "<Platnosc>", "it raises nothing to pay")
	sc := d.SaleCorrection("5555555555-20261120-0A1B2C3D4E5F-09", books.NewDate(2026, 11, 20), books.Source{File: "k.xml", SHA256: "4f2c3a9d0e1b2c3d4e5f60718293a4b5c6d7e8f90123456789abcdef01234567"})
	require.Len(t, sc.Items, 1, "a rate change with the same net is an amount change")
	assert.Equal(t, "23 8", sc.Items[0].VATRateBefore+" "+sc.Items[0].VATRateAfter)
	assert.Len(t, sc.VATBefore, 3)
	assert.Len(t, sc.VATAfter, 2)
}

func TestDomesticCorrection_TypKorekty(t *testing.T) {
	assert.Equal(t, 1, domesticCorrections()["correction-domestic-raise"].CorrectionTypKorekty(), "an increase by mistake")
	later := domesticCorrection(books.CauseLater, false, func(items []books.InvoiceItem) {
		items[0].NetPrice = books.NewMoney(decimal.RequireFromString("1100.00"))
	})
	assert.Equal(t, 2, later.CorrectionTypKorekty(), "an increase agreed later")
	assert.Equal(t, 0, domesticCorrections()["correction-domestic-unbooked"].CorrectionTypKorekty(), "no row of its own: none")
	out, err := Build(domesticCorrections()["correction-domestic-unbooked"], generatedAt, "test")
	require.NoError(t, err)
	assert.NotContains(t, string(out), "TypKorekty")
}

func TestDomesticCorrection_Refusals(t *testing.T) {
	opposite := domesticCorrection(books.CauseMistake, false, func(items []books.InvoiceItem) {
		items[0].NetPrice, items[0].VATRate = books.NewMoney(decimal.RequireFromString("1100.00")), "5"
	})
	assert.Contains(t, texts(opposite.Validate()), "the correction raises the base and lowers the VAT, or the reverse (base 100.00, VAT -175.00): issue two corrections")

	stale := domesticCorrections()["correction-domestic-raise"]
	stale.Correction.VATBefore = stale.VAT
	assert.Contains(t, texts(stale.Validate()), "correction.vat_before does not follow from correction.items_before")

	nip := domesticCorrections()["correction-domestic-raise"]
	before := nip.Buyer
	nip.Buyer.NIP, nip.Correction.BuyerBefore = "1111111111", &before
	assert.Contains(t, texts(nip.Validate()), "a correction cannot change the buyer's VAT ID, NIP, tax ID or country")

	good, err := Build(domesticCorrections()["correction-domestic-raise"], generatedAt, "test")
	require.NoError(t, err)
	p, err := ParseCorrection(good, "k.xml")
	require.NoError(t, err)
	other := domesticCorrections()["correction-domestic-wrong-rate"]
	assert.ErrorContains(t, other.MatchesCorrection(p), "does not match its draft")
}
