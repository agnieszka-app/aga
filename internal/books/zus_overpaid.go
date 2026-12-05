package books

import (
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// HolidayOverpayment is what was paid for a wakacje składkowe month beyond
// what its DRA asks once the holiday counts, per fund, up to what the holiday
// took off. Filed is true when aga knows the DRA with the holiday went out;
// otherwise the figure is a preview of what its filing leaves.
type HolidayOverpayment struct {
	Month      Month
	Social     Money
	LabourFund Money
	Filed      bool
}

// Total is the overpayment over both funds
func (o HolidayOverpayment) Total() Money { return NewMoney(o.Social.Add(o.LabourFund.Decimal)) }

// HolidayOverpaid works out the overpayment of month m from the holiday's
// share, for a month whose year's record holds ZUS's grant (never the undated
// shape): per fund, min(max(paid − corrected, 0), exempt). paid is what the
// books record for m, always live; corrected and exempt come from a closed
// month's frozen ZUS block when it has the holiday, else from the live
// figures. It is computed and shown, never stored; ok is false when there is
// nothing to show.
func (l *Ledger) HolidayOverpaid(m Month) (HolidayOverpayment, bool) {
	h, ok := l.ZUSHolidays[m.Year()]
	if !ok || h.Month != m || !h.Confirmed() {
		return HolidayOverpayment{}, false
	}
	block, frozen := l.frozenHolidayBlock(m)
	if !frozen {
		live, _ := l.ExpectedZUS(m)
		block = live
	}
	if block.Holiday == nil {
		return HolidayOverpayment{}, false
	}
	paid := l.zusPaid(m)
	share := func(paid, corrected, exempt decimal.Decimal) Money {
		return NewMoney(decimal.Min(decimal.Max(paid.Sub(corrected), decimal.Zero), exempt))
	}
	o := HolidayOverpayment{
		Month:      m,
		Social:     share(paid.Social.Decimal, block.Expected.SocialTotal.Decimal, block.Holiday.Exempt.SocialTotal.Decimal),
		LabourFund: share(paid.LabourFund.Decimal, block.Expected.LabourFund.Decimal, block.Holiday.Exempt.LabourFund.Decimal),
		Filed:      frozen || l.holidayDRAFiled(m),
	}
	return o, o.Total().IsPositive()
}

// frozenHolidayBlock returns closed month m's frozen ZUS block when it has
// the holiday: the DRA filed, or amended, with it
func (l *Ledger) frozenHolidayBlock(m Month) (ZUSMonth, bool) {
	for _, c := range l.Closed {
		if c.Month == m && c.ZUS != nil && c.ZUS.Holiday != nil {
			return *c.ZUS, true
		}
	}
	return ZUSMonth{}, false
}

// holidayDRAFiled reports whether the newest DRA aga recorded as filed for m
// carries the holiday
func (l *Ledger) holidayDRAFiled(m Month) bool {
	r, ok := LastFiled(l.ZUSDRA[m], nil)
	return ok && r.DRA.Model.Holiday != nil
}

// Line says the overpayment in one line, for aga next
func (o HolidayOverpayment) Line() string {
	if o.Filed {
		return i18n.Sprintf("overpaid for %s: %s PLN (social %s, Fundusz Pracy %s) beyond what the holiday month's DRA asks",
			o.Month, o.Total().StringFixed(2), o.Social.StringFixed(2), o.LabourFund.StringFixed(2))
	}
	return i18n.Sprintf("overpaid for %s once the DRA with the holiday is filed (a preview): %s PLN (social %s, Fundusz Pracy %s) beyond what the holiday month's DRA asks",
		o.Month, o.Total().StringFixed(2), o.Social.StringFixed(2), o.LabourFund.StringFixed(2))
}

// Advice says what ZUS does with it and how the books follow
func (o HolidayOverpayment) Advice() string {
	return i18n.T("ZUS applies it to arrears and to the next contributions unless you ask for a refund (RZS-P in eZUS); your eZUS balance shows what it did (RD-3 lists it); a part ZUS settled for another month is recorded with aga books zus-paid --credit")
}
