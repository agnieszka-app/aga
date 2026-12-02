package ksef

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"
)

// FA(3) as the session's form code
var formFA3 = map[string]string{"systemCode": "FA (3)", "schemaVersion": "1-0E", "value": "FA"}

// codes of an invoice's status in a session
const (
	invoiceReceived   = 100
	invoiceProcessing = 150
	invoiceAccepted   = 200
	invoiceDuplicate  = 440
)

// CodeDuplicate is the status code of an invoice KSeF refused as a
// duplicate of one it has (440)
const CodeDuplicate = invoiceDuplicate

// session status code of an interactive session that is still open
const sessionOpen = 100

// listLimit is how long aga waits for a sent invoice to show in its
// session's list before it calls the outcome unresolved
const listLimit = 30 * time.Second

// ErrPending means KSeF has the invoice but did not finish with it within the
// wait; the journal says pending and a rerun continues
var ErrPending = i18n.NewError("KSeF has not finished checking the invoice yet")

// ErrUnresolved means aga cannot tell whether KSeF got the invoice; the
// journal says unresolved
var ErrUnresolved = i18n.NewError("aga cannot tell whether KSeF received the invoice")

// RejectedError is KSeF's refusal of an invoice
type RejectedError struct {
	Code        int
	Description string
	Details     []string
}

func (e *RejectedError) Error() string {
	return strings.TrimSpace(strings.Join(append([]string{e.Description}, e.Details...), "; "))
}

// invoiceStatus is an invoice's status in a session
type invoiceStatus struct {
	ReferenceNumber string     `json:"referenceNumber"`
	KSeFNumber      string     `json:"ksefNumber"`
	InvoiceHash     string     `json:"invoiceHash"`
	AcquisitionDate *time.Time `json:"acquisitionDate"`
	Status          struct {
		Code        int               `json:"code"`
		Description string            `json:"description"`
		Details     []string          `json:"details"`
		Extensions  map[string]string `json:"extensions"`
	} `json:"status"`
}

// Send sends xml to KSeF, or continues an earlier send from where its journal
// stands, until the invoice has a final status and, once accepted, the session
// is closed and the UPO stored. sub is saved through j before every step that
// changes KSeF's state, so a crash or a lost answer never sends the invoice
// twice. wait limits how long aga polls for a final status.
//
// It returns nil when everything is done, ErrPending or ErrUnresolved (behind
// a translated error) when a rerun has to continue, a *RejectedError when KSeF
// refused the invoice, or the error of a step that failed; the acceptance is
// kept even when closing the session or fetching the UPO fails
func (a *API) Send(ctx context.Context, xml []byte, sub *Submission, j Journal, wait time.Duration) error {
	for {
		var err error
		switch sub.Status {
		case "":
			err = a.sendNew(ctx, xml, sub, j)
		case StatusSending:
			err = a.findSent(ctx, sub, j)
		case StatusPending:
			err = a.pollInvoice(ctx, sub, j, wait)
		case StatusAccepted:
			return a.finish(ctx, sub, j)
		case StatusRejected:
			return a.rejected(sub)
		case StatusUnresolved:
			if sub.SessionReference == "" {
				return ErrUnresolved
			}
			sub.Status = StatusSending
			continue
		}
		if err != nil {
			return err
		}
	}
}

// Resend sends again an invoice whose outcome is unresolved, in a new session.
// The earlier attempt is kept in the journal; its session is closed if it is
// still open. If KSeF did receive the first attempt, it rejects this one as a
// duplicate and Send records the original instead
func (a *API) Resend(ctx context.Context, xml []byte, sub *Submission, j Journal, wait time.Duration) error {
	if sub.Status != StatusUnresolved {
		return i18n.NewError("invoice %s is %s in KSeF; only an unresolved send can be sent again", sub.InvoiceNumber, sub.Status)
	}
	old := sub.SessionReference
	sub.PreviousAttempts = append(sub.PreviousAttempts, Attempt{
		Reason: "resend", SessionReference: sub.SessionReference, InvoiceReference: sub.InvoiceReference,
		StatusCode: sub.StatusCode, SendStartedAt: sub.SendStartedAt,
	})
	// nothing is saved until the new session is open: a crash before it
	// leaves the journal unresolved, as it was
	sub.Status, sub.SessionReference, sub.InvoiceReference, sub.SendStartedAt = "", "", "", nil
	sub.StatusCode, sub.StatusDescription, sub.StatusDetails = 0, "", nil
	if old != "" {
		_ = a.closeSession(ctx, old)
	}
	return a.Send(ctx, xml, sub, j, wait)
}

// sendNew opens a session, records it, sends the encrypted invoice and records
// its reference
func (a *API) sendNew(ctx context.Context, xml []byte, sub *Submission, j Journal) error {
	key, err := a.publicKey(ctx, UsageSymmetricKeyEncryption)
	if err != nil {
		return err
	}
	aesKey, iv := make([]byte, 32), make([]byte, 16)
	if _, err := rand.Read(aesKey); err != nil {
		return err
	}
	if _, err := rand.Read(iv); err != nil {
		return err
	}
	encKey, err := encryptRSA(key.key, aesKey)
	if err != nil {
		return err
	}
	var session struct {
		ReferenceNumber string `json:"referenceNumber"`
	}
	err = a.call(ctx, http.MethodPost, "/sessions/online", map[string]any{
		"formCode": formFA3,
		"encryption": map[string]string{
			"encryptedSymmetricKey": base64.StdEncoding.EncodeToString(encKey),
			"initializationVector":  base64.StdEncoding.EncodeToString(iv),
			"publicKeyId":           key.id,
		},
	}, &session)
	if err != nil {
		return err
	}

	now := a.Now().UTC().Truncate(time.Second)
	sub.Status, sub.SessionReference, sub.SendStartedAt = StatusSending, session.ReferenceNumber, &now
	if err := j.Save(sub); err != nil {
		return err
	}

	enc, err := encryptAES(aesKey, iv, xml)
	if err != nil {
		return err
	}
	var sent struct {
		ReferenceNumber string `json:"referenceNumber"`
	}
	err = a.call(ctx, http.MethodPost, "/sessions/online/"+session.ReferenceNumber+"/invoices", map[string]any{
		"invoiceHash":             SHA256Base64(xml),
		"invoiceSize":             len(xml),
		"encryptedInvoiceHash":    SHA256Base64(enc),
		"encryptedInvoiceSize":    len(enc),
		"encryptedInvoiceContent": base64.StdEncoding.EncodeToString(enc),
	}, &sent)
	if err != nil {
		// the answer may be lost after KSeF took the invoice: the journal
		// says sending, and a rerun looks for the invoice in the session
		return err
	}
	sub.Status, sub.InvoiceReference = StatusPending, sent.ReferenceNumber
	return j.Save(sub)
}

// findSent recovers a send whose invoice reference was not recorded: the
// invoice is looked up in its session by its hash
func (a *API) findSent(ctx context.Context, sub *Submission, j Journal) error {
	if sub.InvoiceReference != "" {
		sub.Status = StatusPending
		return j.Save(sub)
	}
	hash, err := hexToBase64(sub.XMLSHA256)
	if err != nil {
		return err
	}
	var found string
	err = a.poll(ctx, listLimit, func() (bool, error) {
		var list struct {
			Invoices []invoiceStatus `json:"invoices"`
		}
		if err := a.call(ctx, http.MethodGet, "/sessions/"+sub.SessionReference+"/invoices", nil, &list); err != nil {
			return false, err
		}
		for _, inv := range list.Invoices {
			if inv.InvoiceHash == hash {
				found = inv.ReferenceNumber
				return true, nil
			}
		}
		return false, nil
	})
	if errors.Is(err, errPollTimeout) {
		sub.Status = StatusUnresolved
		if serr := j.Save(sub); serr != nil {
			return serr
		}
		return i18n.Wrap(ErrUnresolved, "invoice %s is not in KSeF session %s; aga cannot tell whether KSeF received it. Run the command again later, or send it again with --resend", sub.InvoiceNumber, sub.SessionReference)
	}
	if err != nil {
		return err
	}
	sub.Status, sub.InvoiceReference = StatusPending, found
	return j.Save(sub)
}

// pollInvoice waits for the invoice's final status and records it
func (a *API) pollInvoice(ctx context.Context, sub *Submission, j Journal, wait time.Duration) error {
	var st invoiceStatus
	err := a.poll(ctx, wait, func() (bool, error) {
		if err := a.call(ctx, http.MethodGet, "/sessions/"+sub.SessionReference+"/invoices/"+sub.InvoiceReference, nil, &st); err != nil {
			return false, err
		}
		return st.Status.Code != invoiceReceived && st.Status.Code != invoiceProcessing, nil
	})
	if errors.Is(err, errPollTimeout) {
		return i18n.Wrap(ErrPending, "KSeF has not finished checking invoice %s yet; run the command again to continue", sub.InvoiceNumber)
	}
	if err != nil {
		return err
	}

	sub.StatusCode, sub.StatusDescription, sub.StatusDetails = st.Status.Code, st.Status.Description, st.Status.Details
	if st.Status.Code == invoiceDuplicate {
		return a.resolveDuplicate(ctx, sub, j, st)
	}
	if st.Status.Code != invoiceAccepted {
		sub.Status = StatusRejected
		return j.Save(sub)
	}
	if st.KSeFNumber == "" {
		return i18n.NewError("KSeF accepted invoice %s without a KSeF number", sub.InvoiceNumber)
	}
	acceptedAt := a.Now().UTC().Truncate(time.Second)
	if st.AcquisitionDate != nil {
		acceptedAt = st.AcquisitionDate.UTC()
	}
	sub.Status, sub.KSeFNumber, sub.AcceptedAt = StatusAccepted, st.KSeFNumber, &acceptedAt
	return j.Save(sub)
}

// finish closes the session and stores the UPO, whichever is still missing;
// the acceptance is recorded already, so a failure here leaves it intact
func (a *API) finish(ctx context.Context, sub *Submission, j Journal) error {
	var errs []error
	if !sub.SessionClosed {
		if err := a.closeSession(ctx, sub.SessionReference); err != nil {
			errs = append(errs, err)
		} else {
			sub.SessionClosed = true
			if err := j.Save(sub); err != nil {
				return err
			}
		}
	}
	if sub.UPOFile == "" && !sub.noUPO() {
		upo, err := a.callRaw(ctx, http.MethodGet, "/sessions/"+sub.SessionReference+"/invoices/ksef/"+sub.KSeFNumber+"/upo")
		if err == nil {
			sub.UPOFile, err = j.WriteUPO(upo)
		}
		if err != nil {
			errs = append(errs, i18n.Wrap(err, "invoice %s has KSeF number %s, but its UPO could not be stored: %v; run the command again to fetch it", sub.InvoiceNumber, sub.KSeFNumber, err))
		} else if err := j.Save(sub); err != nil {
			return err
		}
	}
	return errors.Join(errs...)
}

// closeSession closes an interactive session; one KSeF closed already (it
// closes them after 12 hours) counts as closed
func (a *API) closeSession(ctx context.Context, ref string) error {
	err := a.call(ctx, http.MethodPost, "/sessions/online/"+ref+"/close", nil, nil)
	if err == nil {
		return nil
	}
	var st struct {
		Status statusInfo `json:"status"`
	}
	if serr := a.call(ctx, http.MethodGet, "/sessions/"+ref, nil, &st); serr == nil && st.Status.Code != sessionOpen {
		return nil
	}
	return err
}

// DuplicateError is KSeF's 440 for an invoice whose number the seller's
// original in KSeF has, an XML other than the one sent: its KSeF number, the
// session it came in (empty when KSeF does not name it) and its metadata.
// Whether the original is the same invoice is for the caller to tell; it
// unwraps to the *RejectedError of the 440
type DuplicateError struct {
	InvoiceNumber    string
	KSeFNumber       string
	SessionReference string
	Original         InvoiceMetadata
	rejected         *RejectedError
}

func (e *DuplicateError) Error() string {
	if e.rejected == nil {
		return "duplicate of " + e.KSeFNumber
	}
	return e.rejected.Error()
}

// Unwrap returns the 440 as a *RejectedError
func (e *DuplicateError) Unwrap() error { return e.rejected }

// TakeOverDuplicate makes sub, a send KSeF refused as a duplicate of dup's
// original, the record of that original, whose bytes are xml, once the
// caller found it is the same invoice: the duplicate's session is closed and
// its attempt kept, and the record takes the original's KSeF number,
// acceptance and session, taken over at at, so Send then fetches the UPO.
// It saves nothing: the caller writes xml in place of the XML it sent first
func (a *API) TakeOverDuplicate(ctx context.Context, sub *Submission, dup *DuplicateError, xml []byte, at time.Time) {
	if sub.SessionReference != "" {
		_ = a.closeSession(ctx, sub.SessionReference)
	}
	attempt := Attempt{Reason: "duplicate", SessionReference: sub.SessionReference, InvoiceReference: sub.InvoiceReference,
		StatusCode: invoiceDuplicate, SendStartedAt: sub.SendStartedAt}
	taken := TakenOver(sub.Environment, sub.SellerNIP, sub.InvoiceNumber, xml, dup.KSeFNumber, dup.Original.AcquisitionDate, at)
	taken.SessionReference = dup.SessionReference
	taken.PreviousAttempts = append(append([]Attempt(nil), sub.PreviousAttempts...), attempt)
	*sub = *taken
}

func (a *API) rejected(sub *Submission) error {
	e := &RejectedError{Code: sub.StatusCode, Description: sub.StatusDescription, Details: sub.StatusDetails}
	return i18n.Wrap(e, "KSeF rejected invoice %s: %d %s", sub.InvoiceNumber, e.Code, e.Error())
}

func hexToBase64(h string) (string, error) {
	b, err := hex.DecodeString(h)
	if err != nil {
		return "", i18n.NewError("%q is not a hex SHA-256", h)
	}
	return base64.StdEncoding.EncodeToString(b), nil
}

// duplicateLimit is how long aga waits for the original of a duplicate to
// show in the metadata query
const duplicateLimit = 30 * time.Second

// resolveDuplicate handles KSeF's 440: an invoice with this seller, number and
// type is in KSeF already. When the original is these very XML bytes (an
// earlier send whose answer aga lost), its acceptance is recorded as this
// send's; otherwise the number belongs to another invoice
func (a *API) resolveDuplicate(ctx context.Context, sub *Submission, j Journal, st invoiceStatus) error {
	attempt := Attempt{Reason: "duplicate", SessionReference: sub.SessionReference,
		InvoiceReference: sub.InvoiceReference, StatusCode: invoiceDuplicate, SendStartedAt: sub.SendStartedAt}
	number := st.Status.Extensions["originalKsefNumber"]
	if number == "" {
		sub.Status = StatusRejected
		if err := j.Save(sub); err != nil {
			return err
		}
		return a.rejected(sub)
	}

	var original *InvoiceMetadata
	err := a.poll(ctx, duplicateLimit, func() (bool, error) {
		found, err := a.findNumber(ctx, SubjectSeller, number)
		original = found
		return found != nil, err
	})
	if errors.Is(err, errPollTimeout) {
		// keep the 440 attempt as it is: a rerun polls it again and queries anew
		sub.Status = StatusUnresolved
		if serr := j.Save(sub); serr != nil {
			return serr
		}
		return i18n.Wrap(ErrUnresolved, "KSeF says invoice %s is a duplicate of %s, which it does not show yet; run the command again later", sub.InvoiceNumber, number)
	}
	if err != nil {
		return err
	}

	ours, err := hexToBase64(sub.XMLSHA256)
	if err != nil {
		return err
	}
	if original.InvoiceHash != ours {
		sub.Status = StatusRejected
		if err := j.Save(sub); err != nil {
			return err
		}
		dup := &DuplicateError{InvoiceNumber: sub.InvoiceNumber, KSeFNumber: number,
			SessionReference: st.Status.Extensions["originalSessionReferenceNumber"], Original: *original,
			rejected: &RejectedError{Code: invoiceDuplicate, Description: st.Status.Description}}
		return i18n.Wrap(dup, "KSeF already has another invoice numbered %s from this seller (KSeF number %s); give this invoice a new number", sub.InvoiceNumber, number)
	}

	// our own XML is in KSeF: close the duplicate's session and take over the
	// original's facts
	_ = a.closeSession(ctx, sub.SessionReference)
	acceptedAt := original.AcquisitionDate.UTC()
	sub.PreviousAttempts = append(sub.PreviousAttempts, attempt)
	sub.Status, sub.KSeFNumber, sub.AcceptedAt = StatusAccepted, number, &acceptedAt
	sub.SessionReference, sub.InvoiceReference = st.Status.Extensions["originalSessionReferenceNumber"], ""
	sub.StatusCode, sub.StatusDescription, sub.StatusDetails = invoiceAccepted, "", nil
	sub.SessionClosed = true // the original's session is not this send's to close
	return j.Save(sub)
}
