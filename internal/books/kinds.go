package books

import (
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/nip"
)

// Problem kinds. Every kind a problem can have is a constant here, so that
// each one says whether it touches the JPK_V7M file (touchesJPKV7M). A kind's
// text is written into snapshots, so a kind is never renamed.
const (
	// KindInvalidInput is an input file aga cannot use as it is
	KindInvalidInput = "invalid_input"
	// KindDuplicateInvoice is an invoice imported more than once
	KindDuplicateInvoice = "duplicate_invoice"
	// KindUnknownInvoice is a record for an invoice that is not in the books
	KindUnknownInvoice = "unknown_invoice"
	// KindForeignSeller is a sale invoice whose seller is not the taxpayer
	KindForeignSeller = "foreign_seller"
	// KindMissingSettings is a month without settings in force
	KindMissingSettings = "missing_settings"
	// KindBeforeStart is an input dated before the books start
	KindBeforeStart = "before_start"
	// KindStartAfterClosed is a books start after a closed month
	KindStartAfterClosed = "start_after_closed"
	// KindFXMissing is an NBP rate the books need and do not have
	KindFXMissing = "fx_missing"
	// KindFXConflict is a stored NBP rate that differs from another for the
	// same day
	KindFXConflict = "fx_conflict"
	// KindFXNotStored is a payment in an open month whose difference aga can
	// compute but has not stored yet
	KindFXNotStored = "fx_not_stored"
	// KindFXStale is a difference aga stored that its computation no longer
	// gives
	KindFXStale = "fx_stale"
	// KindFXSetByUserDiffers notes a difference the user set that aga would
	// compute otherwise; it never blocks
	KindFXSetByUserDiffers = "fx_set_by_user_differs"
	// KindCashMarker notes a domestic invoice whose "metoda kasowa" (P_16)
	// disagrees with the settings of its service-end month; the VAT follows
	// the settings, and it never blocks
	KindCashMarker = "cash_marker"
	// KindExchangeRateNote notes a Polish invoice in another currency whose
	// printed rate the books cannot take as it stands (none, one that does
	// not give its VAT in PLN, one that is not NBP's for the rule's date);
	// it is booked as printed, and the note never blocks
	KindExchangeRateNote = "exchange_rate_note"
	// KindVATInCurrencyNote notes a Polish invoice in another currency whose
	// VAT is payable in PLN, paid beyond its net in the currency: the books
	// count that as its VAT paid in the currency; it never blocks
	KindVATInCurrencyNote = "vat_in_currency_note"
	// KindOverpayment is payments larger than their invoice
	KindOverpayment = "overpayment"
	// KindPaymentCurrency is a payment in another currency than its invoice
	KindPaymentCurrency = "payment_currency"
	// KindUnresolvedCorrection is a change behind a closed month that waits
	// for a decision (books correct)
	KindUnresolvedCorrection = "unresolved_correction"
	// KindClosedVATChanged is the problem of a closed month whose purchase rows
	// in JPK_V7M no longer match its snapshot
	KindClosedVATChanged = "closed_vat_changed"
	// KindVATRefundExceeds is the problem of a refund larger than its month's
	// surplus
	KindVATRefundExceeds = "vat_refund_exceeds"
	// KindVATRefundTerm is the problem of an open month's refund recorded with a
	// term the month does not have: 60 days from February 2026, 40 before it
	KindVATRefundTerm = "vat_refund_term"
	// KindNegativeRateRevenue is a month with a negative revenue at a ryczałt
	// rate in a year with several rates
	KindNegativeRateRevenue = "negative_rate_revenue"
	// KindMissingHealthMode is the problem of a year without a health mode record
	KindMissingHealthMode = "missing_health_mode"
	// KindHealthDeclared is a health-declared record the books cannot use: for
	// a year aga does not settle, or an amount one month short of the year
	KindHealthDeclared = "health_declared"
	// KindMissingHealthDeclared is the problem of a rozliczenie roczne of the
	// year before the books without the health contributions declared for it
	KindMissingHealthDeclared = "missing_health_declared"
	// KindMissingParams is a year without the ZUS and health parameters
	KindMissingParams = "missing_params"
	// KindMissingRevenue is revenue the health bracket needs and the books do
	// not have
	KindMissingRevenue = "missing_revenue"
	// KindMissingZUSStatus is a month without a ZUS status, or a status
	// without the figures it needs
	KindMissingZUSStatus = "missing_zus_status"
	// KindZUSStatus is a ZUS status record the books contradict
	KindZUSStatus = "zus_status"
	// KindInvalidZUSTransition is a ZUS status that cannot follow the one
	// before it
	KindInvalidZUSTransition = "invalid_zus_transition"
	// KindZUSUnderpaid is an open month whose recorded ZUS payment falls short of
	// the expected DRA; a month with nothing recorded is not paid yet
	KindZUSUnderpaid = "zus_underpaid"
	// KindZUSHolidayNotAllowed is the problem of a wakacje składkowe record for a
	// month the books show is not eligible
	KindZUSHolidayNotAllowed = "zus_holiday_not_allowed"
	// KindClosedZUSChanged is the problem of a closed month whose expected ZUS DRA
	// no longer matches its snapshot
	KindClosedZUSChanged = "closed_zus_changed"
	// KindClosedPPEDeductions is the problem of a closed month whose ZUS
	// deductions, social or health paid in it, no longer match its PPE
	KindClosedPPEDeductions = "closed_ppe_deductions_changed"
	// KindClosedPPECarry is the problem of a closed month whose deductions
	// carried in, from the month before or the opening, no longer match its
	// PPE
	KindClosedPPECarry = "closed_ppe_carry_changed"
	// KindVATStatusInvalid is a VAT status record the other records or the
	// books contradict: a change without a cause, a return too early
	KindVATStatusInvalid = "vat_status_invalid"
	// KindVATStatusQuarter is a loss of the exemption inside a quarter filed
	// quarterly, which aga keeps all exempt or all active
	KindVATStatusQuarter = "vat_status_quarter"
	// KindVATStatusMismatch is a sale to a Polish business whose treatment
	// the VAT status of the day its services end does not allow
	KindVATStatusMismatch = "vat_status_mismatch"
	// KindVATLimitExceeded is a day whose exempt sales take the year's
	// domestic sales above the art. 113 limit
	KindVATLimitExceeded = "vat_limit_exceeded"
	// KindVAT9MByHand notes an import of services in a month exempt all
	// month before VAT-9M(11), whose VAT-9M(10) is filed by hand; it never
	// blocks
	KindVAT9MByHand = "vat_9m_by_hand"
	// KindVATDeductionLost notes a purchase whose VAT is not deducted, being
	// bought or deducted on a day of the exemption; it never blocks
	KindVATDeductionLost = "vat_deduction_lost"
	// KindVATStatusCarry is a VAT surplus that would carry into a month of
	// the exemption, which has no declaration to take it
	KindVATStatusCarry = "vat_status_carry"
	// KindVATStatusPending is VAT of a sale still pending under the cash
	// method on the day of a return to the exemption
	KindVATStatusPending = "vat_status_pending_cash"
	// KindVATRegistrationDiffers notes a vat_registration in the settings
	// that the VAT status records contradict; it never blocks
	KindVATRegistrationDiffers = "vat_registration_differs"
	// KindVATStatusGTU12 notes GTU_12 in the settings beside an exempt
	// record; it never blocks
	KindVATStatusGTU12 = "vat_status_gtu12"
	// KindVATReturnArt91 notes a return to the exemption, which may need a
	// correction of VAT deducted on assets (art. 91 ust. 7); it never blocks
	KindVATReturnArt91 = "vat_return_art91"
	// KindVATStatusSide is a closed month that filed a JPK_V7M and that the
	// VAT status now makes exempt all month, whose korekta aga does not file
	KindVATStatusSide = "vat_status_side"
)

// touchesJPKV7M tells for every kind whether its problems touch the JPK_V7M
// figures or rows of their month, which then cannot be written. ZUS, health
// and PIT kinds do not, so they never stop a JPK_V7M filed on time; a kind
// that may touch them counts as touching (a broken input, a payment of a
// purchase, which can move a tax point or a deduction).
var touchesJPKV7M = map[string]bool{
	KindInvalidInput:         true,
	KindDuplicateInvoice:     true,
	KindUnknownInvoice:       true,
	KindForeignSeller:        true,
	KindMissingSettings:      true,
	KindBeforeStart:          true,
	KindStartAfterClosed:     true,
	KindFXMissing:            true,
	KindFXConflict:           true,
	KindOverpayment:          true,
	KindPaymentCurrency:      true,
	KindUnresolvedCorrection: true,
	KindClosedVATChanged:     true,
	KindVATRefundExceeds:     true,
	KindVATRefundTerm:        true,
	KindVATStatusInvalid:     true,
	KindVATStatusQuarter:     true,
	KindVATStatusMismatch:    true,
	KindVATLimitExceeded:     true,
	KindVATStatusCarry:       true,
	KindVATStatusPending:     true,
	KindVATStatusSide:        true,

	KindFXNotStored:            false,
	KindFXStale:                false,
	KindFXSetByUserDiffers:     false,
	KindCashMarker:             false,
	KindExchangeRateNote:       false,
	KindVATInCurrencyNote:      false,
	KindNegativeRateRevenue:    false,
	KindMissingHealthMode:      false,
	KindHealthDeclared:         false,
	KindMissingHealthDeclared:  false,
	KindMissingParams:          false,
	KindMissingRevenue:         false,
	KindMissingZUSStatus:       false,
	KindZUSStatus:              false,
	KindInvalidZUSTransition:   false,
	KindZUSUnderpaid:           false,
	KindZUSHolidayNotAllowed:   false,
	KindClosedZUSChanged:       false,
	KindClosedPPEDeductions:    false,
	KindClosedPPECarry:         false,
	KindVATDeductionLost:       false,
	KindVATRegistrationDiffers: false,
	KindVATStatusGTU12:         false,
	KindVATReturnArt91:         false,
	KindVAT9MByHand:            false,
}

// touchesVATUE tells for every kind whether its problems can change the
// VAT-UE rows of their month, which then cannot be written. VAT-UE lists
// sales only and carries nothing from month to month: purchases, refunds,
// the surplus chain, payments (the VAT tax point is the completion), ZUS and
// PIT never change it. The FX kinds do not count here, because a sale whose
// PLN amount is missing is checked by itself (VATUEBlockers), and a missing
// rate of a purchase must not block. A kind that may concern a sale counts.
var touchesVATUE = map[string]bool{
	KindInvalidInput:         true,
	KindDuplicateInvoice:     true,
	KindUnknownInvoice:       true,
	KindForeignSeller:        true,
	KindMissingSettings:      true,
	KindBeforeStart:          true,
	KindStartAfterClosed:     true,
	KindUnresolvedCorrection: true,

	KindFXMissing:              false,
	KindFXConflict:             false,
	KindFXNotStored:            false,
	KindFXStale:                false,
	KindFXSetByUserDiffers:     false,
	KindCashMarker:             false,
	KindExchangeRateNote:       false,
	KindVATInCurrencyNote:      false,
	KindOverpayment:            false,
	KindPaymentCurrency:        false,
	KindClosedVATChanged:       false,
	KindVATRefundExceeds:       false,
	KindVATRefundTerm:          false,
	KindNegativeRateRevenue:    false,
	KindMissingHealthMode:      false,
	KindHealthDeclared:         false,
	KindMissingHealthDeclared:  false,
	KindMissingParams:          false,
	KindMissingRevenue:         false,
	KindMissingZUSStatus:       false,
	KindZUSStatus:              false,
	KindInvalidZUSTransition:   false,
	KindZUSUnderpaid:           false,
	KindZUSHolidayNotAllowed:   false,
	KindClosedZUSChanged:       false,
	KindClosedPPEDeductions:    false,
	KindClosedPPECarry:         false,
	KindVATStatusInvalid:       false,
	KindVATStatusQuarter:       false,
	KindVATStatusMismatch:      false,
	KindVATLimitExceeded:       false,
	KindVAT9MByHand:            false,
	KindVATDeductionLost:       false,
	KindVATStatusCarry:         false,
	KindVATStatusPending:       false,
	KindVATRegistrationDiffers: false,
	KindVATStatusGTU12:         false,
	KindVATReturnArt91:         false,
	KindVATStatusSide:          false,
}

// VATUEBlockers returns why month m's VAT-UE cannot be written yet. First
// every sale and correction counted in m: it needs its PLN amount and an
// invoice whose seller is the taxpayer, wherever the original's own month
// is, and before any netting, so a gap never hides in a total. Then m's own
// problems whose kind touches VAT-UE, except those a korekta of m or of a
// later month clears; earlier months and KSeF numbers do not count.
func (l *Ledger) VATUEBlockers(m Month) []string {
	var out []string
	var taxpayer string
	if l.Settings != nil {
		taxpayer, _ = nip.Validate(l.Settings.TaxpayerNIP)
	}
	for _, s := range l.Sales {
		inv := s.Invoice
		counts := false
		for _, p := range s.VAT {
			if p.Period == m {
				counts = true
				if p.PLN == nil {
					out = append(out, i18n.Sprintf("invoice %s has no PLN amount yet: its NBP rate is missing", inv.Number))
				}
			}
		}
		for _, b := range s.Corrections {
			if b.VAT != nil && b.VAT.Period == m {
				counts = true
				if b.VAT.PLN == nil {
					out = append(out, i18n.Sprintf("correction %s of invoice %s has no PLN amount yet: its NBP rate is missing", b.Correction.Number, inv.Number))
				}
			}
		}
		if seller, err := nip.Validate(inv.Seller.NIP); counts && err == nil && taxpayer != "" && seller != taxpayer {
			out = append(out, i18n.Sprintf("invoice %s: %v", inv.Number, i18n.Sprintf("seller NIP %s is not the taxpayer NIP %s", seller, taxpayer)))
		}
	}
	for _, p := range l.Export(m).Problems {
		if touches, known := touchesVATUE[p.Kind]; known && !touches {
			continue
		}
		if k, err := ParseMonth(p.KorektaOf); err == nil && !k.Before(m) {
			continue
		}
		out = append(out, ProblemText(p))
	}
	return unique(out)
}

// JPKV7MBlockers returns why month m's JPK_V7M cannot be written yet: its
// problems whose kind touches JPK_V7M, those of every earlier open month
// (their carry is m's P_39), and its sales without the KSeF number they need.
// A problem that a korekta of m or of a later month clears does not block m:
// writing m's korekta is how the first is cleared, and the second does not
// reach m. A kind aga does not know counts as touching.
func (l *Ledger) JPKV7MBlockers(m Month) []string {
	months := []Month{}
	for _, om := range l.Open {
		if om.Before(m) {
			months = append(months, om)
		}
	}
	months = append(months, m)

	var out []string
	seen := map[problemKey]bool{}
	var own PeriodExport
	for _, month := range months {
		e := l.Export(month)
		if month == m {
			own = e
		}
		for _, p := range e.Problems {
			if touches, known := touchesJPKV7M[p.Kind]; known && !touches || seen[p.key()] {
				continue
			}
			if k, err := ParseMonth(p.KorektaOf); err == nil && !k.Before(m) {
				continue
			}
			seen[p.key()] = true
			out = append(out, ProblemText(p))
		}
	}
	return append(out, l.ksefBlockers(own, m)...)
}

// touchesZUSDRA tells for every kind whether its problems can change the ZUS
// DRA of a month they feed (see ZUSDRABlockers): broken or missing inputs,
// the ZUS status, the health parameters and mode, and the revenue the health
// bracket and a Mały ZUS Plus base are computed from. Payments, VAT and
// refunds never change a DRA; closed_zus_changed is the korekta itself, and
// closed_ppe_deductions_changed and closed_ppe_carry_changed are the PPE's: a
// ZUS payment that moves a DRA
// raises closed_zus_changed by itself. The FX
// kinds do not count, because a sale whose PLN revenue is missing is checked
// by itself, and a missing rate of a purchase must not block; a stored rate
// that is not stored yet or stale changes revenue, so those two count.
var touchesZUSDRA = map[string]bool{
	KindInvalidInput:          true,
	KindDuplicateInvoice:      true,
	KindUnknownInvoice:        true,
	KindForeignSeller:         true,
	KindMissingSettings:       true,
	KindBeforeStart:           true,
	KindStartAfterClosed:      true,
	KindUnresolvedCorrection:  true,
	KindFXNotStored:           true,
	KindFXStale:               true,
	KindMissingHealthMode:     true,
	KindHealthDeclared:        true,
	KindMissingHealthDeclared: true,
	KindMissingParams:         true,
	KindMissingRevenue:        true,
	KindMissingZUSStatus:      true,
	KindZUSStatus:             true,
	KindInvalidZUSTransition:  true,
	KindZUSHolidayNotAllowed:  true,

	KindFXMissing:              false,
	KindFXConflict:             false,
	KindFXSetByUserDiffers:     false,
	KindCashMarker:             false,
	KindExchangeRateNote:       false,
	KindVATInCurrencyNote:      false,
	KindOverpayment:            false,
	KindPaymentCurrency:        false,
	KindClosedVATChanged:       false,
	KindVATRefundExceeds:       false,
	KindVATRefundTerm:          false,
	KindNegativeRateRevenue:    false,
	KindZUSUnderpaid:           false,
	KindClosedZUSChanged:       false,
	KindClosedPPEDeductions:    false,
	KindClosedPPECarry:         false,
	KindVATStatusInvalid:       false,
	KindVATStatusQuarter:       false,
	KindVATStatusMismatch:      false,
	KindVATLimitExceeded:       false,
	KindVAT9MByHand:            false,
	KindVATDeductionLost:       false,
	KindVATStatusCarry:         false,
	KindVATStatusPending:       false,
	KindVATRegistrationDiffers: false,
	KindVATStatusGTU12:         false,
	KindVATReturnArt91:         false,
	KindVATStatusSide:          false,
}

// zusDRAFeeds lists the months whose revenue or ZUS figures feed month m's
// DRA: m, January to m (the current-year health bracket), and the whole year
// before in the previous-year mode, in a cz. II month (Mały ZUS Plus) and in
// April (the rozliczenie roczne)
func (l *Ledger) zusDRAFeeds(m Month, z ZUSMonth) []Month {
	var out []Month
	for x := NewMonth(m.Year(), time.January); !m.Before(x); x = x.Next() {
		out = append(out, x)
	}
	if z.HealthBracket.BasisYear != 0 || l.ZUSDRACz2Month(m) || m == NewMonth(m.Year(), time.April) {
		for x := NewMonth(m.Year()-1, time.January); x.Year() == m.Year()-1; x = x.Next() {
			out = append(out, x)
		}
	}
	return out
}

// ZUSDRABlockers returns why month m's DRA cannot be written yet: a DRA aga
// cannot compute, an undated wakacje składkowe record made before ZUS's
// decision (a pending RWS leaves the DRA ordinary), a sale whose PLN revenue
// in a month that feeds the DRA is missing, and the problems of those months
// (or of no month) whose kind touches the DRA, except those a korekta of m or
// of a later month clears
func (l *Ledger) ZUSDRABlockers(m Month) []string {
	z, probs := l.ExpectedZUS(m)
	var out []string
	if err := draUncomputable(z, probs); err != nil {
		out = append(out, err.Error())
	}
	if h, ok := l.ZUSHolidays[m.Year()]; ok && h.Month == m && !h.Confirmed() && !h.Pending() {
		out = append(out, i18n.Sprintf("wakacje składkowe %s were recorded before ZUS's decision; once ZUS has granted them, confirm them with the decision on chorobowe: aga books zus-holiday %s --sickness exempt or --sickness due", m, m))
	}
	feeds := l.zusDRAFeeds(m, z)
	for _, s := range l.Sales {
		for _, x := range feeds {
			if s.pitIncompleteIn(x) {
				out = append(out, i18n.Sprintf("invoice %s has no PLN revenue for %s yet: its NBP rate is missing", s.Invoice.Number, x))
			}
		}
	}
	months := map[string]bool{"": true}
	for _, x := range feeds {
		months[x.String()] = true
	}
	for _, p := range l.Problems {
		if touches, known := touchesZUSDRA[p.Kind]; (known && !touches) || !months[p.Period] {
			continue
		}
		if k, err := ParseMonth(p.KorektaOf); err == nil && !k.Before(m) {
			continue
		}
		out = append(out, ProblemText(p))
	}
	return unique(out)
}

// touchesVAT9M tells for every kind whether its problems can change the
// VAT-9M of their month, which then cannot be written. VAT-9M lists the
// imports of services of a month exempt all month and carries nothing from
// month to month: sales, payments of sales, refunds, the surplus chain, ZUS
// and PIT never change it. A missing rate counts for a purchase only, which
// VAT9MBlockers checks by itself. The VAT status kinds of vat9MFromTheirMonth
// count in every later month too: the way out of each can be a status record
// that takes the month off the exemption.
var touchesVAT9M = map[string]bool{
	KindInvalidInput:      true,
	KindUnknownInvoice:    true,
	KindMissingSettings:   true,
	KindBeforeStart:       true,
	KindStartAfterClosed:  true,
	KindFXConflict:        true,
	KindVATStatusInvalid:  true,
	KindVATStatusQuarter:  true,
	KindVATStatusMismatch: true,
	KindVATLimitExceeded:  true,

	KindDuplicateInvoice:       false,
	KindForeignSeller:          false,
	KindFXMissing:              false,
	KindFXNotStored:            false,
	KindFXStale:                false,
	KindFXSetByUserDiffers:     false,
	KindCashMarker:             false,
	KindExchangeRateNote:       false,
	KindVATInCurrencyNote:      false,
	KindOverpayment:            false,
	KindPaymentCurrency:        false,
	KindUnresolvedCorrection:   false,
	KindClosedVATChanged:       false,
	KindVATRefundExceeds:       false,
	KindVATRefundTerm:          false,
	KindNegativeRateRevenue:    false,
	KindMissingHealthMode:      false,
	KindHealthDeclared:         false,
	KindMissingHealthDeclared:  false,
	KindMissingParams:          false,
	KindMissingRevenue:         false,
	KindMissingZUSStatus:       false,
	KindZUSStatus:              false,
	KindInvalidZUSTransition:   false,
	KindZUSUnderpaid:           false,
	KindZUSHolidayNotAllowed:   false,
	KindClosedZUSChanged:       false,
	KindClosedPPEDeductions:    false,
	KindClosedPPECarry:         false,
	KindVATDeductionLost:       false,
	KindVATStatusCarry:         false,
	KindVATStatusPending:       false,
	KindVATRegistrationDiffers: false,
	KindVATStatusGTU12:         false,
	KindVATReturnArt91:         false,
	KindVAT9MByHand:            false,
	KindVATStatusSide:          false,
}

// vat9MFromTheirMonth are the kinds that block the VAT-9M of their own month
// and of every later one
var vat9MFromTheirMonth = map[string]bool{KindVATStatusInvalid: true, KindVATLimitExceeded: true, KindVATStatusMismatch: true}

// VAT9MBlockers returns why month m's VAT-9M cannot be written yet: an
// import taxed in m without its PLN amount, and the problems whose kind
// touches VAT-9M of m, of every month (no period) and, for the status kinds
// of vat9MFromTheirMonth, of every month before it, except those a korekta
// of m or of a later month clears
func (l *Ledger) VAT9MBlockers(m Month) []string {
	var out []string
	for _, p := range l.Purchases {
		for _, pt := range p.Portions {
			if pt.Period == m && pt.VAT == nil {
				out = append(out, i18n.Sprintf("purchase %s has no PLN amount yet: its NBP rate is missing", p.ID))
			}
		}
	}
	for _, p := range l.Problems {
		if touches, known := touchesVAT9M[p.Kind]; known && !touches {
			continue
		}
		in := p.Period == "" || p.Period == m.String()
		if pm, err := ParseMonth(p.Period); err == nil && vat9MFromTheirMonth[p.Kind] && pm.Before(m) {
			in = true
		}
		if !in {
			continue
		}
		if k, err := ParseMonth(p.KorektaOf); err == nil && !k.Before(m) {
			continue
		}
		out = append(out, ProblemText(p))
	}
	return unique(out)
}
