package books

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/agnieszka-app/aga/internal/i18n"
)

// input locations inside a books directory
const (
	InputsDir    = "inputs"
	DerivedDir   = "derived"
	PeriodsDir   = "periods"
	SettingsFile = "inputs/settings.json"
	OpeningFile  = "inputs/opening.json"
)

// StoredSale is an imported invoice with the metadata aga wrote next to it
type StoredSale struct {
	Invoice SaleInvoice
	Meta    ImportMeta
	// Rates is the item rate record; nil for a sale imported before rate
	// records existed
	Rates *SaleRates
	// BuyerStatus is a domestic sale's buyer on the white list for the day
	// its service ended; nil until one is recorded
	BuyerStatus *BuyerStatus
	Path        string
}

// Inputs is every input document of a books directory
type Inputs struct {
	Settings *Settings
	Params   map[int]Params
	Sales    []StoredSale
	// SaleCorrections are the correction invoices of sales aga issued
	SaleCorrections []SaleCorrection
	Purchases       []StoredPurchase
	// DomesticPurchases are invoices from Polish suppliers
	DomesticPurchases []StoredDomesticPurchase
	VATRefunds        []VATRefund
	HealthModes       []HealthMode
	HealthDeclared    []HealthDeclared
	PITMethods        []PITMethod
	KSeF              []KSeFNumber
	Payments          []Payment
	ZUS               []ZUSPayment
	FX                []FXRates
	Corrections       []Correction
	Opening           *Opening
	Adjustments       []RegisterAdjustment
	ZUSStatuses       []ZUSStatus
	// VATStatuses are the VAT status records (exempt under art. 113 or
	// active), any order
	VATStatuses []VATStatus
	// ZUSHolidays are the wakacje składkowe records, one per year
	ZUSHolidays []ZUSHoliday
	// Hash is a SHA-256 over every inputs/ path and its content, so derived
	// output can name the exact inputs it came from without git
	Hash string
}

// Path helpers: the single place that decides where each input lives

// SalePath returns the invoice document path for number in year
func SalePath(year int, number string) string {
	return fmt.Sprintf("inputs/sales/%d/%s.json", year, FileStem(number))
}

// SaleMetaPath returns the import metadata path for number in year
func SaleMetaPath(year int, number string) string {
	return fmt.Sprintf("inputs/sales/%d/%s.meta.json", year, FileStem(number))
}

// DocumentsDir holds the legal documents of invoices issued through KSeF,
// outside inputs/ so the loader does not read them
const DocumentsDir = "documents"

// DocumentPath returns the path of a KSeF document of invoice number in year:
// ext ".xml" is the FA(3) invoice, ".upo.xml" its UPO and ".ksef.json" the
// record of sending it
func DocumentPath(year int, number, ext string) string {
	return fmt.Sprintf("documents/sales/%d/%s%s", year, FileStem(number), ext)
}

// PurchaseDocumentPath returns the path of the FA(3) XML of purchase id,
// issued in year, as KSeF gave it
func PurchaseDocumentPath(year int, id string) string {
	return fmt.Sprintf("documents/purchases/%d/%s.xml", year, id)
}

// KSeFPath returns the KSeF number record path for number
func KSeFPath(number string) string {
	return fmt.Sprintf("inputs/ksef/%s.json", FileStem(number))
}

// PaymentPath returns the path of payment seq for number on date
func PaymentPath(date Date, number string, seq int) string {
	return fmt.Sprintf("inputs/payments/%d/%s_%s_%02d.json", date.Time().Year(), date, FileStem(number), seq)
}

// PurchasePaymentPath returns the path of payment seq for the purchase id on
// date
func PurchasePaymentPath(date Date, id string, seq int) string {
	return fmt.Sprintf("inputs/payments/%d/purchases/%s_%s_%02d.json", date.Time().Year(), date, id, seq)
}

// ZUSPath returns the path of a ZUS payment made on date
func ZUSPath(date Date) string {
	return fmt.Sprintf("inputs/zus/%d/%s.json", date.Time().Year(), date)
}

// ZUSCreditPath returns the path of a credit ZUS applied on date: a file of
// its own, so a month settled part by credit and part in cash on one day
// records both
func ZUSCreditPath(date Date) string {
	return fmt.Sprintf("inputs/zus/%d/%s.credit.json", date.Time().Year(), date)
}

// ZUSPathFor returns the path of a further ZUS payment made on date, for
// another month than the date's first record: the month is in its name
func ZUSPathFor(date Date, forMonth Month) string {
	return fmt.Sprintf("inputs/zus/%d/%s_%s.json", date.Time().Year(), date, forMonth)
}

// ZUSCreditPathFor returns the path of a further credit ZUS applied on date,
// for another month than the date's first credit
func ZUSCreditPathFor(date Date, forMonth Month) string {
	return fmt.Sprintf("inputs/zus/%d/%s_%s.credit.json", date.Time().Year(), date, forMonth)
}

// ZUSStatusPath returns the path of the ZUS status record starting in from
func ZUSStatusPath(from Month) string { return fmt.Sprintf("inputs/zus-status/%s.json", from) }

// FXPath returns the path of a rate fetch for currency over covered
func FXPath(currency string, covered Period) string {
	return fmt.Sprintf("inputs/fx/nbp/%s/%s_%s.json", currency, covered.From, covered.To)
}

// ParamsPath returns the path of the parameters for year
func ParamsPath(year int) string { return fmt.Sprintf("inputs/params/%d.json", year) }

// AdjustmentPath returns the path of a register adjustment
func AdjustmentPath(date Date, document string) string {
	return fmt.Sprintf("inputs/adjustments/%s_%s.json", date, FileStem(document))
}

// CorrectionPath returns the path of the decision, made on decided, of
// how a change of invoice number in the closed month period is corrected. A
// change can reach two closed months of one invoice at once (a cash-method
// payment found late moves its VAT from one month to another), so the
// period is part of the name; decisions recorded before without it load as
// well, as the name is not checked
func CorrectionPath(decided Date, number string, period Month) string {
	return fmt.Sprintf("inputs/corrections/%s_%s_%s.json", decided, FileStem(number), period)
}

// LoadInputs reads and validates every document under inputs/ in fsys. Bad
// documents become problems; the error is for an unreadable tree, and for an
// opening aga no longer reads, which no command may replay or commit.
func LoadInputs(fsys fs.FS) (Inputs, []Problem, error) {
	in := Inputs{Params: map[int]Params{}}
	var probs []Problem
	metas := map[string]ImportMeta{}
	rates := map[string]SaleRates{}
	statuses := map[string]BuyerStatus{}
	h := sha256.New()

	var paths []string
	err := fs.WalkDir(fsys, InputsDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			paths = append(paths, p)
		}
		return nil
	})
	if err != nil {
		return in, nil, i18n.Wrap(err, "read inputs: %v", err)
	}
	sort.Strings(paths)

	for _, p := range paths {
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return in, nil, i18n.Wrap(err, "read %s: %v", p, err)
		}
		fmt.Fprintf(h, "%s\x00%d\x00", p, len(data))
		h.Write(data)

		problem := func(msg i18n.Msg) {
			probs = append(probs, newProblem(KindInvalidInput, p, "", msg))
		}
		if path.Ext(p) != ".json" {
			problem(i18n.M("unexpected file in inputs/"))
			continue
		}
		if p == OpeningFile && retiredOpening(data) {
			return in, nil, i18n.Errorf("%s holds prev_year_health_declared, which aga no longer reads: make the books again with books init, giving --prev-year-health-declared for the whole year (the April DRA's block XII field 25)", OpeningFile)
		}
		if err := in.add(p, data, metas, rates, statuses, &probs); err != nil {
			problem(msgOf(err))
		}
	}

	attach := func(docPath string, meta *ImportMeta) {
		stem := strings.TrimSuffix(docPath, ".json")
		m, ok := metas[stem]
		if !ok {
			probs = append(probs, newProblem(KindInvalidInput, docPath, "", i18n.M("missing import metadata (.meta.json)")))
			return
		}
		*meta = m
		delete(metas, stem)
	}
	for i := range in.Sales {
		attach(in.Sales[i].Path, &in.Sales[i].Meta)
		stem := strings.TrimSuffix(in.Sales[i].Path, ".json")
		if r, ok := rates[stem]; ok {
			delete(rates, stem)
			if !r.matchesInvoice(in.Sales[i].Invoice) {
				probs = append(probs, newProblem(KindInvalidInput, stem+".rates.json", "",
					i18n.M("the rates do not match the items of invoice %s (run: aga books set-rate)", in.Sales[i].Invoice.Number)))
				continue
			}
			in.Sales[i].Rates = &r
		}
	}
	for stem := range rates {
		probs = append(probs, newProblem(KindInvalidInput, stem+".rates.json", "", i18n.M("rates without an invoice")))
	}
	for i := range in.Sales {
		stem := strings.TrimSuffix(in.Sales[i].Path, ".json")
		b, ok := statuses[stem]
		if !ok {
			continue
		}
		delete(statuses, stem)
		if why := b.mismatch(in.Sales[i].Invoice); !why.IsZero() {
			probs = append(probs, newProblem(KindInvalidInput, stem+".buyer-status.json", "", why))
			continue
		}
		in.Sales[i].BuyerStatus = &b
	}
	for stem := range statuses {
		probs = append(probs, newProblem(KindInvalidInput, stem+".buyer-status.json", "", i18n.M("a buyer status without an invoice")))
	}
	for i := range in.Purchases {
		attach(in.Purchases[i].Path, &in.Purchases[i].Meta)
	}
	for i := range in.DomesticPurchases {
		attach(in.DomesticPurchases[i].Path, &in.DomesticPurchases[i].Meta)
	}
	for stem := range metas {
		probs = append(probs, newProblem(KindInvalidInput, stem+".meta.json", "", i18n.M("import metadata without an invoice")))
	}
	if in.Settings == nil {
		probs = append(probs, newProblem(KindMissingSettings, SettingsFile, "", i18n.M("settings are missing")))
	}

	in.Hash = hex.EncodeToString(h.Sum(nil))
	return in, sortProblems(probs), nil
}

// add decodes one input file by its location
func (in *Inputs) add(p string, data []byte, metas map[string]ImportMeta, rates map[string]SaleRates, statuses map[string]BuyerStatus, probs *[]Problem) error {
	rel := strings.TrimPrefix(p, InputsDir+"/")
	top, _, _ := strings.Cut(rel, "/")
	collect := func(list []Problem) {
		for _, pr := range list {
			*probs = append(*probs, newProblem(pr.Kind, i18n.M("%s: %v", p, pr.subjectMsg()), pr.Period, pr.msg))
		}
	}

	switch {
	case p == SettingsFile:
		s, err := Decode[Settings](data)
		if err != nil {
			return err
		}
		collect(s.Validate())
		in.Settings = &s
	case p == OpeningFile:
		o, err := Decode[Opening](data)
		if err != nil {
			return err
		}
		collect(o.Validate())
		in.Opening = &o
	case top == "adjustments":
		a, err := Decode[RegisterAdjustment](data)
		if err != nil {
			return err
		}
		collect(a.Validate())
		in.Adjustments = append(in.Adjustments, a)
	case top == "params":
		pr, err := Decode[Params](data)
		if err != nil {
			return err
		}
		collect(pr.Validate())
		if year, _ := strconv.Atoi(strings.TrimSuffix(path.Base(p), ".json")); year != pr.Year {
			return i18n.NewError("file name does not match year %d", pr.Year)
		}
		in.Params[pr.Year] = pr
	case (top == "sales" || top == "purchases") && strings.HasSuffix(p, ".meta.json"):
		m, err := Decode[ImportMeta](data)
		if err != nil {
			return err
		}
		collect(m.Validate())
		metas[strings.TrimSuffix(p, ".meta.json")] = m
	case top == "sales" && strings.HasSuffix(p, ".buyer-status.json"):
		b, err := Decode[BuyerStatus](data)
		if err != nil {
			return err
		}
		collect(b.Validate())
		statuses[strings.TrimSuffix(p, ".buyer-status.json")] = b
	case top == "sales" && strings.HasSuffix(p, ".rates.json"):
		r, err := Decode[SaleRates](data)
		if err != nil {
			return err
		}
		collect(r.Validate())
		rates[strings.TrimSuffix(p, ".rates.json")] = r
	case top == "sales":
		inv, err := Decode[SaleInvoice](data)
		if err != nil {
			return err
		}
		collect(inv.Validate())
		if want := SalePath(inv.ServicePeriod.To.Time().Year(), inv.Number); want != p {
			return i18n.NewError("invoice %s belongs at %s", inv.Number, want)
		}
		in.Sales = append(in.Sales, StoredSale{Invoice: inv, Path: p})
	case top == "sale-corrections":
		c, err := Decode[SaleCorrection](data)
		if err != nil {
			return err
		}
		collect(c.Validate())
		if !c.Corrects.Period.IsZero() && c.Path() != p {
			return i18n.NewError("correction %s belongs at %s", c.Number, c.Path())
		}
		in.SaleCorrections = append(in.SaleCorrections, c)
	case top == "purchases" && purchaseSchema(data) == SchemaDomesticPurchase:
		inv, err := Decode[DomesticPurchase](data)
		if err != nil {
			return err
		}
		collect(inv.Validate())
		if want := PurchasePath(inv.IssueDate.Time().Year(), inv.ID()); want != p {
			return i18n.NewError("purchase %s belongs at %s", inv.Number, want)
		}
		in.DomesticPurchases = append(in.DomesticPurchases, StoredDomesticPurchase{Invoice: inv, Path: p})
	case top == "purchases":
		inv, err := Decode[PurchaseInvoice](data)
		if err != nil {
			return err
		}
		collect(inv.Validate())
		if want := PurchasePath(inv.IssueDate.Time().Year(), inv.ID()); want != p {
			return i18n.NewError("purchase %s belongs at %s", inv.Number, want)
		}
		in.Purchases = append(in.Purchases, StoredPurchase{Invoice: inv, Path: p})
	case top == "ksef":
		k, err := Decode[KSeFNumber](data)
		if err != nil {
			return err
		}
		collect(k.Validate())
		in.KSeF = append(in.KSeF, k)
	case top == "payments":
		pay, err := Decode[Payment](data)
		if err != nil {
			return err
		}
		collect(pay.Validate())
		if pay.ForPurchase() {
			if want := PurchasePaymentPath(pay.Date, PurchaseID(pay.Supplier, pay.Invoice), pay.Seq); want != p {
				return i18n.NewError("purchase payment belongs at %s", want)
			}
		} else if want := PaymentPath(pay.Date, pay.Invoice, pay.Seq); want != p {
			return i18n.NewError("payment belongs at %s", want)
		}
		in.Payments = append(in.Payments, pay)
	case top == "zus":
		z, err := Decode[ZUSPayment](data)
		if err != nil {
			return err
		}
		collect(z.Validate())
		z.Path = p
		in.ZUS = append(in.ZUS, z)
	case top == "zus-status":
		z, err := Decode[ZUSStatus](data)
		if err != nil {
			return err
		}
		collect(z.Validate())
		if want := ZUSStatusPath(z.From); want != p {
			return i18n.NewError("ZUS status from %s belongs at %s", z.From, want)
		}
		in.ZUSStatuses = append(in.ZUSStatuses, z)
	case top == "vat-status":
		v, err := Decode[VATStatus](data)
		if err != nil {
			return err
		}
		collect(v.Validate())
		if want := VATStatusPath(v.From); want != p {
			return i18n.NewError("VAT status from %s belongs at %s", v.From, want)
		}
		in.VATStatuses = append(in.VATStatuses, v)
	case top == "fx":
		f, err := Decode[FXRates](data)
		if err != nil {
			return err
		}
		collect(f.Validate())
		in.FX = append(in.FX, f)
	case top == "health-mode":
		h, err := Decode[HealthMode](data)
		if err != nil {
			return err
		}
		collect(h.Validate())
		if want := HealthModePath(h.Year); want != p {
			return i18n.NewError("health contribution mode for %d belongs at %s", h.Year, want)
		}
		in.HealthModes = append(in.HealthModes, h)
	case top == "health-declared":
		h, err := Decode[HealthDeclared](data)
		if err != nil {
			return err
		}
		collect(h.Validate())
		if want := HealthDeclaredPath(h.Year); want != p {
			return i18n.NewError("health contributions declared for %d belong at %s", h.Year, want)
		}
		in.HealthDeclared = append(in.HealthDeclared, h)
	case top == "zus-holiday":
		h, err := Decode[ZUSHoliday](data)
		if err != nil {
			return err
		}
		collect(h.Validate())
		if want := ZUSHolidayPath(h.Month.Year()); !h.Month.IsZero() && want != p {
			return i18n.NewError("wakacje składkowe of %d belong at %s", h.Month.Year(), want)
		}
		in.ZUSHolidays = append(in.ZUSHolidays, h)
	case top == "pit-method":
		m, err := Decode[PITMethod](data)
		if err != nil {
			return err
		}
		collect(m.Validate())
		if want := PITMethodPath(m.Year); want != p {
			return i18n.NewError("PIT method for %d belongs at %s", m.Year, want)
		}
		in.PITMethods = append(in.PITMethods, m)
	case top == "vat-refunds":
		r, err := Decode[VATRefund](data)
		if err != nil {
			return err
		}
		collect(r.Validate())
		if want := VATRefundPath(r.Month); want != p {
			return i18n.NewError("VAT refund for %s belongs at %s", r.Month, want)
		}
		in.VATRefunds = append(in.VATRefunds, r)
	case top == "corrections":
		c, err := Decode[Correction](data)
		if err != nil {
			return err
		}
		collect(c.Validate())
		in.Corrections = append(in.Corrections, c)
	default:
		return i18n.NewError("unexpected file in inputs/")
	}
	return nil
}

// sortProblems orders problems by kind, subject and message for stable output
// and drops exact duplicates (one missing rate can be found twice)
func sortProblems(list []Problem) []Problem {
	seen := map[problemKey]bool{}
	unique := list[:0]
	for _, p := range list {
		if !seen[p.key()] {
			seen[p.key()] = true
			unique = append(unique, p)
		}
	}
	list = unique
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		if a.Subject != b.Subject {
			return a.Subject < b.Subject
		}
		return a.Message < b.Message
	})
	return list
}

// retiredOpening reports an opening with prev_year_health_declared, the
// months aga did not compute of the year before the start: books made before
// the whole year's health-declared record, which must be made again
func retiredOpening(data []byte) bool {
	var fields map[string]json.RawMessage
	if json.Unmarshal(data, &fields) != nil {
		return false
	}
	_, ok := fields["prev_year_health_declared"]
	return ok
}
