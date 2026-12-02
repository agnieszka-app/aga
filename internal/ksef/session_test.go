package ksef

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/ksef/fake"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// memJournal keeps every saved state with the requests the fake had seen at
// that moment, so tests can check what was saved before which request
type memJournal struct {
	f       *fake.Server
	saves   []Submission
	seen    [][]string
	upo     []byte
	failAt  int // fail the n-th save (1-based), 0 never
	saveErr error
}

func (j *memJournal) Save(s *Submission) error {
	if j.failAt == len(j.saves)+1 {
		j.failAt = 0
		return j.saveErr
	}
	cp := *s
	j.saves = append(j.saves, cp)
	j.seen = append(j.seen, j.f.Requests())
	return nil
}

func (j *memJournal) WriteUPO(upo []byte) (string, error) {
	j.upo = upo
	return "fv.upo.xml", nil
}

func (j *memJournal) statuses() []SubmissionStatus {
	var out []SubmissionStatus
	for _, s := range j.saves {
		out = append(out, s.Status)
	}
	return out
}

func newSendTest(t *testing.T) (*fake.Server, *API, *memJournal) {
	t.Helper()
	f := fake.New(t, testNIP, testToken)
	api := newTestAPI(t, f, TokenAuthenticator{NIP: testNIP, Token: testToken})
	return f, api, &memJournal{f: f}
}

const sendWait = 2 * time.Minute

func TestSendAccepted(t *testing.T) {
	f, api, j := newSendTest(t)
	f.InvoicePolls = 3
	xml := testXML("FV/2026/10/001")
	sub := NewSubmission(EnvTest, testNIP, "FV/2026/10/001", xml)

	require.NoError(t, api.Send(context.Background(), xml, sub, j, sendWait))

	invs := f.Invoices()
	require.Len(t, invs, 1)
	assert.Equal(t, xml, invs[0].XML, "KSeF decrypts the exact bytes")
	assert.Equal(t, StatusAccepted, sub.Status)
	assert.Equal(t, invs[0].KSeFNumber, sub.KSeFNumber)
	assert.Equal(t, invs[0].Acquired, *sub.AcceptedAt, "the time KSeF assigned the number")
	assert.Equal(t, invs[0].Session, sub.SessionReference)
	assert.Equal(t, invs[0].Reference, sub.InvoiceReference)
	assert.Equal(t, 200, sub.StatusCode)
	assert.True(t, sub.SessionClosed)
	assert.False(t, f.SessionOpen(sub.SessionReference))
	assert.Equal(t, "fv.upo.xml", sub.UPOFile)
	assert.Contains(t, string(j.upo), sub.KSeFNumber)

	assert.Equal(t, []SubmissionStatus{StatusSending, StatusPending, StatusAccepted, StatusAccepted, StatusAccepted}, j.statuses())
	// the journal is written before each request that changes KSeF's state
	sendInvoice := "POST /sessions/online/" + sub.SessionReference + "/invoices"
	assert.NotContains(t, j.seen[0], sendInvoice, "sending is saved before the invoice is sent")
	assert.Equal(t, sub.SessionReference, j.saves[0].SessionReference)
	assert.Empty(t, j.saves[0].InvoiceReference)
	assert.NotContains(t, j.seen[2], "POST /sessions/online/"+sub.SessionReference+"/close", "accepted is saved before closing")
	assert.True(t, j.saves[3].SessionClosed)
	assert.Empty(t, j.saves[3].UPOFile)
	assert.Equal(t, "fv.upo.xml", j.saves[4].UPOFile)
}

func TestSendRejected(t *testing.T) {
	f, api, j := newSendTest(t)
	f.Reject = &fake.Status{Code: 450, Description: "Błąd weryfikacji semantyki dokumentu faktury", Details: []string{"P_15"}}
	xml := testXML("FV/2026/10/001")
	sub := NewSubmission(EnvTest, testNIP, "FV/2026/10/001", xml)

	err := api.Send(context.Background(), xml, sub, j, sendWait)
	var rejected *RejectedError
	require.True(t, errors.As(err, &rejected), "%v", err)
	assert.Equal(t, 450, rejected.Code)
	assert.Contains(t, err.Error(), "KSeF rejected invoice FV/2026/10/001: 450 Błąd weryfikacji semantyki dokumentu faktury; P_15")
	assert.Equal(t, StatusRejected, sub.Status)
	assert.Empty(t, sub.KSeFNumber)
	assert.Equal(t, []string{"P_15"}, sub.StatusDetails)

	// a rerun reports the rejection again and sends nothing
	err = api.Send(context.Background(), xml, sub, j, sendWait)
	assert.True(t, errors.As(err, &rejected))
	assert.Equal(t, 1, f.Count("POST /sessions/online"))
}

func TestSendTimesOutPending(t *testing.T) {
	f, api, j := newSendTest(t)
	f.InvoicePolls = 1000
	xml := testXML("FV/2026/10/001")
	sub := NewSubmission(EnvTest, testNIP, "FV/2026/10/001", xml)

	err := api.Send(context.Background(), xml, sub, j, 10*time.Second)
	require.ErrorIs(t, err, ErrPending)
	assert.Contains(t, err.Error(), "run the command again to continue")
	assert.Equal(t, StatusPending, sub.Status)
	assert.NotEmpty(t, sub.InvoiceReference)
}

// resume runs a later `ksef send` from what the journal last saved
func resume(t *testing.T, j *memJournal) *Submission {
	t.Helper()
	require.NotEmpty(t, j.saves)
	last := j.saves[len(j.saves)-1]
	return &last
}

func invoicePosts(f *fake.Server) int {
	n := 0
	for _, r := range f.Requests() {
		if strings.HasPrefix(r, "POST /sessions/online/") && strings.HasSuffix(r, "/invoices") {
			n++
		}
	}
	return n
}

func TestSendResumesPending(t *testing.T) {
	f, api, j := newSendTest(t)
	f.InvoicePolls = 1000
	xml := testXML("FV/1")
	sub := NewSubmission(EnvTest, testNIP, "FV/1", xml)
	require.ErrorIs(t, api.Send(context.Background(), xml, sub, j, 10*time.Second), ErrPending)

	f.FinishProcessing()
	sub = resume(t, j)
	require.NoError(t, api.Send(context.Background(), xml, sub, j, sendWait))
	assert.Equal(t, StatusAccepted, sub.Status)
	assert.Equal(t, 1, invoicePosts(f), "the invoice is never sent twice")
	assert.Equal(t, 1, f.Count("POST /sessions/online"))
}

// KSeF took the invoice but its answer was lost: the reference is found in
// the session's list by the invoice's hash
func TestSendRecoversALostAnswer(t *testing.T) {
	f, api, j := newSendTest(t)
	f.DropSendResponse = true
	xml := testXML("FV/1")
	sub := NewSubmission(EnvTest, testNIP, "FV/1", xml)
	require.Error(t, api.Send(context.Background(), xml, sub, j, sendWait))
	assert.Equal(t, StatusSending, resume(t, j).Status)
	assert.Empty(t, resume(t, j).InvoiceReference)

	sub = resume(t, j)
	require.NoError(t, api.Send(context.Background(), xml, sub, j, sendWait))
	assert.Equal(t, StatusAccepted, sub.Status)
	assert.Equal(t, f.Invoices()[0].Reference, sub.InvoiceReference)
	assert.Equal(t, 1, invoicePosts(f))
}

// the invoice reference arrived but could not be saved
func TestSendRecoversAFailedSave(t *testing.T) {
	f, api, j := newSendTest(t)
	j.failAt, j.saveErr = 2, errors.New("disk full")
	xml := testXML("FV/1")
	sub := NewSubmission(EnvTest, testNIP, "FV/1", xml)
	require.EqualError(t, api.Send(context.Background(), xml, sub, j, sendWait), "disk full")

	sub = resume(t, j)
	assert.Equal(t, StatusSending, sub.Status)
	require.NoError(t, api.Send(context.Background(), xml, sub, j, sendWait))
	assert.Equal(t, StatusAccepted, sub.Status)
	assert.Equal(t, 1, invoicePosts(f))
}

// the invoice never reached KSeF: the outcome is unresolved until a resend
func TestSendUnresolvedThenResend(t *testing.T) {
	f, api, j := newSendTest(t)
	f.LoseSendRequest = true
	xml := testXML("FV/1")
	sub := NewSubmission(EnvTest, testNIP, "FV/1", xml)
	require.Error(t, api.Send(context.Background(), xml, sub, j, sendWait))

	sub = resume(t, j)
	err := api.Send(context.Background(), xml, sub, j, sendWait)
	require.ErrorIs(t, err, ErrUnresolved)
	assert.Contains(t, err.Error(), "--resend")
	assert.Equal(t, StatusUnresolved, resume(t, j).Status)
	firstSession := sub.SessionReference

	// a plain rerun looks again and stays unresolved
	sub = resume(t, j)
	require.ErrorIs(t, api.Send(context.Background(), xml, sub, j, sendWait), ErrUnresolved)
	assert.Equal(t, 1, f.Count("POST /sessions/online"))

	sub = resume(t, j)
	require.NoError(t, api.Resend(context.Background(), xml, sub, j, sendWait))
	assert.Equal(t, StatusAccepted, sub.Status)
	assert.NotEqual(t, firstSession, sub.SessionReference)
	require.Len(t, sub.PreviousAttempts, 1)
	assert.Equal(t, Attempt{Reason: "resend", SessionReference: firstSession, SendStartedAt: sub.PreviousAttempts[0].SendStartedAt}, sub.PreviousAttempts[0])
	assert.False(t, f.SessionOpen(firstSession), "the abandoned session is closed")
	require.Len(t, f.Invoices(), 1)
}

func TestResendOnlyUnresolved(t *testing.T) {
	_, api, j := newSendTest(t)
	xml := testXML("FV/1")
	sub := NewSubmission(EnvTest, testNIP, "FV/1", xml)
	require.NoError(t, api.Send(context.Background(), xml, sub, j, sendWait))
	err := api.Resend(context.Background(), xml, sub, j, sendWait)
	assert.ErrorContains(t, err, "invoice FV/1 is accepted in KSeF; only an unresolved send can be sent again")
}

func TestSendFinishesAfterUPOFailure(t *testing.T) {
	f, api, j := newSendTest(t)
	f.FailUPO = true
	xml := testXML("FV/1")
	sub := NewSubmission(EnvTest, testNIP, "FV/1", xml)
	err := api.Send(context.Background(), xml, sub, j, sendWait)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "has KSeF number")
	assert.Contains(t, err.Error(), "run the command again to fetch it")
	saved := resume(t, j)
	assert.Equal(t, StatusAccepted, saved.Status)
	assert.True(t, saved.SessionClosed)
	assert.Empty(t, saved.UPOFile)

	f.FailUPO = false
	closes := f.Count("POST /sessions/online/" + saved.SessionReference + "/close")
	require.NoError(t, api.Send(context.Background(), xml, saved, j, sendWait))
	assert.Equal(t, "fv.upo.xml", saved.UPOFile)
	assert.Equal(t, closes, f.Count("POST /sessions/online/"+saved.SessionReference+"/close"), "only the missing step runs")
	assert.Equal(t, 1, invoicePosts(f))
}

func TestSendFinishesAfterCloseFailure(t *testing.T) {
	f, api, j := newSendTest(t)
	f.FailClose = true
	xml := testXML("FV/1")
	sub := NewSubmission(EnvTest, testNIP, "FV/1", xml)
	require.Error(t, api.Send(context.Background(), xml, sub, j, sendWait))
	saved := resume(t, j)
	assert.Equal(t, StatusAccepted, saved.Status)
	assert.False(t, saved.SessionClosed)
	assert.Equal(t, "fv.upo.xml", saved.UPOFile, "the UPO is fetched even when closing failed")

	// KSeF closed the session meanwhile: closing still fails, the session
	// status shows it closed
	f.CloseSession(saved.SessionReference)
	require.NoError(t, api.Send(context.Background(), xml, saved, j, sendWait))
	assert.True(t, saved.SessionClosed)
}

// the first send reached KSeF but aga never learned it: the resend is a
// duplicate of the original, which is these very bytes, so the original's
// acceptance becomes this send's
func TestSendDuplicateOfItself(t *testing.T) {
	f, api, j := newSendTest(t)
	f.DropSendResponse = true
	f.ListDelay = 1000
	xml := testXML("FV/1")
	sub := NewSubmission(EnvTest, testNIP, "FV/1", xml)
	require.Error(t, api.Send(context.Background(), xml, sub, j, sendWait))
	sub = resume(t, j)
	require.ErrorIs(t, api.Send(context.Background(), xml, sub, j, sendWait), ErrUnresolved)
	firstSession := sub.SessionReference

	sub = resume(t, j)
	require.NoError(t, api.Resend(context.Background(), xml, sub, j, sendWait))
	invs := f.Invoices()
	require.Len(t, invs, 2)
	assert.Equal(t, 440, invs[1].Status.Code)

	assert.Equal(t, StatusAccepted, sub.Status)
	assert.Equal(t, invs[0].KSeFNumber, sub.KSeFNumber, "the original's KSeF number")
	assert.Equal(t, invs[0].Acquired, *sub.AcceptedAt, "the original's acceptance")
	assert.Equal(t, firstSession, sub.SessionReference, "the original's session")
	assert.Contains(t, string(j.upo), invs[0].KSeFNumber, "the original's UPO")
	require.Len(t, sub.PreviousAttempts, 2)
	assert.Equal(t, "resend", sub.PreviousAttempts[0].Reason)
	assert.Equal(t, Attempt{Reason: "duplicate", SessionReference: invs[1].Session, InvoiceReference: invs[1].Reference,
		StatusCode: 440, SendStartedAt: sub.PreviousAttempts[1].SendStartedAt}, sub.PreviousAttempts[1])
	assert.False(t, f.SessionOpen(invs[1].Session), "the duplicate's session is closed")
}

// another invoice already has this number: nothing is recorded as accepted
func TestSendDuplicateOfAnotherInvoice(t *testing.T) {
	f, api, j := newSendTest(t)
	defer func() { assert.Len(t, f.Invoices(), 2) }()
	first := testXML("FV/1")
	require.NoError(t, api.Send(context.Background(), first, NewSubmission(EnvTest, testNIP, "FV/1", first), j, sendWait))

	other := append(testXML("FV/1"), []byte("<!-- other content -->\n")...)
	sub := NewSubmission(EnvTest, testNIP, "FV/1", other)
	err := api.Send(context.Background(), other, sub, j, sendWait)
	var rejected *RejectedError
	require.True(t, errors.As(err, &rejected), "%v", err)
	assert.Equal(t, 440, rejected.Code)
	assert.Contains(t, err.Error(), "KSeF already has another invoice numbered FV/1 from this seller")
	assert.Equal(t, StatusRejected, sub.Status)
	assert.Empty(t, sub.KSeFNumber)

	// the original, for the caller to tell whether it is the same invoice
	var dup *DuplicateError
	require.True(t, errors.As(err, &dup), "%v", err)
	invs := f.Invoices()
	assert.Equal(t, "FV/1", dup.InvoiceNumber)
	assert.Equal(t, invs[0].KSeFNumber, dup.KSeFNumber)
	assert.Equal(t, invs[0].Session, dup.SessionReference)
	assert.Equal(t, invs[0].Hash, dup.Original.InvoiceHash)
	assert.Equal(t, "Duplikat faktury", dup.Error())
	assert.Equal(t, StatusRejected, resume(t, j).Status, "saved rejected before the caller decides")
}

// the 440's text stays translated behind the typed error
func TestSendDuplicateOfAnotherInvoice_Polish(t *testing.T) {
	_, api, j := newSendTest(t)
	first := testXML("FV/1")
	require.NoError(t, api.Send(context.Background(), first, NewSubmission(EnvTest, testNIP, "FV/1", first), j, sendWait))
	old := i18n.Current()
	t.Cleanup(func() { i18n.Set(old) })
	i18n.Set(i18n.PL)

	other := append(testXML("FV/1"), []byte("<!-- other content -->\n")...)
	err := api.Send(context.Background(), other, NewSubmission(EnvTest, testNIP, "FV/1", other), j, sendWait)
	require.Error(t, err)
	assert.Contains(t, i18n.Localize(err), "KSeF ma już inną fakturę tego sprzedawcy o numerze FV/1")
}

// the same invoice in other bytes: its record becomes the original's, with
// the duplicate's attempt kept and its session closed, and the UPO comes from
// the original's session
func TestTakeOverDuplicate(t *testing.T) {
	f, api, j := newSendTest(t)
	ctx := context.Background()
	first := testXML("FV/1")
	firstSub := NewSubmission(EnvTest, testNIP, "FV/1", first)
	require.NoError(t, api.Send(ctx, first, firstSub, j, sendWait))

	other := append(testXML("FV/1"), []byte("<!-- written again -->\n")...)
	sub := NewSubmission(EnvTest, testNIP, "FV/1", other)
	err := api.Send(ctx, other, sub, j, sendWait)
	var dup *DuplicateError
	require.True(t, errors.As(err, &dup), "%v", err)
	invs := f.Invoices()
	require.Len(t, invs, 2)
	duplicateSession := invs[1].Session
	require.True(t, f.SessionOpen(duplicateSession))

	api.TakeOverDuplicate(ctx, sub, dup, first, testNow)
	assert.Equal(t, StatusAccepted, sub.Status)
	assert.Equal(t, firstSub.KSeFNumber, sub.KSeFNumber)
	assert.Equal(t, firstSub.AcceptedAt.Unix(), sub.AcceptedAt.Unix())
	assert.Equal(t, firstSub.SessionReference, sub.SessionReference, "the original's session")
	assert.Equal(t, SHA256Hex(first), sub.XMLSHA256, "the original's bytes")
	assert.NotNil(t, sub.TakenOverAt)
	assert.True(t, sub.SessionClosed)
	require.Len(t, sub.PreviousAttempts, 1)
	assert.Equal(t, Attempt{Reason: "duplicate", SessionReference: duplicateSession, InvoiceReference: invs[1].Reference,
		StatusCode: 440, SendStartedAt: sub.PreviousAttempts[0].SendStartedAt}, sub.PreviousAttempts[0])
	assert.False(t, f.SessionOpen(duplicateSession), "the duplicate's session is closed")

	j2 := &memJournal{f: f}
	require.NoError(t, api.Send(ctx, first, sub, j2, sendWait))
	assert.Equal(t, "fv.upo.xml", sub.UPOFile)
	assert.Contains(t, string(j2.upo), firstSub.KSeFNumber)
	assert.Len(t, f.Invoices(), 2, "nothing is sent again")
}

// the original is not visible in the query yet: unresolved, and a later run
// finds it
func TestSendDuplicateNotYetVisible(t *testing.T) {
	f, api, j := newSendTest(t)
	first := testXML("FV/1")
	firstSub := NewSubmission(EnvTest, testNIP, "FV/1", first)
	require.NoError(t, api.Send(context.Background(), first, firstSub, j, sendWait))

	// the same bytes sent again with no journal, as from another checkout
	f.MetadataDelay = 1000
	j2 := &memJournal{f: f}
	sub := NewSubmission(EnvTest, testNIP, "FV/1", first)
	err := api.Send(context.Background(), first, sub, j2, sendWait)
	require.ErrorIs(t, err, ErrUnresolved)
	assert.Contains(t, err.Error(), "does not show yet")
	assert.Equal(t, StatusUnresolved, resume(t, j2).Status)

	f.MetadataDelay = 0
	sub = resume(t, j2)
	require.NoError(t, api.Send(context.Background(), first, sub, j2, sendWait))
	assert.Equal(t, firstSub.KSeFNumber, sub.KSeFNumber)
	assert.Len(t, f.Invoices(), 2, "the rerun polls the 440 again; it does not send a third time")
}

// a record rebuilt from KSeF without its session asks nothing more of KSeF
func TestSendTakenOverWithoutSession(t *testing.T) {
	f, api, j := newSendTest(t)
	xml := testXML("FV/2026/10/001")
	sub := TakenOver(EnvTest, testNIP, "FV/2026/10/001", xml, "5555555555-20261031-0000000000A1-A1", testNow, testNow)
	require.NoError(t, api.Send(context.Background(), xml, sub, j, sendWait))
	assert.Empty(t, f.Requests())
	assert.Empty(t, j.saves)
	assert.Empty(t, sub.UPOFile)
}

// taken over through a 440 that named the original session: the UPO comes
// from that session
func TestSendTakenOverWithItsSession(t *testing.T) {
	f, api, j := newSendTest(t)
	xml := testXML("FV/2026/10/001")
	sent := NewSubmission(EnvTest, testNIP, "FV/2026/10/001", xml)
	require.NoError(t, api.Send(context.Background(), xml, sent, j, sendWait))

	sub := TakenOver(EnvTest, testNIP, "FV/2026/10/001", xml, sent.KSeFNumber, *sent.AcceptedAt, testNow)
	sub.SessionReference = sent.SessionReference
	j2 := &memJournal{f: f}
	require.NoError(t, api.Send(context.Background(), xml, sub, j2, sendWait))
	assert.Equal(t, "fv.upo.xml", sub.UPOFile)
	assert.Contains(t, string(j2.upo), sent.KSeFNumber)
	assert.Equal(t, 1, invoicePosts(f), "nothing is sent again")
}

// KSeF refuses a number a sale issued elsewhere has: the fake's duplicate
// check sees seeded sales too
func TestSendDuplicateOfASaleIssuedElsewhere(t *testing.T) {
	f, api, j := newSendTest(t)
	f.AddSale(fake.Sale{KSeFNumber: "5555555555-20261031-0000000000A1-A1", InvoiceNumber: "FV/2026/10/001", Currency: "EUR",
		IssueDate: time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC), Net: "100.00", Gross: "100.00", XML: []byte("<Faktura/>")})
	xml := testXML("FV/2026/10/001")
	sub := NewSubmission(EnvTest, testNIP, "FV/2026/10/001", xml)
	err := api.Send(context.Background(), xml, sub, j, sendWait)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "KSeF already has another invoice numbered FV/2026/10/001 from this seller (KSeF number 5555555555-20261031-0000000000A1-A1)")
	assert.Equal(t, StatusRejected, sub.Status)
}
