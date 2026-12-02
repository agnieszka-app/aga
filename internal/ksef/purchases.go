package ksef

import (
	"context"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/types"
)

// GetInvoices returns the invoices issued to the NIP in use (as the buyer,
// Subject2) with an issue date from from to to, both days included. The range
// is queried in windows of at most MaxQueryDays
func (a *API) GetInvoices(ctx context.Context, from, to time.Time) ([]*types.KSeFInvoice, error) {
	found, err := a.queryWindows(ctx, SubjectBuyer, "Issue", from, to)
	if err != nil {
		return nil, err
	}
	var out []*types.KSeFInvoice
	for _, m := range found {
		out = append(out, purchaseOf(m))
	}
	return out, nil
}

// FindPurchase returns the invoice with the KSeF number issued to the NIP in
// use (as the buyer); ok is false when KSeF shows none
func (a *API) FindPurchase(ctx context.Context, number string) (inv *types.KSeFInvoice, ok bool, err error) {
	if _, valid := ksefNumberDate(number); !valid {
		return nil, false, i18n.NewError("%s is not a KSeF number (NIP-YYYYMMDD-XXXXXXXXXXXX-XX)", number)
	}
	m, err := a.findNumber(ctx, SubjectBuyer, number)
	if err != nil || m == nil {
		return nil, false, err
	}
	return purchaseOf(*m), true, nil
}

// purchaseOf maps KSeF metadata to an invoice issued to you
func purchaseOf(m InvoiceMetadata) *types.KSeFInvoice {
	issued, _ := time.Parse(time.DateOnly, m.IssueDate)
	return &types.KSeFInvoice{
		KSeFReferenceNumber: m.KSeFNumber,
		InvoiceNumber:       m.InvoiceNumber,
		IssueDate:           issued,
		SellerNIP:           m.Seller.NIP,
		SellerName:          m.Seller.Name,
		BuyerNIP:            m.Buyer.Identifier.Value,
		BuyerName:           m.Buyer.Name,
		NetAmount:           m.NetAmount,
		VATAmount:           m.VATAmount,
		GrossAmount:         m.GrossAmount,
		Currency:            m.Currency,
		InvoiceType:         m.InvoiceType,
	}
}
