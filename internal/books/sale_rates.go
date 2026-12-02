package books

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/agnieszka-app/aga/internal/i18n"
)

// SchemaSaleRates is the schema name of a sale's ryczałt rates
const SchemaSaleRates = "sale-rates/v1"

// rate sources of a sale item
const (
	RateSourceDefault = "default"
	RateSourceInvoice = "invoice"
	RateSourceItem    = "item"
	rateSourceRule    = "rule:"
)

// RateSourceName is a rate source as shown to the user
func RateSourceName(source string) string {
	switch {
	case source == RateSourceDefault:
		return i18n.T("default")
	case source == RateSourceInvoice:
		return i18n.T("invoice")
	case source == RateSourceItem:
		return i18n.T("item")
	case strings.HasPrefix(source, rateSourceRule):
		return i18n.Sprintf("rule:%s", strings.TrimPrefix(source, rateSourceRule))
	}
	return source
}

// SaleRates is sale-rates/v1: the ryczałt rate of every item of a sale
// invoice and where it came from, written by books import and books set-rate.
// The invoice does not print the rate, so the books hold it.
type SaleRates struct {
	Schema  string     `json:"schema"`
	Invoice string     `json:"invoice"`
	Items   []ItemRate `json:"items"`
	// PITMethod overrides the year's PIT method for this invoice: accrual
	// for an invoice kasowy PIT excludes, or either for a boundary invoice
	PITMethod string `json:"pit_method,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

func (SaleRates) schemaName() string { return SchemaSaleRates }

// ItemRate is the rate of one invoice item, numbered from 1. Name, Quantity
// and NetPrice identify the item, so a rate never lands on another item after
// the invoice is replaced.
type ItemRate struct {
	Item     int      `json:"item"`
	Name     string   `json:"name"`
	Quantity Fraction `json:"quantity"`
	NetPrice Money    `json:"net_price"`
	Rate     Fraction `json:"rate"`
	Source   string   `json:"source"`
}

// SaleRatesPath returns the rate record path for number in year
func SaleRatesPath(year int, number string) string {
	return fmt.Sprintf("inputs/sales/%d/%s.rates.json", year, FileStem(number))
}

// pinned reports whether the rate was chosen for this invoice rather than
// taken from the settings
func (r ItemRate) pinned() bool { return r.Source == RateSourceInvoice || r.Source == RateSourceItem }

// matches reports whether r describes item
func (r ItemRate) matches(item InvoiceItem) bool {
	return r.Name == item.Name && r.Quantity.Equal(item.Quantity.Decimal) && r.NetPrice.Equal(item.NetPrice.Decimal)
}

// Validate checks the record on its own
func (s SaleRates) Validate() []Problem {
	p := problems{subject: i18n.M("rates of %s", s.Invoice)}
	if strings.TrimSpace(s.Invoice) == "" {
		p.add(KindInvalidInput, i18n.M("invoice is required"))
	}
	if len(s.Items) == 0 {
		p.add(KindInvalidInput, i18n.M("at least one item is required"))
	}
	for i, it := range s.Items {
		if it.Item != i+1 {
			p.add(KindInvalidInput, i18n.M("items must be numbered 1, 2, … in order; found %d at position %d", it.Item, i+1))
		}
		if !validRate(it.Rate) {
			p.add(KindInvalidInput, i18n.M("item %d: rate %s is not a supported ryczałt rate", it.Item, it.Rate))
		}
		switch {
		case it.Source == RateSourceDefault, it.Source == RateSourceInvoice, it.Source == RateSourceItem:
		case strings.HasPrefix(it.Source, rateSourceRule) && len(it.Source) > len(rateSourceRule):
		default:
			p.add(KindInvalidInput, i18n.M("item %d: source %q must be default, invoice, item or rule:<id>", it.Item, it.Source))
		}
	}
	if s.PITMethod != "" && s.PITMethod != PITAccrual && s.PITMethod != PITCash {
		p.add(KindInvalidInput, i18n.M("pit_method %q is not accrual or cash", s.PITMethod))
	}
	return p.list
}

// matchesInvoice reports whether the record describes exactly inv's items,
// in order
func (s SaleRates) matchesInvoice(inv SaleInvoice) bool {
	if s.Invoice != inv.Number || len(s.Items) != len(inv.Items) {
		return false
	}
	for i, it := range inv.Items {
		if !s.Items[i].matches(it) {
			return false
		}
	}
	return true
}

// RateChoice is what the person importing chose: a rate for the whole invoice
// and rates for single items (numbered from 1)
type RateChoice struct {
	Invoice *Fraction
	Items   map[int]Fraction
}

// IsZero reports whether nothing was chosen
func (c RateChoice) IsZero() bool { return c.Invoice == nil && len(c.Items) == 0 }

// ResolveRates gives every item of inv its rate: an item choice, else the
// invoice choice, else a pin kept from the previous record of the invoice
// (same item, not from the settings), else a matching settings rule, else the
// settings default
func ResolveRates(inv SaleInvoice, settings Settings, choice RateChoice, previous *SaleRates) (SaleRates, error) {
	for n := range choice.Items {
		if n < 1 || n > len(inv.Items) {
			return SaleRates{}, i18n.Errorf("invoice %s has no item %d (items are numbered 1 to %d)", inv.Number, n, len(inv.Items))
		}
	}
	used := map[int]bool{}
	kept := func(item InvoiceItem) (ItemRate, bool) {
		if previous == nil {
			return ItemRate{}, false
		}
		for i, r := range previous.Items {
			if !used[i] && r.pinned() && r.matches(item) {
				used[i] = true
				return r, true
			}
		}
		return ItemRate{}, false
	}

	out := SaleRates{Schema: SchemaSaleRates, Invoice: inv.Number}
	if previous != nil {
		// a replaced invoice keeps its PIT method
		out.PITMethod = previous.PITMethod
	}
	for i, item := range inv.Items {
		r := ItemRate{Item: i + 1, Name: item.Name, Quantity: item.Quantity, NetPrice: item.NetPrice}
		if rate, ok := choice.Items[i+1]; ok {
			r.Rate, r.Source = rate, RateSourceItem
		} else if choice.Invoice != nil {
			r.Rate, r.Source = *choice.Invoice, RateSourceInvoice
		} else if k, ok := kept(item); ok {
			r.Rate, r.Source = k.Rate, k.Source
		} else {
			rule, err := matchRules(settings.RateRules, item.Name)
			if err != nil {
				return SaleRates{}, i18n.Errorf("invoice %s: %w; give its rate with --item-rate %d=<rate> or --rate", inv.Number, err, i+1)
			}
			if rule != nil {
				r.Rate, r.Source = rule.Rate, rateSourceRule+rule.ID
			} else {
				r.Rate, r.Source = settings.RyczaltRate, RateSourceDefault
			}
		}
		out.Items = append(out.Items, r)
	}
	return out, nil
}

// itemRates returns the rate of every item of s. A sale imported before rate
// records existed follows the settings in an open month and keeps the rate its
// closed month was filed with, so changing the settings never changes a
// closed month.
func (l *Ledger) itemRates(s Sale) []ItemRate {
	if s.Rates != nil {
		return s.Rates.Items
	}
	rate := Fraction{}
	if l.Settings != nil {
		rate = l.Settings.RyczaltRate
	}
	if filed, ok := l.filedRate(s.Invoice.Number); ok {
		rate = filed
	}
	out := make([]ItemRate, len(s.Invoice.Items))
	for i, item := range s.Invoice.Items {
		out[i] = ItemRate{Item: i + 1, Name: item.Name, Quantity: item.Quantity, NetPrice: item.NetPrice, Rate: rate, Source: RateSourceDefault}
	}
	return out
}

// filedRate returns the rate a closed month filed a line of document with:
// its invoice row, an exchange difference or an adjustment. Only a document
// without a rate record asks, and such a document had one rate.
func (l *Ledger) filedRate(document string) (Fraction, bool) {
	for _, c := range l.Closed {
		for _, e := range c.Register {
			if e.invoice() == document && e.CorrectsPeriod == nil && e.Corrects == "" && !e.Rate.IsZero() {
				return e.Rate, true
			}
		}
	}
	return Fraction{}, false
}

// ItemRates returns the rate of every item of the sale invoice number, as the
// books apply it now
func (l *Ledger) ItemRates(number string) ([]ItemRate, bool) {
	for _, s := range l.Sales {
		if s.Invoice.Number == number {
			return l.itemRates(s), true
		}
	}
	return nil, false
}

// ParseItemRate parses an --item-rate value "N=R": item N (from 1) at R percent
func ParseItemRate(s string) (int, Fraction, error) {
	n, r, ok := strings.Cut(s, "=")
	item, err := strconv.Atoi(strings.TrimSpace(n))
	if !ok || err != nil || item < 1 {
		return 0, Fraction{}, i18n.Errorf("--item-rate %q: use N=RATE, with items numbered from 1, such as 2=8.5", s)
	}
	rate, err := ParseRatePercent(r)
	if err != nil {
		return 0, Fraction{}, err
	}
	return item, rate, nil
}
