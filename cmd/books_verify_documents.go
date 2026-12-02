package cmd

import (
	"path"
	"sort"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/ksef"
)

// verifyDocuments checks the KSeF documents of the invoices issued through
// KSeF (those whose source is an XML): the XML is there and is the invoice's
// source, it reads as aga wrote it, its KSeF record belongs to it and agrees
// with the books, and no document is left without an invoice. The documents
// of an invoice aga issues that is not booked yet belong to its record and
// must match its KSeF record. A sale issued elsewhere and booked from the XML
// invoice fetch stored has no KSeF record of a send: it is checked against its
// ksef-sale record instead, and the XML of every ksef-sale record belongs to
// it. Invoices imported from parser JSON have no documents and are not checked
func verifyDocuments(r *repo.Repo, state *booksState) ([]string, error) {
	files, err := r.ReadTree(books.DocumentsDir)
	if err != nil {
		return nil, err
	}
	recorded := map[string]string{}
	for _, k := range state.inputs.KSeF {
		recorded[k.Invoice] = k.KSeFNumber
	}
	taxpayer := ""
	if state.inputs.Settings != nil {
		taxpayer = state.inputs.Settings.TaxpayerNIP
	}

	recs, err := invoices.LoadRecords(r.FS())
	if err != nil {
		return nil, err
	}
	fetched := map[string]invoices.KSeFSaleRecord{}
	for _, k := range recs.KSeFSales {
		fetched[k.KSeFNumber] = k
	}

	var issues []string
	used := map[string]bool{}
	for _, sale := range state.inputs.Sales {
		inv := sale.Invoice
		if !strings.HasSuffix(inv.Source.File, ".xml") {
			continue
		}
		year := inv.ServicePeriod.To.Time().Year()
		xmlPath := books.DocumentPath(year, inv.Number, ".xml")
		recordPath := books.DocumentPath(year, inv.Number, ".ksef.json")
		upoPath := books.DocumentPath(year, inv.Number, ".upo.xml")
		used[xmlPath], used[recordPath], used[upoPath] = true, true, true

		// without a KSeF record of aga's send, a sale invoice fetch recorded
		// was booked from the XML fetch stored
		if _, sent := files[recordPath]; !sent {
			if k, ok := fetched[recorded[inv.Number]]; ok && recorded[inv.Number] != "" {
				issues = append(issues, verifyFetchedSale(inv, k, xmlPath, files)...)
				continue
			}
		}

		xml, ok := files[xmlPath]
		if !ok {
			issues = append(issues, i18n.Sprintf("invoice %s: its FA(3) XML %s is missing", inv.Number, xmlPath))
			continue
		}
		if ksef.SHA256Hex(xml) != inv.Source.SHA256 {
			issues = append(issues, i18n.Sprintf("invoice %s: %s is not the XML the invoice was imported from (SHA-256 differs)", inv.Number, xmlPath))
			continue
		}
		parsed, err := fa3.Parse(xml, inv.Source.File)
		if err != nil {
			issues = append(issues, i18n.Sprintf("invoice %s: %s: %v", inv.Number, xmlPath, i18n.Localize(err)))
			continue
		}

		data, ok := files[recordPath]
		if !ok {
			issues = append(issues, i18n.Sprintf("invoice %s: its KSeF record %s is missing", inv.Number, recordPath))
			continue
		}
		sub, err := ksef.DecodeSubmission(data)
		if err != nil {
			issues = append(issues, i18n.Sprintf("invoice %s: %s: %v", inv.Number, recordPath, i18n.Localize(err)))
			continue
		}
		if err := sub.Check(xml, parsed.Seller.NIP); err != nil {
			issues = append(issues, i18n.Sprintf("invoice %s: %v", inv.Number, i18n.Localize(err)))
		}
		if !sameNIP(sub.SellerNIP, taxpayer) {
			issues = append(issues, i18n.Sprintf("invoice %s: its KSeF record is for NIP %s, the books are for %s", inv.Number, sub.SellerNIP, taxpayer))
		}
		if sub.Status != ksef.StatusAccepted {
			issues = append(issues, i18n.Sprintf("invoice %s: its KSeF record says %s, not accepted", inv.Number, sub.Status))
		} else if recorded[inv.Number] != sub.KSeFNumber {
			issues = append(issues, i18n.Sprintf("invoice %s: the books record KSeF number %q, its KSeF record %q", inv.Number, recorded[inv.Number], sub.KSeFNumber))
		}
		if sub.UPOFile != "" {
			if _, ok := files[upoPath]; !ok {
				issues = append(issues, i18n.Sprintf("invoice %s: its UPO %s is missing", inv.Number, upoPath))
			}
		}
	}

	issues = append(issues, verifyCorrections(state, files, used, recorded, taxpayer)...)

	// the documents of an invoice aga issues and the books do not have yet:
	// sent and pending, rejected, or accepted and not booked
	for _, rec := range recs.Sales {
		docs := saleDocuments(rec)
		if used[docs[0]] {
			continue // booked: checked above
		}
		for _, p := range docs {
			used[p] = true
		}
		data, ok := files[docs[1]]
		if !ok {
			continue // not sent
		}
		sub, err := ksef.DecodeSubmission(data)
		if err != nil {
			issues = append(issues, i18n.Sprintf("invoice %s: %s: %v", rec.Number(), docs[1], i18n.Localize(err)))
			continue
		}
		xml, ok := files[docs[0]]
		if !ok {
			issues = append(issues, i18n.Sprintf("invoice %s: its FA(3) XML %s is missing", rec.Number(), docs[0]))
			continue
		}
		if ksef.SHA256Hex(xml) != sub.XMLSHA256 {
			issues = append(issues, i18n.Sprintf("invoice %s: %s is not the XML its KSeF record was made for", rec.Number(), docs[0]))
		}
	}

	// a fetched purchase's XML belongs to its record and is the XML KSeF gave;
	// booked from it, its input names the same bytes
	booked := map[string]books.DomesticPurchase{}
	for _, p := range state.inputs.DomesticPurchases {
		booked[p.Invoice.KSeFNumber] = p.Invoice
	}
	for _, rec := range recs.Purchases {
		xmlPath := books.PurchaseDocumentPath(rec.IssueDate.Time().Year(), rec.ID())
		used[xmlPath] = true
		xml, ok := files[xmlPath]
		if !ok {
			issues = append(issues, i18n.Sprintf("purchase %s: its FA(3) XML %s is missing", rec.ID(), xmlPath))
			continue
		}
		if ksef.SHA256Hex(xml) != rec.XMLSHA256 {
			issues = append(issues, i18n.Sprintf("purchase %s: %s is not the XML KSeF gave (its SHA-256 differs from the record)", rec.ID(), xmlPath))
			continue
		}
		if in, ok := booked[rec.KSeFNumber]; ok && in.Source.File == path.Base(xmlPath) && in.Source.SHA256 != rec.XMLSHA256 {
			issues = append(issues, i18n.Sprintf("purchase %s: the books were booked from other XML bytes than %s", rec.ID(), xmlPath))
		}
	}

	// a sale issued elsewhere keeps the XML fetch stored, booked or not
	for _, k := range recs.KSeFSales {
		if p := k.XMLPath(); p != "" {
			used[p] = true
		}
	}

	var orphans []string
	for p := range files {
		if !used[p] {
			orphans = append(orphans, p)
		}
	}
	sort.Strings(orphans)
	for _, p := range orphans {
		issues = append(issues, i18n.Sprintf("%s belongs to no invoice in the books", p))
	}
	return issues, nil
}

// verifyCorrections checks the documents of the correction invoices in the
// books as verifyDocuments checks an invoice's, and that each corrects an
// invoice the books have with the KSeF number it names
func verifyCorrections(state *booksState, files map[string][]byte, used map[string]bool, recorded map[string]string, taxpayer string) []string {
	var issues []string
	for _, c := range state.inputs.SaleCorrections {
		year := c.Corrects.Period.Year()
		xmlPath := books.DocumentPath(year, c.Number, ".xml")
		recordPath := books.DocumentPath(year, c.Number, ksef.SubmissionSuffix)
		upoPath := books.DocumentPath(year, c.Number, ".upo.xml")
		used[xmlPath], used[recordPath], used[upoPath] = true, true, true

		if got, ok := recorded[c.Corrects.Number]; !ok || got != c.Corrects.KSeFNumber {
			issues = append(issues, i18n.Sprintf("correction %s: it corrects %s with KSeF number %s, which the books do not record", c.Number, c.Corrects.Number, c.Corrects.KSeFNumber))
		}
		xml, ok := files[xmlPath]
		if !ok {
			issues = append(issues, i18n.Sprintf("correction %s: its FA(3) XML %s is missing", c.Number, xmlPath))
			continue
		}
		if ksef.SHA256Hex(xml) != c.Source.SHA256 {
			issues = append(issues, i18n.Sprintf("correction %s: %s is not the XML it was booked from (SHA-256 differs)", c.Number, xmlPath))
			continue
		}
		parsed, err := fa3.ParseCorrection(xml, c.Source.File)
		if err != nil {
			issues = append(issues, i18n.Sprintf("correction %s: %s: %v", c.Number, xmlPath, i18n.Localize(err)))
			continue
		}
		data, ok := files[recordPath]
		if !ok {
			issues = append(issues, i18n.Sprintf("correction %s: its KSeF record %s is missing", c.Number, recordPath))
			continue
		}
		sub, err := ksef.DecodeSubmission(data)
		if err != nil {
			issues = append(issues, i18n.Sprintf("correction %s: %s: %v", c.Number, recordPath, i18n.Localize(err)))
			continue
		}
		if err := sub.Check(xml, parsed.Seller.NIP); err != nil {
			issues = append(issues, i18n.Sprintf("correction %s: %v", c.Number, i18n.Localize(err)))
		}
		if !sameNIP(sub.SellerNIP, taxpayer) {
			issues = append(issues, i18n.Sprintf("correction %s: its KSeF record is for NIP %s, the books are for %s", c.Number, sub.SellerNIP, taxpayer))
		}
		if sub.Status != ksef.StatusAccepted || sub.KSeFNumber != c.KSeFNumber {
			issues = append(issues, i18n.Sprintf("correction %s: the books record KSeF number %q, its KSeF record %q (%s)", c.Number, c.KSeFNumber, sub.KSeFNumber, sub.Status))
		}
		if sub.UPOFile != "" {
			if _, ok := files[upoPath]; !ok {
				issues = append(issues, i18n.Sprintf("correction %s: its UPO %s is missing", c.Number, upoPath))
			}
		}
	}
	return issues
}

// verifyFetchedSale checks a sale booked from the XML invoice fetch stored:
// the XML is where its record files it, it is the XML KSeF gave and the one
// the books took, its services end in the year that files it, and aga still
// reads it. The books' facts are not compared with a new reading: an old
// booking stays valid when the reader learns more
func verifyFetchedSale(inv books.SaleInvoice, k invoices.KSeFSaleRecord, xmlPath string, files map[string][]byte) []string {
	if !k.HasXML() {
		return []string{i18n.Sprintf("invoice %s: the record of invoice fetch keeps no XML for it", inv.Number)}
	}
	if k.XMLPath() != xmlPath {
		return []string{i18n.Sprintf("invoice %s: the record of invoice fetch files its XML at %s, the books at %s", inv.Number, k.XMLPath(), xmlPath)}
	}
	xml, ok := files[xmlPath]
	if !ok {
		return []string{i18n.Sprintf("invoice %s: its FA(3) XML %s is missing", inv.Number, xmlPath)}
	}
	var issues []string
	sum := ksef.SHA256Hex(xml)
	if sum != k.XMLSHA256 {
		issues = append(issues, i18n.Sprintf("invoice %s: %s is not the XML KSeF gave (its SHA-256 differs from the record of invoice fetch)", inv.Number, xmlPath))
	}
	if sum != inv.Source.SHA256 {
		issues = append(issues, i18n.Sprintf("invoice %s: %s is not the XML the invoice was imported from (SHA-256 differs)", inv.Number, xmlPath))
	}
	if len(issues) > 0 {
		return issues
	}
	peek, err := fa3.PeekSale(xml)
	if err != nil {
		return []string{i18n.Sprintf("invoice %s: %s: %v", inv.Number, xmlPath, i18n.Localize(err))}
	}
	if peek.ServiceEnd.Time().Year() != k.ServiceEnd.Time().Year() {
		issues = append(issues, i18n.Sprintf("invoice %s: its services end on %s, the record of invoice fetch says %s", inv.Number, peek.ServiceEnd, *k.ServiceEnd))
	}
	if _, err := fa3.ReadSale(xml, inv.Source.File); err != nil {
		issues = append(issues, i18n.Sprintf("invoice %s: %s: %v", inv.Number, xmlPath, i18n.Localize(err)))
	}
	return issues
}
