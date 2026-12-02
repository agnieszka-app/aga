package cmd

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/ksef"
)

// counterpartKind is what KSeF holds under the number of a draft whose send
// the books have no record of
type counterpartKind int

const (
	// counterpartNone: KSeF shows no invoice of that number
	counterpartNone counterpartKind = iota
	// counterpartElsewhere: another program wrote it; the number is taken
	counterpartElsewhere
	// counterpartSame: aga wrote it and it reads back as the draft
	counterpartSame
	// counterpartDiffers: aga wrote it and it says otherwise than the draft,
	// or this aga cannot read it
	counterpartDiffers
)

// ksefCounterpart is KSeF's invoice under a draft's number, its exact bytes
// (the XML aga sent, when aga wrote it) and how it compares with the draft
type ksefCounterpart struct {
	kind    counterpartKind
	meta    ksef.InvoiceMetadata
	xml     []byte
	diffs   []string
	readErr error
}

// lookUpInKSeF asks KSeF for the invoice of the books' NIP with rec's number,
// kind and issue date, and compares it with rec's draft
func lookUpInKSeF(ctx context.Context, api *ksef.API, rec invoices.SaleRecord, nip string) (ksefCounterpart, error) {
	m, err := api.FindIssued(ctx, rec.Number(), rec.Draft.IssueDate.Time(), rec.IsCorrection())
	if err != nil || m == nil {
		return ksefCounterpart{}, err
	}
	return classifyOriginal(ctx, api, rec, *m, nip)
}

// classifyOriginal downloads m, KSeF's invoice under rec's number, and tells
// whether it is rec's: written by aga for the books' NIP and read back as
// the draft
func classifyOriginal(ctx context.Context, api *ksef.API, rec invoices.SaleRecord, m ksef.InvoiceMetadata, nip string) (ksefCounterpart, error) {
	xml, err := api.DownloadInvoice(ctx, m.KSeFNumber, m.InvoiceHash)
	if err != nil {
		return ksefCounterpart{}, err
	}
	c := ksefCounterpart{meta: m, xml: xml}
	peek, err := fa3.PeekSale(xml)
	if err != nil || !peek.ByAga || !sameNIP(peek.SellerNIP, nip) {
		c.kind = counterpartElsewhere
		return c, nil
	}
	c.diffs, c.readErr = rec.Draft.Differences(xml)
	c.kind = counterpartSame
	if c.readErr != nil || len(c.diffs) > 0 {
		c.kind = counterpartDiffers
	}
	return c, nil
}

// takeOver writes what the books keep of an invoice taken over from KSeF:
// its XML, KSeF's bytes, at its documents path in year, and sub, the record
// of its send, next to it
func takeOver(r *repo.Repo, year int, number string, xml []byte, sub *ksef.Submission) error {
	rel := books.DocumentPath(year, number, ".xml")
	if err := r.WriteFile(rel, xml); err != nil {
		return err
	}
	return ksef.FileJournal{XMLPath: filepath.Join(r.Dir(), rel)}.Save(sub)
}

// counterpartReason says how c differs from the draft, for the messages
func counterpartReason(c ksefCounterpart) string {
	if c.readErr != nil {
		return i18n.Sprintf("this aga cannot read its XML: %v", i18n.Localize(c.readErr))
	}
	return i18n.Sprintf("it differs from this draft in: %s", strings.Join(c.diffs, ", "))
}

// differsError is why rec is not sent: KSeF has an invoice of its number
// that aga wrote and that is not rec's draft. KSeF's invoice is the legal
// one; the draft moves to another number, and KSeF's comes back to the books
func differsError(rec invoices.SaleRecord, c ksefCounterpart) error {
	n := rec.Number()
	if rec.IsCorrection() {
		return i18n.Errorf("KSeF already has correction %s from this seller (KSeF %s), written by aga, and %s. An invoice in KSeF cannot be withdrawn; reverting the books does not take it out of KSeF. Make this correction again under another number with aga invoice correct %s --replace %s --number <new>, or delete it with aga invoice delete %s; then aga invoice fetch and aga invoice book %s bring correction %s back into the books",
			n, c.meta.KSeFNumber, counterpartReason(c), rec.Draft.Correction.Corrects.Number, n, n, n, n)
	}
	return i18n.Errorf("KSeF already has invoice %s from this seller (KSeF %s), written by aga, and %s. An invoice in KSeF cannot be withdrawn; reverting the books does not take it out of KSeF. Give this draft another number with aga invoice new --replace %s --number <new>, or delete it with aga invoice delete %s; then aga invoice fetch and aga invoice book %s bring invoice %s back into the books, and aga invoice correct %s changes it",
		n, c.meta.KSeFNumber, counterpartReason(c), n, n, n, n, n)
}

// elsewhereError is why rec is not sent: an invoice another program wrote
// has its number in KSeF
func elsewhereError(rec invoices.SaleRecord, c ksefCounterpart) error {
	n := rec.Number()
	if rec.IsCorrection() {
		return i18n.Errorf("The number %s is taken in KSeF by an invoice issued elsewhere (KSeF %s); make the correction again under another number with aga invoice correct %s --replace %s --number <new>",
			n, c.meta.KSeFNumber, rec.Draft.Correction.Corrects.Number, n)
	}
	return i18n.Errorf("The number %s is taken in KSeF by an invoice issued elsewhere (KSeF %s); give the draft another number with aga invoice new --replace %s --number <new>",
		n, c.meta.KSeFNumber, n)
}
