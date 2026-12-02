package cmd

import (
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/ksef"
)

// fetchedSale is a sale issued elsewhere whose XML invoice fetch stored,
// read as the books would book it
type fetchedSale struct {
	rec  invoices.KSeFSaleRecord
	xml  []byte
	peek fa3.SalePeek
	read fa3.SaleRead
	// refusal is why ReadSale cannot read it into the books; nil when it can
	refusal error
}

// readFetchedSale reads the stored XML of k. It fails when there is none,
// when the XML is not the one KSeF gave, or when it is no FA(3) sale
func readFetchedSale(r *repo.Repo, k invoices.KSeFSaleRecord) (fetchedSale, error) {
	f := fetchedSale{rec: k}
	if !k.HasXML() {
		return f, i18n.Errorf("invoice %s has no XML in the books yet; download it with aga invoice fetch", k.Number)
	}
	xml, err := r.ReadFile(k.XMLPath())
	if err != nil {
		return f, i18n.Errorf("read %s: %w", k.XMLPath(), err)
	}
	if ksef.SHA256Hex(xml) != k.XMLSHA256 {
		return f, i18n.Errorf("%s is not the XML KSeF gave for invoice %s (its SHA-256 differs from the record)", k.XMLPath(), k.Number)
	}
	f.xml = xml
	if f.peek, err = fa3.PeekSale(xml); err != nil {
		return f, err
	}
	f.read, f.refusal = fa3.ReadSale(xml, path.Base(k.XMLPath()))
	return f, nil
}

// saleRefusalWays is what to do with a sale issued elsewhere that aga cannot
// book from its XML
func saleRefusalWays(k invoices.KSeFSaleRecord, refusal error) string {
	var ref *fa3.SaleRefusal
	errors.As(refusal, &ref)
	switch {
	case ref != nil && ref.SkipOnly:
		return skipOnlyWays(k.Number)
	case ref != nil && ref.Correction:
		return i18n.Sprintf("leave it out with aga invoice skip %s --reason …", k.Number)
	case ref != nil && ref.Marker:
		return i18n.Sprintf("book it from its PDF with aga books import <invoice.json> --ksef-number %s, and file the JPK_V7M of its month from another program: the books carry no JPK markers, from the XML or the PDF", k.KSeFNumber)
	}
	return i18n.Sprintf("book it from its PDF with aga books import <invoice.json> --ksef-number %s, or leave it out with aga invoice skip %s --reason …", k.KSeFNumber, k.Number)
}

// skipOnlyWays is what to do with a sale the books cannot hold, from its XML
// or a JSON: skipping it leaves it out of every figure aga gives, which the
// user must know
func skipOnlyWays(number string) string {
	return i18n.Sprintf("the books cannot hold this sale, so aga's JPK, PIT and JPK_EWP figures of its month will miss it: file that month from other bookkeeping, or add the sale there by hand; then leave it out with aga invoice skip %s --reason …", number)
}

// skippedSaleNotes are the close-step notes of the skipped sales the books
// cannot hold, by the month their services end, whose figures miss them
func skippedSaleNotes(r *repo.Repo) (map[books.Month][]string, error) {
	recs, err := invoices.LoadRecords(r.FS())
	if err != nil {
		return nil, err
	}
	out := map[books.Month][]string{}
	for _, k := range recs.KSeFSales {
		if k.Skip == nil || !k.HasXML() {
			continue
		}
		f, err := readFetchedSale(r, k)
		if err != nil || !skipOnly(f.refusal) {
			continue
		}
		m := f.peek.ServiceEnd.Month()
		out[m] = append(out[m], i18n.Sprintf("sale %s to %s is skipped, as the books cannot hold it: aga's JPK, PIT and JPK_EWP figures of %s miss it; file the month from other bookkeeping, or add the sale there by hand", k.Number, k.Buyer.Name, m))
	}
	return out, nil
}

// skipOnly reports a refusal of a sale the books cannot hold
func skipOnly(refusal error) bool {
	var ref *fa3.SaleRefusal
	return errors.As(refusal, &ref) && ref.SkipOnly
}

// saleRefusalError lists every reason aga cannot book k from its XML, and
// the ways forward
func saleRefusalError(k invoices.KSeFSaleRecord, refusal error) error {
	var ref *fa3.SaleRefusal
	if !errors.As(refusal, &ref) {
		return refusal
	}
	return i18n.Errorf("aga cannot book invoice %s from its XML:\n  %s\n%s", k.Number, strings.Join(ref.Problems, "\n  "), saleRefusalWays(k, refusal))
}

// firstRefusal is the first reason, for a one-line message
func firstRefusal(refusal error) string {
	var ref *fa3.SaleRefusal
	if errors.As(refusal, &ref) && len(ref.Problems) > 0 {
		return ref.Problems[0]
	}
	return i18n.Localize(refusal)
}

// printFetchedSale adds to the booking preview what the books take
// differently from the XML: lines booked as one unit, elements left out, and
// a metoda kasowa the invoice profile (for an np II sale) or the books'
// settings of its service-end month (settingsCash, for a sale at Polish VAT)
// do not share
func printFetchedSale(out io.Writer, p cli.Painter, f fetchedSale, profileCash, settingsCash bool) {
	fprintLabeled(out, p, i18n.Sprintf("KSeF:      %s\n", f.rec.KSeFNumber))
	if f.rec.Environment != string(ksef.EnvProd) {
		cli.FprintWarning(out, i18n.Sprintf("fetched from the KSeF %s environment, not production", f.rec.Environment))
	}
	for _, n := range f.read.Rewritten {
		said := i18n.Sprintf("quantity %s, price %s", dash(strings.TrimSpace(n.Quantity+" "+n.Unit)), dash(n.Price))
		if n.Discount != "" {
			said += i18n.Sprintf(", discount %s", n.Discount)
		}
		fprintLabeled(out, p, i18n.Sprintf("Note: line %d is booked as 1 × %s; the invoice says %s\n", n.Line, n.Net.StringFixed(2), said))
	}
	if len(f.read.Ignored) > 0 {
		fprintLabeled(out, p, i18n.Sprintf("Not in the books: %s\n", strings.Join(f.read.Ignored, ", ")))
	}
	if f.read.Domestic {
		printFetchedDomestic(out, p, f, settingsCash)
		return
	}
	switch {
	case f.read.CashAccounting && !profileCash:
		cli.FprintWarning(out, i18n.T("the invoice is marked metoda kasowa (P_16) and your invoice profile is not: the two programs disagree; services taxed abroad (np) carry no Polish VAT, so the books are the same either way"))
	case !f.read.CashAccounting && profileCash:
		cli.FprintWarning(out, i18n.T("your invoice profile is marked metoda kasowa and the invoice (P_16) is not: the two programs disagree; services taxed abroad (np) carry no Polish VAT, so the books are the same either way"))
	}
}

// printFetchedDomestic is the part of the preview of a sale at Polish VAT
// issued elsewhere: its annotations as printed, what disagrees with the books
// or with the invoice itself, and that it is booked as a service
func printFetchedDomestic(out io.Writer, p cli.Painter, f fetchedSale, settingsCash bool) {
	inv := f.read.Invoice
	printDomesticIssue(out, p, inv, nil)
	month := inv.ServicePeriod.To.Month()
	switch {
	case inv.CashMethod && !settingsCash:
		cli.FprintWarning(out, i18n.Sprintf("the invoice is marked metoda kasowa (P_16) and the books' settings of %s are not the cash method: the books tax its VAT when the services end; if the settings are wrong, fix vat_method in settings.json, and if the invoice is wrong, its buyer may deduct the VAT at the wrong time", month))
	case !inv.CashMethod && settingsCash:
		cli.FprintWarning(out, i18n.Sprintf("the books' settings of %s are the cash method and the invoice is not marked metoda kasowa (P_16): the books tax its VAT as it is paid; if the settings are wrong, fix vat_method in settings.json, and if the invoice is wrong, its buyer may deduct the VAT at the wrong time", month))
	}
	if f.read.SplitPaymentDisagrees {
		cli.FprintWarning(out, i18n.T("the invoice's mechanizm podzielonej płatności (P_18A) is not what its annex 15 lines and its gross call for; the books take it as printed, and nothing in the JPK follows from it"))
	}
	if inv.ForeignCurrency() {
		if inv.VATPayableInPLN() {
			fprintLabeled(out, p, i18n.Sprintf("Payments: its VAT is payable in PLN, so its payments in %s are net first\n", inv.Currency))
		} else {
			fprintLabeled(out, p, i18n.Sprintf("Payments: payable in %s; each payment is its share of the net and the VAT (aga invoice book --vat-in-pln if its VAT is payable in PLN)\n", inv.Currency))
		}
	}
	fprintLabeled(out, p, i18n.Sprintf("Note: aga books every sale as a service; a sale of goods is not in phase 1\n"))
	for _, item := range inv.Items {
		if item.Annex15 {
			cli.FprintWarning(out, i18n.T("a line is marked annex 15 (P_12_Zal_15), which lists mostly goods: book it only if it is a service"))
			break
		}
	}
}

func dash(s string) string {
	if s == "" {
		return "–"
	}
	return s
}

// profileCashAccounting is the invoice profile's metoda kasowa; no profile
// counts as none
func profileCashAccounting(r *repo.Repo) bool {
	p, err := invoices.LoadProfile(r.FS())
	return err == nil && p.CashAccounting
}

// fetchedSaleStatus is the state of a sale issued elsewhere and the command
// that takes it further: invoice book when its XML reads, invoice fetch when
// fetch has not stored it yet, invoice book also when aga wrote it (it takes
// the invoice over), and the PDF route or skip when aga cannot book it
func fetchedSaleStatus(r *repo.Repo, k invoices.KSeFSaleRecord, b invoices.Books, today books.Date) (invoices.Status, string) {
	if _, booked := b.Sale(k.Number, k.KSeFNumber); booked || k.Skip != nil {
		st := invoices.KSeFSaleStatus(k, "", b, today)
		return st, invoices.NextStep(st, k.Number)
	}
	if !k.HasXML() {
		return invoices.KSeFSaleStatus(k, "", b, today), "aga invoice fetch"
	}
	f, err := readFetchedSale(r, k)
	switch {
	case err != nil:
		return invoices.KSeFSaleStatus(k, i18n.Localize(err), b, today), pdfRoute(k)
	case f.peek.ByAga:
		// held until invoice book takes it over, or books import brings the
		// record of a ksef send kept outside the books
		st := invoices.KSeFSaleStatus(k, "", b, today)
		st.Detail = i18n.T("written by aga; its draft and send record are not in the books")
		return st, "aga invoice book " + k.Number
	case f.refusal != nil:
		st := invoices.KSeFSaleStatus(k, firstRefusal(f.refusal), b, today)
		var ref *fa3.SaleRefusal
		if errors.As(f.refusal, &ref) && (ref.Correction || ref.SkipOnly) {
			return st, `aga invoice skip ` + k.Number + ` --reason "…"`
		}
		return st, pdfRoute(k)
	}
	return invoices.KSeFSaleStatus(k, "", b, today), "aga invoice book " + k.Number
}

// heldByAga reports whether k holds an invoice aga wrote whose draft and
// send record the books do not have
func heldByAga(r *repo.Repo, k invoices.KSeFSaleRecord) bool {
	f, err := readFetchedSale(r, k)
	return err == nil && f.peek.ByAga
}

// pdfRoute books a sale issued elsewhere from its PDF
func pdfRoute(k invoices.KSeFSaleRecord) string {
	return "aga books import <invoice.json> --ksef-number " + k.KSeFNumber
}

// bookedFromXML reports whether the books took sale from an FA(3) XML: one
// aga sent, or one invoice fetch stored
func bookedFromXML(sale books.SaleInvoice) bool { return strings.HasSuffix(sale.Source.File, ".xml") }

// sentRecordExists reports whether the KSeF record of aga's send of sale lies
// next to its XML
func sentRecordExists(r *repo.Repo, sale books.SaleInvoice) bool {
	return r.Exists(books.DocumentPath(sale.ServicePeriod.To.Time().Year(), sale.Number, ".ksef.json"))
}

// fetchedRecordOf is the ksef-sale record of a sale the books took from the
// XML invoice fetch stored: its source is XML, no KSeF record of a send lies
// next to it, and a record has the KSeF number the books keep for it
func fetchedRecordOf(r *repo.Repo, recs invoices.Records, sale books.SaleInvoice, ksefNumber string) (invoices.KSeFSaleRecord, bool) {
	if !bookedFromXML(sale) || ksefNumber == "" || sentRecordExists(r, sale) {
		return invoices.KSeFSaleRecord{}, false
	}
	for _, k := range recs.KSeFSales {
		if k.KSeFNumber == ksefNumber {
			return k, true
		}
	}
	return invoices.KSeFSaleRecord{}, false
}

// elsewhereXMLHint is why books import does not take the XML at source of a
// sale issued elsewhere: no KSeF record of a send lies next to it, aga did
// not write it, and its seller is the taxpayer. Nil for any other XML, which
// keeps the error of books import
func elsewhereXMLHint(r *repo.Repo, source string, xml []byte) error {
	if _, err := os.Stat(ksef.SubmissionPath(source)); err == nil {
		return nil
	}
	peek, err := fa3.PeekSale(xml)
	if err != nil || peek.ByAga {
		return nil
	}
	state, err := loadBooks(r)
	if err != nil || state.inputs.Settings == nil || !sameNIP(peek.SellerNIP, state.inputs.Settings.TaxpayerNIP) {
		return nil
	}
	return i18n.Errorf("%s is a sale issued elsewhere, not one aga sent: download it from KSeF with aga invoice fetch and book it with aga invoice book <number>, or book it from its PDF with aga books import <invoice.json> --ksef-number …", filepath.Base(source))
}

// fetchedSaleWays says, in words, what takes a sale issued elsewhere, or one
// aga wrote that the books hold, into the books (or out of them), as
// fetchedSaleStatus gives its command
func fetchedSaleWays(r *repo.Repo, k invoices.KSeFSaleRecord) string {
	if !k.HasXML() {
		return i18n.Sprintf("download its XML with aga invoice fetch and book it with aga invoice book %s, or skip it with aga invoice skip %s --reason …", k.Number, k.Number)
	}
	f, err := readFetchedSale(r, k)
	switch {
	case err != nil:
		return i18n.Sprintf("%v; book it from its PDF with aga books import <invoice.json> --ksef-number %s, or leave it out with aga invoice skip %s --reason …", i18n.Localize(err), k.KSeFNumber, k.Number)
	case f.peek.ByAga:
		return i18n.Sprintf("aga wrote it, and the books have neither its draft nor the record of its send: take it over with aga invoice book %s, or, if you sent it with aga ksef send and still have its XML and record, book it with aga books import <its XML>", k.Number)
	case f.refusal != nil:
		return i18n.Sprintf("aga cannot book it from its XML: %s; %s", firstRefusal(f.refusal), saleRefusalWays(k, f.refusal))
	}
	return i18n.Sprintf("book it with aga invoice book %s, or skip it with aga invoice skip %s --reason …", k.Number, k.Number)
}
