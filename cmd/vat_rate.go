package cmd

import (
	"context"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/nbp"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/i18n"
)

// vatRateSource is the NBP rate source of the draft writers: NBP's table A
// rate of currency for reference date ref, the latest table before it (art.
// 31a). A date after today is refused, its table may not be published yet,
// and so is NBP not answering: the draft cannot be written without its
// VAT in PLN. Nothing is stored in the books; books fx-fetch does that
func vatRateSource(ctx context.Context, today books.Date) func(string, books.Date) (books.Rate, error) {
	client := nbp.NewClient()
	return func(currency string, ref books.Date) (books.Rate, error) {
		if ref.After(today) {
			return books.Rate{}, i18n.Errorf("the VAT of this invoice takes NBP's %s rate of the last day before %s, which is not published yet: make the draft on or after %s", currency, ref, ref)
		}
		doc, err := client.Fetch(ctx, currency, books.ReferenceWindow(ref))
		if err != nil {
			return books.Rate{}, i18n.Errorf("aga could not ask NBP for the %s rate before %s (%s): the draft needs it for its VAT in PLN; try again later", currency, ref, i18n.Localize(err))
		}
		rate, prob := books.SelectRate([]books.FXRates{doc}, currency, ref)
		if prob != nil {
			return books.Rate{}, i18n.Errorf("%s", books.ProblemText(*prob))
		}
		return rate.Rate, nil
	}
}

// checkSendDay refuses to send a Polish invoice in another currency on a
// later day than its issue date (P_1) when the rate the rule gives with
// today as the issue date is another than the draft's: KSeF takes an
// invoice as issued on the day it is sent (art. 106na ust. 1), and once
// sent only a correction would fix its VAT in PLN. Same rate, it is sent;
// a correction is never refused here, as it takes the corrected invoice's
// rate
func checkSendDay(d fa3.Draft, today books.Date, cash bool, rate func(string, books.Date) (books.Rate, error)) error {
	if !d.PolishVAT() || d.IsCorrection() || d.Currency == "PLN" || d.ExchangeRate == nil || !today.After(d.IssueDate) {
		return nil
	}
	sent := d.SaleInvoice()
	ref := sent.VATRateDate(cash)
	sent.IssueDate = today
	if sent.VATRateDate(cash) == ref {
		return nil // the issue date does not set the rate (accrual, after the services end)
	}
	now, err := rate(d.Currency, sent.VATRateDate(cash))
	if err != nil {
		return err
	}
	if now.Equal(d.ExchangeRate.Decimal) {
		return nil
	}
	return i18n.Errorf("draft %s is issued on %s and sent today, %s, the day KSeF takes it as issued (art. 106na ust. 1): its VAT would take NBP's rate %s, not the draft's %s; make it again with aga invoice new --replace %s --issue-date %s",
		d.Number, d.IssueDate, today, now.Text(), d.ExchangeRate.Text(), d.Number, today)
}
