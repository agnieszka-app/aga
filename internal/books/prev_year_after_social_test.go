package books

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// afterSocial turns januaryStart's legacy pair (250000 less 20000) into
// prev_year_revenue_after_social
func afterSocial(in Inputs, amount string) Inputs {
	v := NewMoney(dec(amount))
	in.Opening.PrevYearRevenue, in.Opening.PrevYearSocialPaid = nil, nil
	in.Opening.PrevYearRevenueAfterSocial = &v
	return in
}

// what the books compute from the year before: December's bracket before a
// January start, a previous_year 2026's bracket and the April settlement of
// 2025
func fromTheYearBefore(t *testing.T, in Inputs) []string {
	t.Helper()
	declared := NewMoney(dec("8463.73"))
	in.Opening.PrevYearHealthDeclared = &declared
	in.HealthModes = healthModes(HealthCurrentYear, 2025, 2026)
	l := Replay(in, nil, nil)
	pre, _ := l.PreStart()
	require.Empty(t, pre.Problems)
	apr, probs := l.ExpectedZUS(NewMonth(2026, time.April))
	require.Empty(t, probs)
	require.NotNil(t, apr.HealthReconciliation)
	r := apr.HealthReconciliation

	in.HealthModes = append(healthModes(HealthCurrentYear, 2025), healthModes(HealthPreviousYear, 2026)...)
	jan, probs := Replay(in, nil, nil).ExpectedZUS(NewMonth(2026, time.January))
	require.Empty(t, probs)
	return []string{
		pre.ZUS.HealthBracket.Basis.StringFixed(2) + " " + pre.ZUS.Expected.Health.StringFixed(2),
		jan.HealthBracket.Basis.StringFixed(2) + " " + strconv.Itoa(jan.HealthBracket.BasisYear) + " " + jan.Expected.Health.StringFixed(2),
		r.Basis.StringFixed(2) + " " + r.Annual.StringFixed(2) + " " + r.Declared.StringFixed(2) + " " + r.Difference.StringFixed(2),
	}
}

// the one figure gives what the legacy pair gave
func TestPrevYearAfterSocial_SameAsThePair(t *testing.T) {
	assert.Empty(t, januaryStart(t, "250000").Opening.Validate(), "books made before the new field still load")
	legacy := fromTheYearBefore(t, januaryStart(t, "250000"))
	assert.Equal(t, "230000.00", legacy[0][:9])
	assert.Equal(t, legacy, fromTheYearBefore(t, afterSocial(januaryStart(t, "250000"), "230000")))
}

// 0 is a figure given, the lowest bracket; a legacy pair whose social
// contributions pass the revenue floors at 0 too
func TestPrevYearAfterSocial_Zero(t *testing.T) {
	zero := fromTheYearBefore(t, afterSocial(januaryStart(t, "250000"), "0"))
	assert.Equal(t, "0.00", zero[0][:4])

	in := januaryStart(t, "15000") // less than the 20000 paid
	assert.Equal(t, zero, fromTheYearBefore(t, in))
}

// both forms in one opening: a problem, and replay follows the new field
func TestPrevYearAfterSocial_BothForms(t *testing.T) {
	in := januaryStart(t, "250000")
	v := NewMoney(dec("100000"))
	in.Opening.PrevYearRevenueAfterSocial = &v
	assert.Contains(t, joinProblems(in.Opening.Validate()), "prev_year_revenue_after_social takes the place of prev_year_revenue and prev_year_social_paid: remove them")

	in.HealthModes = healthModes(HealthCurrentYear, 2025, 2026)
	// loading the books lists the problem (load.go); replay follows the new field
	pre, _ := Replay(in, nil, nil).PreStart()
	assert.Equal(t, "100000.00", pre.ZUS.HealthBracket.Basis.StringFixed(2))

	in.Opening.PrevYearRevenue = nil
	assert.Contains(t, joinProblems(in.Opening.Validate()), "takes the place of", "with prev_year_social_paid alone too")

	neg := NewMoney(dec("-1"))
	o := Opening{Schema: SchemaOpening, Start: NewMonth(2026, time.January), PrevYearRevenueAfterSocial: &neg}
	assert.Contains(t, joinProblems(o.Validate()), "prev_year_revenue_after_social, prev_year_revenue, prev_year_social_paid, prev_year_health_declared, ytd_social_paid, ytd_health_declared and domestic_sales_ytd cannot be negative")
}

// half a legacy pair stays unknown, and each message says the new field
// goes in place of the half it has
func TestPrevYearAfterSocial_HalfALegacyPair(t *testing.T) {
	in := januaryStart(t, "250000")
	in.HealthModes = healthModes(HealthCurrentYear, 2025, 2026)
	in.Opening.PrevYearSocialPaid = nil
	l := Replay(in, nil, nil)
	pre, _ := l.PreStart()
	require.Len(t, pre.Problems, 1)
	assert.Contains(t, pre.Problems[0].String(), "the health contribution needs the revenue of 2025 less the social contributions paid in it: add prev_year_revenue_after_social to inputs/opening.json in place of prev_year_revenue")
	_, probs := l.ExpectedZUS(NewMonth(2026, time.April))
	assert.Contains(t, joinProblems(probs), "the rozliczenie roczne of 2025 needs the revenue of 2025 less the social contributions paid in it: add prev_year_revenue_after_social to inputs/opening.json in place of prev_year_revenue")

	social := NewMoney(dec("20000"))
	in.Opening.PrevYearRevenue, in.Opening.PrevYearSocialPaid = nil, &social
	pre, _ = Replay(in, nil, nil).PreStart()
	assert.Contains(t, pre.Problems[0].String(), "in place of prev_year_social_paid")

	in = afterSocial(januaryStart(t, ""), "0")
	in.Opening.PrevYearRevenueAfterSocial = nil
	in.HealthModes = healthModes(HealthCurrentYear, 2025, 2026)
	pre, _ = Replay(in, nil, nil).PreStart()
	assert.Contains(t, pre.Problems[0].String(), "add prev_year_revenue_after_social to inputs/opening.json")
	assert.NotContains(t, pre.Problems[0].String(), "in place of")
}

// the opening's JSON carries the new key, and an opening without it reads
// as before
func TestPrevYearAfterSocial_JSON(t *testing.T) {
	o := afterSocial(januaryStart(t, "250000"), "230000").Opening
	out, err := MarshalDocument(*o)
	require.NoError(t, err)
	assert.Contains(t, string(out), `"prev_year_revenue_after_social": "230000.00"`)
	assert.NotContains(t, string(out), `"prev_year_revenue":`)
	back, err := Decode[Opening](out)
	require.NoError(t, err)
	assert.Equal(t, "230000.00", back.PrevYearRevenueAfterSocial.StringFixed(2))

	var legacy map[string]any
	out, err = MarshalDocument(*januaryStart(t, "250000").Opening)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(out, &legacy))
	assert.NotContains(t, legacy, "prev_year_revenue_after_social")
	assert.Equal(t, "250000.00", legacy["prev_year_revenue"])
}
