package cmd

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/spf13/cobra"
)

var faCmd = &cobra.Command{
	Use:   "fa",
	Short: "Issue FA(3) invoices for KSeF",
	Long: `Issue sale invoices as FA(3) XML, the structured invoice KSeF accepts.
Each step reads files and writes files, so any step can be checked and repeated:

  fa draft     clone last month's invoice into a new draft (JSON)
  fa xml       write the draft as FA(3) XML
  ksef send    send the XML to KSeF and record its KSeF number
  books import book the sent XML

These steps issue EUR invoices for services to businesses in other EU
countries, with VAT reverse charged. An invoice to a Polish business is made
with invoice new and sent with invoice issue, which check the buyer on the MF
white list.`,
}

func init() {
	rootCmd.AddCommand(faCmd)
}

// writeNewFile writes data to path atomically and never replaces an existing
// file: the data goes to a temporary file next to path, which is then linked
// to path; the link fails when path exists
func writeNewFile(path string, data []byte) error {
	if _, err := os.Lstat(path); err == nil {
		return i18n.NewError("%s already exists; aga does not overwrite it", path)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return i18n.Errorf("write %s: %w", path, err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return i18n.Errorf("write %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return i18n.Errorf("write %s: %w", path, err)
	}
	if err := os.Chmod(tmp.Name(), 0o644); err != nil {
		return i18n.Errorf("write %s: %w", path, err)
	}
	if err := os.Link(tmp.Name(), path); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return i18n.NewError("%s already exists; aga does not overwrite it", path)
		}
		return i18n.Errorf("write %s: %w", path, err)
	}
	return nil
}
