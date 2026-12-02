package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/ksef"
	ksefFake "github.com/agnieszka-app/aga/internal/ksef/fake"
	"github.com/agnieszka-app/aga/internal/whitelist"
	wlfake "github.com/agnieszka-app/aga/internal/whitelist/fake"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	polishNIP     = "5260250274"
	exemptNIP     = "1111111111"
	sellerAccount = "27114020040000300201355387"
)

// polishSalesUser is a books user who issues through aga: a fake KSeF and a
// fake MF white list listing the seller with its PLN account and two Polish
// buyers, one an active VAT payer and one exempt. day moves the clock of the
// books and of the white list together
func polishSalesUser(t *testing.T) (k *ksefFake.Server, day func(string)) {
	t.Helper()
	newBooksUser(t)
	k = ksefFake.New(t, "5555555555", "e2e-token")
	k.Now = time.Now().UTC() // the binary checks the key certificate against its own clock
	t.Setenv(ksef.BaseURLEnv, k.URL)
	wl := wlfake.New(t)
	wl.Add("5555555555", wlfake.Entry{Name: "JAN KOWALSKI", Status: wlfake.Active, WorkingAddress: "UL. PROSTA 1, 00-001 WARSZAWA", Accounts: []string{sellerAccount}})
	wl.Add(polishNIP, wlfake.Entry{Name: "ACME SPÓŁKA Z OGRANICZONĄ ODPOWIEDZIALNOŚCIĄ", Status: wlfake.Active, ResidenceAddress: "ŚWIĘTOKRZYSKA 12, 00-916 WARSZAWA"})
	wl.Add(exemptNIP, wlfake.Entry{Name: "JAN NOWAK", Status: wlfake.Exempt, WorkingAddress: "UL. DŁUGA 1, 31-147 KRAKÓW"})
	t.Setenv(whitelist.BaseURLEnv, wl.URL)
	day = func(d string) {
		t.Setenv("AGA_TODAY", d)
		at, err := time.Parse(time.DateOnly, d)
		require.NoError(t, err)
		wl.Today = at
	}
	return k, day
}

var draftNumber = regexp.MustCompile(`Draft (\S+) for`)

// newDraft runs invoice new with args and returns the draft's number
func newDraft(t *testing.T, args string) string {
	t.Helper()
	out := aga(t, `invoice new `+args)
	m := draftNumber.FindStringSubmatch(out)
	require.NotNil(t, m, out)
	return m[1]
}

// sentXML is the XML KSeF received for invoice number
func sentXML(t *testing.T, k *ksefFake.Server, number string) string {
	t.Helper()
	for _, inv := range k.Invoices() {
		if strings.Contains(string(inv.XML), "<P_2>"+number+"</P_2>") {
			return string(inv.XML)
		}
	}
	t.Fatalf("KSeF has no invoice %s", number)
	return ""
}

// setUpIssuing gives the books an invoice profile from the inFakt invoice,
// with its EU client uab, the PLN account and the Polish client acme
func setUpIssuing(t *testing.T, acmeItem string) {
	t.Helper()
	infakt, err := filepath.Abs("internal/fa3/testdata/real/infakt.xml")
	require.NoError(t, err)
	aga(t, `ksef config --token e2e-token --env test`)
	aga(t, `invoice setup --from `+infakt+` --client-id uab --term-days 14`)
	aga(t, `invoice profile set --currency PLN --bank-account `+sellerAccount)
	out := aga(t, `invoice client add --nip `+polishNIP+` --id acme --yes `+acmeItem)
	assert.Contains(t, out, "ACME SPÓŁKA Z OGRANICZONĄ ODPOWIEDZIALNOŚCIĄ")
}

// accrual, monthly: an EU and a Polish client in one month, both issued
// through KSeF, the Polish invoice with an annex 15 line above 15,000 PLN
// (split payment); paid, filed and closed; the next month a wrong rate
// corrected, a decrease in its own month
func TestE2E_PolishSales_Accrual(t *testing.T) {
	k, day := polishSalesUser(t)
	day("2026-10-01")
	aga(t, `books init --nip 5555555555 --start 2026-10 --zus-type full --vat-method accrual --health-mode current-year --first-name Jan --surname Kowalski --birth-date 1985-04-12 --tax-office 1471`)
	editSettings(t, "jpk email and GTU", func(s map[string]any) {
		s["jpk"].(map[string]any)["email"] = "jan@example.com"
		for _, p := range s["periods"].([]any) {
			p.(map[string]any)["jpk_gtu"] = []any{}
		}
	})
	setUpIssuing(t, `--item-name "Roboty budowlane" --item-price 13000 --item-vat-rate 23 --item-annex-15`)

	day("2026-11-02")
	eu := newDraft(t, `--client uab --price 5000 --period 2026-10`)
	assert.Contains(t, aga(t, `invoice issue `+eu+` --yes`), "Invoice "+eu+" is in KSeF")
	pl := newDraft(t, `--client acme --period 2026-10`)
	out := aga(t, `invoice issue `+pl+` --yes`)
	for _, want := range []string{"13000.00 PLN, VAT 23% 2990.00, gross 15990.00 PLN (VAT krajowy)", "Notes:     mechanizm podzielonej płatności",
		"Buyer VAT: active on 2026-10-31 (request ", "Account:   " + sellerAccount + ", on your entry in the white list", "Invoice " + pl + " is in KSeF"} {
		assert.Contains(t, out, want)
	}
	xml := sentXML(t, k, pl)
	for _, want := range []string{"<NIP>" + polishNIP + "</NIP>", "<P_12>23</P_12>", "<P_12_Zal_15>1</P_12_Zal_15>", "<P_13_1>13000.00</P_13_1>",
		"<P_14_1>2990.00</P_14_1>", "<P_15>15990.00</P_15>", "<P_16>2</P_16>", "<P_18>2</P_18>", "<P_18A>1</P_18A>"} {
		assert.Contains(t, xml, want)
	}
	assert.NotContains(t, sentXML(t, k, eu), "<P_18A>1</P_18A>")

	aga(t, `books fx-fetch`)
	aga(t, `books zus-paid --date 2026-11-03 --for 2026-10 --as-expected`)
	aga(t, `books pay `+eu+` --date 2026-11-10 --amount 5000`)
	aga(t, `books pay `+pl+` --date 2026-11-10 --amount 15990.00`)
	aga(t, `books jpk-v7m 2026-10 --validate`)
	jpk := readBooksFile(t, "jpk/2026/JPK_V7M_2026-10.xml")
	for _, want := range []string{"<NrKontrahenta>" + polishNIP + "</NrKontrahenta>", "<K_19>13000.00</K_19>", "<K_20>2990.00</K_20>", "<K_11>",
		"<P_19>13000</P_19>", "<P_20>2990</P_20>", "<P_38>2990</P_38>", "<P_51>2990</P_51>"} {
		assert.Contains(t, jpk, want)
	}
	aga(t, `books vat-ue 2026-10 --validate`)
	ue := readBooksFile(t, "jpk/2026/VAT-UE_2026-10.xml")
	assert.Contains(t, ue, "123456789", "the EU buyer")
	assert.NotContains(t, ue, polishNIP, "never the Polish buyer")
	assert.Contains(t, aga(t, `next`), "VAT to pay for 2026-10: 2990 PLN (P_51), by 2026-11-25")
	aga(t, `books period close 2026-10`)

	// November: the rate was 8%, not 23%: a decrease as a whole, in November
	// for VAT; the net stays, so the revenue does too
	day("2026-11-20")
	out = aga(t, `invoice correct `+pl+` --vat-rate 8 --cause mistake --reason "błędna stawka"`)
	kor := regexp.MustCompile(`Correction (\S+) of`).FindStringSubmatch(out)
	require.NotNil(t, kor, out)
	assert.Contains(t, out, "Gross difference")
	aga(t, `invoice issue `+kor[1]+` --yes`)
	korXML := sentXML(t, k, kor[1])
	for _, want := range []string{"<TypKorekty>2</TypKorekty>", "<P_14_1>-2990.00</P_14_1>", "<P_14_2>1040.00</P_14_2>", "<P_15>-1950.00</P_15>"} {
		assert.Contains(t, korXML, want)
	}
	show := aga(t, `books period show 2026-11`)
	assert.Contains(t, show, kor[1])
	assert.Contains(t, show, "K_17 13000.00, K_18 1040.00, K_19 -13000.00, K_20 -2990.00")
	assert.NotContains(t, aga(t, `books period show 2026-10`), "unresolved", "October stays as filed")
	assert.Contains(t, aga(t, `books verify`), "✓ books verify")
}

// closeMonth files month m as aga next says, ZUS paid on paid
func closeMonth(t *testing.T, m, paid string) {
	t.Helper()
	aga(t, `books zus-paid --date `+paid+` --for `+m+` --as-expected`)
	aga(t, `books jpk-v7k `+m+` --validate`)
	aga(t, `books period close `+m)
}

// cash, quarterly: a Polish invoice paid in two parts across the quarter,
// its rows in each payment's month and the quarter's VAT-7K; an invoice to an
// exempt buyer unpaid on day 180, taxed then; its payment from before day 180
// found after that month is closed, with the korekty of both months
func TestE2E_PolishSales_CashQuarter(t *testing.T) {
	_, day := polishSalesUser(t)
	day("2026-10-01")
	aga(t, `books init --nip 5555555555 --start 2026-10 --zus-type full --vat-method cash --vat-filing quarterly --vat-registration 2024-05 --health-mode current-year --first-name Jan --surname Kowalski --birth-date 1985-04-12 --tax-office 1471`)
	editSettings(t, "jpk email and GTU", func(s map[string]any) {
		s["jpk"].(map[string]any)["email"] = "jan@example.com"
		for _, p := range s["periods"].([]any) {
			p.(map[string]any)["jpk_gtu"] = []any{}
		}
	})
	// the earlier bookkeeping declared nine months of health contributions in
	// 2026, which the rozliczenie roczne in April 2027 needs
	opening := filepath.Join(os.Getenv("AGA_BOOKS_DIR"), "inputs", "opening.json")
	data, err := os.ReadFile(opening)
	require.NoError(t, err)
	var o map[string]any
	require.NoError(t, json.Unmarshal(data, &o))
	o["ytd_health_declared"] = "4485.15"
	data, err = json.MarshalIndent(o, "", "  ")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(opening, append(data, '\n'), 0o600))
	aga(t, `books replay --reason "health contributions declared before the books"`)
	setUpIssuing(t, `--item-name "Usługi programistyczne" --item-price 2000 --item-vat-rate 23`)
	aga(t, `invoice client add --nip `+exemptNIP+` --id nowak --yes --item-name "Szkolenie" --item-price 1000 --item-vat-rate 23`)

	day("2026-11-02")
	acme := newDraft(t, `--client acme --period 2026-10`)
	out := aga(t, `invoice issue `+acme+` --yes`)
	assert.Contains(t, out, "Notes:     metoda kasowa")
	nowak := newDraft(t, `--client nowak --period 2026-10`)
	out = aga(t, `invoice issue `+nowak+` --yes`)
	assert.Contains(t, out, "is exempt in the MF white list (wykaz podatników VAT) for 2026-10-31, not an active VAT payer: under metoda kasowa")
	assert.Contains(t, readBooksFile(t, "inputs/sales/2026/"+strings.ReplaceAll(nowak, "/", "-")+".buyer-status.json"), `"status": "exempt"`)
	closeMonth(t, "2026-10", "2026-11-03")
	assert.Contains(t, aga(t, `books period show 2026-10`), "JPK_V7K 2026-10, the ledger only")

	day("2026-12-02")
	aga(t, `books pay `+acme+` --date 2026-11-10 --amount 1230.00`)
	closeMonth(t, "2026-11", "2026-12-02")
	nov := readBooksFile(t, "jpk/2026/JPK_V7K_2026-11.xml")
	assert.Contains(t, nov, "<K_19>1000.00</K_19>")
	assert.Contains(t, nov, "<K_20>230.00</K_20>")

	day("2027-01-05")
	aga(t, `books pay `+acme+` --date 2026-12-04 --amount 1230.00`)
	aga(t, `books zus-paid --date 2027-01-05 --for 2026-12 --as-expected`)
	assert.Contains(t, aga(t, `books period show 2026-12`), "paid on 2026-12-04")
	assert.Contains(t, aga(t, `next`), "VAT to pay for 2026-Q4: 460 PLN (P_51), by 2027-01-25")
	aga(t, `books jpk-v7k 2026-12 --validate`)
	dec := readBooksFile(t, "jpk/2026/JPK_V7K_2026-12.xml")
	for _, want := range []string{"<Kwartal>4</Kwartal>", "<P_19>2000</P_19>", "<P_20>460</P_20>", "<P_51>460</P_51>"} {
		assert.Contains(t, dec, want, "the quarter's VAT-7K sums both payments")
	}
	aga(t, `books period close 2026-12`)

	// 2027: the year's parameters and health mode, then the months to day
	// 180 of nowak's invoice, 2027-04-28
	aga(t, `books params 2027 --minimum-wage 4950 --forecast-average-wage 9420 --q4-average-wage 8962`)
	aga(t, `books health-mode 2027 --mode current-year`)
	for _, m := range [][2]string{{"2027-01", "2027-02-05"}, {"2027-02", "2027-03-05"}, {"2027-03", "2027-04-05"}} {
		day(m[1])
		assert.Contains(t, aga(t, `next`), "aga books pay "+nowak, "still unpaid")
		closeMonth(t, m[0], m[1])
	}
	day("2027-05-05")
	aga(t, `books zus-paid --date 2027-05-05 --for 2027-04 --as-expected`)
	show := aga(t, `books period show 2027-04`)
	assert.Contains(t, show, "day 180, 2027-04-28: the rest unpaid")
	assert.Contains(t, show, "K_19 1000.00, K_20 230.00")
	aga(t, `books jpk-v7k 2027-04 --validate`)
	aga(t, `books period close 2027-04`)

	// the payment came on 2027-03-10, before day 180: March gains its row,
	// April loses the rest, both closed
	day("2027-05-06")
	aga(t, `books pay `+nowak+` --date 2027-03-10 --amount 1230.00`)
	next := aga(t, `next`)
	assert.Contains(t, next, "in 2027-03: changed since 2027-03 was closed (PIT 0.00 -> 0.00 PLN, domestic VAT 0.00 -> K_19 1000.00, K_20 230.00)")
	assert.Contains(t, next, "in 2027-04: changed since 2027-04 was closed (PIT 0.00 -> 0.00 PLN, domestic VAT K_19 1000.00, K_20 230.00 -> 0.00)")
	assert.Contains(t, next, "the VAT-7K of 2027-Q1: filed with P_38 0 and P_48 0, the quarter's months now give P_38 230 and P_48 0")
	aga(t, `books correct `+nowak+` --period 2027-03 --target original --reason "paid on 2027-03-10, found late"`)
	aga(t, `books correct `+nowak+` --period 2027-04 --target original --reason "paid on 2027-03-10, found late"`)
	next = aga(t, `next`)
	assert.Contains(t, next, "File the korekty of closed months, then amend them")
	assert.Contains(t, next, "aga books jpk-v7k 2027-03 --validate")
	assert.Contains(t, next, "aga books jpk-v7k 2027-04 --validate")
	agaFails(t, `books correct `+nowak+` --period 2027-03 --target current --reason "x"`)
	assert.Contains(t, aga(t, `books jpk-v7k 2027-03 --validate`), "the VAT-7K of 2027-Q1: VAT to pay 230 PLN", "the quarter's korekta declares the payment")
	aga(t, `books period amend 2027-03 --reason "korekta filed on 2027-05-06"`)
	aga(t, `books jpk-v7k 2027-04 --validate`)
	aga(t, `books period amend 2027-04 --reason "korekta filed on 2027-05-06"`)
	assert.NotContains(t, aga(t, `next`), "File the korekty of closed months")
	assert.Contains(t, aga(t, `books verify`), "✓ books verify")
}
