package fa3

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"strconv"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/nip"

	"github.com/shopspring/decimal"
)

// Kind is the RodzajFaktury of an FA(3) document: VAT for an invoice, KOR for
// a correction invoice; empty when the XML does not say
func Kind(data []byte) string {
	var f struct {
		Fa struct {
			RodzajFaktury string `xml:"RodzajFaktury"`
		} `xml:"Fa"`
	}
	if err := xml.Unmarshal(data, &f); err != nil {
		return ""
	}
	return token(f.Fa.RodzajFaktury)
}

// IsCorrectionXML reports whether data is a correction invoice
func IsCorrectionXML(data []byte) bool { return Kind(data) == correctionType }

// CorrectionRow is a changed item of a correction: the row before and the row
// after
type CorrectionRow struct {
	Before books.InvoiceItem
	After  books.InvoiceItem
}

// ParsedCorrection is a correction invoice as its FA(3) XML says it: the
// state after the correction, why, of which invoice, and the changed items
type ParsedCorrection struct {
	Number        string
	IssueDate     books.Date
	ServicePeriod books.Period
	Currency      string
	// ExchangeRate is the rate a correction of a Polish invoice in another
	// currency converts its VAT at, the corrected invoice's
	ExchangeRate   *books.Rate
	Seller         Seller
	Buyer          Buyer
	BuyerBefore    *Buyer
	CashAccounting *bool
	Cause          string
	Reason         string
	Corrects       Corrected
	Rows           []CorrectionRow
	Difference     books.Money
	// TypKorekty is as printed: on a domestic correction it gives the VAT
	// month by the class of the correction, not its cause, which is the
	// draft's; VATDelta and GrossDifference are a domestic correction's
	// P_13_x/P_14_x and P_15
	TypKorekty      string
	VATDelta        []books.RateVAT
	GrossDifference books.Money
	// Payment is set when the correction raises the amount due
	Payment *Payment
	Source  books.Source
}

// ParseCorrection reads a correction invoice aga wrote: exactly the
// elements Build writes for one (see doc.go). Anything else fails, naming
// why, as Parse does for an invoice
func ParseCorrection(data []byte, file string) (ParsedCorrection, error) {
	unknown, err := scan(data, correctionPaths, true)
	if err != nil {
		return ParsedCorrection{}, err
	}
	if len(unknown) > 0 {
		return ParsedCorrection{}, i18n.Errorf("the FA(3) XML has elements aga does not read:\n  %s", strings.Join(unknown, "\n  "))
	}
	f, err := decodeSubset(data)
	if err != nil {
		return ParsedCorrection{}, err
	}
	r := &reader{}
	c := r.correction(f)
	if len(r.problems) > 0 {
		return ParsedCorrection{}, i18n.Errorf("the FA(3) XML is not a correction aga reads:\n  %s", strings.Join(r.problems, "\n  "))
	}
	sum := sha256.Sum256(data)
	c.Source = books.Source{File: file, SHA256: hex.EncodeToString(sum[:])}
	return c, nil
}

// causes by TypKorekty
var causeOfType = map[string]string{"1": books.CauseMistake, "2": books.CauseLater}

func (r *reader) correction(f rFaktura) ParsedCorrection {
	var c ParsedCorrection
	r.header(f.Naglowek)
	c.Seller = r.sellerOf(f.Podmiot1)
	c.Buyer = r.buyerOf(f.Podmiot2)
	r.kindOf(c.Buyer.NIP, c.Buyer.VATID)

	fa, ok := first(r, "Faktura/Fa", f.Fa)
	if !ok {
		return c
	}
	c.Currency = r.currency(fa.KodWaluty)
	c.IssueDate = r.date("Fa/P_1", fa.P1)
	c.Number = r.text("Fa/P_2", fa.P2)
	if okres, ok := first(r, "Fa/OkresFa", fa.OkresFa); ok {
		c.ServicePeriod = books.Period{From: r.date("Fa/OkresFa/P_6_Od", okres.Od), To: r.date("Fa/OkresFa/P_6_Do", okres.Do)}
	}
	r.annotations(fa.Adnotacje)
	if a, ok := first(r, "Fa/Adnotacje", fa.Adnotacje); ok {
		c.CashAccounting = r.cashAccounting(a.P16)
	}
	r.fixed("Fa/RodzajFaktury", fa.RodzajFaktury, correctionType)
	c.Reason = r.text("Fa/PrzyczynaKorekty", fa.PrzyczynaKorekty)
	if t := r.optional("Fa/TypKorekty", fa.TypKorekty); t != "" {
		c.TypKorekty = t
		cause := causeOfType[t]
		if cause == "" {
			r.fail(i18n.M("Fa/TypKorekty is %q, aga reads only 1 or 2", t))
		}
		if !r.domestic {
			c.Cause = cause
		}
	}
	if k, ok := first(r, "Fa/DaneFaKorygowanej", fa.DaneFaKorygowanej); ok {
		c.Corrects.IssueDate = r.date("Fa/DaneFaKorygowanej/DataWystFaKorygowanej", k.DataWyst)
		c.Corrects.Number = r.text("Fa/DaneFaKorygowanej/NrFaKorygowanej", k.Nr)
		r.fixed("Fa/DaneFaKorygowanej/NrKSeF", k.NrKSeF, strconv.Itoa(yes))
		c.Corrects.KSeFNumber = r.text("Fa/DaneFaKorygowanej/NrKSeFFaKorygowanej", k.NrKSeFFaKo)
	}
	if len(fa.Podmiot2K) > 0 && r.count("Fa/Podmiot2K", len(fa.Podmiot2K), 0, 1) {
		p := fa.Podmiot2K[0]
		b := r.party("Fa/Podmiot2K", p.DaneIdentyfikacyjne, p.Adres)
		if b.VATID != c.Buyer.VATID || b.NIP != c.Buyer.NIP || b.TaxID != c.Buyer.TaxID || b.Country != c.Buyer.Country {
			r.fail(i18n.M("Fa/Podmiot2K names %s, Podmiot2 %s: a correction cannot change it", b.Identifier(), c.Buyer.Identifier()))
		}
		c.BuyerBefore = &b
	}

	c.Rows = r.correctionRows(fa.FaWiersz)
	diff, amounts := decimal.Zero, false
	for _, row := range c.Rows {
		before, after := LineAmount(row.Before), LineAmount(row.After)
		diff = diff.Add(after).Sub(before)
		amounts = amounts || !before.Equal(after) || row.Before.VATRate != row.After.VATRate
	}
	total := diff
	foreign := r.domestic && c.Currency != "PLN"
	c.ExchangeRate = r.lineRate(fa.FaWiersz, foreign)
	if r.domestic {
		c.VATDelta, c.GrossDifference = r.correctionDelta(fa, diff, foreign)
	} else {
		var path string
		path, total = r.npNet(fa)
		due := r.money("Fa/P_15", fa.P15)
		if !total.Equal(diff) {
			r.fail(i18n.M("%s %s is not the difference of the rows %s", path, total.StringFixed(2), diff.StringFixed(2)))
		}
		if !due.Equal(total) {
			r.fail(i18n.M("Fa/P_15 %s differs from %s %s", due.StringFixed(2), path, total.StringFixed(2)))
		}
		c.GrossDifference = books.NewMoney(total)
	}
	c.Difference = books.NewMoney(total)
	switch {
	case amounts && c.TypKorekty == "" && !r.domestic:
		r.fail(i18n.M("Fa/TypKorekty is missing on a change of amounts"))
	case !amounts && c.TypKorekty != "":
		r.fail(i18n.M("Fa/TypKorekty is given on a correction that changes no amount"))
	}
	total = c.GrossDifference.Decimal
	if len(c.Rows) == 0 && c.BuyerBefore == nil {
		r.fail(i18n.M("the correction changes nothing: no rows and no Fa/Podmiot2K"))
	}

	switch {
	case len(fa.Platnosc) > 0 && !total.IsPositive():
		r.fail(i18n.M("Fa/Platnosc on a correction that does not raise the amount due"))
	case total.IsPositive():
		if p, ok := first(r, "Fa/Platnosc", fa.Platnosc); ok {
			c.Payment = r.payment(p, foreign)
		}
	}
	return c
}

// correctionDelta reads a domestic correction's P_13_x/P_14_x, the change
// of each rate's net and VAT, and P_15, the change of the gross: the nets
// must add up to the rows' difference net, and P_15 to the nets and VATs;
// the VAT of each rate is the draft's to check, as it depends on the whole
// invoice
func (r *reader) correctionDelta(fa rFa, net decimal.Decimal, foreign bool) ([]books.RateVAT, books.Money) {
	if len(fa.P13_9) > 0 {
		r.fail(i18n.M("Fa/P_13_9 is on an invoice to a Polish buyer, whose net is per rate (P_13_1 to P_13_3)"))
	}
	if len(fa.P13_8) > 0 {
		r.fail(i18n.M("Fa/P_13_8 is on an invoice to a Polish buyer, whose net is per rate (P_13_1 to P_13_3)"))
	}
	pairs := map[string][3][]string{"23": {fa.P13_1, fa.P14_1, fa.P14_1W}, "8": {fa.P13_2, fa.P14_2, fa.P14_2W}, "5": {fa.P13_3, fa.P14_3, fa.P14_3W}}
	suffix := map[string]string{"23": "1", "8": "2", "5": "3"}
	var out []books.RateVAT
	nets, sum := decimal.Zero, decimal.Zero
	for _, rate := range books.SaleVATRates {
		pair := pairs[rate]
		if len(pair[0]) == 0 && len(pair[1]) == 0 {
			continue
		}
		n := r.money("Fa/P_13_"+suffix[rate], pair[0])
		v := r.money("Fa/P_14_"+suffix[rate], pair[1])
		entry := books.RateVAT{Rate: rate, Net: books.NewMoney(n), VAT: books.NewMoney(v)}
		switch {
		case foreign:
			pln := books.NewMoney(r.money("Fa/P_14_"+suffix[rate]+"W", pair[2]))
			entry.VATPLN = &pln
		case len(pair[2]) > 0:
			r.fail(i18n.M("Fa/P_14_%sW is on a correction in PLN, whose VAT is in PLN already", suffix[rate]))
		}
		out = append(out, entry)
		nets, sum = nets.Add(n), sum.Add(n).Add(v)
	}
	if !nets.Equal(net) {
		r.fail(i18n.M("Fa/P_13_x add up to %s, the rows' difference is %s", nets.StringFixed(2), net.StringFixed(2)))
	}
	due := r.money("Fa/P_15", fa.P15)
	if !due.Equal(sum) {
		r.fail(i18n.M("Fa/P_15 %s is not the difference of the nets and the VAT %s", due.StringFixed(2), sum.StringFixed(2)))
	}
	return out, books.NewMoney(due)
}

// correctionRows reads the rows of a correction: pairs of a row before
// (StanPrzed 1) and the row after it
func (r *reader) correctionRows(rows []rFaWiersz) []CorrectionRow {
	if len(rows)%2 != 0 {
		r.fail(i18n.M("Fa/FaWiersz occurs %d times: a correction writes each item twice, before and after", len(rows)))
		return nil
	}
	var out []CorrectionRow
	for i := 0; i < len(rows); i += 2 {
		before, after := rows[i], rows[i+1]
		path := "Fa/FaWiersz[" + strconv.Itoa(i+1) + "]"
		r.fixed(path+"/StanPrzed", before.StanPrzed, strconv.Itoa(yes))
		if len(after.StanPrzed) > 0 {
			r.fail(i18n.M("Fa/FaWiersz[%d]/StanPrzed: the row after a correction has none", i+2))
		}
		out = append(out, CorrectionRow{Before: r.row(i, before), After: r.row(i+1, after)})
	}
	return out
}

// payment reads Platnosc as aga writes it, with the PLN account for the VAT
// of a correction of a Polish invoice in another currency
func (r *reader) payment(p rPlatnosc, foreign bool) *Payment {
	var pay Payment
	if t, ok := first(r, "Fa/Platnosc/TerminPlatnosci", p.TerminPlatnosci); ok {
		pay.DueDate = r.date("Fa/Platnosc/TerminPlatnosci/Termin", t.Termin)
	}
	r.fixed("Fa/Platnosc/FormaPlatnosci", p.FormaPlatnosci, strconv.Itoa(paymentTransfer))
	account, vat := r.accounts(p.RachunekBankowy, foreign)
	if account != nil {
		pay.BankAccount = r.text("Fa/Platnosc/RachunekBankowy/NrRB", account.NrRB)
		pay.SWIFT = r.optional("Fa/Platnosc/RachunekBankowy/SWIFT", account.SWIFT)
		pay.BankName = r.optional("Fa/Platnosc/RachunekBankowy/NazwaBanku", account.NazwaBanku)
	}
	if vat != nil {
		pay.VATAccount = &Account{BankAccount: token(vat.NrRB[0]), SWIFT: r.optional("Fa/Platnosc/RachunekBankowy[2]/SWIFT", vat.SWIFT),
			BankName: r.optional("Fa/Platnosc/RachunekBankowy[2]/NazwaBanku", vat.NazwaBanku)}
	}
	return &pay
}

// MatchesCorrection reports how the parsed XML differs from the correction
// draft it should have been written from; nil when it says the same
func (d Draft) MatchesCorrection(p ParsedCorrection) error {
	if d.Correction == nil {
		return i18n.NewError("%s is not a correction draft", d.Number)
	}
	if diffs := d.correctionDiffs(p); len(diffs) > 0 {
		return i18n.NewError("the XML of correction %s does not match its draft: %s", d.Number, strings.Join(diffs, ", "))
	}
	return nil
}

// correctionDiffs names, translated, what the parsed correction says
// otherwise than the correction draft d
func (d Draft) correctionDiffs(p ParsedCorrection) []string {
	c := d.Correction
	var diffs []string
	differ := func(field string, ok bool) {
		if !ok {
			diffs = append(diffs, i18n.T(field))
		}
	}
	sellerNIP, _ := nip.Validate(d.Seller.NIP)
	differ("number", token(d.Number) == p.Number)
	differ("issue date", d.IssueDate == p.IssueDate)
	differ("service period", d.ServicePeriod == p.ServicePeriod)
	differ("currency", d.Currency == p.Currency)
	differ("exchange rate", sameRatePtr(d.vatRate(), p.ExchangeRate))
	differ("seller", sellerNIP == p.Seller.NIP && token(d.Seller.Name) == p.Seller.Name && sameAddress(d.Seller.Address, p.Seller.Address))
	differ("buyer", sameBuyer(d.Buyer, p.Buyer))
	differ("buyer before", (c.BuyerBefore == nil) == (p.BuyerBefore == nil) && (c.BuyerBefore == nil || sameBuyer(*c.BuyerBefore, *p.BuyerBefore)))
	differ("cash accounting", d.CashAccounting != nil && p.CashAccounting != nil && *d.CashAccounting == *p.CashAccounting)
	if d.PolishVAT() {
		typ := ""
		if n := d.CorrectionTypKorekty(); n > 0 {
			typ = strconv.Itoa(n)
		}
		differ("TypKorekty", typ == p.TypKorekty)
		differ("VAT", sameRates(d.VATDelta(), p.VATDelta))
	} else {
		differ("cause", c.Cause == p.Cause)
	}
	differ("reason", token(c.Reason) == p.Reason)
	differ("corrected invoice", token(c.Corrects.Number) == p.Corrects.Number && c.Corrects.IssueDate == p.Corrects.IssueDate &&
		c.Corrects.KSeFNumber == p.Corrects.KSeFNumber)
	changed := d.ChangedItems()
	same := len(changed) == len(p.Rows)
	for i := 0; same && i < len(changed); i++ {
		n := changed[i]
		same = sameItem(c.ItemsBefore[n-1], p.Rows[i].Before) && sameItem(d.Items[n-1], p.Rows[i].After)
	}
	differ("items", same)
	differ("difference", d.Difference().Equal(p.Difference.Decimal) && d.GrossDifference().Equal(p.GrossDifference.Decimal))
	if p.Payment != nil {
		differ("payment", d.Payment.DueDate == p.Payment.DueDate && d.Payment.BankAccount == p.Payment.BankAccount &&
			sameAccount(d.Payment.VATAccount, p.Payment.VATAccount))
	}
	return diffs
}

// sameRatePtr reports two rates the same, or both absent
func sameRatePtr(a, b *books.Rate) bool {
	return (a == nil) == (b == nil) && (a == nil || a.Equal(b.Decimal))
}

// sameAccount reports two accounts the same number, or both absent
func sameAccount(a, b *Account) bool {
	return (a == nil) == (b == nil) && (a == nil || a.BankAccount == b.BankAccount)
}

func sameAddress(a, b Address) bool { return token(a.Line1) == b.Line1 && token(a.Line2) == b.Line2 }

func sameBuyer(a, b Buyer) bool {
	return token(a.Name) == b.Name && a.Country == b.Country && a.VATID == b.VATID && a.NIP == b.NIP && a.TaxID == b.TaxID &&
		sameAddress(a.Address, b.Address)
}
