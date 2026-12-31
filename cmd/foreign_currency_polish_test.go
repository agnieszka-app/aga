package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/nbp"
	"github.com/agnieszka-app/aga/internal/fa3"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// inUSD is an aga fixture of a sale at Polish VAT with its currency USD
func inUSD(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("../internal/fa3/testdata/" + name + ".xml")
	require.NoError(t, err)
	usd := strings.Replace(string(data), "<KodWaluty>PLN</KodWaluty>", "<KodWaluty>USD</KodWaluty>", 1)
	require.NotEqual(t, string(data), usd)
	return []byte(usd)
}

// eurAsUSD is an aga fixture of an invoice in EUR to a Polish buyer with
// its currency USD: the rate and the VAT in PLN stay as they are
func eurAsUSD(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("../internal/fa3/testdata/" + name + ".xml")
	require.NoError(t, err)
	usd := strings.Replace(string(data), "<KodWaluty>EUR</KodWaluty>", "<KodWaluty>USD</KodWaluty>", 1)
	require.NotEqual(t, string(data), usd)
	return []byte(usd)
}

// usdDomesticJSON is domesticJSON in USD with its VAT in PLN at 4.0000, as
// an invoice in another currency prints it
func usdDomesticJSON() string {
	json := domesticJSON("FV/2026/10/007", "2026-10-31", "2026-10-31", "1000.00", "230.00", "1230.00")
	json = strings.Replace(json, `"currency": "PLN"`, `"currency": "USD"`, 1)
	json = strings.Replace(json, `"vat": "230.00"}`, `"vat": "230.00", "vat_pln": "920.00"}`, 1)
	return strings.Replace(json, `"vat_treatment": "domestic",`, `"vat_treatment": "domestic", "exchange_rate": "4.0000",`, 1)
}

// a Polish buyer in a currency other than PLN, route by route: every route
// that refused it until plan 3b takes it now (the XML readers, the books'
// sale and correction, the client, invoice setup --from, invoice new --from
// and books import); what stays refused is in the table after it
func TestPolishBuyerInAnotherCurrency_EveryRoute(t *testing.T) {
	accepted := map[string]func(t *testing.T){
		// another program's reader takes the rate and the VAT in PLN as printed
		"fa3.ReadSale": func(t *testing.T) {
			s, err := fa3.ReadSale(eurAsUSD(t, "domestic-eur"), "fv.xml")
			require.NoError(t, err)
			assert.Equal(t, "USD", s.Invoice.Currency)
			assert.NotNil(t, s.Invoice.VAT[0].VATPLN)
		},
		// the client's choice given by its flag; the PLN invoice's lines
		// relabelled USD print no rate, which a client needs none of
		"invoice setup --from": func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "fv.xml")
			require.NoError(t, os.WriteFile(path, inUSD(t, "domestic-three-rates"), 0o600))
			_, _, err := runInvoiceSetup(t, newTestBooks(t), "--from", path, "--no-vat-in-pln")
			require.NoError(t, err)
		},
		"invoice client add --nip --currency USD": func(t *testing.T) {
			r := setupBooks(t)
			polishEntries(fakeWhiteList(t))
			_, _, err := runClientAddTable(t, r, fakeTableA(nil), append([]string{"--nip", "5260250274", "--yes", "--currency", "USD", "--vat-in-pln"}, polishItem...)...)
			require.NoError(t, err)
		},
		// the draft's VAT at NBP's rate for its dates
		"invoice new --from": func(t *testing.T) {
			t.Setenv(nbp.BaseURLEnv, fakeNBP(t).BaseURL)
			d, _, err := fa3.ToDraft(inUSD(t, "domestic-three-rates"))
			require.NoError(t, err)
			path := filepath.Join(t.TempDir(), "draft.json")
			data, err := books.MarshalDocument(d)
			require.NoError(t, err)
			require.NoError(t, os.WriteFile(path, data, 0o600))
			_, _, err = runNewTable(t, setupBooks(t), fakeTableA(nil), "--from", path)
			require.NoError(t, err)
		},
		// aga's own invoice in USD, its rate on every line and its VAT in PLN
		"fa3.Parse": func(t *testing.T) {
			inv, err := fa3.Parse(eurAsUSD(t, "domestic-eur"), "fv.xml")
			require.NoError(t, err)
			assert.Equal(t, "USD", inv.Currency)
			assert.NotNil(t, inv.ExchangeRate)
		},
		"fa3.ParseCorrection": func(t *testing.T) {
			c, err := fa3.ParseCorrection(eurAsUSD(t, "correction-domestic-eur"), "kor.xml")
			require.NoError(t, err)
			assert.Equal(t, "USD", c.Currency)
		},
		// validates; checked against its sale in replay
		"the books' correction": func(t *testing.T) {
			rate := books.NewRate(decimal.RequireFromString("4.0000"))
			before, after := books.NewMoney(decimal.RequireFromString("92.00")), books.NewMoney(decimal.RequireFromString("82.80"))
			c := books.SaleCorrection{Schema: books.SchemaSaleCorrection, Currency: "USD", ExchangeRate: &rate,
				VATBefore: []books.RateVAT{{Rate: "23", Net: books.NewMoney(decimal.NewFromInt(100)), VAT: books.NewMoney(decimal.NewFromInt(23)), VATPLN: &before}},
				VATAfter:  []books.RateVAT{{Rate: "23", Net: books.NewMoney(decimal.NewFromInt(90)), VAT: books.NewMoney(decimal.RequireFromString("20.70")), VATPLN: &after}}}
			text := problemsText(c.Validate())
			assert.NotContains(t, text, "vat_pln")
			assert.NotContains(t, text, "exchange_rate")
		},
		"the books' sale": func(t *testing.T) {
			inv, err := books.Decode[books.SaleInvoice]([]byte(usdDomesticJSON()))
			require.NoError(t, err)
			assert.Empty(t, problemsText(inv.Validate()))
		},
		// imported and booked, unpaid; the books ask for the USD rates its
		// PIT and the check of its printed rate need
		"books import": func(t *testing.T) {
			r := newTestBooks(t)
			_, err := runImport(t, r, "", writeInvoice(t, usdDomesticJSON()), "--yes")
			require.NoError(t, err)
			state, err := loadBooks(r)
			require.NoError(t, err)
			problems := problemsText(state.ledger.Problems)
			assert.Contains(t, problems, "USD rate for 2026-10-31: not fetched yet")
			assert.NotContains(t, problems, "is not booked by this version yet")
		},
	}
	require.Len(t, accepted, 9, "the nine routes that refused it")
	for name, run := range accepted {
		t.Run(name, run)
	}
}

// what stays out of a Polish sale in another currency, each with its reason
func TestPolishBuyerInAnotherCurrency_StillRefused(t *testing.T) {
	usd := func(t *testing.T) books.SaleInvoice {
		inv, err := books.Decode[books.SaleInvoice]([]byte(usdDomesticJSON()))
		require.NoError(t, err)
		return inv
	}
	refused := map[string]struct {
		run  func(t *testing.T) string
		want string
	}{
		"a payment of the gross in PLN": {func(t *testing.T) string {
			r := newTestBooks(t)
			_, err := runImport(t, r, "", writeInvoice(t, usdDomesticJSON()), "--yes")
			require.NoError(t, err)
			// books pay refuses it, so the file is written by hand
			rewritePayment(t, r, books.Payment{Schema: books.SchemaPayment, Invoice: "FV/2026/10/007", Date: books.NewDate(2026, 11, 5),
				Amount: books.NewMoney(decimal.RequireFromString("4920")), Currency: "PLN", Seq: 1})
			state, err := loadBooks(r)
			require.NoError(t, err)
			return problemsText(state.ledger.Problems)
		}, "payment of 2026-11-05 is in PLN, the invoice in USD"},
		"a payment before the issue date, a tax point of its own": {func(t *testing.T) string {
			r := newTestBooksWith(t, "--from", "2026-01", "--vat-method", "cash")
			json := strings.Replace(usdDomesticJSON(), `"issue_date": "2026-10-31"`, `"issue_date": "2026-11-05"`, 1)
			_, err := runImport(t, r, "", writeInvoice(t, json), "--yes")
			require.NoError(t, err)
			err = runPay(t, r, "FV/2026/10/007", "--date", "2026-11-02", "--amount", "100")
			require.Error(t, err)
			return err.Error()
		}, "under the cash method it is a VAT tax point of its own"},
		"lines at different rates": {func(t *testing.T) string {
			xml := strings.Replace(string(eurAsUSD(t, "domestic-eur")), "<KursWaluty>4.2567</KursWaluty>", "<KursWaluty>4.3000</KursWaluty>", 1)
			_, err := fa3.ReadSale([]byte(xml), "fv.xml")
			require.Error(t, err)
			return err.Error()
		}, "an invoice whose lines convert at different rates, which aga does not book (Not in phase 1)"},
		"XDR": {func(t *testing.T) string {
			inv := usd(t)
			inv.Currency = "XDR"
			return problemsText(inv.Validate())
		}, "currency XDR: NBP's special drawing rights are not a currency an invoice is paid in"},
	}
	for name, route := range refused {
		t.Run(name, func(t *testing.T) {
			assert.Contains(t, route.run(t), route.want)
		})
	}
}

// problemsText joins the messages of problems
func problemsText(probs []books.Problem) string {
	var out []string
	for _, p := range probs {
		out = append(out, books.ProblemText(p))
	}
	return strings.Join(out, "\n")
}
