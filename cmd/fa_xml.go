package cmd

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"time"

	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/spf13/cobra"
)

// faNow is the time written as DataWytworzeniaFa; tests replace it
var faNow = time.Now

// faXMLOptions holds the flags of fa xml
type faXMLOptions struct {
	output   string
	validate bool
}

func newFaXMLCmd() *cobra.Command {
	o := &faXMLOptions{}
	cmd := &cobra.Command{
		Use:   "xml <draft.json>",
		Short: "Write a draft as FA(3) XML",
		Long: `Write an invoice draft (invoice-draft/v1) as FA(3) XML, ready for ksef send.

The XML is the legal invoice: everything after this step works from its exact
bytes and their SHA-256, which is printed. The file is never overwritten, because
writing it again gives other bytes (the XML records when it was made).

--validate also checks the XML against the official FA(3) schema with xmllint
(macOS ships it; on Linux install libxml2-utils; on Windows see PREREQUISITES.md
in the aga repository); without xmllint it fails, and no file is written when
the XML does not pass.`,
		Example: `  aga fa xml fv-2026-10.json -o fv-2026-10.xml --validate`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := o.parse(); err != nil {
				return err
			}
			return o.run(cmd.Context(), args[0], stdStreams())
		},
	}
	o.bindFlags(cmd)
	return cmd
}

func init() {
	faCmd.AddCommand(newFaXMLCmd())
}

func (o *faXMLOptions) bindFlags(cmd *cobra.Command) {
	cmd.Flags().StringVarP(&o.output, "output", "o", "", "File to write the XML to (required); never overwritten")
	cmd.Flags().BoolVar(&o.validate, "validate", false, "Check the XML against the FA(3) schema with xmllint")
}

func (o *faXMLOptions) parse() error {
	if o.output == "" {
		return i18n.NewError("%s is required", "--output")
	}
	return nil
}

func (o *faXMLOptions) run(ctx context.Context, source string, s ioStreams) error {
	if _, err := os.Lstat(o.output); err == nil {
		return i18n.NewError("%s already exists; aga does not overwrite it", o.output)
	}
	data, err := os.ReadFile(source)
	if err != nil {
		return i18n.Errorf("read %s: %w", source, err)
	}
	d, err := fa3.DecodeDraft(data)
	if err != nil {
		return err
	}
	if d.PolishBuyer() {
		return i18n.NewError("%s is a draft of an invoice to a Polish buyer: aga writes and sends it with aga invoice issue, which checks the buyer on the white list first; fa xml writes invoices to EU businesses", source)
	}
	xml, err := fa3.Build(d, faNow(), fa3.SystemInfoPrefix+" "+version)
	if err != nil {
		return err
	}
	if o.validate {
		if err := fa3.Validate(ctx, xml); err != nil {
			return err
		}
	}
	if err := writeNewFile(o.output, xml); err != nil {
		return err
	}

	sum := sha256.Sum256(xml)
	cli.FprintSuccess(s.errOut, i18n.Sprintf("Invoice %s written to %s", d.Number, o.output))
	if o.validate {
		cli.FprintSuccess(s.errOut, i18n.T("The XML matches the FA(3) schema"))
	}
	var f cli.Fields
	f.Add("SHA-256", hex.EncodeToString(sum[:]))
	f.Fprint(s.out, "")
	return nil
}
