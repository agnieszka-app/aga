package cmd

import (
	"context"

	"github.com/agnieszka-app/aga/internal/books/nbp"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/i18n"
)

// tableA gives the codes of NBP's current table A
type tableA func(ctx context.Context) (map[string]bool, error)

// nbpTableA asks the NBP API, or the one in AGA_NBP_URL
func nbpTableA(ctx context.Context) (map[string]bool, error) { return nbp.NewClient().TableA(ctx) }

// checkCurrency checks code for invoices to a buyer outside Poland: a code
// FA(3) knows, not XDR, and one NBP publishes in table A, whose rates the
// books convert at. NBP not answering gives a warning, never a refusal: the
// books ask for the rates later and say then if NBP has none
func checkCurrency(ctx context.Context, code string, table tableA) (warning string, err error) {
	if msg, bad := fa3.CurrencyProblem(code); bad {
		return "", i18n.ErrorOf(msg)
	}
	codes, err := table(ctx)
	if err != nil {
		return i18n.Sprintf("aga could not ask NBP whether it publishes %s in table A (%s); the books need its rates, so check it at nbp.pl", code, i18n.Localize(err)), nil
	}
	if !codes[code] {
		return "", i18n.Errorf("currency %s is not in NBP's table A: the books convert at its table A rates, which NBP does not publish for %s", code, code)
	}
	return "", nil
}
