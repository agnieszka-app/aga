package fa3

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// Parse reads an FA(3) invoice aga can book: exactly the subset Build
// writes (see doc.go). Any other element, a repeated element, other
// annotations or amounts that do not add up fail the parse; nothing is
// dropped. The invoice's source is file with the SHA-256 of the exact bytes
func Parse(data []byte, file string) (books.SaleInvoice, error) {
	if Kind(data) == correctionType {
		return books.SaleInvoice{}, i18n.NewError("the FA(3) XML is a correction invoice (KOR), not an invoice")
	}
	unknown, err := scan(data, subsetPaths, true)
	if err != nil {
		return books.SaleInvoice{}, err
	}
	if len(unknown) > 0 {
		return books.SaleInvoice{}, i18n.Errorf("the FA(3) XML has elements aga does not read:\n  %s", strings.Join(unknown, "\n  "))
	}
	f, err := decodeSubset(data)
	if err != nil {
		return books.SaleInvoice{}, err
	}

	r := &reader{}
	inv := r.invoice(f)
	if len(r.problems) > 0 {
		return books.SaleInvoice{}, i18n.Errorf("the FA(3) XML is not an invoice aga reads:\n  %s", strings.Join(r.problems, "\n  "))
	}
	sum := sha256.Sum256(data)
	inv.Source = books.Source{File: file, SHA256: hex.EncodeToString(sum[:])}
	return inv, nil
}

// invoice reads every value of the subset and checks the amounts
func (r *reader) invoice(f rFaktura) books.SaleInvoice {
	inv := books.SaleInvoice{Schema: books.SchemaSaleInvoice, VATTreatment: books.VATReverseCharge}
	r.header(f.Naglowek)
	inv.Seller = r.seller(f.Podmiot1)
	inv.Buyer = r.buyer(f.Podmiot2)
	r.kindOf(inv.Buyer.NIP, inv.Buyer.VATID)
	if r.domestic {
		inv.VATTreatment = books.VATDomestic
	}
	inv.SetNPKind(r.np)

	fa, ok := first(r, "Faktura/Fa", f.Fa)
	if !ok {
		return inv
	}
	if r.domestic && len(fa.P13_7) > 0 {
		// to a Polish buyer, exempt under art. 113: P_13_7 instead of the
		// rates' sums
		r.domestic, r.exempt = false, true
		inv.VATTreatment = books.VATExempt
	}
	inv.Currency = r.currency(fa.KodWaluty)
	inv.IssueDate = r.date("Fa/P_1", fa.P1)
	inv.Number = r.text("Fa/P_2", fa.P2)
	if okres, ok := first(r, "Fa/OkresFa", fa.OkresFa); ok {
		inv.ServicePeriod = books.Period{From: r.date("Fa/OkresFa/P_6_Od", okres.Od), To: r.date("Fa/OkresFa/P_6_Do", okres.Do)}
	}
	cash, split := r.annotations(fa.Adnotacje)
	r.fixed("Fa/RodzajFaktury", fa.RodzajFaktury, invoiceType)

	inv.Items = r.items(fa.FaWiersz)
	sum := decimal.Zero
	for _, item := range inv.Items {
		sum = sum.Add(LineAmount(item))
	}
	if r.domestic {
		foreign := inv.Currency != "PLN"
		inv.ExchangeRate = r.lineRate(fa.FaWiersz, foreign)
		r.domesticTotals(&inv, fa, sum)
		inv.SplitPayment, inv.CashMethod = split, cash != nil && *cash
		inv.SetVATPayableInPLN(r.terms(&inv, fa, foreign))
		if foreign && split && !inv.VATPayableInPLN() {
			r.fail(i18n.M("Fa/Platnosc has no PLN account for the VAT, which aga writes on every split payment invoice in another currency"))
		}
		return inv
	}
	var path string
	var total decimal.Decimal
	if r.exempt {
		path, total = r.exemptNet(fa)
		if cash != nil && *cash {
			r.fail(i18n.M("Fa/Adnotacje/P_16 is 1 on an invoice exempt from VAT, which aga writes without metoda kasowa"))
		}
	} else {
		path, total = r.npNet(fa)
	}
	due := r.money("Fa/P_15", fa.P15)
	if len(inv.Items) > 0 && !total.Equal(sum) {
		r.fail(i18n.M("%s %s is not the sum of the lines %s", path, total.StringFixed(2), sum.StringFixed(2)))
	}
	if !due.Equal(total) {
		r.fail(i18n.M("Fa/P_15 %s differs from %s %s", due.StringFixed(2), path, total.StringFixed(2)))
	}
	inv.NetTotal = books.NewMoney(total)
	r.lineRate(fa.FaWiersz, false)
	r.terms(&inv, fa, false)
	return inv
}

// kindOf sets what the buyer makes the invoice, as aga writes it: domestic
// to a NIP, np II to an EU VAT ID, np I to a buyer outside the EU with its
// tax ID or none
func (r *reader) kindOf(nip, vatID string) {
	switch {
	case nip != "":
		r.domestic = true
	case vatID != "":
		r.np = books.NPII
	default:
		r.np = books.NPI
	}
}

// currency reads KodWaluty: PLN or any code FA(3) knows but XDR, on a
// domestic invoice as on an np one
func (r *reader) currency(values []string) string {
	c := r.text("Fa/KodWaluty", values)
	if c == "" || (r.domestic && c == "PLN") {
		return c
	}
	if msg, bad := CurrencyProblem(c); bad {
		r.fail(i18n.M("Fa/KodWaluty: %v", msg))
	}
	return c
}

// lineRate reads the rate a domestic invoice in another currency than PLN
// prints for its VAT, as aga writes it: KursWaluty on every line, the same;
// on any other invoice none
func (r *reader) lineRate(rows []rFaWiersz, foreign bool) *books.Rate {
	var rate *books.Rate
	for i, row := range rows {
		path := "Fa/FaWiersz[" + strconv.Itoa(i+1) + "]/KursWaluty"
		if !foreign {
			if len(row.KursWaluty) > 0 {
				r.fail(i18n.M("%s is on an invoice aga writes without one: only a Polish invoice in another currency than PLN prints its rate", path))
			}
			continue
		}
		v := r.decimal(path, row.KursWaluty)
		switch {
		case rate == nil:
			x := books.NewRate(v)
			rate = &x
		case !rate.Equal(v):
			r.fail(i18n.M("%s is %s, the first line's %s: aga writes one rate on every line", path, v, rate.Text()))
		}
	}
	return rate
}

// npNet reads an np invoice's net as aga writes it: P_13_9 on np II, P_13_8
// on np I, the other absent; it returns the field's path
// exemptNet reads an exempt invoice's net, P_13_7, as Build writes it:
// none of the rates' sums, no np net
func (r *reader) exemptNet(fa rFa) (string, decimal.Decimal) {
	for path, values := range map[string][]string{"Fa/P_13_1": fa.P13_1, "Fa/P_13_2": fa.P13_2, "Fa/P_13_3": fa.P13_3, "Fa/P_14_1": fa.P14_1, "Fa/P_13_8": fa.P13_8, "Fa/P_13_9": fa.P13_9} {
		if len(values) > 0 {
			r.fail(i18n.M("%s is on an invoice exempt from VAT, whose net is P_13_7", path))
		}
	}
	return "Fa/P_13_7", r.money("Fa/P_13_7", fa.P13_7)
}

func (r *reader) npNet(fa rFa) (string, decimal.Decimal) {
	path, values, other, otherPath := "Fa/P_13_9", fa.P13_9, fa.P13_8, "Fa/P_13_8"
	if r.np == books.NPI {
		path, values, other, otherPath = otherPath, other, values, path
	}
	if len(other) > 0 {
		r.fail(i18n.M("%s is on an invoice aga writes with %s: np %s to this buyer", otherPath, path, r.np))
	}
	if len(fa.P13_7) > 0 && !r.exempt {
		r.fail(i18n.M("%s is on an invoice aga writes with %s: np %s to this buyer", "Fa/P_13_7", path, r.np))
	}
	return path, r.money(path, values)
}

// domesticTotals reads a domestic invoice's net and VAT per rate, exactly
// as Build writes them: each rate's net the sum of its lines, its VAT that
// net times the rate rounded once, P_15 the gross, no P_13_9
func (r *reader) domesticTotals(inv *books.SaleInvoice, fa rFa, sum decimal.Decimal) {
	if len(fa.P13_9) > 0 {
		r.fail(i18n.M("Fa/P_13_9 is on an invoice to a Polish buyer, whose net is per rate (P_13_1 to P_13_3)"))
	}
	if len(fa.P13_8) > 0 {
		r.fail(i18n.M("Fa/P_13_8 is on an invoice to a Polish buyer, whose net is per rate (P_13_1 to P_13_3)"))
	}
	nets := map[string]decimal.Decimal{}
	for _, item := range inv.Items {
		nets[item.VATRate] = nets[item.VATRate].Add(LineAmount(item))
	}
	fields := domesticFields(fa)
	vat := decimal.Zero
	for _, rate := range books.SaleVATRates {
		f := fields[rate]
		netPath, vatPath := f.netPath, f.vatPath
		want, has := nets[rate]
		switch {
		case !has && len(f.net) == 0 && len(f.vat) == 0:
			continue
		case !has:
			r.fail(i18n.M("%s is given, but no line is at %s%%", netPath, rate))
			continue
		}
		net, tax := r.money(netPath, f.net), r.money(vatPath, f.vat)
		if !net.Equal(want) {
			r.fail(i18n.M("%s %s is not the sum of the lines at %s%% %s", netPath, net.StringFixed(2), rate, want.StringFixed(2)))
		}
		if exact := books.RoundGrosze(want.Mul(decimal.RequireFromString(rate)).Div(decimal.NewFromInt(100))); !tax.Equal(exact) {
			r.fail(i18n.M("%s %s is not %s%% of %s rounded once (%s)", vatPath, tax.StringFixed(2), rate, want.StringFixed(2), exact.StringFixed(2)))
		}
		entry := books.RateVAT{Rate: rate, Net: books.NewMoney(net), VAT: books.NewMoney(tax)}
		if inv.ExchangeRate != nil {
			// the VAT in the currency converted, as aga writes it
			pln := r.money(f.plnPath, f.pln)
			if exact := books.RoundGrosze(tax.Mul(inv.ExchangeRate.Decimal)); !pln.Equal(exact) {
				r.fail(i18n.M("%s %s is not %s × %s rounded (%s)", f.plnPath, pln.StringFixed(2), tax.StringFixed(2), inv.ExchangeRate.Text(), exact.StringFixed(2)))
			}
			p := books.NewMoney(pln)
			entry.VATPLN = &p
		} else if len(f.pln) > 0 {
			r.fail(i18n.M("%s is on an invoice in PLN, whose VAT is in PLN already", f.plnPath))
		}
		inv.VAT = append(inv.VAT, entry)
		vat = vat.Add(tax)
	}
	inv.NetTotal = books.NewMoney(sum)
	gross := r.money("Fa/P_15", fa.P15)
	if !gross.Equal(sum.Add(vat)) {
		r.fail(i18n.M("Fa/P_15 %s is not the net %s plus the VAT %s", gross.StringFixed(2), sum.StringFixed(2), vat.StringFixed(2)))
	}
	g := books.NewMoney(gross)
	inv.GrossTotal = &g
}

// rateFields are a rate's net, VAT and VAT in PLN fields of an FA(3)
// invoice
type rateFields struct {
	net, vat, pln             []string
	netPath, vatPath, plnPath string
}

// domesticFields are the P_13_x, P_14_x and P_14_xW of each Polish rate,
// with their paths: 23% in P_13_1/P_14_1/P_14_1W, 8% in _2, 5% in _3
func domesticFields(fa rFa) map[string]rateFields {
	return map[string]rateFields{
		"23": {fa.P13_1, fa.P14_1, fa.P14_1W, "Fa/P_13_1", "Fa/P_14_1", "Fa/P_14_1W"},
		"8":  {fa.P13_2, fa.P14_2, fa.P14_2W, "Fa/P_13_2", "Fa/P_14_2", "Fa/P_14_2W"},
		"5":  {fa.P13_3, fa.P14_3, fa.P14_3W, "Fa/P_13_3", "Fa/P_14_3", "Fa/P_14_3W"},
	}
}

// terms reads the terms of payment aga writes, and whether they print the
// PLN account for the VAT
func (r *reader) terms(inv *books.SaleInvoice, fa rFa, foreign bool) bool {
	p, ok := first(r, "Fa/Platnosc", fa.Platnosc)
	if !ok {
		return false
	}
	terms := books.PaymentTerms{}
	if t, ok := first(r, "Fa/Platnosc/TerminPlatnosci", p.TerminPlatnosci); ok {
		terms.DueDate = r.date("Fa/Platnosc/TerminPlatnosci/Termin", t.Termin)
	}
	if form := r.optional("Fa/Platnosc/FormaPlatnosci", p.FormaPlatnosci); form != "" && form != strconv.Itoa(paymentTransfer) {
		r.fail(i18n.M("Fa/Platnosc/FormaPlatnosci is %q, aga reads only %q (przelew)", form, strconv.Itoa(paymentTransfer)))
	}
	account, vat := r.accounts(p.RachunekBankowy, foreign)
	if account != nil {
		terms.BankAccount = r.text("Fa/Platnosc/RachunekBankowy/NrRB", account.NrRB)
	}
	inv.Payment = &terms
	return vat != nil
}

// accounts reads the accounts aga writes: the invoice's, and, second, on a
// Polish invoice in another currency whose VAT is payable in PLN, the PLN
// account for the VAT, its OpisRachunku one aga writes; none other, and no
// description on the first
func (r *reader) accounts(list []rRachunek, foreign bool) (account, vat *rRachunek) {
	limit := 1
	if foreign {
		limit = 2
	}
	if !r.count("Fa/Platnosc/RachunekBankowy", len(list), 1, limit) {
		return nil, nil
	}
	for i := range list {
		a := &list[i]
		r.optional("Fa/Platnosc/RachunekBankowy/SWIFT", a.SWIFT)
		r.optional("Fa/Platnosc/RachunekBankowy/NazwaBanku", a.NazwaBanku)
		desc := r.optional("Fa/Platnosc/RachunekBankowy/OpisRachunku", a.OpisRachunku)
		switch {
		case i == 0 && desc != "":
			r.fail(i18n.M("Fa/Platnosc/RachunekBankowy/OpisRachunku %q is on the invoice's own account, which aga writes without one", desc))
		case i == 1 && !vatAccountDescriptions[desc]:
			r.fail(i18n.M("Fa/Platnosc/RachunekBankowy[2]/OpisRachunku is %q, not one aga writes for the PLN account of the VAT", desc))
		case i == 1:
			r.text("Fa/Platnosc/RachunekBankowy[2]/NrRB", a.NrRB)
			vat = a
		}
	}
	return &list[0], vat
}

func (r *reader) header(list []rNaglowek) {
	n, ok := first(r, "Faktura/Naglowek", list)
	if !ok {
		return
	}
	if k, ok := first(r, "Naglowek/KodFormularza", n.KodFormularza); ok {
		if token(k.Value) != formCode || k.KodSystemowy != formSystem || k.WersjaSchemy != formVersion {
			r.fail(i18n.M("Naglowek/KodFormularza is %q (%s, %s), aga reads only %q (%s, %s)",
				token(k.Value), k.KodSystemowy, k.WersjaSchemy, formCode, formSystem, formVersion))
		}
	}
	r.fixed("Naglowek/WariantFormularza", n.WariantFormularza, strconv.Itoa(formVariant))
	r.text("Naglowek/DataWytworzeniaFa", n.DataWytworzeniaFa)
}

func (r *reader) seller(list []rPodmiot1) books.Party {
	// the books keep no contact; it is read so a second one fails
	s := r.sellerOf(list)
	return books.Party{Name: s.Name, NIP: s.NIP, Address: s.Address.String()}
}

// sellerOf reads the seller aga writes, with its address lines and contact
func (r *reader) sellerOf(list []rPodmiot1) Seller {
	var s Seller
	p, ok := first(r, "Faktura/Podmiot1", list)
	if !ok {
		return s
	}
	r.fixed("Podmiot1/PrefiksPodatnika", p.PrefiksPodatnika, "PL")
	if d, ok := first(r, "Podmiot1/DaneIdentyfikacyjne", p.DaneIdentyfikacyjne); ok {
		s.NIP = r.text("Podmiot1/DaneIdentyfikacyjne/NIP", d.NIP)
		s.Name = r.text("Podmiot1/DaneIdentyfikacyjne/Nazwa", d.Nazwa)
	}
	country, addr := r.address("Podmiot1/Adres", p.Adres)
	if country != "" && country != "PL" {
		r.fail(i18n.M("Podmiot1/Adres/KodKraju is %q, aga reads only %q", country, "PL"))
	}
	s.Address = addr
	s.Contact = r.contact("Podmiot1/DaneKontaktowe", p.DaneKontaktowe)
	return s
}

// contact reads the one DaneKontaktowe aga writes; nil without one or when
// it is empty
func (r *reader) contact(path string, list []rKontakt) *Contact {
	if len(list) == 0 || !r.count(path, len(list), 0, 1) {
		return nil
	}
	c := &Contact{Email: r.optional(path+"/Email", list[0].Email), Phone: r.optional(path+"/Telefon", list[0].Telefon)}
	if c.Email == "" && c.Phone == "" {
		return nil
	}
	return c
}

func (r *reader) buyer(list []rPodmiot2) books.Buyer { return r.buyerOf(list).books() }

// buyerOf reads the buyer aga writes, with its address lines
func (r *reader) buyerOf(list []rPodmiot2) Buyer {
	var buyer Buyer
	p, ok := first(r, "Faktura/Podmiot2", list)
	if !ok {
		return buyer
	}
	buyer = r.party("Podmiot2", p.DaneIdentyfikacyjne, p.Adres)
	r.fixed("Podmiot2/JST", p.JST, strconv.Itoa(no))
	r.fixed("Podmiot2/GV", p.GV, strconv.Itoa(no))
	return buyer
}

// party reads a buyer's identification, as aga writes one: its NIP, its EU
// VAT ID, the tax ID of a buyer outside the EU (KodKraju and NrID), or none
// (BrakID), whose country is its address's; and its address
func (r *reader) party(path string, ids []rDane2, addresses []rAdres) Buyer {
	var buyer Buyer
	idCountry := ""
	if d, ok := first(r, path+"/DaneIdentyfikacyjne", ids); ok {
		id := path + "/DaneIdentyfikacyjne/"
		switch {
		case len(d.NIP) > 0 && len(d.KodUE) == 0 && len(d.NrVatUE) == 0:
			buyer.Country = "PL"
			buyer.NIP = r.text(id+"NIP", d.NIP)
		case len(d.NrID) > 0:
			idCountry = r.optional(id+"KodKraju", d.KodKraju)
			buyer.TaxID = r.text(id+"NrID", d.NrID)
		case len(d.BrakID) > 0:
			r.fixed(id+"BrakID", d.BrakID, strconv.Itoa(yes))
		default:
			buyer.Country = r.text(id+"KodUE", d.KodUE)
			buyer.VATID = buyer.Country + r.text(id+"NrVatUE", d.NrVatUE)
		}
		buyer.Name = r.text(id+"Nazwa", d.Nazwa)
	}
	country, addr := r.address(path+"/Adres", addresses)
	switch {
	case buyer.NIP == "" && buyer.VATID == "":
		buyer.Country = country
		if idCountry != "" && idCountry != country {
			r.fail(i18n.M("%s/DaneIdentyfikacyjne/KodKraju %s differs from %s/Adres/KodKraju %s", path, idCountry, path, country))
		}
	case country != "" && buyer.Country != "" && country != buyer.Country:
		r.fail(i18n.M("%s/Adres/KodKraju %s differs from the VAT prefix %s", path, country, buyer.Country))
	}
	buyer.Address = addr
	return buyer
}

func (r *reader) address(path string, list []rAdres) (string, Address) {
	a, ok := first(r, path, list)
	if !ok {
		return "", Address{}
	}
	return r.text(path+"/KodKraju", a.KodKraju), Address{
		Line1: r.text(path+"/AdresL1", a.AdresL1),
		Line2: r.optional(path+"/AdresL2", a.AdresL2),
	}
}

// annotations must be exactly the ones aga writes for an ordinary service:
// with reverse charge, or to a Polish buyer, which may carry "mechanizm
// podzielonej płatności" (P_18A); it returns "metoda kasowa" and that mark
func (r *reader) annotations(list []rAdnotacje) (*bool, bool) {
	a, ok := first(r, "Fa/Adnotacje", list)
	if !ok {
		return nil, false
	}
	yesText, noText := strconv.Itoa(yes), strconv.Itoa(no)
	cash := r.cashAccounting(a.P16)
	r.fixed("Fa/Adnotacje/P_17", a.P17, noText)
	split := false
	if r.domestic || r.exempt {
		r.fixed("Fa/Adnotacje/P_18", a.P18, noText)
		switch v := r.text("Fa/Adnotacje/P_18A", a.P18A); v {
		case yesText:
			split = true
		case noText:
		default:
			r.fail(i18n.M("Fa/Adnotacje/P_18A is %q, expected 1 or 2", v))
		}
	} else {
		r.fixed("Fa/Adnotacje/P_18", a.P18, yesText)
		r.fixed("Fa/Adnotacje/P_18A", a.P18A, noText)
	}
	if r.exempt {
		r.fixed("Fa/Adnotacje/Zwolnienie/P_19", a.P19, yesText)
		r.basis = r.text("Fa/Adnotacje/Zwolnienie/P_19A", a.P19A)
		if len(a.P19N) > 0 {
			r.fail(i18n.M("Fa/Adnotacje/Zwolnienie/P_19N is on an invoice exempt from VAT"))
		}
	} else {
		r.fixed("Fa/Adnotacje/Zwolnienie/P_19N", a.P19N, yesText)
		if len(a.P19) > 0 || len(a.P19A) > 0 {
			r.fail(i18n.M("Fa/Adnotacje/Zwolnienie/P_19 is on an invoice aga writes without an exemption"))
		}
	}
	r.fixed("Fa/Adnotacje/NoweSrodkiTransportu/P_22N", a.P22N, yesText)
	r.fixed("Fa/Adnotacje/P_23", a.P23, noText)
	r.fixed("Fa/Adnotacje/PMarzy/P_PMarzyN", a.PMarzyN, yesText)
	return cash, split
}

// cashAccounting reads P_16, "metoda kasowa": 1 yes, 2 no
func (r *reader) cashAccounting(values []string) *bool {
	v := r.text("Fa/Adnotacje/P_16", values)
	switch v {
	case "":
		return nil
	case strconv.Itoa(yes), strconv.Itoa(no):
		cash := v == strconv.Itoa(yes)
		return &cash
	}
	r.fail(i18n.M("Fa/Adnotacje/P_16 is %q, expected 1 or 2", v))
	return nil
}

func (r *reader) items(rows []rFaWiersz) []books.InvoiceItem {
	if !r.count("Fa/FaWiersz", len(rows), 1, len(rows)) {
		return nil
	}
	var items []books.InvoiceItem
	for i, row := range rows {
		items = append(items, r.row(i, row))
	}
	return items
}

// row reads FaWiersz number i+1: its number, rate, item and net amount
func (r *reader) row(i int, row rFaWiersz) books.InvoiceItem {
	path := "Fa/FaWiersz[" + strconv.Itoa(i+1) + "]"
	if nr := r.text(path+"/NrWierszaFa", row.NrWierszaFa); nr != "" && nr != strconv.Itoa(i+1) {
		r.fail(i18n.M("%s/NrWierszaFa is %s, expected %d", path, nr, i+1))
	}
	item := books.InvoiceItem{
		Name:     r.text(path+"/P_7", row.P7),
		Unit:     r.optional(path+"/P_8A", row.P8A),
		Quantity: books.NewFraction(r.decimal(path+"/P_8B", row.P8B)),
		NetPrice: books.NewMoney(r.money(path+"/P_9A", row.P9A)),
	}
	if r.domestic {
		switch rate := r.text(path+"/P_12", row.P12); rate {
		case "23", "8", "5":
			item.VATRate = rate
		default:
			r.fail(i18n.M("%s/P_12 is %q: aga writes a domestic line at 23, 8 or 5", path, rate))
		}
		switch v := r.optional(path+"/P_12_Zal_15", row.P12Zal15); v {
		case "":
		case strconv.Itoa(yes):
			item.Annex15 = true
		default:
			r.fail(i18n.M("%s/P_12_Zal_15 is %q, expected 1", path, v))
		}
	} else {
		rate := "np " + r.np
		if r.exempt {
			rate = rateExempt
		}
		r.fixed(path+"/P_12", row.P12, rate)
		if len(row.P12Zal15) > 0 {
			r.fail(i18n.M("%s/P_12_Zal_15 is on a line of an invoice not taxed in Poland", path))
		}
	}
	amount := r.money(path+"/P_11", row.P11)
	if want := LineAmount(item); !amount.Equal(want) {
		r.fail(i18n.M("%s/P_11 %s is not round(P_8B × P_9A, 2) = %s", path, amount.StringFixed(2), want.StringFixed(2)))
	}
	return item
}

func (r *reader) date(path string, values []string) books.Date {
	s := r.text(path, values)
	if s == "" {
		return books.Date{}
	}
	d, err := books.ParseDate(s)
	if err != nil {
		r.fail(i18n.M("%s %q is not a date", path, s))
	}
	return d
}

func (r *reader) decimal(path string, values []string) decimal.Decimal {
	s := r.text(path, values)
	if s == "" {
		return decimal.Zero
	}
	d, err := decimal.NewFromString(s)
	if err != nil {
		r.fail(i18n.M("%s %q is not a number", path, s))
	}
	return d
}

// money is a decimal with at most 2 decimal places, as books.Money holds it
func (r *reader) money(path string, values []string) decimal.Decimal {
	d := r.decimal(path, values)
	if !d.Equal(d.Round(2)) {
		r.fail(i18n.M("%s %s has more than 2 decimal places", path, d))
	}
	return d
}
