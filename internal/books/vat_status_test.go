package books

import (
	"testing"
	"testing/fstest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func yes() *bool { b := true; return &b }

// exemptFrom is an exempt record from day with the ust. 13 statement
func exemptFrom(day string) VATStatus {
	return VATStatus{Schema: SchemaVATStatus, From: mustDate(day), Status: VATStatusExempt, NoExcludedServices: yes()}
}

// activeFrom is a record ending the exemption on day for cause
func activeFrom(day, cause string) VATStatus {
	return VATStatus{Schema: SchemaVATStatus, From: mustDate(day), Status: VATStatusActive, Cause: cause}
}

// returnFrom is a return to the exemption on day
func returnFrom(day string) VATStatus {
	s := exemptFrom(day)
	s.Cause = VATCauseReturn
	return s
}

// statusInputs are testInputs (books from 2026-01) with the VAT records
func statusInputs(t *testing.T, records ...VATStatus) Inputs {
	t.Helper()
	in := testInputs(t)
	in.VATStatuses = records
	return in
}

func TestVATStatus_Validate(t *testing.T) {
	assert.Empty(t, exemptFrom("2026-01-01").Validate())
	assert.Empty(t, activeFrom("2026-11-30", VATCauseLimit).Validate())
	assert.Empty(t, returnFrom("2028-01-01").Validate())
	started := exemptFrom("2027-03-16")
	b := mustDate("2027-03-16")
	started.BusinessStart = &b
	assert.Empty(t, started.Validate())

	no := false
	cases := []struct {
		name string
		edit func(*VATStatus)
		want string
	}{
		{"no from", func(s *VATStatus) { s.From = Date{} }, "from is required"},
		{"unknown status", func(s *VATStatus) { s.Status = "zwolniony" }, `status "zwolniony" is not supported, expected "exempt" or "active"`},
		{"unknown cause", func(s *VATStatus) { s.Status, s.NoExcludedServices, s.Cause = VATStatusActive, nil, "lost" }, `cause "lost" is not supported, expected limit, resigned, excluded or return`},
		{"limit on exempt", func(s *VATStatus) { s.Cause = VATCauseLimit }, "cause limit ends the exemption, so the status is active"},
		{"return on active", func(s *VATStatus) { s.Status, s.NoExcludedServices, s.Cause = VATStatusActive, nil, VATCauseReturn }, "cause return is a return to the exemption, so the status is exempt"},
		{"resigned mid-month", func(s *VATStatus) {
			s.Status, s.NoExcludedServices, s.Cause, s.From = VATStatusActive, nil, VATCauseResigned, mustDate("2026-11-10")
		}, "the exemption is given up from the start of a month (art. 113 ust. 4): from is a 1st, not 2026-11-10"},
		{"no statement", func(s *VATStatus) { s.NoExcludedServices = nil }, "no_excluded_services is required on an exempt record"},
		{"statement false", func(s *VATStatus) { s.NoExcludedServices = &no }, "no_excluded_services is false: art. 113 ust. 13 excludes the exemption"},
		{"statement on active", func(s *VATStatus) { s.Status, s.Cause = VATStatusActive, VATCauseLimit }, "no_excluded_services is for an exempt record"},
		{"business start on active", func(s *VATStatus) {
			s.Status, s.NoExcludedServices, s.Cause = VATStatusActive, nil, VATCauseLimit
			d := mustDate("2026-01-01")
			s.BusinessStart = &d
		}, "business_start is for an exempt record"},
		{"business start another year", func(s *VATStatus) {
			d := mustDate("2025-12-01")
			s.BusinessStart = &d
		}, "business_start 2025-12-01 is the start of a business in the year of from"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := exemptFrom("2026-01-01")
			c.edit(&s)
			assert.Contains(t, joinProblems(s.Validate()), c.want)
		})
	}
}

func TestStatusOn(t *testing.T) {
	l := Replay(statusInputs(t,
		exemptFrom("2026-01-01"),
		activeFrom("2026-11-30", VATCauseLimit),
		returnFrom("2028-01-01"),
		activeFrom("2028-02-01", VATCauseResigned),
	), nil, nil)
	require.Empty(t, problemsOfKind(l, KindVATStatusInvalid))

	day := func(s string) VATDay { return l.StatusOn(mustDate(s)) }
	assert.True(t, day("2026-01-01").Exempt)
	assert.True(t, day("2026-11-29").Exempt)
	assert.True(t, day("2026-11-29").ExemptAllowed())
	assert.False(t, day("2026-11-29").TaxedAllowed())

	loss := day("2026-11-30")
	assert.False(t, loss.Exempt)
	assert.True(t, loss.Mixed, "the day the limit is passed may still have exempt sales")
	assert.True(t, loss.ExemptAllowed())
	assert.True(t, loss.TaxedAllowed())
	assert.False(t, day("2026-12-01").Mixed)
	assert.False(t, day("2026-12-01").ExemptAllowed())

	assert.True(t, day("2028-01-15").Exempt)
	resigned := day("2028-02-01")
	assert.False(t, resigned.Exempt)
	assert.False(t, resigned.Mixed, "giving up has no mixed day")
	assert.Equal(t, VATCauseResigned, resigned.Record.Cause)

	none := Replay(testInputs(t), nil, nil)
	assert.Equal(t, VATDay{}, none.StatusOn(mustDate("2026-10-01")), "no record: active")
	assert.True(t, none.HasActiveDay(october))
}

func TestHasActiveDay(t *testing.T) {
	l := Replay(statusInputs(t, exemptFrom("2026-01-01"), activeFrom("2026-11-30", VATCauseLimit)), nil, nil)
	assert.True(t, l.AllExempt(october))
	assert.True(t, l.HasActiveDay(NewMonth(2026, time.November)), "the loss on the 30th")
	assert.True(t, l.HasActiveDay(NewMonth(2026, time.December)))

	back := Replay(statusInputs(t, activeFrom("2026-01-01", ""), returnFrom("2026-10-01")), nil, nil)
	assert.True(t, back.HasActiveDay(NewMonth(2026, time.September)))
	assert.True(t, back.AllExempt(october))
}

func TestExemptionLimit(t *testing.T) {
	assert.Equal(t, "200000", ExemptionLimit(2025).String())
	assert.Equal(t, "240000", ExemptionLimit(2026).String())
	assert.Equal(t, "240000", ExemptionLimit(2031).String(), "no indexation: the last known amount")

	assert.Equal(t, "120986.3", ProratedLimit(mustDate("2026-07-01")).String(), "240 000 × 184 / 365")
	assert.Equal(t, "191342.47", ProratedLimit(mustDate("2027-03-16")).String(), "240 000 × 291 / 365")
	assert.Equal(t, "240000", ProratedLimit(mustDate("2027-01-01")).String())

	started := exemptFrom("2026-07-01")
	b := mustDate("2026-07-01")
	started.BusinessStart = &b
	in := statusInputs(t, started)
	in.Opening = &Opening{Schema: SchemaOpening, Start: NewMonth(2026, time.July)}
	l := Replay(in, nil, nil)
	assert.Equal(t, "120986.3", l.YearLimit(2026).String())
	assert.Equal(t, "240000", l.YearLimit(2027).String())
	assert.Equal(t, "art. 113 ust. 9 ustawy o VAT", l.ExemptionProvision(mustDate("2026-09-30")))
	assert.Equal(t, "art. 113 ust. 1 ustawy o VAT", l.ExemptionProvision(mustDate("2027-01-31")))
}

func TestReturnFrom(t *testing.T) {
	assert.Equal(t, "2028-01-01", ReturnFrom(activeFrom("2026-11-30", VATCauseLimit)).String())
	assert.True(t, return2026(activeFrom("2025-10-01", VATCauseLimit), returnFrom("2026-05-01")))
	assert.False(t, return2026(activeFrom("2025-10-01", VATCauseResigned), returnFrom("2026-05-01")), "only a loss by the limit")
	assert.False(t, return2026(activeFrom("2025-10-01", VATCauseLimit), returnFrom("2027-05-01")), "only in 2026")
}

func TestCheckVATStatuses(t *testing.T) {
	quarterly := func(in *Inputs) {
		for i := range in.Settings.Periods {
			in.Settings.Periods[i].VATFiling = VATFilingQuarterly
		}
	}
	cases := []struct {
		name    string
		records []VATStatus
		edit    func(*Inputs)
		kind    string
		want    string
	}{
		{"causeless after the first day", []VATStatus{exemptFrom("2026-03-01")}, nil, KindVATStatusInvalid,
			"a record without a cause states the status on the books' first day, 2026-01-01; a change of status needs a cause"},
		{"causeless second", []VATStatus{exemptFrom("2026-01-01"), {Schema: SchemaVATStatus, From: mustDate("2026-05-01"), Status: VATStatusActive}}, nil, KindVATStatusInvalid,
			"a record without a cause states the status on the books' first day"},
		{"no change", []VATStatus{exemptFrom("2026-01-01"), returnFrom("2026-06-01")}, nil, KindVATStatusInvalid,
			"cause return changes the status to exempt, which it already is before 2026-06-01"},
		{"a loss of nothing", []VATStatus{activeFrom("2026-06-01", VATCauseLimit)}, nil, KindVATStatusInvalid,
			"cause limit changes the status to active, which it already is before 2026-06-01"},
		{"before the books", []VATStatus{exemptFrom("2025-12-01")}, nil, KindVATStatusInvalid,
			"from 2025-12-01 is before the books' first day, 2026-01-01"},
		{"return too early", []VATStatus{exemptFrom("2026-01-01"), activeFrom("2026-03-01", VATCauseResigned), returnFrom("2027-06-01")}, nil, KindVATStatusInvalid,
			"the exemption ended on 2026-03-01 (resigned), so it can be taken up again from 2028-01-01, after a year counted from the end of 2026 (art. 113 ust. 11)"},
		{"return inside a quarter filed quarterly", []VATStatus{returnFrom("2026-05-01")}, quarterly, KindVATStatusInvalid,
			"2026-Q2 is filed quarterly, and aga keeps a quarter filed quarterly all exempt or all active: return on the first day of a quarter, 2026-07-01"},
		{"loss inside a quarter filed quarterly", []VATStatus{exemptFrom("2026-01-01"), activeFrom("2026-05-20", VATCauseLimit)}, quarterly, KindVATStatusQuarter,
			`the exemption ends on 2026-05-20, inside 2026-Q2, which settings.json files quarterly; aga keeps a quarter filed quarterly all exempt or all active, and after the change monthly filing is likely due anyway (art. 99 ust. 3a pkt 1): add a settings period from 2026-05 with "vat_filing": "monthly"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := statusInputs(t, c.records...)
			if c.edit != nil {
				c.edit(&in)
			}
			l := Replay(in, nil, nil)
			assert.Contains(t, problemsOfKindText(l, c.kind), c.want)
		})
	}

	ok := []struct {
		name    string
		records []VATStatus
		edit    func(*Inputs)
	}{
		{"exempt from the books' first day", []VATStatus{exemptFrom("2026-01-01")}, nil},
		{"active from the first day, stated", []VATStatus{activeFrom("2026-01-01", "")}, nil},
		{"a first record that is a return: no record is active", []VATStatus{returnFrom("2026-06-01")}, nil},
		{"a return the books cannot check: no loss in them", []VATStatus{returnFrom("2026-02-01")}, nil},
		{"a return after ust. 11's year", []VATStatus{exemptFrom("2026-01-01"), activeFrom("2026-03-01", VATCauseLimit), returnFrom("2028-01-01")}, nil},
		{"the 2026 rule after a 2025 loss by the limit", nil, func(in *Inputs) {
			in.Settings.Periods[0].From = NewMonth(2025, time.January)
			in.VATStatuses = []VATStatus{exemptFrom("2025-01-01"), activeFrom("2025-10-14", VATCauseLimit), returnFrom("2026-05-01")}
		}},
		{"loss and return on a quarter's first day", []VATStatus{exemptFrom("2026-01-01"), activeFrom("2026-04-01", VATCauseExcluded), returnFrom("2028-01-01")}, quarterly},
	}
	for _, c := range ok {
		t.Run(c.name, func(t *testing.T) {
			in := statusInputs(t, c.records...)
			if c.edit != nil {
				c.edit(&in)
			}
			l := Replay(in, nil, nil)
			assert.Empty(t, problemsOfKind(l, KindVATStatusInvalid))
			assert.Empty(t, problemsOfKind(l, KindVATStatusQuarter))
		})
	}
}

func TestLoad_VATStatus(t *testing.T) {
	fsys := validInputsFS()
	fsys["inputs/vat-status/2026-01-01.json"] = &fstest.MapFile{Data: []byte(`{"schema":"vat-status/v1","from":"2026-01-01","status":"exempt","no_excluded_services":true}`)}
	in, probs, err := LoadInputs(fsys)
	require.NoError(t, err)
	require.Empty(t, probs)
	require.Len(t, in.VATStatuses, 1)
	assert.True(t, in.VATStatuses[0].Exempt())

	fsys["inputs/vat-status/2026-02-01.json"] = &fstest.MapFile{Data: []byte(`{"schema":"vat-status/v1","from":"2026-03-01","status":"active","cause":"limit"}`)}
	fsys["inputs/vat-status/2026-04-01.json"] = &fstest.MapFile{Data: []byte(`{"schema":"vat-status/v1","from":"2026-04-01","status":"exempt"}`)}
	_, probs, err = LoadInputs(fsys)
	require.NoError(t, err)
	msg := joinProblems(probs)
	assert.Contains(t, msg, "VAT status from 2026-03-01 belongs at inputs/vat-status/2026-03-01.json")
	assert.Contains(t, msg, "inputs/vat-status/2026-04-01.json: VAT status 2026-04-01: no_excluded_services is required on an exempt record")
	assert.Equal(t, "inputs/vat-status/2026-01-01.json", VATStatusPath(mustDate("2026-01-01")))
}

// the registration as czynny is the month the exemption ends, and the
// 12 months of art. 99 ust. 3a pkt 1 run from it
func TestRegistrationFromStatus(t *testing.T) {
	in := statusInputs(t, exemptFrom("2026-01-01"), activeFrom("2026-10-20", VATCauseLimit))
	l := Replay(in, nil, nil)
	_, ok := l.RegistrationFromStatus(september)
	assert.False(t, ok)
	reg, ok := l.RegistrationFromStatus(NewMonth(2026, time.November))
	require.True(t, ok)
	assert.Equal(t, "2026-10", reg.String())

	nov := NewMonth(2026, time.November)
	assert.NotEmpty(t, l.Settings.VATFilingWarnings(nov), "the settings alone do not know the registration")
	assert.Empty(t, l.FilingWarnings(nov), "the cash method files monthly in the 12 months from the loss")
	assert.Empty(t, l.FilingWarnings(september), "an exempt month files nothing")
	assert.Empty(t, problemsOfKind(l, KindVATRegistrationDiffers))

	in.Settings.VATRegistration = NewMonth(2024, time.May)
	l = Replay(in, nil, nil)
	assert.Contains(t, problemsOfKindText(l, KindVATRegistrationDiffers),
		"settings.json gives the VAT registration as 2024-05, the VAT status records the exemption ending in 2026-10: aga counts the 12 months of art. 99 ust. 3a pkt 1 from 2026-10")
	assert.True(t, IsNote(KindVATRegistrationDiffers))
}

func TestVATStatusNotes(t *testing.T) {
	in := statusInputs(t, exemptFrom("2026-01-01"))
	for i := range in.Settings.Periods {
		in.Settings.Periods[i].JPKGTU = &[]string{"GTU_12"}
	}
	l := Replay(in, nil, nil)
	assert.Contains(t, problemsOfKindText(l, KindVATStatusGTU12), "settings.json marks your sales of 2026-01 GTU_12 (advisory and other intangible services) while the books are exempt from VAT")
	assert.True(t, IsNote(KindVATStatusGTU12))

	in.Settings.Periods[0].JPKGTU = &[]string{}
	in.Settings.Periods[1].JPKGTU = &[]string{}
	l = Replay(in, nil, nil)
	assert.Empty(t, problemsOfKind(l, KindVATStatusGTU12))

	l = Replay(statusInputs(t, returnFrom("2026-06-01")), nil, nil)
	assert.Contains(t, problemsOfKindText(l, KindVATReturnArt91), "back to the exemption from 2026-06-01: VAT deducted on equipment and other assets you still use may have to be corrected (art. 91 ust. 7)")
	assert.True(t, IsNote(KindVATReturnArt91))
}

// period/v1 lists the records in force in the month, and none in books
// without records
func TestExport_VATStatus(t *testing.T) {
	l := Replay(statusInputs(t, exemptFrom("2026-01-01"), activeFrom("2026-10-20", VATCauseLimit)), nil, nil)
	sep := l.Export(september)
	require.Len(t, sep.VATStatus, 1)
	assert.True(t, sep.VATStatus[0].Exempt())
	oct := l.Export(october)
	require.Len(t, oct.VATStatus, 2, "the exemption of its first day and the loss on the 20th")
	assert.Equal(t, VATCauseLimit, oct.VATStatus[1].Cause)

	none := Replay(testInputs(t), nil, nil)
	assert.Empty(t, none.Export(september).VATStatus)
	b, err := MarshalExport(none.Export(september))
	require.NoError(t, err)
	assert.NotContains(t, string(b), "vat_status", "books without records export what they did")
}
