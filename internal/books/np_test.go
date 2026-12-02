package books

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// foreignSale is the valid EU invoice with its buyer replaced
func foreignSale(t *testing.T, b Buyer) SaleInvoice {
	t.Helper()
	inv := validInvoice(t)
	inv.Buyer = b
	return inv
}

func TestNPKind_FromTheBuyersCountry(t *testing.T) {
	tests := []struct {
		name  string
		buyer Buyer
		np    string
		want  string
	}{
		{"EU buyer", Buyer{Name: "UAB Example", Country: "LT", VATID: "LT123456789"}, "", NPII},
		{"Greece as EL", Buyer{Name: "Example AE", Country: "EL", VATID: "EL123456789"}, "", NPII},
		{"Greece as GR", Buyer{Name: "Example AE", Country: "GR", VATID: "GR123456789"}, "", NPII},
		{"US buyer", Buyer{Name: "Example Inc.", Country: "US", TaxID: "12-3456789"}, "", NPI},
		{"GB buyer", Buyer{Name: "Example Ltd", Country: "GB"}, "", NPI},
		{"XI buyer", Buyer{Name: "Example NI Ltd", Country: "XI"}, "", NPI},
		{"EU buyer written np I", Buyer{Name: "Example GmbH", Country: "DE", VATID: "DE123456789"}, NPI, NPI},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inv := foreignSale(t, tt.buyer)
			inv.NP = tt.np
			assert.Equal(t, tt.want, inv.NPKind())
			assert.Empty(t, inv.Validate())
		})
	}

	assert.Empty(t, validDomestic(t).NPKind(), "a domestic invoice has no np kind")
}

func TestValidateBuyer_NPI(t *testing.T) {
	tests := []struct {
		name  string
		buyer Buyer
		np    string
	}{
		{"US buyer with its tax ID", Buyer{Name: "Example Inc.", Country: "US", TaxID: "12-3456789"}, ""},
		{"US buyer without one", Buyer{Name: "Example Inc.", Country: "US"}, ""},
		{"GB buyer with its tax ID", Buyer{Name: "Example Ltd", Country: "GB", TaxID: "GB123456789"}, ""},
		{"GB buyer with a vat_id, as inputs hold it today", Buyer{Name: "Example Ltd", Country: "GB", VATID: "GB123"}, ""},
		{"XI buyer", Buyer{Name: "Example NI Ltd", Country: "XI", TaxID: "XI123456789"}, ""},
		{"Swiss UID kept whole", Buyer{Name: "Beispiel AG", Country: "CH", TaxID: "CHE-123.456.789 MWST"}, ""},
		{"EU buyer written np I with its VAT ID", Buyer{Name: "Example GmbH", Country: "DE", VATID: "DE123456789"}, NPI},
		{"EU buyer written np I without a number", Buyer{Name: "Example GmbH", Country: "DE"}, NPI},
		{"50 characters", Buyer{Name: "Example Inc.", Country: "US", TaxID: strings.Repeat("9", 50)}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inv := foreignSale(t, tt.buyer)
			inv.NP = tt.np
			assert.Empty(t, joinProblems(inv.Validate()))
			assert.Equal(t, NPI, inv.NPKind())
		})
	}
}

func TestValidateBuyer_Refused(t *testing.T) {
	tests := []struct {
		name    string
		buyer   Buyer
		np      string
		wantMsg string
	}{
		{"np II outside the EU", Buyer{Name: "Example Inc.", Country: "US", VATID: "US123"}, NPII, "np II is for a buyer in another EU member state, not US"},
		{"EU buyer without a VAT ID", Buyer{Name: "UAB Example", Country: "LT"}, "", `buyer.vat_id "" must start with the country code LT`},
		{"np II with a tax ID", Buyer{Name: "UAB Example", Country: "LT", VATID: "LT123456789", TaxID: "123"}, "", "an np II buyer has buyer.vat_id"},
		{"tax ID too long", Buyer{Name: "Example Inc.", Country: "US", TaxID: strings.Repeat("9", 51)}, "", "expected 1 to 50 characters"},
		{"tax ID with spaces around", Buyer{Name: "Example Inc.", Country: "US", TaxID: " 123"}, "", "expected 1 to 50 characters"},
		{"tax ID with a line break", Buyer{Name: "Example Inc.", Country: "US", TaxID: "12\n34"}, "", "expected 1 to 50 characters"},
		{"tax ID with a double space", Buyer{Name: "Example Inc.", Country: "US", TaxID: "12  34"}, "", "single-spaced"},
		{"NIP on a foreign buyer", Buyer{Name: "Example Inc.", Country: "US", NIP: "5260250274"}, "", "buyer.nip is for a Polish buyer"},
		{"PL as a foreign buyer's country", Buyer{Name: "Przykład sp. z o.o.", Country: "PL", TaxID: "5260250274"}, "", "buyer.country PL is not supported for reverse charge services"},
		{"np I to a Polish buyer", Buyer{Name: "Przykład sp. z o.o.", Country: "PL"}, NPI, "buyer.country PL is not supported for reverse charge services"},
		{"vat_id and tax_id", Buyer{Name: "Example Ltd", Country: "GB", VATID: "GB123", TaxID: "123"}, "", "a buyer has one number"},
		{"vat_id without its country code outside the EU", Buyer{Name: "Example Inc.", Country: "US", VATID: "123"}, "", "a number without it is buyer.tax_id"},
		{"np I to Greece as EL", Buyer{Name: "Example AE", Country: "EL", VATID: "EL123456789"}, NPI, "np I to a buyer in Greece is not supported"},
		{"np I to Greece as GR", Buyer{Name: "Example AE", Country: "GR"}, NPI, "np I to a buyer in Greece is not supported"},
		{"np of another kind", Buyer{Name: "UAB Example", Country: "LT", VATID: "LT123456789"}, "III", `np "III" is not supported`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inv := foreignSale(t, tt.buyer)
			inv.NP = tt.np
			assert.Contains(t, joinProblems(inv.Validate()), tt.wantMsg)
		})
	}
}

func TestValidateDomestic_NoNPAndNoTaxID(t *testing.T) {
	inv := validDomestic(t)
	inv.NP = NPI
	assert.Contains(t, joinProblems(inv.Validate()), "np is for a reverse-charge invoice")

	inv = validDomestic(t)
	inv.Buyer.TaxID = "123"
	assert.Contains(t, joinProblems(inv.Validate()), "buyer.tax_id is for a buyer outside the EU; a Polish buyer has buyer.nip")
}

// a redundant np is accepted on input, and aga's writers leave it out, so one
// sale reads the same from every route; every existing input means what it did
func TestSetNPKind_CanonicalForm(t *testing.T) {
	plain := validInvoice(t)
	want, err := json.Marshal(plain)
	require.NoError(t, err)
	assert.NotContains(t, string(want), `"np"`)
	assert.NotContains(t, string(want), `"tax_id"`)

	redundant, err := Decode[SaleInvoice]([]byte(strings.Replace(validInvoiceJSON, `"vat_treatment": "reverse_charge",`, `"vat_treatment": "reverse_charge", "np": "II",`, 1)))
	require.NoError(t, err)
	assert.Empty(t, redundant.Validate())
	assert.Equal(t, NPII, redundant.NPKind())

	written := validInvoice(t)
	written.SetNPKind(NPII)
	got, err := json.Marshal(written)
	require.NoError(t, err)
	assert.Equal(t, string(want), string(got), "np II to an EU buyer is not written")

	crossed := validInvoice(t)
	crossed.SetNPKind(NPI)
	assert.Equal(t, NPI, crossed.NP, "np I to an EU buyer differs from its country's kind")
	got, err = json.Marshal(crossed)
	require.NoError(t, err)
	assert.Contains(t, string(got), `"np":"I"`)

	us := foreignSale(t, Buyer{Name: "Example Inc.", Country: "US"})
	us.SetNPKind(NPI)
	assert.Empty(t, us.NP, "np I outside the EU is not written")
}

func TestBuyer_IdentifierAndNumber(t *testing.T) {
	tests := []struct {
		name       string
		buyer      Buyer
		identifier string
		number     string
	}{
		{"Polish NIP", Buyer{Country: "PL", NIP: "5260250274"}, "5260250274", "5260250274"},
		{"EU VAT ID", Buyer{Country: "LT", VATID: "LT123456789"}, "LT123456789", "123456789"},
		{"Greek VAT ID under EL", Buyer{Country: "EL", VATID: "EL123456789"}, "EL123456789", "123456789"},
		{"Greek VAT ID under GR, as the rows held it", Buyer{Country: "GR", VATID: "EL123456789"}, "EL123456789", "EL123456789"},
		{"GB vat_id", Buyer{Country: "GB", VATID: "GB123"}, "GB123", "123"},
		{"Swiss tax ID kept whole", Buyer{Country: "CH", TaxID: "CHE123456789"}, "CHE123456789", "CHE123456789"},
		{"no number", Buyer{Country: "US"}, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.identifier, tt.buyer.Identifier())
			assert.Equal(t, tt.number, tt.buyer.Number())
		})
	}
}

func TestSameBuyer(t *testing.T) {
	ref := func(name, country, vatID, taxID string) BuyerRef {
		return Buyer{Name: name, Country: country, VATID: vatID, TaxID: taxID}.Ref()
	}
	tests := []struct {
		name string
		a, b BuyerRef
		want bool
	}{
		{"one number", ref("Example Inc.", "US", "", "123"), ref("Example, Inc.", "US", "", "123"), true},
		{"one number, another name", ref("Example Inc.", "US", "", "123"), ref("Renamed Inc.", "US", "", "123"), true},
		{"a number and none, one name", ref("Example Inc.", "US", "", "123"), ref("Example Inc.", "US", "", ""), true},
		{"no number, the name with and without a comma", ref("Example, Inc.", "US", "", ""), ref("example inc", "US", "", ""), true},
		{"a GB vat_id and the tax ID without its prefix", ref("Example Ltd", "GB", "GB123", ""), ref("Example Ltd", "GB", "", "123"), true},
		{"one EU VAT ID", ref("UAB Example", "LT", "LT123456789", ""), ref("UAB Example", "LT", "LT123456789", ""), true},
		{"one number in two countries", ref("Example Inc.", "US", "", "123"), ref("Example Inc.", "CA", "", "123"), false},
		{"two numbers", ref("Example Inc.", "US", "", "123"), ref("Example Inc.", "US", "", "456"), false},
		{"no number, two names", ref("Example Inc.", "US", "", ""), ref("Other Inc.", "US", "", ""), false},
		{"no number, one name in two countries", ref("Example Inc.", "US", "", ""), ref("Example Inc.", "CA", "", ""), false},
		{"no number and no name", ref("", "US", "", ""), ref(" , ", "US", "", ""), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, SameBuyer(tt.a, tt.b))
			assert.Equal(t, tt.want, SameBuyer(tt.b, tt.a), "symmetric")
		})
	}
}
