package ksef

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// the password of the encrypted keys in testdata/xades
const fixturePassword = "test-password"

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "xades", name))
	require.NoError(t, err)
	return data
}

// fixtureCertificate reads a certificate of testdata/xades with its key
func fixtureCertificate(t *testing.T, cert, key string) *Certificate {
	t.Helper()
	c, err := ReadCertificate(fixture(t, cert), fixture(t, key), fixturePassword)
	require.NoError(t, err)
	return c
}

func pemBody(t *testing.T, data []byte) []byte {
	t.Helper()
	block, _ := pem.Decode(data)
	require.NotNil(t, block)
	return block.Bytes
}

func TestReadCertificate(t *testing.T) {
	tests := []struct {
		name, cert, key, password string
		keyType                   any
	}{
		{"EC, PKCS#8", "ec.crt", "ec.key", "", &ecdsa.PrivateKey{}},
		{"EC, SEC 1", "ec.crt", "ec-sec1.key", "", &ecdsa.PrivateKey{}},
		{"EC, encrypted PKCS#8 (PBKDF2-SHA256, AES-256)", "ec.crt", "ec-enc.key", fixturePassword, &ecdsa.PrivateKey{}},
		{"RSA, PKCS#1", "rsa.crt", "rsa.key", "", &rsa.PrivateKey{}},
		{"RSA, encrypted PKCS#8 (PBKDF2-SHA1, AES-128)", "rsa.crt", "rsa-enc.key", fixturePassword, &rsa.PrivateKey{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, err := ReadCertificate(fixture(t, tt.cert), fixture(t, tt.key), tt.password)
			require.NoError(t, err)
			assert.IsType(t, tt.keyType, c.Key)
			assert.Equal(t, "Agnieszka Test (uwierzytelnienie)", c.Name())
		})
	}
}

func TestReadCertificateDER(t *testing.T) {
	certDER := pemBody(t, fixture(t, "ec.crt"))
	for name, key := range map[string][]byte{
		"PKCS#8":           pemBody(t, fixture(t, "ec.key")),
		"SEC 1":            pemBody(t, fixture(t, "ec-sec1.key")),
		"encrypted PKCS#8": pemBody(t, fixture(t, "ec-enc.key")),
	} {
		t.Run(name, func(t *testing.T) {
			c, err := ReadCertificate(certDER, key, fixturePassword)
			require.NoError(t, err)
			assert.IsType(t, &ecdsa.PrivateKey{}, c.Key)
		})
	}
}

func TestReadCertificateOneFile(t *testing.T) {
	both := append(fixture(t, "ec.key"), fixture(t, "ec.crt")...)
	_, err := ReadCertificate(both, both, "")
	assert.NoError(t, err)
}

func TestReadCertificateRefused(t *testing.T) {
	tests := []struct {
		name, cert, key, password, want string
	}{
		{"wrong password", "ec.crt", "ec-enc.key", "wrong", "wrong password for the private key"},
		{"wrong password, RSA", "rsa.crt", "rsa-enc.key", "wrong", "wrong password for the private key"},
		{"no password", "ec.crt", "ec-enc.key", "", "--key-password-stdin"},
		{"mismatched pair", "ec.crt", "offline.key", "", "does not belong to the certificate"},
		{"an RSA key for an EC certificate", "ec.crt", "rsa.key", "", "does not belong to the certificate"},
		{"Offline certificate", "offline.crt", "offline.key", "", "Offline certificate"},
		{"a key for a certificate", "ec.key", "ec.key", "", "no CERTIFICATE block"},
		{"a certificate for a key", "ec.crt", "ec.crt", "", "no private key block"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ReadCertificate(fixture(t, tt.cert), fixture(t, tt.key), tt.password)
			assert.ErrorContains(t, err, tt.want)
		})
	}
}

func TestReadCertificateKeyTypes(t *testing.T) {
	small, err := rsa.GenerateKey(rand.Reader, 1024)
	require.NoError(t, err)
	p384, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	require.NoError(t, err)
	for name, tt := range map[string]struct {
		key  any
		want string
	}{
		"RSA 1024": {small, "has 1024 bits"},
		"EC P-384": {p384, "curve P-384"},
	} {
		t.Run(name, func(t *testing.T) {
			var der []byte
			switch k := tt.key.(type) {
			case *rsa.PrivateKey:
				der = selfSigned(t, &k.PublicKey, k)
			case *ecdsa.PrivateKey:
				der = selfSigned(t, &k.PublicKey, k)
			}
			keyDER, err := x509.MarshalPKCS8PrivateKey(tt.key)
			require.NoError(t, err)
			_, err = ReadCertificate(der, keyDER, "")
			assert.ErrorContains(t, err, tt.want)
		})
	}
}

func TestReadCertificateWithoutKeyUsage(t *testing.T) {
	// a self-signed certificate without the key usage extension may do
	// anything, so it may log in (the KSeF test environment takes those)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	der := selfSigned(t, &key.PublicKey, key)
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	_, err = ReadCertificate(der, keyDER, "")
	assert.NoError(t, err)
}

func TestCertificatePEMRoundTrip(t *testing.T) {
	c := fixtureCertificate(t, "rsa.crt", "rsa-enc.key")
	cert, key, err := c.PEM()
	require.NoError(t, err)
	assert.Contains(t, key, "-----BEGIN PRIVATE KEY-----")

	back, err := ReadCertificate([]byte(cert), []byte(key), "")
	require.NoError(t, err)
	assert.Equal(t, c.Cert.Raw, back.Cert.Raw)
	assert.True(t, c.Key.(*rsa.PrivateKey).Equal(back.Key))
}

func TestCertificateExpired(t *testing.T) {
	c := fixtureCertificate(t, "ec.crt", "ec.key")
	assert.False(t, c.Expired(c.Cert.NotAfter))
	assert.True(t, c.Expired(c.Cert.NotAfter.Add(time.Second)))
}
