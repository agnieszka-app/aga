package invoices

import (
	"io/fs"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/fa3"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/ksef"
	"github.com/agnieszka-app/aga/internal/nip"
)

// schema names of the records
const (
	SchemaSale     = "invoice-sale/v1"
	SchemaPurchase = "invoice-purchase/v1"
	SchemaKSeFSale = "ksef-sale/v1"
)

// Booking holds the choices books import takes as flags; what is not set is
// resolved when the invoice is booked, from the settings
type Booking struct {
	// Rate is the ryczałt rate of every item, in percent as --rate takes it
	Rate string `json:"rate,omitempty"`
	// ItemRates are rates of single items, by item number from 1
	ItemRates map[string]string `json:"item_rates,omitempty"`
	// PIT is the PIT method of the invoice, accrual or cash, as --pit takes it
	PIT string `json:"pit,omitempty"`
}

// RateChoice is the booking's rates as books import resolves them
func (b Booking) RateChoice() (books.RateChoice, error) {
	var c books.RateChoice
	if b.Rate != "" {
		r, err := books.ParseRatePercent(b.Rate)
		if err != nil {
			return c, err
		}
		c.Invoice = &r
	}
	for item, rate := range b.ItemRates {
		n, r, err := books.ParseItemRate(item + "=" + rate)
		if err != nil {
			return c, err
		}
		if c.Items == nil {
			c.Items = map[int]books.Fraction{}
		}
		c.Items[n] = r
	}
	return c, nil
}

// problems of the booking of an invoice with items items
func (b Booking) check(items int) []i18n.Msg {
	var msgs []i18n.Msg
	if _, err := b.RateChoice(); err != nil {
		msgs = append(msgs, errorMsg(err))
	}
	for item := range b.ItemRates {
		if n, err := strconv.Atoi(item); err == nil && (n < 1 || n > items) {
			msgs = append(msgs, i18n.M("booking.item_rates: the invoice has no item %d", n))
		}
	}
	if b.PIT != "" && b.PIT != books.PITAccrual && b.PIT != books.PITCash {
		msgs = append(msgs, i18n.M("booking.pit %q is not accrual or cash", b.PIT))
	}
	return msgs
}

// SaleRecord is invoice-sale/v1: an invoice aga issues. It holds the
// draft and the booking choices; how far the invoice got is in its documents
// and the books
type SaleRecord struct {
	Schema string `json:"schema"`
	// Client is the client the draft was made for; empty for a one-off draft
	Client  string    `json:"client,omitempty"`
	Draft   fa3.Draft `json:"draft"`
	Booking Booking   `json:"booking"`
	// FollowedBy is the new invoice that a correction to zero is made for:
	// sent once KSeF accepted the correction
	FollowedBy string `json:"followed_by,omitempty"`
	// WhiteList is what the MF white list said when invoice issue sent a
	// domestic invoice; absent on any other
	WhiteList *SaleWhiteList `json:"white_list,omitempty"`
}

// SaleWhiteList is the lookups invoice issue makes of a domestic invoice:
// its buyer's VAT status and whether its account is on the seller's entry
type SaleWhiteList struct {
	Buyer   BuyerCheck    `json:"buyer"`
	Account *AccountCheck `json:"account,omitempty"`
	// VATAccount is the check of the PLN account a Polish invoice in another
	// currency prints for its VAT
	VATAccount *AccountCheck `json:"vat_account,omitempty"`
}

// BuyerCheck is the buyer's VAT status in the register for ForDate: the day
// its services end, or the issue day when they end later (the re-check of
// the service end then stays to be done). Status is the register's (active,
// exempt, not_registered, not_found), or WhiteListNotChecked with Reason
type BuyerCheck struct {
	NIP       string     `json:"nip"`
	ForDate   books.Date `json:"for_date"`
	AskedOn   books.Date `json:"asked_on"`
	Status    string     `json:"status"`
	RequestID string     `json:"request_id,omitempty"`
	Reason    string     `json:"reason,omitempty"`
}

// AccountCheck is whether Account is on the seller's entry for ForDate:
// Assigned yes or no, or WhiteListNotChecked with Reason
type AccountCheck struct {
	Account   string     `json:"account"`
	ForDate   books.Date `json:"for_date"`
	AskedOn   books.Date `json:"asked_on"`
	Assigned  string     `json:"assigned"`
	RequestID string     `json:"request_id,omitempty"`
	Reason    string     `json:"reason,omitempty"`
}

// the answers of an account check
const (
	AccountAssigned    = "yes"
	AccountNotAssigned = "no"
)

// buyerStates are the statuses a stored buyer check may have
var buyerStates = map[string]bool{"active": true, "exempt": true, "not_registered": true, "not_found": true, WhiteListNotChecked: true}

// check reports what in w contradicts the draft d it was stored with
func (w SaleWhiteList) check(d fa3.Draft) []i18n.Msg {
	var out []i18n.Msg
	if !d.PolishBuyer() || d.IsCorrection() {
		return []i18n.Msg{i18n.M("white_list is stored only on a domestic invoice, not on a correction or an invoice taxed abroad")}
	}
	b := w.Buyer
	switch {
	case b.NIP != d.Buyer.NIP:
		out = append(out, i18n.M("white_list.buyer.nip %s is not the buyer's NIP %s", b.NIP, d.Buyer.NIP))
	case !buyerStates[b.Status]:
		out = append(out, i18n.M("white_list.buyer.status %q is not active, exempt, not_registered, not_found or not_checked", b.Status))
	case b.Status != WhiteListNotChecked && b.RequestID == "":
		out = append(out, i18n.M("white_list.buyer has no request_id: the register gives one with every answer"))
	case b.ForDate.IsZero() || b.AskedOn.IsZero():
		out = append(out, i18n.M("white_list.buyer needs for_date and asked_on"))
	}
	if a := w.Account; a != nil {
		switch {
		case a.Assigned != AccountAssigned && a.Assigned != AccountNotAssigned && a.Assigned != WhiteListNotChecked:
			out = append(out, i18n.M("white_list.account.assigned %q is not yes, no or not_checked", a.Assigned))
		case a.Assigned != WhiteListNotChecked && a.RequestID == "":
			out = append(out, i18n.M("white_list.account has no request_id: the register gives one with every answer"))
		}
	}
	return out
}

func (SaleRecord) schemaName() string { return SchemaSale }

// Number is the invoice number
func (r SaleRecord) Number() string { return r.Draft.Number }

// IsCorrection reports whether the record is a correction invoice
func (r SaleRecord) IsCorrection() bool { return r.Draft.IsCorrection() }

// Year is the year its service period ends in, which files the record, its
// documents and its books input
func (r SaleRecord) Year() int { return r.Draft.ServicePeriod.To.Time().Year() }

// Path is where the record lives
func (r SaleRecord) Path() string { return SalePath(r.Year(), r.Number()) }

// Validate checks the draft and the booking
func (r SaleRecord) Validate() []books.Problem {
	probs := r.Draft.Validate()
	subject := any("invoice")
	if r.Draft.Number != "" {
		subject = i18n.M("invoice %s", r.Draft.Number)
	}
	if r.Client != "" && books.Slug(r.Client) != r.Client {
		probs = append(probs, books.InputProblem(subject, i18n.M("client %q is not a client id", r.Client)))
	}
	for _, msg := range r.Booking.check(len(r.Draft.Items)) {
		probs = append(probs, books.InputProblem(subject, msg))
	}
	if r.WhiteList != nil {
		for _, msg := range r.WhiteList.check(r.Draft) {
			probs = append(probs, books.InputProblem(subject, msg))
		}
	}
	return probs
}

// Skip says why a fetched invoice stays out of the books
type Skip struct {
	Reason string `json:"reason"`
}

// RecordParty is the other side of a fetched invoice, as KSeF names it
type RecordParty struct {
	Name string `json:"name"`
	NIP  string `json:"nip"`
}

// PurchaseRecord is invoice-purchase/v1: an invoice issued to you,
// fetched from KSeF; its XML is books.PurchaseDocumentPath of its id
type PurchaseRecord struct {
	Schema      string      `json:"schema"`
	KSeFNumber  string      `json:"ksef_number"`
	Environment string      `json:"environment"`
	XMLSHA256   string      `json:"xml_sha256"`
	Supplier    RecordParty `json:"supplier"`
	Number      string      `json:"number"`
	IssueDate   books.Date  `json:"issue_date"`
	Gross       books.Money `json:"gross"`
	Currency    string      `json:"currency"`
	Skip        *Skip       `json:"skip,omitempty"`
}

func (PurchaseRecord) schemaName() string { return SchemaPurchase }

// ID identifies the purchase as the books do: supplier and number
func (r PurchaseRecord) ID() string { return books.PurchaseID(r.Supplier.Name, r.Number) }

// Path is where the record lives
func (r PurchaseRecord) Path() string { return PurchasePath(r.IssueDate.Time().Year(), r.ID()) }

var sha256Pattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// Validate checks the record on its own
func (r PurchaseRecord) Validate() []books.Problem {
	subject := i18n.M("purchase %s", r.ID())
	var probs []books.Problem
	add := func(msg i18n.Msg) { probs = append(probs, books.InputProblem(subject, msg)) }
	checkFetched(add, r.KSeFNumber, r.Environment, r.Number, r.IssueDate, r.Currency, r.Skip)
	if !sha256Pattern.MatchString(r.XMLSHA256) {
		add(i18n.M("xml_sha256 must be 64 lowercase hex digits"))
	}
	if strings.TrimSpace(r.Supplier.Name) == "" {
		add(i18n.M("supplier.name is required"))
	}
	if _, err := nip.Validate(r.Supplier.NIP); err != nil {
		add(i18n.M("supplier.nip: %v", errorMsg(err)))
	}
	return probs
}

// KSeFSaleRecord is ksef-sale/v1: a sale KSeF has that aga did not
// issue (one issued in inFakt, say), kept from its metadata until the books
// have it
type KSeFSaleRecord struct {
	Schema      string        `json:"schema"`
	KSeFNumber  string        `json:"ksef_number"`
	Environment string        `json:"environment"`
	Number      string        `json:"number"`
	IssueDate   books.Date    `json:"issue_date"`
	Buyer       KSeFSaleBuyer `json:"buyer"`
	Net         books.Money   `json:"net"`
	Currency    string        `json:"currency"`
	Skip        *Skip         `json:"skip,omitempty"`
	// XMLSHA256 and ServiceEnd come with the XML fetch downloads, and are
	// absent from a record made before it did: the hash of the XML KSeF gave,
	// and the end of its services, whose year files the XML in documents/
	XMLSHA256  string      `json:"xml_sha256,omitempty"`
	ServiceEnd *books.Date `json:"service_end,omitempty"`
	// AcceptedAt is when KSeF accepted the invoice, from its metadata;
	// absent from a record made before fetch kept it
	AcceptedAt *time.Time `json:"accepted_at,omitempty"`
}

// HasXML reports whether fetch stored the sale's XML
func (r KSeFSaleRecord) HasXML() bool { return r.XMLSHA256 != "" && r.ServiceEnd != nil }

// XMLPath is where the sale's XML lives in the books, as the books file a
// sale: by the year its services end. Empty without the XML
func (r KSeFSaleRecord) XMLPath() string {
	if !r.HasXML() {
		return ""
	}
	return books.DocumentPath(r.ServiceEnd.Time().Year(), r.Number, ".xml")
}

// KSeFSaleBuyer is the buyer as KSeF's metadata names it, and as its XML
// does once fetch downloads it: its country and its number as the books
// keep it (an EU VAT ID without its prefix, a NIP, a tax ID as printed,
// none for a buyer without one); a record made before has neither
type KSeFSaleBuyer struct {
	Name       string `json:"name"`
	Identifier string `json:"identifier"`
	Country    string `json:"country,omitempty"`
	Number     string `json:"number,omitempty"`
}

// Ref is the buyer as matching sees it; without the country from its XML,
// none (Existing then compares its Identifier as before)
func (b KSeFSaleBuyer) Ref() books.BuyerRef {
	if b.Country == "" {
		return books.BuyerRef{}
	}
	return books.BuyerRef{Name: b.Name, Country: b.Country, Number: b.Number}
}

func (KSeFSaleRecord) schemaName() string { return SchemaKSeFSale }

// Path is where the record lives
func (r KSeFSaleRecord) Path() string { return KSeFSalePath(r.IssueDate.Time().Year(), r.Number) }

// Validate checks the record on its own
func (r KSeFSaleRecord) Validate() []books.Problem {
	subject := i18n.M("invoice %s", r.Number)
	var probs []books.Problem
	add := func(msg i18n.Msg) { probs = append(probs, books.InputProblem(subject, msg)) }
	checkFetched(add, r.KSeFNumber, r.Environment, r.Number, r.IssueDate, r.Currency, r.Skip)
	if r.XMLSHA256 != "" && !sha256Pattern.MatchString(r.XMLSHA256) {
		add(i18n.M("xml_sha256 must be 64 lowercase hex digits"))
	}
	if (r.XMLSHA256 == "") != (r.ServiceEnd == nil) {
		add(i18n.M("xml_sha256 and service_end come together, with the XML"))
	}
	return probs
}

var currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)

// checkFetched checks what both kinds of fetched record hold
func checkFetched(add func(i18n.Msg), ksefNumber, env, number string, issued books.Date, currency string, skip *Skip) {
	if ksefNumber == "" {
		add(i18n.M("ksef_number is required"))
	}
	if _, err := ksef.ParseEnvironment(env); err != nil || env != strings.ToLower(env) {
		add(i18n.M("environment %q is not test, demo or prod", env))
	}
	if strings.TrimSpace(number) == "" {
		add(i18n.M("number is required"))
	}
	if issued.IsZero() {
		add(i18n.M("issue_date is required"))
	}
	if !currencyPattern.MatchString(currency) {
		add(i18n.M("currency %q is not a currency code", currency))
	}
	if skip != nil && strings.TrimSpace(skip.Reason) == "" {
		add(i18n.M("skip.reason is required"))
	}
}

// Records are the invoice records of the books
type Records struct {
	Sales     []SaleRecord
	Purchases []PurchaseRecord
	KSeFSales []KSeFSaleRecord
}

// LoadRecords reads every record from the books in fsys, decoded but not
// validated; a record whose file is not at its own path is an error
func LoadRecords(fsys fs.FS) (Records, error) {
	var recs Records
	var err error
	if recs.Sales, err = loadAll[SaleRecord](fsys, "invoices/sales/*/*.json", SaleRecord.Path); err != nil {
		return recs, err
	}
	if recs.Purchases, err = loadAll[PurchaseRecord](fsys, "invoices/purchases/*/*.json", PurchaseRecord.Path); err != nil {
		return recs, err
	}
	recs.KSeFSales, err = loadAll[KSeFSaleRecord](fsys, "invoices/ksef-sales/*/*.json", KSeFSaleRecord.Path)
	return recs, err
}

func loadAll[T document](fsys fs.FS, glob string, pathOf func(T) string) ([]T, error) {
	paths, err := fs.Glob(fsys, glob)
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	var list []T
	for _, p := range paths {
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return nil, err
		}
		rec, err := decode[T](data)
		if err != nil {
			return nil, i18n.Wrap(err, "%s: %v", p, err)
		}
		if want := pathOf(rec); want != p {
			return nil, i18n.NewError("%s should be at %s", p, want)
		}
		list = append(list, rec)
	}
	return list, nil
}

// Sale returns the record of invoice number aga issues
func (rs Records) Sale(number string) (SaleRecord, bool) {
	for _, r := range rs.Sales {
		if r.Number() == number {
			return r, true
		}
	}
	return SaleRecord{}, false
}
