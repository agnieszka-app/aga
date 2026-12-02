package ksef

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNewMockClient_DatesInvoiceInCurrentMonth(t *testing.T) {
	now := time.Date(2026, 9, 28, 15, 4, 5, 0, time.UTC)

	invoices, err := NewMockClient(now).GetInvoices(context.Background(),
		time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 9, 28, 0, 0, 0, 0, time.UTC))

	require.NoError(t, err)
	require.Len(t, invoices, 1)
	inv := invoices[0]
	assert.Equal(t, time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), inv.IssueDate)
	// sync de-duplicates by reference number, so it must follow the date
	assert.True(t, strings.Contains(inv.KSeFReferenceNumber, "-20260901-"), inv.KSeFReferenceNumber)
	assert.Equal(t, "FV/2026/09/TEST", inv.InvoiceNumber)
}

func TestMockClient_OutsideRangeReturnsNothing(t *testing.T) {
	now := time.Date(2026, 9, 28, 0, 0, 0, 0, time.UTC)

	invoices, err := NewMockClient(now).GetInvoices(context.Background(),
		time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC))

	require.NoError(t, err)
	assert.Empty(t, invoices)
}
