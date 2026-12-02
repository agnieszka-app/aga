package invoices

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/fa3"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	exampleProfilePath = "../../schemas/examples/invoice-profile.json"
	exampleClientPath  = "../../schemas/examples/client.json"
)

func exampleProfile(t *testing.T) Profile {
	t.Helper()
	data, err := os.ReadFile(exampleProfilePath)
	require.NoError(t, err)
	p, err := decode[Profile](data)
	require.NoError(t, err)
	return p
}

// texts are the problems as printed, "subject: message"
func texts(probs []books.Problem) []string {
	var out []string
	for _, p := range probs {
		out = append(out, books.ProblemText(p))
	}
	return out
}

func containsText(list []string, s string) bool {
	for _, m := range list {
		if strings.Contains(m, s) {
			return true
		}
	}
	return false
}

func TestExampleProfileIsValid(t *testing.T) {
	assert.Empty(t, texts(exampleProfile(t).Validate()))
}

func TestProfileValidate(t *testing.T) {
	tests := []struct {
		name   string
		change func(p *Profile)
		want   string
	}{
		{"no numbering", func(p *Profile) { p.Numbering = "" }, "numbering is required, such as FV/{yyyy}/{mm}/{nnn}"},
		{"negative term", func(p *Profile) { p.Payment.TermDays = -1 }, "payment.term_days -1 is negative"},
		{"bank account with spaces", func(p *Profile) { p.Payment.BankAccount = "PL61 1090 1014" }, "payment.bank_account must be 10 to 34"},
		{"bad SWIFT", func(p *Profile) { p.Payment.SWIFT = "WBK" }, "payment.swift WBK is not a SWIFT/BIC code"},
		{"no address", func(p *Profile) { p.Seller.Address = fa3.Address{} }, "seller.address.line1 is required"},
		{"long name", func(p *Profile) { p.Seller.Name = strings.Repeat("a", 513) }, "seller.name is longer than 512 characters"},
		{"bad e-mail", func(p *Profile) { p.Seller.Contact = &fa3.Contact{Email: "jan"} }, `seller.contact.email "jan" is not an e-mail address`},
		{"empty contact", func(p *Profile) { p.Seller.Contact = &fa3.Contact{} }, "seller.contact needs an email or a phone"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := exampleProfile(t)
			tt.change(&p)
			got := texts(p.Validate())
			assert.True(t, containsText(got, ProfilePath+": "+tt.want), "want %q in %q", tt.want, got)
		})
	}
}

// a profile marked "metoda kasowa" and one without a contact or SWIFT are
// valid too
func TestProfileValidateOptionalParts(t *testing.T) {
	p := exampleProfile(t)
	p.CashAccounting, p.Seller.Contact, p.Issuer = true, nil, ""
	p.Payment.SWIFT, p.Payment.BankName, p.Payment.TermDays = "", "", 0
	assert.Empty(t, texts(p.Validate()))
}

// the schema file and the Go decoder must agree on which top-level fields are
// required: dropping any of them must fail decoding or validation
func TestProfileSchema_RequiredFieldsMatchGo(t *testing.T) {
	requiredFieldsMatch(t, "../../schemas/invoice-profile.v1.json", exampleProfilePath, func(data []byte) []books.Problem {
		p, err := decode[Profile](data)
		if err != nil {
			return []books.Problem{books.InputProblem("decode", errorMsg(err))}
		}
		return p.Validate()
	})
}

func TestLoadProfile(t *testing.T) {
	example, err := os.ReadFile(exampleProfilePath)
	require.NoError(t, err)

	p, err := LoadProfile(fstest.MapFS{ProfilePath: {Data: example}})
	require.NoError(t, err)
	assert.Equal(t, exampleProfile(t), p)

	_, err = LoadProfile(fstest.MapFS{})
	require.Error(t, err)
	assert.True(t, errors.Is(err, fs.ErrNotExist))
	assert.Contains(t, err.Error(), "create it with aga invoice setup")

	unknown := strings.Replace(string(example), `"issuer"`, `"isuer"`, 1)
	_, err = LoadProfile(fstest.MapFS{ProfilePath: {Data: []byte(unknown)}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), ProfilePath)
	assert.Contains(t, err.Error(), "isuer")

	other := strings.Replace(string(example), SchemaProfile, "invoice-profile/v2", 1)
	_, err = LoadProfile(fstest.MapFS{ProfilePath: {Data: []byte(other)}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), `unsupported schema "invoice-profile/v2"`)
}

func TestPaths(t *testing.T) {
	assert.Equal(t, "invoices/profile.json", ProfilePath)
	assert.Equal(t, "invoices/clients/northwind.json", ClientPath("northwind"))
	assert.Equal(t, "invoices/sales/2026/FV-2026-10-001.json", SalePath(2026, "FV/2026/10/001"))
	assert.Equal(t, "invoices/purchases/2026/biuro--FV-0412.json", PurchasePath(2026, "biuro--FV-0412"))
	assert.Equal(t, "invoices/ksef-sales/2026/123-092026-5.json", KSeFSalePath(2026, "123/092026/5"))
}

// requiredFieldsMatch drops each required top-level field of schemaPath from
// the example and expects check to report a problem
func requiredFieldsMatch(t *testing.T, schemaPath, examplePath string, check func([]byte) []books.Problem) {
	t.Helper()
	raw, err := os.ReadFile(schemaPath)
	require.NoError(t, err)
	var schema struct {
		Required   []string                   `json:"required"`
		Properties map[string]json.RawMessage `json:"properties"`
	}
	require.NoError(t, json.Unmarshal(raw, &schema))
	require.NotEmpty(t, schema.Required)

	example, err := os.ReadFile(examplePath)
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, json.Unmarshal(example, &doc))
	for field := range doc {
		assert.Contains(t, schema.Properties, field, "the example uses %q, the schema must define it", field)
	}
	assert.Empty(t, texts(check(example)), "the example must be valid")

	for _, field := range schema.Required {
		t.Run(field, func(t *testing.T) {
			var doc map[string]any
			require.NoError(t, json.Unmarshal(example, &doc))
			delete(doc, field)
			b, err := json.Marshal(doc)
			require.NoError(t, err)
			assert.NotEmpty(t, check(b), "missing %q must be reported", field)
		})
	}
}
