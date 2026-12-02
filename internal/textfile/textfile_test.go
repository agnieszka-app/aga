package textfile

import (
	"testing"
	"unicode/utf16"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// utf16Bytes encodes s as UTF-16, little or big endian, with the byte order
// mark when bom
func utf16Bytes(s string, bigEndian, bom bool) []byte {
	units := utf16.Encode([]rune(s))
	if bom {
		units = append([]uint16{0xFEFF}, units...)
	}
	var out []byte
	for _, u := range units {
		if bigEndian {
			out = append(out, byte(u>>8), byte(u))
		} else {
			out = append(out, byte(u), byte(u>>8))
		}
	}
	return out
}

func TestUTF8(t *testing.T) {
	doc := `{"name": "Łódź"}`
	tests := []struct {
		name string
		in   []byte
		want string
	}{
		{"UTF-8", []byte(doc), doc},
		{"UTF-8 with a byte order mark", append([]byte{0xEF, 0xBB, 0xBF}, doc...), doc},
		{"empty", nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := UTF8(tt.in)
			require.NoError(t, err)
			assert.Equal(t, tt.want, string(got))
		})
	}

	for name, in := range map[string][]byte{
		"UTF-16LE, as PowerShell 5.1 writes with >": utf16Bytes(doc, false, true),
		"UTF-16BE":                           utf16Bytes(doc, true, true),
		"UTF-16LE without a byte order mark": utf16Bytes(doc, false, false),
		"UTF-16BE without a byte order mark": utf16Bytes(doc, true, false),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := UTF8(in)
			assert.ErrorIs(t, err, ErrUTF16)
		})
	}
}
