package ksef

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/xml"
	"flag"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var update = flag.Bool("update", false, "regenerate golden files")

const testChallenge = "20261031-CR-000000000000000000000001"

// signedRequest is what a test reads back from a signed login request
type signedRequest struct {
	XMLName   xml.Name `xml:"http://ksef.mf.gov.pl/auth/token/2.0 AuthTokenRequest"`
	Challenge string   `xml:"Challenge"`
	NIP       string   `xml:"ContextIdentifier>Nip"`
	Subject   string   `xml:"SubjectIdentifierType"`
	Signature struct {
		References []struct {
			URI    string `xml:"URI,attr"`
			Digest string `xml:"DigestValue"`
		} `xml:"SignedInfo>Reference"`
		Method struct {
			Algorithm string `xml:"Algorithm,attr"`
		} `xml:"SignedInfo>SignatureMethod"`
		Value       string `xml:"SignatureValue"`
		Certificate string `xml:"KeyInfo>X509Data>X509Certificate"`
		CertDigest  string `xml:"Object>QualifyingProperties>SignedProperties>SignedSignatureProperties>SigningCertificate>Cert>CertDigest>DigestValue"`
		SigningTime string `xml:"Object>QualifyingProperties>SignedProperties>SignedSignatureProperties>SigningTime"`
	} `xml:"http://www.w3.org/2000/09/xmldsig# Signature"`
}

func readSignedRequest(t *testing.T, doc []byte) signedRequest {
	t.Helper()
	var r signedRequest
	require.NoError(t, xml.Unmarshal(doc, &r))
	require.Len(t, r.Signature.References, 2)
	return r
}

func (r signedRequest) digest(uri string) string {
	for _, ref := range r.Signature.References {
		if ref.URI == uri {
			return ref.Digest
		}
	}
	return ""
}

// the issuer's organizationIdentifier goes as #hex and last, as KSeF took
// it, with any Go: Go 1.27 alone writes it as VATPL-5555555555
func TestIssuerName(t *testing.T) {
	c := fixtureCertificate(t, "rsa.crt", "rsa.key")
	assert.Equal(t, "CN=Agnieszka Test (uwierzytelnienie),O=Agnieszka Test,C=PL,2.5.4.97=#1310564154504c2d35353535353535353535", issuerName(c.Cert))
	assert.Equal(t, "VATPL-5555555555", c.Cert.Issuer.Names[1].Value, "the certificate's name stays as parsed")
}

func TestSignAuthRequestGolden(t *testing.T) {
	// RSA PKCS#1 v1.5 is deterministic, so the whole request is fixed
	c := fixtureCertificate(t, "rsa.crt", "rsa.key")
	doc, err := signAuthRequest(c, testChallenge, testNIP, testNow, nil)
	require.NoError(t, err)

	golden := filepath.Join("testdata", "xades", "rsa-signed.xml")
	if *update {
		require.NoError(t, os.WriteFile(golden, doc, 0o644))
	}
	want, err := os.ReadFile(golden)
	require.NoError(t, err)
	assert.Equal(t, string(want), string(doc))

	r := readSignedRequest(t, doc)
	assert.Equal(t, testChallenge, r.Challenge)
	assert.Equal(t, testNIP, r.NIP)
	assert.Equal(t, "certificateSubject", r.Subject)
	assert.Equal(t, algRSASHA256, r.Signature.Method.Algorithm)
	assert.Equal(t, "2026-10-31T09:00:00Z", r.Signature.SigningTime)
	assert.Equal(t, base64.StdEncoding.EncodeToString(c.Cert.Raw), r.Signature.Certificate)
	sum := sha256.Sum256(c.Cert.Raw)
	assert.Equal(t, base64.StdEncoding.EncodeToString(sum[:]), r.Signature.CertDigest)
}

func TestSignAuthRequestECDSA(t *testing.T) {
	c := fixtureCertificate(t, "ec.crt", "ec-enc.key")
	doc, err := signAuthRequest(c, testChallenge, testNIP, testNow, rand.Reader)
	require.NoError(t, err)

	r := readSignedRequest(t, doc)
	assert.Equal(t, algECDSASHA256, r.Signature.Method.Algorithm)
	value, err := base64.StdEncoding.DecodeString(r.Signature.Value)
	require.NoError(t, err)
	require.Len(t, value, 64, "R || S, 32 bytes each")

	// the value signs the canonical SignedInfo
	sum := sha256.Sum256([]byte(signedInfo(true, algECDSASHA256, r.digest(""), r.digest("#SignedProperties"))))
	rr, ss := new(big.Int).SetBytes(value[:32]), new(big.Int).SetBytes(value[32:])
	assert.True(t, ecdsa.Verify(&c.Key.(*ecdsa.PrivateKey).PublicKey, sum[:], rr, ss))
}

func TestSignAuthRequestEscapes(t *testing.T) {
	c := fixtureCertificate(t, "ec.crt", "ec.key")
	doc, err := signAuthRequest(c, "a<b&c>d", testNIP, testNow, rand.Reader)
	require.NoError(t, err)
	assert.Contains(t, string(doc), "<Challenge>a&lt;b&amp;c&gt;d</Challenge>")
	assert.Equal(t, "a<b&c>d", readSignedRequest(t, doc).Challenge)
}

// excC14N is the exclusive canonical form of a standalone document, by xmllint
func excC14N(t *testing.T, doc string) []byte {
	t.Helper()
	cmd := exec.Command("xmllint", "--exc-c14n", "-")
	cmd.Stdin = strings.NewReader(doc)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	require.NoError(t, err, stderr.String())
	return out
}

// element cuts the first element named name out of doc and declares the
// namespaces in scope where it stood, so that it canonicalizes on its own as
// it does in place
func element(t *testing.T, doc, name, inScope string) string {
	t.Helper()
	m := regexp.MustCompile(`(?s)<` + name + `[ >].*?</` + name + `>`).FindString(doc)
	require.NotEmpty(t, m, name)
	return "<" + name + inScope + m[len(name)+1:]
}

// TestSignAuthRequestCanonicalForm has xmllint canonicalize the signed parts
// of the requests aga writes, recomputes every digest from that and checks
// the signature value against it, so aga's own canonical templates are not
// what is checked
func TestSignAuthRequestCanonicalForm(t *testing.T) {
	if _, err := exec.LookPath("xmllint"); err != nil {
		t.Skip("xmllint not installed")
	}
	nsAll := ` xmlns="` + nsAuth + `" xmlns:ds="` + nsDS + `" xmlns:xades="` + nsXAdES + `"`
	for _, files := range [][2]string{{"rsa.crt", "rsa.key"}, {"ec.crt", "ec.key"}} {
		t.Run(files[0], func(t *testing.T) {
			c := fixtureCertificate(t, files[0], files[1])
			signed, err := signAuthRequest(c, testChallenge, testNIP, testNow, rand.Reader)
			require.NoError(t, err)
			doc := string(signed)
			r := readSignedRequest(t, signed)

			// the request: the enveloped-signature transform leaves it out
			sig := regexp.MustCompile(`(?s)<ds:Signature .*</ds:Signature>`)
			sum := sha256.Sum256(excC14N(t, sig.ReplaceAllString(doc, "")))
			assert.Equal(t, base64.StdEncoding.EncodeToString(sum[:]), r.digest(""), "request digest")

			sum = sha256.Sum256(excC14N(t, element(t, doc, "xades:SignedProperties", nsAll)))
			assert.Equal(t, base64.StdEncoding.EncodeToString(sum[:]), r.digest("#SignedProperties"), "SignedProperties digest")

			sum = sha256.Sum256(excC14N(t, element(t, doc, "ds:SignedInfo", nsAll)))
			value, err := base64.StdEncoding.DecodeString(r.Signature.Value)
			require.NoError(t, err)
			switch k := c.Key.(type) {
			case *rsa.PrivateKey:
				assert.NoError(t, rsa.VerifyPKCS1v15(&k.PublicKey, crypto.SHA256, sum[:], value), "signature value")
			case *ecdsa.PrivateKey:
				rr, ss := new(big.Int).SetBytes(value[:32]), new(big.Int).SetBytes(value[32:])
				assert.True(t, ecdsa.Verify(&k.PublicKey, sum[:], rr, ss), "signature value")
			}
		})
	}
}
