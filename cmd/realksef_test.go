//go:build realksef

package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/ksef"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

// TestRealKSeF asks the KSeF test environment what the fake cannot tell
// about taking over an invoice the books lost the record of sending
// (docs/BOOKS.md, Issuing):
//
//  1. is the metadata query's invoiceNumber an exact match or a substring
//  2. does an invoice accepted moments ago show in a query by issue date
//  3. does KSeF's duplicate check (440) include the kind of invoice
//  4. does the UPO of the original session come after a 440
//
// It sends test invoices (no legal invoices) for the NIP of a KSeF test
// token, so it runs only with the realksef tag:
//
//	AGA_REAL_KSEF_TOKEN_FILE=dev/ksef-test-token AGA_REAL_KSEF_NIP=5253003362 \
//	  go test -tags realksef -run TestRealKSeF -v -timeout 40m ./cmd
//
// It logs the answers; it fails only when the setup fails
func TestRealKSeF(t *testing.T) {
	api, nip := realAPI(t)
	ctx := context.Background()
	const wait = 5 * time.Minute
	run := time.Now().UTC().Format("0102-150405")
	var answers []string
	answer := func(format string, args ...any) {
		t.Logf("ANSWER "+format, args...)
		answers = append(answers, sprintf(format, args...))
	}
	defer func() {
		t.Log("summary:")
		for _, a := range answers {
			t.Log("  " + a)
		}
	}()

	// the first invoice
	first := realDraft(t, nip, "AGA-T/"+run+"/1")
	firstXML := buildReal(t, first, time.Now())
	firstSub := sendReal(t, ctx, api, firstXML, ksef.NewSubmission(ksef.EnvTest, nip, first.Number, firstXML), wait)
	t.Logf("sent %s: KSeF %s, accepted %s, session %s", first.Number, firstSub.KSeFNumber, firstSub.AcceptedAt, firstSub.SessionReference)

	// 2. how soon the lookup by issue date finds it
	seen, m := pollFindIssued(t, ctx, api, first.Number, first.IssueDate.Time(), false, 15*time.Minute)
	if m == nil {
		answer("2: an invoice accepted at %s did not show in a query by issue date within 15 minutes", firstSub.AcceptedAt)
	} else {
		answer("2: the query by issue date found it %s after its acceptance was recorded (invoiceType %q, issueDate %q)", seen, m.InvoiceType, m.IssueDate)
	}

	// 1. exact or substring: an invoice whose number starts with the first's
	second := realDraft(t, nip, first.Number+"1")
	secondXML := buildReal(t, second, time.Now())
	sendReal(t, ctx, api, secondXML, ksef.NewSubmission(ksef.EnvTest, nip, second.Number, secondXML), wait)
	if _, m2 := pollFindIssued(t, ctx, api, second.Number, second.IssueDate.Time(), false, 15*time.Minute); m2 == nil {
		answer("1: undecided: the second invoice %s did not show in its own query", second.Number)
	} else {
		raw, err := api.QueryMetadata(ctx, ksef.MetadataFilter{SubjectType: ksef.SubjectSeller, DateType: "Issue",
			From: first.IssueDate.Time().AddDate(0, 0, -1), To: first.IssueDate.Time().AddDate(0, 0, 2), InvoiceNumber: first.Number})
		require.NoError(t, err)
		var numbers []string
		for _, r := range raw {
			numbers = append(numbers, r.InvoiceNumber)
		}
		if contains(numbers, second.Number) {
			answer("1: invoiceNumber %q is a substring match: the query gave %v (FindIssued keeps only the exact number)", first.Number, numbers)
		} else {
			answer("1: invoiceNumber %q is an exact match: the query gave %v", first.Number, numbers)
		}
	}

	// 4. a 440 for the first invoice in other bytes, and the UPO of its session
	againXML := buildReal(t, first, time.Now().Add(time.Minute))
	again := ksef.NewSubmission(ksef.EnvTest, nip, first.Number, againXML)
	err := api.Send(ctx, againXML, again, &realJournal{}, wait)
	var dup *ksef.DuplicateError
	switch {
	case errors.As(err, &dup):
		t.Logf("440: original %s, session %q", dup.KSeFNumber, dup.SessionReference)
		if dup.SessionReference == "" {
			answer("4: the 440 named no session of the original: no UPO can come after it")
			break
		}
		original, err := api.DownloadInvoice(ctx, dup.KSeFNumber, dup.Original.InvoiceHash)
		require.NoError(t, err)
		api.TakeOverDuplicate(ctx, again, dup, original, time.Now())
		j := &realJournal{}
		if err := api.Send(ctx, original, again, j, wait); err != nil {
			answer("4: the 440 named the original session %s, but its UPO did not come: %v", dup.SessionReference, err)
		} else {
			answer("4: the 440 named the original session, and its UPO came (%d bytes)", len(j.upo))
		}
	case err == nil:
		answer("4: undecided: KSeF accepted the same number again in other bytes (KSeF %s): no duplicate check by number?", again.KSeFNumber)
	default:
		answer("4: undecided: the second send of %s failed otherwise: %v", first.Number, err)
	}

	// 3. a correction numbered as the first invoice: is the kind in the key
	kor := realCorrection(t, first, firstSub.KSeFNumber)
	korXML := buildReal(t, kor, time.Now())
	korSub := ksef.NewSubmission(ksef.EnvTest, nip, kor.Number, korXML)
	err = api.Send(ctx, korXML, korSub, &realJournal{}, wait)
	switch {
	case err == nil && korSub.Status == ksef.StatusAccepted:
		answer("3: the kind is in the duplicate key: a correction numbered %s was accepted (KSeF %s) beside the invoice", kor.Number, korSub.KSeFNumber)
	case errors.As(err, &dup):
		answer("3: the kind is not in the duplicate key: the correction numbered %s got 440 against %s", kor.Number, dup.KSeFNumber)
	default:
		answer("3: undecided: the correction numbered %s ended %s: %v", kor.Number, korSub.Status, err)
	}
	if korSub.Status == ksef.StatusAccepted {
		if _, m := pollFindIssued(t, ctx, api, kor.Number, kor.IssueDate.Time(), true, 15*time.Minute); m != nil {
			answer("3: FindIssued finds the correction by its kind (invoiceType %q)", m.InvoiceType)
		} else {
			m, ok, err := api.FindSale(ctx, korSub.KSeFNumber)
			require.NoError(t, err)
			answer("3: FindIssued does not find the correction by its kind; KSeF shows it %v as invoiceType %q", ok, kindOf(m))
		}
	}
}

// TestRealKSeFMetadata prints what the KSeF test environment says of the
// invoice with the KSeF number AGA_REAL_KSEF_NUMBER, issued by the token's
// NIP; it sends nothing
func TestRealKSeFMetadata(t *testing.T) {
	number := os.Getenv("AGA_REAL_KSEF_NUMBER")
	if number == "" {
		t.Skip("AGA_REAL_KSEF_NUMBER names a KSeF number")
	}
	api, _ := realAPI(t)
	m, ok, err := api.FindSale(context.Background(), number)
	require.NoError(t, err)
	require.True(t, ok, "KSeF shows no invoice %s", number)
	t.Logf("ANSWER %s: invoiceNumber %q, invoiceType %q, issueDate %q, acquired %s", number, m.InvoiceNumber, m.InvoiceType, m.IssueDate, m.AcquisitionDate)
}

// realAPI is the API of the KSeF test environment for the token in
// AGA_REAL_KSEF_TOKEN_FILE (a path from the module root or absolute) and
// its NIP, AGA_REAL_KSEF_NIP
func realAPI(t *testing.T) (*ksef.API, string) {
	t.Helper()
	tokenFile, nip := os.Getenv("AGA_REAL_KSEF_TOKEN_FILE"), os.Getenv("AGA_REAL_KSEF_NIP")
	if tokenFile == "" || nip == "" {
		t.Skip("AGA_REAL_KSEF_TOKEN_FILE and AGA_REAL_KSEF_NIP name a KSeF test token and its NIP")
	}
	if !filepath.IsAbs(tokenFile) {
		tokenFile = filepath.Join("..", tokenFile) // the tests run in cmd/
	}
	token, err := os.ReadFile(tokenFile)
	require.NoError(t, err)
	return ksef.NewAPI(ksef.EnvTest, ksef.TokenAuthenticator{NIP: nip, Token: strings.TrimSpace(string(token))}), nip
}

func kindOf(m *ksef.InvoiceMetadata) string {
	if m == nil {
		return ""
	}
	return m.InvoiceType
}

// realJournal keeps a submission in memory
type realJournal struct{ upo []byte }

func (j *realJournal) Save(*ksef.Submission) error { return nil }
func (j *realJournal) WriteUPO(upo []byte) (string, error) {
	j.upo = upo
	return "fv.upo.xml", nil
}

// realDraft is the example draft as an invoice of nip, numbered number,
// issued today for last month's services
func realDraft(t *testing.T, nip, number string) fa3.Draft {
	t.Helper()
	data, err := os.ReadFile(exampleDraftFile)
	require.NoError(t, err)
	d, err := fa3.DecodeDraft(data)
	require.NoError(t, err)
	now := time.Now().In(warsaw(t))
	today := books.NewDate(now.Year(), now.Month(), now.Day())
	last := today.Month().Prev()
	d.Number, d.IssueDate = number, today
	d.Seller.NIP = nip
	d.ServicePeriod = books.Period{From: last.FirstDay(), To: last.LastDay()}
	d.Payment.DueDate = today.AddDays(14)
	return d
}

// realCorrection corrects invoice d, accepted as ksefNumber, down by 100,
// under d's own number
func realCorrection(t *testing.T, d fa3.Draft, ksefNumber string) fa3.Draft {
	t.Helper()
	kor := d
	kor.Items = append([]books.InvoiceItem(nil), d.Items...)
	kor.Items[0].NetPrice = books.NewMoney(d.Items[0].NetPrice.Sub(decimal.NewFromInt(100)))
	kor.Correction = &fa3.Correction{Cause: books.CauseMistake, Reason: "aga realksef check",
		Corrects:    fa3.Corrected{Number: d.Number, IssueDate: d.IssueDate, KSeFNumber: ksefNumber},
		ItemsBefore: d.Items}
	return kor
}

func buildReal(t *testing.T, d fa3.Draft, at time.Time) []byte {
	t.Helper()
	xml, err := fa3.Build(d, at, fa3.SystemInfoPrefix+" realksef")
	require.NoError(t, err)
	return xml
}

func sendReal(t *testing.T, ctx context.Context, api *ksef.API, xml []byte, sub *ksef.Submission, wait time.Duration) *ksef.Submission {
	t.Helper()
	require.NoError(t, api.Send(ctx, xml, sub, &realJournal{}, wait), "send %s", sub.InvoiceNumber)
	require.Equal(t, ksef.StatusAccepted, sub.Status)
	return sub
}

// pollFindIssued asks every 20 seconds until KSeF shows the invoice or limit
// passes; it returns how long it took
func pollFindIssued(t *testing.T, ctx context.Context, api *ksef.API, number string, issued time.Time, correction bool, limit time.Duration) (time.Duration, *ksef.InvoiceMetadata) {
	t.Helper()
	start := time.Now()
	for {
		m, err := api.FindIssued(ctx, number, issued, correction)
		if err != nil && !ksef.TooManyRequests(err) {
			require.NoError(t, err)
		}
		if m != nil {
			return time.Since(start).Round(time.Second), m
		}
		if time.Since(start) > limit {
			return time.Since(start), nil
		}
		time.Sleep(20 * time.Second)
	}
}

func warsaw(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Europe/Warsaw")
	require.NoError(t, err)
	return loc
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func sprintf(format string, args ...any) string {
	return strings.TrimSpace(fmt.Sprintf(format, args...))
}

// TestRealKSeFReadOnly asks the KSeF test environment what a token with only
// the permission to read invoices may do, for books next to another program
// (aga ksef config --read-only; docs/BOOKS.md, Books next to another
// program):
//
//  1. does the metadata query of invoice fetch work, for sales and purchases
//  2. does downloading an invoice's XML work
//  3. what does a send answer, and on which path
//
// It sends nothing that KSeF accepts with such a token, but needs one, so it
// runs only with the realksef tag:
//
//	AGA_REAL_KSEF_READ_TOKEN_FILE=dev/ksef-test-read-token AGA_REAL_KSEF_NIP=5253003362 \
//	  go test -tags realksef -run TestRealKSeFReadOnly -v -timeout 10m ./cmd
//
// It logs the answers; it fails only when the setup fails
func TestRealKSeFReadOnly(t *testing.T) {
	tokenFile, nip := os.Getenv("AGA_REAL_KSEF_READ_TOKEN_FILE"), os.Getenv("AGA_REAL_KSEF_NIP")
	if tokenFile == "" || nip == "" {
		t.Skip("AGA_REAL_KSEF_READ_TOKEN_FILE and AGA_REAL_KSEF_NIP name a KSeF test token that may only read invoices, and its NIP")
	}
	if !filepath.IsAbs(tokenFile) {
		tokenFile = filepath.Join("..", tokenFile) // the tests run in cmd/
	}
	token, err := os.ReadFile(tokenFile)
	require.NoError(t, err)
	api := ksef.NewAPI(ksef.EnvTest, ksef.TokenAuthenticator{NIP: nip, Token: strings.TrimSpace(string(token))})
	ctx := context.Background()
	var answers []string
	answer := func(format string, args ...any) {
		t.Logf("ANSWER "+format, args...)
		answers = append(answers, sprintf(format, args...))
	}
	defer func() {
		t.Log("summary:")
		for _, a := range answers {
			t.Log("  " + a)
		}
	}()

	// 1. the metadata query, as invoice fetch asks it
	to := time.Now()
	from := to.AddDate(0, 0, -80)
	sales, err := api.Invoices(ctx, ksef.SubjectSeller, from, to)
	if err != nil {
		answer("1: the query of sales failed: %v", err)
	} else {
		answer("1: the query of sales gave %d invoice(s)", len(sales))
	}
	purchases, err := api.Invoices(ctx, ksef.SubjectBuyer, from, to)
	if err != nil {
		answer("1: the query of purchases failed: %v", err)
	} else {
		answer("1: the query of purchases gave %d invoice(s)", len(purchases))
	}

	// 2. the XML of an invoice
	all := append(sales, purchases...)
	if len(all) == 0 {
		answer("2: undecided: no invoice in the last 80 days to download")
	} else {
		m := all[0]
		xml, err := api.DownloadInvoice(ctx, m.KSeFNumber, m.InvoiceHash)
		if err != nil {
			answer("2: downloading %s failed: %v", m.KSeFNumber, err)
		} else {
			answer("2: downloaded %s, %d bytes", m.KSeFNumber, len(xml))
		}
	}

	// 3. a send
	d := realDraft(t, nip, "AGA-RO/"+time.Now().UTC().Format("0102-150405"))
	xml := buildReal(t, d, time.Now())
	sub := ksef.NewSubmission(ksef.EnvTest, nip, d.Number, xml)
	err = api.Send(ctx, xml, sub, &realJournal{}, time.Minute)
	switch {
	case err == nil:
		answer("3: the send was accepted (%s): the token can issue after all", sub.KSeFNumber)
	default:
		answer("3: the send failed (status %q, session %q): %v", sub.Status, sub.SessionReference, err)
	}
}
