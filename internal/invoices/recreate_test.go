package invoices

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/fa3"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sentAt is when aga wrote the XML KSeF has
var sentAt = time.Date(2026, 10, 31, 9, 15, 0, 0, time.UTC)

func sentXML(t *testing.T, d fa3.Draft) []byte {
	t.Helper()
	xml, err := fa3.Build(d, sentAt, fa3.SystemInfoPrefix+" 0.9.1")
	require.NoError(t, err)
	return xml
}

func recreateOptions(t *testing.T, accepted time.Time, clients ...Client) RecreateOptions {
	t.Helper()
	return RecreateOptions{AcceptedAt: accepted, Profile: exampleProfile(t), Clients: clients, NIP: booksNIP}
}

func at(day int) time.Time { return time.Date(2026, 11, day, 10, 0, 0, 0, time.UTC) }

// assertSameRecord compares two records as the books store them: decimals
// by their written form, not by how a value happens to be held
func assertSameRecord(t *testing.T, want, got SaleRecord, msgAndArgs ...any) {
	t.Helper()
	w, err := json.Marshal(want)
	require.NoError(t, err)
	g, err := json.Marshal(got)
	require.NoError(t, err)
	assert.JSONEq(t, string(w), string(g), msgAndArgs...)
}

func TestRecreate_Invoice(t *testing.T) {
	original, _ := originalSale(t)
	xml := sentXML(t, original.Draft)
	c := exampleClient(t)

	o := recreateOptions(t, at(1), c)
	o.Booking = Booking{Rate: "12"}
	rec, err := Recreate(original.Number(), xml, Records{}, o)
	require.NoError(t, err)
	assert.Equal(t, original.Draft, rec.Draft)
	assert.Equal(t, "uab-example", rec.Client, "the one client with the buyer's VAT ID")
	assert.Equal(t, Booking{Rate: "12"}, rec.Booking)
	assert.Equal(t, SchemaSale, rec.Schema)
	assert.Empty(t, rec.FollowedBy)

	rec, err = Recreate(original.Number(), xml, Records{}, recreateOptions(t, at(1)))
	require.NoError(t, err)
	assert.Empty(t, rec.Client, "no client with that VAT ID: a one-off draft")

	twin := c
	twin.ID = "uab-example-2"
	rec, err = Recreate(original.Number(), xml, Records{}, recreateOptions(t, at(1), c, twin))
	require.NoError(t, err)
	assert.Empty(t, rec.Client, "two clients with that VAT ID: neither is guessed")
}

func TestRecreate_InvoiceRefusals(t *testing.T) {
	original, _ := originalSale(t)
	xml := sentXML(t, original.Draft)
	o := recreateOptions(t, at(1))

	_, err := Recreate(original.Number(), xml, Records{Sales: []SaleRecord{original}}, o)
	assert.ErrorContains(t, err, "the books have the draft of FV/2026/10/001 already")

	_, err = Recreate("FV/2026/10/009", xml, Records{}, o)
	assert.ErrorContains(t, err, "the XML of invoice FV/2026/10/009 gives the number FV/2026/10/001 (Fa/P_2)")

	taxed := strings.Replace(string(xml), "<P_12>np II</P_12>", "<P_12>23</P_12>", 1)
	_, err = Recreate(original.Number(), []byte(taxed), Records{}, o)
	assert.ErrorContains(t, err, "aga cannot re-create the draft of FV/2026/10/001 from KSeF's XML")

	// a buyer without an address reads, but no valid draft comes of it
	start := strings.Index(string(xml), "<Podmiot2>")
	addr := strings.Index(string(xml)[start:], "<Adres>") + start
	end := strings.Index(string(xml)[addr:], "</Adres>") + addr + len("</Adres>")
	_, err = Recreate(original.Number(), []byte(string(xml)[:addr]+string(xml)[end:]), Records{}, o)
	assert.ErrorContains(t, err, "aga cannot re-create the draft of FV/2026/10/001 from KSeF's XML")
}

// a re-created correction is the draft NewCorrection made: the same items
// before and after, payment, client and an empty booking
func TestRecreate_Correction(t *testing.T) {
	original, existing := originalSale(t)
	original.Booking = Booking{Rate: "12"}
	c := exampleClient(t)
	renamed := c
	renamed.Name, renamed.Address = "UAB Example Group", fa3.Address{Line1: "Konstitucijos pr. 7", Line2: "09308 Vilnius"}

	tests := map[string]struct {
		client *Client
		o      CorrectionOptions
	}{
		"a lower price":   {&c, CorrectionOptions{Cause: books.CauseMistake, Price: money("7500")}},
		"a higher price":  {&c, CorrectionOptions{Cause: books.CauseLater, Price: money("8400"), Reason: "annex"}},
		"to zero":         {&c, CorrectionOptions{Zero: true, Reason: "issued twice"}},
		"the item's name": {&c, CorrectionOptions{Name: "Software development, contract 7/2026", Reason: "the contract"}},
		"the buyer":       {&renamed, CorrectionOptions{Buyer: true, Reason: "the client's new name"}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			kor, err := correct(t, original, nil, tt.client, existing, tt.o)
			require.NoError(t, err)
			rec, err := Recreate(kor.Record.Number(), sentXML(t, kor.Record.Draft), Records{Sales: []SaleRecord{original}},
				recreateOptions(t, at(4), *tt.client))
			require.NoError(t, err)
			assertSameRecord(t, kor.Record, rec)
			assert.Equal(t, Booking{}, rec.Booking, "a correction keeps no booking, as NewCorrection leaves it")
		})
	}
}

func TestRecreate_CorrectionOfACorrectedInvoice(t *testing.T) {
	original, existing := originalSale(t)
	c := exampleClient(t)
	first, err := correct(t, original, nil, &c, existing, CorrectionOptions{Cause: books.CauseMistake, Price: money("7500")})
	require.NoError(t, err)
	existing = append(existing, Existing{Number: first.Record.Number(), Correction: true})
	second, err := correct(t, original, []SaleRecord{first.Record}, &c, existing, CorrectionOptions{Cause: books.CauseLater, Price: money("7000"), Reason: "discount"})
	require.NoError(t, err)
	xml := sentXML(t, second.Record.Draft)
	recs := Records{Sales: []SaleRecord{original, first.Record}}
	accepted := at(4)

	o := recreateOptions(t, at(5), c)
	o.Corrections = []CorrectionStanding{{Record: first.Record, AcceptedAt: &accepted}}
	rec, err := Recreate(second.Record.Number(), xml, recs, o)
	require.NoError(t, err)
	assertSameRecord(t, second.Record, rec, "it starts from the first correction")

	// the first one accepted after it: the rows do not match the invoice before
	o.AcceptedAt = at(3)
	_, err = Recreate(second.Record.Number(), xml, recs, o)
	assert.ErrorContains(t, err, "its row 1 matches no item of invoice FV/2026/10/001 as it stood before it")

	// the first one not in KSeF yet
	o.AcceptedAt = at(5)
	o.Corrections = []CorrectionStanding{{Record: first.Record}}
	_, err = Recreate(second.Record.Number(), xml, recs, o)
	assert.ErrorContains(t, err, "invoice FV/2026/10/001 has correction KOR/2026/11/001, which is not in KSeF and the books yet")

	// the first one only held by the books
	o.Corrections = nil
	held := KSeFSaleRecord{Number: first.Record.Number(), AcceptedAt: &accepted}
	o.Held = []HeldSale{{Record: held, XML: sentXML(t, first.Record.Draft)}}
	_, err = Recreate(second.Record.Number(), xml, Records{Sales: []SaleRecord{original}}, o)
	assert.ErrorContains(t, err, "take over correction KOR/2026/11/001 first: aga invoice book KOR/2026/11/001")

	held.AcceptedAt = nil
	o.Held = []HeldSale{{Record: held, XML: sentXML(t, first.Record.Draft)}}
	_, err = Recreate(second.Record.Number(), xml, Records{Sales: []SaleRecord{original}}, o)
	assert.ErrorContains(t, err, "take over correction KOR/2026/11/001 first")
}

// two equal items cannot be told apart by their rows: either choice writes
// the same XML
func TestRecreate_CorrectionOfEqualItems(t *testing.T) {
	original, existing := originalSale(t)
	original.Draft.Items = append(original.Draft.Items, original.Draft.Items[0])
	c := exampleClient(t)
	kor, err := correct(t, original, nil, &c, existing, CorrectionOptions{Cause: books.CauseMistake, Item: 2, Price: money("7000")})
	require.NoError(t, err)
	xml := sentXML(t, kor.Record.Draft)

	rec, err := Recreate(kor.Record.Number(), xml, Records{Sales: []SaleRecord{original}}, recreateOptions(t, at(4), c))
	require.NoError(t, err)
	assert.Equal(t, string(xml), string(sentXML(t, rec.Draft)))
}

func TestRecreate_CorrectionWithoutItsInvoice(t *testing.T) {
	original, existing := originalSale(t)
	c := exampleClient(t)
	kor, err := correct(t, original, nil, &c, existing, CorrectionOptions{Cause: books.CauseMistake, Price: money("7500")})
	require.NoError(t, err)
	_, err = Recreate(kor.Record.Number(), sentXML(t, kor.Record.Draft), Records{}, recreateOptions(t, at(4), c))
	assert.ErrorContains(t, err, "correction KOR/2026/11/001 corrects invoice FV/2026/10/001, of which the books have no draft; take over invoice FV/2026/10/001 first: aga invoice book FV/2026/10/001")
}
