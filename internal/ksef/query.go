package ksef

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// subject types of a metadata query
const (
	SubjectSeller = "Subject1"
	SubjectBuyer  = "Subject2"
)

// MaxQueryDays is the longest date range KSeF answers in one query
const MaxQueryDays = 100

// pageSize is the largest page KSeF serves
const pageSize = 250

// MetadataFilter selects invoices; only the fields set are sent
type MetadataFilter struct {
	SubjectType string
	// DateType is Issue, Invoicing or PermanentStorage
	DateType      string
	From, To      time.Time
	KSeFNumber    string
	InvoiceNumber string
	SellerNIP     string
}

// InvoiceMetadata is what KSeF tells about a stored invoice
type InvoiceMetadata struct {
	KSeFNumber      string    `json:"ksefNumber"`
	InvoiceNumber   string    `json:"invoiceNumber"`
	IssueDate       string    `json:"issueDate"`
	InvoicingDate   time.Time `json:"invoicingDate"`
	AcquisitionDate time.Time `json:"acquisitionDate"`
	Seller          struct {
		NIP  string `json:"nip"`
		Name string `json:"name"`
	} `json:"seller"`
	Buyer struct {
		Identifier struct {
			Type  string `json:"type"`
			Value string `json:"value"`
		} `json:"identifier"`
		Name string `json:"name"`
	} `json:"buyer"`
	NetAmount   decimal.Decimal `json:"netAmount"`
	GrossAmount decimal.Decimal `json:"grossAmount"`
	VATAmount   decimal.Decimal `json:"vatAmount"`
	Currency    string          `json:"currency"`
	InvoiceType string          `json:"invoiceType"`
	// InvoiceHash is the Base64 SHA-256 of the invoice's XML
	InvoiceHash string `json:"invoiceHash"`
}

// QueryMetadata returns every invoice matching f, reading all pages. The range
// must not exceed MaxQueryDays; a result KSeF truncates (over 10 000
// invoices) is an error
func (a *API) QueryMetadata(ctx context.Context, f MetadataFilter) ([]InvoiceMetadata, error) {
	if f.To.Sub(f.From) > MaxQueryDays*24*time.Hour {
		return nil, i18n.NewError("a KSeF query covers at most %d days, %s..%s is longer", MaxQueryDays, f.From.Format(time.DateOnly), f.To.Format(time.DateOnly))
	}
	body := map[string]any{
		"subjectType": f.SubjectType,
		"dateRange": map[string]any{
			"dateType": f.DateType,
			"from":     f.From.UTC().Format(time.RFC3339),
			"to":       f.To.UTC().Format(time.RFC3339),
		},
	}
	if f.KSeFNumber != "" {
		body["ksefNumber"] = f.KSeFNumber
	}
	if f.InvoiceNumber != "" {
		body["invoiceNumber"] = f.InvoiceNumber
	}
	if f.SellerNIP != "" {
		body["sellerNip"] = f.SellerNIP
	}

	var all []InvoiceMetadata
	for page := 0; ; page++ {
		var resp struct {
			HasMore     bool              `json:"hasMore"`
			IsTruncated bool              `json:"isTruncated"`
			Invoices    []InvoiceMetadata `json:"invoices"`
		}
		path := "/invoices/query/metadata?sortOrder=Asc&pageSize=" + strconv.Itoa(pageSize) + "&pageOffset=" + strconv.Itoa(page)
		if err := a.call(ctx, http.MethodPost, path, body, &resp); err != nil {
			return nil, err
		}
		all = append(all, resp.Invoices...)
		if resp.IsTruncated {
			return nil, i18n.NewError("KSeF has more than 10 000 invoices for %s..%s; query a shorter range", f.From.Format(time.DateOnly), f.To.Format(time.DateOnly))
		}
		if !resp.HasMore {
			return all, nil
		}
	}
}

// findNumber returns the invoice of subject with the KSeF number, or nil when
// KSeF shows none. It queries the invoicing dates from the day before the
// date in the number to two days after: the number's day is Polish, the
// query is in UTC. A number without a date searches the last MaxQueryDays
func (a *API) findNumber(ctx context.Context, subject, number string) (*InvoiceMetadata, error) {
	from, to := a.Now().AddDate(0, 0, -MaxQueryDays+1), a.Now().Add(time.Hour)
	if d, ok := ksefNumberDate(number); ok {
		from, to = d.AddDate(0, 0, -1), d.AddDate(0, 0, 2)
	}
	found, err := a.QueryMetadata(ctx, MetadataFilter{SubjectType: subject, DateType: "Invoicing",
		From: from, To: to, KSeFNumber: number})
	if err != nil {
		return nil, err
	}
	for i := range found {
		if found[i].KSeFNumber == number {
			return &found[i], nil
		}
	}
	return nil, nil
}

// FindIssued returns the invoice of the NIP in use, as the seller, numbered
// number and issued on issueDate: an invoice (VAT) or, with correction, a
// correction invoice (KOR), whose numbers KSeF keeps apart; nil when KSeF
// shows none. It queries the issue dates from the day before to two days
// after, as findNumber does for UTC
func (a *API) FindIssued(ctx context.Context, number string, issueDate time.Time, correction bool) (*InvoiceMetadata, error) {
	found, err := a.QueryMetadata(ctx, MetadataFilter{SubjectType: SubjectSeller, DateType: "Issue",
		From: issueDate.AddDate(0, 0, -1), To: issueDate.AddDate(0, 0, 2), InvoiceNumber: number})
	if err != nil {
		return nil, err
	}
	kind := "Vat"
	if correction {
		kind = "Kor"
	}
	for i := range found {
		if found[i].InvoiceNumber == number && strings.EqualFold(found[i].InvoiceType, kind) {
			return &found[i], nil
		}
	}
	return nil, nil
}

// ksefNumberDate is the date inside a KSeF number (NIP-YYYYMMDD-…), the day it
// was assigned
func ksefNumberDate(number string) (time.Time, bool) {
	if len(number) < 19 || number[10] != '-' {
		return time.Time{}, false
	}
	d, err := time.Parse("20060102", number[11:19])
	return d, err == nil
}
