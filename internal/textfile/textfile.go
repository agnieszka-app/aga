// Package textfile checks the encoding of text files a user gives aga:
// Windows tools write a UTF-8 byte order mark, and Windows PowerShell 5.1
// writes UTF-16 with >.
package textfile

import (
	"bytes"

	"github.com/agnieszka-app/aga/internal/i18n"
)

// ErrUTF16 means a file is UTF-16 text, which aga does not read
var ErrUTF16 = i18n.NewError("UTF-16 text: save it as UTF-8 (Windows PowerShell 5.1 writes UTF-16 with >; use | Out-File -Encoding utf8, or PowerShell 7)")

var (
	utf8BOM    = []byte{0xEF, 0xBB, 0xBF}
	utf16LEBOM = []byte{0xFF, 0xFE}
	utf16BEBOM = []byte{0xFE, 0xFF}
)

// UTF8 returns data without a UTF-8 byte order mark, or ErrUTF16 for UTF-16
// text, with or without its byte order mark
func UTF8(data []byte) ([]byte, error) {
	if bytes.HasPrefix(data, utf16LEBOM) || bytes.HasPrefix(data, utf16BEBOM) {
		return nil, ErrUTF16
	}
	// JSON and text have no NUL; UTF-16 has one in every ASCII character
	if bytes.IndexByte(data[:min(len(data), 64)], 0) >= 0 {
		return nil, ErrUTF16
	}
	return bytes.TrimPrefix(data, utf8BOM), nil
}
