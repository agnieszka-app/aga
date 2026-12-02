// Package nip validates Polish tax identification numbers (NIP)
package nip

import (
	"strings"

	"github.com/agnieszka-app/aga/internal/i18n"
)

// ValidationError is an invalid NIP
type ValidationError struct {
	Field string
	msg   i18n.Msg
}

// validationError makes a ValidationError for field; the message shows in the
// output language
func validationError(field, key string, args ...any) *ValidationError {
	return &ValidationError{Field: field, msg: i18n.M(key, args...)}
}

func (e *ValidationError) Error() string {
	return i18n.Sprintf("validation failed for %s: %v", e.Field, e.msg)
}

// weights are the checksum weights for the first nine digits of a NIP
var weights = [9]int{6, 5, 7, 2, 3, 4, 5, 6, 7}

// isValid reports whether s is 10 digits with a correct NIP checksum: the
// weighted sum of the first nine digits mod 11 equals the tenth, and a
// remainder of 10 is never valid
func isValid(s string) bool {
	if len(s) != 10 {
		return false
	}

	sum := 0
	for i, r := range s {
		if r < '0' || r > '9' {
			return false
		}
		if i < 9 {
			sum += int(r-'0') * weights[i]
		}
	}

	check := sum % 11
	return check != 10 && check == int(s[9]-'0')
}

// normalize keeps only letters and digits, upper-cased, so "PL 123-456" and
// "pl123456" compare equal
func normalize(s string) string {
	return strings.ToUpper(strings.Map(func(r rune) rune {
		if (r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') {
			return r
		}
		return -1
	}, s))
}

// Validate validates a Polish NIP. Spaces, dashes and a "PL" prefix are
// accepted; the result is the bare 10 digits.
func Validate(nip string) (string, error) {
	normalized := strings.TrimPrefix(normalize(nip), "PL")
	if normalized == "" {
		return "", validationError("nip", "NIP cannot be empty")
	}

	if !isValid(normalized) {
		return "", validationError("nip", "%q is not a valid Polish NIP (10 digits with a valid checksum)", nip)
	}

	return normalized, nil
}
