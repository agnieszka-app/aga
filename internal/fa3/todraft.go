package fa3

import (
	"slices"
	"strconv"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/i18n"
)

// ToDraft reads what a new draft can reuse from an FA(3) invoice, also one
// issued by another program: seller, buyer, items, currency and payment, plus
// the number and dates, which `fa draft` replaces. Unlike Parse it skips
// elements it does not use and takes the first of repeated ones; skipped
// lists them. A buyer with a NIP makes a domestic draft, whose rows carry
// their Polish rates (23, 8 or 5) and annex 15 marks; a buyer with an EU VAT
// ID an np II one, a buyer outside the EU with its tax ID or none (NrID,
// BrakID) an np I one, each with its rows not taxed in Poland: the invoice is
// not one aga issues otherwise
func ToDraft(data []byte) (Draft, []string, error) {
	if IsCorrectionXML(data) {
		return Draft{}, nil, i18n.NewError("the FA(3) XML is a correction invoice (KOR); a new draft is made from an invoice")
	}
	unknown, err := scan(data, draftPaths, false)
	if err != nil {
		return Draft{}, nil, err
	}
	f, err := decodeSubset(data)
	if err != nil {
		return Draft{}, nil, err
	}

	r := &reader{lenient: true}
	d := r.draft(f)
	if len(r.problems) > 0 {
		return Draft{}, nil, i18n.Errorf("the FA(3) XML cannot be cloned into a draft:\n  %s", strings.Join(r.problems, "\n  "))
	}
	// the rate and the account for the VAT are read only on a Polish invoice
	// in another currency; elsewhere they are skipped as any other element
	var used []string
	if d.ExchangeRate != nil {
		used = append(used, lineRatePath)
	}
	if d.Payment.VATAccount != nil {
		used = append(used, accountDescriptionPath)
	}
	unknown = withoutStrings(unknown, used...)
	if d.PolishVAT() {
		// a domestic draft carries its VAT per rate, gross and split payment,
		// computed from its rows as every draft writer computes them, in
		// another currency at the rate its lines print
		d.ComputeDomestic()
		if d.SplitPayment {
			d.VATInPLN = false // split payment implies it
		}
	}
	return d, append(unknown, r.ignored...), nil
}

// draftPaths are the paths ToDraft reads: those aga writes, and a domestic
// invoice's buyer NIP, annex 15 marks and VAT per rate, which a draft
// computes again from its rows
var draftPaths = withPaths(withoutPaths(subsetPaths, lineRatePath, accountDescriptionPath),
	"Faktura/Podmiot2/DaneIdentyfikacyjne/NIP",
	"Faktura/Fa/P_13_7",
	"Faktura/Fa/P_13_8",
	"Faktura/Fa/FaWiersz/P_12_Zal_15",
	"Faktura/Fa/P_13_1", "Faktura/Fa/P_14_1",
	"Faktura/Fa/P_13_2", "Faktura/Fa/P_14_2",
	"Faktura/Fa/P_13_3", "Faktura/Fa/P_14_3",
)

// the paths ToDraft reads only on a Polish invoice in another currency
const (
	lineRatePath           = "Faktura/Fa/FaWiersz/KursWaluty"
	accountDescriptionPath = "Faktura/Fa/Platnosc/RachunekBankowy/OpisRachunku"
)

// withoutPaths is set without paths
func withoutPaths(set map[string]bool, paths ...string) map[string]bool {
	out := map[string]bool{}
	for p := range set {
		out[p] = true
	}
	for _, p := range paths {
		delete(out, p)
	}
	return out
}

// withoutStrings is list without the strings of drop
func withoutStrings(list []string, drop ...string) []string {
	var out []string
	for _, s := range list {
		if !slices.Contains(drop, s) {
			out = append(out, s)
		}
	}
	return out
}

func (r *reader) draft(f rFaktura) Draft {
	d := Draft{Schema: SchemaDraft, VATTreatment: books.VATReverseCharge}
	if p, ok := first(r, "Faktura/Podmiot1", f.Podmiot1); ok {
		if id, ok := first(r, "Podmiot1/DaneIdentyfikacyjne", p.DaneIdentyfikacyjne); ok {
			d.Seller.NIP = r.text("Podmiot1/DaneIdentyfikacyjne/NIP", id.NIP)
			d.Seller.Name = r.text("Podmiot1/DaneIdentyfikacyjne/Nazwa", id.Nazwa)
		}
		_, d.Seller.Address = r.address("Podmiot1/Adres", p.Adres)
		d.Seller.Contact = r.contact("Podmiot1/DaneKontaktowe", p.DaneKontaktowe)
	}
	if p, ok := first(r, "Faktura/Podmiot2", f.Podmiot2); ok {
		idCountry := ""
		if id, ok := first(r, "Podmiot2/DaneIdentyfikacyjne", p.DaneIdentyfikacyjne); ok {
			switch {
			case len(id.NIP) > 0 && len(id.KodUE) == 0:
				d.VATTreatment = books.VATDomestic
				d.Buyer.Country = "PL"
				d.Buyer.NIP = r.text("Podmiot2/DaneIdentyfikacyjne/NIP", id.NIP)
			case len(id.KodUE) > 0:
				d.Buyer.Country = r.text("Podmiot2/DaneIdentyfikacyjne/KodUE", id.KodUE)
				d.Buyer.VATID = d.Buyer.Country + r.text("Podmiot2/DaneIdentyfikacyjne/NrVatUE", id.NrVatUE)
			case len(id.NrID) > 0:
				idCountry = r.optional("Podmiot2/DaneIdentyfikacyjne/KodKraju", id.KodKraju)
				d.Buyer.TaxID = r.text("Podmiot2/DaneIdentyfikacyjne/NrID", id.NrID)
			case len(id.BrakID) == 0:
				r.fail(i18n.M("the buyer has no NIP, EU VAT ID or other tax ID, and no BrakID (Podmiot2/DaneIdentyfikacyjne)"))
			}
			d.Buyer.Name = r.text("Podmiot2/DaneIdentyfikacyjne/Nazwa", id.Nazwa)
		}
		// the buyer's address is optional in FA(3); the draft check asks for it
		country := ""
		if len(p.Adres) > 0 {
			country, d.Buyer.Address = r.address("Podmiot2/Adres", p.Adres)
		}
		if d.Buyer.Country == "" {
			// np I: the country of the buyer's tax ID, else of its address
			d.Buyer.Country = idCountry
			if d.Buyer.Country == "" {
				d.Buyer.Country = country
			}
		}
	}

	fa, ok := first(r, "Faktura/Fa", f.Fa)
	if !ok {
		return d
	}
	d.Currency = r.text("Fa/KodWaluty", fa.KodWaluty)
	if d.VATTreatment == books.VATDomestic && len(fa.P13_7) > 0 {
		// to a Polish buyer, exempt under art. 113
		d.VATTreatment = books.VATExempt
	}
	if len(fa.Adnotacje) > 0 {
		a, _ := first(r, "Fa/Adnotacje", fa.Adnotacje)
		if len(a.P16) > 0 {
			d.CashAccounting = r.cashAccounting(a.P16)
		}
		if d.Exempt() && len(a.P19A) > 0 {
			d.ExemptionBasis = r.text("Fa/Adnotacje/Zwolnienie/P_19A", a.P19A)
		}
	}
	d.IssueDate = r.date("Fa/P_1", fa.P1)
	d.Number = r.text("Fa/P_2", fa.P2)
	if len(fa.OkresFa) > 0 {
		okres, _ := first(r, "Fa/OkresFa", fa.OkresFa)
		d.ServicePeriod = books.Period{From: r.date("Fa/OkresFa/P_6_Od", okres.Od), To: r.date("Fa/OkresFa/P_6_Do", okres.Do)}
	}
	if r.count("Fa/FaWiersz", len(fa.FaWiersz), 1, len(fa.FaWiersz)) {
		for i, row := range fa.FaWiersz {
			path := "Fa/FaWiersz[" + strconv.Itoa(i+1) + "]"
			item := books.InvoiceItem{
				Name:     r.text(path+"/P_7", row.P7),
				Unit:     r.optional(path+"/P_8A", row.P8A),
				Quantity: books.NewFraction(r.decimal(path+"/P_8B", row.P8B)),
				NetPrice: books.NewMoney(r.money(path+"/P_9A", row.P9A)),
			}
			if d.VATTreatment == books.VATDomestic {
				switch rate := r.text(path+"/P_12", row.P12); rate {
				case "23", "8", "5":
					item.VATRate = rate
				default:
					r.fail(i18n.M("%s/P_12 is %q: aga invoices a Polish buyer at 23, 8 or 5", path, rate))
				}
				item.Annex15 = r.optional(path+"/P_12_Zal_15", row.P12Zal15) == "1"
			} else if d.Exempt() {
				r.fixed(path+"/P_12", row.P12, rateExempt)
			} else {
				r.fixed(path+"/P_12", row.P12, "np "+d.NPKind())
			}
			d.Items = append(d.Items, item)
		}
	}
	if len(fa.Platnosc) > 0 {
		p, _ := first(r, "Fa/Platnosc", fa.Platnosc)
		if len(p.TerminPlatnosci) > 0 {
			t, _ := first(r, "Fa/Platnosc/TerminPlatnosci", p.TerminPlatnosci)
			if len(t.Termin) > 0 {
				d.Payment.DueDate = r.date("Fa/Platnosc/TerminPlatnosci/Termin", t.Termin)
			}
		}
		accounts := p.RachunekBankowy
		if d.PolishVAT() && d.Currency != "PLN" && len(accounts) == 2 && len(accounts[1].OpisRachunku) > 0 && vatAccountDescriptions[token(accounts[1].OpisRachunku[0])] {
			// the PLN account for the VAT, as aga writes it
			v := accounts[1]
			d.Payment.VATAccount = &Account{BankAccount: strings.ReplaceAll(r.text("Fa/Platnosc/RachunekBankowy[2]/NrRB", v.NrRB), " ", ""),
				SWIFT: r.optional("Fa/Platnosc/RachunekBankowy[2]/SWIFT", v.SWIFT), BankName: r.optional("Fa/Platnosc/RachunekBankowy[2]/NazwaBanku", v.NazwaBanku)}
			d.VATInPLN = true
			accounts = accounts[:1]
		}
		if len(accounts) > 0 {
			a, _ := first(r, "Fa/Platnosc/RachunekBankowy", accounts)
			d.Payment.BankAccount = strings.ReplaceAll(r.text("Fa/Platnosc/RachunekBankowy/NrRB", a.NrRB), " ", "")
			d.Payment.SWIFT = r.optional("Fa/Platnosc/RachunekBankowy/SWIFT", a.SWIFT)
			d.Payment.BankName = r.optional("Fa/Platnosc/RachunekBankowy/NazwaBanku", a.NazwaBanku)
		}
	}
	if d.PolishVAT() && d.Currency != "PLN" {
		// the rate the lines print: the first line's, as the draft has one
		for _, row := range fa.FaWiersz {
			if len(row.KursWaluty) > 0 {
				v := books.NewRate(r.decimal("Fa/FaWiersz/KursWaluty", row.KursWaluty[:1]))
				d.ExchangeRate = &v
				break
			}
		}
	}
	return d
}
