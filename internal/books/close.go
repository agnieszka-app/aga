package books

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/agnieszka-app/aga/internal/i18n"
)

// SnapshotName returns the file name of version v of month m in periods/
func SnapshotName(m Month, version int) string {
	if version <= 1 {
		return m.String() + ".json"
	}
	return fmt.Sprintf("%s.v%d.json", m, version)
}

// SnapshotTag returns the git tag of version v of month m
func SnapshotTag(m Month, version int) string {
	if version <= 1 {
		return "period/" + m.String()
	}
	return fmt.Sprintf("period/%s-v%d", m, version)
}

var snapshotNamePattern = regexp.MustCompile(`^(\d{4}-\d{2})(?:\.v(\d+))?\.json$`)

// ParseSnapshotName returns the month and version of a periods/ file name
func ParseSnapshotName(name string) (Month, int, error) {
	match := snapshotNamePattern.FindStringSubmatch(name)
	if match == nil {
		return Month{}, 0, i18n.Errorf("unexpected snapshot file %q", name)
	}
	m, err := ParseMonth(match[1])
	if err != nil {
		return Month{}, 0, err
	}
	version := 1
	if match[2] != "" {
		version, _ = strconv.Atoi(match[2])
		if version < 2 {
			return Month{}, 0, i18n.Errorf("unexpected snapshot file %q", name)
		}
	}
	return m, version, nil
}

// DecodeSnapshot reads a closed-period snapshot
func DecodeSnapshot(data []byte) (PeriodExport, error) {
	var e PeriodExport
	if err := json.Unmarshal(data, &e); err != nil {
		return e, i18n.Errorf("decode snapshot: %w", err)
	}
	if e.Schema != SchemaPeriod || e.Status != StatusClosed {
		return e, i18n.Errorf("not a closed %s snapshot", SchemaPeriod)
	}
	return e, nil
}

// LatestSnapshots keeps the highest version of each month, ordered by month
func LatestSnapshots(all []PeriodExport) []PeriodExport {
	latest := map[Month]PeriodExport{}
	for _, e := range all {
		if cur, ok := latest[e.Period]; !ok || cur.Version < e.Version {
			latest[e.Period] = e
		}
	}
	out := make([]PeriodExport, 0, len(latest))
	for _, e := range latest {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Period.Before(out[j].Period) })
	return out
}

// ClosedFrom turns snapshots into what replay needs
func ClosedFrom(snapshots []PeriodExport) []Closed {
	out := make([]Closed, 0, len(snapshots))
	for _, e := range snapshots {
		zus, pit := e.ZUS, e.PIT
		c := Closed{
			Month: e.Period, Version: e.Version, InputCommit: e.InputCommit, InputsHash: e.InputsHash,
			Register: e.Register, VATRows: e.VAT.Rows, ZUS: &zus, PIT: &pit,
			ImportRows: e.VAT.ImportRows, PurchaseRows: e.VAT.PurchaseRows,
			P39: e.VAT.P39, P54: e.VAT.P54, CarriedOut: e.VAT.CarriedOut(), LedgerOnly: e.VAT.LedgerOnly(),
			VATUE: e.VATUE.Services, Exempt: e.VAT.Exempt, VATDue: e.VAT.VATDue, VAT9M: e.VAT9M,
		}
		if e.VAT.Quarter != nil {
			c.Quarter, c.Declared = true, JPKV7MModelOf(e.Period, e.VAT, nil).Declaration
		}
		out = append(out, c)
	}
	return out
}

// ErrCannotClose means a month cannot close: it has blockers, which the
// error lists, or it has not ended yet
var ErrCannotClose = i18n.NewError("cannot close")

// nonBlockingKinds are notes, not problems: they never block a close and stay
// out of the snapshot
var nonBlockingKinds = map[string]bool{KindFXSetByUserDiffers: true, KindCashMarker: true, KindExchangeRateNote: true, KindVATInCurrencyNote: true,
	KindVATDeductionLost: true, KindVATRegistrationDiffers: true, KindVATStatusGTU12: true, KindVATReturnArt91: true, KindVAT9MByHand: true}

// IsNote reports a problem kind that is a note: it never blocks, never
// stops a filing, and is not counted among the books' problems
func IsNote(kind string) bool { return nonBlockingKinds[kind] }

// blocking is list without its notes
func blocking(list []Problem) []Problem {
	var out []Problem
	for _, p := range list {
		if !nonBlockingKinds[p.Kind] {
			out = append(out, p)
		}
	}
	return out
}

// Close returns the snapshot for closing month m, or every reason it cannot be
// closed yet. The caller fills InputCommit and writes it.
func (l *Ledger) Close(m Month) (PeriodExport, error) {
	if len(l.Open) == 0 || l.Open[0] != m {
		first := "none"
		if len(l.Open) > 0 {
			first = l.Open[0].String()
		}
		return PeriodExport{}, i18n.Errorf("%w %s: months close in order, the first open month is %s", ErrCannotClose, m, first)
	}

	e := l.Export(m)
	kept := e.Problems[:0:0]
	for _, p := range e.Problems {
		if !nonBlockingKinds[p.Kind] {
			kept = append(kept, p)
		}
	}
	e.Problems = kept
	var blockers []string
	for _, p := range e.Problems {
		blockers = append(blockers, ProblemText(p))
	}
	blockers = append(blockers, l.ksefBlockers(e, m)...)
	if len(blockers) > 0 {
		return PeriodExport{}, i18n.Errorf("%w %s:\n  %s", ErrCannotClose, m, strings.Join(blockers, "\n  "))
	}

	e.Status = StatusClosed
	e.Version = 1
	return e, nil
}

// Amend returns the next version of closed month m: its register gains the
// correction lines decided with target original, and its PIT, VAT and VAT-UE
// figures are recomputed. Every difference for m needs a decision.
func (l *Ledger) Amend(m Month, reason string) (PeriodExport, error) {
	if strings.TrimSpace(reason) == "" {
		return PeriodExport{}, i18n.Errorf("an amend needs a reason")
	}
	var closed *Closed
	for i := range l.Closed {
		if l.Closed[i].Month == m {
			closed = &l.Closed[i]
		}
	}
	if closed == nil {
		return PeriodExport{}, i18n.Errorf("%s is not closed", m)
	}

	var undecided []string
	changed := false
	for _, d := range l.diffs {
		if d.Period != m {
			continue
		}
		changed = true
		if d.Decision == nil {
			undecided = append(undecided, d.Invoice)
		}
	}
	if l.closedZUSChanged(*closed) {
		changed = true
	}
	if _, ok := l.closedPPEDeductionsChanged(*closed); ok {
		changed = true
	}
	if _, ok := l.closedPPECarryChanged(*closed); ok {
		changed = true
	}
	purchaseKorekty := l.purchaseKorekty(m, reason)
	kindKorekty := l.kindKorekty(m, reason)
	if len(purchaseKorekty) > 0 || len(kindKorekty) > 0 {
		changed = true
	}
	for _, d := range l.carryDiffs {
		changed = changed || d.Period == m
	}
	for _, d := range l.quarterDiffs {
		changed = changed || d.Period == m
	}
	for _, d := range l.vat9MDiffs {
		changed = changed || d.Period == m
	}
	for _, d := range l.sideDiffs {
		changed = changed || d.Period == m
	}
	if !changed {
		return PeriodExport{}, i18n.Errorf("%s has no changes to amend", m)
	}
	if earlier, ok := l.unresolvedVATBefore(m); ok {
		return PeriodExport{}, i18n.Errorf("%s changed too, and VAT carries from month to month: amend %s first", earlier, earlier)
	}
	if earlier, ok := l.unresolvedPPEBefore(m); ok {
		return PeriodExport{}, i18n.Errorf("%s changed too, and the deductions carry from month to month: amend %s first", earlier, earlier)
	}
	for _, p := range l.Problems {
		if p.Kind == KindVATRefundExceeds && p.Period == m.String() {
			return PeriodExport{}, i18n.Errorf("%s: %s", m, ProblemText(p))
		}
	}
	if len(undecided) > 0 {
		return PeriodExport{}, i18n.Errorf("record a correction decision first for: %s", strings.Join(undecided, ", "))
	}

	amended := *l
	amended.Register = map[int][]RegisterEntry{}
	maxLP := l.lastLP(m.Year())
	for year, entries := range l.Register {
		amended.Register[year] = append([]RegisterEntry(nil), entries...)
		if year == m.Year() {
			for _, e := range entries {
				if e.LP > maxLP {
					maxLP = e.LP
				}
			}
		}
	}
	for _, line := range l.amendLines(m) {
		maxLP++
		line.LP = maxLP
		amended.Register[m.Year()] = append(amended.Register[m.Year()], line)
	}

	e := amended.Export(m)
	if e.PIT.Status == PITUnavailable {
		if r, ok := amended.rateDeficit(m, amended.monthRevenue(m)); ok {
			return PeriodExport{}, i18n.Errorf("%s: the revenue at %s%% would be %s in a year with several ryczałt rates, so its PPE is unavailable; ask your accountant how to book the correction",
				m, r.Rate.Shift(2).String(), r.Amount.StringFixed(2))
		}
	}
	// a DRA the amend does not correct keeps the figures filed: revenue found
	// late in the current-year mode moves only the next DRA and the
	// rozliczenie roczne (zusKorektaNeeded)
	if closed.ZUS != nil && !zusKorektaNeeded(*closed.ZUS, e.ZUS) {
		e.ZUS = keepFiledZUS(*closed.ZUS, e.ZUS)
	}
	if closed.VAT9M != nil && e.VAT9M == nil {
		// a korekta to zero: the snapshot keeps the VAT-9M at zero, so that
		// a VAT-9M filed stays one the snapshot has
		zero := VAT9MFiguresOf(nil).Month()
		zero.Rows, zero.Due = []VAT9MRow{}, m.Next().Day(25)
		e.VAT9M = &zero
	}
	// the amend resolves them
	for _, kind := range []string{KindClosedZUSChanged, KindClosedVATChanged, KindVATStatusSide, KindClosedPPEDeductions, KindClosedPPECarry} {
		e.Problems = withoutKind(e.Problems, kind)
	}
	e.Problems = blocking(e.Problems)
	e.Status = StatusClosed
	e.Version = closed.Version + 1
	e.AmendReason = reason
	for _, k := range l.korekty() {
		if k.Period == m {
			e.KorektaNeeded = append(e.KorektaNeeded, k.Korekta)
		}
	}
	e.KorektaNeeded = append(e.KorektaNeeded, purchaseKorekty...)
	e.KorektaNeeded = append(e.KorektaNeeded, kindKorekty...)
	if k, ok := l.carryKorekta(m, *closed, e.VAT.P62, reason); ok {
		e.KorektaNeeded = append(e.KorektaNeeded, k)
	}
	if k, ok := l.quarterKorekta(m, reason); ok {
		e.KorektaNeeded = append(e.KorektaNeeded, k)
	}
	if k, ok := l.sideKorekta(m, e.VAT, reason); ok {
		e.KorektaNeeded = append(e.KorektaNeeded, k)
	}
	if k, ok := l.vat9MKorekta(m, reason); ok {
		e.KorektaNeeded = append(e.KorektaNeeded, k)
	}
	return e, nil
}

// ksefBlockers lists the sales of month m's export whose revenue or VAT falls
// in m and that need a KSeF number they do not have
func (l *Ledger) ksefBlockers(e PeriodExport, m Month) []string {
	var out []string
	for _, s := range e.Sales {
		if (s.RevenueDate().Month() == m || s.hasVATIn(m)) && s.KSeFNumber == "" && l.requiresKSeF(s) {
			out = append(out, l.ksefBlocker(s))
		}
	}
	return out
}

// ksefBlocker is the close blocker of a sale that needs a KSeF number
func (l *Ledger) ksefBlocker(s Sale) string {
	from, _ := l.KSeFFrom()
	return i18n.Sprintf("invoice %s has no KSeF number; invoices issued from %s on need one (aga books set-ksef)", s.Invoice.Number, from)
}
