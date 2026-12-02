package ksef

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"math/big"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var testNow = time.Date(2026, 10, 31, 9, 0, 0, 0, time.UTC)

func selfSigned(t *testing.T, pub, priv any) []byte {
	t.Helper()
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test"},
		NotBefore: testNow.Add(-time.Hour), NotAfter: testNow.AddDate(1, 0, 0)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, priv)
	require.NoError(t, err)
	return der
}

func rsaCert(t *testing.T) (*rsa.PrivateKey, []byte) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	return key, selfSigned(t, &key.PublicKey, key)
}

func TestPickCertificate(t *testing.T) {
	oldKey, oldDER := rsaCert(t)
	newKey, newDER := rsaCert(t)
	certs := []PublicKeyCertificate{
		{Certificate: oldDER, PublicKeyID: "old", ValidFrom: testNow.AddDate(-1, 0, 0), ValidTo: testNow.AddDate(1, 0, 0),
			Usage: []string{UsageTokenEncryption, UsageSymmetricKeyEncryption}},
		{Certificate: newDER, PublicKeyID: "new", ValidFrom: testNow.AddDate(0, -1, 0), ValidTo: testNow.AddDate(1, 0, 0),
			Usage: []string{UsageTokenEncryption}},
		{Certificate: newDER, PublicKeyID: "expired", ValidFrom: testNow.AddDate(-2, 0, 0), ValidTo: testNow.AddDate(0, 0, -1),
			Usage: []string{UsageSymmetricKeyEncryption}},
	}

	key, id, err := pickCertificate(certs, UsageTokenEncryption, testNow)
	require.NoError(t, err)
	assert.Equal(t, "new", id, "the most recent valid certificate")
	assert.Equal(t, newKey.PublicKey.N, key.N)

	key, id, err = pickCertificate(certs, UsageSymmetricKeyEncryption, testNow)
	require.NoError(t, err)
	assert.Equal(t, "old", id, "an expired certificate is not used")
	assert.Equal(t, oldKey.PublicKey.N, key.N)

	_, _, err = pickCertificate(certs, UsageSymmetricKeyEncryption, testNow.AddDate(2, 0, 0))
	assert.ErrorContains(t, err, "KSeF published no valid public key for SymmetricKeyEncryption")
}

func TestPickCertificateRejectsOtherKeys(t *testing.T) {
	ec, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	certs := []PublicKeyCertificate{{Certificate: selfSigned(t, &ec.PublicKey, ec), ValidFrom: testNow.Add(-time.Hour),
		ValidTo: testNow.Add(time.Hour), Usage: []string{UsageTokenEncryption}}}
	_, _, err = pickCertificate(certs, UsageTokenEncryption, testNow)
	assert.ErrorContains(t, err, "is not an RSA key")

	certs[0].Certificate = []byte("not DER")
	_, _, err = pickCertificate(certs, UsageTokenEncryption, testNow)
	assert.ErrorContains(t, err, "read the KSeF public key certificate")
}

func TestEncryptRSA(t *testing.T) {
	key, _ := rsaCert(t)
	out, err := encryptRSA(&key.PublicKey, []byte("token|1761901200000"))
	require.NoError(t, err)
	plain, err := rsa.DecryptOAEP(sha256.New(), nil, key, out, nil)
	require.NoError(t, err)
	assert.Equal(t, "token|1761901200000", string(plain))
}

func TestEncryptAES(t *testing.T) {
	key := make([]byte, 32)
	iv := make([]byte, 16)
	for i := range key {
		key[i] = byte(i)
	}
	for _, size := range []int{0, 5, 16, 33} {
		plain := make([]byte, size)
		out, err := encryptAES(key, iv, plain)
		require.NoError(t, err)
		require.Zero(t, len(out)%16)
		assert.Equal(t, (size/16+1)*16, len(out), "PKCS#7 always pads, a full block when aligned")

		block, err := aes.NewCipher(key)
		require.NoError(t, err)
		dec := make([]byte, len(out))
		cipher.NewCBCDecrypter(block, iv).CryptBlocks(dec, out)
		pad := int(dec[len(dec)-1])
		assert.Equal(t, plain, dec[:len(dec)-pad])
	}

	_, err := encryptAES(key, iv[:8], []byte("x"))
	assert.ErrorContains(t, err, "the IV must be 16 bytes")
	_, err = encryptAES(key[:7], iv, []byte("x"))
	assert.Error(t, err)
}

func TestSHA256Encodings(t *testing.T) {
	// SHA-256 of "abc"
	assert.Equal(t, "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad", SHA256Hex([]byte("abc")))
	assert.Equal(t, "ungWv48Bz+pBQUDeXa4iI7ADYaOWF3qctBD/YfIAFa0=", SHA256Base64([]byte("abc")))
	assert.Equal(t, "ungWv48Bz-pBQUDeXa4iI7ADYaOWF3qctBD_YfIAFa0", SHA256Base64URL([]byte("abc")))
}
