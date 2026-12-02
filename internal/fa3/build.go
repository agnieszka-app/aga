package fa3

import (
	"bytes"
	"encoding/xml"
	"strings"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/nip"
)

// Build writes the draft as FA(3) XML. generatedAt goes to DataWytworzeniaFa
// (in UTC, whole seconds), systemInfo to SystemInfo. Text is written as the
// schema's xsd:token reads it: trimmed, with runs of whitespace collapsed
func Build(d Draft, generatedAt time.Time, systemInfo string) ([]byte, error) {
	if probs := d.Validate(); len(probs) > 0 {
		var msgs []string
		for _, p := range probs {
			msgs = append(msgs, books.ProblemText(p))
		}
		return nil, i18n.Errorf("invalid draft:\n  %s", strings.Join(msgs, "\n  "))
	}

	// validated above, so the NIP is valid; this only normalizes it
	seller, err := nip.Validate(d.Seller.NIP)
	if err != nil {
		return nil, err
	}
	total := d.NetTotal()
	if d.Correction != nil {
		total = d.Difference()
	}
	due := total
	if d.Correction != nil {
		due = d.GrossDifference()
	}
	inv := xFaktura{
		Xmlns: Namespace,
		Naglowek: xNaglowek{
			KodFormularza:     xKodFormularza{KodSystemowy: formSystem, WersjaSchemy: formVersion, Value: formCode},
			WariantFormularza: formVariant,
			DataWytworzeniaFa: generatedAt.UTC().Truncate(time.Second).Format(time.RFC3339),
			SystemInfo:        token(systemInfo),
		},
		Podmiot1: xPodmiot1{
			PrefiksPodatnika:    "PL",
			DaneIdentyfikacyjne: xDane1{NIP: seller, Nazwa: token(d.Seller.Name)},
			Adres:               address("PL", d.Seller.Address),
			DaneKontaktowe:      contact(d.Seller.Contact),
		},
		Podmiot2: xPodmiot2{
			DaneIdentyfikacyjne: buyerID(d.Buyer),
			Adres:               address(d.Buyer.Country, d.Buyer.Address),
			JST:                 no,
			GV:                  no,
		},
		Fa: xFa{
			KodWaluty: d.Currency,
			P1:        d.IssueDate.String(),
			P2:        token(d.Number),
			OkresFa:   xOkresFa{Od: d.ServicePeriod.From.String(), Do: d.ServicePeriod.To.String()},
			P13_9:     total.StringFixed(2),
			P15:       total.StringFixed(2),
			Adnotacje: xAdnotacje{
				P16: choice(*d.CashAccounting), P17: no, P18: yes, P18A: no,
				Zwolnienie: xZwolnienie{P19N: yes}, P22N: yes, P23: no, PMarzyN: yes,
			},
			RodzajFaktury: invoiceType,
		},
	}
	rate := rateNotTaxed
	switch {
	case d.PolishVAT():
		domestic(&inv, d)
	case d.Exempt():
		// exempt under art. 113: the net as P_13_7, no reverse charge, no
		// metoda kasowa, the provision as P_19A
		rate, inv.Fa.P13_7, inv.Fa.P13_9 = rateExempt, inv.Fa.P13_9, ""
		inv.Fa.Adnotacje.P16, inv.Fa.Adnotacje.P18 = no, no
		inv.Fa.Adnotacje.Zwolnienie = xZwolnienie{P19: yes, P19A: d.exemptionBasis()}
	case d.NPKind() == books.NPI:
		// services outside Poland to a buyer outside the EU: P_13_8, still
		// "odwrotne obciążenie" (P_18), as the buyer settles the tax
		rate, inv.Fa.P13_8, inv.Fa.P13_9 = rateNPI, inv.Fa.P13_9, ""
	}
	if d.Correction == nil || due.IsPositive() {
		inv.Fa.Platnosc = &xPlatnosc{
			Termin:         d.Payment.DueDate.String(),
			FormaPlatnosci: paymentTransfer,
			RachunekBankowy: []xRachunek{{
				NrRB:       d.Payment.BankAccount,
				SWIFT:      d.Payment.SWIFT,
				NazwaBanku: token(d.Payment.BankName),
			}},
		}
		if a := d.Payment.VATAccount; a != nil {
			// the PLN account for the VAT, second, in Polish whatever the
			// copy's language, as P_16 and P_18A are
			inv.Fa.Platnosc.RachunekBankowy = append(inv.Fa.Platnosc.RachunekBankowy, xRachunek{
				NrRB: a.BankAccount, SWIFT: a.SWIFT, NazwaBanku: token(a.BankName), OpisRachunku: vatAccountDescription,
			})
		}
	}
	if d.Correction == nil {
		for _, item := range d.Items {
			inv.Fa.FaWiersz = append(inv.Fa.FaWiersz, row(len(inv.Fa.FaWiersz)+1, item, rate, false))
		}
	} else {
		correction(&inv.Fa, d, rate)
	}
	if r := d.vatRate(); d.PolishVAT() && r != nil {
		for i := range inv.Fa.FaWiersz {
			inv.Fa.FaWiersz[i].KursWaluty = r.Text()
		}
	}

	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	enc := xml.NewEncoder(&buf)
	enc.Indent("", "  ")
	if err := enc.Encode(inv); err != nil {
		return nil, i18n.Errorf("write the FA(3) XML: %w", err)
	}
	buf.WriteByte('\n')
	return buf.Bytes(), nil
}

// domestic makes inv an invoice to a Polish buyer: the net and VAT
// per rate (P_13_1/P_14_1 at 23%, _2 at 8%, _3 at 5%), the gross as P_15,
// no reverse charge, and "mechanizm podzielonej płatności" when the draft
// says so
func domestic(inv *xFaktura, d Draft) {
	fa := &inv.Fa
	fa.P13_9 = ""
	figures, gross := d.VAT, d.GrossTotal.StringFixed(2)
	if d.Correction != nil {
		// a correction prints the differences, every rate before or after it
		// also when its difference is zero
		figures, gross = d.VATDelta(), d.GrossDifference().StringFixed(2)
	}
	for _, r := range figures {
		net, vat, pln := r.Net.StringFixed(2), r.VAT.StringFixed(2), ""
		if r.VATPLN != nil {
			pln = r.VATPLN.StringFixed(2)
		}
		switch r.Rate {
		case "23":
			fa.P13_1, fa.P14_1, fa.P14_1W = net, vat, pln
		case "8":
			fa.P13_2, fa.P14_2, fa.P14_2W = net, vat, pln
		case "5":
			fa.P13_3, fa.P14_3, fa.P14_3W = net, vat, pln
		}
	}
	fa.P15 = gross
	fa.Adnotacje.P18, fa.Adnotacje.P18A = no, choice(d.SplitPayment)
}

// vatAccountDescription is the OpisRachunku aga writes for the PLN account of
// a Polish invoice in another currency whose VAT is payable in PLN. It is a
// stored format: invoices stay in KSeF, so every wording aga ever wrote is in
// vatAccountDescriptions, which Parse takes
const vatAccountDescription = "VAT w PLN"

// vatAccountDescriptions are every OpisRachunku aga has written for the PLN
// account of the VAT
var vatAccountDescriptions = map[string]bool{vatAccountDescription: true}

// buyerID is the buyer's DaneIdentyfikacyjne: its NIP, its EU VAT ID as
// KodUE and NrVatUE, the tax ID of a buyer outside the EU as KodKraju and
// NrID, or BrakID without one
func buyerID(b Buyer) xDane2 {
	id := xDane2{Nazwa: token(b.Name)}
	switch {
	case b.NIP != "":
		id.NIP = b.NIP
	case b.VATID != "":
		id.KodUE, id.NrVatUE = b.Country, strings.TrimPrefix(b.VATID, b.Country)
	case b.TaxID != "":
		id.KodKraju, id.NrID = b.Country, b.TaxID
	default:
		id.BrakID = yes
	}
	return id
}

// row is FaWiersz number n of item, at rate when it has no Polish one
// (np I or np II); before marks the row before a correction
func row(n int, item books.InvoiceItem, rate string, before bool) xFaWiersz {
	r := xFaWiersz{
		NrWierszaFa: n,
		P7:          token(item.Name),
		P8A:         token(item.Unit),
		P8B:         item.Quantity.String(),
		P9A:         item.NetPrice.StringFixed(2),
		P11:         LineAmount(item).StringFixed(2),
		P12:         rate,
	}
	if item.VATRate != "" {
		r.P12 = item.VATRate
	}
	if item.Annex15 {
		r.P12Zal15 = yes
	}
	if before {
		r.StanPrzed = yes
	}
	return r
}

// typKorekty is TypKorekty of a cause: when the correction counts in the VAT
// records; nothing for a correction of text
var typKorekty = map[string]int{books.CauseMistake: 1, books.CauseLater: 2}

// correction writes the elements of a correction invoice into fa: why, of
// which invoice, the buyer before when it changed, and each changed item as a
// row before and a row after
func correction(fa *xFa, d Draft, rate string) {
	c := d.Correction
	fa.RodzajFaktury = correctionType
	fa.PrzyczynaKorekty = token(c.Reason)
	fa.TypKorekty = d.CorrectionTypKorekty()
	fa.DaneFaKorygowanej = &xDaneFaKorygowanej{
		DataWyst:   c.Corrects.IssueDate.String(),
		Nr:         token(c.Corrects.Number),
		NrKSeF:     yes,
		NrKSeFFaKo: c.Corrects.KSeFNumber,
	}
	if b := c.BuyerBefore; b != nil {
		fa.Podmiot2K = &xPodmiot2K{DaneIdentyfikacyjne: buyerID(*b), Adres: address(b.Country, b.Address)}
	}
	for _, n := range d.ChangedItems() {
		fa.FaWiersz = append(fa.FaWiersz, row(len(fa.FaWiersz)+1, c.ItemsBefore[n-1], rate, true))
		fa.FaWiersz = append(fa.FaWiersz, row(len(fa.FaWiersz)+1, d.Items[n-1], rate, false))
	}
}

func address(country string, a Address) xAdres {
	return xAdres{KodKraju: country, AdresL1: token(a.Line1), AdresL2: token(a.Line2)}
}

// contact is DaneKontaktowe, absent without a contact
func contact(c *Contact) *xKontakt {
	if c == nil {
		return nil
	}
	return &xKontakt{Email: token(c.Email), Telefon: token(c.Phone)}
}

// choice is the schema's TWybor1_2: 1 for yes, 2 for no
func choice(b bool) int {
	if b {
		return yes
	}
	return no
}

// token trims s and collapses runs of whitespace, as xsd:token does
func token(s string) string { return strings.Join(strings.Fields(s), " ") }
