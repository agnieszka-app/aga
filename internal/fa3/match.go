package fa3

import (
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/nip"
)

// Differences names, translated, the fields in which the FA(3) XML says
// otherwise than the draft, compared as Build writes them (text as
// xsd:token, the seller's NIP normalised, decimals by value); none when the
// XML reads back as the draft. DataWytworzeniaFa and SystemInfo are not
// compared: an XML aga wrote from the draft at another time or with another
// version is the same invoice. An invoice must also read in the strict
// reader the books use. An XML aga cannot read is an error
func (d Draft) Differences(data []byte) ([]string, error) {
	kind := Kind(data)
	if d.IsCorrection() {
		if kind == invoiceType {
			return []string{i18n.T("kind")}, nil
		}
		p, err := ParseCorrection(data, "")
		if err != nil {
			return nil, err
		}
		return d.correctionDiffs(p), nil
	}
	if kind == correctionType {
		return []string{i18n.T("kind")}, nil
	}
	x, skipped, err := ToDraft(data)
	if err != nil {
		return nil, err
	}
	if _, err := Parse(data, ""); err != nil {
		return nil, err
	}
	diffs := d.invoiceDiffs(x)
	if d.PolishVAT() {
		// the VAT per rate, the gross and split payment as the XML prints them
		inv, _ := Parse(data, "")
		differ := func(field string, ok bool) {
			if !ok {
				diffs = append(diffs, i18n.T(field))
			}
		}
		differ("VAT", sameRates(d.VAT, inv.VAT) && d.GrossTotal != nil && inv.GrossTotal != nil && d.GrossTotal.Equal(inv.GrossTotal.Decimal))
		differ("split payment", d.SplitPayment == inv.SplitPayment)
	}
	if len(skipped) > 0 {
		diffs = append(diffs, i18n.T("elements the draft does not have"))
	}
	return diffs, nil
}

// invoiceDiffs names, translated, what x, a draft read back from an XML,
// says otherwise than the invoice draft d
func (d Draft) invoiceDiffs(x Draft) []string {
	var diffs []string
	differ := func(field string, ok bool) {
		if !ok {
			diffs = append(diffs, i18n.T(field))
		}
	}
	sellerNIP, err := nip.Validate(d.Seller.NIP)
	if err != nil {
		sellerNIP = d.Seller.NIP
	}
	differ("number", token(d.Number) == x.Number)
	differ("issue date", d.IssueDate == x.IssueDate)
	differ("service period", d.ServicePeriod == x.ServicePeriod)
	differ("currency", d.Currency == x.Currency)
	differ("exchange rate", sameRatePtr(d.vatRate(), x.vatRate()))
	differ("seller", sellerNIP == x.Seller.NIP && token(d.Seller.Name) == x.Seller.Name &&
		sameAddress(d.Seller.Address, x.Seller.Address) && sameContact(d.Seller.Contact, x.Seller.Contact))
	differ("buyer", sameBuyer(d.Buyer, x.Buyer))
	same := len(d.Items) == len(x.Items)
	for i := 0; same && i < len(d.Items); i++ {
		same = sameItem(d.Items[i], x.Items[i])
	}
	differ("items", same)
	differ("VAT treatment", d.VATTreatment == x.VATTreatment)
	differ("cash accounting", (d.CashAccounting == nil) == (x.CashAccounting == nil) &&
		(d.CashAccounting == nil || *d.CashAccounting == *x.CashAccounting))
	differ("payment", d.Payment.DueDate == x.Payment.DueDate &&
		strings.ReplaceAll(d.Payment.BankAccount, " ", "") == x.Payment.BankAccount &&
		token(d.Payment.SWIFT) == x.Payment.SWIFT && token(d.Payment.BankName) == x.Payment.BankName &&
		sameAccount(d.Payment.VATAccount, x.Payment.VATAccount))
	differ("VAT payable in PLN", d.VATPayableInPLN() == x.VATPayableInPLN())
	return diffs
}

// SameItem reports whether two items say the same as Build writes them:
// name and unit as xsd:token, quantity and price by value
func SameItem(a, b books.InvoiceItem) bool { return sameItem(a, b) }

// sameContact compares a draft's contact with one read back from an XML,
// where a contact without an email and a phone is none
func sameContact(a, b *Contact) bool {
	if a != nil && token(a.Email) == "" && token(a.Phone) == "" {
		a = nil
	}
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return token(a.Email) == b.Email && token(a.Phone) == b.Phone
}
