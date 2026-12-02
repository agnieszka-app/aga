package fa3

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/ksef"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"rsc.io/qr"
)

// the example of kody-qr.md (KSeF docs, "Generowanie linku")
func TestVerificationURLMatchesTheKSeFExample(t *testing.T) {
	got := verificationURL(ksef.EnvTest, "1111111111", time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC), "UtQp9Gpc51y-u3xApZjIjgkpZ01js-J8KflSPW8WzIE")
	assert.Equal(t, "https://qr-test.ksef.mf.gov.pl/invoice/1111111111/01-02-2026/UtQp9Gpc51y-u3xApZjIjgkpZ01js-J8KflSPW8WzIE", got)
}

func TestVerificationURLHashesTheXML(t *testing.T) {
	xml := []byte(golden(t, "one-item"))
	day := time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC)
	assert.Equal(t, "https://qr.ksef.mf.gov.pl/invoice/5555555555/31-10-2026/"+ksef.SHA256Base64URL(xml),
		VerificationURL(ksef.EnvProd, "5555555555", day, xml))
	assert.True(t, strings.HasPrefix(VerificationURL(ksef.EnvDemo, "5555555555", day, xml), "https://qr-demo.ksef.mf.gov.pl/invoice/"))
}

func TestEncodeQR(t *testing.T) {
	url := "https://qr.ksef.mf.gov.pl/invoice/5555555555/31-10-2026/UtQp9Gpc51y-u3xApZjIjgkpZ01js-J8KflSPW8WzIE"
	code, err := EncodeQR(url)
	require.NoError(t, err)

	// the matrix is the encoder's code for the URL, module for module
	ref, err := qr.Encode(url, qr.M)
	require.NoError(t, err)
	require.Len(t, code.Modules, ref.Size)
	for y := 0; y < ref.Size; y++ {
		require.Len(t, code.Modules[y], ref.Size)
		for x := 0; x < ref.Size; x++ {
			want := 0
			if ref.Black(x, y) {
				want = 1
			}
			require.Equal(t, want, code.Modules[y][x], "module %d,%d", x, y)
		}
	}
	// a finder pattern sits in the top left corner
	assert.Equal(t, []int{1, 1, 1, 1, 1, 1, 1}, code.Modules[0][:7])
	assert.Equal(t, []int{1, 0, 0, 0, 0, 0, 1}, code.Modules[1][:7])
	assert.Equal(t, []int{1, 0, 1, 1, 1, 0, 1}, code.Modules[2][:7])

	side := ref.Size + 2*quietZone
	assert.True(t, strings.HasPrefix(code.SVG, fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d"`, side, side)))
	assert.Contains(t, code.SVG, `shape-rendering="crispEdges"`)
	assert.Contains(t, code.SVG, "M4 4h1v1h-1z", "the first dark module, after the quiet zone")

	again, err := EncodeQR(url)
	require.NoError(t, err)
	assert.Equal(t, code, again, "deterministic")
}
