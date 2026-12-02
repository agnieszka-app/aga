package cmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/credentials"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/ksef"
	"github.com/agnieszka-app/aga/internal/textfile"
	"github.com/agnieszka-app/aga/internal/types"

	"github.com/spf13/cobra"
)

// ksefConfigOptions holds the flags of ksef config
type ksefConfigOptions struct {
	token            string
	env              string
	cert             string
	key              string
	keyPasswordFile  string
	keyPasswordStdin bool
	auth             string
	readOnly         optionalBool
}

// optionalBool is a bool flag that knows whether it was given, so that
// --read-only=false differs from no --read-only
type optionalBool struct{ set, value bool }

func (b *optionalBool) String() string { return strconv.FormatBool(b.value) }
func (b *optionalBool) Type() string   { return "bool" }

func (b *optionalBool) Set(s string) error {
	v, err := strconv.ParseBool(s)
	if err != nil {
		return err
	}
	b.set, b.value = true, v
	return nil
}

func newKSeFConfigCmd() *cobra.Command {
	o := &ksefConfigOptions{}
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Configure how the books log in to KSeF",
		Long: `Configure how the books aga finds (--books-dir, AGA_BOOKS_DIR, the current
directory) log in to KSeF (Krajowy System e-Faktur). Each books directory has a
configuration of its own, for the books' NIP:

  • a way to log in, with the permissions to issue (write) and read invoices:
    a KSeF token from the KSeF taxpayer application, or a KSeF certificate of
    the Authentication type (not Offline) with its private key, the .crt and
    .key files KSeF gives
  • the environment: prod, or test or demo for trial books

Each flag changes only what it names: a new certificate keeps the stored token,
and --env alone changes only the environment. A token and a certificate may
both be stored: aga logs in with the certificate unless --auth token says
otherwise, and storing a new token or certificate goes back to that. A token or
certificate belongs to one environment, so after --env changes it, store the
token or certificate of the new one.

--read-only marks the access as only reading, for books kept next to another
program that issues your invoices: aga then drafts and sends nothing, and a
token with only the permission to read invoices is enough. Storing a token or
certificate without --read-only turns issuing on again; --env keeps it.

config.json of the books keeps the environment and an id naming the
credentials, and is committed; the token, certificate and key are stored in
your OS keychain (macOS Keychain, Windows Credential Manager or the Linux
Secret Service), never in git; AGA_INSECURE_STORAGE=true, for development and
tests, keeps them in the books' .credentials directory instead, which their
.gitignore leaves out of git. A private key from KSeF is encrypted: pass
its password in a file with --key-password-file, or on standard input with
--key-password-stdin; aga stores the key decrypted, protected by the keychain
like the token.

Note: a token passed with --token is saved in your shell history. Clear it
afterwards (for example with 'history -d' in bash), or start the command with a
space if your shell is set to skip such lines.`,
		Example: `  # Log in with a KSeF token, in production
  aga ksef config --token "your-token-here"

  # Trial books on the KSeF test environment
  aga ksef config --env test --token "your-test-token"

  # Log in with a KSeF certificate; the key's password comes from a file
  aga ksef config --cert ksef.crt --key ksef.key --key-password-file key-password.txt

  # Books next to another program that issues the invoices: read KSeF only
  aga ksef config --read-only --token "your-read-only-token"

  # Log in with the stored token instead of the stored certificate
  aga ksef config --auth token

  # Show the books' configuration
  aga ksef config`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			r, err := openBooks()
			if err != nil {
				return err
			}
			return o.run(cmd.Context(), r, withPrompter(ioStreams{in: cmd.InOrStdin(), out: cmd.OutOrStdout(), errOut: cmd.ErrOrStderr()}), time.Now())
		},
	}
	o.bindFlags(cmd)
	return cmd
}

// run stores what the flags give, or shows the books' configuration
func (o *ksefConfigOptions) run(ctx context.Context, r *repo.Repo, s ioStreams, now time.Time) error {
	c, err := books.LoadConfig(r.FS())
	if err != nil {
		return err
	}
	nip, err := booksNIP(r)
	if err != nil {
		return err
	}
	if o.token == "" && o.cert == "" && o.key == "" && o.env == "" && o.auth == "" && !o.readOnly.set {
		return showKSeFConfig(r, c, nip, s.out, now)
	}
	return o.save(ctx, r, c, nip, s, now)
}

func init() {
	ksefCmd.AddCommand(newKSeFConfigCmd())
}

func (o *ksefConfigOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.token, "token", "", "KSeF authorization token")
	cmd.Flags().StringVar(&o.env, "env", "", "Environment: prod, test or demo (default: the books' current one, prod for new books)")
	cmd.Flags().StringVar(&o.cert, "cert", "", "KSeF certificate file (.crt, PEM or DER)")
	cmd.Flags().StringVar(&o.key, "key", "", "Private key file of the certificate (.key)")
	cmd.Flags().StringVar(&o.keyPasswordFile, "key-password-file", "", "File whose first line is the private key's password")
	cmd.Flags().BoolVar(&o.keyPasswordStdin, "key-password-stdin", false, "Read the private key's password from standard input")
	cmd.Flags().StringVar(&o.auth, "auth", "", "Log in with: token or certificate (default: the certificate when stored)")
	cmd.Flags().Var(&o.readOnly, "read-only", "Read invoices only: aga drafts and sends nothing, another program issues them; a token stored without it turns issuing on")
	cmd.Flags().Lookup("read-only").NoOptDefVal = "true"
}

// maskToken renders a token for display, showing only its ends so the token can
// be recognized without revealing the secret. Short tokens are hidden entirely.
func maskToken(token string) string {
	const visible = 4

	// count in runes so a multi-byte token is never cut mid-character
	runes := []rune(token)
	if len(runes) < visible*4 {
		// too short to show the ends without exposing most of the token
		return strings.Repeat("*", 12)
	}

	return string(runes[:visible]) + "..." + string(runes[len(runes)-visible:])
}

// showKSeFConfig prints how the books in r log in to KSeF, the token masked
func showKSeFConfig(r *repo.Repo, c books.Config, nip string, out io.Writer, now time.Time) error {
	i18n.Fprintf(out, "KSeF configuration of the books in %s:\n", r.Dir())
	fmt.Fprintln(out)
	readOnly := c.KSeFReadOnly()
	creds, err := ksefCredentials(r, c, nip)
	if errors.Is(err, ksef.ErrNoCredentials) {
		var f cli.Fields
		f.Add("NIP", nip)
		f.Add(i18n.T("Environment"), c.KSeFEnvironment())
		if readOnly {
			f.Add(i18n.T("Read only"), i18n.T("yes: aga drafts and sends nothing"))
		}
		f.Fprint(out, "")
		fmt.Fprintln(out)
		i18n.Fprintf(out, "No KSeF credentials are stored for these books. Store a token or a certificate:\n")
		flag := ""
		if readOnly {
			flag = " --read-only"
		}
		fmt.Fprintf(out, "  aga ksef config%s --token %s\n", flag, i18n.T("<token>"))
		fmt.Fprintf(out, "  %s\n", certificateCommand(strings.TrimPrefix(flag+" ", " ")))
		return nil
	}
	if err != nil {
		return err
	}

	cert := printKSeFCredentials(out, r.Dir(), creds, c.KSeF.Credentials, readOnly)
	fmt.Fprintln(out)
	if cert != nil {
		if warning := certificateExpiryWarning(cert, now, readOnly); warning != "" {
			cli.FprintWarning(out, warning)
		}
	}
	if readOnly {
		i18n.Fprintf(out, "💡 These books only read KSeF; to issue from aga, store access that can issue:\n")
		fmt.Fprintf(out, "  aga ksef config --token %s\n", i18n.T("<token>"))
	}
	if env, _ := ksef.ParseEnvironment(creds.Environment); env != ksef.EnvProd {
		i18n.Fprintf(out, "💡 You are using the %s environment, not production\n", creds.Environment)
		i18n.Fprintf(out, "   Switch to production with: --env prod\n")
	} else {
		i18n.Fprintf(out, "⚠️  You are using PRODUCTION environment\n")
		i18n.Fprintf(out, "   Be careful with real invoices!\n")
	}
	return nil
}

// printKSeFCredentials prints the credentials stored under id for the books
// in booksDir, the token masked; it returns the stored certificate, when
// there is one that reads
func printKSeFCredentials(out io.Writer, booksDir string, creds *types.KSeFCredentials, id string, readOnly bool) *ksef.Certificate {
	var f cli.Fields
	f.Add("NIP", creds.NIP)
	if creds.Token != "" {
		f.Add("Token", maskToken(creds.Token))
	}
	var cert *ksef.Certificate
	if creds.Certificate != "" {
		c, err := ksef.ReadCertificate([]byte(creds.Certificate), []byte(creds.PrivateKey), "")
		if err != nil {
			f.Add(i18n.T("Certificate"), i18n.Localize(err))
		} else {
			cert = c
			f.Add(i18n.T("Certificate"), i18n.Sprintf("%s, valid until %s", c.Name(), c.Cert.NotAfter.Format(time.DateOnly)))
		}
	}
	f.Add(i18n.T("Login with"), authName(creds.AuthMethod()))
	f.Add(i18n.T("Environment"), creds.Environment)
	if readOnly {
		f.Add(i18n.T("Read only"), i18n.T("yes: aga drafts and sends nothing"))
	}
	f.Add(i18n.T("Stored in"), credentials.Location(booksDir, "ksef_credentials."+id))
	f.Fprint(out, "")
	return cert
}

// certificateWarningPeriod is how long before its expiry aga warns about
// the KSeF certificate
const certificateWarningPeriod = 30 * 24 * time.Hour

// certificateExpiryWarning tells when the KSeF certificate expired or
// expires within 30 days, or is empty; for books that only read KSeF it
// names --read-only, as a certificate stored without it turns issuing on
func certificateExpiryWarning(c *ksef.Certificate, now time.Time, readOnly bool) string {
	until := c.Cert.NotAfter.Format(time.DateOnly)
	expired := c.Expired(now)
	if !expired && c.Cert.NotAfter.Sub(now) > certificateWarningPeriod {
		return ""
	}
	switch {
	case expired && readOnly:
		return i18n.Sprintf("The KSeF certificate expired on %s; request a new one in KSeF and store it with aga ksef config --read-only --cert <file> --key <file>", until)
	case readOnly:
		return i18n.Sprintf("The KSeF certificate expires on %s; request a new one in KSeF and store it with aga ksef config --read-only --cert <file> --key <file>", until)
	case expired:
		return i18n.Sprintf("The KSeF certificate expired on %s; request a new one in KSeF and store it with aga ksef config", until)
	}
	return i18n.Sprintf("The KSeF certificate expires on %s; request a new one in KSeF and store it with aga ksef config", until)
}

// parseAuth checks --auth
func parseAuth(auth string) (string, error) {
	switch auth {
	case "", types.AuthToken, types.AuthCertificate:
		return auth, nil
	}
	return "", i18n.NewError("--auth must be token or certificate, not %q", auth)
}

// save stores what the flags give: each changes only what it names. The
// secrets go to the keychain under the books' credentials id; config.json
// changes, and is committed, only for a first id or another environment
func (o *ksefConfigOptions) save(ctx context.Context, r *repo.Repo, c books.Config, nip string, s ioStreams, now time.Time) error {
	if (o.cert == "") != (o.key == "") {
		return i18n.NewError("--cert and --key go together: the certificate and its private key")
	}
	if o.keyPasswordFile != "" && o.keyPasswordStdin {
		return i18n.NewError("--key-password-file and --key-password-stdin both give the key's password: use one")
	}
	auth, err := parseAuth(o.auth)
	if err != nil {
		return err
	}
	block := books.KSeFConfig{Environment: c.KSeFEnvironment()}
	if c.KSeF != nil {
		block = *c.KSeF
	}
	wasReadOnly := block.ReadOnly
	if o.env != "" {
		env, err := ksef.ParseEnvironment(o.env)
		if err != nil {
			return err
		}
		if string(env) != block.Environment {
			// a token or certificate belongs to one environment: the books'
			// credentials stay behind, for a copy of them still in the old
			// one; access that only reads stays so in the new one
			block = books.KSeFConfig{Environment: string(env), ReadOnly: wasReadOnly}
		}
	}

	creds := &types.KSeFCredentials{}
	if block.Credentials != "" {
		stored, err := ksef.LoadCredentials(r.Dir(), block.Credentials)
		switch {
		case err == nil:
			creds = stored
		case !errors.Is(err, ksef.ErrNoCredentials):
			return err
		}
	}
	secrets := o.token != "" || o.cert != ""
	if o.token != "" {
		creds.Token = o.token
	}
	if o.cert != "" {
		for _, f := range []string{o.cert, o.key, o.keyPasswordFile} {
			if err := inputOutsideBooks(ctx, r, f); err != nil {
				return err
			}
		}
		cert, err := o.readCertificate(s.in, now)
		if err != nil {
			return err
		}
		if creds.Certificate, creds.PrivateKey, err = cert.PEM(); err != nil {
			return err
		}
	}
	if secrets {
		creds.Auth = "" // a new token or certificate logs in the default way
	}
	if auth != "" {
		creds.Auth = auth
	}
	creds.NIP, creds.Environment = nip, block.Environment
	store := secrets || auth != ""
	switch {
	case o.readOnly.set:
		block.ReadOnly = o.readOnly.value
	case secrets:
		// a token or certificate stored without --read-only can issue: the
		// switch from the program that issued the invoices until now
		block.ReadOnly = false
	}
	if o.readOnly.set && o.readOnly.value && creds.Token == "" && creds.Certificate == "" {
		return i18n.NewError("no KSeF credentials are stored for these books: store the token that only reads with it, aga ksef config --read-only --token <token>")
	}
	if block.ReadOnly && !wasReadOnly {
		if err := refuseWaitingSends(r); err != nil {
			return err
		}
	}
	if store {
		if _, err := ksef.NewAuthenticator(creds); err != nil {
			return err
		}
		if block.Credentials == "" {
			block.Credentials = books.NewCredentialsID()
		}
	}

	changed := c.KSeF == nil || *c.KSeF != block
	// insecure storage keeps the secrets in the books: their .gitignore must
	// leave them out of git before the first is written
	ignore := false
	if store && credentials.Insecure() {
		ignored, err := r.Ignores(repo.CredentialsIgnore)
		if err != nil {
			return err
		}
		ignore = !ignored
	}
	if changed || ignore {
		if err := requireOnlyConfig(ctx, r); err != nil {
			return err
		}
	}
	if ignore {
		before, err := r.ReadFile(".gitignore")
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := r.EnsureIgnore(repo.CredentialsIgnore); err != nil {
			return err
		}
		if err := ksef.SaveCredentials(r.Dir(), block.Credentials, creds); err != nil {
			// .gitignore as it was, so a failed store leaves no change behind
			if before != nil {
				_ = r.WriteFile(".gitignore", before)
			} else {
				_ = r.RemoveFile(".gitignore")
			}
			return i18n.Errorf("failed to save credentials: %w", err)
		}
	} else if store {
		if err := ksef.SaveCredentials(r.Dir(), block.Credentials, creds); err != nil {
			return i18n.Errorf("failed to save credentials: %w", err)
		}
	}
	if changed || ignore {
		c.KSeF = &block
		subject := "config: ksef " + block.Environment
		switch {
		case block.ReadOnly && !wasReadOnly:
			subject += " read-only"
		case !block.ReadOnly && wasReadOnly:
			subject += " issuing"
		}
		if err := commitConfig(ctx, r, c, subject); err != nil {
			return err
		}
	}
	cli.FprintSuccess(s.out, i18n.T("KSeF configuration saved"))
	switch {
	case block.ReadOnly && !wasReadOnly:
		i18n.Fprintf(s.out, "Read-only: aga reads KSeF and drafts and sends nothing\n")
	case !block.ReadOnly && wasReadOnly:
		i18n.Fprintf(s.out, "Issuing turned on: aga may draft and send invoices again\n")
	}
	fmt.Fprintln(s.out)
	return showKSeFConfig(r, c, nip, s.out, now)
}

// refuseWaitingSends refuses read-only access while the books hold invoices
// aga drafted and has not finished sending: a draft, a send still sending,
// pending or unresolved, or an accepted one without its UPO; read-only
// access would leave them stuck
func refuseWaitingSends(r *repo.Repo) error {
	recs, err := invoices.LoadRecords(r.FS())
	if err != nil || len(recs.Sales) == 0 {
		return err
	}
	state, err := loadBooks(r)
	if err != nil {
		return err
	}
	b := invoiceBooks{state.ledger}
	var waiting []string
	for _, rec := range recs.Sales {
		journal, err := saleJournal(r, rec)
		if err != nil {
			return err
		}
		n := rec.Number()
		switch st := invoices.SaleStatus(rec, journal, b, booksToday()); st.State {
		case invoices.StateDraft:
			waiting = append(waiting, i18n.Sprintf("%s: a draft (aga invoice issue %s, or aga invoice delete %s)", n, n, n))
		case invoices.StateSending, invoices.StatePending, invoices.StateUnresolved:
			waiting = append(waiting, i18n.Sprintf("%s: %s (aga invoice issue %s)", n, stateText(st.State), n))
		case invoices.StateAccepted:
			if journal != nil && !journal.Finished() {
				waiting = append(waiting, i18n.Sprintf("%s: sent, its send not finished (aga invoice issue %s)", n, n))
			}
		}
	}
	if len(waiting) == 0 {
		return nil
	}
	return i18n.Errorf("aga has invoices to finish sending; finish or delete them before KSeF access becomes read-only:\n  %s", strings.Join(waiting, "\n  "))
}

// readCertificate reads --cert and --key, the key's password from the first
// line of --key-password-file or of in with --key-password-stdin, and refuses
// an expired certificate
func (o *ksefConfigOptions) readCertificate(in io.Reader, now time.Time) (*ksef.Certificate, error) {
	certData, err := os.ReadFile(o.cert)
	if err != nil {
		return nil, i18n.Errorf("read %s: %w", o.cert, err)
	}
	keyData, err := os.ReadFile(o.key)
	if err != nil {
		return nil, i18n.Errorf("read %s: %w", o.key, err)
	}
	var password string
	switch {
	case o.keyPasswordFile != "":
		data, err := os.ReadFile(o.keyPasswordFile)
		if err == nil {
			data, err = textfile.UTF8(data)
		}
		if err != nil {
			return nil, i18n.Errorf("read %s: %w", o.keyPasswordFile, err)
		}
		line, _, _ := strings.Cut(string(data), "\n")
		password = strings.TrimRight(line, "\r")
	case o.keyPasswordStdin:
		line, err := bufio.NewReader(in).ReadString('\n')
		if err != nil && err != io.EOF {
			return nil, i18n.Errorf("read the private key's password: %w", err)
		}
		password = strings.TrimRight(line, "\r\n")
	}
	c, err := ksef.ReadCertificate(certData, keyData, password)
	if err != nil {
		return nil, err
	}
	if c.Expired(now) {
		return nil, i18n.NewError("the KSeF certificate expired on %s; request a new one in KSeF and store it with aga ksef config", c.Cert.NotAfter.Format(time.DateOnly))
	}
	return c, nil
}

// authName is the name of a way to log in, types.AuthToken or
// types.AuthCertificate
func authName(auth string) string {
	if auth == types.AuthCertificate {
		return i18n.T("certificate")
	}
	return i18n.T("token")
}
