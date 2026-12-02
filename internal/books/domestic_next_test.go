package books

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// the close step names the VAT to pay and its day when there is any
func TestVATToPayNote(t *testing.T) {
	l := Replay(accrualDomestic(t), nil, nil)
	note, ok := l.vatToPayNote(october)
	require.True(t, ok)
	assert.Equal(t, "VAT to pay for 2026-10: 275 PLN (P_51), by 2026-11-25, to your tax micro-account (mikrorachunek podatkowy)", note)
	_, ok = l.vatToPayNote(september)
	assert.False(t, ok, "an np month has no VAT to pay")

	// eaten by a surplus carried in
	in := accrualDomestic(t)
	in.Opening = &Opening{Schema: SchemaOpening, Start: october, VATCarryIn: NewWholePLN(dec("300"))}
	in.Sales = in.Sales[1:]
	_, ok = Replay(in, nil, nil).vatToPayNote(october)
	assert.False(t, ok, "the surplus carried in pays it")
}

// quarterly: the quarter's VAT, with its third month; nothing in the first two
func TestVATToPayNote_Quarter(t *testing.T) {
	in := cashDomestic(t, BuyerActive, plnPay("FV/2026/10/007", "2026-11-10", "1875.00", 1))
	q := in.Settings.Periods[len(in.Settings.Periods)-1]
	q.From, q.VATFiling = october, VATFilingQuarterly
	in.Settings.Periods = append(in.Settings.Periods, q)
	l := Replay(in, nil, nil)
	_, ok := l.vatToPayNote(NewMonth(2026, 11))
	assert.False(t, ok, "the ledger only")
	note, ok := l.vatToPayNote(NewMonth(2026, 12))
	require.True(t, ok)
	assert.Equal(t, "VAT to pay for "+NewMonth(2026, 12).QuarterLabel()+": 275 PLN (P_51), by 2027-01-25, to your tax micro-account (mikrorachunek podatkowy)", note)
}

// period show says why a domestic row is in its month
func TestPeriodShow_DomesticCauses(t *testing.T) {
	l := Replay(cashDomestic(t, "", plnPay("FV/2026/10/007", "2026-11-10", "100.00", 1)), nil, nil)
	assert.Equal(t, "  paid on 2026-11-10", domesticCause(JPKRow{Cause: VATCausePayment, TaxPoint: mustDate("2026-11-10")}))
	assert.Equal(t, "  day 180, 2027-04-28: the rest unpaid", domesticCause(JPKRow{Cause: VATCauseCap, TaxPoint: mustDate("2027-04-28")}))
	assert.Empty(t, domesticCause(JPKRow{Cause: "completion"}))

	var b bytes.Buffer
	WriteSummary(&b, l.Export(NewMonth(2026, 11)))
	line := ""
	for _, s := range strings.Split(b.String(), "\n") {
		if strings.Contains(s, "FV/2026/10/007") {
			line = s
		}
	}
	assert.Contains(t, line, "  paid on 2026-11-10")
}

// the close step carries the notes cmd gives it for its month
func TestCloseNotes(t *testing.T) {
	l := Replay(closableInputs(t), nil, nil)
	note := "sale X is skipped, as the books cannot hold it"
	var why []string
	for _, st := range l.NextSteps(mustDate("2026-10-20"), NextOptions{CloseNotes: map[Month][]string{september: {note}}}) {
		if strings.HasPrefix(st.Title, "File 2026-09") {
			why = st.Why
		}
	}
	assert.Contains(t, why, note)
}
