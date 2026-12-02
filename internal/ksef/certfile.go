package ksef

import (
	"bytes"
	"crypto"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/pbkdf2"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"hash"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"
)

// Certificate is a KSeF certificate with its private key
type Certificate struct {
	Cert *x509.Certificate
	Key  crypto.Signer
}

// ReadCertificate reads a certificate (PEM or DER) and its private key (PEM
// or DER: PKCS#8, PKCS#1 or SEC 1, or PKCS#8 encrypted with password) and
// checks that they belong together and that the certificate can log in to
// KSeF
func ReadCertificate(certData, keyData []byte, password string) (*Certificate, error) {
	cert, err := parseCertificate(certData)
	if err != nil {
		return nil, err
	}
	key, err := parsePrivateKey(keyData, password)
	if err != nil {
		return nil, err
	}
	if err := checkKeyType(key); err != nil {
		return nil, err
	}
	pub, ok := key.Public().(interface{ Equal(crypto.PublicKey) bool })
	if !ok || !pub.Equal(cert.PublicKey) {
		return nil, i18n.NewError("the private key does not belong to the certificate")
	}
	if cert.KeyUsage != 0 && cert.KeyUsage&x509.KeyUsageDigitalSignature == 0 {
		if cert.KeyUsage&x509.KeyUsageContentCommitment != 0 {
			return nil, i18n.NewError("this is an Offline certificate (non-repudiation): it signs invoices issued offline and cannot log in; request an Authentication certificate in KSeF")
		}
		return nil, i18n.NewError("the certificate cannot sign (no Digital Signature key usage), so it cannot log in to KSeF")
	}
	return &Certificate{Cert: cert, Key: key}, nil
}

// PEM returns the certificate and its key as aga stores them: PEM, the key
// unencrypted PKCS#8
func (c *Certificate) PEM() (cert, key string, err error) {
	der, err := x509.MarshalPKCS8PrivateKey(c.Key)
	if err != nil {
		return "", "", i18n.Wrap(err, "write the private key: %v", err)
	}
	cert = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Cert.Raw}))
	key = string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	return cert, key, nil
}

// Expired reports whether the certificate is no longer valid at now
func (c *Certificate) Expired(now time.Time) bool {
	return now.After(c.Cert.NotAfter)
}

// Name is the certificate's common name, or its whole subject without one
func (c *Certificate) Name() string {
	if c.Cert.Subject.CommonName != "" {
		return c.Cert.Subject.CommonName
	}
	return c.Cert.Subject.String()
}

func parseCertificate(data []byte) (*x509.Certificate, error) {
	der := data
	if bytes.Contains(data, []byte("-----BEGIN")) {
		der = nil
		for rest := data; ; {
			var block *pem.Block
			block, rest = pem.Decode(rest)
			if block == nil {
				break
			}
			if block.Type == "CERTIFICATE" {
				der = block.Bytes
				break
			}
		}
		if der == nil {
			return nil, i18n.NewError("read the certificate: no CERTIFICATE block in the PEM file")
		}
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, i18n.Wrap(err, "read the certificate: %v", err)
	}
	return cert, nil
}

func parsePrivateKey(data []byte, password string) (crypto.Signer, error) {
	if !bytes.Contains(data, []byte("-----BEGIN")) {
		return parsePrivateKeyDER(data, password)
	}
	for rest := data; ; {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			return nil, i18n.NewError("read the private key: no private key block in the PEM file")
		}
		switch block.Type {
		case "PRIVATE KEY", "RSA PRIVATE KEY", "EC PRIVATE KEY":
			if block.Headers["Proc-Type"] != "" {
				return nil, i18n.NewError("read the private key: legacy PEM encryption is not supported; convert the key with: openssl pkcs8 -topk8 -v2 aes-256-cbc")
			}
			return parsePrivateKeyDER(block.Bytes, "")
		case "ENCRYPTED PRIVATE KEY":
			return decryptPrivateKey(block.Bytes, password)
		}
	}
}

// parsePrivateKeyDER reads an unencrypted PKCS#8, PKCS#1 or SEC 1 key, or an
// encrypted PKCS#8 one
func parsePrivateKeyDER(der []byte, password string) (crypto.Signer, error) {
	if key, err := x509.ParsePKCS8PrivateKey(der); err == nil {
		return signer(key)
	}
	if key, err := x509.ParsePKCS1PrivateKey(der); err == nil {
		return key, nil
	}
	if key, err := x509.ParseECPrivateKey(der); err == nil {
		return key, nil
	}
	var info encryptedPrivateKeyInfo
	if _, err := asn1.Unmarshal(der, &info); err == nil && info.Algo.Algorithm.Equal(oidPBES2) {
		return decryptPrivateKey(der, password)
	}
	return nil, i18n.NewError("read the private key: not a PKCS#8, PKCS#1 or SEC 1 key")
}

func signer(key any) (crypto.Signer, error) {
	s, ok := key.(crypto.Signer)
	if !ok {
		return nil, i18n.NewError("read the private key: %T cannot sign", key)
	}
	return s, nil
}

// checkKeyType accepts the keys KSeF takes: RSA of 2048 bits or more, and EC
// P-256
func checkKeyType(key crypto.Signer) error {
	switch k := key.(type) {
	case *rsa.PrivateKey:
		if k.N.BitLen() >= 2048 {
			return nil
		}
		return i18n.NewError("the RSA key has %d bits; KSeF takes RSA keys of 2048 bits or more", k.N.BitLen())
	case *ecdsa.PrivateKey:
		if k.Curve == elliptic.P256() {
			return nil
		}
		return i18n.NewError("the EC key is on curve %s; KSeF takes EC keys on P-256", k.Curve.Params().Name)
	}
	return i18n.NewError("the private key is %T; KSeF takes RSA or EC P-256 keys", key)
}

// encrypted PKCS#8 (RFC 5208) with PBES2 and PBKDF2 (RFC 8018)
var (
	oidPBES2      = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 5, 13}
	oidPBKDF2     = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 5, 12}
	oidHMACSHA1   = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 7}
	oidHMACSHA256 = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 9}
	oidHMACSHA512 = asn1.ObjectIdentifier{1, 2, 840, 113549, 2, 11}
	oidAES128CBC  = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 1, 2}
	oidAES192CBC  = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 1, 22}
	oidAES256CBC  = asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 1, 42}
)

type encryptedPrivateKeyInfo struct {
	Algo pkix.AlgorithmIdentifier
	Data []byte
}

type pbes2Params struct {
	KDF    pkix.AlgorithmIdentifier
	Cipher pkix.AlgorithmIdentifier
}

type pbkdf2Params struct {
	Salt      []byte
	Iter      int
	KeyLength int                      `asn1:"optional"`
	PRF       pkix.AlgorithmIdentifier `asn1:"optional"`
}

// errUnsupportedEncryption names a key encryption aga does not read
var errUnsupportedEncryption = i18n.NewError("read the private key: unsupported encryption; convert the key with: openssl pkcs8 -topk8 -v2 aes-256-cbc")

// decryptPrivateKey decrypts a PKCS#8 key encrypted with PBES2: PBKDF2 with
// HMAC-SHA-1, SHA-256 or SHA-512, and AES-CBC
func decryptPrivateKey(der []byte, password string) (crypto.Signer, error) {
	if password == "" {
		return nil, i18n.NewError("the private key is encrypted; pass its password with --key-password-file, or on standard input with --key-password-stdin")
	}
	var info encryptedPrivateKeyInfo
	if _, err := asn1.Unmarshal(der, &info); err != nil {
		return nil, i18n.Wrap(err, "read the private key: %v", err)
	}
	if !info.Algo.Algorithm.Equal(oidPBES2) {
		return nil, errUnsupportedEncryption
	}
	var params pbes2Params
	if _, err := asn1.Unmarshal(info.Algo.Parameters.FullBytes, &params); err != nil {
		return nil, i18n.Wrap(err, "read the private key: %v", err)
	}
	var kdf pbkdf2Params
	if !params.KDF.Algorithm.Equal(oidPBKDF2) {
		return nil, errUnsupportedEncryption
	}
	if _, err := asn1.Unmarshal(params.KDF.Parameters.FullBytes, &kdf); err != nil {
		return nil, i18n.Wrap(err, "read the private key: %v", err)
	}
	var prf func() hash.Hash
	switch {
	case len(kdf.PRF.Algorithm) == 0, kdf.PRF.Algorithm.Equal(oidHMACSHA1):
		prf = sha1.New
	case kdf.PRF.Algorithm.Equal(oidHMACSHA256):
		prf = sha256.New
	case kdf.PRF.Algorithm.Equal(oidHMACSHA512):
		prf = sha512.New
	default:
		return nil, errUnsupportedEncryption
	}
	var keyLen int
	switch {
	case params.Cipher.Algorithm.Equal(oidAES128CBC):
		keyLen = 16
	case params.Cipher.Algorithm.Equal(oidAES192CBC):
		keyLen = 24
	case params.Cipher.Algorithm.Equal(oidAES256CBC):
		keyLen = 32
	default:
		return nil, errUnsupportedEncryption
	}
	var iv []byte
	if _, err := asn1.Unmarshal(params.Cipher.Parameters.FullBytes, &iv); err != nil || len(iv) != aes.BlockSize {
		return nil, i18n.NewError("read the private key: bad AES-CBC parameters")
	}
	if (kdf.KeyLength != 0 && kdf.KeyLength != keyLen) || kdf.Iter < 1 {
		return nil, i18n.NewError("read the private key: bad PBKDF2 parameters")
	}
	if len(info.Data) == 0 || len(info.Data)%aes.BlockSize != 0 {
		return nil, i18n.NewError("read the private key: bad encrypted data")
	}

	key, err := pbkdf2.Key(prf, password, kdf.Salt, kdf.Iter, keyLen)
	if err != nil {
		return nil, i18n.Wrap(err, "read the private key: %v", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, i18n.Wrap(err, "read the private key: %v", err)
	}
	plain := make([]byte, len(info.Data))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plain, info.Data)

	// a wrong password gives garbage: bad padding, or no PKCS#8 inside
	errPassword := i18n.NewError("wrong password for the private key")
	pad := int(plain[len(plain)-1])
	if pad == 0 || pad > aes.BlockSize || !bytes.Equal(plain[len(plain)-pad:], bytes.Repeat([]byte{byte(pad)}, pad)) {
		return nil, errPassword
	}
	k, err := x509.ParsePKCS8PrivateKey(plain[:len(plain)-pad])
	if err != nil {
		return nil, errPassword
	}
	return signer(k)
}
