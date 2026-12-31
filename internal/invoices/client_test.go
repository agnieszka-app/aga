package invoices

import (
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

func exampleClient(t *testing.T) Client {
	t.Helper()
	data, err := os.ReadFile(exampleClientPath)
	require.NoError(t, err)
	c, err := decode[Client](data)
	require.NoError(t, err)
	return c
}

func TestExampleClientIsValid(t *testing.T) {
	assert.Empty(t, texts(exampleClient(t).Validate()))
}

func TestClientID(t *testing.T) {
	assert.Equal(t, "northwind-payments-uab", ClientID("Northwind Payments UAB"))
	assert.Equal(t, "lodz-soft-sp-z-o-o", ClientID("Łódź Soft sp. z o.o."))
}

func TestClientValidate(t *testing.T) {
	negative := -3
	tests := []struct {
		name   string
		change func(c *Client)
		want   string
	}{
		{"no id", func(c *Client) { c.ID = "" }, `id "" must be lowercase letters, digits and dashes`},
		{"capital letters in the id", func(c *Client) { c.ID = "FPT" }, `id "FPT" must be lowercase letters`},
		{"space in the id", func(c *Client) { c.ID = "uab example" }, `id "uab example" must be lowercase letters`},
		{"negative term", func(c *Client) { c.TermDays = &negative }, "term_days -3 is negative"},
		{"Greek buyer", func(c *Client) { c.Country, c.VATID = "GR", "EL123456789" }, "buyer.country GR is not supported: Greek VAT IDs start with EL"},
		{"VAT ID of another country", func(c *Client) { c.VATID = "DE123456789" }, `buyer.vat_id "DE123456789" must start with the country code LT`},
		{"no address", func(c *Client) { c.Address = fa3.Address{} }, "buyer.address.line1 is required"},
		{"no items", func(c *Client) { c.Items = nil }, "at least one item is required"},
		{"long item name", func(c *Client) { c.Items[0].Name = strings.Repeat("a", 513) }, "items[0].name is longer than 512 characters"},
		{"numbering without a year", func(c *Client) { c.Numbering = "123/{mm}/{d}" }, `numbering "123/{mm}/{d}" has no year`},
		{"correction numbering without a year", func(c *Client) { c.CorrectionNumbering = "KOR/{n}" }, `correction_numbering: numbering "KOR/{n}" has no year`},
	}
	c := exampleClient(t)
	c.Numbering = "123/{mm:service}{yyyy:service}/{d}"
	assert.Empty(t, c.Validate(), "a client's own numbering")
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := exampleClient(t)
			tt.change(&c)
			got := texts(c.Validate())
			assert.True(t, containsText(got, "client "+c.ID+": "+tt.want), "want %q in %q", tt.want, got)
		})
	}
}

func TestClientSchema_RequiredFieldsMatchGo(t *testing.T) {
	requiredFieldsMatch(t, "../../schemas/client.v1.json", exampleClientPath, func(data []byte) []books.Problem {
		c, err := decode[Client](data)
		if err != nil {
			return []books.Problem{books.InputProblem("decode", errorMsg(err))}
		}
		return c.Validate()
	})
}

func TestLoadClients(t *testing.T) {
	example, err := os.ReadFile(exampleClientPath)
	require.NoError(t, err)
	other := strings.Replace(string(example), `"id": "uab-example"`, `"id": "acme"`, 1)
	fsys := fstest.MapFS{
		ClientPath("uab-example"): {Data: example},
		ClientPath("acme"):        {Data: []byte(other)},
	}

	c, err := LoadClient(fsys, "uab-example")
	require.NoError(t, err)
	assert.Equal(t, exampleClient(t), c)

	list, err := LoadClients(fsys)
	require.NoError(t, err)
	require.Len(t, list, 2)
	assert.Equal(t, "acme", list[0].ID)
	assert.Equal(t, "uab-example", list[1].ID)

	list, err = LoadClients(fstest.MapFS{})
	require.NoError(t, err)
	assert.Empty(t, list)
}

func TestLoadClientErrors(t *testing.T) {
	example, err := os.ReadFile(exampleClientPath)
	require.NoError(t, err)

	_, err = LoadClient(fstest.MapFS{}, "northwind")
	require.Error(t, err)
	assert.True(t, errors.Is(err, fs.ErrNotExist))
	assert.Contains(t, err.Error(), "no client northwind (invoices/clients/northwind.json); add it with aga invoice client add")

	misnamed := fstest.MapFS{ClientPath("northwind"): {Data: example}}
	_, err = LoadClient(misnamed, "northwind")
	require.Error(t, err)
	assert.Contains(t, err.Error(), `invoices/clients/northwind.json holds client "uab-example"`)
	_, err = LoadClients(misnamed)
	require.Error(t, err)

	broken := fstest.MapFS{ClientPath("uab-example"): {Data: []byte(`{"schema": "client/v1", "nickname": "x"}`)}}
	_, err = LoadClient(broken, "uab-example")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "nickname")
}
