package books

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRegister_EnteredOn(t *testing.T) {
	in := closableInputs(t)
	in.Sales[0].Meta.ImportedOn = mustDate("2026-10-20")
	entered := mustDate("2026-10-08")
	in.Sales[0].Meta.EnteredOn = &entered

	l := Replay(in, nil, nil)
	open := l.RegisterYear(2026, EntryDateImport)
	require.Len(t, open.Months[0].Entries, 1)
	assert.Equal(t, "2026-10-08", open.Months[0].Entries[0].EntryDate.String(), "an open month books the recorded date")

	// closed with the import date, then the earlier entry is recorded
	in.Sales[0].Meta.EnteredOn = nil
	snap := closeMonth(t, Replay(in, nil, nil), september, "c1")
	require.Equal(t, "2026-10-20", snap.Register[0].EntryDate.String())
	in.Sales[0].Meta.EnteredOn = &entered
	l = Replay(in, nil, ClosedFrom([]PeriodExport{snap}))
	assert.Empty(t, l.Problems, "the entry date is no filed figure")
	line := l.RegisterYear(2026, EntryDateImport).Months[0].Entries[0]
	assert.Equal(t, "2026-10-08", line.EntryDate.String())
	assert.Equal(t, snap.Register[0].Amount.StringFixed(2), line.Amount.StringFixed(2), "the amount stays as filed")
	assert.Equal(t, "2026-09-30", l.RegisterYear(2026, EntryDateRevenue).Months[0].Entries[0].EntryDate.String(), "the revenue print option still applies")
}

func TestImportMeta_EnteredOn(t *testing.T) {
	inv := validInvoice(t)
	imported := mustDate("2026-10-20")
	assert.NoError(t, CheckEnteredOn(inv, imported, mustDate("2026-10-08")))
	assert.NoError(t, CheckEnteredOn(inv, imported, inv.IssueDate), "the day it was issued")
	assert.EqualError(t, CheckEnteredOn(inv, imported, mustDate("2026-10-01")),
		"FV/2026/09/001 entered the register on 2026-10-01, before it was issued on 2026-10-06")
	assert.EqualError(t, CheckEnteredOn(inv, imported, mustDate("2026-10-21")),
		"FV/2026/09/001 entered the register on 2026-10-21, after aga imported it on 2026-10-20")

	late := mustDate("2026-10-21")
	m := ImportMeta{Schema: SchemaImportMeta, Invoice: inv.Number, ImportedOn: imported, EnteredOn: &late}
	assert.Contains(t, joinProblems(m.Validate()), "entered_on 2026-10-21 is after imported_on 2026-10-20")
}

func TestEntryDeadline(t *testing.T) {
	assert.Equal(t, "2026-02-20", EntryDeadline(mustDate("2026-01-31")).String())
	assert.Equal(t, "2026-02-20", EntryDeadline(mustDate("2026-01-01")).String())
	assert.Equal(t, "2027-01-20", EntryDeadline(mustDate("2026-12-31")).String(), "across the year end")
	deadline := EntryDeadline(mustDate("2026-09-30"))
	assert.False(t, mustDate("2026-10-20").After(deadline), "the deadline day is on time")
	assert.True(t, mustDate("2026-10-21").After(deadline))
}
