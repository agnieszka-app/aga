package cmd

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/ksef"
	"github.com/agnieszka-app/aga/internal/ksef/fake"
	"github.com/agnieszka-app/aga/internal/types"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	sendNIP   = "5555555555"
	sendToken = "test-token"
)

// ksefTestID is the credentials id of test books
const ksefTestID = "0123456789abcdef"

// withFakeKSeF points the KSeF commands at a fake KSeF and stores a token for
// the books AGA_BOOKS_DIR names, in env, making test books when it names
// none; the client's clock moves only when it waits
func withFakeKSeF(t *testing.T, env string) *fake.Server {
	t.Helper()
	f := fake.New(t, sendNIP, sendToken)
	t.Setenv(ksef.BaseURLEnv, f.URL)
	oldNew := newKSeFAPI
	t.Cleanup(func() { newKSeFAPI = oldNew })
	setKSeFCredentials(t, env)
	newKSeFAPI = func(e ksef.Environment, auth ksef.Authenticator) *ksef.API {
		api := oldNew(e, auth)
		now := f.Now
		api.Now = func() time.Time { return now }
		api.Sleep = func(ctx context.Context, d time.Duration) error { now = now.Add(d); return nil }
		return api
	}
	return f
}

// setKSeFCredentials stores a KSeF token for the books AGA_BOOKS_DIR names,
// in env, making test books when it names none
func setKSeFCredentials(t *testing.T, env string) *repo.Repo {
	t.Helper()
	r, err := openBooks()
	if err != nil {
		r = newTestBooks(t)
	}
	storeKSeF(t, r, env, &types.KSeFCredentials{Token: sendToken})
	return r
}

// storeKSeF commits a ksef block for env in the books r and stores creds
// under its id, as ksef config does: with the insecure storage of the tests
// the books' .gitignore leaves them out of git
func storeKSeF(t *testing.T, r *repo.Repo, env string, creds *types.KSeFCredentials) {
	t.Helper()
	e, err := ksef.ParseEnvironment(env)
	require.NoError(t, err)
	c, err := books.LoadConfig(r.FS())
	require.NoError(t, err)
	c.KSeF = &books.KSeFConfig{Environment: string(e), Credentials: ksefTestID}
	require.NoError(t, r.EnsureIgnore(repo.CredentialsIgnore))
	require.NoError(t, commitConfig(context.Background(), r, c, "config: ksef "+string(e)))
	require.NoError(t, ksef.SaveCredentials(r.Dir(), ksefTestID, creds))
}

// writeInvoiceXML writes the example draft as FA(3) XML into a temp dir
func writeInvoiceXML(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(exampleDraftFile)
	require.NoError(t, err)
	d, err := fa3.DecodeDraft(data)
	require.NoError(t, err)
	xml, err := fa3.Build(d, time.Date(2026, 10, 31, 9, 0, 0, 0, time.UTC), "Agnieszka (aga) test")
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "fv.xml")
	require.NoError(t, os.WriteFile(path, xml, 0o600))
	return path
}

func runKSeFSend(t *testing.T, path, input string, args ...string) (string, string, error) {
	t.Helper()
	o := &ksefSendOptions{}
	parseOpts(t, o, args...)
	if err := o.parse(); err != nil {
		return "", "", err
	}
	r, err := openBooks()
	require.NoError(t, err)
	var out, errOut bytes.Buffer
	err = o.run(context.Background(), r, path, ioStreams{in: strings.NewReader(input), out: &out, errOut: &errOut})
	return out.String(), errOut.String(), err
}

func TestKSeFSend_Accepted(t *testing.T) {
	f := withFakeKSeF(t, "test")
	path := writeInvoiceXML(t)

	out, errOut, err := runKSeFSend(t, path, "y\n")
	require.NoError(t, err)
	assert.Contains(t, out, "Invoice:     FV/2026/10/001")
	assert.Contains(t, out, "Buyer:       UAB Example (LT123456789)")
	assert.Contains(t, out, "Net total:   8000.00 EUR")
	assert.Contains(t, out, "Environment: test")
	assert.NotContains(t, out, "production")
	assert.Contains(t, errOut, "Invoice FV/2026/10/001 is in KSeF")

	invs := f.Invoices()
	require.Len(t, invs, 1)
	assert.Contains(t, out, invs[0].KSeFNumber)
	assert.FileExists(t, ksef.UPOPath(path))
	sub, err := ksef.LoadSubmission(ksef.SubmissionPath(path))
	require.NoError(t, err)
	assert.Equal(t, ksef.StatusAccepted, sub.Status)
	assert.Equal(t, invs[0].KSeFNumber, sub.KSeFNumber)

	// a second run shows the result and sends nothing
	_, errOut, err = runKSeFSend(t, path, "")
	require.NoError(t, err)
	assert.Contains(t, errOut, "Invoice FV/2026/10/001 is in KSeF already")
	assert.Equal(t, 1, f.Count("POST /sessions/online"))
}

func TestKSeFSend_ProductionWarns(t *testing.T) {
	withFakeKSeF(t, "production")
	out, _, err := runKSeFSend(t, writeInvoiceXML(t), "n\n")
	require.ErrorIs(t, err, errCancelled)
	assert.Contains(t, out, "Environment: prod")
	assert.Contains(t, out, "legal invoice in KSeF production")
}

func TestKSeFSend_Declined(t *testing.T) {
	f := withFakeKSeF(t, "test")
	path := writeInvoiceXML(t)
	_, _, err := runKSeFSend(t, path, "n\n")
	require.ErrorIs(t, err, errCancelled)
	assert.Empty(t, f.Requests())
	assert.NoFileExists(t, ksef.SubmissionPath(path))
}

func TestKSeFSend_ResumesPending(t *testing.T) {
	f := withFakeKSeF(t, "test")
	f.InvoicePolls = 1000
	path := writeInvoiceXML(t)
	_, errOut, err := runKSeFSend(t, path, "", "--yes", "--wait", "5s")
	require.ErrorIs(t, err, ksef.ErrPending)
	assert.Contains(t, errOut, "Record: "+ksef.SubmissionPath(path))

	f.FinishProcessing()
	_, errOut, err = runKSeFSend(t, path, "")
	require.NoError(t, err, "no confirmation: the invoice was sent already")
	assert.Contains(t, errOut, "Continuing the send of invoice FV/2026/10/001 (pending)")
	assert.Equal(t, 1, f.Count("POST /sessions/online"))
}

func TestKSeFSend_FinishesMissingUPO(t *testing.T) {
	f := withFakeKSeF(t, "test")
	f.FailUPO = true
	path := writeInvoiceXML(t)
	_, _, err := runKSeFSend(t, path, "", "--yes")
	require.Error(t, err)
	assert.NoFileExists(t, ksef.UPOPath(path))

	f.FailUPO = false
	_, _, err = runKSeFSend(t, path, "")
	require.NoError(t, err)
	assert.FileExists(t, ksef.UPOPath(path))
	assert.Equal(t, 1, f.Count("POST /sessions/online"))
}

func TestKSeFSend_Rejected(t *testing.T) {
	f := withFakeKSeF(t, "test")
	f.Reject = &fake.Status{Code: 450, Description: "Błąd weryfikacji semantyki dokumentu faktury"}
	_, _, err := runKSeFSend(t, writeInvoiceXML(t), "", "--yes")
	var rejected *ksef.RejectedError
	require.True(t, errors.As(err, &rejected), "%v", err)
	assert.Contains(t, err.Error(), "KSeF rejected invoice FV/2026/10/001: 450")
}

func TestKSeFSend_Errors(t *testing.T) {
	f := withFakeKSeF(t, "test")
	path := writeInvoiceXML(t)
	r, err := openBooks()
	require.NoError(t, err)

	_, _, err = runKSeFSend(t, path, "", "--resend")
	assert.ErrorContains(t, err, "was not sent yet; send it without --resend")

	_, _, err = runKSeFSend(t, path, "", "--yes")
	require.NoError(t, err)
	_, _, err = runKSeFSend(t, path, "", "--resend")
	assert.ErrorContains(t, err, "is accepted in KSeF; only an unresolved send can be sent again")

	storeKSeF(t, r, "demo", &types.KSeFCredentials{Token: sendToken})
	_, _, err = runKSeFSend(t, path, "", "--yes")
	assert.ErrorContains(t, err, "was sent to the KSeF test environment, but the books use the KSeF demo environment")

	// an XML aga did not write is not sent
	storeKSeF(t, r, "test", &types.KSeFCredentials{Token: sendToken})
	_, _, err = runKSeFSend(t, "../internal/fa3/testdata/real/infakt.xml", "", "--yes")
	assert.ErrorContains(t, err, "unexpected attribute schemaLocation")

	_, _, err = runKSeFSend(t, "../internal/fa3/testdata/correction-decrease.xml", "", "--yes")
	assert.ErrorContains(t, err, "is a correction invoice; aga sends corrections of the invoices it issued with aga invoice issue")

	_, _, err = runKSeFSend(t, path, "", "--wait", "0s")
	assert.ErrorContains(t, err, "--wait must be positive")
	assert.Equal(t, 1, f.Count("POST /sessions/online"))
}

func TestKSeFSend_ChangedXML(t *testing.T) {
	withFakeKSeF(t, "test")
	path := writeInvoiceXML(t)
	_, _, err := runKSeFSend(t, path, "", "--yes")
	require.NoError(t, err)

	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, append(data, '\n'), 0o600))
	_, _, err = runKSeFSend(t, path, "", "--yes")
	assert.ErrorContains(t, err, "the XML changed after it was sent")
}

func TestKSeFSend_BooksOfAnotherTaxpayer(t *testing.T) {
	newTestBooksWith(t, "--nip", "1234563218")
	f := withFakeKSeF(t, "test")
	_, _, err := runKSeFSend(t, writeInvoiceXML(t), "", "--yes")
	assert.EqualError(t, err, "invoice FV/2026/10/001 is issued by NIP 5555555555, but the books are for NIP 1234563218")
	assert.Empty(t, f.Requests())
}

func TestKSeFSend_OutsideBooks(t *testing.T) {
	t.Setenv(booksDirEnv, t.TempDir())
	cmd, _, err := rootCmd.Find([]string{"ksef", "send"})
	require.NoError(t, err)
	err = cmd.RunE(cmd, []string{writeInvoiceXML(t)})
	assert.ErrorIs(t, err, repo.ErrNotBooks)
}

// an XML whose record aga rebuilt from KSeF is in KSeF already: nothing is
// sent and no UPO is asked for
func TestKSeFSend_TakenOver(t *testing.T) {
	f := withFakeKSeF(t, "test")
	path := writeInvoiceXML(t)
	xml, err := os.ReadFile(path)
	require.NoError(t, err)
	sub := ksef.TakenOver(ksef.EnvTest, "5555555555", "FV/2026/10/001", xml, "5555555555-20261031-0000000000A1-A1",
		time.Date(2026, 10, 31, 9, 1, 0, 0, time.UTC), time.Date(2026, 11, 8, 10, 0, 0, 0, time.UTC))
	require.NoError(t, ksef.FileJournal{XMLPath: path}.Save(sub))

	_, errOut, err := runKSeFSend(t, path, "")
	require.NoError(t, err)
	assert.Contains(t, errOut, "Invoice FV/2026/10/001 is in KSeF already")
	assert.Zero(t, f.Count("POST /sessions/online"))
}

// a number another invoice has in KSeF: ksef send gives today's advice, in
// every language
func TestKSeFSend_DuplicateOfAnotherInvoice(t *testing.T) {
	f := withFakeKSeF(t, "test")
	f.AddSale(fake.Sale{KSeFNumber: "5555555555-20261031-0000000000A1-A1", InvoiceNumber: "FV/2026/10/001", Currency: "EUR",
		IssueDate: time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC), Net: "100.00", Gross: "100.00", XML: []byte("<Faktura/>")})
	withLanguage(t)
	path := writeInvoiceXML(t)

	_, _, err := runKSeFSend(t, path, "", "--yes")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "KSeF already has another invoice numbered FV/2026/10/001 from this seller (KSeF number 5555555555-20261031-0000000000A1-A1); give this invoice a new number")
	i18n.Set(i18n.PL)
	assert.Contains(t, i18n.Localize(err), "KSeF ma już inną fakturę tego sprzedawcy o numerze FV/2026/10/001")
}
