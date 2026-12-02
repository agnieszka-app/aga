package cmd

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/credentials"
	"github.com/agnieszka-app/aga/internal/ksef"
	"github.com/agnieszka-app/aga/internal/testenv"
	"github.com/agnieszka-app/aga/internal/types"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zalando/go-keyring"
)

// the KSeF certificates of the ksef package's tests; the encrypted keys'
// password is test-password, and the certificates are valid until 2036-10-16
const certFixtures = "../internal/ksef/testdata/xades"

func certFixture(name string) string { return filepath.Join(certFixtures, name) }

var configNow = time.Date(2026, 10, 31, 9, 0, 0, 0, time.UTC)

func runKSeFConfig(t *testing.T, input string, now time.Time, args ...string) (string, error) {
	t.Helper()
	o := &ksefConfigOptions{}
	parseOpts(t, o, args...)
	r, err := openBooks()
	require.NoError(t, err)
	s, out, _ := testStreams(input)
	err = o.run(context.Background(), r, s, now)
	return out.String(), err
}

// certificateArgs stores the EC fixture certificate, its key encrypted
func certificateArgs(extra ...string) []string {
	return append([]string{"--cert", certFixture("ec.crt"), "--key", certFixture("ec-enc.key"), "--key-password-stdin"}, extra...)
}

// passwordFileArgs stores the EC fixture certificate, its key's password
// read from a file holding content
func passwordFileArgs(t *testing.T, content string) []string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "key-password.txt")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return []string{"--cert", certFixture("ec.crt"), "--key", certFixture("ec-enc.key"), "--key-password-file", path}
}

// storedKSeF is how the books r log in, as the KSeF commands load it
func storedKSeF(t *testing.T, r *repo.Repo) *types.KSeFCredentials {
	t.Helper()
	creds, err := booksKSeF(r)
	require.NoError(t, err)
	return creds
}

// ksefBlock is the ksef block of the books' config.json
func ksefBlock(t *testing.T, r *repo.Repo) *books.KSeFConfig {
	t.Helper()
	c, err := books.LoadConfig(r.FS())
	require.NoError(t, err)
	return c.KSeF
}

func TestKSeFConfig_Certificate(t *testing.T) {
	r := newTestBooks(t)
	out, err := runKSeFConfig(t, "test-password\n", configNow, certificateArgs()...)
	require.NoError(t, err)
	assert.Contains(t, out, "KSeF configuration saved")
	assert.Contains(t, out, "KSeF configuration of the books in "+r.Dir()+":")
	assert.Regexp(t, `NIP: +5555555555`, out)
	assert.Regexp(t, `Certificate: +Agnieszka Test \(uwierzytelnienie\), valid until 2036-10-16`, out)
	assert.Regexp(t, `Login with: +certificate`, out)
	assert.Regexp(t, `Environment: +prod`, out, "new books are on prod")
	assert.Regexp(t, `Stored in: +.*ksef_credentials\.[0-9a-f]{16}\.cred \(insecure storage\)`, out)
	assert.NotContains(t, out, "Token")

	assert.Equal(t, "config: ksef prod", lastCommitMessage(t, r))
	block := ksefBlock(t, r)
	require.NotNil(t, block)
	assert.Equal(t, "prod", block.Environment)
	assert.Regexp(t, `^[0-9a-f]{16}$`, block.Credentials)

	creds := storedKSeF(t, r)
	assert.Empty(t, creds.Token)
	assert.Equal(t, "5555555555", creds.NIP, "the books' NIP")
	assert.Equal(t, "prod", creds.Environment)
	assert.Equal(t, types.AuthCertificate, creds.AuthMethod())
	assert.Contains(t, creds.PrivateKey, "-----BEGIN PRIVATE KEY-----", "stored decrypted")

	out, err = runKSeFConfig(t, "", configNow)
	require.NoError(t, err)
	assert.Regexp(t, `Certificate: +Agnieszka Test \(uwierzytelnienie\), valid until 2036-10-16`, out)
	assert.NotContains(t, out, "expire")
}

// the password is the file's first line, whatever line ending a text editor
// gave it
func TestKSeFConfig_KeyPasswordFile(t *testing.T) {
	for _, content := range []string{"test-password", "test-password\n", "test-password\r\n", "test-password\nsecond line\n", "\xEF\xBB\xBFtest-password\r\n"} {
		t.Run(strconv.Quote(content), func(t *testing.T) {
			r := newTestBooks(t)
			out, err := runKSeFConfig(t, "", configNow, passwordFileArgs(t, content)...)
			require.NoError(t, err)
			assert.Contains(t, out, "KSeF configuration saved")
			assert.Contains(t, storedKSeF(t, r).PrivateKey, "-----BEGIN PRIVATE KEY-----", "stored decrypted")
		})
	}
}

func TestKSeFConfig_EachFlagChangesOnlyItself(t *testing.T) {
	r := newTestBooks(t)
	_, err := runKSeFConfig(t, "test-password\n", configNow, certificateArgs()...)
	require.NoError(t, err)
	first := head(t, r)

	// a token beside the certificate: no commit, the certificate stays
	_, err = runKSeFConfig(t, "", configNow, "--token", sendToken)
	require.NoError(t, err)
	assert.Equal(t, first, head(t, r), "config.json did not change")
	creds := storedKSeF(t, r)
	assert.Equal(t, sendToken, creds.Token)
	assert.NotEmpty(t, creds.Certificate, "the certificate stays")
	assert.Equal(t, types.AuthCertificate, creds.AuthMethod())

	out, err := runKSeFConfig(t, "", configNow, "--auth", "token")
	require.NoError(t, err)
	assert.Regexp(t, `Login with: +token`, out)
	assert.Equal(t, types.AuthToken, storedKSeF(t, r).AuthMethod())

	// a renewed certificate keeps the token and logs in with the certificate again
	_, err = runKSeFConfig(t, "test-password\n", configNow, certificateArgs()...)
	require.NoError(t, err)
	creds = storedKSeF(t, r)
	assert.Equal(t, sendToken, creds.Token, "the token stays")
	assert.Equal(t, types.AuthCertificate, creds.AuthMethod(), "a new certificate is used")
	assert.Equal(t, first, head(t, r))

	out, err = runKSeFConfig(t, "", configNow)
	require.NoError(t, err)
	assert.Regexp(t, `Token: +\*+`, out)
	assert.Contains(t, out, "Agnieszka Test (uwierzytelnienie)")
}

func TestKSeFConfig_Environment(t *testing.T) {
	r := newTestBooks(t)
	_, err := runKSeFConfig(t, "", configNow, "--token", sendToken)
	require.NoError(t, err)
	prodID := ksefBlock(t, r).Credentials

	// a token belongs to one environment: other books' credentials stay behind
	out, err := runKSeFConfig(t, "", configNow, "--env", "TEST")
	require.NoError(t, err)
	assert.Equal(t, "config: ksef test", lastCommitMessage(t, r))
	assert.Equal(t, &books.KSeFConfig{Environment: "test"}, ksefBlock(t, r), "a new environment, no id yet")
	assert.Contains(t, out, "No KSeF credentials are stored for these books")
	_, err = booksKSeF(r)
	assert.ErrorIs(t, err, ksef.ErrNoCredentials)
	_, err = ksef.LoadCredentials(r.Dir(), prodID)
	assert.NoError(t, err, "the prod token is still there, for a copy of the books on prod")

	_, err = runKSeFConfig(t, "", configNow, "--token", "trial-token")
	require.NoError(t, err)
	block := ksefBlock(t, r)
	assert.Equal(t, "test", block.Environment)
	assert.NotEqual(t, prodID, block.Credentials)
	assert.Equal(t, "trial-token", storedKSeF(t, r).Token)

	_, err = runKSeFConfig(t, "", configNow, "--env", "test")
	require.NoError(t, err)
	assert.Equal(t, block, ksefBlock(t, r), "the same environment changes nothing")
}

func TestKSeFConfig_UncommittedChanges(t *testing.T) {
	r := newTestBooks(t)
	_, err := runKSeFConfig(t, "", configNow, "--token", sendToken)
	require.NoError(t, err)

	// a send that stopped leaves its documents uncommitted; the token can still be renewed
	require.NoError(t, r.WriteFile("documents/sales/2026/FV_2026_10_001.xml", []byte("<Faktura/>")))
	_, err = runKSeFConfig(t, "", configNow, "--token", "renewed-token")
	require.NoError(t, err)
	assert.Equal(t, "renewed-token", storedKSeF(t, r).Token)

	// config.json is committed with what git sees, so other changes come first
	_, err = runKSeFConfig(t, "", configNow, "--env", "test")
	var dirty *repo.DirtyError
	require.ErrorAs(t, err, &dirty)
	assert.Equal(t, []string{"documents/sales/2026/FV_2026_10_001.xml"}, dirty.Paths)
	assert.Equal(t, "prod", ksefBlock(t, r).Environment)
}

func TestKSeFConfig_PerBooks(t *testing.T) {
	real := newTestBooks(t)
	trial := newTestBooks(t)
	testenv.SetHome(t, t.TempDir()) // one keychain for both

	t.Setenv(booksDirEnv, real.Dir())
	_, err := runKSeFConfig(t, "", configNow, "--token", "real-token")
	require.NoError(t, err)
	t.Setenv(booksDirEnv, trial.Dir())
	_, err = runKSeFConfig(t, "", configNow, "--env", "test", "--token", "trial-token")
	require.NoError(t, err)

	assert.Equal(t, "real-token", storedKSeF(t, real).Token)
	assert.Equal(t, "prod", storedKSeF(t, real).Environment)
	assert.Equal(t, "trial-token", storedKSeF(t, trial).Token)
	assert.Equal(t, "test", storedKSeF(t, trial).Environment)

	// a clone of the books keeps their id; the insecure storage of the tests
	// keeps the secrets in .credentials/, which git leaves behind (the
	// keychain would find them by the id), so the clone stores them again
	clone := filepath.Join(t.TempDir(), "clone")
	require.NoError(t, exec.Command("git", "clone", "-q", real.Dir(), clone).Run())
	r, err := repo.Open(clone)
	require.NoError(t, err)
	assert.Equal(t, ksefBlock(t, real).Credentials, ksefBlock(t, r).Credentials, "the same id")
	assert.NoDirExists(t, filepath.Join(clone, ".credentials"), "the secrets never reach git")
	_, err = booksKSeF(r)
	assert.ErrorIs(t, err, ksef.ErrNoCredentials)
	t.Setenv(booksDirEnv, clone)
	_, err = runKSeFConfig(t, "", configNow, "--token", "real-token")
	require.NoError(t, err)
	assert.Equal(t, "real-token", storedKSeF(t, r).Token)
}

func TestKSeFConfig_ShowWithoutCredentials(t *testing.T) {
	r := newTestBooks(t)
	out, err := runKSeFConfig(t, "", configNow)
	require.NoError(t, err)
	assert.Contains(t, out, "KSeF configuration of the books in "+r.Dir()+":")
	assert.Regexp(t, `Environment: +prod`, out)
	assert.Contains(t, out, "No KSeF credentials are stored for these books. Store a token or a certificate:\n  aga ksef config --token <token>\n")
}

func TestKSeFConfig_Refused(t *testing.T) {
	tests := []struct {
		name  string
		input string
		now   time.Time
		args  []string
		want  string
	}{
		{"a certificate without its key", "", configNow, []string{"--cert", certFixture("ec.crt")}, "--cert and --key go together"},
		{"an encrypted key without its password", "", configNow, []string{"--cert", certFixture("ec.crt"), "--key", certFixture("ec-enc.key")}, "pass its password with --key-password-file, or on standard input with --key-password-stdin"},
		{"a wrong password", "nope\n", configNow, certificateArgs(), "wrong password for the private key"},
		{"no password on standard input", "", configNow, certificateArgs(), "or on standard input with --key-password-stdin"},
		{"a wrong password in the file", "", configNow, passwordFileArgs(t, "nope\n"), "wrong password for the private key"},
		{"a missing password file", "", configNow, []string{"--cert", certFixture("ec.crt"), "--key", certFixture("ec-enc.key"), "--key-password-file", "missing-password.txt"}, "missing-password.txt"},
		{"a UTF-16 password file", "", configNow, passwordFileArgs(t, string(utf16LE("test-password\r\n"))), "UTF-16 text: save it as UTF-8"},
		{"both ways to give the password", "test-password\n", configNow, append(passwordFileArgs(t, "test-password"), "--key-password-stdin"), "--key-password-file and --key-password-stdin both give the key's password: use one"},
		{"an Offline certificate", "", configNow, []string{"--cert", certFixture("offline.crt"), "--key", certFixture("offline.key")}, "this is an Offline certificate"},
		{"a missing file", "", configNow, []string{"--cert", certFixture("missing.crt"), "--key", certFixture("ec.key")}, "missing.crt"},
		{"an expired certificate", "test-password\n", time.Date(2036, 11, 1, 0, 0, 0, 0, time.UTC), certificateArgs(), "the KSeF certificate expired on 2036-10-16"},
		{"--auth certificate without one", "", configNow, []string{"--token", sendToken, "--auth", "certificate"}, "but none is stored; store one with --cert and --key"},
		{"--auth token without one", "test-password\n", configNow, certificateArgs("--auth", "token"), "but none is stored; store one with --token"},
		{"--auth alone with nothing stored", "", configNow, []string{"--auth", "token"}, "but none is stored; store one with --token"},
		{"an unknown --auth", "", configNow, []string{"--token", sendToken, "--auth", "password"}, `--auth must be token or certificate, not "password"`},
		{"an unknown --env", "", configNow, []string{"--env", "staging"}, "staging"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := newTestBooks(t)
			_, err := runKSeFConfig(t, tt.input, tt.now, tt.args...)
			assert.ErrorContains(t, err, tt.want)
			_, err = booksKSeF(r)
			assert.ErrorIs(t, err, ksef.ErrNoCredentials, "nothing is stored")
			assert.Nil(t, ksefBlock(t, r), "config.json unchanged")
		})
	}

	// outside books, and with a broken config.json
	t.Setenv(booksDirEnv, t.TempDir())
	cmd, _, err := rootCmd.Find([]string{"ksef", "config"})
	require.NoError(t, err)
	assert.ErrorIs(t, cmd.RunE(cmd, nil), repo.ErrNotBooks)
	r := newTestBooks(t)
	writeConfig(t, r, `{"schema":"config/v1","ksef":{"environment":"staging"}}`)
	_, err = runKSeFConfig(t, "", configNow, "--token", sendToken)
	assert.EqualError(t, err, `config.json: ksef.environment: "staging" is not prod, test or demo`)
}

func TestKSeFConfig_ShowWarnsBeforeExpiry(t *testing.T) {
	newTestBooks(t)
	_, err := runKSeFConfig(t, "test-password\n", configNow, certificateArgs()...)
	require.NoError(t, err)

	notAfter := time.Date(2036, 10, 16, 0, 0, 0, 0, time.UTC)
	out, err := runKSeFConfig(t, "", notAfter.AddDate(0, 0, -10))
	require.NoError(t, err)
	assert.Contains(t, out, "The KSeF certificate expires on 2036-10-16")

	out, err = runKSeFConfig(t, "", notAfter.AddDate(0, 0, 1))
	require.NoError(t, err)
	assert.Contains(t, out, "The KSeF certificate expired on 2036-10-16")
}

// storedCertificate is the EC fixture as aga stores it
func storedCertificate(t *testing.T) (*ksef.Certificate, *types.KSeFCredentials) {
	t.Helper()
	certData, err := os.ReadFile(certFixture("ec.crt"))
	require.NoError(t, err)
	keyData, err := os.ReadFile(certFixture("ec.key"))
	require.NoError(t, err)
	c, err := ksef.ReadCertificate(certData, keyData, "")
	require.NoError(t, err)
	creds := &types.KSeFCredentials{NIP: sendNIP, Environment: "test"}
	creds.Certificate, creds.PrivateKey, err = c.PEM()
	require.NoError(t, err)
	return c, creds
}

func TestKSeFAuthenticatorWarnsBeforeExpiry(t *testing.T) {
	c, creds := storedCertificate(t)
	for name, tt := range map[string]struct {
		now  time.Time
		want string
	}{
		"in 10 days":  {c.Cert.NotAfter.AddDate(0, 0, -10), "The KSeF certificate expires on 2036-10-16"},
		"in 40 days":  {c.Cert.NotAfter.AddDate(0, 0, -40), ""},
		"expired":     {c.Cert.NotAfter.AddDate(0, 0, 1), ""}, // the login fails instead
		"years ahead": {configNow, ""},
	} {
		t.Run(name, func(t *testing.T) {
			var w bytes.Buffer
			auth, err := ksefAuthenticator(&w, creds, tt.now, false)
			require.NoError(t, err)
			assert.IsType(t, ksef.CertificateAuthenticator{}, auth)
			if tt.want == "" {
				assert.Empty(t, w.String())
			} else {
				assert.Contains(t, w.String(), tt.want)
			}
		})
	}
}

func TestKSeFSend_Certificate(t *testing.T) {
	f := withFakeKSeF(t, "test")
	c, creds := storedCertificate(t)
	f.Certificate = c.Cert
	r, err := openBooks()
	require.NoError(t, err)
	storeKSeF(t, r, "test", creds)

	_, errOut, err := runKSeFSend(t, writeInvoiceXML(t), "", "--yes")
	require.NoError(t, err)
	assert.Contains(t, errOut, "Invoice FV/2026/10/001 is in KSeF")
	assert.Equal(t, 1, f.Count("POST /auth/xades-signature"))
	assert.Zero(t, f.Count("POST /auth/ksef-token"))
}

func TestKSeFList_Certificate(t *testing.T) {
	f := withFakeKSeF(t, "test")
	c, creds := storedCertificate(t)
	f.Certificate = c.Cert
	r, err := openBooks()
	require.NoError(t, err)
	storeKSeF(t, r, "test", creds)

	api, err := purchasesAPI(&bytes.Buffer{})
	require.NoError(t, err)
	_, err = api.GetInvoices(context.Background(), configNow.AddDate(0, -1, 0), configNow)
	require.NoError(t, err)
	assert.Equal(t, 1, f.Count("POST /auth/xades-signature"))
}

func TestKSeFConfig_ReadOnly(t *testing.T) {
	r := newTestBooks(t)
	out, err := runKSeFConfig(t, "", configNow, "--read-only", "--token", sendToken)
	require.NoError(t, err)
	assert.True(t, ksefBlock(t, r).ReadOnly)
	assert.Equal(t, "config: ksef prod read-only", lastCommitMessage(t, r))
	assert.Contains(t, out, "Read-only: aga reads KSeF and drafts and sends nothing")
	assert.Regexp(t, `Read only: +yes: aga drafts and sends nothing`, out)
	assert.Contains(t, out, "These books only read KSeF; to issue from aga, store access that can issue")
	first := head(t, r)

	// a renewed read-only token changes nothing in config.json
	_, err = runKSeFConfig(t, "", configNow, "--read-only", "--token", "renewed-read-only")
	require.NoError(t, err)
	assert.Equal(t, first, head(t, r))
	assert.Equal(t, "renewed-read-only", storedKSeF(t, r).Token)

	// --auth changes only the way to log in
	_, err = runKSeFConfig(t, "", configNow, "--auth", "token")
	require.NoError(t, err)
	assert.True(t, ksefBlock(t, r).ReadOnly)

	// a trial copy on the test environment stays read-only
	_, err = runKSeFConfig(t, "", configNow, "--env", "test")
	require.NoError(t, err)
	assert.Equal(t, &books.KSeFConfig{Environment: "test", ReadOnly: true}, ksefBlock(t, r))
	assert.Equal(t, "config: ksef test", lastCommitMessage(t, r))
	out, err = runKSeFConfig(t, "", configNow)
	require.NoError(t, err)
	assert.Contains(t, out, "aga ksef config --read-only --token")

	// a token stored without --read-only can issue: the switch
	out, err = runKSeFConfig(t, "", configNow, "--token", "trial-token")
	require.NoError(t, err)
	assert.False(t, ksefBlock(t, r).ReadOnly)
	assert.Equal(t, "config: ksef test issuing", lastCommitMessage(t, r))
	assert.Contains(t, out, "Issuing turned on: aga may draft and send invoices again")
	assert.NotContains(t, out, "Read only")

	// --read-only alone marks the stored access, --read-only=false unmarks it
	_, err = runKSeFConfig(t, "", configNow, "--read-only")
	require.NoError(t, err)
	assert.True(t, ksefBlock(t, r).ReadOnly)
	assert.Equal(t, "config: ksef test read-only", lastCommitMessage(t, r))
	_, err = runKSeFConfig(t, "", configNow, "--read-only=false")
	require.NoError(t, err)
	assert.False(t, ksefBlock(t, r).ReadOnly)
	assert.Equal(t, "config: ksef test issuing", lastCommitMessage(t, r))
	assert.Equal(t, "trial-token", storedKSeF(t, r).Token, "the token stays")
}

func TestKSeFConfig_ReadOnlyRefused(t *testing.T) {
	t.Run("no credentials", func(t *testing.T) {
		r := newTestBooks(t)
		first := head(t, r)
		_, err := runKSeFConfig(t, "", configNow, "--read-only")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "aga ksef config --read-only --token <token>")
		assert.Equal(t, first, head(t, r))
		assert.Nil(t, ksefBlock(t, r))
	})
	t.Run("a draft", func(t *testing.T) {
		r, _ := draftBooks(t)
		_, err := runKSeFConfig(t, "", configNow, "--token", sendToken)
		require.NoError(t, err)
		first := head(t, r)
		_, err = runKSeFConfig(t, "", configNow, "--read-only")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "before KSeF access becomes read-only")
		assert.Contains(t, err.Error(), "FV/2026/10/001: a draft (aga invoice issue FV/2026/10/001, or aga invoice delete FV/2026/10/001)")
		assert.Equal(t, first, head(t, r))
		assert.False(t, ksefBlock(t, r).ReadOnly)
	})
	t.Run("a send pending", func(t *testing.T) {
		r, rec := draftBooks(t)
		_, err := runKSeFConfig(t, "", configNow, "--token", sendToken)
		require.NoError(t, err)
		sentSale(t, r, rec, ksef.StatusPending, ksef.EnvProd)
		_, err = runKSeFConfig(t, "", configNow, "--read-only", "--token", "read-only-token")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "FV/2026/10/001: ")
		assert.Contains(t, err.Error(), "(aga invoice issue FV/2026/10/001)")
		assert.Equal(t, sendToken, storedKSeF(t, r).Token, "nothing stored")
	})
}

func TestKSeFConfig_ExpiryHintReadOnly(t *testing.T) {
	c, _ := storedCertificate(t)
	soon := c.Cert.NotAfter.AddDate(0, 0, -10)
	assert.Contains(t, certificateExpiryWarning(c, soon, true), "store it with aga ksef config --read-only --cert <file> --key <file>")
	assert.NotContains(t, certificateExpiryWarning(c, soon, false), "--read-only")
	late := c.Cert.NotAfter.AddDate(0, 0, 1)
	assert.Contains(t, certificateExpiryWarning(c, late, true), "expired on 2036-10-16; request a new one in KSeF and store it with aga ksef config --read-only")
	assert.Empty(t, certificateExpiryWarning(c, configNow, true))
}

// books from before the .gitignore: ksef config with insecure storage adds
// the rule and commits it before a secret lands in the books
func TestKSeFConfig_InsecureStorageGitignore(t *testing.T) {
	r := newTestBooks(t)
	ctx := context.Background()
	require.NoError(t, r.RemoveFile(".gitignore"))
	_, err := r.Commit(ctx, "books: replay")
	require.NoError(t, err)

	out, err := runKSeFConfig(t, "", configNow, "--env", "test", "--token", "trial-token")
	require.NoError(t, err)
	assert.Contains(t, out, filepath.Join(r.Dir(), ".credentials", "ksef_credentials.")+ksefBlock(t, r).Credentials+".cred (insecure storage)")
	assert.Equal(t, "config: ksef test", lastCommitMessage(t, r), "a commit aga revert keeps")
	data, err := r.ReadFile(".gitignore")
	require.NoError(t, err)
	assert.Equal(t, "/.credentials/\n", string(data))
	assert.DirExists(t, filepath.Join(r.Dir(), ".credentials"))
	requireClean(t, r)

	// the rule is there: a new token is stored with no commit
	head := headHash(t, r)
	_, err = runKSeFConfig(t, "", configNow, "--token", "other-token")
	require.NoError(t, err)
	assert.Equal(t, head, headHash(t, r))
	assert.Equal(t, "other-token", storedKSeF(t, r).Token)
	requireClean(t, r)
}

// a store that fails leaves the books as they were, .gitignore included
func TestKSeFConfig_InsecureStoreFails(t *testing.T) {
	r := newTestBooks(t)
	ctx := context.Background()
	require.NoError(t, r.RemoveFile(".gitignore"))
	_, err := r.Commit(ctx, "books: replay")
	require.NoError(t, err)
	head := headHash(t, r)
	// a file where the directory would go, so the store cannot be written;
	// excluded locally, so the tree check before the store passes
	require.NoError(t, os.WriteFile(filepath.Join(r.Dir(), ".credentials"), []byte("x"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(r.Dir(), ".git", "info", "exclude"), []byte("/.credentials\n"), 0o600))
	requireClean(t, r)

	_, err = runKSeFConfig(t, "", configNow, "--env", "test", "--token", "trial-token")
	assert.ErrorContains(t, err, "failed to save credentials")
	assert.Equal(t, head, headHash(t, r), "nothing committed")
	assert.False(t, r.Exists(".gitignore"), "the rule taken back with the failed store")
	requireClean(t, r)
}

// with the keychain nothing goes into the books
func TestKSeFConfig_KeychainWritesNothingInTheBooks(t *testing.T) {
	keyring.MockInit()
	t.Setenv("AGA_INSECURE_STORAGE", "")
	r := newTestBooks(t)
	head := headHash(t, r)
	_, err := runKSeFConfig(t, "", configNow, "--env", "test", "--token", "trial-token")
	require.NoError(t, err)
	assert.NoDirExists(t, filepath.Join(r.Dir(), ".credentials"))
	assert.NotEqual(t, head, headHash(t, r), "config.json committed")
	assert.Equal(t, "trial-token", storedKSeF(t, r).Token)
}

func TestCredentialsDir(t *testing.T) {
	assert.Equal(t, repo.CredentialsDir, credentials.Dir, "the books' ignore rule covers where the insecure storage writes")
}
