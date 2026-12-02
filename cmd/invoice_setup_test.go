package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/invoices"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const infaktXML = "../internal/fa3/testdata/real/infakt.xml"

func runInvoiceSetup(t *testing.T, r *repo.Repo, args ...string) (string, string, error) {
	t.Helper()
	o := &invoiceSetupOptions{}
	cmd := parseOpts(t, o, args...)
	if err := o.parse(cmd); err != nil {
		return "", "", err
	}
	s, out, errOut := testStreams("")
	err := o.run(context.Background(), r, s)
	return out.String(), errOut.String(), err
}

func runProfileSet(t *testing.T, r *repo.Repo, args ...string) (string, error) {
	t.Helper()
	o := &invoiceProfileSetOptions{}
	cmd := parseOpts(t, o, args...)
	if err := o.parse(cmd); err != nil {
		return "", err
	}
	s, out, _ := testStreams("")
	err := o.run(context.Background(), r, s)
	return out.String(), err
}

// setupBooks are test books with the profile and the client of the inFakt
// invoice
func setupBooks(t *testing.T) *repo.Repo {
	t.Helper()
	r := newTestBooks(t)
	_, _, err := runInvoiceSetup(t, r, "--from", infaktXML, "--client-id", "uab-example")
	require.NoError(t, err)
	return r
}

func TestInvoiceSetup_FromInFaktXML(t *testing.T) {
	r := newTestBooks(t)
	out, errOut, err := runInvoiceSetup(t, r, "--from", infaktXML)
	require.NoError(t, err)
	assert.Equal(t, "invoice: setup", lastCommitMessage(t, r))
	assert.Contains(t, errOut, `is marked "metoda kasowa" (P_16); new invoices are not`)

	p, err := invoices.LoadProfile(r.FS())
	require.NoError(t, err)
	assert.Equal(t, "Jan Kowalski", p.Seller.Name)
	assert.Equal(t, "ul. Prosta 1/2, 00-001 Warszawa", p.Seller.Address.Line1)
	assert.Equal(t, invoices.DefaultNumbering, p.Numbering)
	assert.False(t, p.CashAccounting)
	assert.Nil(t, p.Seller.Contact)
	assert.Empty(t, p.Validate())

	c, err := invoices.LoadClient(r.FS(), "uab-example")
	require.NoError(t, err)
	assert.Equal(t, "UAB Example", c.Name)
	assert.Equal(t, "LT123456789012", c.VATID)
	require.NotEmpty(t, c.Items)
	assert.Nil(t, c.TermDays, "the term is the profile's")

	assert.Contains(t, out, "Seller:")
	assert.Contains(t, out, "NIP:           5555555555\n")
	assert.Contains(t, out, "\nClient uab-example: UAB Example, LT123456789012\n")
	assert.Contains(t, out, "aga invoice profile set --phone … --email …")
	status, err := r.Status(context.Background())
	require.NoError(t, err)
	assert.Empty(t, status)
}

func TestInvoiceSetup_FromDraft(t *testing.T) {
	r := newTestBooks(t)
	_, errOut, err := runInvoiceSetup(t, r, "--from", "../schemas/examples/invoice-draft.json",
		"--client-id", "uab", "--numbering", "{nnn}/{yyyy}", "--term-days", "30")
	require.NoError(t, err)
	assert.Empty(t, errOut)

	p, err := invoices.LoadProfile(r.FS())
	require.NoError(t, err)
	assert.Equal(t, "{nnn}/{yyyy}", p.Numbering)
	assert.Equal(t, 30, p.Payment.TermDays)
	assert.Equal(t, "WBKPPLPP", p.Payment.SWIFT)
	_, err = invoices.LoadClient(r.FS(), "uab")
	require.NoError(t, err)

	// without --term-days, the source's gap: 2026-10-31 to 2026-11-14
	r = newTestBooks(t)
	_, _, err = runInvoiceSetup(t, r, "--from", "../schemas/examples/invoice-draft.json")
	require.NoError(t, err)
	p, err = invoices.LoadProfile(r.FS())
	require.NoError(t, err)
	assert.Equal(t, 14, p.Payment.TermDays)
}

func TestInvoiceSetup_Refusals(t *testing.T) {
	r := setupBooks(t)
	_, _, err := runInvoiceSetup(t, r, "--from", infaktXML)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "the books have an invoice profile already (invoices/profile.json)")

	r = newTestBooks(t)
	_, _, err = runInvoiceSetup(t, r)
	assert.ErrorContains(t, err, "--from is required")
	_, _, err = runInvoiceSetup(t, r, "--from", infaktXML, "--term-days", "-1")
	assert.ErrorContains(t, err, "--term-days -1 is negative")

	other := filepath.Join(t.TempDir(), "other.xml")
	data, err := os.ReadFile(infaktXML)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(other, []byte(strings.Replace(string(data), "<tns:NIP>5555555555</tns:NIP>", "<tns:NIP>1234563218</tns:NIP>", 1)), 0o600))
	_, _, err = runInvoiceSetup(t, r, "--from", other)
	assert.ErrorContains(t, err, "has NIP 1234563218, the books are for 5555555555")

	_, _, err = runInvoiceSetup(t, r, "--from", infaktXML, "--numbering", "FV/{nnn}")
	assert.ErrorContains(t, err, "has no year")

	require.NoError(t, r.WriteFile("notes.txt", []byte("x")))
	_, _, err = runInvoiceSetup(t, r, "--from", infaktXML)
	var dirty *repo.DirtyError
	assert.ErrorAs(t, err, &dirty)
	assert.False(t, r.Exists(invoices.ProfilePath), "nothing written")
}

func TestInvoiceProfileSet(t *testing.T) {
	r := setupBooks(t)

	out, err := runProfileSet(t, r, "--phone", "123456789", "--email", "jan@example.com",
		"--bank-account", "pl61 1090 1014 0000 0712 1981 2874", "--swift", "wbkpplpp", "--term-days", "30", "--issuer", "Jan Kowalski")
	require.NoError(t, err)
	assert.Equal(t, "invoice: profile", lastCommitMessage(t, r))
	assert.Contains(t, out, "Phone:         123456789\n")
	assert.Contains(t, out, "Payment term:  30 day(s)\n")

	p, err := invoices.LoadProfile(r.FS())
	require.NoError(t, err)
	require.NotNil(t, p.Seller.Contact)
	assert.Equal(t, "jan@example.com", p.Seller.Contact.Email)
	assert.Equal(t, "PL61109010140000071219812874", p.Payment.BankAccount)
	assert.Equal(t, "WBKPPLPP", p.Payment.SWIFT)
	assert.Equal(t, "Jan Kowalski", p.Issuer)
	assert.Equal(t, "Jan Kowalski", p.Seller.Name, "fields not given stay")

	_, err = runProfileSet(t, r, "--phone", "", "--email", "")
	require.NoError(t, err)
	p, err = invoices.LoadProfile(r.FS())
	require.NoError(t, err)
	assert.Nil(t, p.Seller.Contact, "an empty value removes the contact")

	_, err = runProfileSet(t, r, "--cash-accounting")
	require.NoError(t, err)
	p, err = invoices.LoadProfile(r.FS())
	require.NoError(t, err)
	assert.True(t, p.CashAccounting)

	out, err = runProfileSet(t, r, "--correction-numbering", "FK/{yyyy}/{nnn}")
	require.NoError(t, err)
	assert.Contains(t, out, "Corrections:   FK/{yyyy}/{nnn}\n")
	_, err = runProfileSet(t, r, "--correction-numbering", "")
	require.NoError(t, err)
	p, err = invoices.LoadProfile(r.FS())
	require.NoError(t, err)
	assert.Equal(t, invoices.DefaultCorrectionNumbering, p.CorrectionPattern(), "an empty value goes back to the default")
	_, err = runProfileSet(t, r, "--correction-numbering", "FK/{nnn}")
	assert.ErrorContains(t, err, "correction_numbering: numbering \"FK/{nnn}\" has no year")
}

func TestInvoiceProfileSet_Refusals(t *testing.T) {
	r := setupBooks(t)
	before := head(t, r)

	_, err := runProfileSet(t, r)
	assert.ErrorContains(t, err, "nothing to change")
	_, err = runProfileSet(t, r, "--swift", "WBK")
	assert.ErrorContains(t, err, "invoices/profile.json: payment.swift WBK is not a SWIFT/BIC code")
	_, err = runProfileSet(t, r, "--email", "jan")
	assert.ErrorContains(t, err, `seller.contact.email "jan" is not an e-mail address`)
	assert.Equal(t, before, head(t, r), "nothing committed")

	_, err = runProfileSet(t, newTestBooks(t), "--phone", "1")
	assert.ErrorContains(t, err, "create it with aga invoice setup")
}
