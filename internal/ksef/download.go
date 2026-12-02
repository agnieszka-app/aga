package ksef

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/url"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/types"
)

// ErrHashMismatch means KSeF gave an invoice's XML with another hash than its
// metadata says
var ErrHashMismatch = i18n.NewError("the XML does not match its hash in KSeF")

// DownloadInvoice fetches the FA(3) XML of the invoice with the KSeF number,
// exactly as KSeF keeps it. wantHash is the invoice's hash from its metadata
// (Base64 SHA-256); bytes with another hash are refused
func (a *API) DownloadInvoice(ctx context.Context, ksefNumber, wantHash string) ([]byte, error) {
	if wantHash == "" {
		return nil, i18n.NewError("KSeF gave no hash for invoice %s; aga does not keep an XML it cannot check", ksefNumber)
	}
	xml, err := a.callRaw(ctx, http.MethodGet, "/invoices/ksef/"+url.PathEscape(ksefNumber))
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(xml)
	if got := base64.StdEncoding.EncodeToString(sum[:]); got != wantHash {
		return nil, i18n.Wrap(ErrHashMismatch, "the XML KSeF gave for invoice %s has SHA-256 %s, its metadata says %s", ksefNumber, got, wantHash)
	}
	return xml, nil
}

// Invoices returns the metadata of the invoices of subject (SubjectSeller or
// SubjectBuyer) for the NIP in use that KSeF accepted from from to to, both
// days included, by the date KSeF assigned their number
func (a *API) Invoices(ctx context.Context, subject string, from, to time.Time) ([]InvoiceMetadata, error) {
	return a.queryWindows(ctx, subject, "Invoicing", from, to)
}

// queryWindows queries the metadata of subject by dateType from from to to,
// both days included, in windows of at most MaxQueryDays
func (a *API) queryWindows(ctx context.Context, subject, dateType string, from, to time.Time) ([]InvoiceMetadata, error) {
	from, to = types.StartOfDay(from), types.StartOfDay(to)
	if to.Before(from) {
		return nil, i18n.NewError("the range ends (%s) before it starts (%s)", to.Format(time.DateOnly), from.Format(time.DateOnly))
	}
	var out []InvoiceMetadata
	for start := from; !start.After(to); start = start.AddDate(0, 0, MaxQueryDays) {
		end := start.AddDate(0, 0, MaxQueryDays).Add(-time.Second)
		if last := to.AddDate(0, 0, 1).Add(-time.Second); end.After(last) {
			end = last
		}
		found, err := a.QueryMetadata(ctx, MetadataFilter{SubjectType: subject, DateType: dateType, From: start, To: end})
		if err != nil {
			return nil, err
		}
		out = append(out, found...)
	}
	return out, nil
}

// TooManyRequests reports whether err is KSeF asking to slow down (HTTP 429)
func TooManyRequests(err error) bool { return statusOf(err) == http.StatusTooManyRequests }
