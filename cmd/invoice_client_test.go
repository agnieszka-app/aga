package cmd

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/invoices"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func runClientAdd(t *testing.T, r *repo.Repo, args ...string) (string, error) {
	t.Helper()
	o := &invoiceClientAddOptions{}
	o.visit(parseOpts(t, o, args...))
	s, out, _ := testStreams("")
	err := o.run(context.Background(), r, s)
	return out.String(), err
}

func runClientSet(t *testing.T, r *repo.Repo, id string, args ...string) (string, error) {
	t.Helper()
	o := &invoiceClientSetOptions{id: id}
	o.visit(parseOpts(t, o, args...))
	s, out, _ := testStreams("")
	err := o.run(context.Background(), r, s)
	return out.String(), err
}

func runClientList(t *testing.T, r *repo.Repo, format string) string {
	t.Helper()
	o := &invoiceClientListOptions{format: format}
	s, out, _ := testStreams("")
	require.NoError(t, o.run(context.Background(), r, s))
	return out.String()
}

func TestInvoiceClientAdd(t *testing.T) {
	r := setupBooks(t)
	out, err := runClientAdd(t, r, "--name", "Northwind Payments UAB", "--vat-id", "lt 111111111111",
		"--address-line1", "Gedimino pr. 1", "--address-line2", "LT-01103 Vilnius, Lithuania",
		"--item-name", "Software development services", "--item-price", "5000", "--term-days", "14")
	require.NoError(t, err)
	assert.Equal(t, "invoice: client northwind-payments-uab", lastCommitMessage(t, r))
	assert.Contains(t, out, "Item 1:       Software development services: 1 × 5000.00 EUR\n")

	c, err := invoices.LoadClient(r.FS(), "northwind-payments-uab")
	require.NoError(t, err)
	assert.Equal(t, "LT111111111111", c.VATID)
	assert.Equal(t, "LT", c.Country, "the country of the VAT ID")
	require.NotNil(t, c.TermDays)
	assert.Equal(t, 14, *c.TermDays)
	assert.Equal(t, "1", c.Items[0].Quantity.String())

	// from an earlier invoice, under its own id, a flag changing its name
	_, err = runClientAdd(t, r, "--from", "../schemas/examples/invoice-draft.json", "--id", "uab", "--name", "UAB Example LT")
	require.NoError(t, err)
	c, err = invoices.LoadClient(r.FS(), "uab")
	require.NoError(t, err)
	assert.Equal(t, "UAB Example LT", c.Name)
	assert.Equal(t, "LT123456789", c.VATID)
	assert.Equal(t, "Software development services, October 2026", c.Items[0].Name)
	assert.Nil(t, c.TermDays)
}

func TestInvoiceClientAdd_Refusals(t *testing.T) {
	r := setupBooks(t)
	before := head(t, r)

	_, err := runClientAdd(t, r, "--from", infaktXML, "--id", "uab-example")
	assert.ErrorContains(t, err, "client uab-example exists already")

	_, err = runClientAdd(t, r, "--name", "Acme", "--vat-id", "DE12", "--country", "LT", "--address-line1", "x",
		"--item-name", "a", "--item-price", "1")
	assert.ErrorContains(t, err, `client acme: buyer.vat_id "DE12" must start with the country code LT`)

	_, err = runClientAdd(t, r, "--name", "Acme", "--vat-id", "DE123456789", "--address-line1", "x")
	assert.ErrorContains(t, err, "at least one item is required")

	_, err = runClientAdd(t, r, "--name", "Acme", "--item-price", "eight")
	assert.ErrorContains(t, err, `--item-price "eight" is not an amount`)
	assert.Equal(t, before, head(t, r), "nothing committed")
}

func TestInvoiceClientSet(t *testing.T) {
	r := setupBooks(t)
	_, err := runClientSet(t, r, "uab-example", "--item-price", "7480", "--address-line2", "01103 Vilnius", "--term-days", "30")
	require.NoError(t, err)
	assert.Equal(t, "invoice: client uab-example", lastCommitMessage(t, r))
	c, err := invoices.LoadClient(r.FS(), "uab-example")
	require.NoError(t, err)
	assert.Equal(t, "7480.00", c.Items[0].NetPrice.StringFixed(2))
	assert.Equal(t, "01103 Vilnius", c.Address.Line2)
	assert.Equal(t, "UAB Example", c.Name, "fields not given stay")

	_, err = runClientSet(t, r, "nobody", "--term-days", "1")
	assert.ErrorContains(t, err, "no client nobody")

	// a numbering of its own, refused when broken, dropped with ""
	out, err := runClientSet(t, r, "uab-example", "--numbering", "123/{mm:service}{yyyy:service}/{d}")
	require.NoError(t, err)
	assert.Contains(t, out, "Numbering:    123/{mm:service}{yyyy:service}/{d}\n")
	c, err = invoices.LoadClient(r.FS(), "uab-example")
	require.NoError(t, err)
	assert.Equal(t, "123/{mm:service}{yyyy:service}/{d}", c.Numbering)
	_, err = runClientSet(t, r, "uab-example", "--numbering", "123/{m}{d}/{yyyy}")
	assert.ErrorContains(t, err, `numbering "123/{m}{d}/{yyyy}": {m} and {d} touch`)
	out, err = runClientSet(t, r, "uab-example", "--numbering", "")
	require.NoError(t, err)
	assert.NotContains(t, out, "Numbering")
	c, err = invoices.LoadClient(r.FS(), "uab-example")
	require.NoError(t, err)
	assert.Empty(t, c.Numbering, "back to the profile's")

	// a template with two items changes in the file
	c.Items = append(c.Items, c.Items[0])
	require.NoError(t, writeRecord(r, invoices.ClientPath("uab-example"), c))
	require.NoError(t, commitBooks(context.Background(), r, ioStreams{out: &discard{}}, "two items", ""))
	_, err = runClientSet(t, r, "uab-example", "--item-price", "1")
	assert.ErrorContains(t, err, "client uab-example has 2 items in its template; edit invoices/clients/uab-example.json and run aga books replay")
}

func TestInvoiceClientList(t *testing.T) {
	r := newTestBooks(t)
	assert.Equal(t, "No clients yet; add one with aga invoice client add.\n", runClientList(t, r, formatTable))
	assert.Equal(t, "[]\n", runClientList(t, r, formatJSON))

	r = setupBooks(t)
	out := runClientList(t, r, formatTable)
	assert.Contains(t, out, "uab-example")
	assert.Contains(t, out, "LT123456789012")

	var list []invoices.Client
	require.NoError(t, json.Unmarshal([]byte(runClientList(t, r, formatJSON)), &list))
	require.Len(t, list, 1)
	assert.Equal(t, "uab-example", list[0].ID)

	assert.Contains(t, runClientList(t, r, formatCSV), "ID,Name,VAT ID,Payment term,Numbering,Items\nuab-example,UAB Example,LT123456789012,,,")

	_, err := runClientSet(t, r, "uab-example", "--numbering", "{n}/{mm}/{yyyy}")
	require.NoError(t, err)
	assert.Contains(t, runClientList(t, r, formatTable), "{n}/{mm}/{yyyy}")
	assert.Contains(t, runClientList(t, r, formatCSV), "uab-example,UAB Example,LT123456789012,,{n}/{mm}/{yyyy},")
	assert.Contains(t, runClientList(t, r, formatJSON), `"numbering": "{n}/{mm}/{yyyy}"`)
}

// discard is an io.Writer that drops what it gets
type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }
