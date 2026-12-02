package fa3

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/ksef"

	"rsc.io/qr"
)

// VerificationURL is the KOD I link of an invoice sent online: the KSeF QR
// host, the seller's NIP, the issue date (P_1) as DD-MM-YYYY and the
// Base64URL SHA-256 of the exact XML bytes
func VerificationURL(env ksef.Environment, sellerNIP string, issueDate time.Time, xml []byte) string {
	return verificationURL(env, sellerNIP, issueDate, ksef.SHA256Base64URL(xml))
}

func verificationURL(env ksef.Environment, sellerNIP string, issueDate time.Time, hash string) string {
	return env.QRBaseURL() + "/invoice/" + sellerNIP + "/" + issueDate.Format("02-01-2006") + "/" + hash
}

// quietZone is the white border a reader needs around a QR code, in modules
const quietZone = 4

// QRCode is a QR code as a module matrix (1 dark, 0 light) and as SVG
type QRCode struct {
	Modules [][]int
	SVG     string
}

// EncodeQR encodes text as a QR code with error correction level M
func EncodeQR(text string) (QRCode, error) {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return QRCode{}, i18n.Wrap(err, "encode the QR code: %v", err)
	}
	modules := make([][]int, code.Size)
	var path strings.Builder
	for y := 0; y < code.Size; y++ {
		modules[y] = make([]int, code.Size)
		for x := 0; x < code.Size; x++ {
			if code.Black(x, y) {
				modules[y][x] = 1
				// one dark module: a 1×1 square moved past the quiet zone
				path.WriteString("M" + strconv.Itoa(x+quietZone) + " " + strconv.Itoa(y+quietZone) + "h1v1h-1z")
			}
		}
	}
	side := code.Size + 2*quietZone
	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges">`+
		`<rect width="%d" height="%d" fill="#fff"/><path fill="#000" d="%s"/></svg>`, side, side, side, side, path.String())
	return QRCode{Modules: modules, SVG: svg}, nil
}
