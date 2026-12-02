package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/ksef"

	"github.com/spf13/cobra"
)

// faViewOptions holds the flags of fa view
type faViewOptions struct {
	pending bool
	draft   bool
}

func newFaViewCmd() *cobra.Command {
	o := &faViewOptions{}
	cmd := &cobra.Command{
		Use:   "view <fv.xml>",
		Short: "Print the client copy of an invoice as JSON",
		Long: `Print invoice-view/v1 (schemas/invoice-view.v1.json): everything a renderer
needs to lay out the copy of an FA(3) invoice you send to the client, with the
annotations, the line amounts and the KSeF verification QR code (KOD I) worked
out. The KSeF record next to the XML (<name>.ksef.json) gives the KSeF number.

Only an invoice with a KSeF number is shown by default. --pending also shows one
KSeF is still checking, with OFFLINE under the QR code as KSeF prescribes;
--draft shows an invoice that is not in KSeF, without a QR code, for a preview.

scripts/render-invoice.py turns the JSON into a bilingual HTML page to print as
PDF.`,
		Example: `  aga fa view fv-2026-10.xml | scripts/render-invoice.py - -o fv-2026-10.html
  aga fa view fv-2026-10.xml --draft > preview.json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return o.run(args[0], stdStreams())
		},
	}
	o.bindFlags(cmd)
	return cmd
}

func init() {
	faCmd.AddCommand(newFaViewCmd())
}

func (o *faViewOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&o.pending, "pending", false, "Also show an invoice KSeF is still checking (OFFLINE under the QR code)")
	cmd.Flags().BoolVar(&o.draft, "draft", false, "Also show an invoice that is not in KSeF, as a draft without a QR code")
}

func (o *faViewOptions) run(path string, s ioStreams) error {
	xml, err := os.ReadFile(path)
	if err != nil {
		return i18n.Errorf("read %s: %w", path, err)
	}
	sub, err := ksef.LoadSubmission(ksef.SubmissionPath(path))
	if err != nil {
		return err
	}
	mode := fa3.ViewOnlyAccepted
	switch {
	case o.draft:
		mode = fa3.ViewAllowDraft
	case o.pending:
		mode = fa3.ViewAllowPending
	}
	view, err := fa3.View(xml, filepath.Base(path), sub, mode)
	if err != nil {
		return err
	}
	switch view.KSeF.Status {
	case fa3.ViewPending:
		cli.FprintWarning(s.errOut, i18n.Sprintf("invoice %s has no KSeF number yet: the copy says OFFLINE under the QR code, and KSeF may still reject the invoice", view.Number))
	case fa3.ViewDraft:
		cli.FprintWarning(s.errOut, i18n.Sprintf("invoice %s is not in KSeF: the copy is a draft, not an invoice", view.Number))
	}
	// the SVG stays readable: no \u003c for "<"
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(view); err != nil {
		return err
	}
	return cli.FwriteJSON(s.out, buf.Bytes())
}
