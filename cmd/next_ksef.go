package cmd

import (
	"errors"
	"fmt"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/ksef"
	"github.com/agnieszka-app/aga/internal/types"
)

// ksefStatus is what aga next tells about KSeF from the credentials of the
// books whose config.json is cfg (or the error reading them): a header line,
// empty when nothing is stored, and a step when nothing is stored or the
// certificate the books log in with is about to expire
func ksefStatus(cfg books.Config, creds *types.KSeFCredentials, err error, now time.Time) (string, *books.Step) {
	if errors.Is(err, ksef.ErrNoCredentials) {
		step := &books.Step{
			Title: i18n.T("Connect aga to KSeF"),
			Why: []string{
				i18n.T("no KSeF credentials are stored for these books: aga needs them to issue invoices in KSeF (invoice issue) and to fetch the invoices issued to you (invoice fetch)"),
				i18n.T("a KSeF token or certificate comes from the KSeF taxpayer application (Aplikacja Podatnika KSeF, MCU)"),
			},
			Commands: []string{
				fmt.Sprintf("aga ksef config --token %s", i18n.T("<token>")),
				certificateCommand(""),
			},
			Ways: []books.Way{{
				Title:    i18n.T("or, while another program issues your invoices, access that only reads: aga drafts and sends nothing"),
				Commands: []string{fmt.Sprintf("aga ksef config --read-only --token %s", i18n.T("<token>"))},
			}},
		}
		if cfg.KSeFReadOnly() {
			// read-only books moved to another environment: keep it so
			step.Commands = []string{
				fmt.Sprintf("aga ksef config --read-only --token %s", i18n.T("<token>")),
				certificateCommand("--read-only "),
			}
			step.Ways = nil
		}
		if cfg.KSeF == nil {
			step.Why = append(step.Why, i18n.T("for trial books on the KSeF test environment add --env test"))
		}
		return "", step
	}
	if err != nil {
		return i18n.Sprintf("KSeF: could not read the credentials: %s", i18n.Localize(err)), nil
	}

	env := creds.Environment
	login := i18n.T("token")
	var cert *ksef.Certificate
	if creds.AuthMethod() == types.AuthCertificate {
		c, err := ksef.ReadCertificate([]byte(creds.Certificate), []byte(creds.PrivateKey), "")
		if err != nil {
			login = i18n.Sprintf("certificate: %s", i18n.Localize(err))
		} else {
			cert = c
			login = i18n.Sprintf("certificate until %s", c.Cert.NotAfter.Format(time.DateOnly))
		}
	}
	line := i18n.Sprintf("KSeF: %s · %s · NIP %s", env, login, creds.NIP)
	if env != string(ksef.EnvProd) {
		line += " " + i18n.Sprintf("(trial books: the KSeF %s environment, no legal invoices)", env)
	}
	if cfg.KSeFReadOnly() {
		line += " · " + i18n.T("read-only: aga drafts and sends nothing")
	}

	if cert == nil || !(cert.Expired(now) || cert.Cert.NotAfter.Sub(now) <= certificateWarningPeriod) {
		return line, nil
	}
	until := cert.Cert.NotAfter.Format(time.DateOnly)
	why := i18n.Sprintf("the KSeF certificate expires on %s: request a new one in KSeF (MCU)", until)
	if cert.Expired(now) {
		why = i18n.Sprintf("the KSeF certificate expired on %s: request a new one in KSeF (MCU)", until)
	}
	step := &books.Step{
		Title: i18n.T("Renew the KSeF certificate"),
		Why:   []string{why},
		// ksef config keeps the stored token, and goes back to logging in
		// with the certificate
		Commands: []string{certificateCommand("")},
	}
	if cfg.KSeFReadOnly() {
		// a certificate stored without --read-only would turn issuing on
		step.Commands = []string{certificateCommand("--read-only ")}
	}
	if creds.Token != "" {
		step.Commands = append(step.Commands, fmt.Sprintf("aga ksef config --auth token   # %s", i18n.T("meanwhile, log in with the stored token")))
	}
	return line, step
}

// certificateCommand stores a KSeF certificate and its key, flags put before
// them, the files named with placeholders: they are kept outside the books
func certificateCommand(flags string) string {
	return fmt.Sprintf("aga ksef config %s--cert %s --key %s --key-password-file %s", flags, i18n.T("<ksef.crt>"), i18n.T("<ksef.key>"), i18n.T("<key-password.txt>"))
}
