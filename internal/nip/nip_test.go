package nip

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIsValid(t *testing.T) {
	valid := []string{"5555555555", "9876543210", "1234563218"}
	for _, nip := range valid {
		assert.True(t, isValid(nip), nip)
	}

	invalid := map[string]string{
		"1234567890":  "checksum remainder is 10, never valid",
		"0987654321":  "wrong check digit",
		"5260250275":  "last digit off by one",
		"526025027":   "too short",
		"55555555551": "too long",
		"52602502X4":  "non-digit",
	}
	for nip, why := range invalid {
		assert.False(t, isValid(nip), "%s: %s", nip, why)
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
		wantErr  string
	}{
		{name: "plain", input: "5555555555", expected: "5555555555"},
		{name: "dashes", input: "555-555-55-55", expected: "5555555555"},
		{name: "spaces", input: "555 555 55 55", expected: "5555555555"},
		{name: "PL prefix", input: "PL5555555555", expected: "5555555555"},
		{name: "lowercase pl prefix with space", input: "pl 555-555-55-55", expected: "5555555555"},
		{name: "bad checksum", input: "1234567890", wantErr: `validation failed for nip: "1234567890" is not a valid Polish NIP (10 digits with a valid checksum)`},
		{name: "foreign VAT ID", input: "DE123456789", wantErr: "is not a valid Polish NIP"},
		{name: "empty", input: "", wantErr: "validation failed for nip: NIP cannot be empty"},
		{name: "only separators", input: "---///", wantErr: "NIP cannot be empty"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result, err := Validate(tt.input)
			if tt.wantErr != "" {
				assert.ErrorContains(t, err, tt.wantErr)
				assert.IsType(t, &ValidationError{}, err)
				return
			}
			assert.NoError(t, err)
			assert.Equal(t, tt.expected, result)
		})
	}
}
