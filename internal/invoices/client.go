package invoices

import (
	"errors"
	"io/fs"
	"path"
	"sort"
	"strings"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/nip"
)

// SchemaClient is the schema of a client record
const SchemaClient = "client/v1"

// Client is client/v1: a buyer aga invoices, with the items a new
// invoice for it starts from
type Client struct {
	Schema  string `json:"schema"`
	ID      string `json:"id"`
	Name    string `json:"name"`
	Country string `json:"country"`
	// VATID is a buyer's EU VAT ID; NIP a Polish buyer's, whose country is
	// PL; TaxID the number of a buyer outside the EU, optional
	VATID string `json:"vat_id,omitempty"`
	NIP   string `json:"nip,omitempty"`
	TaxID string `json:"tax_id,omitempty"`
	// Currency is the currency of the client's invoices; absent is EUR, and
	// a Polish client says its own: PLN, or another
	Currency string `json:"currency,omitempty"`
	// VATInPLN is a Polish client in another currency than PLN's choice,
	// made when it is added: whether the VAT of its invoices is payable in
	// PLN; absent on every other client
	VATInPLN *bool       `json:"vat_in_pln,omitempty"`
	Address  fa3.Address `json:"address"`
	// WhiteList is what the MF white list said of a Polish client when it
	// was added; informational, as the status that counts is asked again
	// for each invoice
	WhiteList *ClientWhiteList `json:"white_list,omitempty"`
	// TermDays is the client's payment term; nil means the profile's
	TermDays *int `json:"term_days,omitempty"`
	// Items is the template: the items, quantities and prices of a new invoice
	Items []books.InvoiceItem `json:"items"`
	// Numbering is the pattern of the client's invoice numbers; empty means
	// the profile's
	Numbering string `json:"numbering,omitempty"`
	// CorrectionNumbering is the pattern of the numbers of its correction
	// invoices; empty means the profile's
	CorrectionNumbering string `json:"correction_numbering,omitempty"`
}

func (Client) schemaName() string { return SchemaClient }

// VATPayableInPLN reports a Polish client in another currency whose
// invoices' VAT is payable in PLN
func (c Client) VATPayableInPLN() bool { return c.VATInPLN != nil && *c.VATInPLN }

// ClientWhiteList is a white-list lookup of a client: the state
// (active, exempt, not_registered, not_found, or not_checked when the
// register did not answer), the day asked about and the day it answered,
// and the register's request id
type ClientWhiteList struct {
	Status    string     `json:"status"`
	ForDate   books.Date `json:"for_date"`
	AskedOn   books.Date `json:"asked_on,omitzero"`
	RequestID string     `json:"request_id,omitempty"`
}

// WhiteListNotChecked is the state of a lookup the register did not answer
const WhiteListNotChecked = "not_checked"

// Polish reports a client seated in Poland, invoiced at Polish VAT
func (c Client) Polish() bool { return c.Country == "PL" || c.NIP != "" }

// Identifier is the client's number as aga shows it: its NIP, its EU VAT
// ID, the tax ID of a buyer outside the EU, or empty without one
func (c Client) Identifier() string { return buyerOf(c).Identifier() }

// Ref is the client as matching sees a buyer
func (c Client) Ref() books.BuyerRef { return buyerOf(c).Ref() }

// CurrencyOf is the currency of the client's invoices
func (c Client) CurrencyOf() string {
	if c.Currency == "" {
		return fa3.CurrencyEUR
	}
	return c.Currency
}

// ClientID is the id of a client named name: its slug, as purchases name
// their supplier
func ClientID(name string) string { return books.Slug(name) }

// Validate checks the client on its own and as the buyer of a draft, so a
// valid client makes valid invoices
func (c Client) Validate() []books.Problem {
	subject := i18n.M("client %s", c.ID)
	var probs []books.Problem
	add := func(msg i18n.Msg) { probs = append(probs, books.InputProblem(subject, msg)) }
	if c.ID == "" || books.Slug(c.ID) != c.ID {
		add(i18n.M("id %q must be lowercase letters, digits and dashes", c.ID))
	}
	if c.TermDays != nil && *c.TermDays < 0 {
		add(i18n.M("term_days %d is negative", *c.TermDays))
	}
	if c.Numbering != "" {
		if _, err := ParsePattern(c.Numbering); err != nil {
			add(errorMsg(err))
		}
	}
	if c.CorrectionNumbering != "" {
		if _, err := ParsePattern(c.CorrectionNumbering); err != nil {
			add(i18n.M("correction_numbering: %v", errorMsg(err)))
		}
	}
	if c.Polish() {
		c.validatePolish(add)
		if len(probs) > 0 {
			return probs
		}
		for _, prob := range sampleDraft(sampleProfile, c).Validate() {
			probs = append(probs, prob.WithSubject(subject))
		}
		return probs
	}
	if c.Currency != "" {
		// NBP's table A is asked when the client is added or changed
		if msg, bad := fa3.CurrencyProblem(c.Currency); bad {
			add(msg)
		}
	}
	if c.VATInPLN != nil {
		add(i18n.M("vat_in_pln is for a Polish client in another currency than PLN"))
	}
	for i, item := range c.Items {
		if item.VATRate != "" || item.Annex15 {
			add(i18n.M("items[%d]: a Polish VAT rate or annex 15 is only for a Polish client", i))
		}
	}
	for _, prob := range sampleDraft(sampleProfile, c).Validate() {
		probs = append(probs, prob.WithSubject(subject))
	}
	return probs
}

// validatePolish checks a Polish client: its NIP, PLN and a rate on every
// item of its template
func (c Client) validatePolish(add func(i18n.Msg)) {
	if c.Name == "" {
		add(i18n.M("name is required"))
	}
	if c.Country != "PL" {
		add(i18n.M("country %q: a client with a NIP is seated in Poland (PL); one seated elsewhere is added by its EU VAT ID", c.Country))
	}
	if n, err := nip.Validate(c.NIP); err != nil {
		add(i18n.M("nip: %v", err))
	} else if n != c.NIP {
		add(i18n.M("nip %q must be written as its 10 digits, %s", c.NIP, n))
	}
	if c.VATID != "" {
		add(i18n.M("vat_id is for a client outside Poland; a Polish client has its NIP"))
	}
	if c.TaxID != "" {
		add(i18n.M("tax_id is for a client outside the EU; a Polish client has its NIP"))
	}
	switch {
	case c.Currency == "":
		add(i18n.M("currency is required on a Polish client: PLN, or the currency its invoices are in"))
	case c.Currency == "PLN":
		if c.VATInPLN != nil {
			add(i18n.M("vat_in_pln is for a Polish client in another currency than PLN"))
		}
	default:
		if msg, bad := fa3.CurrencyProblem(c.Currency); bad {
			add(msg)
		}
		if c.VATInPLN == nil {
			add(i18n.M("vat_in_pln is required on a Polish client in %s: true when the VAT of its invoices is payable in PLN, false when in %s", c.Currency, c.Currency))
		}
	}
	if strings.TrimSpace(c.Address.Line1) == "" {
		add(i18n.M("address.line1 is required"))
	}
	if len(c.Items) == 0 {
		add(i18n.M("at least one item is required"))
	}
	for i, item := range c.Items {
		if item.VATRate != "23" && item.VATRate != "8" && item.VATRate != "5" {
			add(i18n.M("items[%d].vat_rate %q: an item of a Polish client carries 23, 8 or 5", i, item.VATRate))
		}
		if item.Name == "" || !item.Quantity.IsPositive() || !item.NetPrice.IsPositive() {
			add(i18n.M("items[%d] needs a name, a positive quantity and a positive net price", i))
		}
	}
	if w := c.WhiteList; w != nil && !clientWhiteListStates[w.Status] {
		add(i18n.M("white_list.status %q is not active, exempt, not_registered, not_found or not_checked", w.Status))
	}
}

var clientWhiteListStates = map[string]bool{"active": true, "exempt": true, "not_registered": true, "not_found": true, WhiteListNotChecked: true}

// LoadClient reads client id from the books in fsys, decoded but not
// validated
func LoadClient(fsys fs.FS, id string) (Client, error) {
	p := ClientPath(id)
	data, err := fs.ReadFile(fsys, p)
	if errors.Is(err, fs.ErrNotExist) {
		return Client{}, i18n.Wrap(err, "no client %s (%s); add it with aga invoice client add", id, p)
	}
	if err != nil {
		return Client{}, err
	}
	return decodeClient(p, data)
}

// LoadClients reads every client from the books in fsys, by id
func LoadClients(fsys fs.FS) ([]Client, error) {
	paths, err := fs.Glob(fsys, clientsGlob)
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	var list []Client
	for _, p := range paths {
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return nil, err
		}
		c, err := decodeClient(p, data)
		if err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, nil
}

// decodeClient decodes the client at p, whose file name must be its id
func decodeClient(p string, data []byte) (Client, error) {
	c, err := decode[Client](data)
	if err != nil {
		return Client{}, i18n.Wrap(err, "%s: %v", p, err)
	}
	if stem := strings.TrimSuffix(path.Base(p), ".json"); c.ID != stem {
		return Client{}, i18n.NewError("%s holds client %q; the file name must be its id", p, c.ID)
	}
	return c, nil
}
