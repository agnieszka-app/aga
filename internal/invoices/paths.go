// Package invoices keeps the invoices of the books beside their inputs: the
// seller profile, the clients and the records of invoices aga issues or
// fetches from KSeF. The replay never reads them; booking an invoice writes
// the books inputs as books import does
package invoices

import (
	"fmt"

	"github.com/agnieszka-app/aga/internal/books"
)

// Path helpers: the single place that decides where each record lives

// Dir holds the invoice records, outside inputs/ so the replay does not read
// them
const Dir = "invoices"

// ProfilePath is the seller profile
const ProfilePath = "invoices/profile.json"

// ClientPath returns the path of client id
func ClientPath(id string) string { return fmt.Sprintf("invoices/clients/%s.json", id) }

// clientsGlob matches every client
const clientsGlob = "invoices/clients/*.json"

// SalePath returns the record of invoice number aga issues, under the year
// its service period ends in, like its documents and its books input
func SalePath(year int, number string) string {
	return fmt.Sprintf("invoices/sales/%d/%s.json", year, books.FileStem(number))
}

// PurchasePath returns the record of the purchase id fetched from KSeF, under
// the year it was issued in, like its books input
func PurchasePath(year int, id string) string {
	return fmt.Sprintf("invoices/purchases/%d/%s.json", year, id)
}

// KSeFSalePath returns the record of invoice number issued elsewhere and
// found in KSeF, under the year it was issued in
func KSeFSalePath(year int, number string) string {
	return fmt.Sprintf("invoices/ksef-sales/%d/%s.json", year, books.FileStem(number))
}
