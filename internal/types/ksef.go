package types

import (
	"time"

	"github.com/shopspring/decimal"
)

// KSeFInvoice represents an invoice from KSeF (Krajowy System e-Faktur)
type KSeFInvoice struct {
	KSeFReferenceNumber string          `json:"ksef_reference_number"` // KSeF reference number (numer referencyjny)
	InvoiceNumber       string          `json:"invoice_number"`        // Invoice number from document
	IssueDate           time.Time       `json:"issue_date"`            // Data wystawienia
	SellerNIP           string          `json:"seller_nip"`            // NIP sprzedawcy
	SellerName          string          `json:"seller_name"`           // Nazwa sprzedawcy
	BuyerNIP            string          `json:"buyer_nip"`             // NIP nabywcy
	BuyerName           string          `json:"buyer_name"`            // Nazwa nabywcy
	NetAmount           decimal.Decimal `json:"net_amount"`            // Kwota netto
	VATAmount           decimal.Decimal `json:"vat_amount"`            // Kwota VAT
	GrossAmount         decimal.Decimal `json:"gross_amount"`          // Kwota brutto
	Currency            string          `json:"currency"`              // Waluta (PLN)
	InvoiceType         string          `json:"invoice_type"`          // Typ faktury (VAT, korygująca, etc.)
}

// KSeFCredentials holds authentication credentials for KSeF API; the token
// and login method are stored, the NIP and environment come from the books
type KSeFCredentials struct {
	NIP         string `json:"-"`     // NIP podatnika, the books'
	Token       string `json:"token"` // Token autoryzacyjny
	Environment string `json:"-"`     // "test", "demo" or "prod", the books'; "production" from KSeF 1.0 means prod
	// Auth is how aga logs in, AuthToken or AuthCertificate; empty means the
	// certificate when one is stored, else the token
	Auth string `json:"auth,omitempty"`
	// Certificate and PrivateKey are a KSeF certificate and its unencrypted
	// PKCS#8 key, PEM; the credential store keeps each in an entry of its own
	Certificate string `json:"-"`
	PrivateKey  string `json:"-"`
}

// ways to log in to KSeF, the values of KSeFCredentials.Auth
const (
	AuthToken       = "token"
	AuthCertificate = "certificate"
)

// AuthMethod is how these credentials log in: Auth when set, else the
// certificate when one is stored, else the token
func (c *KSeFCredentials) AuthMethod() string {
	switch {
	case c.Auth != "":
		return c.Auth
	case c.Certificate != "":
		return AuthCertificate
	}
	return AuthToken
}
