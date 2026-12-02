package books

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseRatePercent(t *testing.T) {
	for in, want := range map[string]string{"12": "0.12", "8.5": "0.085", "8.5%": "0.085", " 3 ": "0.03", "12.5": "0.125", "10": "0.1"} {
		r, err := ParseRatePercent(in)
		require.NoError(t, err, in)
		assert.Equal(t, want, r.String(), in)
	}
	_, err := ParseRatePercent("13")
	assert.ErrorContains(t, err, "13% is not supported")
	_, err = ParseRatePercent("0.12")
	assert.ErrorContains(t, err, "not supported", "the flag takes percent, not a fraction")
	_, err = ParseRatePercent("twelve")
	assert.ErrorContains(t, err, "invalid ryczałt rate")
}

func TestSettings_RateValidation(t *testing.T) {
	s, err := Decode[Settings]([]byte(validSettingsJSON))
	require.NoError(t, err)

	s.RyczaltRate = NewFraction(dec("0.13"))
	assert.Contains(t, joinProblems(s.Validate()), "ryczalt_rate must be a supported rate")

	s.RyczaltRate = NewFraction(dec("0.12"))
	s.RateRules = []RateRule{
		{ID: "rental", NameContains: "najem", Rate: NewFraction(dec("0.085"))},
		{ID: "rental", NameContains: "  ", Rate: NewFraction(dec("0.2"))},
		{NameContains: "x", Rate: NewFraction(dec("0.12"))},
	}
	text := joinProblems(s.Validate())
	assert.Contains(t, text, `rate rule id "rental" is used twice`)
	assert.Contains(t, text, "rate_rules[1].name_contains is required")
	assert.Contains(t, text, "rate_rules[1].rate 0.2 is not a supported ryczałt rate")
	assert.Contains(t, text, "rate_rules[2].id is required")

	s.RateRules = s.RateRules[:1]
	assert.Empty(t, s.Validate())
}

func TestMatchRules(t *testing.T) {
	rules := []RateRule{
		{ID: "rental", NameContains: "Najem  sprzętu", Rate: NewFraction(dec("0.085"))},
		{ID: "rental-2", NameContains: "najem", Rate: NewFraction(dec("0.085"))},
		{ID: "it", NameContains: "programming", Rate: NewFraction(dec("0.12"))},
	}

	r, err := matchRules(rules, "  NAJEM   sprzętu biurowego ")
	require.NoError(t, err)
	require.NotNil(t, r)
	assert.Equal(t, "rental", r.ID, "same-rate matches are not a conflict; the first one is the source")

	r, err = matchRules(rules, "Consulting")
	require.NoError(t, err)
	assert.Nil(t, r)

	_, err = matchRules(rules, "najem and programming")
	assert.ErrorContains(t, err, "matches rate rules with different rates (it, rental-2)")
}
