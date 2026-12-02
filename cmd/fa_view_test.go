package cmd

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/ksef"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var updateGolden = flag.Bool("update", false, "regenerate golden files")

// invoiceWithRecord writes the example invoice as XML with a KSeF record in
// status next to it; nil writes no record
func invoiceWithRecord(t *testing.T, status ksef.SubmissionStatus) string {
	t.Helper()
	path := writeInvoiceXML(t)
	if status == "" {
		return path
	}
	xml, err := os.ReadFile(path)
	require.NoError(t, err)
	sub := ksef.NewSubmission(ksef.EnvTest, sendNIP, "FV/2026/10/001", xml)
	sub.Status, sub.SessionReference, sub.InvoiceReference = status, "20261031-SO-0000000001-00", "20261031-EE-0000000002-00"
	if status == ksef.StatusAccepted {
		at := time.Date(2026, 10, 31, 10, 0, 0, 0, time.UTC)
		sub.KSeFNumber, sub.AcceptedAt = "5555555555-20261031-0123456789AB-01", &at
	}
	require.NoError(t, ksef.FileJournal{XMLPath: path}.Save(sub))
	return path
}

func runFaView(t *testing.T, path string, args ...string) (string, string, error) {
	t.Helper()
	o := &faViewOptions{}
	parseOpts(t, o, args...)
	var out, errOut bytes.Buffer
	err := o.run(path, ioStreams{in: strings.NewReader(""), out: &out, errOut: &errOut})
	return out.String(), errOut.String(), err
}

func assertGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "fa-view", name)
	if *updateGolden {
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(got), 0o644))
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, string(want), got)
}

func TestFaView(t *testing.T) {
	tests := []struct {
		name   string
		status ksef.SubmissionStatus
		args   []string
		golden string
		warn   string
	}{
		{"accepted", ksef.StatusAccepted, nil, "accepted.json", ""},
		{"pending", ksef.StatusPending, []string{"--pending"}, "pending.json", "the copy says OFFLINE under the QR code"},
		{"not sent", "", []string{"--draft"}, "draft.json", "the copy is a draft, not an invoice"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, errOut, err := runFaView(t, invoiceWithRecord(t, tt.status), tt.args...)
			require.NoError(t, err)
			assertGolden(t, tt.golden, out)
			if tt.warn == "" {
				assert.Empty(t, errOut)
			} else {
				assert.Contains(t, errOut, tt.warn)
			}
			var v fa3.InvoiceView
			require.NoError(t, json.Unmarshal([]byte(out), &v))
			assert.Equal(t, fa3.SchemaView, v.Schema)
		})
	}
}

func TestFaViewRefusals(t *testing.T) {
	_, _, err := runFaView(t, invoiceWithRecord(t, ""))
	assert.ErrorContains(t, err, "was not sent to KSeF")
	_, _, err = runFaView(t, invoiceWithRecord(t, ksef.StatusPending))
	assert.ErrorContains(t, err, "has no KSeF number yet")
	_, _, err = runFaView(t, invoiceWithRecord(t, ksef.StatusRejected), "--pending")
	assert.ErrorContains(t, err, "show it as a draft (--draft)")
	_, _, err = runFaView(t, filepath.Join(t.TempDir(), "none.xml"))
	assert.ErrorContains(t, err, "read ")
}

// a domestic invoice's view: the buyer's NIP, the VAT per rate, the gross due
func TestFaView_Domestic(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "internal", "fa3", "testdata", "domestic-split-payment.xml"))
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "fv.xml")
	require.NoError(t, os.WriteFile(path, data, 0o600))
	out, _, err := runFaView(t, path, "--draft")
	require.NoError(t, err)
	assertGolden(t, "domestic-draft.json", out)
	var v fa3.InvoiceView
	require.NoError(t, json.Unmarshal([]byte(out), &v))
	assert.Equal(t, "5260250274 15990.00", v.Buyer.NIP+" "+v.AmountDue.StringFixed(2))
}
