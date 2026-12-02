package books

import (
	"fmt"

	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/nip"
)

// SchemaBuyerStatus is the schema name of a buyer's white-list status
const SchemaBuyerStatus = "buyer-status/v1"

// the states of a buyer on the MF white list
const (
	BuyerActive        = "active"         // Czynny
	BuyerExempt        = "exempt"         // Zwolniony
	BuyerNotRegistered = "not_registered" // Niezarejestrowany
	BuyerNotFound      = "not_found"      // not in the register
)

var buyerStates = map[string]bool{BuyerActive: true, BuyerExempt: true, BuyerNotRegistered: true, BuyerNotFound: true}

// BuyerStatus is buyer-status/v1: what the MF white list said of a domestic
// sale's buyer for the day its service ended, the evidence the cash
// method's 180 days need (art. 21 ust. 1 pkt 2). It lives beside the sale,
// one per sale, and is written once: by aga after a lookup, or by hand from
// evidence obtained another way, without a request id
type BuyerStatus struct {
	Schema  string `json:"schema"`
	Invoice string `json:"invoice"`
	NIP     string `json:"nip"`
	// ForDate is the day asked about, the service end; AskedOn the day the
	// register answered
	ForDate   Date   `json:"for_date"`
	AskedOn   Date   `json:"asked_on"`
	Status    string `json:"status"`
	RequestID string `json:"request_id,omitempty"`
}

func (BuyerStatus) schemaName() string { return SchemaBuyerStatus }

// BuyerStatusPath returns the path of the buyer status of sale number in
// year, beside the sale
func BuyerStatusPath(year int, number string) string {
	return fmt.Sprintf("inputs/sales/%d/%s.buyer-status.json", year, FileStem(number))
}

// Active reports a buyer registered as a czynny VAT payer
func (b BuyerStatus) Active() bool { return b.Status == BuyerActive }

// Validate checks the status on its own; its sale is checked in LoadInputs
func (b BuyerStatus) Validate() []Problem {
	p := problems{subject: i18n.M("buyer status of %s", b.Invoice)}
	if b.Invoice == "" {
		p.add(KindInvalidInput, i18n.M("invoice is required"))
	}
	if n, err := nip.Validate(b.NIP); err != nil || n != b.NIP {
		p.add(KindInvalidInput, i18n.M("nip %q is not a NIP written as its 10 digits", b.NIP))
	}
	if b.ForDate.IsZero() || b.AskedOn.IsZero() {
		p.add(KindInvalidInput, i18n.M("for_date and asked_on are required"))
	} else if b.AskedOn.Before(b.ForDate) {
		p.add(KindInvalidInput, i18n.M("asked_on %s is before for_date %s: the register answers only about past days", b.AskedOn, b.ForDate))
	}
	if !buyerStates[b.Status] {
		p.add(KindInvalidInput, i18n.M("status %q is not active, exempt, not_registered or not_found", b.Status))
	}
	return p.list
}

// mismatch is what disagrees between the status and its sale, zero when
// nothing does
func (b BuyerStatus) mismatch(inv SaleInvoice) i18n.Msg {
	switch {
	case b.Invoice != inv.Number:
		return i18n.M("it is the status of %s, beside invoice %s", b.Invoice, inv.Number)
	case !inv.PolishVAT():
		return i18n.M("invoice %s is not a domestic sale, which alone needs its buyer's status", inv.Number)
	case b.NIP != inv.Buyer.NIP:
		return i18n.M("it is for NIP %s, the buyer of %s is NIP %s", b.NIP, inv.Number, inv.Buyer.NIP)
	case b.ForDate != inv.ServicePeriod.To:
		return i18n.M("it is for %s, the services of %s end on %s", b.ForDate, inv.Number, inv.ServicePeriod.To)
	}
	return i18n.Msg{}
}
