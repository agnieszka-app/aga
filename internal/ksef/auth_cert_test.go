package ksef

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/ksef/fake"
	"github.com/agnieszka-app/aga/internal/testenv"
	"github.com/agnieszka-app/aga/internal/types"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCertificateAuthentication(t *testing.T) {
	for _, files := range [][2]string{{"ec.crt", "ec-enc.key"}, {"rsa.crt", "rsa.key"}} {
		t.Run(files[0], func(t *testing.T) {
			c := fixtureCertificate(t, files[0], files[1])
			f := fake.New(t, testNIP, testToken)
			f.Certificate = c.Cert
			f.AuthPolls = 1
			api := newTestAPI(t, f, CertificateAuthenticator{NIP: testNIP, Certificate: c})

			require.NoError(t, ping(context.Background(), api))
			assert.Equal(t, []string{
				"POST /auth/challenge",
				"POST /auth/xades-signature",
				"GET /auth/20261031-AU-0000000002-00",
				"GET /auth/20261031-AU-0000000002-00",
				"POST /auth/token/redeem",
				"GET /auth/sessions",
			}, f.Requests())
		})
	}
}

func TestCertificateAuthenticationRefused(t *testing.T) {
	ec := fixtureCertificate(t, "ec.crt", "ec.key")
	rsaCert := fixtureCertificate(t, "rsa.crt", "rsa.key")
	tests := []struct {
		name     string
		accepted *Certificate
		auth     CertificateAuthenticator
		want     string
	}{
		{"signed with another key", ec, CertificateAuthenticator{NIP: testNIP, Certificate: &Certificate{Cert: ec.Cert, Key: rsaCert.Key}},
			"HTTP 400, 9105 Nieprawidłowy podpis."},
		{"a certificate KSeF does not take", rsaCert, CertificateAuthenticator{NIP: testNIP, Certificate: ec},
			"KSeF refused the authentication: 460 Uwierzytelnianie zakończone niepowodzeniem z powodu błędu certyfikatu: Niepoprawny certyfikat (check the certificate"},
		{"no permissions for the NIP", ec, CertificateAuthenticator{NIP: "1234563218", Certificate: ec},
			"KSeF refused the authentication: 415 Uwierzytelnianie zakończone niepowodzeniem: Brak przypisanych uprawnień (check the certificate, its owner's permissions for NIP 1234563218"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := fake.New(t, testNIP, testToken)
			f.Certificate = tt.accepted.Cert
			api := newTestAPI(t, f, tt.auth)
			err := ping(context.Background(), api)
			assert.ErrorContains(t, err, tt.want)
			assert.Zero(t, f.Count("POST /auth/token/redeem"))
		})
	}
}

func TestCertificateAuthenticationExpired(t *testing.T) {
	c := fixtureCertificate(t, "ec.crt", "ec.key")
	f := fake.New(t, testNIP, testToken)
	f.Certificate = c.Cert
	api := newTestAPI(t, f, CertificateAuthenticator{NIP: testNIP, Certificate: c})
	api.Now = func() time.Time { return c.Cert.NotAfter.AddDate(0, 0, 1) }

	err := ping(context.Background(), api)
	assert.ErrorContains(t, err, "the KSeF certificate expired on "+c.Cert.NotAfter.Format(time.DateOnly))
	assert.Empty(t, f.Requests(), "nothing is sent with an expired certificate")
}

func TestNewAuthenticator(t *testing.T) {
	c := fixtureCertificate(t, "ec.crt", "ec.key")
	cert, key, err := c.PEM()
	require.NoError(t, err)
	tokenOnly := types.KSeFCredentials{NIP: testNIP, Token: testToken}
	both := types.KSeFCredentials{NIP: testNIP, Token: testToken, Certificate: cert, PrivateKey: key}
	certOnly := types.KSeFCredentials{NIP: testNIP, Certificate: cert, PrivateKey: key}

	withAuth := func(creds types.KSeFCredentials, auth string) *types.KSeFCredentials {
		creds.Auth = auth
		return &creds
	}
	tests := []struct {
		name  string
		creds *types.KSeFCredentials
		want  string // "token", "certificate" or the error
	}{
		{"a token", &tokenOnly, "token"},
		{"a certificate", &certOnly, "certificate"},
		{"both: the certificate", &both, "certificate"},
		{"both, the token chosen", withAuth(both, types.AuthToken), "token"},
		{"the certificate chosen, none stored", withAuth(tokenOnly, types.AuthCertificate), "but none is stored; store one with --cert and --key"},
		{"the token chosen, none stored", withAuth(certOnly, types.AuthToken), "but none is stored; store one with --token"},
		{"neither", &types.KSeFCredentials{NIP: testNIP}, "but none is stored; store one with --token"},
		{"unknown login", withAuth(both, "password"), `KSeF login "password" is not token or certificate`},
		{"a broken certificate", &types.KSeFCredentials{NIP: testNIP, Certificate: cert, PrivateKey: "junk"}, "the stored KSeF certificate: read the private key"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			auth, err := NewAuthenticator(tt.creds)
			switch a := auth.(type) {
			case TokenAuthenticator:
				assert.Equal(t, "token", tt.want)
				assert.Equal(t, TokenAuthenticator{NIP: testNIP, Token: testToken}, a)
			case CertificateAuthenticator:
				assert.Equal(t, "certificate", tt.want)
				assert.Equal(t, testNIP, a.NIP)
				assert.Equal(t, c.Cert.Raw, a.Certificate.Cert.Raw)
			default:
				assert.ErrorContains(t, err, tt.want)
			}
		})
	}
}

func TestCredentialsWithCertificate(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	t.Setenv("AGA_INSECURE_STORAGE", "true")
	books := t.TempDir()
	c := fixtureCertificate(t, "rsa.crt", "rsa-enc.key")
	cert, key, err := c.PEM()
	require.NoError(t, err)

	creds := &types.KSeFCredentials{Token: testToken, Certificate: cert, PrivateKey: key}
	require.NoError(t, SaveCredentials(books, testID, creds))
	loaded, err := LoadCredentials(books, testID)
	require.NoError(t, err)
	assert.Equal(t, creds, loaded)
	for _, name := range []string{"ksef_credentials.", "ksef_certificate.", "ksef_private_key."} {
		assert.FileExists(t, filepath.Join(books, ".credentials", name+testID+".cred"))
	}

	// a configuration without a certificate removes the stored one
	require.NoError(t, SaveCredentials(books, testID, &types.KSeFCredentials{Token: testToken}))
	loaded, err = LoadCredentials(books, testID)
	require.NoError(t, err)
	assert.Empty(t, loaded.Certificate)
	assert.Empty(t, loaded.PrivateKey)
	assert.NoFileExists(t, filepath.Join(books, ".credentials", "ksef_certificate."+testID+".cred"))
}

func TestCredentialsCertificateWithoutKey(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	t.Setenv("AGA_INSECURE_STORAGE", "true")
	books := t.TempDir()
	cert, _, err := fixtureCertificate(t, "ec.crt", "ec.key").PEM()
	require.NoError(t, err)
	require.NoError(t, SaveCredentials(books, testID, &types.KSeFCredentials{Certificate: cert}))
	_, err = LoadCredentials(books, testID)
	assert.ErrorContains(t, err, "the KSeF certificate is stored without its private key")
}
