package cmd

import (
	"github.com/spf13/cobra"
)

// ksefCmd represents the ksef command
var ksefCmd = &cobra.Command{
	Use:   "ksef",
	Short: "Send invoices to KSeF (Krajowy System e-Faktur) and look up those issued to you",
	Long: `Work with KSeF (Krajowy System e-Faktur), the Polish national e-invoice system:
send your FA(3) invoices (ksef send) and look up the invoices issued to you
(ksef list, ksef show). Each books directory logs in for its own NIP, with the
KSeF token or certificate and the environment ksef config stores for it.`,
	Example: `  aga ksef config --token <token>
  aga ksef send FV_2026_09_001.xml
  aga ksef list --from 2026-09-01 --to 2026-09-30
  aga ksef show 9876543210-20260915-0000000000AB-01`,
}

func init() {
	rootCmd.AddCommand(groupCommand(ksefCmd))
}
