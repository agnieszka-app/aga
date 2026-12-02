package books

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// cashDomestic is accrualDomestic under the cash method: FV/2026/10/007
// (services to 31 October 2026, gross 1875.00) marked "metoda kasowa", with
// a buyer status and payments; status "" records none
func cashDomestic(t *testing.T, status string, payments ...Payment) Inputs {
	t.Helper()
	in := accrualDomestic(t)
	for i := range in.Settings.Periods {
		in.Settings.Periods[i].VATMethod = VATCash
	}
	in.Sales[1].Invoice.CashMethod = true
	if status != "" {
		in.Sales[1].BuyerStatus = &BuyerStatus{Schema: SchemaBuyerStatus, Invoice: "FV/2026/10/007", NIP: "5260250274",
			ForDate: mustDate("2026-10-31"), AskedOn: mustDate("2026-11-02"), Status: status}
	}
	in.Payments = payments
	return in
}

func portions(s Sale) []string {
	var out []string
	for _, p := range s.VAT {
		out = append(out, portionText(p))
	}
	return out
}

// each payment is taxed in its month for its share of the gross; nothing at
// completion
func TestDomesticCash_Payments(t *testing.T) {
	l := Replay(cashDomestic(t, BuyerActive, plnPay("FV/2026/10/007", "2026-11-10", "1000.00", 1), plnPay("FV/2026/10/007", "2026-12-04", "875.00", 2)), nil, nil)
	assert.NotContains(t, problemTexts(l), "FV/2026/10/007")
	s := saleOf(t, l, "FV/2026/10/007")
	assert.Equal(t, []string{
		"2026-11-10 payment 853.33 23:533.33/122.67 8:266.67/21.33 5:53.33/2.67",
		"2026-12-04 payment 746.67 23:466.67/107.33 8:233.33/18.67 5:46.67/2.33",
	}, portions(s))
	oct, _ := l.VAT(october)
	assert.Empty(t, oct.Rows, "nothing at completion under the cash method")
	nov, _ := l.VAT(NewMonth(2026, 11))
	require.Len(t, nov.Rows, 1)
	assert.Equal(t, "payment 2026-11-10 2026-10-31", nov.Rows[0].Cause+" "+nov.Rows[0].TaxPoint.String()+" "+nov.Rows[0].SaleDate.String(), "the invoice's own sale date")
	assert.Equal(t, "123", nov.P20.StringFixed(0))
}

// a payment before the service ends is taxed on receipt as well
func TestDomesticCash_PaidBeforeCompletion(t *testing.T) {
	in := cashDomestic(t, BuyerActive, plnPay("FV/2026/10/007", "2026-10-28", "1875.00", 1))
	in.Sales[1].Invoice.IssueDate = mustDate("2026-10-25")
	in.Sales[1].Invoice.ServicePeriod = Period{From: mustDate("2026-10-01"), To: mustDate("2026-11-30")}
	in.Sales[1].BuyerStatus.ForDate = mustDate("2026-11-30")
	l := Replay(in, nil, nil)
	assert.Equal(t, []string{"2026-10-28 payment 1600.00 23:1000.00/230.00 8:500.00/40.00 5:100.00/5.00"}, portions(saleOf(t, l, "FV/2026/10/007")))
}

// a czynny buyer who never pays: no row, however far the books go
func TestDomesticCash_ActiveBuyerNeverPaid(t *testing.T) {
	in := cashDomestic(t, BuyerActive)
	in.ZUS = append(in.ZUS, ZUSPayment{Date: mustDate("2027-06-10"), ForMonth: NewMonth(2027, 5), Social: NewMoney(dec("1")), LabourFund: NewMoney(dec("0")), Health: NewMoney(dec("1"))})
	l := Replay(in, nil, nil)
	assert.Empty(t, saleOf(t, l, "FV/2026/10/007").VAT)
}

// a buyer that is not a czynny VAT payer: what is unpaid on day 180 (the
// service end counting as day 1) is taxed then, and later payments add
// nothing
func TestDomesticCash_Day180(t *testing.T) {
	l := Replay(cashDomestic(t, BuyerExempt,
		plnPay("FV/2026/10/007", "2026-11-10", "937.50", 1),
		plnPay("FV/2026/10/007", "2027-05-10", "937.50", 2)), nil, nil)
	assert.Equal(t, []string{
		"2026-11-10 payment 800.00 23:500.00/115.00 8:250.00/20.00 5:50.00/2.50",
		"2027-04-28 cap 800.00 23:500.00/115.00 8:250.00/20.00 5:50.00/2.50",
	}, portions(saleOf(t, l, "FV/2026/10/007")), "day 180 is 28 April 2027, the payment after it adds nothing")
	apr, _ := l.VAT(NewMonth(2027, 4))
	require.Len(t, apr.Rows, 1)
	assert.Equal(t, "cap", apr.Rows[0].Cause)
	_, asks := l.buyerStatusStep(NewDate(2027, 6, 1))
	assert.False(t, asks, "the status is recorded")
}

// day 180 waits until the books reach its month
func TestDomesticCash_Day180Waits(t *testing.T) {
	l := Replay(cashDomestic(t, BuyerNotRegistered, plnPay("FV/2026/10/007", "2026-11-10", "937.50", 1)), nil, nil)
	assert.Len(t, saleOf(t, l, "FV/2026/10/007").VAT, 1, "the books end long before day 180")
}

// no status recorded: paid before day 180 it needs none; unpaid at day 180
// the buyer is treated as not a czynny payer, with a warning
func TestDomesticCash_NoStatus(t *testing.T) {
	l := Replay(cashDomestic(t, "", plnPay("FV/2026/10/007", "2026-11-10", "1875.00", 1)), nil, nil)
	assert.Len(t, saleOf(t, l, "FV/2026/10/007").VAT, 1)
	_, asks := l.buyerStatusStep(NewDate(2027, 6, 1))
	assert.False(t, asks, "paid in full: the status changes nothing")

	l = Replay(cashDomestic(t, "", plnPay("FV/2026/10/007", "2027-05-10", "100.00", 1)), nil, nil)
	assert.Equal(t, []string{"2027-04-28 cap 1600.00 23:1000.00/230.00 8:500.00/40.00 5:100.00/5.00"}, portions(saleOf(t, l, "FV/2026/10/007")))
	step, asks := l.buyerStatusStep(NewDate(2027, 6, 1))
	require.True(t, asks)
	assert.Equal(t, []string{"invoice FV/2026/10/007: no white-list status of its buyer for 2026-10-31 is recorded, so its unpaid rest is taxed on day 180, 2027-04-28, as for a buyer that is not a czynny VAT payer"}, step.Why)
	assert.Equal(t, []string{"aga books buyer-status FV/2026/10/007"}, step.Commands)

	// a status saying active arrives: day 180 is gone, from April's figures
	// too, which a closed April then shows as its difference
	withStatus := cashDomestic(t, BuyerActive, plnPay("FV/2026/10/007", "2027-05-10", "100.00", 1))
	s := saleOf(t, Replay(withStatus, nil, nil), "FV/2026/10/007")
	assert.True(t, s.domesticIn(NewMonth(2027, 4)).IsZero())
	assert.Equal(t, []string{"2027-05-10 payment 85.33 23:53.33/12.27 8:26.67/2.13 5:5.33/0.27"}, portions(s), "an active buyer's late payment is taxed when paid")
}

// a payment found later, from before day 180: its own month gains a row and
// day 180's month loses part of its rest
func TestDomesticCash_LatePaymentMovesTwoMonths(t *testing.T) {
	before := saleOf(t, Replay(cashDomestic(t, BuyerExempt, plnPay("FV/2026/10/007", "2027-05-10", "1.00", 9)), nil, nil), "FV/2026/10/007")
	after := saleOf(t, Replay(cashDomestic(t, BuyerExempt, plnPay("FV/2026/10/007", "2027-02-10", "1875.00", 1), plnPay("FV/2026/10/007", "2027-05-10", "1.00", 9)), nil, nil), "FV/2026/10/007")
	assert.Equal(t, "1600.00", NewMoney(before.domesticIn(NewMonth(2027, 4)).Net()).StringFixed(2))
	assert.True(t, after.domesticIn(NewMonth(2027, 4)).IsZero(), "paid in full before day 180")
	assert.Equal(t, "1600.00", NewMoney(after.domesticIn(NewMonth(2027, 2)).Net()).StringFixed(2))
}

// the settings of the service-end month decide: a resignation from the cash
// method later leaves the sale on it
func TestDomesticCash_ResignationLater(t *testing.T) {
	in := cashDomestic(t, BuyerActive, plnPay("FV/2026/10/007", "2026-11-10", "1875.00", 1))
	acc := in.Settings.Periods[len(in.Settings.Periods)-1]
	acc.From, acc.VATMethod = NewMonth(2026, 11), VATAccrual
	in.Settings.Periods = append(in.Settings.Periods, acc)
	l := Replay(in, nil, nil)
	assert.Equal(t, []string{"2026-11-10 payment 1600.00 23:1000.00/230.00 8:500.00/40.00 5:100.00/5.00"}, portions(saleOf(t, l, "FV/2026/10/007")))
}

// in a quarter filed quarterly a cash payment of its first month is a row of
// that month's ledger and part of the quarter's declaration
func TestDomesticCash_Quarter(t *testing.T) {
	in := cashDomestic(t, BuyerActive, plnPay("FV/2026/10/007", "2026-11-10", "1875.00", 1))
	q := in.Settings.Periods[len(in.Settings.Periods)-1]
	q.From, q.VATFiling = october, VATFilingQuarterly
	in.Settings.Periods = append(in.Settings.Periods, q)
	in.ZUS = append(in.ZUS, ZUSPayment{Date: mustDate("2027-01-10"), ForMonth: NewMonth(2026, 12), Social: NewMoney(dec("1")), LabourFund: NewMoney(dec("0")), Health: NewMoney(dec("1"))})
	l := Replay(in, nil, nil)
	nov, _ := l.VAT(NewMonth(2026, 11))
	assert.True(t, nov.LedgerOnly())
	require.Len(t, nov.Rows, 1)
	dec, _ := l.VAT(NewMonth(2026, 12))
	require.NotNil(t, dec.Quarter)
	assert.Equal(t, "1000 230 275", dec.P19.StringFixed(0)+" "+dec.P20.StringFixed(0)+" "+dec.P38.StringFixed(0))
}

// "metoda kasowa" on a domestic invoice must say what the settings of its
// service-end month say
func TestDomesticCash_Marker(t *testing.T) {
	in := cashDomestic(t, BuyerActive)
	in.Sales[1].Invoice.CashMethod = false
	assert.Contains(t, problemTexts(Replay(in, nil, nil)), `the settings of 2026-10 say vat_method cash, but the invoice is not marked "metoda kasowa" (P_16)`)

	in = accrualDomestic(t)
	in.Sales[1].Invoice.CashMethod = true
	assert.Contains(t, problemTexts(Replay(in, nil, nil)), `the invoice is marked "metoda kasowa" (P_16), but the settings of 2026-10 say vat_method accrual`)
}

// the VAT method and the PIT method split the same payments by their own
// rules: VAT by the gross per rate, kasowy PIT by the net
func TestDomesticCash_FourCombinations(t *testing.T) {
	pay := plnPay("FV/2026/10/007", "2026-11-10", "1000.00", 1)
	tests := []struct {
		vat, pit string
		want     []string
	}{
		{VATAccrual, PITAccrual, []string{"vat 2026-10 1600.00", "pit 2026-10 1600.00"}},
		{VATAccrual, PITCash, []string{"vat 2026-10 1600.00", "pit 2026-11 853.33"}},
		{VATCash, PITAccrual, []string{"vat 2026-11 853.33", "pit 2026-10 1600.00"}},
		{VATCash, PITCash, []string{"vat 2026-11 853.33", "pit 2026-11 853.33"}},
	}
	for _, tt := range tests {
		t.Run(tt.vat+"/"+tt.pit, func(t *testing.T) {
			in := cashDomestic(t, BuyerActive, pay)
			for i := range in.Settings.Periods {
				in.Settings.Periods[i].VATMethod = tt.vat
			}
			in.Sales[1].Invoice.CashMethod = tt.vat == VATCash
			if tt.pit == PITCash {
				in.PITMethods = []PITMethod{{Schema: SchemaPITMethod, Year: 2026, Method: PITCash, RecordedOn: mustDate("2026-02-10")}}
			}
			l := Replay(in, nil, nil)
			s := saleOf(t, l, "FV/2026/10/007")
			var got []string
			for _, p := range s.VAT {
				got = append(got, "vat "+p.Period.String()+" "+p.Amount.StringFixed(2))
			}
			if tt.pit == PITCash {
				for _, p := range s.PITPortions {
					got = append(got, "pit "+p.Period.String()+" "+p.Amount.StringFixed(2))
				}
			} else {
				got = append(got, "pit "+s.PITPeriod.String()+" "+s.Invoice.NetTotal.StringFixed(2))
			}
			assert.Equal(t, tt.want, got)
			assert.NotContains(t, strings.ToLower(problemTexts(l)), "fv/2026/10/007")
		})
	}
}

// aga next asks for the status of an unpaid cash-method sale once its
// services have ended, and says what day 180 does without it
func TestBuyerStatusStep(t *testing.T) {
	l := Replay(cashDomestic(t, "", plnPay("FV/2026/10/007", "2026-11-10", "100.00", 1)), nil, nil)
	_, asks := l.buyerStatusStep(NewDate(2026, 10, 30))
	assert.False(t, asks, "the services have not ended")
	step, asks := l.buyerStatusStep(NewDate(2026, 11, 20))
	require.True(t, asks)
	assert.Equal(t, []string{"invoice FV/2026/10/007: no white-list status of its buyer (NIP 5260250274) for 2026-10-31, the day its services ended, is recorded; unless the buyer was a czynny VAT payer then, the VAT still unpaid on 2027-04-28, day 180, is due on that day"}, step.Why)
	assert.Equal(t, []string{"aga books buyer-status FV/2026/10/007"}, step.Commands)

	accrual := Replay(accrualDomestic(t), nil, nil)
	_, asks = accrual.buyerStatusStep(NewDate(2026, 11, 20))
	assert.False(t, asks, "on accrual the status changes nothing")
}
