package cmd

import (
	"context"
	"io"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/cli"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/invoices"
	"github.com/agnieszka-app/aga/internal/whitelist"
)

// checkOwnAccount warns when account is not on the seller's entry in the MF
// white list for day; a failed lookup is said and never blocks
func checkOwnAccount(ctx context.Context, w io.Writer, nip, account string, day books.Date) {
	ownAccountCheck(ctx, w, whitelist.NewClient(), nip, account, day)
}

// ownAccountCheck asks whether account is on the seller's entry for day,
// warns when it is not or the register does not answer, and returns what
// was found
func ownAccountCheck(ctx context.Context, w io.Writer, wl *whitelist.Client, nip, account string, day books.Date) *invoices.AccountCheck {
	check := &invoices.AccountCheck{Account: strings.ReplaceAll(account, " ", ""), ForDate: day, AskedOn: day}
	res, err := wl.CheckAccount(ctx, nip, account, day)
	switch {
	case err != nil:
		check.Assigned, check.Reason = invoices.WhiteListNotChecked, err.Error()
		cli.FprintWarning(w, i18n.Sprintf("%v; check yourself that %s is on your entry before invoicing a Polish business", i18n.Localize(err), account))
	case !res.Assigned:
		check.Assigned, check.RequestID, check.AskedOn = invoices.AccountNotAssigned, res.RequestID, res.AskedOn
		cli.FprintWarning(w, i18n.Sprintf("%s is not on your entry in the MF white list (wykaz podatników VAT) for %s: a Polish buyer paying more than 15,000 PLN to it loses the cost deduction and shares the liability for the VAT, so buyers check it before paying. The common case is a sole trader's private account: report it to the tax office as the business account (CEIDG or NIP-8)", account, day))
	default:
		check.Assigned, check.RequestID, check.AskedOn = invoices.AccountAssigned, res.RequestID, res.AskedOn
	}
	return check
}

// whiteListAtIssue asks the MF white list about domestic invoice d, issued
// on today: its buyer's VAT status for the day its services end (for today
// when they end later, as the register answers no day ahead) and whether
// its account is on the seller's entry. It warns of a buyer that is not an
// active VAT payer and of an account not listed; a lookup the register does
// not answer is stored as not checked and never stops the send
func whiteListAtIssue(ctx context.Context, w io.Writer, d fa3.Draft, today books.Date) *invoices.SaleWhiteList {
	wl := whitelist.NewClient()
	day := d.ServicePeriod.To
	if day.After(today) {
		day = today
	}
	out := &invoices.SaleWhiteList{Buyer: invoices.BuyerCheck{NIP: d.Buyer.NIP, ForDate: day, AskedOn: today}}
	res, err := wl.Search(ctx, d.Buyer.NIP, day)
	switch {
	case err != nil:
		out.Buyer.Status, out.Buyer.Reason = invoices.WhiteListNotChecked, err.Error()
		cli.FprintWarning(w, i18n.Sprintf("%v: the buyer's VAT status is not checked; the invoice is issued all the same", i18n.Localize(err)))
	default:
		out.Buyer.Status, out.Buyer.RequestID, out.Buyer.AskedOn = string(res.State), res.RequestID, res.AskedOn
		if res.State != whitelist.StateActive && d.PolishVAT() {
			warning := i18n.Sprintf("%s (NIP %s) is %s in the MF white list (wykaz podatników VAT) for %s, not an active VAT payer", d.Buyer.Name, d.Buyer.NIP, res.State, day)
			if d.CashAccounting != nil && *d.CashAccounting {
				warning = i18n.Sprintf("%s (NIP %s) is %s in the MF white list (wykaz podatników VAT) for %s, not an active VAT payer: under metoda kasowa the VAT of an invoice to it falls due on day 180 after its services end, paid or not (art. 21 ust. 1 pkt 2)", d.Buyer.Name, d.Buyer.NIP, res.State, day)
			}
			cli.FprintWarning(w, warning)
		}
	}
	// the seller's own account matters to a buyer's cost deduction on an
	// invoice with VAT; an exempt seller need not be on the list at all
	if d.Payment.BankAccount != "" && d.PolishVAT() {
		out.Account = ownAccountCheck(ctx, w, wl, d.Seller.NIP, d.Payment.BankAccount, today)
	}
	if a := d.Payment.VATAccount; a != nil {
		out.VATAccount = ownAccountCheck(ctx, w, wl, d.Seller.NIP, a.BankAccount, today)
	}
	return out
}

// buyerCheckText is a stored check of the buyer as a preview says it
func buyerCheckText(c invoices.BuyerCheck, end books.Date) string {
	if c.Status == invoices.WhiteListNotChecked {
		return i18n.Sprintf("not checked on %s: the register did not answer", c.AskedOn)
	}
	text := i18n.Sprintf("%s on %s (request %s)", c.Status, c.ForDate, c.RequestID)
	if c.ForDate.Before(end) {
		text += i18n.Sprintf("; for %s, when the services end, still to check", end)
	}
	return text
}

// accountCheckText is a stored check of the own account as a preview says it
func accountCheckText(c invoices.AccountCheck) string {
	switch c.Assigned {
	case invoices.AccountAssigned:
		return i18n.Sprintf("%s, on your entry in the white list", c.Account)
	case invoices.AccountNotAssigned:
		return i18n.Sprintf("%s, not on your entry in the white list", c.Account)
	}
	return i18n.Sprintf("%s, not checked: the register did not answer", c.Account)
}
