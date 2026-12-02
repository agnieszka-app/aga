package books

import (
	"fmt"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"
)

// SchemaVATRefund is the schema of a VAT refund record
const SchemaVATRefund = "vat-refund/v1"

// VATRefund is vat-refund/v1: the part of a month's VAT surplus the
// taxpayer asks to be refunded (P_54), and the refund term. aga writes it
// only when the taxpayer runs books vat-refund.
type VATRefund struct {
	Schema     string   `json:"schema"`
	Month      Month    `json:"month"`
	Amount     WholePLN `json:"amount"`
	Days       int      `json:"days"`
	RecordedOn Date     `json:"recorded_on"`
	Reason     string   `json:"reason,omitempty"`
}

func (VATRefund) schemaName() string { return SchemaVATRefund }

// VATRefundPath returns the path of month m's refund record
func VATRefundPath(m Month) string { return fmt.Sprintf("inputs/vat-refunds/%s.json", m) }

// JPKV7M3Start is the first period of JPK_V7M(3) and of the basic refund term
// of 40 days (P_560) that came with KSeF (art. 87 ust. 2 ustawy o VAT from
// 1 February 2026); months before it have 60 days (P_57)
var JPKV7M3Start = NewMonth(2026, time.February)

// RefundTerms returns the refund terms aga supports for month m: the basic
// term first, then 180 days (P_58)
func RefundTerms(m Month) [2]int {
	if m.Before(JPKV7M3Start) {
		return [2]int{60, 180}
	}
	return [2]int{40, 180}
}

// IsRefundTerm reports whether days is a refund term of month m
func IsRefundTerm(m Month, days int) bool {
	t := RefundTerms(m)
	return days == t[0] || days == t[1]
}

// every refund term of any month; whether it fits the record's month is the
// ledger's check, which leaves closed months as they were filed
var refundTerms = map[int]bool{40: true, 60: true, 180: true}

// Validate checks the record on its own
func (r VATRefund) Validate() []Problem {
	p := problems{subject: i18n.M("VAT refund %s", r.Month)}
	if r.Month.IsZero() || r.RecordedOn.IsZero() {
		p.add(KindInvalidInput, i18n.M("month and recorded_on are required"))
	}
	if !r.Amount.IsPositive() {
		p.add(KindInvalidInput, i18n.M("amount must be positive"))
	}
	if !refundTerms[r.Days] {
		p.add(KindInvalidInput, i18n.M("days %d is not 40, 60 or 180", r.Days))
	}
	return p.list
}
