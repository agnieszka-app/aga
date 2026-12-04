package books

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// cashBeforeTheBooks is cashDomestic in books from November whose settings
// start with them: the October sale FV/2026/10/007 (services to 31 October,
// gross 1875.00) is before the books, and since is vat_cash_since (zero for
// none)
func cashBeforeTheBooks(t *testing.T, since Month, status string, payments ...Payment) Inputs {
	t.Helper()
	in := cashDomestic(t, status, payments...)
	in.Opening = &Opening{Schema: SchemaOpening, Start: november, YTDRevenue: NewMoney(dec("0")), PITCarry: NewMoney(dec("0"))}
	first := in.Settings.Periods[len(in.Settings.Periods)-1]
	first.From = november
	in.Settings.Periods = []SettingsPeriod{first}
	in.Settings.VATCashSince = since
	return in
}

// the November rows of FV/2026/10/007
func novemberRows(t *testing.T, l *Ledger) []string {
	t.Helper()
	v, _ := l.VAT(november)
	var out []string
	for _, r := range v.Rows {
		if r.Invoice == "FV/2026/10/007" {
			out = append(out, r.Cause+" "+r.TaxPoint.String())
		}
	}
	return out
}

// a sale from before the books paid in them is taxed when paid from
// vat_cash_since on, however far back it is; without it the month before
// the books has no VAT method, so the sale is taxed at completion, before
// the books, as before the field existed
func TestVATCashSince_SaleBeforeTheBooks(t *testing.T) {
	paid := plnPay("FV/2026/10/007", "2026-11-10", "1875.00", 1)
	for _, since := range []Month{october, NewMonth(2024, time.May)} {
		l := Replay(cashBeforeTheBooks(t, since, BuyerActive, paid), nil, nil)
		assert.NotContains(t, problemTexts(l), "FV/2026/10/007", since)
		assert.Equal(t, []string{"payment 2026-11-10"}, novemberRows(t, l), since)
		assert.True(t, l.VATCash(october), since)
		assert.False(t, l.VATCash(since.Prev()), "nothing before vat_cash_since")
	}

	l := Replay(cashBeforeTheBooks(t, Month{}, BuyerActive, paid), nil, nil)
	assert.Empty(t, novemberRows(t, l), "taxed in October, before the books")
	assert.False(t, l.VATCash(october))
	assert.NotContains(t, problemTexts(l), "metoda kasowa", "no note on a month whose method aga does not know")
}

// a settings period covering the month decides, also an accrual one before
// vat_cash_since's months end
func TestVATCashSince_SettingsPeriodWins(t *testing.T) {
	in := cashBeforeTheBooks(t, NewMonth(2024, time.May), BuyerActive, plnPay("FV/2026/10/007", "2026-11-10", "1875.00", 1))
	acc := in.Settings.Periods[0]
	acc.From, acc.VATMethod = october, VATAccrual
	in.Settings.Periods = append([]SettingsPeriod{acc}, in.Settings.Periods...)
	l := Replay(in, nil, nil)
	assert.False(t, l.VATCash(october))
	assert.True(t, l.VATCash(september), "vat_cash_since below the accrual period")
	assert.Empty(t, novemberRows(t, l), "October is on accrual by its settings")
}

// day 180 decides for a buyer that is not a czynny VAT payer: when it fell
// before the books, the VAT was the earlier bookkeeping's, and a payment in
// the books adds no row; a czynny buyer's late payment is taxed when it comes
func TestVATCashSince_Day180BeforeTheBooks(t *testing.T) {
	old := func(status string) Inputs {
		in := cashBeforeTheBooks(t, NewMonth(2024, time.May), status, plnPay("FV/2026/10/007", "2026-11-10", "1875.00", 1))
		s := &in.Sales[1]
		s.Invoice.ServicePeriod = Period{From: mustDate("2026-04-01"), To: mustDate("2026-04-30")}
		s.BuyerStatus.ForDate = mustDate("2026-04-30")
		return in
	}
	l := Replay(old(BuyerExempt), nil, nil)
	assert.Empty(t, novemberRows(t, l), "day 180 was 2026-10-26, before the books")

	l = Replay(old(BuyerActive), nil, nil)
	assert.Equal(t, []string{"payment 2026-11-10"}, novemberRows(t, l))
}

// a correction of a sale from before the books stays outside them under
// vat_cash_since too: the earlier bookkeeping books it
func TestVATCashSince_CorrectionOfASaleBeforeTheBooks(t *testing.T) {
	in := cashBeforeTheBooks(t, october, BuyerActive, plnPay("FV/2026/10/007", "2026-11-25", "1725.00", 1))
	in.SaleCorrections = []SaleCorrection{wrongRate("2026-11-20")}
	l := Replay(in, nil, nil)
	assert.Contains(t, problemTexts(l), "corrects FV/2026/10/007, from before the books start")
}

// an invoice from before the books not marked "metoda kasowa" under
// vat_cash_since gets the note, in the books' first month, as months before
// the books are never shown
func TestVATCashSince_CashMarkerNote(t *testing.T) {
	in := cashBeforeTheBooks(t, NewMonth(2024, time.May), BuyerActive, plnPay("FV/2026/10/007", "2026-11-10", "1875.00", 1))
	in.Sales[1].Invoice.CashMethod = false
	l := Replay(in, nil, nil)
	var found []Problem
	for _, p := range l.Problems {
		if p.Kind == KindCashMarker {
			found = append(found, p)
		}
	}
	require.Len(t, found, 1)
	assert.Equal(t, `vat_cash_since 2024-05 in settings.json puts 2026-10 on the cash method, but the invoice is not marked "metoda kasowa" (P_16); the books tax its VAT as it is paid. If vat_cash_since is wrong, fix it in settings.json: the VAT months change. If the invoice is wrong, its buyer may deduct the VAT at the wrong time: correct it in the program that issued it`, found[0].Message)
	assert.Equal(t, "2026-11", found[0].Period)
}

// a purchase from before the books without the supplier's marker waits for
// its payment from vat_cash_since on; without it, it was deducted before the
// books
func TestVATCashSince_PurchaseBeforeTheBooks(t *testing.T) {
	purchase := func(since Month) Inputs {
		in := startInputs(t, november)
		for i := range in.Settings.Periods {
			in.Settings.Periods[i].VATMethod = VATCash
		}
		first := in.Settings.Periods[len(in.Settings.Periods)-1]
		first.From = november
		in.Settings.Periods = []SettingsPeriod{first}
		in.Settings.VATCashSince = since
		d := decodeDomestic(t, domesticJSON)
		d.Payments = []DocumentPayment{{Date: mustDate("2026-11-05"), Amount: NewMoney(dec("15598.00"))}}
		in.DomesticPurchases = []StoredDomesticPurchase{{Invoice: d}}
		return in
	}
	l := Replay(purchase(october), nil, nil)
	got := portionsOf(t, l, biuroInvoice)
	require.Len(t, got, 1)
	assert.Contains(t, got[0], "2026-11 2026-11-05 payment")

	l = Replay(purchase(Month{}), nil, nil)
	assert.Empty(t, portionsOf(t, l, biuroInvoice), "deducted in October, before the books")
}

// vat_cash_since needs an opening and a month before it
func TestVATCashSince_CheckedAgainstTheOpening(t *testing.T) {
	in := cashBeforeTheBooks(t, november, BuyerActive)
	assert.Contains(t, problemTexts(Replay(in, nil, nil)), "vat_cash_since 2026-11 is not before the books start 2026-11")

	in = cashDomestic(t, BuyerActive)
	in.Settings.VATCashSince = october
	assert.Contains(t, problemTexts(Replay(in, nil, nil)), "vat_cash_since 2026-10 is for books with an opening (books init --start)")
}

// settings without the field decode and encode as before
func TestVATCashSince_SettingsJSON(t *testing.T) {
	s := testInputs(t).Settings
	out, err := MarshalDocument(s)
	require.NoError(t, err)
	assert.NotContains(t, string(out), "vat_cash_since")
	back, err := Decode[Settings](out)
	require.NoError(t, err)
	assert.True(t, back.VATCashSince.IsZero())

	s.VATCashSince = NewMonth(2024, time.May)
	out, err = MarshalDocument(s)
	require.NoError(t, err)
	assert.Contains(t, string(out), `"vat_cash_since": "2024-05"`)
	back, err = Decode[Settings](out)
	require.NoError(t, err)
	assert.Equal(t, "2024-05", back.VATCashSince.String())
}
