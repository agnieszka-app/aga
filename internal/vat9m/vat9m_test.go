package vat9m

import (
	"context"
	"flag"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/xsd"
)

var update = flag.Bool("update", false, "regenerate the golden files")

var october = books.NewMonth(2026, time.October)

func whole(s string) books.WholePLN { return books.NewWholePLN(decimal.RequireFromString(s)) }

func header() Header {
	born, err := books.ParseDate("1985-04-12")
	if err != nil {
		panic(err)
	}
	return Header{NIP: "5555555555", Taxpayer: books.JPKTaxpayer{FirstName: " Jan ", Surname: "Kowalski", BirthDate: &born, TaxOfficeCode: "1471"}}
}

// twoImports: a US subscription (P_10, P_11) and Irish ones (P_12, P_13)
func twoImports() books.VAT9MMonth {
	return books.VAT9MMonth{P10: whole("796"), P11: whole("183"), P12: whole("160"), P13: whole("37"), P18: whole("220")}
}

func needXmllint(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("xmllint"); err != nil {
		t.Skip("xmllint not installed")
	}
}

// each golden file is a whole document, valid against the official schema:
// a first declaration and a korekta to zero
func TestGolden(t *testing.T) {
	needXmllint(t)
	build := map[string]func() (Doc, error){
		"vat-9m-2026-10":      func() (Doc, error) { return Build(october, twoImports(), header(), PurposeFirst) },
		"vat-9m-2026-10-zero": func() (Doc, error) { return Build(october, books.VAT9MMonth{}, header(), PurposeKorekta) },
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
			assert.NoError(t, xsd.Validate(context.Background(), out, Schema))
		})
	}
}

// the file says what the figures say, whatever the golden files hold
func TestBuild_SaysWhatTheFiguresSay(t *testing.T) {
	d, err := Build(october, twoImports(), header(), PurposeKorekta)
	require.NoError(t, err)
	p := d.PozycjeSzczegolowe
	assert.Equal(t, []string{"796", "183", "160", "37", "0", "0", "0", "0", "220"}, []string{p.P10, p.P11, p.P12, p.P13, p.P14, p.P15, p.P16, p.P17, p.P18})
	n := d.Naglowek
	assert.Equal(t, "VAT-9M (11) VAT Z 1-0E VAT-9M", n.KodFormularza.KodSystemowy+" "+n.KodFormularza.KodPodatku+" "+n.KodFormularza.RodzajZobowiazania+" "+n.KodFormularza.WersjaSchemy+" "+n.KodFormularza.Value)
	assert.Equal(t, []int{11, 2, 2026, 10}, []int{n.WariantFormularza, n.CelZlozenia.Value, n.Rok, n.Miesiac})
	assert.Equal(t, "P_7", n.CelZlozenia.Poz)
	assert.Equal(t, "1471", n.KodUrzedu)
	assert.Equal(t, "Jan", d.Podmiot1.OsobaFizyczna.ImiePierwsze, "trimmed")
	assert.Equal(t, 1, d.Pouczenia)
}

// the same figures and header always give the same bytes: there is no
// timestamp, no date filled (P_24)
func TestBuild_Deterministic(t *testing.T) {
	a, err := Build(october, twoImports(), header(), PurposeFirst)
	require.NoError(t, err)
	b, err := Build(october, twoImports(), header(), PurposeFirst)
	require.NoError(t, err)
	x, _ := Marshal(a)
	y, _ := Marshal(b)
	assert.Equal(t, x, y)
	assert.NotContains(t, string(x), "P_24")
}

func TestBuild_Refusals(t *testing.T) {
	h := header()
	h.Taxpayer.TaxOfficeCode = ""
	_, err := Build(october, twoImports(), h, PurposeFirst)
	assert.EqualError(t, err, "the jpk block of settings.json: tax_office_code is missing")
	h = header()
	h.Taxpayer.BirthDate = nil
	_, err = Build(october, twoImports(), h, PurposeFirst)
	assert.ErrorContains(t, err, "birth_date is missing")
	_, err = Build(october, twoImports(), header(), 3)
	assert.EqualError(t, err, "a VAT-9M is filed first (1) or as a korekta (2), not 3")
}

func TestHeader_Digest(t *testing.T) {
	a := header()
	b := header()
	b.Taxpayer.FirstName = "Jan" // only spaces differ: the same file
	assert.Equal(t, a.Digest(), b.Digest())
	b.Taxpayer.TaxOfficeCode = "1435"
	assert.NotEqual(t, a.Digest(), b.Digest())
	c := header()
	c.Taxpayer.Email = "other@example.com" // not written in VAT-9M
	assert.Equal(t, a.Digest(), c.Digest())
}
