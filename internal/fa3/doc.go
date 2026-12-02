// Package fa3 builds, validates and reads FA(3) structured invoices (the KSeF
// "e-Faktura" XML) for the cases aga issues: services billed to a business
// buyer in another EU country, with VAT reverse charged (np II: place of
// supply outside Poland, art. 28b and art. 100 ust. 1 pkt 4 ustawy o VAT);
// services billed to a business outside the EU (np I: art. 28b, marked below
// "np I:"), both in any currency NBP publishes in table A; and services
// billed in PLN to a business seated in Poland, at 23, 8 or 5% (a domestic
// invoice, marked below "domestic:").
//
// The mapping below was checked on 2026-10-09 against the element order,
// occurrence bounds and documentation of the official schema in schemas/fa3
// (schemat.xsd, FA (3) 1-0E), and against an invoice of this kind issued
// through inFakt (testdata/real/infakt.xml, anonymized). Elements not listed
// are never written, and the strict reader rejects them.
//
//	Faktura
//	  Naglowek
//	    KodFormularza            FA (kodSystemowy "FA (3)", wersjaSchemy "1-0E")
//	    WariantFormularza        3
//	    DataWytworzeniaFa        generation time (UTC)
//	    SystemInfo               aga <version>
//	  Podmiot1                   seller
//	    PrefiksPodatnika         PL: art. 97 ust. 10 pkt 3, services of art. 100 ust. 1 pkt 4
//	    DaneIdentyfikacyjne      NIP, Nazwa
//	    Adres                    KodKraju PL, AdresL1, AdresL2?
//	    DaneKontaktowe?          Email?, Telefon?: the draft's seller.contact
//	  Podmiot2                   buyer
//	    DaneIdentyfikacyjne      KodUE (VAT prefix), NrVatUE (VAT ID without the prefix), Nazwa;
//	                             np I: KodKraju and NrID (its own tax ID), or BrakID 1
//	                             without one, Nazwa; domestic: NIP, Nazwa
//	    Adres                    KodKraju (buyer country), AdresL1, AdresL2?
//	    JST                      2 (not a subordinate unit of a local government)
//	    GV                       2 (not a member of a VAT group)
//	  Fa
//	    KodWaluty                a code of TKodWaluty in NBP's table A, not XDR; np: no
//	                             KursWaluty, as there is no Polish VAT; domestic: PLN,
//	                             or another currency with P_14_xW and KursWaluty
//	    P_1                      issue date
//	    P_2                      invoice number
//	    OkresFa                  P_6_Od, P_6_Do: the service period
//	    P_13_9                   net total of art. 100 ust. 1 pkt 4 services; np I: P_13_8,
//	                             the net of services supplied outside Poland, instead
//	                             domestic: none; P_13_1/P_14_1 (23%), P_13_2/P_14_2 (8%),
//	                             P_13_3/P_14_3 (5%) for each rate on the lines: the rate's
//	                             line nets summed, its VAT that times the rate, rounded once;
//	                             in another currency P_14_1W .. P_14_3W beside, the VAT
//	                             × KursWaluty rounded
//	    P_15                     amount due, equal to P_13_9 or P_13_8 (no VAT); domestic: the gross
//	    Adnotacje
//	      P_16                   1 or 2: "metoda kasowa", from the draft's cash_accounting;
//	                             normally 2: the cash method (art. 21) does not cover
//	                             services taxed in the buyer's country (art. 28b), and the
//	                             schema ties P_16 to art. 19a ust. 5 pkt 1 or art. 21 ust. 1;
//	                             domestic: 1 when the books settle VAT by the cash method in
//	                             the month the service ends
//	      P_17                   2 (no self-billing)
//	      P_18                   1 ("odwrotne obciążenie": the buyer accounts for the VAT,
//	                             on np I too, a question for the accountant); domestic: 2
//	      P_18A                  2 (no split payment: services outside annex 15); domestic:
//	                             1 with a line of annex 15 and a gross above 15,000 PLN
//	      Zwolnienie/P_19N       1 (no exemption)
//	      NoweSrodkiTransportu/P_22N  1 (no new means of transport)
//	      P_23                   2 (no simplified triangular procedure)
//	      PMarzy/P_PMarzyN       1 (no margin scheme)
//	    RodzajFaktury            VAT
//	    FaWiersz (1..n)
//	      NrWierszaFa            1-based line number
//	      P_7                    item name
//	      P_8A                   unit, when given (optional)
//	      P_8B                   quantity (TIlosci: up to 6 decimals)
//	      P_9A                   net unit price (books.Money: up to 2 decimals, the schema allows 8)
//	      P_11                   net line amount, round(P_8B * P_9A, 2)
//	      P_12                   "np II" (not taxed in Poland, art. 100 ust. 1 pkt 4 services);
//	                             np I: "np I"; domestic: 23, 8 or 5
//	      P_12_Zal_15            domestic: 1 on a service of annex 15 to the VAT act
//	      KursWaluty             domestic in another currency than PLN: the rate its
//	                             VAT is converted at, the same on every line (6
//	                             decimals at most)
//	    Platnosc
//	      TerminPlatnosci/Termin due date
//	      FormaPlatnosci         6 (przelew, bank transfer)
//	      RachunekBankowy        NrRB: the account (10 to 34 characters, no spaces),
//	                             SWIFT and NazwaBanku when given; domestic in another
//	                             currency with its VAT payable in PLN (vat_in_pln, or
//	                             P_18A): a second, the PLN account for the VAT, with
//	                             OpisRachunku "VAT w PLN"
//
// # Corrections
//
// A draft with a correction block is a correction invoice (faktura
// korygująca, art. 106j ustawy o VAT) of an invoice in KSeF. Every element
// above holds the state after the correction (P_1 and P_2 are the
// correction's, OkresFa the original's), apart from these:
//
//	Fa
//	  P_13_9 (np I: P_13_8),   the difference: the items after less the items before
//	  P_15
//	  RodzajFaktury            KOR
//	  PrzyczynaKorekty         the reason
//	  TypKorekty               1 for a mistake (the original's period), 2 for a
//	                           change agreed later (the correction's); absent when
//	                           only text changes
//	  DaneFaKorygowanej        DataWystFaKorygowanej, NrFaKorygowanej, NrKSeF 1,
//	                           NrKSeFFaKorygowanej: the original
//	  Podmiot2K                the buyer before a correction of its name or
//	                           address; its VAT ID, tax ID and country never
//	                           change (a wrong one is corrected to zero and
//	                           invoiced anew)
//	  FaWiersz                 each changed item twice, in item order: the row
//	                           before (StanPrzed 1), then the row after; an item
//	                           corrected to zero has P_8B 0 and P_11 0.00
//	  Platnosc                 only when the difference is positive
//
// Greece is not supported, as np II or np I: its VAT prefix (KodUE) is EL
// while its country code (KodKraju) is GR, and the books require the VAT ID to
// start with the country.
//
// Text elements are xsd:token, so a validator collapses runs of whitespace;
// aga trims and collapses names and addresses before writing them, so the
// XML says exactly what the reader gets back.
//
// # Sales issued elsewhere
//
// ReadSale reads a sale another program issued (inFakt, say), as KSeF keeps
// it, into sale-invoice/v1: services taxed in the buyer's country (np II) to
// an EU VAT ID, in any currency. saleLabels gives every element and attribute
// path of FA(3) 1-0E one label, and TestSaleLabelsCoverTheSchema walks
// schemat.xsd so none is missing; a path the schema lacks is refused:
//
//	read      what the books take, each element on its own path: the seller
//	          (Podmiot1 NIP, Nazwa, Adres), the buyer (Podmiot2 KodUE, NrVatUE,
//	          Nazwa, Adres when given), KodWaluty, P_1, P_2, the service period
//	          (OkresFa, else P_6, else the one date of the lines, each its P_6A
//	          or P_1), the lines (P_7, P_8A, P_8B, P_9A, P_10, P_11, P_12 np II),
//	          P_13_9 and P_15 (both the sum of the lines), RodzajFaktury VAT,
//	          the annotations of a reverse-charge service, the latest
//	          TerminPlatnosci/Termin and the first NrRB, Podmiot3/Rola
//	refused   with a reason, the element and all under it: amounts other than
//	          P_13_9, correction elements, advances, Rozliczenie, excise, FP,
//	          JPK_V7M markers (TP, GTU, Procedura), VAT on a line, OSS, annex 15
//	          goods, an exemption, new means of transport, the margin scheme, a
//	          buyer identified other than by an EU VAT ID; by value: a rate
//	          other than np II, a KodUE outside the EU without Poland and
//	          Greece, a line with P_11 of zero or less, Podmiot3 with Rola 4 (an
//	          additional buyer), P_17, P_18, P_18A and P_23 other than a
//	          reverse-charge service's
//	shown     ignored, but named in the booking preview: Stopka, Zalacznik,
//	          Podmiot3 in other roles, PodmiotUpowazniony, DodatkowyOpis,
//	          WarunkiTransakcji, Zamowienie, WZ, payments marked as made, Skonto
//	silent    ignored: technical or derived values (DataWytworzeniaFa, the
//	          parties' contacts, EORI, JST, GV, GLN, line codes, KursWaluty: the
//	          books use the NBP rate, the gross P_9B and P_11A, the payment form)
//
// P_16 (metoda kasowa) is read and only compared with the invoice profile:
// np II services carry no Polish VAT. A line whose P_8B × P_9A is not its
// P_11 (a discount, another program's rounding), or whose P_9A has more than 2
// decimals, is booked as 1 × P_11 without a unit, and ReadSale says so.
// PeekSale reads only the seller's NIP, the service end that files the XML,
// and whether SystemInfo says aga wrote the invoice, also from one ReadSale
// refuses.
//
// # Purchases
//
// ReadPurchase reads an invoice issued to you, written by any program, into
// domestic-purchase/v1. It takes only what the books need and leaves
// every other element alone:
//
//	Podmiot1                   supplier: NIP, Nazwa, AdresL1 and AdresL2
//	Fa/KodWaluty               currency
//	Fa/P_1, P_2                issue date, number
//	Fa/P_6                     delivery date; else the FaWiersz/P_6A all lines share
//	                           (lines delivered on different dates are refused)
//	Fa/P_13_1, P_14_1          net and VAT at 23%; P_13_2/P_14_2 at 8%,
//	                           P_13_3/P_14_3 at 5%, P_13_6_1 at 0% (0 KR), P_13_7 exempt (zw)
//	Fa/P_14_1W .. P_14_3W      the VAT in PLN of a foreign-currency invoice, with
//	                           FaWiersz/KursWaluty (one rate for all lines)
//	Fa/Adnotacje/P_16          1: the supplier's metoda kasowa
//	Fa/RodzajFaktury           VAT, or KOR with one DaneFaKorygowanej (its number
//	                           and issue date)
//	Fa/FaWiersz                lines priced net (P_11): name, unit, quantity, unit
//	                           price, net, P_12 23, 8, 5, 0 KR (0) or zw; each
//	                           rate's lines add up to its P_13_x and their VAT
//	                           is its P_14_x, the rounding difference on the
//	                           largest line
//	Fa/Platnosc                Zaplacono with DataZaplaty, or ZaplataCzesciowa
//
// An invoice priced gross (P_11A without P_11) and a correction become one
// line per rate from P_13_x and P_14_x. Refused, naming why: ZAL, ROZ,
// KOR_ZAL, KOR_ROZ and UPR invoices, the margin scheme (P_PMarzy), an
// additional buyer (Podmiot3 with Rola 4: you bought a share), amounts
// under P_13_4, P_13_5, P_13_6_2, P_13_6_3, P_13_8, P_13_9, P_13_10 or P_13_11,
// and line rates other than the five above (22, 7, 4, 3, 0 WDT, 0 EX, oo,
// np I, np II).
package fa3
