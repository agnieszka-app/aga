package ksef

import (
	"context"

	"github.com/agnieszka-app/aga/internal/i18n"
)

// FindSale returns the metadata, hash included, of the invoice with the KSeF
// number issued by the NIP in use (as the seller); ok is false when KSeF
// shows none
func (a *API) FindSale(ctx context.Context, number string) (m *InvoiceMetadata, ok bool, err error) {
	if _, valid := ksefNumberDate(number); !valid {
		return nil, false, i18n.NewError("%s is not a KSeF number (NIP-YYYYMMDD-XXXXXXXXXXXX-XX)", number)
	}
	m, err = a.findNumber(ctx, SubjectSeller, number)
	if err != nil || m == nil {
		return nil, false, err
	}
	return m, true, nil
}
