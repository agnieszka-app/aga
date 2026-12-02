package ksef

import (
	"context"
	"fmt"
	"time"

	"github.com/agnieszka-app/aga/internal/types"

	"github.com/shopspring/decimal"
)

// MockClient for testing purposes
type MockClient struct {
	invoices []*types.KSeFInvoice
}

// NewMockClient creates a mock KSeF client for testing. Its invoice is dated
// the first day of now's month, so ksef list --mock finds it with the default
// date range; the reference and invoice numbers carry the same date.
func NewMockClient(now time.Time) *MockClient {
	issueDate := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)

	return &MockClient{
		invoices: []*types.KSeFInvoice{
			{
				KSeFReferenceNumber: fmt.Sprintf("9876543210-%s-ABCD1234-EF", issueDate.Format("20060102")),
				InvoiceNumber:       fmt.Sprintf("FV/%s/TEST", issueDate.Format("2006/01")),
				IssueDate:           issueDate,
				SellerNIP:           "9876543210",
				SellerName:          "Test Seller Sp. z o.o.",
				BuyerNIP:            "5555555555",
				BuyerName:           "My Company",
				NetAmount:           decimal.NewFromInt(1000),
				VATAmount:           decimal.NewFromInt(230),
				GrossAmount:         decimal.NewFromInt(1230),
				Currency:            "PLN",
				InvoiceType:         "VAT",
			},
		},
	}
}

// GetInvoices returns mock invoices
func (m *MockClient) GetInvoices(ctx context.Context, from, to time.Time) ([]*types.KSeFInvoice, error) {
	var filtered []*types.KSeFInvoice
	for _, inv := range m.invoices {
		if inv.IssueDate.After(from) && inv.IssueDate.Before(to) || inv.IssueDate.Equal(from) || inv.IssueDate.Equal(to) {
			filtered = append(filtered, inv)
		}
	}
	return filtered, nil
}
