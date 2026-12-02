package cmd

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/ksef"
	"github.com/agnieszka-app/aga/internal/types"

	"github.com/spf13/cobra"
)

// newKSeFAPI is replaced in tests
var newKSeFAPI = ksef.NewAPI

// ksefAuthenticator is how creds log in to KSeF; it warns on w when the
// certificate expires within 30 days (an expired one fails to log in),
// naming --read-only for books that only read KSeF
func ksefAuthenticator(w io.Writer, creds *types.KSeFCredentials, now time.Time, readOnly bool) (ksef.Authenticator, error) {
	auth, err := ksef.NewAuthenticator(creds)
	if err != nil {
		return nil, err
	}
	if c, ok := auth.(ksef.CertificateAuthenticator); ok && !c.Certificate.Expired(now) {
		if warning := certificateExpiryWarning(c.Certificate, now, readOnly); warning != "" {
			cli.FprintWarning(w, warning)
		}
	}
	return auth, nil
}

// ksefSendOptions holds the flags of ksef send
type ksefSendOptions struct {
	wait   time.Duration
	yes    bool
	resend bool
}

func newKSeFSendCmd() *cobra.Command {
	o := &ksefSendOptions{}
	cmd := &cobra.Command{
		Use:   "send <fv.xml>",
		Short: "Send an FA(3) invoice to KSeF",
		Long: `Send an FA(3) XML written by fa xml to KSeF 2.0 and wait for its KSeF number.

The send is recorded next to the XML in <name>.ksef.json before every step that
changes KSeF's state, and the UPO is stored as <name>.upo.xml. Running the
command again never sends the invoice twice: it continues where the last run
stopped (waiting for KSeF, closing the session, fetching the UPO) or shows the
result.

When aga cannot tell whether KSeF received the invoice (a lost connection),
the record says unresolved; run the command again later, or send again with
--resend. A resend is safe: KSeF rejects a second invoice with the same number,
and aga then records the first one.

It logs in with the KSeF configuration of the books (aga ksef config), in
their environment and for their NIP, which must be the invoice's seller; the
KSeF token needs the permissions to issue (write) and read invoices.`,
		Example: `  aga ksef send fv-2026-10.xml
  aga ksef send fv-2026-10.xml --yes --wait 5m`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := o.parse(); err != nil {
				return err
			}
			r, err := openBooks()
			if err != nil {
				return err
			}
			return o.run(cmd.Context(), r, args[0], stdStreams())
		},
	}
	o.bindFlags(cmd)
	return cmd
}

func init() {
	ksefCmd.AddCommand(newKSeFSendCmd())
}

func (o *ksefSendOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().DurationVar(&o.wait, "wait", 2*time.Minute, "How long to wait for KSeF to check the invoice")
	cmd.Flags().BoolVarP(&o.yes, "yes", "y", false, "Send without asking for confirmation")
	cmd.Flags().BoolVar(&o.resend, "resend", false, "Send again an invoice whose outcome is unresolved")
}

func (o *ksefSendOptions) parse() error {
	if o.wait <= 0 {
		return i18n.NewError("--wait must be positive")
	}
	return nil
}

// issuedByAga reports a send invoice issue started: the books hold the sale
// record of number and a record of its send
func issuedByAga(r *repo.Repo, number string, sub *ksef.Submission) bool {
	if sub == nil {
		return false
	}
	recs, err := invoices.LoadRecords(r.FS())
	if err != nil {
		return false
	}
	rec, ok := recs.Sale(number)
	return ok && rec.Draft.PolishBuyer()
}

func (o *ksefSendOptions) run(ctx context.Context, r *repo.Repo, path string, s ioStreams) error {
	if err := refuseReadOnly(r); err != nil {
		return err
	}
	creds, err := booksKSeF(r)
	if err != nil {
		return err
	}
	env, err := ksef.ParseEnvironment(creds.Environment)
	if err != nil {
		return err
	}
	auth, err := ksefAuthenticator(s.errOut, creds, time.Now(), ksefReadOnly(r))
	if err != nil {
		return err
	}
	xml, err := os.ReadFile(path)
	if err != nil {
		return i18n.Errorf("read %s: %w", path, err)
	}
	if fa3.IsCorrectionXML(xml) {
		return i18n.NewError("%s is a correction invoice; aga sends corrections of the invoices it issued with aga invoice issue", path)
	}
	inv, err := fa3.Parse(xml, filepath.Base(path))
	if err != nil {
		return err
	}
	if inv.Seller.NIP != creds.NIP {
		return i18n.NewError("invoice %s is issued by NIP %s, but the books are for NIP %s", inv.Number, inv.Seller.NIP, creds.NIP)
	}

	sub, err := ksef.LoadSubmission(ksef.SubmissionPath(path))
	if err != nil {
		return err
	}
	if inv.PolishBuyer() && !issuedByAga(r, inv.Number, sub) {
		return i18n.NewError("invoice %s is to a Polish buyer: aga issues one only with aga invoice issue, which checks the buyer on the white list; ksef send finishes only a send invoice issue started", inv.Number)
	}
	if sub == nil {
		if o.resend {
			return i18n.NewError("invoice %s was not sent yet; send it without --resend", inv.Number)
		}
		if !o.confirmSend(s, inv.Number, inv.Buyer.Name, buyerIDText(inv.Buyer), totalText(inv), env) {
			return errCancelled
		}
		sub = ksef.NewSubmission(env, creds.NIP, inv.Number, xml)
	} else {
		if err := sub.Check(xml, inv.Seller.NIP); err != nil {
			return err
		}
		if err := sub.CheckConfigured(creds.NIP, env); err != nil {
			return err
		}
		if o.resend && sub.Status != ksef.StatusUnresolved {
			return i18n.NewError("invoice %s is %s in KSeF; only an unresolved send can be sent again", inv.Number, sub.Status)
		}
		if sub.Finished() {
			cli.FprintInfo(s.errOut, i18n.Sprintf("Invoice %s is in KSeF already", inv.Number))
			printSubmission(s, path, sub)
			return nil
		}
		if o.resend && !o.confirmSend(s, inv.Number, inv.Buyer.Name, buyerIDText(inv.Buyer), totalText(inv), env) {
			return errCancelled
		}
		if !o.resend {
			cli.FprintInfo(s.errOut, i18n.Sprintf("Continuing the send of invoice %s (%s)", inv.Number, sub.Status))
		}
	}

	api := newKSeFAPI(env, auth)
	journal := ksef.FileJournal{XMLPath: path}
	if o.resend {
		err = api.Resend(ctx, xml, sub, journal, o.wait)
	} else {
		err = api.Send(ctx, xml, sub, journal, o.wait)
	}
	if sub.Status == ksef.StatusAccepted {
		cli.FprintSuccess(s.errOut, i18n.Sprintf("Invoice %s is in KSeF", inv.Number))
		printSubmission(s, path, sub)
	}
	if err != nil {
		if errors.Is(err, ksef.ErrPending) || errors.Is(err, ksef.ErrUnresolved) {
			i18n.Fprintf(s.errOut, "Record: %s\n", ksef.SubmissionPath(path))
		}
		return err
	}
	return nil
}

// errCancelled is a declined confirmation
var errCancelled = i18n.NewError("cancelled; nothing was sent")

func (o *ksefSendOptions) confirmSend(s ioStreams, number, buyer, vatID, total string, env ksef.Environment) bool {
	p := cli.PainterFor(s.out)
	fprintLabeled(s.out, p, i18n.Sprintf("Invoice:     %s\n", number))
	fprintLabeled(s.out, p, i18n.Sprintf("Buyer:       %s (%s)\n", buyer, vatID))
	fprintLabeled(s.out, p, i18n.Sprintf("Net total:   %s\n", total))
	fprintLabeled(s.out, p, i18n.Sprintf("Environment: %s\n", env))
	if env == ksef.EnvProd {
		cli.FprintWarning(s.out, i18n.T("This issues a legal invoice in KSeF production; it cannot be withdrawn, only corrected"))
	}
	if o.yes {
		return true
	}
	return confirm(s, i18n.T("Send it to KSeF? [y/N] "))
}

func printSubmission(s ioStreams, path string, sub *ksef.Submission) {
	var f cli.Fields
	f.Add(i18n.T("KSeF number"), sub.KSeFNumber)
	if sub.AcceptedAt != nil {
		f.Add(i18n.T("Accepted"), sub.AcceptedAt.Format(time.RFC3339))
	}
	f.Add(i18n.T("Record"), ksef.SubmissionPath(path))
	if sub.UPOFile != "" {
		f.Add("UPO", filepath.Join(filepath.Dir(path), sub.UPOFile))
	}
	f.Fprint(s.out, "")
}
