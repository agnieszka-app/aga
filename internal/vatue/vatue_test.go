package vatue

import (
	"context"
	"flag"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/xsd"
)

var update = flag.Bool("update", false, "regenerate the golden files")

func row(country, vatID, amount string) books.VATUERow {
	return books.VATUERow{Country: country, VATID: vatID, Amount: books.NewWholePLN(decimal.RequireFromString(amount))}
}

var september = books.NewMonth(2026, time.September)

func header() Header {
	born, err := books.ParseDate("1985-04-12")
	if err != nil {
		panic(err)
	}
	return Header{NIP: "5555555555", Taxpayer: books.JPKTaxpayer{FirstName: " Jan ", Surname: "Kowalski", BirthDate: &born, TaxOfficeCode: "1471"}}
}

// twoBuyers: a Lithuanian and a German buyer
func twoBuyers() books.VATUEModel {
	return books.VATUEModel{Period: september, Rows: []books.VATUERow{row("DE", "123456789", "4203"), row("LT", "100017725117", "31777")}}
}

// greekAndNegative: a Greek buyer, as EL, and a buyer whose only entry is a
// later decrease
func greekAndNegative() books.VATUEModel {
	return books.VATUEModel{Period: september, Rows: []books.VATUERow{row("EL", "094014201", "8406"), row("LT", "100017725117", "-1261")}}
}

// correction: a changed amount, a deleted key and an added one
func correction() []books.VATUEEntry {
	b1, a1 := row("LT", "100017725117", "31777"), row("LT", "100017725117", "30516")
	b2, a3 := row("LT", "123456789", "4203"), row("LT", "999999999", "4203")
	return []books.VATUEEntry{{Before: &b1, After: &a1}, {Before: &b2}, {After: &a3}}
}

func needXmllint(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("xmllint"); err != nil {
		t.Skip("xmllint not installed")
	}
}

// each golden file is a whole document, and validates against the official
// schema of its form
func TestGolden(t *testing.T) {
	needXmllint(t)
	build := map[string]func() (Doc, error){
		"vat-ue-2026-09":         func() (Doc, error) { return Build(twoBuyers(), header()) },
		"vat-ue-2026-09-el-neg":  func() (Doc, error) { return Build(greekAndNegative(), header()) },
		"vat-uek-2026-09-change": func() (Doc, error) { return BuildCorrection(september, correction(), header()) },
	}
	for name, fn := range build {
		t.Run(name, func(t *testing.T) {
			d, err := fn()
			require.NoError(t, err)
			out, err := Marshal(d)
			require.NoError(t, err)
			path := "testdata/" + name + ".xml"
			if *update {
				require.NoError(t, os.WriteFile(path, out, 0o600))
			}
			want, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, string(want), string(out))
			schema := SchemaVATUE
			if strings.HasPrefix(name, "vat-uek") {
				schema = SchemaVATUEK
			}
			assert.NoError(t, xsd.Validate(context.Background(), out, schema))
		})
	}
}

// the file says what the model says, whatever the golden files hold
func TestBuild_SaysWhatTheModelSays(t *testing.T) {
	model := twoBuyers()
	d, err := Build(model, header())
	require.NoError(t, err)
	require.Len(t, d.PozycjeSzczegolowe.Grupa3, len(model.Rows))
	for i, r := range model.Rows {
		g := d.PozycjeSzczegolowe.Grupa3[i]
		assert.Equal(t, r.Country+" "+r.VATID+" "+r.Amount.StringFixed(0), g.PUa+" "+g.PUb+" "+g.PUc)
	}
	assert.Equal(t, "VAT-UE (5) 2-0E VAT-UE 5 2026 9 1 1471", d.Naglowek.KodFormularza.KodSystemowy+" "+d.Naglowek.KodFormularza.WersjaSchemy+" "+
		d.Naglowek.KodFormularza.Value+" "+itoa(d.Naglowek.WariantFormularza)+" "+itoa(d.Naglowek.Rok)+" "+itoa(d.Naglowek.Miesiac)+" "+
		itoa(d.Naglowek.CelZlozenia)+" "+d.Naglowek.KodUrzedu)
	assert.Equal(t, "Jan", d.Podmiot1.OsobaFizyczna.ImiePierwsze, "trimmed")

	entries := correction()
	k, err := BuildCorrection(september, entries, header())
	require.NoError(t, err)
	require.Len(t, k.PozycjeSzczegolowe.Grupa3, len(entries))
	for i, e := range entries {
		g := k.PozycjeSzczegolowe.Grupa3[i]
		before, after := "", ""
		if e.Before != nil {
			before = e.Before.Country + e.Before.VATID + " " + e.Before.Amount.StringFixed(0)
		}
		if e.After != nil {
			after = e.After.Country + e.After.VATID + " " + e.After.Amount.StringFixed(0)
		}
		assert.Equal(t, before, strings.TrimSpace(g.PUBa+g.PUBb+" "+g.PUBc))
		assert.Equal(t, after, strings.TrimSpace(g.PUJa+g.PUJb+" "+g.PUJc))
		assert.Empty(t, g.PUa+g.PUb+g.PUc, "a VAT-UEK has no P_Ua")
	}
	assert.Equal(t, "VATUEK (5) 2-1E VAT-UEK 1", k.Naglowek.KodFormularza.KodSystemowy+" "+k.Naglowek.KodFormularza.WersjaSchemy+" "+
		k.Naglowek.KodFormularza.Value+" "+itoa(k.Naglowek.CelZlozenia))
}

func itoa(n int) string { return strconv.Itoa(n) }

// a row at 0 is written, not left out
func TestBuild_ZeroRow(t *testing.T) {
	d, err := Build(books.VATUEModel{Period: september, Rows: []books.VATUERow{row("LT", "1", "0")}}, header())
	require.NoError(t, err)
	out, err := Marshal(d)
	require.NoError(t, err)
	assert.Contains(t, string(out), "<P_Uc>0</P_Uc>")
}

// the same model and header always give the same bytes: there is no
// timestamp
func TestBuild_Deterministic(t *testing.T) {
	a, err := Build(twoBuyers(), header())
	require.NoError(t, err)
	b, err := Build(twoBuyers(), header())
	require.NoError(t, err)
	x, _ := Marshal(a)
	y, _ := Marshal(b)
	assert.Equal(t, x, y)
}

func TestBuild_Refusals(t *testing.T) {
	_, err := Build(books.VATUEModel{Period: september}, header())
	assert.EqualError(t, err, "the VAT-UE of 2026-09 would list no buyer")
	_, err = BuildCorrection(september, nil, header())
	assert.EqualError(t, err, "the VAT-UEK of 2026-09 would correct nothing")
	h := header()
	h.Taxpayer.TaxOfficeCode = ""
	_, err = Build(twoBuyers(), h)
	assert.ErrorContains(t, err, "tax_office_code")
}

func TestHeader_Digest(t *testing.T) {
	a := header()
	b := header()
	b.Taxpayer.FirstName = "Jan" // only spaces differ: the same file
	assert.Equal(t, a.Digest(), b.Digest())
	b.Taxpayer.TaxOfficeCode = "1435"
	assert.NotEqual(t, a.Digest(), b.Digest())
	c := header()
	c.Taxpayer.Email = "other@example.com" // not written in VAT-UE
	assert.Equal(t, a.Digest(), c.Digest())
}
