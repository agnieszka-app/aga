package fa3

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/nip"
)

// SystemInfoPrefix starts Naglowek/SystemInfo of every invoice aga writes;
// its version follows
const SystemInfoPrefix = "Agnieszka (aga)"

// SaleRead is what ReadSale reads from an FA(3) sale issued by any program
type SaleRead struct {
	Invoice books.SaleInvoice
	// CashAccounting is P_16: the invoice says "metoda kasowa"
	CashAccounting bool
	// Ignored are the elements on the invoice that carry information the
	// books drop, by path under Faktura, once each
	Ignored []string
	// Rewritten are the lines booked as one unit at their net amount
	Rewritten []LineNote
	// Domestic: the amounts make it a sale at Polish VAT
	Domestic bool
	// SplitPaymentDisagrees: a domestic invoice's "mechanizm podzielonej
	// płatności" (P_18A) is not what its annex 15 lines and gross call for;
	// the books take it as printed
	SplitPaymentDisagrees bool
}

// LineNote is a line ReadSale books as 1 × P_11, with what the line said:
// its quantity times its price is not its net amount (a discount, or another
// program's rounding), or its price has more decimals than the books keep
type LineNote struct {
	Line     int    // from 1
	Quantity string // P_8B as written, empty when absent
	Unit     string // P_8A
	Price    string // P_9A
	Discount string // P_10
	Net      books.Money
}

// SaleRefusal is why ReadSale cannot read a sale into the books
type SaleRefusal struct {
	err *i18n.Error
	// Problems are every reason, each in the current language
	Problems []string
	// Marker: the invoice carries a JPK_V7M marker (GTU, TP, a procedure),
	// which the PDF route drops the same way
	Marker bool
	// Correction: the invoice is a correction (KOR)
	Correction bool
	// Domestic: the amounts make it a sale at Polish VAT
	Domestic bool
	// SkipOnly: the books cannot hold the sale at all (a buyer the kind does
	// not fit, a buyer abroad with Polish VAT, goods), from the XML or a JSON
	SkipOnly bool
}

func (e *SaleRefusal) Error() string { return e.err.Error() }

// Unwrap gives the message, so i18n.Localize translates the refusal
func (e *SaleRefusal) Unwrap() error { return e.err }

// ReadSale reads an FA(3) sale issued by any program into sale-invoice/v1:
// services taxed in the buyer's country, np II to an EU VAT ID, np I to a
// buyer outside the EU by its tax ID or none (or to an EU VAT ID, as the
// invoice says), or a sale at Polish VAT to a NIP. Every
// element is read, refused or ignored by its label in saleLabels; an
// element the books need to know about is never dropped silently. A refusal
// lists every problem. The invoice's source is file with the SHA-256 of the
// exact bytes
func ReadSale(data []byte, file string) (SaleRead, error) {
	var out SaleRead
	paths, err := scanAll(data)
	if err != nil {
		return out, err
	}
	kind := saleTypeOf(paths)
	refusal := &SaleRefusal{Domestic: kind == saleDomestic}
	out.Domestic = refusal.Domestic
	r := &reader{}
	for _, p := range paths {
		shown := strings.TrimPrefix(p, "Faktura/")
		l, own := labelFor(p, kind)
		if !own {
			if _, covered := saleLabelOfKind(p, kind); !covered {
				r.fail(i18n.M("%s: %v", shown, reasonNotInSchema))
			}
			continue // a label above it speaks for it
		}
		switch l.kind {
		case saleRefused:
			r.fail(i18n.M("%s: %v", shown, l.reason))
			refusal.Marker = refusal.Marker || l.reason.English() == reasonMarker.English()
			refusal.Correction = refusal.Correction || l.reason.English() == reasonCorrection.English()
			refusal.SkipOnly = refusal.SkipOnly || l.reason.English() == reasonGoods.English()
		case saleShown:
			out.Ignored = append(out.Ignored, shown)
		}
	}

	f, err := decodeSubset(data)
	if err != nil {
		return out, err
	}
	inv := books.SaleInvoice{Schema: books.SchemaSaleInvoice, VATTreatment: books.VATReverseCharge}
	r.header(f.Naglowek)
	inv.Seller = r.saleSeller(f.Podmiot1)
	switch kind {
	case saleDomestic:
		inv.VATTreatment = books.VATDomestic
		inv.Buyer = r.domesticBuyer(f.Podmiot2, refusal)
	case saleNPI:
		inv.Buyer = r.npIBuyer(f.Podmiot2, refusal)
		inv.SetNPKind(books.NPI)
	case saleExempt:
		inv.VATTreatment = books.VATExempt
		inv.Buyer = r.domesticBuyer(f.Podmiot2, refusal)
	default:
		inv.Buyer = r.saleBuyer(f.Podmiot2, refusal)
	}
	for i, p := range f.Podmiot3 {
		if len(p.Rola) > 0 && token(p.Rola[0]) == "4" {
			r.fail(i18n.M("Podmiot3[%d] is an additional buyer (Rola 4): the sale is shared, and aga books a sale to one buyer", i+1))
		}
	}
	if fa, ok := first(r, "Faktura/Fa", f.Fa); ok {
		switch kind {
		case saleDomestic:
			r.domesticFa(fa, &inv, &out, refusal)
		case saleExempt:
			r.exemptFa(fa, &inv, &out, refusal)
		default:
			r.saleFa(fa, kind, &inv, &out, refusal)
		}
	}
	if len(r.problems) == 0 {
		for _, p := range inv.ValidateFacts() {
			r.problems = append(r.problems, books.ProblemText(p))
		}
	}
	if len(r.problems) > 0 {
		refusal.Problems = r.problems
		refusal.err = i18n.NewError("aga cannot book the sale from its FA(3) XML:\n  %s", strings.Join(r.problems, "\n  "))
		return out, refusal
	}
	sum := sha256.Sum256(data)
	inv.Source = books.Source{File: file, SHA256: hex.EncodeToString(sum[:])}
	out.Invoice = inv
	return out, nil
}

func (r *reader) saleSeller(list []rPodmiot1) books.Party {
	var s books.Party
	p, ok := first(r, "Faktura/Podmiot1", list)
	if !ok {
		return s
	}
	if d, ok := first(r, "Podmiot1/DaneIdentyfikacyjne", p.DaneIdentyfikacyjne); ok {
		s.NIP = r.text("Podmiot1/DaneIdentyfikacyjne/NIP", d.NIP)
		s.Name = r.text("Podmiot1/DaneIdentyfikacyjne/Nazwa", d.Nazwa)
	}
	_, addr := r.address("Podmiot1/Adres", p.Adres)
	s.Address = addr.String()
	return s
}

// saleBuyer reads the buyer of an np II sale by its EU VAT ID; a buyer
// identified otherwise is refused by its label, and one by a Polish NIP is
// the crossed case, which the books cannot hold
func (r *reader) saleBuyer(list []rPodmiot2, refusal *SaleRefusal) books.Buyer {
	var b books.Buyer
	p, ok := first(r, "Faktura/Podmiot2", list)
	if !ok {
		return b
	}
	if d, ok := first(r, "Podmiot2/DaneIdentyfikacyjne", p.DaneIdentyfikacyjne); ok {
		if len(d.NIP) > 0 {
			r.fail(i18n.M("Podmiot2/DaneIdentyfikacyjne/NIP: %v", reasonNPToNIP))
			refusal.SkipOnly = true
		}
		b.Name = r.text("Podmiot2/DaneIdentyfikacyjne/Nazwa", d.Nazwa)
		if len(d.KodUE) > 0 {
			r.euVATID(d, &b)
		}
	}
	// the buyer's address is optional in FA(3)
	if len(p.Adres) > 0 {
		_, addr := r.address("Podmiot2/Adres", p.Adres)
		b.Address = addr.String()
	}
	return b
}

// euVATID reads a buyer's EU VAT ID, refusing a prefix outside the member
// states aga invoices: Poland, Greece, and XI, whose numbers are for goods
func (r *reader) euVATID(d rDane2, b *books.Buyer) {
	b.Country = r.text("Podmiot2/DaneIdentyfikacyjne/KodUE", d.KodUE)
	b.VATID = b.Country + r.text("Podmiot2/DaneIdentyfikacyjne/NrVatUE", d.NrVatUE)
	if b.Country != "" && !euBuyerCountry(b.Country) {
		r.fail(i18n.M("the buyer's VAT prefix is %s; aga books services to the EU without Poland and Greece (XI covers goods only)", b.Country))
	}
}

// npIBuyer reads the buyer of an np I sale: its own tax ID (KodKraju and
// NrID) or none (BrakID), seated in its address's country; an EU VAT ID as
// the invoice prints it (np I to it is how the invoice has it); a Polish NIP
// is the crossed case, which the books cannot hold
func (r *reader) npIBuyer(list []rPodmiot2, refusal *SaleRefusal) books.Buyer {
	var b books.Buyer
	p, ok := first(r, "Faktura/Podmiot2", list)
	if !ok {
		return b
	}
	idCountry := ""
	if d, ok := first(r, "Podmiot2/DaneIdentyfikacyjne", p.DaneIdentyfikacyjne); ok {
		b.Name = r.text("Podmiot2/DaneIdentyfikacyjne/Nazwa", d.Nazwa)
		switch {
		case len(d.NIP) > 0:
			r.fail(i18n.M("Podmiot2/DaneIdentyfikacyjne/NIP: %v", reasonNPIToNIP))
			refusal.SkipOnly = true
		case len(d.KodUE) > 0:
			r.euVATID(d, &b)
		case len(d.NrID) > 0:
			idCountry = r.optional("Podmiot2/DaneIdentyfikacyjne/KodKraju", d.KodKraju)
			b.TaxID = r.text("Podmiot2/DaneIdentyfikacyjne/NrID", d.NrID)
		default:
			r.fixed("Podmiot2/DaneIdentyfikacyjne/BrakID", d.BrakID, strconv.Itoa(yes))
		}
	}
	country := ""
	if len(p.Adres) > 0 {
		var addr Address
		country, addr = r.address("Podmiot2/Adres", p.Adres)
		b.Address = addr.String()
	}
	if b.VATID == "" {
		switch {
		case idCountry != "" && country != "" && idCountry != country:
			r.fail(i18n.M("the buyer's tax ID is of %s and its address in %s: aga keeps one country for a buyer", idCountry, country))
		case country != "":
			b.Country = country
		default:
			b.Country = idCountry
		}
	}
	if greek(b.Country) {
		r.fail(i18n.M("np I to a buyer in Greece is not supported: aga books a Greek buyer as np II"))
	}
	return b
}

// domesticBuyer reads the buyer of a sale at Polish VAT by its NIP, seated in
// Poland: an EU VAT ID instead, an address abroad, a local government unit
// (JST) or a member of a VAT group (GV) is refused
func (r *reader) domesticBuyer(list []rPodmiot2, refusal *SaleRefusal) books.Buyer {
	b := books.Buyer{Country: "PL"}
	p, ok := first(r, "Faktura/Podmiot2", list)
	if !ok {
		return b
	}
	if d, ok := first(r, "Podmiot2/DaneIdentyfikacyjne", p.DaneIdentyfikacyjne); ok {
		b.Name = r.text("Podmiot2/DaneIdentyfikacyjne/Nazwa", d.Nazwa)
		switch kodUE := r.optional("Podmiot2/DaneIdentyfikacyjne/KodUE", d.KodUE); {
		case kodUE == "PL":
			r.fail(i18n.M("the buyer's VAT prefix is PL: a Polish buyer is identified by its NIP (Podmiot2/DaneIdentyfikacyjne/NIP)"))
		case kodUE != "":
			r.fail(i18n.M("Podmiot2/DaneIdentyfikacyjne/KodUE: %v", reasonDomesticToVATID))
			refusal.SkipOnly = true
		case len(d.NIP) == 0:
			r.fail(i18n.M("Podmiot2/DaneIdentyfikacyjne: %v", reasonNoNIP))
		default:
			text := r.text("Podmiot2/DaneIdentyfikacyjne/NIP", d.NIP)
			n, err := nip.Validate(text)
			if err != nil {
				r.fail(i18n.M("Podmiot2/DaneIdentyfikacyjne/NIP %q is not a NIP", text))
			}
			b.NIP = n
		}
	}
	// the buyer's address is optional in FA(3); without one, the buyer is
	// taken as seated in Poland
	if len(p.Adres) > 0 {
		country, addr := r.address("Podmiot2/Adres", p.Adres)
		b.Address = addr.String()
		if country != "" && country != "PL" {
			r.fail(i18n.M("the buyer is identified by a Polish NIP and has an address in %s: whether the service is taxed in Poland is in question, and aga does not book such a sale yet (Not in phase 1)", country))
			refusal.SkipOnly = true
		}
	}
	if r.optional("Podmiot2/JST", p.JST) == "1" {
		r.fail(i18n.M("Podmiot2/JST is 1: the buyer is a local government unit (JST), which aga does not book yet (Not in phase 1)"))
	}
	if r.optional("Podmiot2/GV", p.GV) == "1" {
		r.fail(i18n.M("Podmiot2/GV is 1: the buyer is a member of a VAT group (GV), which aga does not book yet (Not in phase 1)"))
	}
	return b
}

// domesticFa reads a sale at Polish VAT: its lines at 23, 8 or 5%, the net
// and VAT of each rate (P_13_x exact, P_14_x within a grosz per line of the
// rate's net times the rate), the gross (P_15), "metoda kasowa" (P_16) and
// "mechanizm podzielonej płatności" (P_18A) as printed
func (r *reader) domesticFa(fa rFa, inv *books.SaleInvoice, out *SaleRead, refusal *SaleRefusal) {
	inv.Currency = r.text("Fa/KodWaluty", fa.KodWaluty)
	inv.IssueDate = r.date("Fa/P_1", fa.P1)
	inv.Number = r.text("Fa/P_2", fa.P2)
	foreign := inv.Currency != "" && inv.Currency != "PLN"
	if msg, bad := CurrencyProblem(inv.Currency); foreign && bad {
		r.fail(i18n.M("Fa/KodWaluty: %v", msg))
	}
	if a, ok := first(r, "Fa/Adnotacje", fa.Adnotacje); ok {
		if cash := r.cashAccounting(a.P16); cash != nil {
			inv.CashMethod, out.CashAccounting = *cash, *cash
		}
		noText := strconv.Itoa(no)
		r.fixed("Fa/Adnotacje/P_17", a.P17, noText)
		if r.optional("Fa/Adnotacje/P_18", a.P18) == strconv.Itoa(yes) {
			r.fail(i18n.M("Fa/Adnotacje/P_18 is 1: the domestic reverse charge (odwrotne obciążenie), which aga does not book on a sale at Polish VAT"))
		} else {
			r.fixed("Fa/Adnotacje/P_18", a.P18, noText)
		}
		switch split := r.optional("Fa/Adnotacje/P_18A", a.P18A); split {
		case strconv.Itoa(yes):
			inv.SplitPayment = true
		case noText, "":
		default:
			r.fail(i18n.M("Fa/Adnotacje/P_18A is %q, expected 1 or 2", split))
		}
		r.fixed("Fa/Adnotacje/P_23", a.P23, noText)
	}
	r.invoiceKind(fa, refusal)
	if r.count("Fa/FaWiersz", len(fa.FaWiersz), 1, len(fa.FaWiersz)) {
		for i, row := range fa.FaWiersz {
			item, note := r.domesticLine(i, row)
			inv.Items = append(inv.Items, item)
			if note != nil {
				out.Rewritten = append(out.Rewritten, *note)
			}
		}
	}
	inv.ServicePeriod = r.servicePeriod(fa, inv.IssueDate)
	inv.ExchangeRate = r.saleLineRate(fa.FaWiersz, foreign)
	r.saleDomesticTotals(inv, fa, foreign)
	inv.Payment = r.salePayment(fa)

	annex := false
	for _, item := range inv.Items {
		annex = annex || item.Annex15
	}
	above := inv.GrossTotal != nil && grossInPLN(*inv).GreaterThan(SplitPaymentThreshold)
	out.SplitPaymentDisagrees = inv.SplitPayment != (annex && above)
}

// saleLineRate reads the rate a sale at Polish VAT in another currency than
// PLN prints for its VAT: KursWaluty is optional on a line, and the lines
// that carry it must agree (one rate for the invoice; several, Not in phase
// 1); none at all leaves the base to follow from the VAT in PLN. On a PLN
// invoice none
func (r *reader) saleLineRate(rows []rFaWiersz, foreign bool) *books.Rate {
	var rate *books.Rate
	for i, row := range rows {
		if len(row.KursWaluty) == 0 {
			continue
		}
		path := "Fa/FaWiersz[" + strconv.Itoa(i+1) + "]/KursWaluty"
		if !foreign {
			r.fail(i18n.M("%s is on an invoice in PLN, whose VAT is in PLN already", path))
			continue
		}
		v := r.decimal(path, row.KursWaluty)
		switch {
		case rate == nil:
			x := books.NewRate(v)
			rate = &x
		case !rate.Equal(v):
			r.fail(i18n.M("%s is %s, another line's %s: an invoice whose lines convert at different rates, which aga does not book (Not in phase 1)", path, v, rate.Text()))
		}
	}
	return rate
}

// grossInPLN is a sale at Polish VAT's gross in PLN: as it is on a PLN
// invoice; in another currency at the invoice's rate, or at its VAT in PLN
// over its VAT without one, as art. 108a ust. 1a converts by the base's rules
func grossInPLN(inv books.SaleInvoice) decimal.Decimal {
	gross := inv.GrossTotal.Decimal
	switch {
	case !inv.ForeignCurrency():
		return gross
	case inv.ExchangeRate != nil:
		return books.RoundGrosze(gross.Mul(inv.ExchangeRate.Decimal))
	}
	vat, pln := decimal.Zero, decimal.Zero
	for _, r := range inv.VAT {
		vat = vat.Add(r.VAT.Decimal)
		if r.VATPLN != nil {
			pln = pln.Add(r.VATPLN.Decimal)
		}
	}
	if vat.IsZero() {
		return gross
	}
	return books.RoundGrosze(gross.Mul(pln).Div(vat))
}

// saleDomesticTotals reads each rate's net and VAT and the gross of a sale at
// Polish VAT issued elsewhere: P_13_x the sum of its rate's lines exactly,
// P_14_x within a grosz per line of that rate of P_13_x times the rate
// rounded once (another program may sum the lines' VAT), the same bound the
// books keep, and P_15 their sum exactly
func (r *reader) saleDomesticTotals(inv *books.SaleInvoice, fa rFa, foreign bool) {
	nets, lines := map[string]decimal.Decimal{}, map[string]int{}
	for _, item := range inv.Items {
		nets[item.VATRate] = nets[item.VATRate].Add(LineAmount(item))
		lines[item.VATRate]++
	}
	fields := domesticFields(fa)
	sum, vat := decimal.Zero, decimal.Zero
	for _, rate := range books.SaleVATRates {
		f := fields[rate]
		want, has := nets[rate]
		switch {
		case !has && len(f.net) == 0 && len(f.vat) == 0:
			continue
		case !has:
			r.fail(i18n.M("%s is given, but no line is at %s%%", f.netPath, rate))
			continue
		}
		net, tax := r.money(f.netPath, f.net), r.money(f.vatPath, f.vat)
		if !net.Equal(want) {
			r.fail(i18n.M("%s %s is not the sum of the lines at %s%% %s", f.netPath, net.StringFixed(2), rate, want.StringFixed(2)))
		}
		expected := books.RoundGrosze(net.Mul(decimal.RequireFromString(rate)).Div(decimal.NewFromInt(100)))
		if bound := decimal.New(int64(lines[rate]), -2); tax.Sub(expected).Abs().GreaterThan(bound) {
			r.fail(i18n.M("%s %s is not %s%% of %s (%s), within a grosz per line", f.vatPath, tax.StringFixed(2), rate, net.StringFixed(2), expected.StringFixed(2)))
		}
		entry := books.RateVAT{Rate: rate, Net: books.NewMoney(net), VAT: books.NewMoney(tax)}
		switch {
		case foreign:
			// the VAT in PLN as printed: the books take it, whatever the
			// rate gives (they note a rate that does not give it)
			pln := books.NewMoney(r.money(f.plnPath, f.pln))
			entry.VATPLN = &pln
		case len(f.pln) > 0:
			r.fail(i18n.M("%s is on an invoice in PLN, whose VAT is in PLN already", f.plnPath))
		}
		inv.VAT = append(inv.VAT, entry)
		sum, vat = sum.Add(net), vat.Add(tax)
	}
	inv.NetTotal = books.NewMoney(sum)
	gross := r.money("Fa/P_15", fa.P15)
	if !gross.Equal(sum.Add(vat)) {
		r.fail(i18n.M("Fa/P_15 %s is not the net %s plus the VAT %s", gross.StringFixed(2), sum.StringFixed(2), vat.StringFixed(2)))
	}
	g := books.NewMoney(gross)
	inv.GrossTotal = &g
}

// domesticLine reads line i+1 of a sale at Polish VAT: its rate, its annex
// 15 mark and, when given, its VAT (P_11Vat) within a grosz of its net times
// the rate
func (r *reader) domesticLine(i int, row rFaWiersz) (books.InvoiceItem, *LineNote) {
	path := "Fa/FaWiersz[" + strconv.Itoa(i+1) + "]"
	rate := r.text(path+"/P_12", row.P12)
	if _, ok := saleRates[rate]; !ok {
		r.fail(i18n.M("line %d has VAT rate %q; aga books a sale at Polish VAT at 23, 8 or 5%%", i+1, rate))
	}
	item, note := r.lineAmounts(i, row, path)
	item.VATRate = rate
	switch z := r.optional(path+"/P_12_Zal_15", row.P12Zal15); z {
	case "1":
		item.Annex15 = true
	case "":
	default:
		r.fail(i18n.M("%s/P_12_Zal_15 is %q, expected 1", path, z))
	}
	if text := r.optional(path+"/P_11Vat", row.P11Vat); text != "" {
		if _, ok := saleRates[rate]; ok {
			given := r.money(path+"/P_11Vat", row.P11Vat)
			expected := books.RoundGrosze(LineAmount(item).Mul(decimal.RequireFromString(rate)).Div(decimal.NewFromInt(100)))
			if given.Sub(expected).Abs().GreaterThan(decimal.New(1, -2)) {
				r.fail(i18n.M("line %d: its VAT P_11Vat %s is not %s%% of its net %s (%s, within a grosz)", i+1, given.StringFixed(2), rate, LineAmount(item).StringFixed(2), expected.StringFixed(2)))
			}
		}
	}
	return item, note
}

// saleRates are the rates of a domestic line aga books
var saleRates = map[string]bool{"23": true, "8": true, "5": true}

func (r *reader) saleFa(fa rFa, kind saleType, inv *books.SaleInvoice, out *SaleRead, refusal *SaleRefusal) {
	inv.Currency = r.text("Fa/KodWaluty", fa.KodWaluty)
	if msg, bad := CurrencyProblem(inv.Currency); inv.Currency != "" && bad {
		r.fail(i18n.M("Fa/KodWaluty: %v", msg))
	}
	inv.IssueDate = r.date("Fa/P_1", fa.P1)
	inv.Number = r.text("Fa/P_2", fa.P2)
	if a, ok := first(r, "Fa/Adnotacje", fa.Adnotacje); ok {
		if cash := r.cashAccounting(a.P16); cash != nil {
			out.CashAccounting = *cash
		}
		yesText, noText := strconv.Itoa(yes), strconv.Itoa(no)
		r.fixed("Fa/Adnotacje/P_17", a.P17, noText)
		if kind == saleNPI {
			// np I: reverse charge as printed, as whether the buyer settles
			// the tax is foreign law's (other programs write 2 for a US buyer)
			if v := r.text("Fa/Adnotacje/P_18", a.P18); v != yesText && v != noText {
				r.fail(i18n.M("Fa/Adnotacje/P_18 is %q, expected 1 or 2", v))
			}
		} else {
			r.fixed("Fa/Adnotacje/P_18", a.P18, yesText)
		}
		r.fixed("Fa/Adnotacje/P_18A", a.P18A, noText)
		r.fixed("Fa/Adnotacje/P_23", a.P23, noText)
	}
	r.invoiceKind(fa, refusal)

	rate, totalPath, totals := rateNotTaxed, "Fa/P_13_9", fa.P13_9
	if kind == saleNPI {
		rate, totalPath, totals = rateNPI, "Fa/P_13_8", fa.P13_8
	}
	if r.count("Fa/FaWiersz", len(fa.FaWiersz), 1, len(fa.FaWiersz)) {
		for i, row := range fa.FaWiersz {
			item, note := r.saleLine(i, row, rate)
			inv.Items = append(inv.Items, item)
			if note != nil {
				out.Rewritten = append(out.Rewritten, *note)
			}
		}
	}
	inv.ServicePeriod = r.servicePeriod(fa, inv.IssueDate)

	sum := decimal.Zero
	for _, item := range inv.Items {
		sum = sum.Add(LineAmount(item))
	}
	total := r.money(totalPath, totals)
	due := r.money("Fa/P_15", fa.P15)
	if len(inv.Items) > 0 && !total.Equal(sum) {
		r.fail(i18n.M("%s %s is not the sum of the lines %s", totalPath, total.StringFixed(2), sum.StringFixed(2)))
	}
	if !due.Equal(total) {
		r.fail(i18n.M("Fa/P_15 %s differs from %s %s", due.StringFixed(2), totalPath, total.StringFixed(2)))
	}
	inv.NetTotal = books.NewMoney(total)

	inv.Payment = r.salePayment(fa)
}

// exemptFa reads a sale exempt under art. 113: its lines "zw", its net
// P_13_7 the sum of the lines and the gross P_15, no metoda kasowa, no
// reverse charge, Zwolnienie P_19 with a P_19A naming art. 113, matched
// loosely (any wording that names 113 and not art. 43, ust. 1 and ust. 9
// alike); OutOfBooks checks the day against the VAT status
func (r *reader) exemptFa(fa rFa, inv *books.SaleInvoice, out *SaleRead, refusal *SaleRefusal) {
	inv.Currency = r.text("Fa/KodWaluty", fa.KodWaluty)
	if msg, bad := CurrencyProblem(inv.Currency); inv.Currency != "" && inv.Currency != "PLN" && bad {
		r.fail(i18n.M("Fa/KodWaluty: %v", msg))
	}
	inv.IssueDate = r.date("Fa/P_1", fa.P1)
	inv.Number = r.text("Fa/P_2", fa.P2)
	if a, ok := first(r, "Fa/Adnotacje", fa.Adnotacje); ok {
		noText := strconv.Itoa(no)
		if cash := r.cashAccounting(a.P16); cash != nil && *cash {
			r.fail(i18n.M("Fa/Adnotacje/P_16 is 1: metoda kasowa on an invoice exempt from VAT, which has no VAT to settle"))
		}
		r.fixed("Fa/Adnotacje/P_17", a.P17, noText)
		r.fixed("Fa/Adnotacje/P_18", a.P18, noText)
		if v := r.optional("Fa/Adnotacje/P_18A", a.P18A); v != "" && v != noText {
			r.fail(i18n.M("Fa/Adnotacje/P_18A is %q on an invoice exempt from VAT, which has no VAT to split", v))
		}
		r.fixed("Fa/Adnotacje/P_23", a.P23, noText)
		r.fixed("Fa/Adnotacje/Zwolnienie/P_19", a.P19, strconv.Itoa(yes))
		basis := r.text("Fa/Adnotacje/Zwolnienie/P_19A", a.P19A)
		if basis != "" && (!strings.Contains(basis, "113") || strings.Contains(basis, "43")) {
			r.fail(i18n.M("Fa/Adnotacje/Zwolnienie/P_19A is %q: %v", basis, reasonExemptionBasis))
		}
	}
	r.invoiceKind(fa, refusal)
	if r.count("Fa/FaWiersz", len(fa.FaWiersz), 1, len(fa.FaWiersz)) {
		for i, row := range fa.FaWiersz {
			item, note := r.saleLine(i, row, rateExempt)
			inv.Items = append(inv.Items, item)
			if note != nil {
				out.Rewritten = append(out.Rewritten, *note)
			}
		}
	}
	inv.ServicePeriod = r.servicePeriod(fa, inv.IssueDate)
	sum := decimal.Zero
	for _, item := range inv.Items {
		sum = sum.Add(LineAmount(item))
	}
	total := r.money("Fa/P_13_7", fa.P13_7)
	due := r.money("Fa/P_15", fa.P15)
	if len(inv.Items) > 0 && !total.Equal(sum) {
		r.fail(i18n.M("%s %s is not the sum of the lines %s", "Fa/P_13_7", total.StringFixed(2), sum.StringFixed(2)))
	}
	if !due.Equal(total) {
		r.fail(i18n.M("Fa/P_15 %s differs from %s %s", due.StringFixed(2), "Fa/P_13_7", total.StringFixed(2)))
	}
	inv.NetTotal = books.NewMoney(total)
	inv.Payment = r.salePayment(fa)
}

// invoiceKind refuses a correction, an advance, a settlement or a simplified
// invoice: aga books VAT invoices issued elsewhere
func (r *reader) invoiceKind(fa rFa, refusal *SaleRefusal) {
	switch kind := r.text("Fa/RodzajFaktury", fa.RodzajFaktury); {
	case kind == "" || kind == invoiceType:
	case strings.HasPrefix(kind, correctionType):
		refusal.Correction = true
		r.fail(i18n.M("Fa/RodzajFaktury is %s: %v", kind, reasonCorrection))
	default:
		r.fail(i18n.M("Fa/RodzajFaktury is %s: aga books VAT invoices issued elsewhere, not advance, settlement or simplified ones", kind))
	}
}

// salePayment reads the latest due date and the first account of a sale
// issued elsewhere; nil when it has neither
func (r *reader) salePayment(fa rFa) *books.PaymentTerms {
	if len(fa.Platnosc) > 0 {
		p, _ := first(r, "Fa/Platnosc", fa.Platnosc)
		var terms books.PaymentTerms
		for i, t := range p.TerminPlatnosci {
			if len(t.Termin) == 0 {
				continue // a term described in words, without a date
			}
			if d := r.date("Fa/Platnosc/TerminPlatnosci["+strconv.Itoa(i+1)+"]/Termin", t.Termin); d.After(terms.DueDate) {
				terms.DueDate = d
			}
		}
		if len(p.RachunekBankowy) > 0 {
			terms.BankAccount = strings.ReplaceAll(r.text("Fa/Platnosc/RachunekBankowy/NrRB", p.RachunekBankowy[0].NrRB), " ", "")
		}
		if !terms.DueDate.IsZero() || terms.BankAccount != "" {
			return &terms
		}
	}
	return nil
}

// saleLine reads line i+1 of an np sale, at rate (np I or np II). A line
// whose quantity times price is its net amount, with a price the books can
// keep, is booked as written; any other is booked as one unit at its net
// amount, and the note says what it said
func (r *reader) saleLine(i int, row rFaWiersz, rate string) (books.InvoiceItem, *LineNote) {
	path := "Fa/FaWiersz[" + strconv.Itoa(i+1) + "]"
	if got := r.text(path+"/P_12", row.P12); got != "" && got != rate {
		r.fail(i18n.M("line %d has VAT rate %q; its invoice is %s, so aga books it at %q", i+1, got, rate, rate))
	}
	return r.lineAmounts(i, row, path)
}

// lineAmounts reads a line's name, unit, quantity, price and net, the same
// for both kinds of sale
func (r *reader) lineAmounts(i int, row rFaWiersz, path string) (books.InvoiceItem, *LineNote) {
	name := r.text(path+"/P_7", row.P7)
	unit := r.optional(path+"/P_8A", row.P8A)
	if len(row.P11) == 0 {
		r.fail(i18n.M("line %d has no net amount (P_11)", i+1))
		return books.InvoiceItem{Name: name, Unit: unit}, nil
	}
	net := r.money(path+"/P_11", row.P11)
	if !net.IsPositive() {
		r.fail(i18n.M("line %d: its net amount P_11 is %s; aga books lines that add revenue", i+1, net.StringFixed(2)))
	}
	qtyText := r.optional(path+"/P_8B", row.P8B)
	priceText := r.optional(path+"/P_9A", row.P9A)
	qty, qtyErr := decimal.NewFromString(qtyText)
	price, priceErr := decimal.NewFromString(priceText)
	if qtyErr == nil && priceErr == nil && qty.IsPositive() && price.IsPositive() && price.Equal(price.Round(2)) {
		item := books.InvoiceItem{Name: name, Unit: unit, Quantity: books.NewFraction(qty), NetPrice: books.NewMoney(price)}
		if LineAmount(item).Equal(net) {
			return item, nil
		}
	}
	note := &LineNote{Line: i + 1, Quantity: qtyText, Unit: unit, Price: priceText,
		Discount: r.optional(path+"/P_10", row.P10), Net: books.NewMoney(net)}
	return books.InvoiceItem{Name: name, Quantity: books.NewFraction(decimal.NewFromInt(1)), NetPrice: books.NewMoney(net)}, note
}

// servicePeriod is OkresFa; else P_6 as one day; else the one date of the
// lines, each its P_6A or the issue date; lines on different dates are refused
func (r *reader) servicePeriod(fa rFa, issued books.Date) books.Period {
	if len(fa.OkresFa) > 0 {
		okres, _ := first(r, "Fa/OkresFa", fa.OkresFa)
		return books.Period{From: r.date("Fa/OkresFa/P_6_Od", okres.Od), To: r.date("Fa/OkresFa/P_6_Do", okres.Do)}
	}
	if len(fa.P6) > 0 {
		d := r.date("Fa/P_6", fa.P6)
		return books.Period{From: d, To: d}
	}
	dates := map[string]bool{}
	day := issued
	for i, row := range fa.FaWiersz {
		d := issued
		if len(row.P6A) > 0 {
			d = r.date("Fa/FaWiersz["+strconv.Itoa(i+1)+"]/P_6A", row.P6A)
		}
		dates[d.String()], day = true, d
	}
	if len(dates) > 1 {
		r.fail(i18n.M("its lines were delivered on %d different dates (FaWiersz/P_6A); aga books one delivery date per invoice", len(dates)))
		return books.Period{From: issued, To: issued}
	}
	return books.Period{From: day, To: day}
}

// SalePeek is what PeekSale reads from an FA(3) sale, also one ReadSale
// refuses
type SalePeek struct {
	SellerNIP string
	// ServiceEnd is OkresFa/P_6_Do, else P_6, else the latest of the lines'
	// dates (each its P_6A or P_1): the year that files the invoice
	ServiceEnd books.Date
	// ByAga: Naglowek/SystemInfo says aga wrote the invoice
	ByAga bool
	// BuyerCountry and BuyerNumber are the buyer as matching sees it: PL and
	// its NIP, its VAT prefix and its EU VAT ID without it, its address's
	// country (else its tax ID's) and that tax ID as printed, or without a
	// number its address's country and none
	BuyerCountry, BuyerNumber string
}

// PeekSale reads the seller's NIP, the service end and who wrote an FA(3)
// sale, leaving every other element alone
func PeekSale(data []byte) (SalePeek, error) {
	var f struct {
		XMLName    xml.Name
		SystemInfo string `xml:"Naglowek>SystemInfo"`
		NIP        string `xml:"Podmiot1>DaneIdentyfikacyjne>NIP"`
		Buyer      struct {
			NIP      string `xml:"DaneIdentyfikacyjne>NIP"`
			KodUE    string `xml:"DaneIdentyfikacyjne>KodUE"`
			NrVatUE  string `xml:"DaneIdentyfikacyjne>NrVatUE"`
			KodKraju string `xml:"DaneIdentyfikacyjne>KodKraju"`
			NrID     string `xml:"DaneIdentyfikacyjne>NrID"`
			Country  string `xml:"Adres>KodKraju"`
		} `xml:"Podmiot2"`
		Fa struct {
			P1    string `xml:"P_1"`
			P6    string `xml:"P_6"`
			Do    string `xml:"OkresFa>P_6_Do"`
			Lines []struct {
				P6A string `xml:"P_6A"`
			} `xml:"FaWiersz"`
		} `xml:"Fa"`
	}
	if err := xml.Unmarshal(data, &f); err != nil {
		return SalePeek{}, i18n.Errorf("read the FA(3) XML: %w", err)
	}
	if f.XMLName.Space != Namespace || f.XMLName.Local != "Faktura" {
		return SalePeek{}, i18n.NewError("the XML is not an FA(3) invoice (namespace %q)", f.XMLName.Space)
	}
	peek := SalePeek{SellerNIP: token(f.NIP), ByAga: strings.HasPrefix(token(f.SystemInfo), SystemInfoPrefix)}
	switch b := f.Buyer; {
	case token(b.NIP) != "":
		peek.BuyerCountry, peek.BuyerNumber = "PL", token(b.NIP)
	case token(b.KodUE) != "":
		peek.BuyerCountry, peek.BuyerNumber = token(b.KodUE), token(b.NrVatUE)
	default:
		peek.BuyerCountry, peek.BuyerNumber = token(b.Country), token(b.NrID)
		if peek.BuyerCountry == "" {
			peek.BuyerCountry = token(b.KodKraju)
		}
	}
	date := func(path, s string) (books.Date, error) {
		d, err := books.ParseDate(token(s))
		if err != nil {
			return d, i18n.Errorf("%s: %w", path, err)
		}
		return d, nil
	}
	var err error
	switch {
	case token(f.Fa.Do) != "":
		peek.ServiceEnd, err = date("Fa/OkresFa/P_6_Do", f.Fa.Do)
	case token(f.Fa.P6) != "":
		peek.ServiceEnd, err = date("Fa/P_6", f.Fa.P6)
	default:
		var issued books.Date
		if issued, err = date("Fa/P_1", f.Fa.P1); err != nil {
			return peek, err
		}
		peek.ServiceEnd = issued
		for i, l := range f.Fa.Lines {
			d := issued
			if token(l.P6A) != "" {
				if d, err = date("Fa/FaWiersz["+strconv.Itoa(i+1)+"]/P_6A", l.P6A); err != nil {
					return peek, err
				}
			}
			if i == 0 || d.After(peek.ServiceEnd) {
				peek.ServiceEnd = d
			}
		}
	}
	return peek, err
}
