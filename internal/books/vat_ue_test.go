package books

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func ueRow(country, vatID, amount string) VATUERow {
	return VATUERow{Country: country, VATID: vatID, Amount: NewWholePLN(dec(amount))}
}

func ueMonth(rows ...VATUERow) VATUEMonth {
	var out VATUEMonth
	for _, r := range rows {
		out.Services = append(out.Services, VATUEService{Country: r.Country, VATID: r.VATID, Amount: r.Amount})
	}
	return out
}

func TestVATUEModelOf(t *testing.T) {
	m, err := VATUEModelOf(september, ueMonth(ueRow("LT", "999", "10"), ueRow("EL", "123456789", "-5"), ueRow("DE", "123", "0")))
	require.NoError(t, err)
	assert.Equal(t, september, m.Period)
	assert.Equal(t, []VATUERow{ueRow("DE", "123", "0"), ueRow("EL", "123456789", "-5"), ueRow("LT", "999", "10")}, m.Rows,
		"sorted; Greece as EL, a negative row and a row at 0 kept")

	empty, err := VATUEModelOf(october, VATUEMonth{})
	require.NoError(t, err)
	assert.Empty(t, empty.Rows)
	assert.NotNil(t, empty.Rows, "an empty month digests as []")

	for _, c := range []struct{ country, id, want string }{
		{"GR", "123456789", "a Greek buyer's country is EL"},
		{"PL", "5260250274", "other EU member states"},
		{"GB", "123456789", "other EU member states"},
		{"XI", "123456789", "other EU member states"},
		{"US", "123456789", "other EU member states"},
		{"LT", "100 017", "1 to 12 capital letters"},
		{"LT", "1000177251170", "1 to 12 capital letters"},
		{"LT", "abc", "1 to 12 capital letters"},
	} {
		_, err := VATUEModelOf(september, ueMonth(ueRow(c.country, c.id, "1")))
		assert.ErrorContains(t, err, c.want, c.country+c.id)
		assert.ErrorContains(t, err, "buyer "+c.country+c.id)
	}
}

func TestVATUEModel_Digest(t *testing.T) {
	a, _ := VATUEModelOf(september, ueMonth(ueRow("LT", "1", "10"), ueRow("DE", "2", "5")))
	b, _ := VATUEModelOf(september, ueMonth(ueRow("DE", "2", "5"), ueRow("LT", "1", "10")))
	c, _ := VATUEModelOf(september, ueMonth(ueRow("DE", "2", "5"), ueRow("LT", "1", "11")))
	assert.Equal(t, a.Digest(), b.Digest(), "the order of the figures does not matter")
	assert.NotEqual(t, a.Digest(), c.Digest())
}

func entries(es []VATUEEntry) []string {
	var out []string
	for _, e := range es {
		s := ""
		if e.Before != nil {
			s += fmt.Sprintf("B %s%s %s", e.Before.Country, e.Before.VATID, e.Before.Amount)
		}
		if e.After != nil {
			if s != "" {
				s += " / "
			}
			s += fmt.Sprintf("J %s%s %s", e.After.Country, e.After.VATID, e.After.Amount)
		}
		out = append(out, s)
	}
	return out
}

func TestVATUECorrection(t *testing.T) {
	filed := []VATUERow{ueRow("DE", "1", "100"), ueRow("LT", "1", "200"), ueRow("LT", "2", "0"), ueRow("NL", "1", "50")}
	now := []VATUERow{ueRow("DE", "1", "100"), ueRow("LT", "1", "150"), ueRow("LT", "2", "100"), ueRow("LT", "3", "70")}
	assert.Equal(t, []string{
		"B LT1 200 / J LT1 150", // a changed amount
		"B LT2 0 / J LT2 100",   // a filed row at 0 is a real row
		"J LT3 70",              // added
		"B NL1 50",              // deleted
	}, entries(VATUECorrection(filed, now)), "DE1 is unchanged and left out")

	// a buyer whose VAT ID changed: a deletion and an addition
	assert.Equal(t, []string{"B LT111 500", "J LT222 500"},
		entries(VATUECorrection([]VATUERow{ueRow("LT", "111", "500")}, []VATUERow{ueRow("LT", "222", "500")})))
	assert.Equal(t, []string{"J LT1 5"}, entries(VATUECorrection(nil, []VATUERow{ueRow("LT", "1", "5")})))
	assert.Equal(t, []string{"B LT1 5"}, entries(VATUECorrection([]VATUERow{ueRow("LT", "1", "5")}, nil)))
	assert.Empty(t, VATUECorrection(filed, filed))
}

func TestVATUEWarnings(t *testing.T) {
	up := laterCorrection(t, "KOR/2026/10/001", korKSeF, "2026-10-20", 1, "4000.00", "4100.00")
	down := laterCorrection(t, "KOR/2026/10/002", kor2KSeF, "2026-10-21", 1, "4100.00", "4000.00")
	l := Replay(correctionInputs(t, up, down), nil, nil)
	assert.Equal(t, []string{"VAT-UE row LT123456789 is 0 PLN: KOR/2026/10/001, KOR/2026/10/002 total 0.00 PLN, which nets or rounds to zero; aga writes the row at 0"},
		l.VATUEWarnings(october))
	assert.Empty(t, l.VATUEWarnings(september), "a positive row needs no warning")

	c := laterCorrection(t, "KOR/2026/10/001", korKSeF, "2026-10-20", 1, "4000.00", "3700.00")
	l = Replay(correctionInputs(t, c), nil, nil)
	assert.Equal(t, []string{"VAT-UE row LT123456789 is -1261 PLN: KOR/2026/10/001 total -1260.87 PLN; a later decrease is reported in its own month, which is an open question (docs/BOOKS.md)"},
		l.VATUEWarnings(october))
}

func TestVATUEPaths(t *testing.T) {
	file, record := VATUEPaths(october, 1, FormVATUE)
	assert.Equal(t, "jpk/2026/VAT-UE_2026-10.xml jpk/2026/VAT-UE_2026-10.json", file+" "+record)
	file, record = VATUEPaths(october, 2, FormVATUEK)
	assert.Equal(t, "jpk/2026/VAT-UEK_2026-10.v2.xml jpk/2026/VAT-UEK_2026-10.v2.json", file+" "+record)

	for _, c := range []struct {
		path, want string
	}{
		{"jpk/2026/VAT-UE_2026-10.json", "2026-10 1 VAT-UE"},
		{"jpk/2026/VAT-UEK_2026-10.v2.json", "2026-10 2 VAT-UEK"},
		{"jpk/2026/VAT-UEK_2026-09.json", "2026-09 1 VAT-UEK"},
		{"jpk/2025/VAT-UE_2026-10.json", ""}, // the wrong year
		{"jpk/2026/VAT-UE_2026-10.v1.json", ""},
		{"jpk/2026/VAT-UE_2026-10.xml", ""},
		{"jpk/2026/JPK_V7M_2026-10.json", ""},
	} {
		m, v, form, ok := ParseVATUERecordPath(c.path)
		got := ""
		if ok {
			got = fmt.Sprint(m, " ", v, " ", form)
		}
		assert.Equal(t, c.want, got, c.path)
	}
}

func ueRecord(version int, status, form string, rows ...VATUERow) VATUERecord {
	return VATUERecord{FilingHeader: FilingHeader{Schema: SchemaVATUE, Period: september, Version: version, Status: status}, Form: form, Rows: rows}
}

func closedWith(rows ...VATUERow) Closed {
	c := Closed{Month: september, Version: 1}
	for _, r := range rows {
		c.VATUE = append(c.VATUE, VATUEService{Country: r.Country, VATID: r.VATID, Amount: r.Amount})
	}
	return c
}

func TestVATUEBaseline(t *testing.T) {
	baseline := func(l *Ledger, declared string) string {
		b, err := l.VATUEBaseline(september, declared)
		if err != nil {
			return "error: " + err.Error()
		}
		return fmt.Sprint(b.Filed, " ", b.From, " ", len(b.Rows))
	}
	real, zero := ueRow("LT", "1", "500"), ueRow("LT", "2", "0")

	l := &Ledger{}
	assert.Equal(t, "false  0", baseline(l, ""), "an open month: nothing filed")
	assert.Contains(t, baseline(l, HandFiledAll), "--hand-filed is only for")

	// filed files
	l.VATUE = map[Month][]VATUERecord{september: {ueRecord(1, FilingFiled, FormVATUE, real), ueRecord(2, FilingGenerated, FormVATUEK)}}
	assert.Equal(t, "true v1 1", baseline(l, ""), "the last filed file, not the candidate")
	l.VATUE[september] = []VATUERecord{ueRecord(1, FilingFiled, FormVATUE, real), ueRecord(2, FilingFiled, FormVATUEK)}
	assert.Equal(t, "true v2 0", baseline(l, ""), "a VAT-UEK that left no rows: still filed")
	assert.Contains(t, baseline(l, HandFiledAll), "--hand-filed is only for")

	// a closed month filed by hand
	l = &Ledger{Closed: []Closed{closedWith(real)}}
	assert.Equal(t, "true snapshot v1 1", baseline(l, ""))
	l = &Ledger{Closed: []Closed{closedWith()}}
	assert.Equal(t, "false  0", baseline(l, ""), "no rows: nothing was filed")

	// with a row at 0, what was filed is declared
	l = &Ledger{Closed: []Closed{closedWith(zero)}}
	_, err := l.VATUEBaseline(september, "")
	var ambiguous *HandFiledAmbiguousError
	require.ErrorAs(t, err, &ambiguous)
	assert.Equal(t, "2026-09 was filed by hand, and its closed figures (snapshot v1) list LT2 at 0 PLN: aga does not know whether you filed that. Say what you filed with --hand-filed all (the rows, those at 0 included), nonzero (the rows without those at 0) or none (no VAT-UE for 2026-09)", err.Error())
	assert.Equal(t, "true snapshot v1, all as declared 1", baseline(l, HandFiledAll), "a zero-only month filed with its row at 0: a VAT-UEK")
	assert.Equal(t, "false snapshot v1, nonzero as declared 0", baseline(l, HandFiledNonzero), "nothing left: a VAT-UE")
	assert.Equal(t, "false snapshot v1, none as declared 0", baseline(l, HandFiledNone))
	assert.Contains(t, baseline(l, "some"), `--hand-filed takes all, nonzero or none, not "some"`)

	l = &Ledger{Closed: []Closed{closedWith(real, zero)}}
	assert.Equal(t, "true snapshot v1, all as declared 2", baseline(l, HandFiledAll))
	assert.Equal(t, "true snapshot v1, nonzero as declared 1", baseline(l, HandFiledNonzero))
	assert.Equal(t, "false snapshot v1, none as declared 0", baseline(l, HandFiledNone))

	// the declaration a candidate was written with is read back
	candidate := ueRecord(1, FilingGenerated, FormVATUEK)
	candidate.Baseline, candidate.HandFiled = "snapshot v1, nonzero as declared", HandFiledNonzero
	l.VATUE = map[Month][]VATUERecord{september: {candidate}}
	assert.Equal(t, "true snapshot v1, nonzero as declared 1", baseline(l, ""))
	candidate.Baseline = "snapshot v2, nonzero as declared"
	l.VATUE[september] = []VATUERecord{candidate}
	assert.Contains(t, baseline(l, ""), "error: ", "a declaration for another snapshot is not reused")
	none := ueRecord(1, FilingGenerated, FormVATUE)
	none.Baseline, none.HandFiled = "snapshot v1, none as declared", HandFiledNone
	l.VATUE[september] = []VATUERecord{none}
	assert.Equal(t, "false snapshot v1, none as declared 0", baseline(l, ""), "the VAT-UE written after none keeps its declaration")
}

func TestVATUEBaseline_Digest(t *testing.T) {
	a := VATUEBaseline{Rows: []VATUERow{ueRow("LT", "1", "5")}, Filed: true}
	b := a
	b.HandFiled = HandFiledAll
	assert.NotEqual(t, a.Digest(), b.Digest(), "the declaration is part of it")
	assert.NotEqual(t, VATUEBaseline{}.Digest(), VATUEBaseline{Filed: true}.Digest())
}

func TestVATUEBlockers(t *testing.T) {
	// the sale's rate is missing: it blocks, as the PLN amount it lacks
	in := testInputs(t)
	in.FX = nil
	l := Replay(in, nil, nil)
	assert.Contains(t, l.VATUEBlockers(september), "invoice FV/2026/09/001 has no PLN amount yet: its NBP rate is missing")

	// a purchase's missing rate and a missing KSeF number do not
	in = purchaseInputs(t, decodePurchase(t, usPurchaseJSON))
	in.FX = in.FX[:1] // no USD rates
	l = Replay(in, nil, nil)
	require.NotEmpty(t, problemsOfKind(l, KindFXMissing))
	assert.Empty(t, l.VATUEBlockers(september))

	// a correction in October of an invoice whose seller is not the
	// taxpayer: the problem is September's, the correction blocks October
	c := laterCorrection(t, "KOR/2026/10/001", korKSeF, "2026-10-20", 1, "4000.00", "3700.00")
	in = correctionInputs(t, c)
	in.Sales[0].Invoice.Seller.NIP = "5252344078"
	l = Replay(in, nil, nil)
	assert.Contains(t, l.VATUEBlockers(october), "invoice FV/2026/09/001: seller NIP 5252344078 is not the taxpayer NIP 5555555555")
}

// the kinds that never change a sale do not block VAT-UE
func TestTouchesVATUE(t *testing.T) {
	for _, k := range []string{KindClosedVATChanged, KindVATRefundExceeds, KindVATRefundTerm, KindFXMissing, KindOverpayment, KindZUSUnderpaid} {
		assert.False(t, touchesVATUE[k], k)
	}
	for _, k := range []string{KindForeignSeller, KindInvalidInput, KindUnresolvedCorrection} {
		assert.True(t, touchesVATUE[k], k)
	}
}
