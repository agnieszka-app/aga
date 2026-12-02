package ksef

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/base64"
	"io"
	"math/big"
	"strings"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"
)

// namespaces and algorithms of the signed login request
const (
	nsAuth  = "http://ksef.mf.gov.pl/auth/token/2.0"
	nsDS    = "http://www.w3.org/2000/09/xmldsig#"
	nsXAdES = "http://uri.etsi.org/01903/v1.3.2#"

	algExcC14N     = "http://www.w3.org/2001/10/xml-exc-c14n#"
	algEnveloped   = "http://www.w3.org/2000/09/xmldsig#enveloped-signature"
	algSHA256      = "http://www.w3.org/2001/04/xmlenc#sha256"
	algECDSASHA256 = "http://www.w3.org/2001/04/xmldsig-more#ecdsa-sha256"
	algRSASHA256   = "http://www.w3.org/2001/04/xmldsig-more#rsa-sha256"
	typeSignedProp = "http://uri.etsi.org/01903#SignedProperties"
)

// signAuthRequest writes the AuthTokenRequest for challenge in the context of
// nip, identifying the subject by the certificate, and signs it with c at
// now: an enveloped XAdES-BES signature with two references, the request and
// the SignedProperties. aga writes each signed part in its exclusive XML
// canonical form and digests those bytes; inside the document the parts only
// leave out namespace declarations an ancestor already makes, which
// canonicalization adds back. rand feeds ECDSA; RSA PKCS#1 v1.5 needs none
func signAuthRequest(c *Certificate, challenge, nip string, now time.Time, rand io.Reader) ([]byte, error) {
	var method string
	switch c.Key.(type) {
	case *ecdsa.PrivateKey:
		method = algECDSASHA256
	case *rsa.PrivateKey:
		method = algRSASHA256
	default:
		return nil, i18n.NewError("the private key is %T; KSeF takes RSA or EC P-256 keys", c.Key)
	}

	// the enveloped-signature transform removes the signature, so the request
	// is digested without it
	requestDigest := digest(authRequest(challenge, nip, ""))
	propsDigest := digest(signedProperties(true, c, now))
	value, err := signDigest(c.Key, sha256.Sum256([]byte(signedInfo(true, method, requestDigest, propsDigest))), rand)
	if err != nil {
		return nil, err
	}

	signature := `<ds:Signature xmlns:ds="` + nsDS + `" Id="Signature">` +
		signedInfo(false, method, requestDigest, propsDigest) +
		`<ds:SignatureValue>` + base64.StdEncoding.EncodeToString(value) + `</ds:SignatureValue>` +
		`<ds:KeyInfo><ds:X509Data><ds:X509Certificate>` + base64.StdEncoding.EncodeToString(c.Cert.Raw) + `</ds:X509Certificate></ds:X509Data></ds:KeyInfo>` +
		`<ds:Object><xades:QualifyingProperties xmlns:xades="` + nsXAdES + `" Target="#Signature">` +
		signedProperties(false, c, now) +
		`</xades:QualifyingProperties></ds:Object>` +
		`</ds:Signature>`
	return []byte(`<?xml version="1.0" encoding="utf-8"?>` + "\n" + authRequest(challenge, nip, signature)), nil
}

// authRequest is the AuthTokenRequest with signature as its last child
func authRequest(challenge, nip, signature string) string {
	return `<AuthTokenRequest xmlns="` + nsAuth + `">` +
		`<Challenge>` + escapeText(challenge) + `</Challenge>` +
		`<ContextIdentifier><Nip>` + escapeText(nip) + `</Nip></ContextIdentifier>` +
		`<SubjectIdentifierType>certificateSubject</SubjectIdentifierType>` +
		signature +
		`</AuthTokenRequest>`
}

// signedProperties are the signing time and the signing certificate;
// canonical declares the namespaces as exclusive canonicalization of the
// element alone renders them: xades on the element, ds on every ds element,
// as no xades ancestor renders it
func signedProperties(canonical bool, c *Certificate, now time.Time) string {
	xades, ds := "", ""
	if canonical {
		xades = ` xmlns:xades="` + nsXAdES + `"`
		ds = ` xmlns:ds="` + nsDS + `"`
	}
	return `<xades:SignedProperties` + xades + ` Id="SignedProperties">` +
		`<xades:SignedSignatureProperties>` +
		`<xades:SigningTime>` + now.UTC().Format("2006-01-02T15:04:05Z") + `</xades:SigningTime>` +
		`<xades:SigningCertificate><xades:Cert>` +
		`<xades:CertDigest>` +
		`<ds:DigestMethod` + ds + ` Algorithm="` + algSHA256 + `"></ds:DigestMethod>` +
		`<ds:DigestValue` + ds + `>` + digest(string(c.Cert.Raw)) + `</ds:DigestValue>` +
		`</xades:CertDigest>` +
		`<xades:IssuerSerial>` +
		`<ds:X509IssuerName` + ds + `>` + escapeText(issuerName(c.Cert)) + `</ds:X509IssuerName>` +
		`<ds:X509SerialNumber` + ds + `>` + c.Cert.SerialNumber.String() + `</ds:X509SerialNumber>` +
		`</xades:IssuerSerial>` +
		`</xades:Cert></xades:SigningCertificate>` +
		`</xades:SignedSignatureProperties>` +
		`</xades:SignedProperties>`
}

// issuerName is the certificate's issuer as Go 1.25 writes it, the form KSeF
// took: an attribute without a short name, such as organizationIdentifier,
// as #hex of its DER, and last. Go 1.27 writes such a value as text, so the
// value goes in already encoded and the name does not change with Go.
func issuerName(cert *x509.Certificate) string {
	name := cert.Issuer
	// a parsed certificate's name has no ExtraNames, and String writes the
	// attributes without a short name from Names
	name.Names = make([]pkix.AttributeTypeAndValue, len(cert.Issuer.Names))
	for i, atv := range cert.Issuer.Names {
		name.Names[i] = atv
		if s, ok := atv.Value.(string); ok && !shortName(atv.Type) {
			if der, err := asn1.Marshal(s); err == nil {
				name.Names[i].Value = asn1.RawValue{FullBytes: der}
			}
		}
	}
	return name.String()
}

// shortName says whether pkix writes the attribute by a name such as CN
func shortName(t asn1.ObjectIdentifier) bool {
	if len(t) != 4 || t[0] != 2 || t[1] != 5 || t[2] != 4 {
		return false
	}
	switch t[3] {
	case 3, 5, 6, 7, 8, 9, 10, 11, 17:
		return true
	}
	return false
}

// signedInfo is what the signature value signs; canonical declares ds on it,
// as exclusive canonicalization of the element alone does
func signedInfo(canonical bool, method, requestDigest, propsDigest string) string {
	ds := ""
	if canonical {
		ds = ` xmlns:ds="` + nsDS + `"`
	}
	return `<ds:SignedInfo` + ds + `>` +
		`<ds:CanonicalizationMethod Algorithm="` + algExcC14N + `"></ds:CanonicalizationMethod>` +
		`<ds:SignatureMethod Algorithm="` + method + `"></ds:SignatureMethod>` +
		`<ds:Reference URI="">` +
		`<ds:Transforms>` +
		`<ds:Transform Algorithm="` + algEnveloped + `"></ds:Transform>` +
		`<ds:Transform Algorithm="` + algExcC14N + `"></ds:Transform>` +
		`</ds:Transforms>` +
		`<ds:DigestMethod Algorithm="` + algSHA256 + `"></ds:DigestMethod>` +
		`<ds:DigestValue>` + requestDigest + `</ds:DigestValue>` +
		`</ds:Reference>` +
		`<ds:Reference Type="` + typeSignedProp + `" URI="#SignedProperties">` +
		`<ds:Transforms><ds:Transform Algorithm="` + algExcC14N + `"></ds:Transform></ds:Transforms>` +
		`<ds:DigestMethod Algorithm="` + algSHA256 + `"></ds:DigestMethod>` +
		`<ds:DigestValue>` + propsDigest + `</ds:DigestValue>` +
		`</ds:Reference>` +
		`</ds:SignedInfo>`
}

// signDigest signs a SHA-256 digest: RSA PKCS#1 v1.5, or ECDSA as XML
// signatures want it, R || S of the curve's size each
func signDigest(key crypto.Signer, sum [sha256.Size]byte, rand io.Reader) ([]byte, error) {
	switch k := key.(type) {
	case *rsa.PrivateKey:
		sig, err := rsa.SignPKCS1v15(nil, k, crypto.SHA256, sum[:])
		if err != nil {
			return nil, i18n.Wrap(err, "sign the KSeF login request: %v", err)
		}
		return sig, nil
	case *ecdsa.PrivateKey:
		der, err := ecdsa.SignASN1(rand, k, sum[:])
		if err != nil {
			return nil, i18n.Wrap(err, "sign the KSeF login request: %v", err)
		}
		var rs struct{ R, S *big.Int }
		if _, err := asn1.Unmarshal(der, &rs); err != nil {
			return nil, i18n.Wrap(err, "sign the KSeF login request: %v", err)
		}
		size := (k.Curve.Params().BitSize + 7) / 8
		out := make([]byte, 2*size)
		rs.R.FillBytes(out[:size])
		rs.S.FillBytes(out[size:])
		return out, nil
	}
	return nil, i18n.NewError("the private key is %T; KSeF takes RSA or EC P-256 keys", key)
}

// digest is the Base64 SHA-256 of s
func digest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return base64.StdEncoding.EncodeToString(sum[:])
}

// escapeText escapes character data as canonical XML does
var escapeText = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\r", "&#xD;").Replace
