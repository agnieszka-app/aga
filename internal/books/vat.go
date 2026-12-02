package books

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/nip"

	"github.com/shopspring/decimal"
)

// JPKRow is one sales row of JPK_V7M for an invoice portion taxed in a month.
// Services taxed in the buyer's country go into K_11; those listed in VAT-UE
// (np II), as art. 100 ust. 1 pkt 4 services, also into K_12, and an np I
// row has NP "I" and K_12 0. BuyerVATID is the buyer's Number, as
// NrKontrahenta takes it. A domestic sale's row
// (VATTreatment domestic) has its net and VAT per rate in K_15 to K_20, the
// buyer's NIP as BuyerVATID under PL, and no K_11; MarshalJSON writes each
// kind with its own fields.
type JPKRow struct {
	Invoice string `json:"invoice"`
	// Corrects is the invoice a correction invoice's row corrects
	Corrects   string `json:"corrects,omitempty"`
	KSeFNumber string `json:"ksef_number,omitempty"`
	// Marker is BFK for an invoice issued outside KSeF, before the first
	// invoice with a KSeF number
	Marker       string `json:"marker,omitempty"`
	BuyerCountry string `json:"buyer_country"`
	BuyerVATID   string `json:"buyer_vat_id"`
	BuyerName    string `json:"buyer_name"`
	IssueDate    Date   `json:"issue_date"`
	SaleDate     Date   `json:"sale_date"`
	TaxPoint     Date   `json:"tax_point"`
	Cause        string `json:"cause"`
	K11          Money  `json:"k_11"`
	K12          Money  `json:"k_12"`
	NP           string `json:"np,omitempty"`
	VATTreatment string `json:"vat_treatment,omitempty"`
	K15          Money  `json:"k_15,omitzero"`
	K16          Money  `json:"k_16,omitzero"`
	K17          Money  `json:"k_17,omitzero"`
	K18          Money  `json:"k_18,omitzero"`
	K19          Money  `json:"k_19,omitzero"`
	K20          Money  `json:"k_20,omitzero"`
}

// withKind gives an np row its K_12 and kind: np II's K_12 is its K_11, as
// art. 100 ust. 1 pkt 4 services; np I's is 0, and the row is marked np I
func (r JPKRow) withKind(kind string) JPKRow {
	if kind == NPI {
		r.NP, r.K12 = NPI, Money{}
		return r
	}
	r.K12 = r.K11
	return r
}

// NPKind is an np row's kind: np I as marked, np II otherwise (every row
// written before np I existed); empty for a domestic row
func (r JPKRow) NPKind() string {
	switch {
	case r.Domestic():
		return ""
	case r.NP == NPI:
		return NPI
	}
	return NPII
}

// VATCauseCorrection is the cause of a correction invoice's JPK_V7M row
const VATCauseCorrection = "correction"

// VATCausePayment is the cause of a domestic sale's portion taxed when paid:
// before completion (art. 19a ust. 8), or under the cash method
const VATCausePayment = "payment"

// VATCauseCap is the cause of a cash-method domestic sale's rest taxed on day
// 180, for a buyer that is not a czynny VAT payer (art. 21 ust. 1 pkt 2)
const VATCauseCap = "cap"

// advanceMessage refuses a real advance: a payment before its invoice was
// issued, in a month before its services end, which needed an advance
// invoice. Paid after the services ended it is no advance; paid in the month
// they end it needs no advance invoice (art. 106b ust. 1a)
func advanceMessage(paid, issued, end Date) i18n.Msg {
	return i18n.M("the payment of %s is before the invoice was issued on %s, in a month before its services end on %s: an advance, which needed an advance invoice; aga does not book advances yet (Not in phase 1), so the books keep the sale unpaid for this amount", paid, issued, end)
}

// Advance reports whether a payment of domestic sale inv on paid is a real
// advance, which the books refuse: before the invoice's issue date and in a
// month before its services end
func Advance(inv SaleInvoice, paid Date) bool {
	return inv.PolishBuyer() && paid.Before(inv.IssueDate) && paid.Month().Before(inv.ServicePeriod.To.Month())
}

// AdvanceError refuses a payment of domestic sale inv on paid that Advance
// reports, as books pay does
func AdvanceError(inv SaleInvoice, paid Date) error {
	return i18n.ErrorOf(advanceMessage(paid, inv.IssueDate, inv.ServicePeriod.To))
}

// rowInvoice is the invoice a filed row counts for: the corrected one for a
// correction invoice's row
func (r JPKRow) rowInvoice() string {
	if r.Corrects != "" {
		return r.Corrects
	}
	return r.Invoice
}

// VATUEService is one VAT-UE part E line: services to one buyer in a month
type VATUEService struct {
	Country string   `json:"country"`
	VATID   string   `json:"vat_id"`
	Amount  WholePLN `json:"amount"`
}

// PendingVAT is a portion of an invoice from this month or earlier that becomes
// taxable later. Services to EU businesses are taxable at completion, so the
// list is always empty; it stays for the period/v1 contract.
type PendingVAT struct {
	Invoice  string `json:"invoice"`
	Amount   Money  `json:"amount"`
	Currency string `json:"currency"`
	TaxPoint Date   `json:"tax_point"`
	Cause    string `json:"cause"`
}

// JPK_V7M fields of an import of services
const (
	FieldImportNonEU = "K_27" // from outside the EU (art. 28b), net; VAT in K_28
	FieldImportEU    = "K_29" // from the EU (art. 28b), net; VAT in K_30
)

// ImportRow is one sales-side row of JPK_V7M for a purchase portion taxed in
// a month: the VAT the buyer self-assesses on an import of services
type ImportRow struct {
	Purchase        string `json:"purchase"`
	Document        string `json:"document"`
	SupplierName    string `json:"supplier_name"`
	SupplierCountry string `json:"supplier_country"`
	// SupplierVATID is without its country prefix, as JPK wants it
	SupplierVATID string `json:"supplier_vat_id"`
	IssueDate     Date   `json:"issue_date"`
	ReceivedDate  Date   `json:"received_date"`
	TaxPoint      Date   `json:"tax_point"`
	Cause         string `json:"cause"`
	// KSeFMarker is BFK: a foreign supplier's invoice is issued outside KSeF.
	// Absent from snapshots closed before it existed, which read it as BFK.
	KSeFMarker string `json:"ksef_marker,omitempty"`
	// Field is K_27 (net, VAT in K_28) or K_29 (net, VAT in K_30)
	Field string `json:"field"`
	Net   Money  `json:"net"`
	VAT   Money  `json:"vat"`
}

// PurchaseRow is one purchase-side row of JPK_V7M: the deduction of an
// import of services' VAT in the same month (art. 86 ust. 10b pkt 3), or of a
// Polish invoice's VAT in its deduction month. A Polish supplier's NIP is its
// SupplierVATID, with country PL.
type PurchaseRow struct {
	Purchase        string `json:"purchase"`
	Document        string `json:"document"`
	SupplierName    string `json:"supplier_name"`
	SupplierCountry string `json:"supplier_country"`
	SupplierVATID   string `json:"supplier_vat_id"`
	IssueDate       Date   `json:"issue_date"`
	ReceivedDate    Date   `json:"received_date"`
	// SaleDate is a Polish invoice's delivery date
	SaleDate Date `json:"sale_date,omitzero"`
	// TaxPoint is when the right to deduct arose: the tax point of an import
	// of services, the receipt or payment of a Polish invoice
	TaxPoint Date `json:"tax_point"`
	// KSeFNumber, or KSeFMarker BFK for an invoice outside KSeF: a Polish one
	// without a number, or a foreign supplier's
	KSeFNumber string `json:"ksef_number,omitempty"`
	KSeFMarker string `json:"ksef_marker,omitempty"`
	// DocumentType is MK for an invoice of a supplier on the metoda kasowa
	DocumentType string `json:"document_type,omitempty"`
	K40          Money  `json:"k_40,omitzero"`
	K41          Money  `json:"k_41,omitzero"`
	K42          Money  `json:"k_42"`
	K43          Money  `json:"k_43"`
}

// DocumentCashMethod marks a purchase row of a supplier on the metoda kasowa
const DocumentCashMethod = "MK"

// VATMonth holds the JPK_V7M figures for a month. The purchase fields are
// left out of a month without purchases, and a zero total is left out.
type VATMonth struct {
	Rows         []JPKRow      `json:"rows"`
	ImportRows   []ImportRow   `json:"import_rows,omitzero"`
	PurchaseRows []PurchaseRow `json:"purchase_rows,omitzero"`
	P11          WholePLN      `json:"p_11"`
	P12          WholePLN      `json:"p_12"`
	// P15 to P20 are the domestic sales' net and VAT at 5%, 8% and 23%
	P15 WholePLN `json:"p_15,omitzero"`
	P16 WholePLN `json:"p_16,omitzero"`
	P17 WholePLN `json:"p_17,omitzero"`
	P18 WholePLN `json:"p_18,omitzero"`
	P19 WholePLN `json:"p_19,omitzero"`
	P20 WholePLN `json:"p_20,omitzero"`
	P27 WholePLN `json:"p_27,omitzero"`
	P28 WholePLN `json:"p_28,omitzero"`
	P29 WholePLN `json:"p_29,omitzero"`
	P30 WholePLN `json:"p_30,omitzero"`
	P40 WholePLN `json:"p_40,omitzero"`
	P41 WholePLN `json:"p_41,omitzero"`
	P42 WholePLN `json:"p_42,omitzero"`
	P43 WholePLN `json:"p_43,omitzero"`
	// P38 is the output VAT: P_16 + P_18 + P_20 + P_28 + P_30 (services to EU
	// businesses add none)
	P38 WholePLN `json:"p_38,omitzero"`
	// P39 is the surplus carried from the previous month (its P_62)
	P39 WholePLN `json:"p_39,omitzero"`
	// P48 is the input VAT: P_39 + P_41 + P_43
	P48 WholePLN `json:"p_48,omitzero"`
	// P51 is the VAT to pay, max(0, P_38 - P_48)
	P51 WholePLN `json:"p_51,omitzero"`
	// P53 is the surplus, max(0, P_48 - P_38)
	P53 WholePLN `json:"p_53,omitzero"`
	// P54 is the part of the surplus to be refunded, and RefundDays its term
	// (40 for P_560 from February 2026, 60 for P_57 before it, 180 for P_58)
	P54        WholePLN `json:"p_54,omitzero"`
	RefundDays int      `json:"refund_days,omitzero"`
	// P62 is the surplus carried to the next month, P_53 - P_54
	P62 WholePLN `json:"p_62,omitzero"`
	// VATDue is the VAT to pay, the same as P_51 and present also without
	// purchases
	VATDue WholePLN `json:"vat_due"`
	// LegacySurplus is read only from snapshots closed before P_62 existed,
	// where it held the surplus; aga never writes it
	LegacySurplus WholePLN     `json:"vat_surplus,omitzero"`
	Pending       []PendingVAT `json:"pending"`
	Due           Date         `json:"due"`
	// Filing is quarterly in a month filed quarterly (JPK_V7K); absent in a
	// month filed monthly, as in every month before it existed
	Filing string `json:"filing,omitempty"`
	// Carry is, in a quarterly month 1 or 2, the surplus the month passes on
	// to the quarter's declaration: the P_62 of the declaration before it,
	// unchanged, since such a month has no declaration of its own
	Carry WholePLN `json:"carry,omitzero"`
	// Quarter is the quarter a quarterly month 3's declaration covers; its
	// P_ fields are the quarter's
	Quarter *Period `json:"quarter,omitempty"`
	// Exempt marks a month with no day of Polish VAT, exempt under art. 113
	// all month: no JPK_V7M, its fields zero
	Exempt bool `json:"exempt,omitempty"`
}

// LedgerOnly reports a quarterly month 1 or 2: a ledger file and no
// declaration, so no P_ fields and no VAT to pay
func (v VATMonth) LedgerOnly() bool { return v.Filing == VATFilingQuarterly && v.Quarter == nil }

// CarriedOut returns the surplus a month carries to the next: from P_62; in
// a quarterly month 1 or 2, which has no declaration, the carry it passes
// on; in a snapshot closed before P_62 existed, from vat_surplus
func (v VATMonth) CarriedOut() WholePLN {
	if v.LedgerOnly() {
		return v.Carry
	}
	if v.P62.IsZero() && !v.LegacySurplus.IsZero() {
		return v.LegacySurplus
	}
	return v.P62
}

// vatLedgerMonth is the JSON of a quarterly month 1 or 2: the ledger rows,
// the filing and the carry, without the declaration's fields
type vatLedgerMonth struct {
	Rows         []JPKRow      `json:"rows"`
	ImportRows   []ImportRow   `json:"import_rows,omitzero"`
	PurchaseRows []PurchaseRow `json:"purchase_rows,omitzero"`
	Pending      []PendingVAT  `json:"pending"`
	Due          Date          `json:"due"`
	Filing       string        `json:"filing"`
	Carry        WholePLN      `json:"carry"`
}

// MarshalJSON writes a quarterly month 1 or 2 without the declaration's
// fields, and every other month as it always was
func (v VATMonth) MarshalJSON() ([]byte, error) {
	type plain VATMonth
	if !v.LedgerOnly() {
		return json.Marshal(plain(v))
	}
	return json.Marshal(vatLedgerMonth{Rows: v.Rows, ImportRows: v.ImportRows, PurchaseRows: v.PurchaseRows,
		Pending: v.Pending, Due: v.Due, Filing: v.Filing, Carry: v.Carry})
}

// ledgerOnly makes v a quarterly month 1 or 2 carrying carry: its rows stay,
// the declaration's figures go
func (v *VATMonth) ledgerOnly(carry WholePLN) {
	*v = VATMonth{Rows: v.Rows, ImportRows: v.ImportRows, PurchaseRows: v.PurchaseRows,
		Pending: v.Pending, Due: v.Due, Filing: VATFilingQuarterly, Carry: carry}
}

// VATUEMonth holds the VAT-UE part E figures for a month
type VATUEMonth struct {
	Services []VATUEService `json:"services"`
	Due      Date           `json:"due"`
}

// VAT returns the JPK_V7M and VAT-UE figures for month m. Portions without a
// PLN amount (no rate yet) are left out; replay already reported them. A
// quarterly month 1 or 2 has its rows only; a quarterly month 3 declares
// the quarter: its P_ fields are the three months' rows, rounded once.
// VAT-UE stays the month's.
func (l *Ledger) VAT(m Month) (VATMonth, VATUEMonth) {
	vat := VATMonth{Pending: l.pendingIn(m), Due: m.Next().Day(25)}
	ue := VATUEMonth{Services: []VATUEService{}, Due: m.Next().Day(25)}
	rows, total, perBuyer := l.salesRows(m)
	vat.Rows = rows
	sums := l.purchaseRows(m, &vat)
	sums.k11 = total
	sums.addRows(rows)
	for key, amount := range perBuyer {
		country, id, _ := strings.Cut(key, "\x00")
		ue.Services = append(ue.Services, VATUEService{Country: country, VATID: id, Amount: NewWholePLN(amount)})
	}
	sort.Slice(ue.Services, func(i, j int) bool {
		a, b := ue.Services[i], ue.Services[j]
		return fmt.Sprint(a.Country, a.VATID) < fmt.Sprint(b.Country, b.VATID)
	})

	if l.AllExempt(m) {
		// exempt under art. 113 all month: no JPK_V7M (art. 99 ust. 7, art.
		// 109 ust. 3), so no declaration and no link in the chain
		vat.Exempt = true
		vat.VATDue = NewWholePLN(decimal.Zero)
		return vat, ue
	}
	if l.ledgerOnly(m) {
		vat.ledgerOnly(NewWholePLN(l.chain[m].P39))
		return vat, ue
	}
	quarter := l.Settings != nil && l.Settings.Quarterly(m)
	if quarter {
		sums = l.declarationSums(m)
	}
	vat.P11 = NewWholePLN(sums.k11)
	vat.P12 = NewWholePLN(sums.k12)
	vat.setDomesticFields(sums.dom)
	vat.setPurchaseFields(sums)
	l.applyChain(m, &vat, sums.declares())
	if quarter {
		vat.Filing, vat.Quarter = VATFilingQuarterly, &Period{From: m.QuarterStart().FirstDay(), To: m.LastDay()}
	}
	return vat, ue
}

// vatSums are the totals a declaration rounds to whole PLN once: a month's,
// or in a quarterly month 3 the quarter's three months'
type vatSums struct {
	// k12 is the np II rows' K_12; np I is in k11 only
	k11, k12, k27, k28, k29, k30, k40, k41, k42, k43 decimal.Decimal
	// dom is the domestic sales' K_15 to K_20
	dom DomesticVAT
	// purchases is whether any import or purchase row is behind them,
	// domestic whether any domestic sale row is
	purchases, domestic bool
}

func (a vatSums) add(b vatSums) vatSums {
	return vatSums{
		k11: a.k11.Add(b.k11), k12: a.k12.Add(b.k12), k27: a.k27.Add(b.k27), k28: a.k28.Add(b.k28), k29: a.k29.Add(b.k29), k30: a.k30.Add(b.k30),
		k40: a.k40.Add(b.k40), k41: a.k41.Add(b.k41), k42: a.k42.Add(b.k42), k43: a.k43.Add(b.k43),
		dom: a.dom.add(b.dom), purchases: a.purchases || b.purchases, domestic: a.domestic || b.domestic,
	}
}

// addRows adds the np rows' K_12 and the domestic sale rows' K_15 to K_20
func (a *vatSums) addRows(rows []JPKRow) {
	for _, r := range rows {
		if r.Domestic() {
			a.dom, a.domestic = a.dom.add(r.domestic()), true
			continue
		}
		a.k12 = a.k12.Add(r.K12.Decimal)
	}
}

// declares reports sums behind a declaration with more than P_11: output
// VAT of domestic sales, imports or deductions
func (a vatSums) declares() bool { return a.purchases || a.domestic }

// output is the declaration's output VAT in whole PLN, each field rounded:
// P_16 + P_18 + P_20 + P_28 + P_30
func (a vatSums) output() decimal.Decimal {
	out := NewWholePLN(a.k28).Add(NewWholePLN(a.k30).Decimal)
	for _, i := range []int{1, 3, 5} {
		out = out.Add(NewWholePLN(a.dom[i]).Decimal)
	}
	return out
}

// setDomesticFields fills P_15 to P_20 from the domestic sales' totals
func (v *VATMonth) setDomesticFields(d DomesticVAT) {
	v.P15, v.P16, v.P17, v.P18, v.P19, v.P20 = NewWholePLN(d[0]), NewWholePLN(d[1]), NewWholePLN(d[2]), NewWholePLN(d[3]), NewWholePLN(d[4]), NewWholePLN(d[5])
}

// monthSums returns month m's own totals
func (l *Ledger) monthSums(m Month) vatSums {
	rows, total, _ := l.salesRows(m)
	var v VATMonth
	s := l.purchaseRows(m, &v)
	s.k11 = total
	s.addRows(rows)
	return s
}

// declarationSums returns the totals month m's declaration rounds: the
// month's own, or in a quarter's third month filed quarterly the quarter's,
// summed in groszy before rounding, never the sum of three rounded months
func (l *Ledger) declarationSums(m Month) vatSums {
	if l.Settings == nil || !l.Settings.Quarterly(m) || !m.IsQuarterEnd() {
		return l.monthSums(m)
	}
	var s vatSums
	for q := m.QuarterStart(); !m.Before(q); q = q.Next() {
		s = s.add(l.monthSums(q))
	}
	return s
}

// salesRows returns the JPK_V7M sales rows of month m's own invoices and
// their corrections, their K_11 total, and the VAT-UE amount per buyer
func (l *Ledger) salesRows(m Month) ([]JPKRow, decimal.Decimal, map[string]decimal.Decimal) {
	rows := []JPKRow{}
	total := decimal.Zero
	perBuyer := map[string]decimal.Decimal{}

	for _, s := range l.Sales {
		inv := s.Invoice
		// a sale cancelled in m keeps its JPK_V7M rows, and VAT-UE leaves it out
		cancelled := cancelledIn(s, m)
		if inv.PolishBuyer() {
			for _, p := range s.VAT {
				if p.Period == m && p.PLN != nil {
					row := JPKRow{
						Invoice:      inv.Number,
						KSeFNumber:   s.KSeFNumber,
						Marker:       l.jpkMarker(s),
						BuyerCountry: inv.Buyer.Country,
						BuyerVATID:   inv.Buyer.NIP,
						BuyerName:    inv.Buyer.Name,
						IssueDate:    inv.IssueDate,
						SaleDate:     s.RevenueDate(),
						TaxPoint:     p.TaxPoint,
						Cause:        p.Cause,
						VATTreatment: VATDomestic,
					}
					row.setDomestic(domesticOf(p.Rates))
					rows = append(rows, row)
				}
			}
			for _, b := range s.Corrections {
				p := b.VAT
				if p == nil || p.Period != m || p.PLN == nil || len(p.Rates) == 0 {
					continue
				}
				c := b.Correction
				row := JPKRow{
					Invoice:      c.Number,
					Corrects:     inv.Number,
					KSeFNumber:   c.KSeFNumber,
					BuyerCountry: inv.Buyer.Country,
					BuyerVATID:   inv.Buyer.NIP,
					BuyerName:    inv.Buyer.Name,
					IssueDate:    c.IssueDate,
					SaleDate:     s.RevenueDate(),
					TaxPoint:     p.Date,
					Cause:        VATCauseCorrection,
					VATTreatment: VATDomestic,
				}
				row.setDomestic(domesticOf(p.Rates))
				rows = append(rows, row)
			}
			// a domestic sale is never in VAT-UE
			continue
		}
		// np II goes to K_12 and VAT-UE as well, np I to K_11 only
		kind, number := inv.NPKind(), inv.Buyer.Number()
		ue := !cancelled && kind == NPII
		for _, p := range s.VAT {
			if p.Period == m && p.PLN != nil {
				// VAT-UE lists the whole month whatever the status; JPK_V7M
				// starts with the day the exemption ends (art. 109 ust. 3)
				if ue {
					key := inv.Buyer.Country + "\x00" + number
					perBuyer[key] = perBuyer[key].Add(p.PLN.Decimal)
				}
				if l.StatusOn(p.TaxPoint).Exempt {
					continue
				}
				rows = append(rows, JPKRow{
					Invoice:      inv.Number,
					KSeFNumber:   s.KSeFNumber,
					Marker:       l.jpkMarker(s),
					BuyerCountry: inv.Buyer.Country,
					BuyerVATID:   number,
					BuyerName:    inv.Buyer.Name,
					IssueDate:    inv.IssueDate,
					SaleDate:     s.RevenueDate(),
					TaxPoint:     p.TaxPoint,
					Cause:        p.Cause,
					K11:          *p.PLN,
				}.withKind(kind))
				total = total.Add(p.PLN.Decimal)
			}
		}
		for _, b := range s.Corrections {
			p := b.VAT
			if p == nil || p.Period != m || p.PLN == nil {
				continue
			}
			if ue {
				key := inv.Buyer.Country + "\x00" + number
				perBuyer[key] = perBuyer[key].Add(p.PLN.Decimal)
			}
			if l.StatusOn(p.Date).Exempt {
				continue
			}
			c := b.Correction
			rows = append(rows, JPKRow{
				Invoice:      c.Number,
				Corrects:     inv.Number,
				KSeFNumber:   c.KSeFNumber,
				BuyerCountry: inv.Buyer.Country,
				BuyerVATID:   number,
				BuyerName:    inv.Buyer.Name,
				IssueDate:    c.IssueDate,
				SaleDate:     s.RevenueDate(),
				TaxPoint:     p.Date,
				Cause:        VATCauseCorrection,
				K11:          *p.PLN,
			}.withKind(kind))
			total = total.Add(p.PLN.Decimal)
		}
	}

	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.Invoice != b.Invoice {
			return a.Invoice < b.Invoice
		}
		return a.TaxPoint.Before(b.TaxPoint)
	})
	return rows, total, perBuyer
}

// cancelledIn reports a sale cancelled in m: its VAT portion is in m, and its
// only other contributions to m are mistake corrections that bring its
// amount, in the invoice currency, to exactly zero. Such an invoice should
// never have been issued, so VAT-UE leaves it out of its buyer's total. Any
// other contribution counts, even when a buyer's total nets to zero.
func cancelledIn(s Sale, m Month) bool {
	total, in := decimal.Zero, false
	for _, p := range s.VAT {
		if p.Period == m {
			total, in = total.Add(p.Amount.Decimal), true
		}
	}
	if !in {
		return false
	}
	for _, b := range s.Corrections {
		if b.VAT == nil || b.VAT.Period != m {
			continue
		}
		if b.Correction.Cause != CauseMistake {
			return false
		}
		total = total.Add(b.VAT.Amount.Decimal)
	}
	return total.IsZero()
}

// purchaseRows adds month m's import and purchase rows to vat and returns
// their totals
func (l *Ledger) purchaseRows(m Month, vat *VATMonth) vatSums {
	var k27, k28, k29, k30, k42, k43 decimal.Decimal
	// a month exempt all month has no JPK_V7M: its imports are VAT-9M's
	// (VAT9M), its deductions lost
	exemptMonth := l.AllExempt(m)
	for _, p := range l.Purchases {
		inv := p.Invoice
		vatID := strings.TrimPrefix(inv.Supplier.VATID, euCountries[inv.Supplier.Country])
		for _, pt := range p.Portions {
			if pt.Period != m || pt.VAT == nil || exemptMonth {
				continue
			}
			field := FieldImportNonEU
			if inv.FromEU() {
				field = FieldImportEU
				k29, k30 = k29.Add(pt.NetPLN.Decimal), k30.Add(pt.VAT.Decimal)
			} else {
				k27, k28 = k27.Add(pt.NetPLN.Decimal), k28.Add(pt.VAT.Decimal)
			}
			vat.ImportRows = append(vat.ImportRows, ImportRow{
				Purchase: p.ID, Document: inv.Number,
				SupplierName: inv.Supplier.Name, SupplierCountry: inv.Supplier.Country, SupplierVATID: vatID,
				IssueDate: inv.IssueDate, ReceivedDate: inv.Received(), TaxPoint: pt.TaxPoint, Cause: pt.Cause,
				KSeFMarker: MarkerOutsideKSeF, Field: field, Net: *pt.NetPLN, VAT: *pt.VAT,
			})
			if !inv.IsDeductible() || l.StatusOn(pt.TaxPoint).Exempt {
				// no deduction on a day of the exemption (vat_deduction_lost)
				continue
			}
			k42, k43 = k42.Add(pt.NetPLN.Decimal), k43.Add(pt.VAT.Decimal)
			vat.PurchaseRows = append(vat.PurchaseRows, PurchaseRow{
				Purchase: p.ID, Document: inv.Number,
				SupplierName: inv.Supplier.Name, SupplierCountry: inv.Supplier.Country, SupplierVATID: vatID,
				IssueDate: inv.IssueDate, ReceivedDate: inv.Received(), TaxPoint: pt.TaxPoint,
				KSeFMarker: MarkerOutsideKSeF, K42: *pt.NetPLN, K43: *pt.VAT,
			})
		}
	}

	var k40, k41 decimal.Decimal
	for _, d := range l.DomesticPurchases {
		inv := d.Invoice
		supplier, _ := nip.Validate(inv.Supplier.NIP)
		for _, pt := range d.Portions {
			if pt.Period != m || exemptMonth || l.deductionLost(inv, pt.Date) {
				continue
			}
			row := PurchaseRow{
				Purchase: d.ID, Document: inv.Number,
				SupplierName: inv.Supplier.Name, SupplierCountry: "PL", SupplierVATID: supplier,
				IssueDate: inv.IssueDate, ReceivedDate: inv.Received(), SaleDate: inv.Sale(), TaxPoint: pt.Date,
				KSeFNumber: inv.KSeFNumber,
				K40:        pt.K40, K41: pt.K41, K42: pt.K42, K43: pt.K43,
			}
			if inv.KSeFNumber == "" {
				row.KSeFMarker = MarkerOutsideKSeF
			}
			if inv.CashMethod {
				row.DocumentType = DocumentCashMethod
			}
			vat.PurchaseRows = append(vat.PurchaseRows, row)
			k40, k41 = k40.Add(pt.K40.Decimal), k41.Add(pt.K41.Decimal)
			k42, k43 = k42.Add(pt.K42.Decimal), k43.Add(pt.K43.Decimal)
		}
	}

	return vatSums{k27: k27, k28: k28, k29: k29, k30: k30, k40: k40, k41: k41, k42: k42, k43: k43,
		purchases: len(vat.ImportRows) > 0 || len(vat.PurchaseRows) > 0}
}

// setPurchaseFields sets the declaration's purchase fields from s, rounded
// once: none when no import or purchase row is behind them
func (v *VATMonth) setPurchaseFields(s vatSums) {
	v.VATDue = NewWholePLN(decimal.Zero)
	if !s.purchases {
		return
	}
	v.P27, v.P28 = NewWholePLN(s.k27), NewWholePLN(s.k28)
	v.P29, v.P30 = NewWholePLN(s.k29), NewWholePLN(s.k30)
	v.P40, v.P41 = NewWholePLN(s.k40), NewWholePLN(s.k41)
	v.P42, v.P43 = NewWholePLN(s.k42), NewWholePLN(s.k43)
}

// MarkerOutsideKSeF marks a JPK_V7M sales row of an invoice issued outside KSeF
const MarkerOutsideKSeF = "BFK"

// KSeFFrom returns when the taxpayer started issuing invoices in KSeF: the
// issue date of the earliest invoice with a KSeF number. ok is false while no
// invoice has one.
func (l *Ledger) KSeFFrom() (Date, bool) {
	var from Date
	for _, s := range l.Sales {
		if s.KSeFNumber != "" && (from.IsZero() || s.Invoice.IssueDate.Before(from)) {
			from = s.Invoice.IssueDate
		}
	}
	return from, !from.IsZero()
}

// requiresKSeF reports whether an invoice must have a KSeF number: those
// issued on or after the first invoice that has one
func (l *Ledger) requiresKSeF(s Sale) bool {
	from, ok := l.KSeFFrom()
	return ok && !s.Invoice.IssueDate.Before(from)
}

// jpkMarker returns BFK for an invoice issued before KSeF use began
func (l *Ledger) jpkMarker(s Sale) string {
	if s.KSeFNumber == "" && !l.requiresKSeF(s) {
		return MarkerOutsideKSeF
	}
	return ""
}
