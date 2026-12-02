package cmd

import (
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"
	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/spf13/cobra"
)

var invoiceCmd = &cobra.Command{
	Use:   "invoice",
	Short: "Issue and keep track of the invoices of the books",
	Long: `Keep the invoices of the books by number: the seller profile, the clients with
the items their invoices start from, the invoices aga issues through KSeF, and
the invoices KSeF has for you: purchases, and sales issued elsewhere.

The records live in the books under invoices/, beside the inputs; the replay
never reads them, and booking an invoice writes the inputs as books import does.
invoice list shows them all with what to do next.`,
}

func init() {
	rootCmd.AddCommand(invoiceCmd)
}

// booksNIP is the taxpayer NIP in the settings of the books
func booksNIP(r *repo.Repo) (string, error) {
	in, _, err := books.LoadInputs(r.FS())
	if err != nil {
		return "", err
	}
	if in.Settings == nil {
		return "", i18n.Errorf("books have no settings (inputs/settings.json)")
	}
	return in.Settings.TaxpayerNIP, nil
}

// writeRecord writes one invoice record, profile or client as JSON
func writeRecord(r *repo.Repo, path string, doc any) error {
	data, err := books.MarshalDocument(doc)
	if err != nil {
		return err
	}
	return r.WriteFile(path, data)
}

// normalizeAccount is a bank account as FA(3) takes it: without spaces, in
// capitals
func normalizeAccount(s string) string {
	return strings.ToUpper(strings.Join(strings.Fields(s), ""))
}
