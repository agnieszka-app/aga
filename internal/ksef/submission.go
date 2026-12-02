package ksef

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"
)

// SchemaSubmission is the schema name of the send journal
const SchemaSubmission = "ksef-submission/v1"

// SubmissionStatus is where a send stands
type SubmissionStatus string

const (
	// StatusSending: a session is open and the invoice is about to be sent or
	// was sent without its reference being recorded
	StatusSending SubmissionStatus = "sending"
	// StatusPending: KSeF has the invoice and has not finished with it
	StatusPending SubmissionStatus = "pending"
	// StatusAccepted: KSeF assigned a KSeF number (final)
	StatusAccepted SubmissionStatus = "accepted"
	// StatusRejected: KSeF refused the invoice (final)
	StatusRejected SubmissionStatus = "rejected"
	// StatusUnresolved: the outcome cannot be told yet; a rerun tries again
	StatusUnresolved SubmissionStatus = "unresolved"
)

// Attempt is an earlier try kept in the journal: one that was replaced by a
// resend, or one KSeF rejected as a duplicate of the original invoice
type Attempt struct {
	Reason           string     `json:"reason"`
	SessionReference string     `json:"session_reference,omitempty"`
	InvoiceReference string     `json:"invoice_reference,omitempty"`
	StatusCode       int        `json:"status_code,omitempty"`
	SendStartedAt    *time.Time `json:"send_started_at,omitempty"`
}

// Submission is ksef-submission/v1: the journal of sending one FA(3)
// XML to KSeF, saved next to it before every step that changes KSeF's state
type Submission struct {
	Schema            string           `json:"schema"`
	Environment       Environment      `json:"environment"`
	SellerNIP         string           `json:"seller_nip"`
	InvoiceNumber     string           `json:"invoice_number"`
	XMLSHA256         string           `json:"xml_sha256"`
	Status            SubmissionStatus `json:"status"`
	SendStartedAt     *time.Time       `json:"send_started_at,omitempty"`
	SessionReference  string           `json:"session_reference,omitempty"`
	InvoiceReference  string           `json:"invoice_reference,omitempty"`
	StatusCode        int              `json:"status_code,omitempty"`
	StatusDescription string           `json:"status_description,omitempty"`
	StatusDetails     []string         `json:"status_details,omitempty"`
	KSeFNumber        string           `json:"ksef_number,omitempty"`
	AcceptedAt        *time.Time       `json:"accepted_at,omitempty"`
	SessionClosed     bool             `json:"session_closed,omitempty"`
	UPOFile           string           `json:"upo_file,omitempty"`
	// TakenOverAt is when aga rebuilt the record from what KSeF has, after the
	// books had lost the record of the send: no session or UPO may be known
	TakenOverAt      *time.Time `json:"taken_over_at,omitempty"`
	PreviousAttempts []Attempt  `json:"previous_attempts,omitempty"`
}

// NewSubmission starts the journal of sending xml
func NewSubmission(env Environment, sellerNIP, invoiceNumber string, xml []byte) *Submission {
	return &Submission{Schema: SchemaSubmission, Environment: env, SellerNIP: sellerNIP,
		InvoiceNumber: invoiceNumber, XMLSHA256: SHA256Hex(xml)}
}

// TakenOver is the record of a send rebuilt from KSeF, at, for an invoice the
// books lost the record of: KSeF accepted xml as ksefNumber at acceptedAt.
// Its session is not known, so it is closed as far as aga is concerned and
// no UPO is fetched; the 440 path sets the original session afterwards
func TakenOver(env Environment, sellerNIP, invoiceNumber string, xml []byte, ksefNumber string, acceptedAt, at time.Time) *Submission {
	acceptedAt, at = acceptedAt.UTC(), at.UTC().Truncate(time.Second)
	s := NewSubmission(env, sellerNIP, invoiceNumber, xml)
	s.Status, s.KSeFNumber, s.AcceptedAt = StatusAccepted, ksefNumber, &acceptedAt
	s.StatusCode, s.SessionClosed, s.TakenOverAt = invoiceAccepted, true, &at
	return s
}

// Finished reports whether nothing of the send is left to do in KSeF: it is
// accepted, its session closed, and its UPO stored or none to fetch
func (s *Submission) Finished() bool {
	return s.Status == StatusAccepted && s.SessionClosed && (s.UPOFile != "" || s.noUPO())
}

// noUPO reports a record rebuilt from KSeF without its session: KSeF gives a
// UPO only through the session the invoice came in
func (s *Submission) noUPO() bool { return s.TakenOverAt != nil && s.SessionReference == "" }

// SubmissionPath is the journal next to an XML: fv.xml → fv.ksef.json
func SubmissionPath(xmlPath string) string {
	return strings.TrimSuffix(xmlPath, filepath.Ext(xmlPath)) + SubmissionSuffix
}

// SubmissionSuffix ends the name of a journal
const SubmissionSuffix = ".ksef.json"

// UPOPath is the UPO next to an XML: fv.xml → fv.upo.xml
func UPOPath(xmlPath string) string {
	return strings.TrimSuffix(xmlPath, filepath.Ext(xmlPath)) + ".upo.xml"
}

// DecodeSubmission strictly decodes a journal
func DecodeSubmission(data []byte) (*Submission, error) {
	var s Submission
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return nil, i18n.Wrap(err, "decode %s: %v", SchemaSubmission, err)
	}
	if s.Schema != SchemaSubmission {
		return nil, i18n.NewError("unsupported schema %q, expected %q", s.Schema, SchemaSubmission)
	}
	switch s.Status {
	case StatusSending, StatusPending, StatusAccepted, StatusRejected, StatusUnresolved:
	default:
		return nil, i18n.NewError("%s: unknown status %q", SchemaSubmission, s.Status)
	}
	if s.Status == StatusAccepted && (s.KSeFNumber == "" || s.AcceptedAt == nil) {
		return nil, i18n.NewError("%s: an accepted submission needs ksef_number and accepted_at", SchemaSubmission)
	}
	if s.TakenOverAt != nil && s.Status != StatusAccepted {
		return nil, i18n.NewError("%s: taken_over_at belongs to an accepted submission only", SchemaSubmission)
	}
	return &s, nil
}

// LoadSubmission reads the journal at path; a missing file is nil without an
// error
func LoadSubmission(path string) (*Submission, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, i18n.Errorf("read %s: %w", path, err)
	}
	s, err := DecodeSubmission(data)
	if err != nil {
		return nil, i18n.Wrap(err, "%s: %v", path, err)
	}
	return s, nil
}

// Check makes sure the journal belongs to xml and to its seller
func (s *Submission) Check(xml []byte, sellerNIP string) error {
	if s.XMLSHA256 != SHA256Hex(xml) {
		return i18n.NewError("the KSeF record of invoice %s was made for other XML bytes (SHA-256 %s); the XML changed after it was sent", s.InvoiceNumber, s.XMLSHA256)
	}
	if s.SellerNIP != sellerNIP {
		return i18n.NewError("the KSeF record of invoice %s is for seller NIP %s, the XML says %s", s.InvoiceNumber, s.SellerNIP, sellerNIP)
	}
	return nil
}

// CheckConfigured makes sure the journal was made for the books' NIP and
// environment: a send must continue where it started
func (s *Submission) CheckConfigured(nip string, env Environment) error {
	if s.SellerNIP != nip {
		return i18n.NewError("invoice %s was sent for NIP %s, but the books are for NIP %s", s.InvoiceNumber, s.SellerNIP, nip)
	}
	if s.Environment != env {
		return i18n.NewError("invoice %s was sent to the KSeF %s environment, but the books use the KSeF %s environment", s.InvoiceNumber, s.Environment, env)
	}
	return nil
}

// Journal keeps a submission and its UPO; Send saves through it before every
// step that changes KSeF's state
type Journal interface {
	Save(s *Submission) error
	// WriteUPO stores the UPO and returns the file name to record
	WriteUPO(upo []byte) (string, error)
}

// FileJournal keeps the journal and the UPO next to the XML at XMLPath
type FileJournal struct {
	XMLPath string
}

// Save writes the journal atomically
func (j FileJournal) Save(s *Submission) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(SubmissionPath(j.XMLPath), append(data, '\n'))
}

// WriteUPO writes the UPO next to the XML
func (j FileJournal) WriteUPO(upo []byte) (string, error) {
	path := UPOPath(j.XMLPath)
	if err := writeAtomic(path, upo); err != nil {
		return "", err
	}
	return filepath.Base(path), nil
}

// writeAtomic replaces path with data through a temporary file in the same
// directory
func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return i18n.Errorf("write %s: %w", path, err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return i18n.Errorf("write %s: %w", path, err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return i18n.Errorf("write %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return i18n.Errorf("write %s: %w", path, err)
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return i18n.Errorf("write %s: %w", path, err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return i18n.Errorf("write %s: %w", path, err)
	}
	return nil
}
