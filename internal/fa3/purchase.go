package fa3

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"sort"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// the parts of an FA(3) invoice the purchase reader uses; any other element
// is left alone, as invoices from other programs carry much more

type pFaktura struct {
	XMLName  xml.Name  `xml:"Faktura"`
	Podmiot1 pPodmiot1 `xml:"Podmiot1"`
	Podmiot3 []struct {
		Rola string `xml:"Rola"`
	} `xml:"Podmiot3"`
	Fa pFa `xml:"Fa"`
}

type pPodmiot1 struct {
	NIP   string `xml:"DaneIdentyfikacyjne>NIP"`
	Nazwa string `xml:"DaneIdentyfikacyjne>Nazwa"`
	L1    string `xml:"Adres>AdresL1"`
	L2    string `xml:"Adres>AdresL2"`
}

type pFa struct {
	KodWaluty     string     `xml:"KodWaluty"`
	P1            string     `xml:"P_1"`
	P2            string     `xml:"P_2"`
	P6            string     `xml:"P_6"`
	Sums          []pSum     `xml:",any"`
	P16           string     `xml:"Adnotacje>P_16"`
	PMarzy        string     `xml:"Adnotacje>PMarzy>P_PMarzy"`
	RodzajFaktury string     `xml:"RodzajFaktury"`
	Korygowane    []pKorekta `xml:"DaneFaKorygowanej"`
	Wiersze       []pWiersz  `xml:"FaWiersz"`
	Platnosc      pPlatnosc  `xml:"Platnosc"`
}

// pSum catches the totals per rate, P_13_x and P_14_x(W), among the other
// elements of Fa
type pSum struct {
	XMLName xml.Name
	Value   string `xml:",chardata"`
}

type pKorekta struct {
	Data string `xml:"DataWystFaKorygowanej"`
	Nr   string `xml:"NrFaKorygowanej"`
}

type pWiersz struct {
	P6A   string `xml:"P_6A"`
	P7    string `xml:"P_7"`
	P8A   string `xml:"P_8A"`
	P8B   string `xml:"P_8B"`
	P9A   string `xml:"P_9A"`
	P9B   string `xml:"P_9B"`
	P11   string `xml:"P_11"`
	P11A  string `xml:"P_11A"`
	P12   string `xml:"P_12"`
	Kurs  string `xml:"KursWaluty"`
	Przed string `xml:"StanPrzed"`
	GTU   string `xml:"GTU"`
	PKWiU string `xml:"PKWiU"`
	CN    string `xml:"CN"`
}

type pPlatnosc struct {
	Zaplacono   string `xml:"Zaplacono"`
	DataZaplaty string `xml:"DataZaplaty"`
	Czesciowe   []struct {
		Kwota string `xml:"KwotaZaplatyCzesciowej"`
		Data  string `xml:"DataZaplatyCzesciowej"`
	} `xml:"ZaplataCzesciowa"`
}

// purchaseRate is a rate the books know, with the FA(3) totals of its net,
// VAT and VAT in PLN
type purchaseRate struct {
	rate          string
	net, vat, pln string
}

// purchaseRates are the FA(3) rates aga books, in the order of the totals
var purchaseRates = []purchaseRate{
	{"23", "P_13_1", "P_14_1", "P_14_1W"},
	{"8", "P_13_2", "P_14_2", "P_14_2W"},
	{"5", "P_13_3", "P_14_3", "P_14_3W"},
	{"0", "P_13_6_1", "", ""},
	{"zw", "P_13_7", "", ""},
}

// unbookedTotals are the totals of rates aga does not book, with what
// they are
var unbookedTotals = map[string]i18n.Msg{
	"P_13_4":   i18n.M("the flat rate of taxi services"),
	"P_13_5":   i18n.M("the OSS procedure"),
	"P_13_6_2": i18n.M("0%% intra-Community supply (0 WDT)"),
	"P_13_6_3": i18n.M("0%% export (0 EX)"),
	"P_13_8":   i18n.M("services outside Poland (np I)"),
	"P_13_9":   i18n.M("services of art. 100 ust. 1 pkt 4 (np II)"),
	"P_13_10":  i18n.M("the domestic reverse charge (oo)"),
	"P_13_11":  i18n.M("the margin scheme"),
}

// fa3Rates maps a line's P_12 to the books' rate
var fa3Rates = map[string]string{"23": "23", "8": "8", "5": "5", "zw": "zw", "0 KR": "0"}

// ReadPurchase reads an invoice issued to you in KSeF, ksefNumber, as the
// books take a purchase from a Polish supplier. It reads VAT invoices and
// their corrections; an advance invoice, a margin scheme or a rate the books
// do not support is an error that names it. file names the XML in the source
func ReadPurchase(data []byte, ksefNumber, file string) (books.DomesticPurchase, error) {
	var f pFaktura
	if err := xml.Unmarshal(data, &f); err != nil {
		return books.DomesticPurchase{}, i18n.Errorf("read the FA(3) XML: %w", err)
	}
	if f.XMLName.Space != Namespace {
		return books.DomesticPurchase{}, i18n.NewError("the XML is not an FA(3) invoice (namespace %q)", f.XMLName.Space)
	}
	fa := f.Fa
	sum := sha256.Sum256(data)
	p := books.DomesticPurchase{
		Schema:     books.SchemaDomesticPurchase,
		Number:     strings.TrimSpace(fa.P2),
		KSeFNumber: ksefNumber,
		Currency:   strings.TrimSpace(fa.KodWaluty),
		Supplier:   books.DomesticSupplier{Name: token(f.Podmiot1.Nazwa), NIP: strings.TrimSpace(f.Podmiot1.NIP), Address: joinAddress(f.Podmiot1.L1, f.Podmiot1.L2)},
		CashMethod: strings.TrimSpace(fa.P16) == "1",
		Source:     books.Source{File: file, SHA256: hex.EncodeToString(sum[:])},
	}
	var err error
	if p.IssueDate, err = books.ParseDate(strings.TrimSpace(fa.P1)); err != nil {
		return p, i18n.Errorf("Fa/P_1: %w", err)
	}

	switch kind := strings.TrimSpace(fa.RodzajFaktury); kind {
	case "VAT":
	case "KOR":
		if len(fa.Korygowane) != 1 {
			return p, i18n.NewError("the correction names %d corrected invoices; aga books a correction of one", len(fa.Korygowane))
		}
		corrected, err := books.ParseDate(strings.TrimSpace(fa.Korygowane[0].Data))
		if err != nil {
			return p, i18n.Errorf("DaneFaKorygowanej/DataWystFaKorygowanej: %w", err)
		}
		p.Corrects = &books.CorrectedDoc{Number: strings.TrimSpace(fa.Korygowane[0].Nr), IssueDate: corrected}
	default:
		return p, i18n.NewError("it is a %s invoice (an advance or a settlement of one, or a simplified invoice); aga books VAT invoices and their corrections", kind)
	}
	if strings.TrimSpace(fa.PMarzy) == "1" {
		return p, i18n.NewError("it is taxed under the margin scheme, which aga does not book")
	}
	// an additional buyer (Rola 4) bought a share (Podmiot3/Udzial; equal
	// shares when it is empty), and you may deduct only yours
	for i, p3 := range f.Podmiot3 {
		if strings.TrimSpace(p3.Rola) == "4" {
			return p, i18n.NewError("Podmiot3[%d] is an additional buyer (Rola 4): you bought a share and may deduct only its VAT, and aga books a purchase of one buyer", i+1)
		}
	}

	totals := map[string]decimal.Decimal{}
	for _, s := range fa.Sums {
		name := s.XMLName.Local
		if !strings.HasPrefix(name, "P_13_") && !strings.HasPrefix(name, "P_14_") {
			continue
		}
		d, err := decimal.NewFromString(strings.TrimSpace(s.Value))
		if err != nil {
			return p, i18n.Errorf("Fa/%s: %q is not an amount", name, s.Value)
		}
		if what, ok := unbookedTotals[name]; ok && !d.IsZero() {
			return p, i18n.NewError("it has amounts under %s (Fa/%s), which aga does not book", what, name)
		}
		totals[name] = d
	}

	if p.SaleDate, err = deliveryDate(fa.Wiersze, fa.P6); err != nil {
		return p, err
	}
	if p.Lines, err = purchaseLines(fa.Wiersze, totals, p.Corrects); err != nil {
		return p, err
	}
	net, vat := decimal.Zero, decimal.Zero
	for _, l := range p.Lines {
		net, vat = net.Add(l.Net.Decimal), vat.Add(l.VAT.Decimal)
	}
	p.NetTotal, p.VATTotal, p.GrossTotal = books.NewMoney(net), books.NewMoney(vat), books.NewMoney(net.Add(vat))

	if p.Currency != "PLN" {
		if p.PLN, err = printedPLN(fa.Wiersze, totals); err != nil {
			return p, err
		}
	}
	if !p.IsCorrection() {
		if p.Payments, err = payments(fa.Platnosc, p.GrossTotal); err != nil {
			return p, err
		}
	}
	return p, nil
}

// PurchaseRows are the FA(3) rows of a purchase as the hints read them: the
// name, the codes (GTU, PKWiU, CN) and the unit net price in PLN of each,
// with the line of lines, the ones ReadPurchase gave, it is booked into. An
// invoice priced net books row i as line i; a row priced gross, and every row
// of a correction, goes into the line of its rate.
func PurchaseRows(data []byte, lines []books.PurchaseLine) ([]books.InvoiceRow, error) {
	var f pFaktura
	if err := xml.Unmarshal(data, &f); err != nil {
		return nil, i18n.Errorf("read the FA(3) XML: %w", err)
	}
	fa := f.Fa
	correction := strings.TrimSpace(fa.RodzajFaktury) == "KOR"
	gross := len(fa.Wiersze) == 0
	for _, r := range fa.Wiersze {
		if strings.TrimSpace(r.P11) == "" {
			gross = true
		}
	}
	byRate := map[string]int{}
	for i, l := range lines {
		if _, ok := byRate[l.VATRate]; !ok {
			byRate[l.VATRate] = i
		}
	}
	foreign := strings.TrimSpace(fa.KodWaluty) != "" && strings.TrimSpace(fa.KodWaluty) != "PLN"
	rows := make([]books.InvoiceRow, len(fa.Wiersze))
	for i, w := range fa.Wiersze {
		rate := fa3Rates[strings.TrimSpace(w.P12)]
		line := i
		if gross || correction {
			line = -1
			if j, ok := byRate[rate]; ok {
				line = j
			}
		} else if i >= len(lines) {
			line = -1
		}
		row := books.InvoiceRow{Line: line, Name: token(w.P7), GTU: strings.TrimSpace(w.GTU), PKWiU: strings.TrimSpace(w.PKWiU),
			CN: strings.TrimSpace(w.CN), Correction: correction}
		if unit, ok := rowUnitNet(w, rate); ok {
			if foreign {
				k, err := decimal.NewFromString(strings.TrimSpace(w.Kurs))
				if err != nil {
					rows[i] = row
					continue
				}
				unit = unit.Mul(k)
			}
			m := books.NewMoney(unit.Round(2))
			row.UnitNetPLN = &m
		}
		rows[i] = row
	}
	return rows, nil
}

// rowUnitNet is a row's unit net price in its currency: P_9A, else its net
// over its quantity, else its net; for a row priced gross, P_9B, else its
// gross over its quantity, else its gross, each divided by 1 + its rate
func rowUnitNet(w pWiersz, rate string) (decimal.Decimal, bool) {
	amount := func(s string) (decimal.Decimal, bool) {
		d, err := decimal.NewFromString(strings.TrimSpace(s))
		return d, err == nil
	}
	qty, hasQty := amount(w.P8B)
	hasQty = hasQty && qty.IsPositive()
	if net, ok := amount(w.P11); ok {
		if unit, ok := amount(w.P9A); ok {
			return unit, true
		}
		if hasQty {
			return net.Div(qty), true
		}
		return net, true
	}
	divisor := decimal.NewFromInt(1).Add(rateValue(rate))
	if unit, ok := amount(w.P9B); ok {
		return unit.Div(divisor), true
	}
	if gross, ok := amount(w.P11A); ok {
		if hasQty {
			gross = gross.Div(qty)
		}
		return gross.Div(divisor), true
	}
	if unit, ok := amount(w.P9A); ok {
		return unit, true
	}
	return decimal.Zero, false
}

// deliveryDate is P_6, else the P_6A every line shares, else none (the issue
// date); lines delivered on different dates are an error
func deliveryDate(rows []pWiersz, p6 string) (*books.Date, error) {
	if s := strings.TrimSpace(p6); s != "" {
		d, err := books.ParseDate(s)
		if err != nil {
			return nil, i18n.Errorf("Fa/P_6: %w", err)
		}
		return &d, nil
	}
	dates := map[string]bool{}
	for _, r := range rows {
		if s := strings.TrimSpace(r.P6A); s != "" {
			dates[s] = true
		}
	}
	switch len(dates) {
	case 0:
		return nil, nil
	case 1:
		for s := range dates {
			d, err := books.ParseDate(s)
			if err != nil {
				return nil, i18n.Errorf("FaWiersz/P_6A: %w", err)
			}
			return &d, nil
		}
	}
	return nil, i18n.NewError("its lines were delivered on %d different dates (FaWiersz/P_6A); aga books one delivery date per invoice", len(dates))
}

// purchaseLines are the invoice's lines with their VAT. Lines priced net
// keep their names and amounts, their VAT reconciled with the totals per
// rate; an invoice priced gross, and a correction, become one line per rate
// from the totals
func purchaseLines(rows []pWiersz, totals map[string]decimal.Decimal, corrects *books.CorrectedDoc) ([]books.PurchaseLine, error) {
	gross := len(rows) == 0
	for i, r := range rows {
		rate := strings.TrimSpace(r.P12)
		if _, ok := fa3Rates[rate]; !ok {
			return nil, i18n.NewError("line %d has VAT rate %q, which aga does not book (23, 8, 5, 0 KR or zw)", i+1, rate)
		}
		if strings.TrimSpace(r.P11) == "" {
			gross = true
		}
	}
	if corrects != nil {
		return summaryLines(totals, CorrectionLineName(corrects.Number).English())
	}
	if gross {
		var names []string
		for _, r := range rows {
			names = append(names, token(r.P7))
		}
		return summaryLines(totals, strings.Join(names, "; "))
	}

	lines := make([]books.PurchaseLine, len(rows))
	for i, r := range rows {
		net, err := decimal.NewFromString(strings.TrimSpace(r.P11))
		if err != nil {
			return nil, i18n.NewError("line %d: P_11 %q is not an amount", i+1, r.P11)
		}
		rate := fa3Rates[strings.TrimSpace(r.P12)]
		l := books.PurchaseLine{Name: token(r.P7), Unit: token(r.P8A), Net: books.NewMoney(net), VATRate: rate,
			VAT: books.NewMoney(books.RoundGrosze(net.Mul(rateValue(rate))))}
		if q, err := decimal.NewFromString(strings.TrimSpace(r.P8B)); err == nil {
			f := books.NewFraction(q)
			l.Quantity = &f
		}
		if c, err := decimal.NewFromString(strings.TrimSpace(r.P9A)); err == nil {
			m := books.NewMoney(c)
			l.NetPrice = &m
		}
		lines[i] = l
	}
	// the VAT of each rate is the invoice's total of it; the lines' rounding
	// difference goes to the largest line of the rate
	for _, pr := range purchaseRates {
		net, vat, largest := decimal.Zero, decimal.Zero, -1
		for i, l := range lines {
			if l.VATRate != pr.rate {
				continue
			}
			net, vat = net.Add(l.Net.Decimal), vat.Add(l.VAT.Decimal)
			if largest < 0 || l.Net.Abs().GreaterThan(lines[largest].Net.Abs()) {
				largest = i
			}
		}
		if !net.Equal(totals[pr.net]) {
			return nil, i18n.NewError("the lines at %s add up to %s, Fa/%s says %s", pr.rate, net.StringFixed(2), pr.net, totals[pr.net].StringFixed(2))
		}
		if largest >= 0 && pr.vat != "" {
			lines[largest].VAT = books.NewMoney(lines[largest].VAT.Add(totals[pr.vat].Sub(vat)))
		}
	}
	return lines, nil
}

// summaryLines is one line per rate from the totals, named name
// CorrectionLineName names the line aga makes at each rate of a correction
// read from KSeF, which gives only the differences per rate: stored in
// English with the purchase, shown in the output language
func CorrectionLineName(number string) i18n.Msg {
	return i18n.M("correction of invoice %s", number)
}

func summaryLines(totals map[string]decimal.Decimal, name string) ([]books.PurchaseLine, error) {
	var lines []books.PurchaseLine
	for _, pr := range purchaseRates {
		net, vat := totals[pr.net], decimal.Zero
		if pr.vat != "" {
			vat = totals[pr.vat]
		}
		if net.IsZero() && vat.IsZero() {
			continue
		}
		lines = append(lines, books.PurchaseLine{Name: name, Net: books.NewMoney(net), VATRate: pr.rate, VAT: books.NewMoney(vat)})
	}
	if len(lines) == 0 {
		return nil, i18n.NewError("it has no amounts at the rates aga books (Fa/P_13_1 to P_13_7)")
	}
	return lines, nil
}

// printedPLN is the exchange rate and the VAT in PLN printed on an invoice in
// a foreign currency (art. 106e ust. 11)
func printedPLN(rows []pWiersz, totals map[string]decimal.Decimal) (*books.PrintedPLN, error) {
	rates := map[string]bool{}
	for _, r := range rows {
		if s := strings.TrimSpace(r.Kurs); s != "" {
			rates[s] = true
		}
	}
	if len(rates) != 1 {
		var list []string
		for r := range rates {
			list = append(list, r)
		}
		sort.Strings(list)
		return nil, i18n.NewError("a foreign-currency invoice needs one exchange rate on its lines (FaWiersz/KursWaluty), it has %d: %s", len(rates), strings.Join(list, ", "))
	}
	var rate decimal.Decimal
	for s := range rates {
		var err error
		if rate, err = decimal.NewFromString(s); err != nil {
			return nil, i18n.NewError("FaWiersz/KursWaluty %q is not a rate", s)
		}
	}
	vat := decimal.Zero
	for _, pr := range purchaseRates {
		if pr.pln == "" {
			continue
		}
		if totals[pr.vat].IsZero() {
			continue
		}
		pln, ok := totals[pr.pln]
		if !ok {
			return nil, i18n.NewError("a foreign-currency invoice needs its VAT in PLN (Fa/%s)", pr.pln)
		}
		vat = vat.Add(pln)
	}
	return &books.PrintedPLN{Rate: books.NewFraction(rate), VATTotal: books.NewMoney(vat)}, nil
}

// payments are the payments the invoice says were made: all of it, or parts
func payments(p pPlatnosc, gross books.Money) ([]books.DocumentPayment, error) {
	if strings.TrimSpace(p.Zaplacono) == "1" {
		d, err := books.ParseDate(strings.TrimSpace(p.DataZaplaty))
		if err != nil {
			return nil, i18n.Errorf("Platnosc/DataZaplaty: %w", err)
		}
		return []books.DocumentPayment{{Date: d, Amount: gross}}, nil
	}
	var list []books.DocumentPayment
	for _, part := range p.Czesciowe {
		d, err := books.ParseDate(strings.TrimSpace(part.Data))
		if err != nil {
			return nil, i18n.Errorf("Platnosc/ZaplataCzesciowa/DataZaplatyCzesciowej: %w", err)
		}
		amount, err := decimal.NewFromString(strings.TrimSpace(part.Kwota))
		if err != nil {
			return nil, i18n.NewError("Platnosc/ZaplataCzesciowa/KwotaZaplatyCzesciowej %q is not an amount", part.Kwota)
		}
		list = append(list, books.DocumentPayment{Date: d, Amount: books.NewMoney(amount)})
	}
	return list, nil
}

// rateValue is a books rate as a fraction
func rateValue(rate string) decimal.Decimal {
	switch rate {
	case "23":
		return decimal.RequireFromString("0.23")
	case "8":
		return decimal.RequireFromString("0.08")
	case "5":
		return decimal.RequireFromString("0.05")
	}
	return decimal.Zero
}

func joinAddress(l1, l2 string) string {
	l1, l2 = token(l1), token(l2)
	if l2 == "" {
		return l1
	}
	return l1 + ", " + l2
}
