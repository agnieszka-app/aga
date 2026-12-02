// Package zusid checks the numbers ZUS documents identify a payer by: the
// PESEL, the REGON and the series and number of a dowód osobisty. A sole
// trader paying only for themselves gives the first two, with the NIP, in
// block II of a DRA, and the document when the registration names one.
package zusid

import "time"

// peselWeights are the check-digit weights of the first ten PESEL digits
var peselWeights = [10]int{1, 3, 7, 9, 1, 3, 7, 9, 1, 3}

// ValidPESEL reports whether s is 11 digits with a correct check digit and a
// date of birth that exists
func ValidPESEL(s string) bool {
	if !digits(s, 11) {
		return false
	}
	sum := 0
	for i, w := range peselWeights {
		sum += int(s[i]-'0') * w
	}
	if (10-sum%10)%10 != int(s[10]-'0') {
		return false
	}
	_, ok := PESELBirthDate(s)
	return ok
}

// PESELBirthDate returns the date of birth a PESEL encodes: YYMMDD, the
// month offset by 80 for 1800–1899, 0 for 1900–1999, 20 for 2000–2099, 40 for
// 2100–2199 and 60 for 2200–2299; false when the date does not exist
func PESELBirthDate(s string) (time.Time, bool) {
	if !digits(s, 11) {
		return time.Time{}, false
	}
	n := func(i int) int { return int(s[i]-'0')*10 + int(s[i+1]-'0') }
	yy, mm, dd := n(0), n(2), n(4)
	century := map[int]int{0: 1900, 1: 2000, 2: 2100, 3: 2200, 4: 1800}[mm/20]
	month := mm % 20
	if month < 1 || month > 12 {
		return time.Time{}, false
	}
	d := time.Date(century+yy, time.Month(month), dd, 0, 0, 0, 0, time.UTC)
	if d.Day() != dd || int(d.Month()) != month {
		return time.Time{}, false
	}
	return d, true
}

// regon9Weights and regon14Weights are the check-digit weights of the short
// and the long REGON
var (
	regon9Weights  = []int{8, 9, 2, 3, 4, 5, 6, 7}
	regon14Weights = []int{2, 4, 8, 5, 0, 9, 7, 3, 6, 1, 2, 4, 8}
)

// ValidREGON reports whether s is a 9-digit REGON, or a 14-digit one whose
// first nine digits are a valid REGON too, with correct check digits
func ValidREGON(s string) bool {
	switch {
	case digits(s, 9):
		return regonCheck(s, regon9Weights)
	case digits(s, 14):
		return regonCheck(s[:9], regon9Weights) && regonCheck(s, regon14Weights)
	}
	return false
}

// regonCheck compares the last digit of s with the weighted sum of the
// others mod 11, where a remainder of 10 counts as 0
func regonCheck(s string, weights []int) bool {
	sum := 0
	for i, w := range weights {
		sum += int(s[i]-'0') * w
	}
	return sum%11%10 == int(s[len(weights)]-'0')
}

// idCardWeights are the check-digit weights of the three letters and the
// five digits after the check digit of a dowód osobisty
var idCardWeights = [8]int{7, 3, 1, 7, 3, 1, 7, 3}

// ValidIDCard reports whether s is the series and number of a dowód
// osobisty: three letters A–Z, counted 10–35, then six digits, the first of
// them the weighted sum of the others mod 10
func ValidIDCard(s string) bool {
	if len(s) != 9 || !digits(s[3:], 6) {
		return false
	}
	sum := 0
	for i, c := range []byte(s[:3] + s[4:]) {
		v := int(c - '0')
		if i < 3 {
			if c < 'A' || c > 'Z' {
				return false
			}
			v = int(c-'A') + 10
		}
		sum += v * idCardWeights[i]
	}
	return sum%10 == int(s[3]-'0')
}

func digits(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for i := 0; i < n; i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
