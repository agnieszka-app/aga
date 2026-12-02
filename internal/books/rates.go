package books

import (
	"sort"
	"strings"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// supportedRates are the ryczałt rates of art. 12 ust. 1 ustawy o
// zryczałtowanym podatku dochodowym in force in 2026, as fractions
var supportedRates = []string{"0.17", "0.15", "0.14", "0.125", "0.12", "0.10", "0.085", "0.055", "0.03"}

// validRate reports whether r is a supported ryczałt rate
func validRate(r Fraction) bool {
	for _, s := range supportedRates {
		if r.Equal(decimal.RequireFromString(s)) {
			return true
		}
	}
	return false
}

// supportedRatesText lists the supported rates in percent, for messages
func supportedRatesText() string {
	parts := make([]string, len(supportedRates))
	for i, s := range supportedRates {
		parts[i] = decimal.RequireFromString(s).Shift(2).String()
	}
	return strings.Join(parts, ", ")
}

// ParseRatePercent parses a ryczałt rate given in percent on the command line
// ("8.5" or "8.5%") into a supported fraction
func ParseRatePercent(s string) (Fraction, error) {
	d, err := decimal.NewFromString(strings.TrimSuffix(strings.TrimSpace(s), "%"))
	if err != nil {
		return Fraction{}, i18n.Errorf("invalid ryczałt rate %q", s)
	}
	r := NewFraction(d.Shift(-2))
	if !validRate(r) {
		return Fraction{}, i18n.Errorf("ryczałt rate %s%% is not supported, use one of %s", d, supportedRatesText())
	}
	return r, nil
}

// RateRule gives the items whose name contains NameContains a ryczałt rate
// at import
type RateRule struct {
	ID           string   `json:"id"`
	NameContains string   `json:"name_contains"`
	Rate         Fraction `json:"rate"`
}

// normalizeName trims, collapses whitespace and lowercases an item name for
// rule matching
func normalizeName(s string) string {
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

// matchRules returns the rule that gives an item its rate, nil when no rule
// matches, or an error when matching rules disagree on the rate
func matchRules(rules []RateRule, name string) (*RateRule, error) {
	n := normalizeName(name)
	var found []RateRule
	for _, r := range rules {
		if strings.Contains(n, normalizeName(r.NameContains)) {
			found = append(found, r)
		}
	}
	if len(found) == 0 {
		return nil, nil
	}
	for _, r := range found[1:] {
		if !r.Rate.Equal(found[0].Rate.Decimal) {
			ids := make([]string, len(found))
			for i, f := range found {
				ids[i] = f.ID
			}
			sort.Strings(ids)
			return nil, i18n.Errorf("item %q matches rate rules with different rates (%s)", name, strings.Join(ids, ", "))
		}
	}
	return &found[0], nil
}

// validateRules checks the rate rules of the settings
func validateRules(rules []RateRule, p *problems) {
	seen := map[string]bool{}
	for i, r := range rules {
		switch {
		case strings.TrimSpace(r.ID) == "":
			p.add(KindInvalidInput, i18n.M("rate_rules[%d].id is required", i))
		case seen[r.ID]:
			p.add(KindInvalidInput, i18n.M("rate rule id %q is used twice", r.ID))
		}
		seen[r.ID] = true
		if normalizeName(r.NameContains) == "" {
			p.add(KindInvalidInput, i18n.M("rate_rules[%d].name_contains is required", i))
		}
		if !validRate(r.Rate) {
			p.add(KindInvalidInput, i18n.M("rate_rules[%d].rate %s is not a supported ryczałt rate", i, r.Rate))
		}
	}
}
