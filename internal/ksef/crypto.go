package ksef

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"
)

// usages of the MF public key certificates
const (
	UsageTokenEncryption        = "KsefTokenEncryption"
	UsageSymmetricKeyEncryption = "SymmetricKeyEncryption"
)

// PublicKeyCertificate is an MF certificate from /security/public-key-certificates
type PublicKeyCertificate struct {
	// Certificate is the DER certificate (Base64 in JSON)
	Certificate []byte    `json:"certificate"`
	PublicKeyID string    `json:"publicKeyId"`
	ValidFrom   time.Time `json:"validFrom"`
	ValidTo     time.Time `json:"validTo"`
	Usage       []string  `json:"usage"`
}

// pickCertificate returns the RSA key of the certificate for usage that is
// valid at now, the most recent one when several are
func pickCertificate(certs []PublicKeyCertificate, usage string, now time.Time) (*rsa.PublicKey, string, error) {
	var best *PublicKeyCertificate
	for i, c := range certs {
		if now.Before(c.ValidFrom) || now.After(c.ValidTo) || !contains(c.Usage, usage) {
			continue
		}
		if best == nil || c.ValidFrom.After(best.ValidFrom) {
			best = &certs[i]
		}
	}
	if best == nil {
		return nil, "", i18n.NewError("KSeF published no valid public key for %s", usage)
	}
	cert, err := x509.ParseCertificate(best.Certificate)
	if err != nil {
		return nil, "", i18n.Wrap(err, "read the KSeF public key certificate: %v", err)
	}
	key, ok := cert.PublicKey.(*rsa.PublicKey)
	if !ok {
		return nil, "", i18n.NewError("the KSeF public key for %s is not an RSA key", usage)
	}
	return key, best.PublicKeyID, nil
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// encryptRSA encrypts with RSA-OAEP, SHA-256 for both the hash and MGF1, as
// KSeF requires for the token and the symmetric key
func encryptRSA(key *rsa.PublicKey, plain []byte) ([]byte, error) {
	out, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, key, plain, nil)
	if err != nil {
		return nil, i18n.Wrap(err, "encrypt for KSeF: %v", err)
	}
	return out, nil
}

// encryptAES encrypts with AES-256-CBC and PKCS#7 padding, as KSeF requires
// for invoices sent in a session
func encryptAES(key, iv, plain []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, i18n.Wrap(err, "encrypt for KSeF: %v", err)
	}
	if len(iv) != block.BlockSize() {
		return nil, i18n.NewError("encrypt for KSeF: the IV must be %d bytes", block.BlockSize())
	}
	pad := block.BlockSize() - len(plain)%block.BlockSize()
	data := append(append([]byte{}, plain...), bytes.Repeat([]byte{byte(pad)}, pad)...)
	out := make([]byte, len(data))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(out, data)
	return out, nil
}

// SHA256Hex is the hex SHA-256 of data, as the sidecar stores it
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// SHA256Base64 is the Base64 SHA-256 of data, as the KSeF API takes it
func SHA256Base64(data []byte) string {
	sum := sha256.Sum256(data)
	return base64.StdEncoding.EncodeToString(sum[:])
}

// SHA256Base64URL is the unpadded Base64URL SHA-256 of data, as the
// verification link (KOD I) carries it
func SHA256Base64URL(data []byte) string {
	sum := sha256.Sum256(data)
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
