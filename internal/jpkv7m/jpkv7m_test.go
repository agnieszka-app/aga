package jpkv7m

import (
	"context"
	"flag"
	"os"
	"os/exec"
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

func date(s string) books.Date {
	d, err := books.ParseDate(s)
	if err != nil {
		panic(err)
	}
	return d
}

func money(s string) books.Money            { return books.NewMoney(decimal.RequireFromString(s)) }
func whole(s string) books.WholePLN         { return books.NewWholePLN(decimal.RequireFromString(s)) }
func month(y int, m time.Month) books.Month { return books.NewMonth(y, m) }

func header() Header {
	born := date("1985-04-12")
	return Header{NIP: "5555555555", Purpose: PurposeFirst, Created: time.Date(2026, 11, 20, 9, 30, 47, 0, time.UTC),
		Taxpayer: books.JPKTaxpayer{FirstName: "Jan", Surname: "Kowalski", BirthDate: &born, TaxOfficeCode: "1471", Email: " jan@example.com "}}
}

// salesMonth: an invoice to a German buyer in KSeF, one to a Greek buyer
// issued outside KSeF, and a correction of the first; GTU_12 decided
func salesMonth() books.JPKV7MModel {
	v := books.VATMonth{
		Rows: []books.JPKRow{
			{Invoice: "FV/2026/10/001", KSeFNumber: "5555555555-20261031-0A1B2C3D4E5F-01", BuyerCountry: "DE", BuyerVATID: "123456789", BuyerName: "Acme GmbH",
				IssueDate: date("2026-10-31"), SaleDate: date("2026-10-31"), TaxPoint: date("2026-10-31"), K11: money("21015.00"), K12: money("21015.00")},
			{Invoice: "FV/2026/10/002", Marker: books.MarkerOutsideKSeF, BuyerCountry: "GR", BuyerVATID: "EL012345678", BuyerName: "Hellas AE",
				IssueDate: date("2026-11-02"), SaleDate: date("2026-10-31"), TaxPoint: date("2026-10-31"), K11: money("4202.90"), K12: money("4202.90")},
			{Invoice: "FV/2026/10/001/K1", Corrects: "FV/2026/10/001", KSeFNumber: "5555555555-20261105-0A1B2C3D4E5F-02", BuyerCountry: "DE", BuyerVATID: "123456789",
				BuyerName: "Acme GmbH", IssueDate: date("2026-11-05"), SaleDate: date("2026-10-31"), TaxPoint: date("2026-10-31"), K11: money("-420.30"), K12: money("-420.30")},
		},
		P11: whole("24797.60"), P12: whole("24797.60"), VATDue: whole("0"),
	}
	return books.JPKV7MModelOf(month(2026, time.October), v, []string{"GTU_12"})
}

// fullMonth: your invoice, services bought from the US (not deductible) and
// from Ireland, a Polish fixed asset and a Polish invoice of a supplier on the
// metoda kasowa deducted by half, a carried surplus and a 40-day refund
func fullMonth() books.JPKV7MModel {
	return books.JPKV7MModelOf(month(2026, time.November), fullMonthVAT(), nil)
}

func fullMonthVAT() books.VATMonth {
	return books.VATMonth{
		Rows: []books.JPKRow{{Invoice: "FV/2026/11/001", KSeFNumber: "5555555555-20261130-0A1B2C3D4E5F-03", BuyerCountry: "IE", BuyerVATID: "IE9876543W",
			BuyerName: "Example Ltd", IssueDate: date("2026-11-30"), SaleDate: date("2026-11-30"), TaxPoint: date("2026-11-30"), K11: money("21240.00"), K12: money("21240.00")}},
		ImportRows: []books.ImportRow{
			{Document: "INV-2026-1103", SupplierName: "Acme Software Inc", SupplierCountry: "US", IssueDate: date("2026-11-03"), ReceivedDate: date("2026-11-03"),
				TaxPoint: date("2026-11-03"), KSeFMarker: books.MarkerOutsideKSeF, Field: books.FieldImportNonEU, Net: money("756.24"), VAT: money("173.94")},
			{Document: "IE-77", SupplierName: "Cloud Ireland Ltd", SupplierCountry: "IE", SupplierVATID: "1234567T", IssueDate: date("2026-11-20"), ReceivedDate: date("2026-11-21"),
				TaxPoint: date("2026-11-30"), KSeFMarker: books.MarkerOutsideKSeF, Field: books.FieldImportEU, Net: money("84.06"), VAT: money("19.33")},
		},
		PurchaseRows: []books.PurchaseRow{
			{Document: "IE-77", SupplierName: "Cloud Ireland Ltd", SupplierCountry: "IE", SupplierVATID: "1234567T", IssueDate: date("2026-11-20"), ReceivedDate: date("2026-11-21"),
				KSeFMarker: books.MarkerOutsideKSeF, K42: money("84.06"), K43: money("19.33")},
			{Document: "FV 1/10/2026", SupplierName: "Sklep Komputerowy sp. z o.o.", SupplierCountry: "PL", SupplierVATID: "1234563218", IssueDate: date("2026-11-04"),
				ReceivedDate: date("2026-11-04"), KSeFNumber: "1234563218-20261104-ABCDEF123456-01", K40: money("12000.00"), K41: money("2760.00")},
			{Document: "12/11/2026", SupplierName: "Biuro Rachunkowe Anna Nowak", SupplierCountry: "PL", SupplierVATID: "7251801126", IssueDate: date("2026-11-10"),
				ReceivedDate: date("2026-11-12"), KSeFMarker: books.MarkerOutsideKSeF, DocumentType: books.DocumentCashMethod, K42: money("425.12"), K43: money("97.78")},
		},
		P11: whole("21240"), P12: whole("21240"), P27: whole("756.24"), P28: whole("173.94"), P29: whole("84.06"), P30: whole("19.33"),
		P38: whole("193"), P39: whole("500"), P40: whole("12000"), P41: whole("2760"), P42: whole("509.18"), P43: whole("117.11"),
		P48: whole("3377"), P53: whole("3184"), P54: whole("1000"), RefundDays: 40, P62: whole("2184"), VATDue: whole("0"),
	}
}

// domesticMonthVAT: an invoice to a German buyer and one to a Polish buyer
// at all three rates, VAT to pay
func domesticMonthVAT() books.VATMonth {
	return books.VATMonth{
		Rows: []books.JPKRow{
			{Invoice: "FV/2026/10/001", KSeFNumber: "5555555555-20261031-0A1B2C3D4E5F-01", BuyerCountry: "DE", BuyerVATID: "123456789", BuyerName: "Acme GmbH",
				IssueDate: date("2026-10-31"), SaleDate: date("2026-10-31"), TaxPoint: date("2026-10-31"), K11: money("21015.00"), K12: money("21015.00")},
			{Invoice: "FV/2026/10/007", KSeFNumber: "5555555555-20261102-0A1B2C3D4E5F-02", BuyerCountry: "PL", BuyerVATID: "5260250274", BuyerName: "ACME Sp. z o.o.",
				IssueDate: date("2026-11-02"), SaleDate: date("2026-10-31"), TaxPoint: date("2026-10-31"), VATTreatment: books.VATDomestic,
				K15: money("100.00"), K16: money("5.00"), K17: money("500.00"), K18: money("40.00"), K19: money("1000.00"), K20: money("230.00")},
		},
		P11: whole("21015"), P12: whole("21015"), P15: whole("100"), P16: whole("5"), P17: whole("500"), P18: whole("40"), P19: whole("1000"), P20: whole("230"),
		P38: whole("275"), P48: whole("0"), P51: whole("275"), VATDue: whole("275"),
	}
}

// a month with a domestic sale: K_15 to K_20 on its row, P_15 to P_20 and
// the VAT to pay in the declaration, valid against JPK_V7M(3) and, as a
// quarter's third month, JPK_V7K(3)
func TestGolden_Domestic(t *testing.T) {
	for name, build := range map[string]func() ([]byte, error){
		"v7m-2026-10-domestic": func() ([]byte, error) {
			d, err := Build(books.JPKV7MModelOf(month(2026, time.October), domesticMonthVAT(), []string{}), header(), both)
			if err != nil {
				return nil, err
			}
			return Marshal(d)
		},
		"v7k-2026-12-domestic": func() ([]byte, error) {
			d, err := Build(books.JPKV7MModelOf(month(2026, time.December), domesticMonthVAT(), []string{}), headerV7K(), both)
			if err != nil {
				return nil, err
			}
			return Marshal(d)
		},
	} {
		t.Run(name, func(t *testing.T) {
			out, err := build()
			require.NoError(t, err)
			path := "testdata/" + name + ".xml"
			if *update {
				require.NoError(t, os.WriteFile(path, out, 0o600))
			}
			want, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, string(want), string(out))
			assert.Contains(t, string(out), "<KodKrajuNadaniaTIN>PL</KodKrajuNadaniaTIN>")
			assert.Contains(t, string(out), "<K_19>1000.00</K_19>")
			assert.Contains(t, string(out), "<P_20>230</P_20>")
			assert.Contains(t, string(out), "<PodatekNalezny>275.00</PodatekNalezny>")
			if strings.HasPrefix(name, "v7k") {
				validateAgainst(t, out, SchemaV7K)
			} else {
				validate(t, out)
			}
		})
	}
}

// a quarterly month 3: December's ledger and the VAT-7K of Q4, with the
// full month's figures standing for the quarter's
func TestGolden_V7KQuarter(t *testing.T) {
	model := books.JPKV7MModelOf(month(2026, time.December), fullMonthVAT(), nil)
	d, err := Build(model, headerV7K(), both)
	require.NoError(t, err)
	out, err := Marshal(d)
	require.NoError(t, err)
	path := "testdata/v7k-2026-12-quarter.xml"
	if *update {
		require.NoError(t, os.WriteFile(path, out, 0o600))
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, string(want), string(out))
	assert.Contains(t, string(out), "<Miesiac>12</Miesiac>")
	assert.Contains(t, string(out), "<Kwartal>4</Kwartal>")
	assert.Contains(t, string(out), "<P_560>1</P_560>", "the quarter's refund")
	validateAgainst(t, out, SchemaV7K)
}

func emptyMonth() books.JPKV7MModel {
	return books.JPKV7MModelOf(month(2026, time.December), books.VATMonth{VATDue: whole("0")}, nil)
}

var both = Parts{Declaration: true, Ledger: true}

func validate(t *testing.T, out []byte) {
	t.Helper()
	validateAgainst(t, out, Schema)
}

func validateAgainst(t *testing.T, out []byte, s xsd.Schema) {
	t.Helper()
	if _, err := exec.LookPath("xmllint"); err != nil {
		t.Skip("xmllint not installed")
	}
	assert.NoError(t, xsd.Validate(context.Background(), out, s))
}

func headerV7K() Header {
	h := header()
	h.Structure = V7K
	return h
}

// a quarterly month 1 or 2 is a JPK_V7K with the ledger only, which
// validates against the official JPK_V7K(3) schema
func TestGolden_V7KLedgerOnly(t *testing.T) {
	d, err := Build(salesMonth(), headerV7K(), Parts{Ledger: true})
	require.NoError(t, err)
	out, err := Marshal(d)
	require.NoError(t, err)
	path := "testdata/v7k-2026-10-ledger.xml"
	if *update {
		require.NoError(t, os.WriteFile(path, out, 0o600))
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, string(want), string(out))
	assert.Contains(t, string(out), `xmlns="`+NamespaceV7K+`"`)
	assert.Contains(t, string(out), `kodSystemowy="JPK_V7K (3)"`)
	assert.Contains(t, string(out), "<Miesiac>10</Miesiac>", "the file is the month's")
	assert.NotContains(t, string(out), "<Deklaracja>")
	validateAgainst(t, out, SchemaV7K)
}

// the quarter's third month carries the VAT-7K naming its quarter
func TestBuild_V7KDeclaration(t *testing.T) {
	d, err := Build(emptyMonth(), headerV7K(), both)
	require.NoError(t, err)
	assert.Equal(t, 4, d.Deklaracja.Naglowek.Kwartal)
	out, err := Marshal(d)
	require.NoError(t, err)
	assert.Contains(t, string(out), `<KodFormularzaDekl kodSystemowy="VAT-7K (17)" kodPodatku="VAT" rodzajZobowiazania="Z" wersjaSchemy="1-0E">VAT-7K</KodFormularzaDekl>`)
	assert.Contains(t, string(out), "<WariantFormularzaDekl>17</WariantFormularzaDekl>")
	assert.Contains(t, string(out), "<Kwartal>4</Kwartal>")
	validateAgainst(t, out, SchemaV7K)

	// a VAT-7 names no quarter
	d, err = Build(emptyMonth(), header(), both)
	require.NoError(t, err)
	out, err = Marshal(d)
	require.NoError(t, err)
	assert.NotContains(t, string(out), "Kwartal")
}

func TestBuild_V7KRefusals(t *testing.T) {
	_, err := Build(salesMonth(), headerV7K(), both)
	assert.EqualError(t, err, "a JPK_V7K carries the declaration only in a quarter's third month; the file of 2026-10 is the ledger only")
	_, err = Build(salesMonth(), headerV7K(), Parts{})
	assert.EqualError(t, err, "a JPK_V7K file carries the declaration, the ledger or both")
	assert.Equal(t, "JPK_V7K(3)", V7K.Name())
	assert.Equal(t, "JPK_V7M(3)", V7M.Name())
	assert.Equal(t, SchemaV7K.Name, V7K.Schema().Name)
}

// each golden file is a whole document, and validates against the official
// schema
func TestGolden(t *testing.T) {
	for name, model := range map[string]books.JPKV7MModel{"v7m-2026-10-sales": salesMonth(), "v7m-2026-11-full": fullMonth(), "v7m-2026-12-empty": emptyMonth()} {
		t.Run(name, func(t *testing.T) {
			d, err := Build(model, header(), both)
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
			validate(t, out)
		})
	}
}

func TestBuild_Header(t *testing.T) {
	h := header()
	h.Purpose = PurposeCorrection
	h.Created = time.Date(2026, 11, 20, 10, 30, 47, 0, time.FixedZone("CET", 3600))
	d, err := Build(salesMonth(), h, both)
	require.NoError(t, err)
	assert.Equal(t, "2026-11-20T09:30:47Z", d.Naglowek.DataWytworzeniaJPK, "in UTC")
	assert.Equal(t, 2, d.Naglowek.CelZlozenia.Value)
	assert.Equal(t, 2026, d.Naglowek.Rok)
	assert.Equal(t, 10, d.Naglowek.Miesiac)
	assert.Equal(t, "jan@example.com", d.Podmiot1.OsobaFizyczna.Email, "trimmed")
	out, err := Marshal(d)
	require.NoError(t, err)
	validate(t, out)
}

// a korekta carries only the parts it corrects (the MF brochure: Naglowek,
// Podmiot1 and Deklaracja, or Naglowek, Podmiot1 and Ewidencja)
func TestBuild_Parts(t *testing.T) {
	h := header()
	h.Purpose = PurposeCorrection
	d, err := Build(fullMonth(), h, Parts{Declaration: true})
	require.NoError(t, err)
	out, err := Marshal(d)
	require.NoError(t, err)
	assert.Contains(t, string(out), "<Deklaracja>")
	assert.NotContains(t, string(out), "<Ewidencja>")
	validate(t, out)

	d, err = Build(fullMonth(), h, Parts{Ledger: true})
	require.NoError(t, err)
	out, err = Marshal(d)
	require.NoError(t, err)
	assert.NotContains(t, string(out), "<Deklaracja>")
	assert.Contains(t, string(out), "<Ewidencja>")
	validate(t, out)

	_, err = Build(fullMonth(), h, Parts{})
	assert.EqualError(t, err, "a JPK_V7M file carries the declaration, the ledger or both")
}

func TestBuild_RefundTerms(t *testing.T) {
	model := fullMonth()
	model.Declaration.RefundDays = 180
	d, err := Build(model, header(), both)
	require.NoError(t, err)
	assert.Equal(t, "", d.Deklaracja.PozycjeSzczegolowe.P560)
	assert.Equal(t, "1", d.Deklaracja.PozycjeSzczegolowe.P58)

	model.Declaration.RefundDays = 60
	_, err = Build(model, header(), both)
	assert.EqualError(t, err, "a refund term of 60 days has no field in JPK_V7M(3), which has 40 days (P_560) or 180 days (P_58)")
	_, err = Build(model, header(), Parts{Ledger: true})
	assert.NoError(t, err, "a ledger-only file has no refund")
}

// the file says what the model says, whatever the golden files hold: each
// declaration position is its rows' sum rounded to whole PLN, and the control
// sums are the rows' sums
func TestBuild_Invariants(t *testing.T) {
	for _, model := range []books.JPKV7MModel{salesMonth(), fullMonth(), emptyMonth()} {
		d, err := Build(model, header(), both)
		require.NoError(t, err)
		e, p := d.Ewidencja, d.Deklaracja.PozycjeSzczegolowe
		sum := func(get func(sprzedazWiersz) string) decimal.Decimal {
			total := decimal.Zero
			for _, r := range e.SprzedazWiersz {
				if v := get(r); v != "" {
					total = total.Add(decimal.RequireFromString(v))
				}
			}
			return total
		}
		sumZ := func(get func(zakupWiersz) string) decimal.Decimal {
			total := decimal.Zero
			for _, r := range e.ZakupWiersz {
				if v := get(r); v != "" {
					total = total.Add(decimal.RequireFromString(v))
				}
			}
			return total
		}
		rounded := func(d decimal.Decimal) string {
			if s := books.NewWholePLN(d).StringFixed(0); s != "0" {
				return s
			}
			return ""
		}
		assert.Equal(t, rounded(sum(func(r sprzedazWiersz) string { return r.K11 })), p.P11)
		assert.Equal(t, rounded(sum(func(r sprzedazWiersz) string { return r.K12 })), p.P12)
		assert.Equal(t, rounded(sum(func(r sprzedazWiersz) string { return r.K27 })), p.P27)
		assert.Equal(t, rounded(sum(func(r sprzedazWiersz) string { return r.K29 })), p.P29)
		assert.Equal(t, rounded(sumZ(func(r zakupWiersz) string { return r.K40 })), p.P40)
		assert.Equal(t, rounded(sumZ(func(r zakupWiersz) string { return r.K42 })), p.P42)
		assert.Equal(t, rounded(sumZ(func(r zakupWiersz) string { return r.K43 })), p.P43)

		nalezny := sum(func(r sprzedazWiersz) string { return r.K28 }).Add(sum(func(r sprzedazWiersz) string { return r.K30 }))
		naliczony := sumZ(func(r zakupWiersz) string { return r.K41 }).Add(sumZ(func(r zakupWiersz) string { return r.K43 }))
		assert.Equal(t, nalezny.StringFixed(2), e.SprzedazCtrl.PodatekNalezny)
		assert.Equal(t, naliczony.StringFixed(2), e.ZakupCtrl.PodatekNaliczony, "the carried surplus P_39 is not part of it")
		assert.Equal(t, len(e.SprzedazWiersz), e.SprzedazCtrl.LiczbaWierszySprzedazy)
		assert.Equal(t, len(e.ZakupWiersz), e.ZakupCtrl.LiczbaWierszyZakupow)
		assert.NotEmpty(t, p.P38, "always written")
		assert.NotEmpty(t, p.P51, "always written")
	}
}

func TestBuild_Rows(t *testing.T) {
	d, err := Build(salesMonth(), header(), both)
	require.NoError(t, err)
	rows := d.Ewidencja.SprzedazWiersz
	require.Len(t, rows, 3)
	assert.Equal(t, "DE 123456789", rows[0].KodKrajuNadaniaTIN+" "+rows[0].NrKontrahenta)
	assert.Equal(t, "EL 012345678", rows[1].KodKrajuNadaniaTIN+" "+rows[1].NrKontrahenta, "Greece is EL in JPK_V7M")
	assert.Equal(t, "1", rows[1].BFK)
	assert.Empty(t, rows[0].BFK, "a row with a KSeF number has no marker")
	assert.Equal(t, "1", rows[0].GTU12)
	assert.Equal(t, "2026-10-31", rows[1].DataSprzedazy, "the service ended before the invoice")
	assert.Empty(t, rows[0].DataSprzedazy, "the same day as the invoice")

	d, err = Build(fullMonth(), header(), both)
	require.NoError(t, err)
	us := d.Ewidencja.SprzedazWiersz[1]
	assert.Equal(t, " BRAK 1", us.KodKrajuNadaniaTIN+" "+us.NrKontrahenta+" "+us.BFK)
	assert.Empty(t, us.GTU12+us.GTU01, "no GTU on an import of services")
	purchases := d.Ewidencja.ZakupWiersz
	require.Len(t, purchases, 3)
	assert.Equal(t, "12000.00 2760.00", purchases[1].K40+" "+purchases[1].K41)
	assert.Empty(t, purchases[1].K42+purchases[1].K43, "no K_42/K_43 pair when both are zero")
	assert.Equal(t, "MK", purchases[2].DokumentZakupu)
}

// a domestic rate whose VAT rounds to nothing still writes both fields of
// its pair, as the schema keeps them together
func TestBuild_DomesticZeroVAT(t *testing.T) {
	v := domesticMonthVAT()
	v.Rows[1].K15, v.Rows[1].K16 = money("0.05"), money("0")
	d, err := Build(books.JPKV7MModelOf(month(2026, time.October), v, []string{}), header(), both)
	require.NoError(t, err)
	out, err := Marshal(d)
	require.NoError(t, err)
	assert.Contains(t, string(out), "<K_15>0.05</K_15>\n      <K_16>0.00</K_16>")
	validate(t, out)
}

// another program's file with a domestic row compares field by field
func TestCompare_Domestic(t *testing.T) {
	golden, err := os.ReadFile("testdata/v7m-2026-10-domestic.xml")
	require.NoError(t, err)
	f := parse(t, string(golden))
	assert.Empty(t, Compare(f, f).Rows)
	other := parse(t, strings.Replace(string(golden), "<K_20>230.00</K_20>", "<K_20>229.99</K_20>", 1))
	c := Compare(f, other)
	require.Len(t, c.Rows, 1, "only the row that differs")
	require.Len(t, c.Rows[0].Diffs, 1)
	assert.Equal(t, "K_20", c.Rows[0].Diffs[0].Field, "K_20 differs on the domestic row")
}
