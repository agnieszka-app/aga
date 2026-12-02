package books

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// flatRates gives currency one rate on every weekday from September to
// December 2026
func flatRates(currency, rate string) FXRates {
	f := FXRates{Schema: SchemaFXRates, Source: "nbp", Currency: currency, Covered: Period{From: mustDate("2026-09-01"), To: mustDate("2026-12-31")}}
	n := 0
	for day := f.Covered.From; !day.After(f.Covered.To); day = day.AddDays(1) {
		if wd := day.Time().Weekday(); wd == time.Saturday || wd == time.Sunday {
			continue
		}
		n++
		f.Rates = append(f.Rates, FXRate{Table: tableNo(n), EffectiveDate: day, Rate: NewRate(dec(rate))})
	}
	return f
}

// npSale is a September invoice of net in currency to buyer, issued and
// imported as testInputs' invoice
func npSale(t *testing.T, number, currency, net string, buyer Buyer, np string) StoredSale {
	t.Helper()
	inv := validInvoice(t)
	inv.Number, inv.Currency, inv.Buyer, inv.NP = number, currency, buyer, np
	inv.Items = []InvoiceItem{{Name: "Work", Quantity: NewFraction(dec("1")), Unit: "service", NetPrice: NewMoney(dec(net))}}
	inv.NetTotal = NewMoney(dec(net))
	return StoredSale{Invoice: inv, Meta: ImportMeta{Schema: SchemaImportMeta, Invoice: number, ImportedOn: mustDate("2026-10-06"), SourceFile: "FV.pdf"}}
}

// npInputs is September with testInputs' invoice to a Lithuanian buyer in
// EUR (np II) and five more: to a US buyer without a tax ID in USD, a UK
// buyer with one in GBP, a Swiss one in CHF, a German buyer the invoice
// writes np I, and the Lithuanian buyer again in USD
func npInputs(t *testing.T) Inputs {
	t.Helper()
	in := testInputs(t)
	for i := range in.Settings.Periods {
		in.Settings.Periods[i].JPKGTU = &[]string{}
	}
	in.Sales = append(in.Sales,
		npSale(t, "FV/2026/09/002", "USD", "1000", Buyer{Name: "Example Inc.", Country: "US"}, ""),
		npSale(t, "FV/2026/09/003", "GBP", "500", Buyer{Name: "Example Ltd", Country: "GB", TaxID: "GB123456789"}, ""),
		npSale(t, "FV/2026/09/004", "CHF", "200", Buyer{Name: "Beispiel AG", Country: "CH", TaxID: "CHE123456789"}, ""),
		npSale(t, "FV/2026/09/005", "EUR", "300", Buyer{Name: "Example GmbH", Country: "DE", VATID: "DE123456789"}, NPI),
		npSale(t, "FV/2026/09/006", "USD", "100", Buyer{Name: "UAB Example", Country: "LT", VATID: "LT123456789"}, ""),
	)
	in.FX = append(in.FX, flatRates("USD", "4.0000"), flatRates("GBP", "5.0000"), flatRates("CHF", "4.5000"))
	return in
}

func rowOf(t *testing.T, rows []JPKRow, invoice string) JPKRow {
	t.Helper()
	for _, r := range rows {
		if r.Invoice == invoice {
			return r
		}
	}
	t.Fatalf("no row of %s", invoice)
	return JPKRow{}
}

func TestVAT_NPIAndNPII(t *testing.T) {
	l := Replay(npInputs(t), nil, nil)
	require.Empty(t, joinProblems(l.Problems))
	v, ue := l.VAT(september)
	require.Len(t, v.Rows, 6)

	row := func(invoice string) string {
		r := rowOf(t, v.Rows, invoice)
		return fmt.Sprint(r.NPKind(), " ", r.BuyerCountry, " ", r.BuyerVATID, " ", r.K11.StringFixed(2), " ", r.K12.StringFixed(2))
	}
	assert.Equal(t, "II LT 123456789 21014.50 21014.50", row("FV/2026/09/001"))
	assert.Equal(t, "I US  4000.00 0.00", row("FV/2026/09/002"), "no tax ID")
	assert.Equal(t, "I GB GB123456789 2500.00 0.00", row("FV/2026/09/003"), "a tax ID as given")
	assert.Equal(t, "I CH CHE123456789 900.00 0.00", row("FV/2026/09/004"), "a Swiss UID keeps its CH")
	assert.Equal(t, "I DE 123456789 1260.87 0.00", row("FV/2026/09/005"), "an EU VAT ID written np I: K_11 only")
	assert.Equal(t, "II LT 123456789 400.00 400.00", row("FV/2026/09/006"))

	assert.Equal(t, "30075", v.P11.StringFixed(0), "every np row")
	assert.Equal(t, NewWholePLN(dec("21414.50")).StringFixed(0), v.P12.StringFixed(0), "np II only")
	require.Len(t, ue.Services, 1, "VAT-UE lists the EU buyer only, once for both currencies")
	assert.Equal(t, "LT 123456789 "+NewWholePLN(dec("21414.50")).StringFixed(0), ue.Services[0].Country+" "+ue.Services[0].VATID+" "+ue.Services[0].Amount.StringFixed(0))
	assert.Equal(t, "odwrotne obciążenie", VATTreatmentName(l.Sales[1].Invoice.VATTreatment), "np I is reverse charge too (P_18)")

	model, err := l.JPKV7MModel(september)
	require.NoError(t, err)
	sales := map[string]JPKV7MSale{}
	for _, s := range model.Ledger.Sales {
		sales[s.Document] = s
	}
	ids := func(n string) string {
		return sales[n].CountryCode + " " + sales[n].TaxID + " " + sales[n].K11.StringFixed(2) + " " + sales[n].K12.StringFixed(2)
	}
	assert.Equal(t, "LT 123456789 21014.50 21014.50", ids("FV/2026/09/001"))
	assert.Equal(t, " BRAK 4000.00 0.00", ids("FV/2026/09/002"), "BRAK without a tax ID")
	assert.Equal(t, "GB GB123456789 2500.00 0.00", ids("FV/2026/09/003"))
	assert.Equal(t, "CH CHE123456789 900.00 0.00", ids("FV/2026/09/004"))
	assert.Equal(t, "DE 123456789 1260.87 0.00", ids("FV/2026/09/005"))
	assert.Equal(t, v.P12, model.Declaration.P12)
	assertDeclarationMatchesRows(t, model)

	rows, warnings, err := l.EWPRowsOf(2026)
	require.NoError(t, err)
	assert.Empty(t, warnings)
	ewp := map[string]string{}
	for _, r := range rows {
		ewp[r.K4] = r.K6 + " " + r.K7
	}
	assert.Equal(t, map[string]string{
		"FV/2026/09/001": "LT 123456789", "FV/2026/09/002": " ", "FV/2026/09/003": "GB GB123456789",
		"FV/2026/09/004": "CH CHE123456789", "FV/2026/09/005": "DE 123456789", "FV/2026/09/006": "LT 123456789",
	}, ewp)

	export := map[string]string{}
	for _, m := range l.RegisterYear(2026, EntryDateImport).Months {
		for _, line := range m.Entries {
			export[line.Document] = line.BuyerTaxID
		}
	}
	assert.Equal(t, "CHE123456789", export["FV/2026/09/004"])
	assert.Equal(t, "", export["FV/2026/09/002"])
	assert.Equal(t, "DE123456789", export["FV/2026/09/005"], "an EU VAT ID with its country code")
}

// the rows of a month with np I sales are stored with "np": "I", and an np
// II row exactly as before
func TestVAT_NPIRowJSON(t *testing.T) {
	l := Replay(npInputs(t), nil, nil)
	v, _ := l.VAT(september)
	b, err := rowOf(t, v.Rows, "FV/2026/09/002").MarshalJSON()
	require.NoError(t, err)
	assert.Contains(t, string(b), `"k_12":"0.00","np":"I"}`)
	b, err = rowOf(t, v.Rows, "FV/2026/09/001").MarshalJSON()
	require.NoError(t, err)
	assert.NotContains(t, string(b), `"np"`)
	assert.True(t, strings.HasSuffix(string(b), `"k_11":"21014.50","k_12":"21014.50"}`), string(b))
}

func TestPeriodShow_NPIRows(t *testing.T) {
	l := Replay(npInputs(t), nil, nil)
	var b strings.Builder
	WriteSummary(&b, l.Export(september))
	out := b.String()
	assert.Contains(t, out, "  US, no tax ID  Example Inc.  FV/2026/09/002  KSeF BFK  sale 2026-09-30  np I  K_11 4000.00, not in VAT-UE")
	assert.Contains(t, out, "  CH CHE123456789  Beispiel AG  FV/2026/09/004")
	assert.Contains(t, out, "  LT123456789  UAB Example  FV/2026/09/001")
}

// the close step of a month with np I sales says how many and where they
// go, and names VAT-UE only when the month has one
func TestNextSteps_NPIMonth(t *testing.T) {
	in := closableInputs(t)
	in.Sales[0] = npSale(t, "FV/2026/09/001", "EUR", "5000", Buyer{Name: "Example Inc.", Country: "US"}, "")
	l := Replay(in, nil, nil)
	step := stepTitled(t, l.NextSteps(mustDate("2026-10-07"), NextOptions{}), "File 2026-09")
	assert.Equal(t, "2026-09 is complete: PPE and DRA are due on 2026-10-20, JPK_V7M on 2026-10-25", step.Why[0], "no VAT-UE: np I only")
	assert.Contains(t, step.Why, "1 sale to a buyer outside the EU (np I): in JPK K_11, not in VAT-UE")

	in = closableInputs(t)
	in.Sales = append(in.Sales,
		npSale(t, "FV/2026/09/002", "EUR", "100", Buyer{Name: "Example Inc.", Country: "US"}, ""),
		npSale(t, "FV/2026/09/003", "EUR", "100", Buyer{Name: "Example Ltd", Country: "GB"}, ""))
	in.KSeF = append(in.KSeF, KSeFNumber{Invoice: "FV/2026/09/002", KSeFNumber: "K-2", RecordedOn: mustDate("2026-10-06")},
		KSeFNumber{Invoice: "FV/2026/09/003", KSeFNumber: "K-3", RecordedOn: mustDate("2026-10-06")})
	l = Replay(in, nil, nil)
	step = stepTitled(t, l.NextSteps(mustDate("2026-10-07"), NextOptions{}), "File 2026-09")
	assert.Equal(t, "2026-09 is complete: PPE and DRA are due on 2026-10-20, JPK_V7M and VAT-UE on 2026-10-25", step.Why[0], "the EU sale's VAT-UE")
	assert.Contains(t, step.Why, "2 sales to buyers outside the EU (np I): in JPK K_11, not in VAT-UE")
}

// the user's own books: the cash method, filed quarterly. An np I sale's row
// is in the month its service ends whenever it is paid (art. 109 ust. 3a
// applies art. 19a ust. 1-3 to art. 28b services, not art. 21), and the
// quarter's VAT-7K counts it in P_11, never in P_12
func TestVAT_NPIOnTheCashMethodQuarterly(t *testing.T) {
	in := quarterlyInputs(t)
	for i := range in.Settings.Periods {
		in.Settings.Periods[i].JPKGTU = &[]string{}
	}
	us := npSale(t, "FV/2026/10/001", "USD", "1000", Buyer{Name: "Example Inc.", Country: "US", TaxID: "12-3456789"}, "")
	us.Invoice.ServicePeriod = Period{From: mustDate("2026-10-01"), To: mustDate("2026-10-30")}
	us.Invoice.IssueDate, us.Meta.ImportedOn = mustDate("2026-10-30"), mustDate("2026-10-30")
	lt := npSale(t, "FV/2026/12/001", "EUR", "100", Buyer{Name: "UAB Example", Country: "LT", VATID: "LT123456789"}, "")
	lt.Invoice.ServicePeriod = Period{From: mustDate("2026-12-01"), To: mustDate("2026-12-31")}
	lt.Invoice.IssueDate, lt.Meta.ImportedOn = mustDate("2026-12-31"), mustDate("2027-01-05")
	in.Sales = append(in.Sales, us, lt)
	in.Payments = []Payment{{Schema: SchemaPayment, Invoice: "FV/2026/10/001", Date: mustDate("2026-12-10"), Amount: NewMoney(dec("1000")), Currency: "USD", Seq: 1}}
	in.FX = append(in.FX, flatRates("USD", "4.0000"), flatRates("EUR", "4.3000"))
	in.FX = in.FX[1:] // one EUR fetch: the flat one
	l := Replay(in, nil, nil)
	require.Empty(t, problemsOfKind(l, KindFXMissing))

	oct, ue := l.VAT(october)
	require.Len(t, oct.Rows, 1)
	assert.Equal(t, "I 2026-10-30 4000.00 0.00", oct.Rows[0].NPKind()+" "+oct.Rows[0].TaxPoint.String()+" "+oct.Rows[0].K11.StringFixed(2)+" "+oct.Rows[0].K12.StringFixed(2),
		"October's, though paid in December")
	assert.Empty(t, ue.Services)
	assert.Empty(t, l.npINotes(december))
	assert.Equal(t, []string{"1 sale to a buyer outside the EU (np I): in JPK K_11, not in VAT-UE"}, l.npINotes(october))

	dec, decUE := l.VAT(december)
	require.NotNil(t, dec.Quarter)
	assert.Equal(t, "4430 430", dec.P11.StringFixed(0)+" "+dec.P12.StringFixed(0), "the quarter's P_11 has both, P_12 the EU sale only")
	require.Len(t, decUE.Services, 1)
	model, err := l.JPKV7MModel(december)
	require.NoError(t, err)
	assert.Equal(t, "4430 430", model.Declaration.P11.StringFixed(0)+" "+model.Declaration.P12.StringFixed(0))
	q := QuarterFigures([]VATMonth{oct, {}, dec}, dec0())
	assert.Equal(t, "4430 430", q.P11.StringFixed(0)+" "+q.P12.StringFixed(0), "the VAT-7K from the snapshots' rows")
}

func dec0() WholePLN { return NewWholePLN(dec("0")) }

var december = NewMonth(2026, time.December)

// a closed month's K_11 change of an np I sale asks for a JPK korekta only,
// and so does a correction invoice of one landing in a closed month
func TestCorrections_NPIIsJPKOnly(t *testing.T) {
	in := closableInputs(t)
	in.Sales[0].Invoice.Buyer = Buyer{Name: "Example Inc.", Country: "US", TaxID: "12-3456789"}
	snap := closeMonth(t, Replay(in, nil, nil), september, "c1")
	changeAmount(&in, "4800")
	in.Corrections = []Correction{decide(CorrectOriginal)}
	l := Replay(in, nil, ClosedFrom([]PeriodExport{snap}))
	require.Empty(t, l.Problems)
	k := l.Export(october).KorektaNeeded
	require.Len(t, k, 1)
	assert.Equal(t, []string{DeclPPE, DeclJPK}, k[0].Declarations, "never VAT-UE")

	in, sep := closedSeptember(t)
	in.Sales[0].Invoice.Buyer = Buyer{Name: "Example Inc.", Country: "US"}
	sep = closeMonth(t, Replay(in, nil, nil), september, "c1")
	in.SaleCorrections = []SaleCorrection{validCorrection(t)}
	l = Replay(in, nil, ClosedFrom([]PeriodExport{sep}))
	ks := l.korekty()
	require.Len(t, ks, 1)
	assert.Equal(t, []string{DeclPPE, DeclJPK}, ks[0].Declarations)
	v2, err := l.Amend(september, "korekta filed")
	require.NoError(t, err)
	v2 = roundTrip(t, v2)
	require.Len(t, v2.VAT.Rows, 2)
	assert.Equal(t, "I -840.58 0.00", v2.VAT.Rows[1].NPKind()+" "+v2.VAT.Rows[1].K11.StringFixed(2)+" "+v2.VAT.Rows[1].K12.StringFixed(2), "the correction's row is np I")
	assert.Empty(t, v2.VATUE.Services)

	// an EU sale's change still asks for VAT-UE
	in = closableInputs(t)
	snap = closeMonth(t, Replay(in, nil, nil), september, "c1")
	changeAmount(&in, "4800")
	in.Corrections = []Correction{decide(CorrectOriginal)}
	l = Replay(in, nil, ClosedFrom([]PeriodExport{snap}))
	assert.Equal(t, []string{DeclPPE, DeclJPK, DeclVATUE}, l.Export(october).KorektaNeeded[0].Declarations)
}

// sales whose meaning 3a keeps or changes: an EL buyer stays np II in
// VAT-UE; a GB buyer with a vat_id, valid before, is np I now, out of VAT-UE
func TestVAT_KindsOfOlderInputs(t *testing.T) {
	in := testInputs(t)
	in.Sales[0].Invoice.Buyer = Buyer{Name: "Example AE", Country: "EL", VATID: "EL123456789"}
	l := Replay(in, nil, nil)
	_, ue := l.VAT(september)
	require.Len(t, ue.Services, 1)
	assert.Equal(t, "EL 123456789", ue.Services[0].Country+" "+ue.Services[0].VATID)

	in = testInputs(t)
	in.Sales[0].Invoice.Buyer = Buyer{Name: "Example Ltd", Country: "GB", VATID: "GB123"}
	for i := range in.Settings.Periods {
		in.Settings.Periods[i].JPKGTU = &[]string{}
	}
	l = Replay(in, nil, nil)
	require.Empty(t, l.Problems)
	v, ue := l.VAT(september)
	assert.Empty(t, ue.Services, "out of VAT-UE")
	assert.Equal(t, "I GB 123 0.00", v.Rows[0].NPKind()+" "+v.Rows[0].BuyerCountry+" "+v.Rows[0].BuyerVATID+" "+v.Rows[0].K12.StringFixed(2))
	model, err := l.JPKV7MModel(september)
	require.NoError(t, err)
	assert.Equal(t, "GB 123", model.Ledger.Sales[0].CountryCode+" "+model.Ledger.Sales[0].TaxID, "as JPK_V7M had it")
	assert.Equal(t, "0", v.P12.StringFixed(0))
}
