package invoices

import (
	"sort"
	"strings"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/i18n"
)

// ErrCannotRecreate is behind every refusal of Recreate to make a draft
// from an XML it cannot read back as one: the invoice can still be booked
// from its PDF, or skipped
var ErrCannotRecreate = i18n.NewError("aga cannot re-create the draft from KSeF's XML")

// HeldSale is an invoice aga wrote that KSeF has and the books hold in a
// ksef-sale record until it is taken over, with its XML
type HeldSale struct {
	Record KSeFSaleRecord
	XML    []byte
}

// CorrectionStanding is a correction record of the books with when KSeF
// accepted it; AcceptedAt is nil for one KSeF does not have (a draft, a
// rejected one, one still with KSeF)
type CorrectionStanding struct {
	Record     SaleRecord
	AcceptedAt *time.Time
}

// RecreateOptions is what Recreate needs besides the XML
type RecreateOptions struct {
	// AcceptedAt is when KSeF accepted the invoice
	AcceptedAt time.Time
	// Booking is an invoice's booking choices; a correction keeps none, as
	// NewCorrection leaves it
	Booking Booking
	Profile Profile
	Clients []Client
	NIP     string
	// Corrections are the correction records of the books, each with how
	// far it got
	Corrections []CorrectionStanding
	// Held are the other invoices aga wrote that the books hold until they
	// are taken over
	Held []HeldSale
}

// Recreate makes again the draft record of invoice number, which aga wrote
// and KSeF has as xml, when the books have neither the record nor the
// record of its send. An invoice is read back from its XML and gets the one
// client whose VAT ID is its buyer's; a correction starts from the
// corrected invoice as its corrections accepted before it left it, as
// NewCorrection does, with the changed rows put in. The record must be
// valid and read back as xml, else nothing is made
func Recreate(number string, xml []byte, recs Records, o RecreateOptions) (SaleRecord, error) {
	if _, ok := recs.Sale(number); ok {
		return SaleRecord{}, i18n.Errorf("the books have the draft of %s already", number)
	}
	var rec SaleRecord
	var err error
	if fa3.IsCorrectionXML(xml) {
		rec, err = recreateCorrection(number, xml, recs, o)
	} else {
		rec, err = recreateInvoice(number, xml, o)
	}
	if err != nil {
		return SaleRecord{}, err
	}
	if err := validated(rec); err != nil {
		return SaleRecord{}, cannotRecreate(number, err)
	}
	diffs, err := rec.Draft.Differences(xml)
	if err != nil {
		return SaleRecord{}, cannotRecreate(number, err)
	}
	if len(diffs) > 0 {
		return SaleRecord{}, i18n.Wrap(ErrCannotRecreate, "aga cannot re-create the draft of %s from KSeF's XML: the draft would differ in %s", number, strings.Join(diffs, ", "))
	}
	return rec, nil
}

func cannotRecreate(number string, err error) error {
	return i18n.Wrap(ErrCannotRecreate, "aga cannot re-create the draft of %s from KSeF's XML: %v", number, i18n.Localize(err))
}

func recreateInvoice(number string, xml []byte, o RecreateOptions) (SaleRecord, error) {
	d, skipped, err := fa3.ToDraft(xml)
	if err != nil {
		return SaleRecord{}, cannotRecreate(number, err)
	}
	if len(skipped) > 0 {
		return SaleRecord{}, i18n.Wrap(ErrCannotRecreate, "aga cannot re-create the draft of %s from KSeF's XML: a draft has no %s", number, strings.Join(skipped, ", "))
	}
	if d.Number != number {
		return SaleRecord{}, i18n.Errorf("the XML of invoice %s gives the number %s (Fa/P_2)", number, d.Number)
	}
	rec := SaleRecord{Schema: SchemaSale, Draft: d, Booking: o.Booking}
	rec.Client = matchClient(o.Clients, d.Buyer)
	return rec, nil
}

// matchClient is the id of the one client that is the buyer
// (books.SameBuyer: by number, by name and country without one), empty when
// none or several are
func matchClient(clients []Client, b fa3.Buyer) string {
	if match := MatchClients(clients, b); len(match) == 1 {
		return match[0]
	}
	return ""
}

// MatchClients are the ids of the clients that are the buyer
// (books.SameBuyer), in the order of clients
func MatchClients(clients []Client, b fa3.Buyer) []string {
	var match []string
	for _, c := range clients {
		if books.SameBuyer(c.Ref(), b.Ref()) {
			match = append(match, c.ID)
		}
	}
	return match
}

func recreateCorrection(number string, xml []byte, recs Records, o RecreateOptions) (SaleRecord, error) {
	p, err := fa3.ParseCorrection(xml, "")
	if err != nil {
		return SaleRecord{}, cannotRecreate(number, err)
	}
	if p.Number != number {
		return SaleRecord{}, i18n.Errorf("the XML of invoice %s gives the number %s (Fa/P_2)", number, p.Number)
	}
	invoice := p.Corrects.Number
	original, ok := recs.Sale(invoice)
	if !ok {
		return SaleRecord{}, i18n.Errorf("correction %s corrects invoice %s, of which the books have no draft; take over invoice %s first: aga invoice book %s", number, invoice, invoice, invoice)
	}
	state, err := stateBefore(number, invoice, original, o)
	if err != nil {
		return SaleRecord{}, err
	}

	items := append([]books.InvoiceItem(nil), state.Items...)
	next := 0
	for i, row := range p.Rows {
		j := next
		for j < len(state.Items) && !fa3.SameItem(state.Items[j], row.Before) {
			j++
		}
		if j == len(state.Items) {
			return SaleRecord{}, i18n.Wrap(ErrCannotRecreate, "aga cannot re-create the draft of %s from KSeF's XML: its row %d matches no item of invoice %s as it stood before it", number, i+1, invoice)
		}
		items[j], next = row.After, j+1
	}

	var client *Client
	for i := range o.Clients {
		if o.Clients[i].ID == original.Client {
			client = &o.Clients[i]
		}
	}
	payment := fa3.Payment{}
	if p.Payment != nil {
		payment = *p.Payment
	} else {
		fresh := fromTemplate(o.Profile, Client{}, o.NIP)
		payment = fresh.Payment
		payment.DueDate = p.IssueDate.AddDays(termDaysOf(o.Profile, client))
	}
	d := fa3.Draft{
		Schema: fa3.SchemaDraft, Number: p.Number, IssueDate: p.IssueDate, ServicePeriod: p.ServicePeriod,
		Currency: p.Currency, Seller: p.Seller, Buyer: p.Buyer, Items: items, VATTreatment: state.VATTreatment,
		CashAccounting: p.CashAccounting, Payment: payment,
		Correction: &fa3.Correction{Cause: p.Cause, Reason: p.Reason, Corrects: p.Corrects,
			ItemsBefore: append([]books.InvoiceItem(nil), state.Items...), BuyerBefore: p.BuyerBefore},
	}
	return SaleRecord{Schema: SchemaSale, Client: original.Client, Draft: d}, nil
}

// stateBefore is invoice as it stood before correction number, accepted at
// o.AcceptedAt: its draft, or its latest correction KSeF accepted earlier.
// A correction of it KSeF does not have yet, or one accepted earlier that
// the books only hold, must be finished or taken over first
func stateBefore(number, invoice string, original SaleRecord, o RecreateOptions) (fa3.Draft, error) {
	var earlier []CorrectionStanding
	for _, c := range o.Corrections {
		if !c.Record.IsCorrection() || c.Record.Draft.Correction.Corrects.Number != invoice || c.Record.Number() == number {
			continue
		}
		if c.AcceptedAt == nil {
			return fa3.Draft{}, i18n.Errorf("invoice %s has correction %s, which is not in KSeF and the books yet; finish it with aga invoice issue %s or delete it with aga invoice delete %s before aga takes over correction %s",
				invoice, c.Record.Number(), c.Record.Number(), c.Record.Number(), number)
		}
		if c.AcceptedAt.Before(o.AcceptedAt) {
			earlier = append(earlier, c)
		}
	}
	for _, h := range o.Held {
		if h.Record.Number == number || !fa3.IsCorrectionXML(h.XML) {
			continue
		}
		p, err := fa3.ParseCorrection(h.XML, "")
		if err != nil || p.Corrects.Number != invoice {
			continue
		}
		if h.Record.AcceptedAt == nil || h.Record.AcceptedAt.Before(o.AcceptedAt) {
			return fa3.Draft{}, i18n.Errorf("correction %s of invoice %s came to KSeF before %s and the books do not have it yet; take over correction %s first: aga invoice book %s",
				h.Record.Number, invoice, number, h.Record.Number, h.Record.Number)
		}
	}
	if len(earlier) == 0 {
		return original.Draft, nil
	}
	sort.SliceStable(earlier, func(i, j int) bool { return earlier[i].AcceptedAt.Before(*earlier[j].AcceptedAt) })
	return earlier[len(earlier)-1].Record.Draft, nil
}
