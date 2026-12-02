package cmd

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// runKSeFShow parses args like the CLI would and runs ksef show for number
func runKSeFShow(t *testing.T, number string, args ...string) (string, error) {
	t.Helper()
	o := &ksefShowOptions{}
	parseOpts(t, o, args...)
	s, out, _ := testStreams("")
	err := o.run(context.Background(), number, s)
	return out.String(), err
}

func TestKSeFShow_Text(t *testing.T) {
	withKSeFPurchases(t)

	out, err := runKSeFShow(t, "9876543210-20260915-0000000000AB-01")
	require.NoError(t, err)
	assert.Contains(t, out, "KSeF Reference: 9876543210-20260915-0000000000AB-01\n")
	assert.Contains(t, out, "Type:           Vat\nIssue Date:     2026-09-15\n")
	assert.Contains(t, out, "  Biuro Rachunkowe Sp. z o.o.\n  NIP: 9876543210\n")
	assert.Contains(t, out, "  Gross Amount: 123.00 PLN\n")
	assert.NotContains(t, out, "\x1b", "no colour in a buffer")
	assert.NotContains(t, out, "Environment", "progress goes to stderr")

	out, err = runKSeFShow(t, "1234563218-20260920-0000000000CD-02")
	require.NoError(t, err)
	assert.Contains(t, out, "  Gross Amount: 50.00 EUR\n", "amounts carry the invoice's currency")
}

func TestKSeFShow_JSON(t *testing.T) {
	withKSeFPurchases(t)

	out, err := runKSeFShow(t, "1234563218-20260920-0000000000CD-02", "--json")
	require.NoError(t, err)

	var got map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &got))
	assert.Equal(t, "INV-77", got["invoice_number"])
}

func TestKSeFShow_Errors(t *testing.T) {
	withKSeFPurchases(t)

	_, err := runKSeFShow(t, "9876543210-20260915-0000000000EF-09")
	assert.EqualError(t, err, "9876543210-20260915-0000000000EF-09 is not among the invoices issued to you in KSeF")

	_, err = runKSeFShow(t, "FV/9/2026")
	assert.EqualError(t, err, "failed to get KSeF invoice: FV/9/2026 is not a KSeF number (NIP-YYYYMMDD-XXXXXXXXXXXX-XX)")

	r, err := openBooks()
	require.NoError(t, err)
	require.NoError(t, os.Remove(filepath.Join(r.Dir(), ".credentials", "ksef_credentials."+ksefTestID+".cred")))
	_, err = runKSeFShow(t, "9876543210-20260915-0000000000AB-01")
	assert.EqualError(t, err, "failed to load credentials: no KSeF credentials for the books in "+r.Dir()+": run aga ksef config --token <token> there")
}
