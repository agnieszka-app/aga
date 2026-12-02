package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/ksef"
	"github.com/agnieszka-app/aga/internal/types"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestKSeFStatus(t *testing.T) {
	c, certCreds := storedCertificate(t)
	withToken := *certCreds
	withToken.Token = sendToken
	withToken.Environment = "prod"
	tokenOnly := &types.KSeFCredentials{NIP: sendNIP, Token: sendToken, Environment: "prod"}
	oldCert := *certCreds
	oldCert.Token, oldCert.Auth = sendToken, types.AuthToken
	connect := []string{
		"aga ksef config --token <token>",
		"aga ksef config --cert <ksef.crt> --key <ksef.key> --key-password-file <key-password.txt>",
	}
	trial := books.Config{KSeF: &books.KSeFConfig{Environment: "test"}}

	for name, tt := range map[string]struct {
		cfg      books.Config
		creds    *types.KSeFCredentials
		err      error
		now      time.Time
		line     string
		prefix   bool // line is only the start of the header line
		title    string
		why      int
		commands []string
	}{
		"nothing stored, no ksef block": {err: ksef.ErrNoCredentials, title: "Connect aga to KSeF", why: 3, commands: connect},
		"nothing stored, trial books":   {cfg: trial, err: ksef.ErrNoCredentials, title: "Connect aga to KSeF", why: 2, commands: connect},
		"a locked keychain":             {err: errors.New("keychain locked"), line: "KSeF: could not read the credentials: keychain locked"},
		"prod token":                    {creds: tokenOnly, line: "KSeF: prod · token · NIP " + sendNIP},
		"test environment": {creds: &types.KSeFCredentials{NIP: sendNIP, Token: sendToken, Environment: "test"},
			line: "KSeF: test · token · NIP " + sendNIP + " (trial books: the KSeF test environment, no legal invoices)"},
		"a valid certificate": {creds: certCreds, now: configNow,
			line: "KSeF: test · certificate until 2036-10-16 · NIP " + sendNIP + " (trial books: the KSeF test environment, no legal invoices)"},
		"an unreadable certificate": {creds: &types.KSeFCredentials{NIP: sendNIP, Environment: "prod", Certificate: "junk", PrivateKey: "junk"},
			line: "KSeF: prod · certificate: ", prefix: true},
		"a certificate expiring in 10 days": {creds: certCreds, now: c.Cert.NotAfter.AddDate(0, 0, -10),
			line:  "KSeF: test · certificate until 2036-10-16 · NIP " + sendNIP + " (trial books: the KSeF test environment, no legal invoices)",
			title: "Renew the KSeF certificate", why: 1, commands: []string{
				"aga ksef config --cert <ksef.crt> --key <ksef.key> --key-password-file <key-password.txt>",
			}},
		"an expired certificate with a token": {creds: &withToken, now: c.Cert.NotAfter.AddDate(0, 0, 1),
			line:  "KSeF: prod · certificate until 2036-10-16 · NIP " + sendNIP,
			title: "Renew the KSeF certificate", why: 1, commands: []string{
				"aga ksef config --cert <ksef.crt> --key <ksef.key> --key-password-file <key-password.txt>",
				"aga ksef config --auth token   # meanwhile, log in with the stored token",
			}},
		"a token login beside an old certificate": {creds: &oldCert, now: c.Cert.NotAfter.AddDate(0, 0, 1),
			line: "KSeF: test · token · NIP " + sendNIP + " (trial books: the KSeF test environment, no legal invoices)"},
	} {
		t.Run(name, func(t *testing.T) {
			line, step := ksefStatus(tt.cfg, tt.creds, tt.err, tt.now)
			if tt.prefix {
				assert.True(t, strings.HasPrefix(line, tt.line), line)
			} else {
				assert.Equal(t, tt.line, line)
			}
			if tt.title == "" {
				assert.Nil(t, step)
				return
			}
			require.NotNil(t, step)
			assert.Equal(t, tt.title, step.Title)
			assert.Len(t, step.Why, tt.why)
			assert.Equal(t, tt.commands, step.Commands)
		})
	}

	_, step := ksefStatus(books.Config{}, nil, ksef.ErrNoCredentials, configNow)
	require.NotNil(t, step)
	assert.Equal(t, "for trial books on the KSeF test environment add --env test", step.Why[2], "books without a ksef block")
}

func TestKSeFStatus_RenewWhy(t *testing.T) {
	c, creds := storedCertificate(t)
	_, step := ksefStatus(books.Config{}, creds, nil, c.Cert.NotAfter.AddDate(0, 0, -10))
	require.NotNil(t, step)
	assert.Equal(t, []string{"the KSeF certificate expires on 2036-10-16: request a new one in KSeF (MCU)"}, step.Why)
	_, step = ksefStatus(books.Config{}, creds, nil, c.Cert.NotAfter.AddDate(0, 0, 1))
	require.NotNil(t, step)
	assert.Equal(t, []string{"the KSeF certificate expired on 2036-10-16: request a new one in KSeF (MCU)"}, step.Why)
	_, step = ksefStatus(books.Config{}, creds, nil, c.Cert.NotAfter.AddDate(0, 0, -40))
	assert.Nil(t, step, "40 days ahead: nothing to do yet")
}

// runSuggested runs a suggested ksef config line with its placeholders and
// file names filled in, the key's password saved in key-password.txt as a
// user saves it; a path with a space, as under C:\Users\Jan Kowalski, stays
// one argument
func runSuggested(t *testing.T, line string) {
	t.Helper()
	password := filepath.Join(t.TempDir(), "key-password.txt")
	require.NoError(t, os.WriteFile(password, []byte("test-password\n"), 0o600))
	r := strings.NewReplacer("<token>", sendToken, "<ksef.crt>", certFixture("ec.crt"), "<ksef.key>", certFixture("ec-enc.key"), "<key-password.txt>", password)
	args := strings.Fields(strings.TrimPrefix(line, "aga ksef config "))
	for i, arg := range args {
		args[i] = r.Replace(arg)
	}
	_, err := runKSeFConfig(t, "", configNow, args...)
	require.NoError(t, err, line)
}

func TestKSeFStatus_SuggestedCommandsWork(t *testing.T) {
	r := newTestBooks(t)
	_, step := ksefStatus(books.Config{}, nil, ksef.ErrNoCredentials, configNow)
	require.NotNil(t, step)

	runSuggested(t, step.Commands[0])
	creds := storedKSeF(t, r)
	assert.Equal(t, &types.KSeFCredentials{NIP: sendNIP, Token: sendToken, Environment: "prod"}, creds)

	runSuggested(t, step.Commands[1])
	creds = storedKSeF(t, r)
	assert.Equal(t, sendToken, creds.Token, "the token stays")
	assert.Equal(t, types.AuthCertificate, creds.AuthMethod())

	// the renewal keeps the stored token and the environment
	c, err := ksef.ReadCertificate([]byte(creds.Certificate), []byte(creds.PrivateKey), "")
	require.NoError(t, err)
	_, step = ksefStatus(books.Config{}, creds, nil, c.Cert.NotAfter.AddDate(0, 0, -5))
	require.NotNil(t, step)
	runSuggested(t, step.Commands[0])
	creds = storedKSeF(t, r)
	assert.Equal(t, sendToken, creds.Token)
	assert.Equal(t, "prod", creds.Environment)
	assert.NotEmpty(t, creds.Certificate)
}

func TestNext_KSeF(t *testing.T) {
	septemberBooks(t)

	out := runNext(t)
	assert.NotContains(t, out, "\nKSeF:", "nothing stored: no header line")
	assert.Contains(t, out, "\n1. Connect aga to KSeF\n")

	setKSeFCredentials(t, "test")
	out = runNext(t)
	assert.Contains(t, out, "invoices: 1\nKSeF: test · token · NIP 5555555555 (trial books: the KSeF test environment, no legal invoices)\n")
	assert.NotContains(t, out, "Connect aga to KSeF")

	// a store that cannot be read
	cred := filepath.Join(os.Getenv(booksDirEnv), ".credentials", "ksef_credentials."+ksefTestID+".cred")
	require.NoError(t, os.WriteFile(cred, []byte("not json"), 0o600))
	out = runNext(t)
	assert.Contains(t, out, "\nKSeF: could not read the credentials: failed to load KSeF credentials: ")
	assert.Contains(t, out, "\n1. Record payments when they arrive\n", "no KSeF step, and next goes on")
}
