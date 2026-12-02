package books

import (
	"encoding/json"
	"strconv"
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestJPKV7MTaxID(t *testing.T) {
	for _, c := range []struct{ country, id, code, number string }{
		{"DE", "DE123456789", "DE", "123456789"},
		{"DE", "123456789", "DE", "123456789"}, // rows keep EU IDs without the prefix
		{"GR", "EL123456789", "EL", "123456789"},
		{"GR", "123456789", "EL", "123456789"}, // JPK_V7M has EL, never GR
		{"AT", "ATU 1234 5678", "AT", "U12345678"},
		{"PL", "1234563218", "PL", "1234563218"},
		{"US", "", "", "BRAK"},
		{"GB", "GB123456789", "GB", "GB123456789"},
	} {
		code, number := jpkV7MTaxID(c.country, c.id)
		assert.Equal(t, c.code+" "+c.number, code+" "+number, "%s %s", c.country, c.id)
	}
}

// gtuInputs is purchaseInputs with the GTU decision made: none applies
func gtuInputs(t *testing.T, purchases ...PurchaseInvoice) Inputs {
	t.Helper()
	in := purchaseInputs(t, purchases...)
	for i := range in.Settings.Periods {
		in.Settings.Periods[i].JPKGTU = &[]string{}
	}
	return in
}

// a month with your invoice to an EU buyer and two services bought from
// abroad: from the US (no tax number) and from Ireland
func TestJPKV7MModel_SalesAndImports(t *testing.T) {
	l := Replay(gtuInputs(t, decodePurchase(t, usPurchaseJSON), decodePurchase(t, iePurchaseJSON)), nil, nil)
	model, err := l.JPKV7MModel(september)
	require.NoError(t, err)
	v, _ := l.VAT(september)

	require.Len(t, model.Ledger.Sales, 3)
	own, us, ie := model.Ledger.Sales[0], model.Ledger.Sales[1], model.Ledger.Sales[2]
	assert.Equal(t, v.Rows[0].Invoice, own.Document)
	assert.Equal(t, v.Rows[0].BuyerCountry, own.CountryCode)
	assert.Equal(t, v.Rows[0].K11.StringFixed(2), own.K11.StringFixed(2))
	assert.Equal(t, own.K11, own.K12, "services taxed in the buyer's country are also K_12")
	assert.Empty(t, own.GTU)

	assert.Equal(t, " BRAK", us.CountryCode+" "+us.TaxID, "no tax number: no country, BRAK")
	assert.Equal(t, "BFK", us.Marker)
	assert.Equal(t, "756.24 173.94", us.K27.StringFixed(2)+" "+us.K28.StringFixed(2))
	assert.True(t, us.K29.IsZero() && us.K11.IsZero())
	assert.Equal(t, "IE 1234567T", ie.CountryCode+" "+ie.TaxID)
	assert.Equal(t, "84.06 19.33", ie.K29.StringFixed(2)+" "+ie.K30.StringFixed(2))

	require.Len(t, model.Ledger.Purchases, 2)
	for _, p := range model.Ledger.Purchases {
		assert.Equal(t, "BFK", p.Marker)
		assert.Empty(t, p.KSeFNumber)
	}
	assert.Equal(t, "84.06 19.33", model.Ledger.Purchases[1].K42.StringFixed(2)+" "+model.Ledger.Purchases[1].K43.StringFixed(2))

	// control sums are row sums to two decimals; the declaration rounds each
	// position to whole PLN, so they differ here
	assert.Equal(t, "193.27", model.Ledger.SalesVAT.StringFixed(2))
	assert.Equal(t, "193.27", model.Ledger.PurchaseVAT.StringFixed(2))
	assert.Equal(t, "193", model.Declaration.P38.StringFixed(0))

	d := model.Declaration
	assert.Equal(t, d.P11.Add(d.P27.Decimal).Add(d.P29.Decimal).String(), d.P37.String())
	assert.Equal(t, v.VATDue.String(), d.P51.String())
	assertDeclarationMatchesRows(t, model)
}

// each declaration position is its rows' sum rounded to whole PLN, and P_38
// is the output VAT of the sales rows
func assertDeclarationMatchesRows(t *testing.T, model JPKV7MModel) {
	t.Helper()
	sum := map[string]decimal.Decimal{}
	for _, s := range model.Ledger.Sales {
		for k, v := range map[string]Money{"k_11": s.K11, "k_12": s.K12, "k_27": s.K27, "k_28": s.K28, "k_29": s.K29, "k_30": s.K30} {
			sum[k] = sum[k].Add(v.Decimal)
		}
	}
	for _, p := range model.Ledger.Purchases {
		for k, v := range map[string]Money{"k_40": p.K40, "k_41": p.K41, "k_42": p.K42, "k_43": p.K43} {
			sum[k] = sum[k].Add(v.Decimal)
		}
	}
	d := model.Declaration
	for k, p := range map[string]WholePLN{"k_11": d.P11, "k_12": d.P12, "k_27": d.P27, "k_28": d.P28, "k_29": d.P29, "k_30": d.P30,
		"k_40": d.P40, "k_41": d.P41, "k_42": d.P42, "k_43": d.P43} {
		assert.Equal(t, NewWholePLN(sum[k]).String(), p.String(), "the P position of %s", k)
	}
	assert.Equal(t, d.P28.Add(d.P30.Decimal).String(), d.P38.String(), "P_38 = P_28 + P_30")
}

// a snapshot closed before import rows carried their marker gives the same
// ledger, so a month filed by hand does not look changed
func TestJPKV7MModel_SnapshotWithoutImportMarkers(t *testing.T) {
	l := Replay(gtuInputs(t, decodePurchase(t, usPurchaseJSON), decodePurchase(t, iePurchaseJSON)), nil, nil)
	v, _ := l.VAT(september)
	live := JPKV7MModelOf(september, v, nil)

	old := v
	old.ImportRows = append([]ImportRow(nil), v.ImportRows...)
	old.PurchaseRows = append([]PurchaseRow(nil), v.PurchaseRows...)
	for i := range old.ImportRows {
		old.ImportRows[i].KSeFMarker = ""
	}
	for i := range old.PurchaseRows {
		old.PurchaseRows[i].KSeFMarker = ""
	}
	_, liveLedger := live.Digests()
	_, oldLedger := JPKV7MModelOf(september, old, nil).Digests()
	assert.Equal(t, liveLedger, oldLedger)
}

func TestJPKV7MModel_GTU(t *testing.T) {
	in := gtuInputs(t, decodePurchase(t, iePurchaseJSON))
	l := Replay(in, nil, nil)
	none, err := l.JPKV7MModel(september)
	require.NoError(t, err)

	for i := range in.Settings.Periods {
		in.Settings.Periods[i].JPKGTU = &[]string{"GTU_12"}
	}
	l = Replay(in, nil, nil)
	gtu, err := l.JPKV7MModel(september)
	require.NoError(t, err)
	assert.Equal(t, []string{"GTU_12"}, gtu.Ledger.Sales[0].GTU, "your own invoice")
	assert.Empty(t, gtu.Ledger.Sales[1].GTU, "never on an import of services")

	noneDecl, noneLedger := none.Digests()
	gtuDecl, gtuLedger := gtu.Digests()
	assert.Equal(t, noneDecl, gtuDecl, "GTU is not in the declaration")
	assert.NotEqual(t, noneLedger, gtuLedger)

	for i := range in.Settings.Periods {
		in.Settings.Periods[i].JPKGTU = nil
	}
	_, err = Replay(in, nil, nil).JPKV7MModel(september)
	assert.ErrorContains(t, err, "has no jpk_gtu")
}

// the same books give the same digests; a header is not part of the model
func TestJPKV7MModel_DigestsAreStable(t *testing.T) {
	in := gtuInputs(t, decodePurchase(t, iePurchaseJSON))
	a, err := Replay(in, nil, nil).JPKV7MModel(september)
	require.NoError(t, err)
	b, err := Replay(in, nil, nil).JPKV7MModel(september)
	require.NoError(t, err)
	ad, al := a.Digests()
	bd, bl := b.Digests()
	assert.Equal(t, ad+al, bd+bl)
	assert.Len(t, ad, 64)
}

// a month with no activity is still a JPK_V7M, with P_38 and P_51 at 0
func TestJPKV7MModel_EmptyMonth(t *testing.T) {
	model := JPKV7MModelOf(september, VATMonth{VATDue: NewWholePLN(decimal.Zero)}, nil)
	assert.Empty(t, model.Ledger.Sales)
	assert.Empty(t, model.Ledger.Purchases)
	assert.Equal(t, "0.00 0.00", model.Ledger.SalesVAT.StringFixed(2)+" "+model.Ledger.PurchaseVAT.StringFixed(2))

	data, err := json.Marshal(model.Declaration)
	require.NoError(t, err)
	assert.JSONEq(t, `{"p_38":"0","p_51":"0"}`, string(data))
}

// a refund's term is part of the declaration, and only with a refund
func TestJPKV7MModel_RefundTerm(t *testing.T) {
	v := VATMonth{P53: NewWholePLN(dec("500")), P54: NewWholePLN(dec("300")), RefundDays: 40, P62: NewWholePLN(dec("200"))}
	assert.Equal(t, 40, JPKV7MModelOf(october, v, nil).Declaration.RefundDays)
	v.P54, v.P62 = NewWholePLN(decimal.Zero), NewWholePLN(dec("500"))
	assert.Zero(t, JPKV7MModelOf(october, v, nil).Declaration.RefundDays)

	a := JPKV7MModelOf(october, VATMonth{P54: NewWholePLN(dec("300")), RefundDays: 180}, nil)
	b := JPKV7MModelOf(october, VATMonth{P54: NewWholePLN(dec("300")), RefundDays: 40}, nil)
	ad, al := a.Digests()
	bd, bl := b.Digests()
	assert.NotEqual(t, ad, bd, "a new term is a declaration korekta")
	assert.Equal(t, al, bl, "and leaves the ledger as it was")
}

func TestJPKV7MPaths(t *testing.T) {
	file, record := JPKV7MPaths(october, 1)
	assert.Equal(t, "jpk/2026/JPK_V7M_2026-10.xml jpk/2026/JPK_V7M_2026-10.json", file+" "+record)
	file, record = JPKV7MPaths(october, 2)
	assert.Equal(t, "jpk/2026/JPK_V7M_2026-10.v2.xml jpk/2026/JPK_V7M_2026-10.v2.json", file+" "+record)

	m, v, ok := ParseJPKV7MRecordPath("jpk/2026/JPK_V7M_2026-10.v3.json")
	assert.True(t, ok)
	assert.Equal(t, "2026-10 3", m.String()+" "+strconv.Itoa(v))
	m, v, ok = ParseJPKV7MRecordPath("jpk/2026/JPK_V7M_2026-10.json")
	assert.True(t, ok && m == october && v == 1)
	for _, bad := range []string{"jpk/2027/JPK_V7M_2026-10.json", "jpk/2026/JPK_V7M_2026-10.v1.json", "jpk/2026/JPK_EWP_2026.json", "jpk/2026/JPK_V7M_2026-13.json", "jpk/2026/JPK_V7M_2026-10.xml"} {
		_, _, ok := ParseJPKV7MRecordPath(bad)
		assert.False(t, ok, bad)
	}
}

func v7mRecord(version int, status string, parts []string, declaration, ledger string) JPKV7MRecord {
	r := JPKV7MRecord{Schema: SchemaJPKV7M, Period: october, Version: version, Status: status, Parts: parts}
	for _, p := range parts {
		if p == PartDeclaration {
			r.DeclarationDigest = declaration
		} else {
			r.LedgerDigest = ledger
		}
	}
	return r
}

var bothParts = []string{PartDeclaration, PartLedger}

func TestJPKV7MNextVersion(t *testing.T) {
	l := &Ledger{JPKV7M: map[Month][]JPKV7MRecord{}}
	assert.Equal(t, 1, l.JPKV7MNextVersion(october), "nothing written")
	l.JPKV7M[october] = []JPKV7MRecord{v7mRecord(1, FilingGenerated, bothParts, "d1", "l1")}
	assert.Equal(t, 1, l.JPKV7MNextVersion(october), "the candidate is replaced")
	l.JPKV7M[october][0].Status = FilingFiled
	assert.Equal(t, 2, l.JPKV7MNextVersion(october), "a filed file is never rewritten")
	l.JPKV7M[october] = append(l.JPKV7M[october], v7mRecord(2, FilingGenerated, []string{PartLedger}, "", "l2"))
	assert.Equal(t, 2, l.JPKV7MNextVersion(october))
}

// each part's baseline is the last filed file that carried it; a candidate
// never is one
func TestJPKV7MBaseline_FromFiledFiles(t *testing.T) {
	l := &Ledger{JPKV7M: map[Month][]JPKV7MRecord{}}
	assert.True(t, l.JPKV7MBaseline(october, nil, nil).IsZero(), "nothing filed: a first file")

	l.JPKV7M[october] = []JPKV7MRecord{
		v7mRecord(1, FilingFiled, bothParts, "d1", "l1"),
		v7mRecord(2, FilingFiled, []string{PartLedger}, "", "l2"),
		v7mRecord(3, FilingGenerated, []string{PartDeclaration}, "d3", ""),
	}
	b := l.JPKV7MBaseline(october, nil, nil)
	assert.Equal(t, "d1 v1 l2 v2", b.Declaration+" "+b.DeclarationFrom+" "+b.Ledger+" "+b.LedgerFrom)
}

// a month closed before aga wrote its JPK_V7M was filed by hand: its snapshot
// is the baseline, and the same figures give no korekta
func TestJPKV7MBaseline_FromTheSnapshot(t *testing.T) {
	l := Replay(gtuInputs(t, decodePurchase(t, iePurchaseJSON)), nil, nil)
	model, err := l.JPKV7MModel(september)
	require.NoError(t, err)
	snapshot := l.Export(september)
	snapshot.Version = 1

	b := l.JPKV7MBaseline(september, &snapshot, nil)
	assert.Equal(t, "snapshot v1 snapshot v1", b.DeclarationFrom+" "+b.LedgerFrom)
	assert.Equal(t, JPKV7MParts{}, b.Changes(model), "nothing changed")

	snapshot.VAT.P39 = NewWholePLN(dec("100"))
	assert.Equal(t, JPKV7MParts{Declaration: true}, l.JPKV7MBaseline(september, &snapshot, nil).Changes(model), "a new P_39 is a declaration korekta")

	// a filed file wins over the snapshot for the part it carried
	declaration, _ := model.Digests()
	l.JPKV7M = map[Month][]JPKV7MRecord{september: {v7mRecord(1, FilingFiled, []string{PartDeclaration}, declaration, "")}}
	b = l.JPKV7MBaseline(september, &snapshot, nil)
	assert.Equal(t, "v1 snapshot v1", b.DeclarationFrom+" "+b.LedgerFrom)
	assert.Equal(t, JPKV7MParts{}, b.Changes(model))
}

func TestJPKV7MRecord_Matches(t *testing.T) {
	model := JPKV7MModelOf(october, VATMonth{VATDue: NewWholePLN(dec("0"))}, nil)
	declaration, ledger := model.Digests()
	assert.True(t, v7mRecord(1, FilingGenerated, bothParts, declaration, ledger).Matches(model))
	assert.True(t, v7mRecord(2, FilingGenerated, []string{PartLedger}, "", ledger).Matches(model), "only the parts it carries")
	assert.False(t, v7mRecord(1, FilingGenerated, bothParts, declaration, "other").Matches(model))
}
