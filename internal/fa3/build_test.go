package fa3

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var update = flag.Bool("update", false, "regenerate golden files")

var generatedAt = time.Date(2026, 10, 31, 9, 15, 30, 123, time.FixedZone("CET", 3600))

func item(name, qty, unit, price string) books.InvoiceItem {
	return books.InvoiceItem{Name: name, Quantity: books.NewFraction(decimal.RequireFromString(qty)),
		Unit: unit, NetPrice: books.NewMoney(decimal.RequireFromString(price))}
}

// goldenDrafts are the drafts behind testdata/*.xml
func goldenDrafts(t *testing.T) map[string]Draft {
	t.Helper()
	one := exampleDraft(t)

	several := exampleDraft(t)
	several.Number = "FV/2026/10/002"
	several.Items = []books.InvoiceItem{
		item("Software development", "1", "service", "8000.00"),
		item("Consulting hours", "12.5", "h", "95.00"),
		item("Support, 1/3 of a month", "0.333333", "month", "1000.00"),
	}

	cash := true
	oneLine := exampleDraft(t)
	oneLine.Number = "FV/2026/10/003"
	oneLine.CashAccounting = &cash
	oneLine.Items[0].Unit = ""
	oneLine.Payment.SWIFT, oneLine.Payment.BankName = "", ""
	oneLine.Seller.Address = Address{Line1: "ul. Prosta 1/2, 00-001 Warszawa"}
	oneLine.Buyer = Buyer{Name: "Example GmbH & Co. KG", Country: "DE", VATID: "DE123456789",
		Address: Address{Line1: "Hauptstraße 1, 10115 Berlin"}}

	contact := exampleDraft(t)
	contact.Number = "FV/2026/10/004"
	contact.Seller.Contact = &Contact{Email: "jan@example.com", Phone: "123456789"}

	return map[string]Draft{"one-item": one, "several-items": several, "one-line-addresses": oneLine, "with-contact": contact}
}

func TestBuildGolden(t *testing.T) {
	for name, d := range goldenDrafts(t) {
		t.Run(name, func(t *testing.T) {
			got, err := Build(d, generatedAt, "Agnieszka (aga) test")
			require.NoError(t, err)
			path := filepath.Join("testdata", name+".xml")
			if *update {
				require.NoError(t, os.WriteFile(path, got, 0o644))
			}
			want, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, string(want), string(got))
		})
	}
}

func TestBuildContents(t *testing.T) {
	d := goldenDrafts(t)["several-items"]
	out, err := Build(d, generatedAt, "Agnieszka (aga) test")
	require.NoError(t, err)
	xml := string(out)

	for _, want := range []string{
		`<?xml version="1.0" encoding="UTF-8"?>`,
		`<Faktura xmlns="http://crd.gov.pl/wzor/2025/06/25/13775/">`,
		`<KodFormularza kodSystemowy="FA (3)" wersjaSchemy="1-0E">FA</KodFormularza>`,
		`<DataWytworzeniaFa>2026-10-31T08:15:30Z</DataWytworzeniaFa>`,
		`<PrefiksPodatnika>PL</PrefiksPodatnika>`,
		`<KodUE>LT</KodUE>`, `<NrVatUE>123456789</NrVatUE>`,
		`<P_8B>12.5</P_8B>`, `<P_11>1187.50</P_11>`,
		`<P_8B>0.333333</P_8B>`, `<P_11>333.33</P_11>`,
		`<P_13_9>9520.83</P_13_9>`, `<P_15>9520.83</P_15>`,
		`<P_12>np II</P_12>`, `<P_16>2</P_16>`, `<P_18>1</P_18>`,
		`<FormaPlatnosci>6</FormaPlatnosci>`, `<SWIFT>WBKPPLPP</SWIFT>`, `<NazwaBanku>Santander Bank Polska S.A.</NazwaBanku>`,
	} {
		assert.Contains(t, xml, want)
	}
	assert.NotContains(t, xml, "\r")
}

func TestBuildOptionalParts(t *testing.T) {
	xml := string(must(Build(goldenDrafts(t)["one-line-addresses"], generatedAt, "Agnieszka (aga) test")))
	assert.Contains(t, xml, "<P_16>1</P_16>", "metoda kasowa")
	assert.NotContains(t, xml, "P_8A")
	assert.NotContains(t, xml, "SWIFT")
	assert.NotContains(t, xml, "NazwaBanku")
	assert.NotContains(t, xml, "AdresL2")
}

func TestBuildContact(t *testing.T) {
	xml := string(must(Build(goldenDrafts(t)["with-contact"], generatedAt, "Agnieszka (aga) test")))
	assert.Contains(t, xml, "    </Adres>\n    <DaneKontaktowe>\n      <Email>jan@example.com</Email>\n      <Telefon>123456789</Telefon>\n    </DaneKontaktowe>\n  </Podmiot1>")

	d := exampleDraft(t)
	d.Seller.Contact = &Contact{Phone: " 123 456 789 "}
	xml = string(must(Build(d, generatedAt, "Agnieszka (aga) test")))
	assert.Contains(t, xml, "<DaneKontaktowe>\n      <Telefon>123 456 789</Telefon>\n    </DaneKontaktowe>")
	assert.NotContains(t, xml, "<Email>")

	xml = string(must(Build(exampleDraft(t), generatedAt, "Agnieszka (aga) test")))
	assert.NotContains(t, xml, "DaneKontaktowe")
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}

func TestBuildNormalizesText(t *testing.T) {
	d := exampleDraft(t)
	d.Seller.NIP = "PL 555-555-55-55"
	d.Buyer.Name = "  UAB   Example\tLT "
	d.Items[0].Name = "Services <&> more"
	out, err := Build(d, generatedAt, "")
	require.NoError(t, err)
	xml := string(out)

	assert.Contains(t, xml, "<NIP>5555555555</NIP>")
	assert.Contains(t, xml, "<Nazwa>UAB Example LT</Nazwa>")
	assert.Contains(t, xml, "<P_7>Services &lt;&amp;&gt; more</P_7>")
	assert.NotContains(t, xml, "SystemInfo")
}

func TestBuildRefusesInvalidDraft(t *testing.T) {
	d := exampleDraft(t)
	d.Buyer.Country, d.Buyer.VATID = "GR", "EL123456789"
	d.Payment.BankAccount = ""
	_, err := Build(d, generatedAt, "Agnieszka (aga) test")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "invalid draft")
	assert.Contains(t, err.Error(), "Greek VAT IDs start with EL")
	// the books check of the VAT ID prefix, the Greek buyer and the bank account
	assert.Equal(t, 3, strings.Count(err.Error(), "\n  "), err.Error())
}

// correctionDrafts are the drafts behind testdata/correction-*.xml; they are
// kept apart from goldenDrafts, which the invoice reader reads back
func correctionDrafts(t *testing.T) map[string]Draft {
	t.Helper()
	decrease := correctionDraft(t, books.CauseMistake, "7500")
	decrease.Items[0].Quantity = books.NewFraction(decimal.RequireFromString("1"))

	increase := correctionDraft(t, books.CauseLater, "8400")
	increase.Number = "KOR/2026/11/002"
	increase.Correction.Reason = "price agreed in the annex of 3 November"

	zero := correctionDraft(t, books.CauseMistake, "8000")
	zero.Number = "KOR/2026/11/003"
	zero.Correction.Reason = "issued twice"
	zero.Items[0].Quantity = books.NewFraction(decimal.Zero)

	buyer := correctionDraft(t, "", "8000")
	buyer.Number = "KOR/2026/11/004"
	buyer.Correction.Reason = "the client's new name and address"
	before := buyer.Buyer
	buyer.Correction.BuyerBefore = &before
	buyer.Buyer.Name = "UAB Example Group"
	buyer.Buyer.Address = Address{Line1: "Konstitucijos pr. 7", Line2: "09308 Vilnius"}

	name := correctionDraft(t, "", "8000")
	name.Number = "KOR/2026/11/005"
	name.Correction.Reason = "the contract number"
	name.Items[0].Name = "Software development services, October 2026 (contract 7/2026)"

	second := correctionDraft(t, books.CauseMistake, "8000")
	second.Number = "KOR/2026/11/006"
	second.Correction.Reason = "8 consulting hours, not 10"
	hours := item("Consulting hours", "10", "h", "95.00")
	second.Correction.ItemsBefore = append(second.Correction.ItemsBefore, hours, item("Support", "1", "month", "500.00"))
	second.Items = append(second.Items, item("Consulting hours", "8", "h", "95.00"), item("Support", "1", "month", "500.00"))

	return map[string]Draft{
		"correction-decrease": decrease, "correction-increase": increase, "correction-zero": zero,
		"correction-buyer": buyer, "correction-item-name": name, "correction-second-item": second,
	}
}

func TestBuildCorrectionGolden(t *testing.T) {
	for name, d := range correctionDrafts(t) {
		t.Run(name, func(t *testing.T) {
			got, err := Build(d, generatedAt, "Agnieszka (aga) test")
			require.NoError(t, err)
			path := filepath.Join("testdata", name+".xml")
			if *update {
				require.NoError(t, os.WriteFile(path, got, 0o644))
			}
			want, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, string(want), string(got))
		})
	}
}

func TestBuildCorrectionContents(t *testing.T) {
	drafts := correctionDrafts(t)
	build := func(name string) string {
		out, err := Build(drafts[name], generatedAt, "Agnieszka (aga) test")
		require.NoError(t, err)
		return string(out)
	}

	decrease := build("correction-decrease")
	assertInOrder(t, decrease,
		"<P_13_9>-500.00</P_13_9>", "<P_15>-500.00</P_15>", "<RodzajFaktury>KOR</RodzajFaktury>",
		"<PrzyczynaKorekty>150 h, not 160</PrzyczynaKorekty>", "<TypKorekty>1</TypKorekty>",
		"<DataWystFaKorygowanej>2026-10-31</DataWystFaKorygowanej>", "<NrFaKorygowanej>FV/2026/10/001</NrFaKorygowanej>",
		"<NrKSeF>1</NrKSeF>", "<NrKSeFFaKorygowanej>"+exampleKSeF+"</NrKSeFFaKorygowanej>",
		"<NrWierszaFa>1</NrWierszaFa>", "<P_11>8000.00</P_11>", "<StanPrzed>1</StanPrzed>",
		"<NrWierszaFa>2</NrWierszaFa>", "<P_11>7500.00</P_11>")
	assert.Equal(t, 1, strings.Count(decrease, "<StanPrzed>"), "only the row before is marked")
	assert.NotContains(t, decrease, "<Platnosc>", "a decrease asks for no payment")
	assert.NotContains(t, decrease, "<Podmiot2K>")

	increase := build("correction-increase")
	assert.Contains(t, increase, "<TypKorekty>2</TypKorekty>")
	assert.Contains(t, increase, "<P_15>400.00</P_15>")
	assertInOrder(t, increase, "</FaWiersz>", "<Platnosc>", "<Termin>2026-11-18</Termin>")

	zero := build("correction-zero")
	assertInOrder(t, zero, "<P_15>-8000.00</P_15>", "<StanPrzed>1</StanPrzed>", "<P_8B>0</P_8B>", "<P_11>0.00</P_11>")

	buyer := build("correction-buyer")
	assert.NotContains(t, buyer, "<TypKorekty>", "a change of text has no effect on the VAT records")
	assert.NotContains(t, buyer, "<FaWiersz>", "no item changes")
	assert.Contains(t, buyer, "<P_15>0.00</P_15>")
	assertInOrder(t, buyer, "<Podmiot2>", "<Nazwa>UAB Example Group</Nazwa>", "<NrKSeFFaKorygowanej>",
		"<Podmiot2K>", "<KodUE>LT</KodUE>", "<NrVatUE>123456789</NrVatUE>", "<Nazwa>UAB Example</Nazwa>",
		"<AdresL1>Gedimino pr. 1</AdresL1>", "</Podmiot2K>")

	name := build("correction-item-name")
	assert.NotContains(t, name, "<TypKorekty>")
	assertInOrder(t, name, "<P_7>Software development services, October 2026</P_7>", "<StanPrzed>1</StanPrzed>",
		"<P_7>Software development services, October 2026 (contract 7/2026)</P_7>")

	second := build("correction-second-item")
	assert.Equal(t, 2, strings.Count(second, "<FaWiersz>"), "only the changed item, before and after")
	assertInOrder(t, second, "<P_7>Consulting hours</P_7>", "<P_8B>10</P_8B>", "<StanPrzed>1</StanPrzed>",
		"<P_8B>8</P_8B>")
	assert.Contains(t, second, "<P_13_9>-190.00</P_13_9>")
	assert.NotContains(t, second, "Support")
}

// assertInOrder checks that s holds each of parts, in that order
func assertInOrder(t *testing.T, s string, parts ...string) {
	t.Helper()
	at := 0
	for _, p := range parts {
		i := strings.Index(s[at:], p)
		if !assert.GreaterOrEqual(t, i, 0, "%q after position %d", p, at) {
			return
		}
		at += i + len(p)
	}
}
