package zusid

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestValidPESEL(t *testing.T) {
	for _, tt := range []struct {
		pesel string
		want  bool
	}{
		{"90010112349", true},
		{"44051401359", true},
		{"02270803624", true},  // born 2002-07-08
		{"90010112345", false}, // check digit
		{"9001011234", false},  // length
		{"9001011234a", false}, // a letter
		{"90023012340", false}, // 30 February
		{"90130112342", false}, // month 13
	} {
		assert.Equal(t, tt.want, ValidPESEL(tt.pesel), tt.pesel)
	}
}

func TestPESELBirthDate(t *testing.T) {
	for _, tt := range []struct{ pesel, want string }{
		{"90010112349", "1990-01-01"},
		{"02270803624", "2002-07-08"},
		{"00810100002", "1800-01-01"},
		{"00410100000", "2100-01-01"},
		{"00610100006", "2200-01-01"},
	} {
		d, ok := PESELBirthDate(tt.pesel)
		assert.True(t, ok, tt.pesel)
		assert.Equal(t, tt.want, d.Format("2006-01-02"), tt.pesel)
	}
	_, ok := PESELBirthDate("90023012340")
	assert.False(t, ok)
}

func TestValidREGON(t *testing.T) {
	for _, tt := range []struct {
		regon string
		want  bool
	}{
		{"123456785", true},
		{"123456786", false},
		{"12345678512347", true},
		{"12345678512348", false},
		{"12345678612347", false}, // the short part is wrong
		{"12345678", false},
		{"1234567a5", false},
	} {
		assert.Equal(t, tt.want, ValidREGON(tt.regon), tt.regon)
	}
}

func TestValidIDCard(t *testing.T) {
	for _, tt := range []struct {
		number string
		want   bool
	}{
		{"ABS123456", true},
		{"ABA300000", true},
		{"ZZZ500000", true},
		{"ABS223456", false},  // check digit
		{"ABC123456", false},  // check digit
		{"ABS12345", false},   // length
		{"ABS1234567", false}, // length
		{"abs123456", false},  // lower case
		{"AB1123456", false},  // a digit in the series
		{"ABS1234X6", false},  // a letter in the number
		{"ŁBS123456", false},  // a Polish letter
	} {
		assert.Equal(t, tt.want, ValidIDCard(tt.number), tt.number)
	}
}
