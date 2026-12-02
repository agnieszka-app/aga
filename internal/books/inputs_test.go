package books

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/textfile"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const validInvoiceJSON = `{
  "schema": "sale-invoice/v1",
  "number": "FV/2026/09/001",
  "issue_date": "2026-10-06",
  "service_period": {"from": "2026-09-01", "to": "2026-09-30"},
  "currency": "EUR",
  "seller": {"name": "Jan Kowalski", "nip": "5555555555", "address": "Warszawa"},
  "buyer": {"name": "UAB Example", "country": "LT", "vat_id": "LT123456789", "address": "Vilnius"},
  "items": [
    {"name": "Software development", "quantity": "1", "unit": "service", "net_price": "4000.00"},
    {"name": "Consulting", "quantity": "2.5", "unit": "h", "net_price": "400"}
  ],
  "net_total": "5000.00",
  "vat_treatment": "reverse_charge",
  "payment": {"due_date": "2026-10-20", "bank_account": "PL61109010140000071219812874"},
  "source": {"file": "FV_2026_09_001.pdf", "sha256": "` + testSHA + `"}
}`

const testSHA = "4f2c3a9d0e1b2c3d4e5f60718293a4b5c6d7e8f90123456789abcdef01234567"

func validInvoice(t *testing.T) SaleInvoice {
	t.Helper()
	inv, err := Decode[SaleInvoice]([]byte(validInvoiceJSON))
	require.NoError(t, err)
	return inv
}

func TestDecodeSaleInvoice_Valid(t *testing.T) {
	inv := validInvoice(t)

	assert.Empty(t, inv.Validate())
	assert.Equal(t, "FV/2026/09/001", inv.Number)
	assert.Equal(t, "2026-09-30", inv.ServicePeriod.To.String())
	assert.True(t, inv.NetTotal.Equal(dec("5000")))
	assert.Equal(t, "LT", inv.Buyer.Country)
}

func TestDecode_Strictness(t *testing.T) {
	_, err := Decode[SaleInvoice]([]byte(strings.Replace(validInvoiceJSON, `"currency": "EUR",`, `"currency": "EUR", "colour": "red",`, 1)))
	assert.ErrorContains(t, err, `unknown field "colour"`)

	_, err = Decode[SaleInvoice]([]byte(strings.Replace(validInvoiceJSON, "sale-invoice/v1", "sale-invoice/v2", 1)))
	assert.ErrorContains(t, err, `unsupported schema "sale-invoice/v2"`)

	_, err = Decode[SaleInvoice]([]byte(validInvoiceJSON + `{}`))
	assert.ErrorContains(t, err, "trailing data")

	_, err = Decode[Payment]([]byte(validInvoiceJSON))
	assert.Error(t, err, "an invoice is not a payment")
}

// an input edited on Windows may carry a UTF-8 byte order mark, or be saved
// as UTF-16
func TestDecode_Encodings(t *testing.T) {
	inv, err := Decode[SaleInvoice]([]byte("\xEF\xBB\xBF" + validInvoiceJSON))
	require.NoError(t, err)
	assert.Equal(t, "FV/2026/09/001", inv.Number)

	utf16 := []byte{0xFF, 0xFE}
	for _, c := range validInvoiceJSON {
		utf16 = append(utf16, byte(c), 0) // the document is ASCII
	}
	_, err = Decode[SaleInvoice](utf16)
	assert.ErrorIs(t, err, textfile.ErrUTF16)
	assert.ErrorContains(t, err, "decode sale-invoice/v1: UTF-16 text: save it as UTF-8")
}

func TestSaleInvoiceValidate_Failures(t *testing.T) {
	tests := []struct {
		name    string
		edit    func(*SaleInvoice)
		wantMsg string
	}{
		{"period reversed", func(i *SaleInvoice) { i.ServicePeriod.To = NewDate(2026, time.August, 1) }, "ends (2026-08-01) before it starts"},
		{"bad currency", func(i *SaleInvoice) { i.Currency = "eur" }, `currency "eur"`},
		{"bad seller NIP", func(i *SaleInvoice) { i.Seller.NIP = "1234567890" }, "seller.nip"},
		{"polish buyer", func(i *SaleInvoice) { i.Buyer.Country, i.Buyer.VATID = "PL", "PL5555555555" }, "buyer.country PL is not supported"},
		{"vat id without prefix", func(i *SaleInvoice) { i.Buyer.VATID = "123456789" }, "must start with the country code LT"},
		{"vat id only prefix", func(i *SaleInvoice) { i.Buyer.VATID = "LT" }, "must start with the country code LT"},
		{"totals mismatch", func(i *SaleInvoice) { i.NetTotal = NewMoney(dec("5000.01")) }, "net_total 5000.01 does not match the items (5000.00)"},
		{"no items", func(i *SaleInvoice) { i.Items = nil }, "at least one item is required"},
		{"zero quantity", func(i *SaleInvoice) { i.Items[0].Quantity = NewFraction(dec("0")) }, "items[0].quantity must be positive"},
		{"other vat treatment", func(i *SaleInvoice) { i.VATTreatment = "standard" }, `vat_treatment "standard" is not supported`},
		{"bad sha", func(i *SaleInvoice) { i.Source.SHA256 = "ABC" }, "source.sha256"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inv := validInvoice(t)
			tt.edit(&inv)
			problems := inv.Validate()
			require.NotEmpty(t, problems)
			assert.Contains(t, joinProblems(problems), tt.wantMsg)
		})
	}
}

func TestSaleInvoiceValidate_CollectsAllProblems(t *testing.T) {
	inv := validInvoice(t)
	inv.Currency = "x"
	inv.Buyer.VATID = "DE1"
	inv.NetTotal = NewMoney(dec("1"))

	assert.Len(t, inv.Validate(), 3)
}

// the schema file and the Go decoder must agree on which top-level fields are
// required: dropping any of them must fail decoding or validation
func TestSaleInvoiceSchema_RequiredFieldsMatchGo(t *testing.T) {
	raw, err := os.ReadFile("../../schemas/sale-invoice.v1.json")
	require.NoError(t, err)
	var schema struct {
		Required []string `json:"required"`
	}
	require.NoError(t, json.Unmarshal(raw, &schema))
	require.NotEmpty(t, schema.Required)

	for _, field := range schema.Required {
		t.Run(field, func(t *testing.T) {
			var doc map[string]any
			require.NoError(t, json.Unmarshal([]byte(validInvoiceJSON), &doc))
			delete(doc, field)
			b, err := json.Marshal(doc)
			require.NoError(t, err)

			inv, err := Decode[SaleInvoice](b)
			if err == nil {
				assert.NotEmpty(t, inv.Validate(), "missing %q must be reported", field)
			}
		})
	}
}

func TestOtherDocuments_Validate(t *testing.T) {
	ksef, err := Decode[KSeFNumber]([]byte(`{"schema":"ksef-number/v1","invoice":"FV/1","ksef_number":"5555555555-20261006-0A1B2C3D4E5F-01","recorded_on":"2026-10-06"}`))
	require.NoError(t, err)
	assert.Empty(t, ksef.Validate())

	pay, err := Decode[Payment]([]byte(`{"schema":"payment/v1","invoice":"FV/1","date":"2026-10-14","amount":"5000","currency":"EUR","seq":1}`))
	require.NoError(t, err)
	assert.Empty(t, pay.Validate())
	pay.Seq, pay.Amount = 0, NewMoney(dec("0"))
	assert.Len(t, pay.Validate(), 2)

	zus, err := Decode[ZUSPayment]([]byte(`{"schema":"zus-payment/v1","date":"2026-10-18","for_month":"2026-10","social":"1600.32","labour_fund":"0","health":"830.15"}`))
	require.NoError(t, err)
	assert.Empty(t, zus.Validate())

	meta := ImportMeta{Invoice: "FV/1", ImportedOn: NewDate(2026, time.October, 6), Replaces: "FV/1"}
	assert.Contains(t, joinProblems(meta.Validate()), "a replacement needs a reason")

	corr := Correction{Invoice: "FV/1", Period: NewMonth(2026, time.September), Target: "later", DecidedOn: NewDate(2026, time.November, 3)}
	msg := joinProblems(corr.Validate())
	assert.Contains(t, msg, `target "later"`)
	assert.Contains(t, msg, "reason is required")
}

func TestFXRatesValidate(t *testing.T) {
	fx, err := Decode[FXRates]([]byte(`{"schema":"fx-rates/v1","source":"nbp","currency":"EUR",
		"covered":{"from":"2026-09-20","to":"2026-09-30"},
		"rates":[{"table":"189/A/NBP/2026","effective_date":"2026-09-29","rate":"4.2700"}]}`))
	require.NoError(t, err)
	assert.Empty(t, fx.Validate())

	fx.Rates = append(fx.Rates, FXRate{Table: "", EffectiveDate: NewDate(2026, time.October, 1), Rate: NewRate(dec("4.3"))})
	msg := joinProblems(fx.Validate())
	assert.Contains(t, msg, "outside the covered range")
	assert.Contains(t, msg, "has no table number")
}

const validParamsJSON = `{"schema":"params/v1","year":2026,
  "minimum_wage":"4806.00","forecast_average_wage":"9420.00","q4_average_wage_prev_year":"8962.00",
  "social_rates":{"pension":"0.1952","disability":"0.08","sickness":"0.0245","accident":"0.0167","labour_fund":"0.0245"},
  "social_bases":{"full":"0.6","preferential":"0.3"},
  "health":{"rate":"0.09","brackets":[
    {"up_to":"60000","base_fraction":"0.6"},
    {"up_to":"300000","base_fraction":"1"},
    {"base_fraction":"1.8"}]}}`

func TestParamsValidate(t *testing.T) {
	params, err := Decode[Params]([]byte(validParamsJSON))
	require.NoError(t, err)
	assert.Empty(t, params.Validate())

	lower := NewMoney(dec("50000"))
	params.Health.Brackets[1].UpTo = &lower
	assert.Contains(t, joinProblems(params.Validate()), "increasing up_to")

	params, _ = Decode[Params]([]byte(validParamsJSON))
	params.Health.Brackets[2].UpTo = params.Health.Brackets[1].UpTo
	assert.Contains(t, joinProblems(params.Validate()), "the last health bracket must have no up_to")
}

const validSettingsJSON = `{"schema":"settings/v1","taxpayer_nip":"5555555555","ryczalt_rate":"0.12",
  "periods":[
    {"from":"2026-01","zus_type":"preferential","sickness_insurance":false,"vat_method":"cash","eu_services_vat_tax_point":"completion"},
    {"from":"2026-07","zus_type":"full","sickness_insurance":true,"vat_method":"cash","eu_services_vat_tax_point":"completion"}]}`

func TestSettings(t *testing.T) {
	s, err := Decode[Settings]([]byte(validSettingsJSON))
	require.NoError(t, err)
	assert.Empty(t, s.Validate())

	june, ok := s.For(NewMonth(2026, time.June))
	require.True(t, ok)
	assert.Equal(t, ZUSPreferential, june.ZUSType)

	sept, ok := s.For(NewMonth(2026, time.September))
	require.True(t, ok)
	assert.Equal(t, ZUSFull, sept.ZUSType)

	_, ok = s.For(NewMonth(2025, time.December))
	assert.False(t, ok, "no settings before the first period")

	s.Periods[1].From = s.Periods[0].From
	s.Periods[1].ZUSType = "small"
	s.RyczaltRate = NewFraction(dec("12"))
	msg := joinProblems(s.Validate())
	assert.Contains(t, msg, "two settings periods start in 2026-01")
	assert.Contains(t, msg, `zus_type "small" is not supported`)
	assert.Contains(t, msg, "ryczalt_rate must be a supported rate")
}

func TestFileStem(t *testing.T) {
	assert.Equal(t, "FV-2026-09-001", FileStem("FV/2026/09/001"))
	assert.Equal(t, "F-1-2", FileStem("F 1_2"))

	assert.NoError(t, CheckStemCollision("FV/1", []string{"FV/1", "FV/2"}), "same number is not a collision")
	assert.ErrorIs(t, CheckStemCollision("FV-1", []string{"FV/1"}), ErrStemCollision)
}

func joinProblems(problems []Problem) string {
	var parts []string
	for _, p := range problems {
		parts = append(parts, p.String())
	}
	return strings.Join(parts, "\n")
}

func TestOpeningValidate(t *testing.T) {
	jan, err := Decode[Opening]([]byte(`{"schema":"opening/v1","start":"2026-01","register_last_lp":0,"ytd_revenue":"0","pit_carry":"0"}`))
	require.NoError(t, err)
	assert.Empty(t, jan.Validate())

	july := Opening{Start: NewMonth(2026, time.July), RegisterLastLP: 7, YTDRevenue: NewMoney(dec("126000")), PITCarry: NewMoney(dec("350.20"))}
	assert.Empty(t, july.Validate())

	jan.PITCarry = NewMoney(dec("10"))
	assert.Contains(t, joinProblems(jan.Validate()), "a January start carries nothing over")

	july.RegisterLastLP = -1
	assert.Contains(t, joinProblems(july.Validate()), "cannot be negative")

	assert.Contains(t, joinProblems(Opening{}.Validate()), "start is required")
}

func TestRegisterAdjustmentValidate(t *testing.T) {
	adj, err := Decode[RegisterAdjustment]([]byte(`{"schema":"register-adjustment/v1","date":"2026-01-15","document":"FV/2025/11/003","amount":"-120.00","reason":"korekta of a pre-books month"}`))
	require.NoError(t, err)
	assert.Empty(t, adj.Validate())

	msg := joinProblems(RegisterAdjustment{Date: mustDate("2026-01-15"), Document: " ", Amount: NewMoney(dec("0"))}.Validate())
	assert.Contains(t, msg, "date and document are required")
	assert.Contains(t, msg, "amount must not be zero")
	assert.Contains(t, msg, "reason is required")
}

// ValidateFacts is Validate without the source: for a draft that has none yet
func TestSaleInvoice_ValidateFactsIgnoresSource(t *testing.T) {
	inv := validInvoice(t)
	inv.Source = Source{}
	assert.Empty(t, inv.ValidateFacts())
	probs := inv.Validate()
	require.Len(t, probs, 1)
	assert.Contains(t, probs[0].Message, "source.file")
	assert.Equal(t, "invoice FV/2026/09/001", probs[0].Subject)

	inv.Number = ""
	for _, p := range inv.Validate() {
		assert.Equal(t, "invoice", p.Subject)
	}
}

func TestInputProblem(t *testing.T) {
	p := InputProblem("invoice", i18n.M("number is required"))
	assert.Equal(t, "invalid_input", p.Kind)
	assert.Equal(t, "invoice: number is required", p.String())
}

func TestJPKTaxpayer_Check(t *testing.T) {
	born := mustDate("1985-04-12")
	ok := &JPKTaxpayer{FirstName: "Jan", Surname: "Kowalski", BirthDate: &born, TaxOfficeCode: "1471", Email: "jan@example.com", Phone: "+48123456789"}
	assert.NoError(t, ok.Check(true))

	var none *JPKTaxpayer
	assert.NoError(t, none.Check(false), "nothing set, nothing wrong")
	assert.EqualError(t, none.Check(true), "the jpk block of settings.json: first_name is missing; surname is missing; birth_date is missing; tax_office_code is missing")

	bad := &JPKTaxpayer{FirstName: strings.Repeat("ż", 31), TaxOfficeCode: "9999", Email: "jan", Phone: "+48 600 100 200 300"}
	assert.EqualError(t, bad.Check(false), "the jpk block of settings.json: first_name is longer than 30 characters; tax_office_code 9999 is not a tax office code (kod urzędu skarbowego); email jan is not an email address; phone is longer than 16 characters")
	short := &JPKTaxpayer{FirstName: strings.Repeat("ż", 30)}
	assert.NoError(t, short.Check(false), "30 letters, more bytes")
}

// JPK_V7M requires the email that JPK_EWP leaves optional
func TestJPKTaxpayer_CheckV7M(t *testing.T) {
	born := mustDate("1985-04-12")
	j := &JPKTaxpayer{FirstName: "Jan", Surname: "Kowalski", BirthDate: &born, TaxOfficeCode: "1471"}
	assert.NoError(t, j.Check(true), "JPK_EWP")
	assert.EqualError(t, j.CheckV7M(), "the jpk block of settings.json: email is missing")
	j.Email = "  "
	assert.EqualError(t, j.CheckV7M(), "the jpk block of settings.json: email is missing")
	j.Email = "jan@example.com"
	assert.NoError(t, j.CheckV7M())

	var none *JPKTaxpayer
	assert.EqualError(t, none.CheckV7M(), "the jpk block of settings.json: first_name is missing; surname is missing; birth_date is missing; tax_office_code is missing; email is missing")
}

func TestSettings_JPKV7MGTU(t *testing.T) {
	gtu := func(codes ...string) *[]string { return &codes }
	s := Settings{Periods: []SettingsPeriod{
		{From: NewMonth(2026, time.January)},
		{From: NewMonth(2026, time.June), JPKGTU: gtu("GTU_12", "GTU_06", "GTU_12")},
		{From: NewMonth(2026, time.September), JPKGTU: gtu()},
		{From: NewMonth(2027, time.January), JPKGTU: gtu("GTU_14")},
	}}

	_, err := s.JPKV7MGTU(NewMonth(2025, time.December))
	assert.EqualError(t, err, "settings.json has no period for 2025-12")
	_, err = s.JPKV7MGTU(NewMonth(2026, time.March))
	assert.EqualError(t, err, `settings.json: the period from 2026-01 has no jpk_gtu; add "jpk_gtu": [] when no GTU code applies to your sales, or the codes that do (GTU_01 to GTU_13), and run aga books replay`)

	codes, err := s.JPKV7MGTU(NewMonth(2026, time.July))
	require.NoError(t, err)
	assert.Equal(t, []string{"GTU_06", "GTU_12"}, codes, "in order, once each")
	codes, err = s.JPKV7MGTU(NewMonth(2026, time.October))
	require.NoError(t, err)
	assert.Empty(t, codes, "decided: none applies")
	_, err = s.JPKV7MGTU(NewMonth(2027, time.February))
	assert.EqualError(t, err, "settings.json: jpk_gtu of the period from 2027-01: GTU_14 is not a GTU code (GTU_01 to GTU_13)")
}

// "jpk_gtu": [] is a decision, distinct from no key
func TestSettings_JPKGTUDecodes(t *testing.T) {
	withGTU := strings.Replace(validSettingsJSON, `"vat_method"`, `"jpk_gtu": [], "vat_method"`, 1)
	require.NotEqual(t, validSettingsJSON, withGTU)
	s, err := Decode[Settings]([]byte(withGTU))
	require.NoError(t, err)
	require.NotNil(t, s.Periods[0].JPKGTU)
	assert.Empty(t, *s.Periods[0].JPKGTU)

	s, err = Decode[Settings]([]byte(validSettingsJSON))
	require.NoError(t, err)
	assert.Nil(t, s.Periods[0].JPKGTU)

	_, err = Decode[Settings]([]byte(strings.Replace(validSettingsJSON, `"vat_method"`, `"jpk_gtus": [], "vat_method"`, 1)))
	assert.Error(t, err, "unknown keys are still refused")
}

func TestJPKBlockDoesNotBlockClosing(t *testing.T) {
	in := testInputs(t)
	in.KSeF = []KSeFNumber{{Invoice: "FV/2026/09/001", KSeFNumber: "K-1", RecordedOn: mustDate("2026-10-06")}}
	in.Settings.JPK = &JPKTaxpayer{TaxOfficeCode: "9999"}
	l := Replay(in, nil, nil)
	assert.Empty(t, l.Problems, "the jpk block is checked when a JPK file is written")
}

// a DRA needs the zus block and, of the jpk block, only the name and the
// birth date, within the DRA's limits
func TestSettings_CheckZUSDRA(t *testing.T) {
	born := mustDate("1990-01-01")
	jpk := &JPKTaxpayer{FirstName: "Jan", Surname: "Kowalski", BirthDate: &born}
	ok := &ZUSPayer{PESEL: "90010112349", REGON: "123456785", ShortName: "KOWALSKI USLUGI IT"}
	tests := []struct {
		name string
		zus  *ZUSPayer
		jpk  *JPKTaxpayer
		want string
	}{
		{"complete, no tax office or email", ok, jpk, ""},
		{"a long REGON", &ZUSPayer{PESEL: "90010112349", REGON: "12345678512347", ShortName: "X"}, jpk, ""},
		{"no zus block", nil, jpk, `settings.json has no zus block: add "zus": {"pesel": "…", "regon": "…", "short_name": "…"} and run aga books replay`},
		{"empty zus block", &ZUSPayer{}, jpk, "the zus block of settings.json: pesel is missing; regon is missing; short_name is missing"},
		{"bad check digits", &ZUSPayer{PESEL: "90010112345", REGON: "123456786", ShortName: "X"}, jpk,
			"the zus block of settings.json: pesel 90010112345 is not a PESEL; regon 123456786 is not a REGON"},
		{"another birth date", &ZUSPayer{PESEL: "44051401359", REGON: "123456785", ShortName: "X"}, jpk,
			"the zus block of settings.json: pesel 44051401359 gives the birth date 1944-05-14, not jpk.birth_date 1990-01-01"},
		{"a long short name", &ZUSPayer{PESEL: "90010112349", REGON: "123456785", ShortName: strings.Repeat("A", 32)}, jpk,
			"the zus block of settings.json: short_name is longer than 31 characters"},
		{"no jpk block", ok, nil, "for a ZUS DRA, the jpk block of settings.json: first_name is missing; surname is missing; birth_date is missing"},
		{"a long first name", ok, &JPKTaxpayer{FirstName: strings.Repeat("J", 23), Surname: "Kowalski", BirthDate: &born},
			"for a ZUS DRA, the jpk block of settings.json: first_name is longer than 22 characters, the most a ZUS DRA takes"},
		{"both blocks", &ZUSPayer{REGON: "123456785", ShortName: "X"}, &JPKTaxpayer{Surname: "Kowalski", BirthDate: &born},
			"the zus block of settings.json: pesel is missing; the jpk block: first_name is missing"},
		{"a passport", withDocument(ok, ZUSPassport, "ab 1234567"), jpk, ""},
		{"an id card", withDocument(ok, ZUSIDCard, "abs 123456"), jpk, ""},
		{"an id card with a wrong check digit", withDocument(ok, ZUSIDCard, "ABC123456"), jpk,
			"the zus block of settings.json: id_document.number ABC123456 is not the series and number of an ID card"},
		{"a passport number given as an id card", withDocument(ok, ZUSIDCard, "AB1234567"), jpk,
			"the zus block of settings.json: id_document.number AB1234567 is not the series and number of an ID card"},
		{"a passport has no check digit", withDocument(ok, ZUSPassport, "ABC123456"), jpk, ""},
		{"an empty document", withDocument(ok, "", " "), jpk,
			"the zus block of settings.json: id_document.type is missing; id_document.number is missing"},
		{"another kind of document", withDocument(ok, "driving_licence", "AB1234567"), jpk,
			"the zus block of settings.json: id_document.type driving_licence is neither id_card nor passport"},
		{"a long document number", withDocument(ok, ZUSPassport, "AB12345678"), jpk,
			"the zus block of settings.json: id_document.number is longer than 9 characters"},
		{"a document number with a dash", withDocument(ok, ZUSPassport, "AB-12345"), jpk,
			"the zus block of settings.json: id_document.number AB-12345 may hold only letters and digits"},
		{"a document number with a Polish letter", withDocument(ok, ZUSIDCard, "AŁB123456"), jpk,
			"the zus block of settings.json: id_document.number AŁB123456 may hold only letters and digits"},
		{"names with Polish letters, a hyphen and an apostrophe", ok, withNames(jpk, "Łucja Anna", "Żółć-O'Neill"), ""},
		{"a name with a combining mark", ok, withNames(jpk, "Jo\u0301zef", "Kowalski"), ""},
		{"a first name with a hyphen", ok, withNames(jpk, "Anna-Maria", "Kowalska"),
			"for a ZUS DRA, the jpk block of settings.json: first_name Anna-Maria may hold only letters, spaces and apostrophes"},
		{"a dot and a digit", ok, withNames(jpk, "J.", "Kowalski 2"),
			"for a ZUS DRA, the jpk block of settings.json: first_name J. may hold only letters, spaces and apostrophes; " +
				"surname Kowalski 2 may hold only letters, hyphens, spaces and apostrophes"},
		{"a long name is not checked further", ok, withNames(jpk, strings.Repeat("J.", 12), "Kowalski"),
			"for a ZUS DRA, the jpk block of settings.json: first_name is longer than 22 characters, the most a ZUS DRA takes"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := Settings{ZUS: tt.zus, JPK: tt.jpk}.CheckZUSDRA()
			if tt.want == "" {
				assert.NoError(t, err)
				return
			}
			assert.EqualError(t, err, tt.want)
		})
	}
}

// the gaps block by block: refused by CheckZUSDRA as one error, listed one by
// one for a preview, and without a zus block the jpk block's still listed
func TestSettings_ZUSDRAGaps(t *testing.T) {
	born := mustDate("1990-01-01")
	jpk := &JPKTaxpayer{FirstName: "Jan", Surname: "Kowalski", BirthDate: &born}
	ok := &ZUSPayer{PESEL: "90010112349", REGON: "123456785", ShortName: "KOWALSKI USLUGI IT"}

	g := Settings{ZUS: ok, JPK: jpk}.ZUSDRAGaps()
	assert.NoError(t, g.Err())
	assert.Empty(t, g.Warnings())

	g = Settings{JPK: &JPKTaxpayer{Surname: "Kowalski 2", BirthDate: &born}}.ZUSDRAGaps()
	assert.True(t, g.NoZUS)
	assert.EqualError(t, g.Err(), `settings.json has no zus block: add "zus": {"pesel": "…", "regon": "…", "short_name": "…"} and run aga books replay`)
	var got []string
	for _, w := range g.Warnings() {
		got = append(got, w.English())
	}
	assert.Equal(t, []string{
		"settings.json has no zus block, so the DRA names no PESEL, REGON or short name",
		"for a ZUS DRA, the jpk block of settings.json: first_name is missing",
		"for a ZUS DRA, the jpk block of settings.json: surname Kowalski 2 may hold only letters, hyphens, spaces and apostrophes",
	}, got)

	g = Settings{ZUS: &ZUSPayer{REGON: "123456786", ShortName: "X"}, JPK: jpk}.ZUSDRAGaps()
	got = nil
	for _, w := range g.Warnings() {
		got = append(got, w.English())
	}
	assert.Equal(t, []string{
		"the zus block of settings.json: pesel is missing",
		"the zus block of settings.json: regon 123456786 is not a REGON",
	}, got)
	assert.EqualError(t, g.Err(), "the zus block of settings.json: pesel is missing; regon 123456786 is not a REGON")
}

// withDocument is z with an identity document
func withDocument(z *ZUSPayer, kind, number string) *ZUSPayer {
	c := *z
	c.IDDocument = &ZUSIDDocument{Type: kind, Number: number}
	return &c
}

// withNames is j with another first name and surname
func withNames(j *JPKTaxpayer, first, surname string) *JPKTaxpayer {
	c := *j
	c.FirstName, c.Surname = first, surname
	return &c
}

// the identity document as block II 04 and 05 write it
func TestZUSIDDocument_Written(t *testing.T) {
	assert.Equal(t, "2 AB1234567", ZUSIDDocument{Type: " passport ", Number: " ab 123 4567 "}.Code()+" "+ZUSIDDocument{Number: " ab 123 4567 "}.Written())
	assert.Equal(t, "1", ZUSIDDocument{Type: ZUSIDCard}.Code())
	assert.Equal(t, "", ZUSIDDocument{Type: "residence_card"}.Code())
}

// replay reads the zus block and never checks it
func TestLoadInputs_ZUSBlockNotChecked(t *testing.T) {
	fsys := validInputsFS()
	var raw map[string]any
	require.NoError(t, json.Unmarshal(fsys["inputs/settings.json"].Data, &raw))
	raw["zus"] = map[string]any{"pesel": "123", "regon": "x", "id_document": map[string]any{"type": "visa", "number": "?"}}
	data, err := json.Marshal(raw)
	require.NoError(t, err)
	fsys["inputs/settings.json"] = &fstest.MapFile{Data: data}
	in, probs, err := LoadInputs(fsys)
	require.NoError(t, err)
	assert.Empty(t, probs)
	require.NotNil(t, in.Settings.ZUS)
	assert.Equal(t, "123", in.Settings.ZUS.PESEL)
	require.NotNil(t, in.Settings.ZUS.IDDocument)
	assert.Equal(t, ZUSIDDocument{Type: "visa", Number: "?"}, *in.Settings.ZUS.IDDocument)
}
