package books

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func cashMarkerProblems(l *Ledger) []Problem {
	var out []Problem
	for _, p := range l.Problems {
		if p.Kind == KindCashMarker {
			out = append(out, p)
		}
	}
	return out
}

// an invoice marked "metoda kasowa" in an accrual month: a note that never
// blocks; the VAT follows the settings; the close step and the summary say
// it, and the filings of the month are written
func TestCashMarker_MarkedOnAccrual(t *testing.T) {
	in := accrualDomestic(t)
	in.Sales[1].Invoice.CashMethod = true
	l := Replay(in, nil, nil)
	notes := cashMarkerProblems(l)
	require.Len(t, notes, 1)
	assert.Contains(t, notes[0].Message, `the invoice is marked "metoda kasowa" (P_16), but the settings of 2026-10 say vat_method accrual; the books tax its VAT when the services end. If the settings are wrong, fix vat_method in settings.json`)
	assert.Contains(t, notes[0].Message, "correct it in the program that issued it")
	assert.Equal(t, []string{"2026-10-31 completion 1600.00 " + wholeOctober}, portions(saleOf(t, l, "FV/2026/10/007")), "the VAT follows the settings")

	assert.Empty(t, l.JPKV7MBlockers(october))
	assert.Empty(t, l.VATUEBlockers(october))
	assert.Empty(t, l.ZUSDRABlockers(october))
	notesOf := l.cashMarkerNotes(october)
	require.Len(t, notesOf, 1)
	assert.Contains(t, notesOf[0], "(aga says this until 2026-10 is closed, not after)")

	var b bytes.Buffer
	WriteSummary(&b, l.Export(october))
	summary := b.String()
	assert.Contains(t, summary, "\nNOTES\n")
	notesAt, problemsAt := strings.Index(summary, "\nNOTES\n"), strings.Index(summary, "\nPROBLEMS\n")
	if problemsAt >= 0 {
		assert.NotContains(t, summary[problemsAt:], "metoda kasowa", "a note, not a problem")
	}
	assert.Contains(t, summary[notesAt:], "metoda kasowa")

	sept := closeMonth(t, l, september, "c1")
	l = Replay(in, nil, ClosedFrom([]PeriodExport{sept}))
	var closeStep, fixStep string
	for _, st := range l.NextSteps(mustDate("2026-11-20"), NextOptions{}) {
		switch {
		case strings.HasPrefix(st.Title, "File 2026-10"):
			closeStep = strings.Join(st.Why, "\n")
		case strings.HasPrefix(st.Title, "Fix the problems"):
			fixStep = strings.Join(st.Why, "\n")
		}
	}
	assert.Contains(t, closeStep, "metoda kasowa", "the close step says it")
	assert.NotContains(t, fixStep, "metoda kasowa", "a note is no problem to fix")
	oct := closeMonth(t, l, october, "c2")
	for _, p := range oct.Problems {
		assert.NotEqual(t, KindCashMarker, p.Kind, "the snapshot carries no note")
	}
	l = Replay(in, nil, ClosedFrom([]PeriodExport{sept, oct}))
	assert.Empty(t, cashMarkerProblems(l), "a closed month with no difference carries no standing note")
	assert.Empty(t, l.diffs)
}

// the reverse: the settings say cash, the invoice is not marked
func TestCashMarker_NotMarkedOnCash(t *testing.T) {
	in := cashDomestic(t, BuyerActive, plnPay("FV/2026/10/007", "2026-11-10", "1875.00", 1))
	in.Sales[1].Invoice.CashMethod = false
	l := Replay(in, nil, nil)
	notes := cashMarkerProblems(l)
	require.Len(t, notes, 1)
	assert.Contains(t, notes[0].Message, `the settings of 2026-10 say vat_method cash, but the invoice is not marked "metoda kasowa" (P_16); the books tax its VAT as it is paid`)
	assert.Equal(t, []string{"2026-11-10 payment 1600.00 " + wholeOctober}, portions(saleOf(t, l, "FV/2026/10/007")))
}

// a matching invoice has none
func TestCashMarker_Matching(t *testing.T) {
	assert.Empty(t, cashMarkerProblems(Replay(accrualDomestic(t), nil, nil)))
	assert.Empty(t, cashMarkerProblems(Replay(cashDomestic(t, BuyerActive), nil, nil)))
}

// a settings edit that moves filed VAT: the closed months' differences show,
// with the note beside them, and the amend's snapshot carries no note
func TestCashMarker_SettingsEditedAfterClosing(t *testing.T) {
	in := cashDomestic(t, BuyerActive, plnPay("FV/2026/10/007", "2026-11-10", "1875.00", 1))
	in.ZUS = append(in.ZUS, ZUSPayment{Date: mustDate("2026-12-10"), ForMonth: NewMonth(2026, 11), Social: NewMoney(dec("1788.29")), LabourFund: NewMoney(dec("138.47")), Health: NewMoney(dec("483.95"))})
	var closed []PeriodExport
	for _, m := range []Month{september, october, NewMonth(2026, 11)} {
		closed = append(closed, closeMonth(t, Replay(in, nil, ClosedFrom(closed)), m, "c"+m.String()))
	}
	require.Empty(t, cashMarkerProblems(Replay(in, nil, ClosedFrom(closed))))

	for i := range in.Settings.Periods {
		in.Settings.Periods[i].VATMethod = VATAccrual
	}
	l := Replay(in, nil, ClosedFrom(closed))
	var months []string
	for _, d := range l.diffs {
		months = append(months, d.Period.String())
	}
	assert.Contains(t, months, "2026-11", "the payment month's VAT moves away")
	assert.Contains(t, months, "2026-10", "to the completion month")
	notes := cashMarkerProblems(l)
	require.Len(t, notes, 1, "beside the differences")
	assert.Contains(t, notes[0].Message, `the invoice is marked "metoda kasowa" (P_16), but the settings of 2026-10 say vat_method accrual`)
}

// the second guard: a note never stops the JPK_EWP of its year
func TestCashMarker_NeverStopsTheJPKEWP(t *testing.T) {
	dec := NewMonth(2026, 12)
	l := &Ledger{Settings: &Settings{Periods: []SettingsPeriod{{From: dec}}}, Closed: []Closed{{Month: dec}},
		Problems: []Problem{{Kind: KindCashMarker, Subject: "invoice FV/1", Message: "a note", Period: dec.String()}}}
	assert.NoError(t, l.JPKYearReady(2026))
	l.Problems = append(l.Problems, Problem{Kind: KindInvalidInput, Subject: "x", Message: "a problem", Period: dec.String()})
	assert.ErrorContains(t, l.JPKYearReady(2026), "a problem")
	assert.True(t, IsNote(KindCashMarker))
	assert.False(t, IsNote(KindInvalidInput))
}

// an amend's snapshot, like a close's, keeps the problems and drops the notes
func TestCashMarker_BlockingDropsNotes(t *testing.T) {
	list := []Problem{{Kind: KindCashMarker, Message: "a note"}, {Kind: KindInvalidInput, Message: "a problem"}, {Kind: KindFXSetByUserDiffers, Message: "another note"}}
	assert.Equal(t, []Problem{{Kind: KindInvalidInput, Message: "a problem"}}, blocking(list))
}
