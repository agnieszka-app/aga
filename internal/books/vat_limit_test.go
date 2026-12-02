package books

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// polishSale is validExempt as one line of net, numbered number, for the
// services of from to to, issued on to: exempt, or at 23% when taxed
func polishSale(t *testing.T, number, from, to, net string, taxed bool) SaleInvoice {
	t.Helper()
	inv := validExempt(t)
	inv.Number, inv.IssueDate = number, mustDate(to)
	inv.ServicePeriod = Period{From: mustDate(from), To: mustDate(to)}
	n := NewMoney(dec(net))
	inv.Items = []InvoiceItem{{Name: "Software development", Quantity: NewFraction(dec("1")), Unit: "service", NetPrice: n}}
	inv.NetTotal = n
	if taxed {
		inv.VATTreatment = VATDomestic
		inv.Items[0].VATRate = "23"
		vat := NewMoney(RoundGrosze(dec(net).Mul(dec("0.23"))))
		gross := NewMoney(n.Add(vat.Decimal))
		inv.VAT = []RateVAT{{Rate: "23", Net: n, VAT: vat}}
		inv.GrossTotal = &gross
	}
	return inv
}

// limitBooks are testInputs with the records and the Polish sales
func limitBooks(t *testing.T, records []VATStatus, sales ...SaleInvoice) Inputs {
	t.Helper()
	in := testInputs(t)
	accrual(&in)
	in.VATStatuses = records
	for _, s := range sales {
		in = withSale(in, s)
	}
	return in
}

// exemptKOR corrects exempt sale number (October, issued 2026-10-31) on day
func exemptKOR(number, corrects, day, cause, before, after string) SaleCorrection {
	return SaleCorrection{Schema: SchemaSaleCorrection, Number: number, IssueDate: mustDate(day), BookedOn: mustDate(day), KSeFNumber: "K-" + number,
		Corrects: CorrectedSale{Number: corrects, IssueDate: mustDate("2026-10-31"), KSeFNumber: "K-" + corrects, Period: october},
		Cause:    cause, Reason: "test", Currency: "PLN",
		Items:  []CorrectionItem{{Item: 1, NetBefore: NewMoney(dec(before)), NetAfter: NewMoney(dec(after))}},
		Source: Source{File: "documents/sales/2026/" + FileStem(number) + ".xml", SHA256: testSHA}}
}

func withKSeFOf(in Inputs, numbers ...string) Inputs {
	for _, n := range numbers {
		in.KSeF = append(in.KSeF, KSeFNumber{Schema: SchemaKSeFNumber, Invoice: n, KSeFNumber: "K-" + n, RecordedOn: mustDate("2026-10-06")})
	}
	return in
}

func TestVATStatusMismatch(t *testing.T) {
	l := Replay(limitBooks(t, nil, polishSale(t, "FV/1", "2026-10-01", "2026-10-31", "1000.00", false)), nil, nil)
	assert.Contains(t, problemsOfKindText(l, KindVATStatusMismatch),
		"exempt under art. 113, but 2026-10-31, the day its services end, is not a day of the exemption (active: no VAT status is recorded): either the VAT status is missing a record (aga books vat-status), or the invoice needed VAT: correct it to zero (for an invoice aga issued: aga invoice correct FV/1 --zero --reason ...) and issue it again (aga invoice new)")

	exempt := []VATStatus{exemptFrom("2026-01-01")}
	l = Replay(limitBooks(t, exempt, polishSale(t, "FV/2", "2026-10-01", "2026-10-31", "1000.00", true)), nil, nil)
	assert.Contains(t, problemsOfKindText(l, KindVATStatusMismatch),
		"carries Polish VAT, but 2026-10-31, the day its services end, is a day of the exemption (exempt from 2026-01-01)")

	resigned := []VATStatus{exemptFrom("2026-01-01"), activeFrom("2026-11-01", VATCauseResigned)}
	l = Replay(limitBooks(t, resigned,
		polishSale(t, "FV/3", "2026-10-01", "2026-10-31", "1000.00", true),
		polishSale(t, "FV/4", "2026-11-01", "2026-11-30", "1000.00", true),
		polishSale(t, "FV/5", "2026-11-01", "2026-11-30", "1000.00", false),
	), nil, nil)
	got := problemsOfKind(l, KindVATStatusMismatch)
	require.Len(t, got, 2)
	assert.Equal(t, "invoice FV/3", got[0].Subject, "taxed on the last exempt day")
	assert.Equal(t, "invoice FV/5", got[1].Subject, "exempt after giving it up, which has no mixed day")
	assert.Contains(t, got[1].Message, "active from 2026-11-01 (resigned)")

	l = Replay(limitBooks(t, exempt, validInvoice(t)), nil, nil)
	assert.Empty(t, problemsOfKind(l, KindVATStatusMismatch), "np sales take no notice of the status")
}

// the day the limit is passed: any of its sales that fits could have been
// first, so either choice is lawful, both exempt is not
func TestVATLimit_MixedDay(t *testing.T) {
	big := polishSale(t, "FV/1", "2026-10-01", "2026-10-31", "239000.00", false)
	a := func(taxed bool) SaleInvoice {
		return polishSale(t, "FV/A", "2026-11-01", "2026-11-30", "600.00", taxed)
	}
	b := func(taxed bool) SaleInvoice {
		return polishSale(t, "FV/B", "2026-11-01", "2026-11-30", "800.00", taxed)
	}

	l := Replay(limitBooks(t, []VATStatus{exemptFrom("2026-01-01")}, big, a(false), b(false)), nil, nil)
	assert.Equal(t, "VAT limit 2026", problemsOfKind(l, KindVATLimitExceeded)[0].Subject)
	assert.Contains(t, problemsOfKindText(l, KindVATLimitExceeded),
		"the exempt sales completed on 2026-11-30 (FV/A, FV/B) take the year's domestic sales from 239000.00 to 240400.00 PLN, above the limit of 240000.00 PLN for 2026 (art. 113 ust. 1): the exemption ends with the sale that passes it (ust. 5). Record that from the day: aga books vat-status --from 2026-11-30 --active --cause limit")

	loss := []VATStatus{exemptFrom("2026-01-01"), activeFrom("2026-11-30", VATCauseLimit)}
	for name, sales := range map[string][]SaleInvoice{
		"A first, exempt": {big, a(false), b(true)},
		"B first, exempt": {big, a(true), b(false)},
		"both taxed":      {big, a(true), b(true)},
	} {
		t.Run(name, func(t *testing.T) {
			l := Replay(limitBooks(t, loss, sales...), nil, nil)
			assert.Empty(t, problemsOfKind(l, KindVATLimitExceeded))
			assert.Empty(t, problemsOfKind(l, KindVATStatusMismatch))
		})
	}
	l = Replay(limitBooks(t, loss, big, a(false), b(false)), nil, nil)
	assert.NotEmpty(t, problemsOfKind(l, KindVATLimitExceeded), "both exempt do not fit, record or not")

	np := validInvoice(t)
	l = Replay(limitBooks(t, []VATStatus{exemptFrom("2026-01-01")}, big, np), nil, nil)
	assert.Equal(t, "239000.00", l.LimitCount(2026).StringFixed(2), "np sales are never counted")
}

// a return in June counts the taxed months before it
func TestVATLimit_ReturnAfterTaxedMonths(t *testing.T) {
	records := []VATStatus{returnFrom("2026-06-01")}
	taxed := polishSale(t, "FV/1", "2026-03-01", "2026-03-31", "239500.00", true)
	exempt := polishSale(t, "FV/2", "2026-06-01", "2026-06-30", "1000.00", false)
	l := Replay(limitBooks(t, records, taxed, exempt), nil, nil)
	assert.Contains(t, problemsOfKindText(l, KindVATLimitExceeded), "take the year's domestic sales from 239500.00 to 240500.00 PLN")
}

// a sale booked later that completed earlier pushes an invoice already
// issued over the limit
func TestVATLimit_LaterBookedEarlierSale(t *testing.T) {
	records := []VATStatus{exemptFrom("2026-01-01")}
	x := polishSale(t, "FV/X", "2026-10-01", "2026-10-31", "239000.00", false)
	y := polishSale(t, "FV/Y", "2026-11-01", "2026-11-30", "800.00", false)
	l := Replay(limitBooks(t, records, x, y), nil, nil)
	assert.Empty(t, problemsOfKind(l, KindVATLimitExceeded))

	z := polishSale(t, "FV/Z", "2026-11-01", "2026-11-15", "500.00", false)
	l = Replay(limitBooks(t, records, x, y, z), nil, nil)
	assert.Contains(t, problemsOfKindText(l, KindVATLimitExceeded), "the exempt sales completed on 2026-11-30 (FV/Y) take the year's domestic sales from 239500.00 to 240300.00 PLN")
}

// corrections count by cause: a mistake on the sale's day, a later cause on
// its own day
func TestVATLimit_CorrectionsByCause(t *testing.T) {
	records := []VATStatus{exemptFrom("2026-01-01")}
	x := polishSale(t, "FV/X", "2026-10-01", "2026-10-31", "239000.00", false)
	y := polishSale(t, "FV/Y", "2026-11-01", "2026-11-30", "1500.00", false)

	in := withKSeFOf(limitBooks(t, records, x, y), "FV/X", "FV/Y")
	l := Replay(in, nil, nil)
	require.NotEmpty(t, problemsOfKind(l, KindVATLimitExceeded))

	mistake := in
	mistake.SaleCorrections = []SaleCorrection{exemptKOR("KOR/1", "FV/X", "2026-12-10", CauseMistake, "239000.00", "238000.00")}
	l = Replay(mistake, nil, nil)
	assert.Empty(t, problemTexts(l), "a mistake corrects the sale's own day: 238000 + 1500 fits")
	assert.Equal(t, "239500.00", l.LimitCount(2026).StringFixed(2))

	later := in
	later.SaleCorrections = []SaleCorrection{exemptKOR("KOR/2", "FV/X", "2026-12-10", CauseLater, "239000.00", "238000.00")}
	l = Replay(later, nil, nil)
	assert.NotEmpty(t, problemsOfKind(l, KindVATLimitExceeded), "a later discount counts on 2026-12-10, after the day that passed the limit")
	assert.Equal(t, "239500.00", l.LimitCount(2026).StringFixed(2), "the year ends the same")

	// a discount granted in January lowers January, never last year
	jan := in
	jan.SaleCorrections = []SaleCorrection{exemptKOR("KOR/3", "FV/X", "2027-01-15", CauseLater, "239000.00", "238000.00")}
	l = Replay(jan, nil, nil)
	assert.Equal(t, "240500.00", l.LimitCount(2026).StringFixed(2))
	assert.Equal(t, "-1000.00", l.LimitCount(2027).StringFixed(2))
}

// the way out: the record from the day, the exempt sale that no longer
// fits corrected to zero, and issued again with VAT
func TestVATLimit_WayOut(t *testing.T) {
	x := polishSale(t, "FV/X", "2026-10-01", "2026-10-31", "239000.00", false)
	y := polishSale(t, "FV/Y", "2026-11-01", "2026-11-30", "1500.00", false)
	y2 := polishSale(t, "FV/Y2", "2026-11-01", "2026-11-30", "1500.00", true)
	in := withKSeFOf(limitBooks(t, []VATStatus{exemptFrom("2026-01-01"), activeFrom("2026-11-30", VATCauseLimit)}, x, y, y2), "FV/X", "FV/Y", "FV/Y2")
	zero := exemptKOR("KOR/1", "FV/Y", "2026-12-02", CauseMistake, "1500.00", "0.00")
	zero.Corrects.IssueDate = mustDate("2026-11-30")
	zero.Corrects.Period = NewMonth(2026, time.November)
	in.SaleCorrections = []SaleCorrection{zero}
	l := Replay(in, nil, nil)
	assert.Empty(t, problemTexts(l), "a clean replay")
	assert.Equal(t, "240500.00", l.LimitCount(2026).StringFixed(2), "the taxed sale counts, the one corrected to zero does not")
}

func TestVATLimit_StartYearAndOpening(t *testing.T) {
	started := exemptFrom("2026-07-01")
	b := mustDate("2026-07-01")
	started.BusinessStart = &b
	in := limitBooks(t, []VATStatus{started}, polishSale(t, "FV/1", "2026-08-01", "2026-08-31", "121000.00", false))
	in.Opening = &Opening{Schema: SchemaOpening, Start: NewMonth(2026, time.July)}
	l := Replay(in, nil, nil)
	assert.Contains(t, problemsOfKindText(l, KindVATLimitExceeded), "above the limit of 120986.30 PLN for 2026 (art. 113 ust. 9, prorated)")

	ytd := NewMoney(dec("239500.00"))
	in = limitBooks(t, []VATStatus{exemptFrom("2026-07-01")}, polishSale(t, "FV/1", "2026-07-01", "2026-07-31", "1000.00", false))
	in.Opening = &Opening{Schema: SchemaOpening, Start: NewMonth(2026, time.July), DomesticSalesYTD: &ytd}
	l = Replay(in, nil, nil)
	assert.Contains(t, problemsOfKindText(l, KindVATLimitExceeded), "take the year's domestic sales from 239500.00 to 240500.00 PLN")
	entries := l.LimitEntries(2026)
	require.NotEmpty(t, entries)
	assert.Equal(t, "2026-06-30", entries[0].Day.String(), "the sales before the books, before every day of them")
}

func TestVATLimit_PreviousYear(t *testing.T) {
	from2025 := func(in *Inputs) { in.Settings.Periods[0].From = NewMonth(2025, time.January) }
	prev := polishSale(t, "FV/2025", "2025-06-01", "2025-06-30", "250000.00", true)
	in := limitBooks(t, []VATStatus{returnFrom("2026-01-01")}, prev)
	from2025(&in)
	l := Replay(in, nil, nil)
	assert.Contains(t, problemsOfKindText(l, KindVATStatusInvalid),
		"the books hold 2025 with domestic sales of 250000.00 PLN, above 240000.00 PLN: art. 113 ust. 1 exempts in 2026 only when the sales of the year before did not pass it")

	// the 2026 rule: lost by the limit in 2025, back in May 2026 when 2025
	// stayed within 240 000
	rule := func(net string) *Ledger {
		in := limitBooks(t, []VATStatus{exemptFrom("2025-01-01"), activeFrom("2025-10-14", VATCauseLimit), returnFrom("2026-05-01")},
			polishSale(t, "FV/2025", "2025-10-01", "2025-10-14", net, true))
		from2025(&in)
		return Replay(in, nil, nil)
	}
	assert.Empty(t, problemsOfKind(rule("230000.00"), KindVATStatusInvalid))
	assert.Contains(t, problemsOfKindText(rule("245000.00"), KindVATStatusInvalid), "the books hold 2025 with domestic sales of 245000.00 PLN, above 240000.00 PLN")

	l = Replay(limitBooks(t, []VATStatus{returnFrom("2026-01-01")}), nil, nil)
	assert.Empty(t, problemsOfKind(l, KindVATStatusInvalid), "books from 2026 do not hold 2025: nothing to check")
}
