package books

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/shopspring/decimal"
)

// Step is one thing to do next in the books, with what aga found and an
// example of how to do it
type Step struct {
	Title string
	// Why lists what aga found that calls for the step
	Why []string
	// File is an example input to write, if the step needs one
	File *ExampleFile
	// Commands are example commands, in order
	Commands []string
	// Ways are alternatives, each with its own commands, after the step's own
	Ways []Way
}

// Way is one way through a step, such as issuing an invoice through aga or
// importing one issued elsewhere
type Way struct {
	Title string
	// File is an example input to write, if the way needs one
	File *ExampleFile
	// Commands are example commands, in order
	Commands []string
}

// ExampleFile is an input file to write, with example content
type ExampleFile struct {
	Path    string
	Note    string
	Content string
}

// problem kinds that have a step of their own
var steppedKinds = map[string]bool{
	KindMissingParams: true, KindMissingZUSStatus: true, KindFXMissing: true, KindMissingHealthMode: true, KindMissingHealthDeclared: true,
	KindZUSUnderpaid: true, KindFXNotStored: true, KindFXStale: true,
	// the close step of its month says it
	KindCashMarker: true, KindExchangeRateNote: true, KindVATInCurrencyNote: true,
	KindVATDeductionLost: true, KindVATStatusGTU12: true, KindVATReturnArt91: true, KindVAT9MByHand: true,
}

// NextOptions is what NextSteps needs to know from outside the books
type NextOptions struct {
	// Issuing is true when aga issues the invoices: the books have an
	// invoice profile, and aga next suggests each client's invoice itself
	Issuing bool
	// HashCommand prints the SHA-256 of invoice.pdf in the user's shell, for
	// the example invoice.json; empty is shasum
	HashCommand string
	// ReadOnly is KSeF access that only reads: another program issues the
	// invoices, and aga next offers to fetch them, never to issue one
	ReadOnly bool
	// CloseNotes are what the close step of a month adds, from outside the
	// books: a skipped sale the books cannot hold, which its figures miss
	CloseNotes map[Month][]string
}

// NextSteps suggests what to do next, most urgent first: fix broken inputs,
// complete the setup (parameters, ZUS status), import invoices and what they
// need (rates, KSeF numbers, payments), then file and close the first open
// month once it has ended
func (l *Ledger) NextSteps(today Date, o NextOptions) []Step {
	probs := l.allProblems(today)
	var steps []Step

	if s, ok := fixInputsStep(probs, l.Settings != nil && l.Settings.JPK != nil, l.closedKorektyOf(probs)); ok {
		steps = append(steps, s)
	}
	params, waiting := l.paramsSteps(probs, today)
	steps = append(steps, params...)
	if s, ok := l.zusStatusStep(probs, today); ok {
		steps = append(steps, s)
	}
	steps = append(steps, l.healthModeSteps(probs, today)...)
	if len(l.Sales) == 0 && !o.Issuing {
		steps = append(steps, l.importStep(today, o.HashCommand, o.ReadOnly))
	}
	why := messagesOf(probs, KindFXMissing)
	why = append(why, messagesOf(probs, KindFXNotStored)...)
	why = append(why, messagesOf(probs, KindFXStale)...)
	if len(why) > 0 {
		steps = append(steps, Step{Title: i18n.T("Fetch the NBP exchange rates"), Why: why, Commands: []string{"aga books fx-fetch"}})
	}
	if s, ok := l.ksefStep(); ok {
		steps = append(steps, s)
	}
	if s, ok := l.paymentsStep(today); ok {
		steps = append(steps, s)
	}
	if s, ok := l.buyerStatusStep(today); ok {
		steps = append(steps, s)
	}
	if s, ok := l.surplusStep(); ok {
		steps = append(steps, s)
	}
	if s, ok := l.korektaStep(); ok {
		steps = append(steps, s)
	}
	covered := map[string]bool{}
	for _, st := range slices.Concat(steps, waiting) {
		for _, why := range st.Why {
			covered[why] = true
		}
	}
	// a missing health mode or health-declared figure and a missing KSeF
	// number have their own steps, which word them differently
	for _, p := range probs {
		if p.Kind == KindMissingHealthMode || p.Kind == KindMissingHealthDeclared {
			covered[MessageText(p)] = true
		}
	}
	for _, s := range l.Sales {
		if s.KSeFNumber == "" && l.requiresKSeF(s) {
			covered[l.ksefBlocker(s)] = true
		}
	}
	steps = append(steps, l.pendingHolidaySteps(today)...)
	if s, ok := l.preStartZUSStep(covered); ok {
		steps = append(steps, s)
	}
	// the April DRA settling the year before needs it, so it comes before the
	// months to file
	if s, ok := l.healthDeclaredStep(probs); ok {
		steps = append(steps, s)
	}
	steps = append(steps, l.monthSteps(today, covered, o)...)
	if s, ok := l.smallPlusStep(today); ok {
		steps = append(steps, s)
	}
	steps = append(steps, waiting...)
	steps = append(steps, l.jpkSteps(today)...)
	return steps
}

// jpkSteps ask, for each year from JPK_EWP(4) on whose months are all closed,
// to send its JPK_EWP by the PIT-28 deadline, or to send a correction when
// its register changed after the file was written
func (l *Ledger) jpkSteps(today Date) []Step {
	years := map[int]bool{}
	for _, c := range l.Closed {
		years[c.Month.Year()] = true
	}
	var sorted []int
	for y := range years {
		sorted = append(sorted, y)
	}
	sort.Ints(sorted)

	notFinal := i18n.T("not final: MF gives no official instructions for the rows; check the file before filing")
	var steps []Step
	for _, y := range sorted {
		if l.JPKYearReady(y) != nil {
			continue // the month steps or the fixes lead
		}
		if filed, ok := l.JPKFiled[y]; ok {
			changes, err := l.EWPChanges(y)
			if err == nil && len(changes) == 0 {
				continue
			}
			last, _ := JPKEWPPaths(y, filed.Record.Version)
			next, _ := JPKEWPPaths(y, filed.Record.Version+1)
			s := Step{Title: i18n.Sprintf("Send a JPK_EWP correction for %d", y),
				Commands: []string{fmt.Sprintf("aga books jpk-ewp %d --validate   # %s", y, i18n.Sprintf("writes %s as a korekta", path.Base(next)))}}
			if err != nil {
				s.Why = []string{i18n.Sprintf("%v", err)}
			}
			for _, c := range changes {
				s.Why = append(s.Why, i18n.Sprintf("%s changed after %s (v%d) was written", c, last, filed.Record.Version))
			}
			steps = append(steps, s)
			continue
		}

		due := NewDate(y+1, time.April, 30)
		s := Step{Title: i18n.Sprintf("Send the %d JPK_EWP by %s", y, due)}
		if today.After(due) {
			s.Title = i18n.Sprintf("Send the %d JPK_EWP (due %s, late)", y, due)
		}
		s.Why = []string{i18n.Sprintf("every month of %d is closed; the annual register goes to the tax office with PIT-28", y), notFinal}
		if err := l.Settings.JPK.Check(true); err != nil {
			s.Why = append(s.Why, i18n.Sprintf("%v", err), i18n.T("add them to the jpk block of settings.json, then commit them with books replay"))
			s.Commands = append(s.Commands, `aga books replay --reason "jpk taxpayer data"`)
		} else if _, _, err := l.EWPRowsOf(y); err != nil {
			s.Why = append(s.Why, i18n.Sprintf("%v", err))
		}
		s.Commands = append(s.Commands,
			fmt.Sprintf("aga books jpk-ewp %d --check --output JPK_EWP_%d.xml   # %s", y, y, i18n.T("look at it first")),
			fmt.Sprintf("aga books jpk-ewp %d --validate   # %s", y, i18n.T("when you send it")))
		steps = append(steps, s)
	}
	return steps
}

// zusStep asks to pay month m's DRA when nothing is recorded for it, or the
// rest when a recorded payment falls short; the shortfall's message goes to
// covered, so the close step does not repeat it
func (l *Ledger) zusStep(m Month, covered map[string]bool) (Step, bool) {
	z, probs := l.ExpectedZUS(m)
	typed := func(date string, p ZUSPaid) string {
		return fmt.Sprintf("aga books zus-paid --date %s --for %s --social %s --labour-fund %s --health %s   # %s",
			date, m, p.Social.StringFixed(2), p.LabourFund.StringFixed(2), p.Health.StringFixed(2), i18n.T("if you paid other amounts"))
	}
	asExpected := func(date string) string {
		return fmt.Sprintf("aga books zus-paid --date %s --for %s --as-expected", date, m)
	}
	// the date is the day you paid, never the deadline: PPE deducts ZUS in the
	// month paid and the health bracket counts it in the year paid, so a late
	// payment recorded on the due date would land in the wrong month
	date := i18n.T("YYYY-MM-DD")

	nothing := z.Paid.Social.IsZero() && z.Paid.LabourFund.IsZero() && z.Paid.Health.IsZero()
	if nothing && z.Expected.Health.IsPositive() {
		health := z.Expected.Health.StringFixed(2)
		if due := z.HealthDue(); due.GreaterThan(z.Expected.Health.Decimal) {
			health = i18n.Sprintf("%s + rozliczenie roczne %s", health, NewMoney(due.Sub(z.Expected.Health.Decimal)).StringFixed(2))
		}
		s := Step{
			Title: i18n.Sprintf("Pay ZUS for %s and record it", m),
			Why: []string{i18n.Sprintf("expected DRA for %s (due %s): social contributions %s, Fundusz Pracy %s, health contribution %s",
				m, z.Due, z.Expected.SocialTotal.StringFixed(2), z.Expected.LabourFund.StringFixed(2), health)},
		}
		if z.Holiday != nil {
			s.Why = append(s.Why, i18n.T("wakacje składkowe: only the health contribution and what is not exempt are due"))
		}
		if rest, _, err := l.ZUSRest(m); err == nil {
			s.Commands = []string{asExpected(date), typed(date, rest)}
		}
		return s, len(s.Commands) > 0
	}

	under := l.zusPaymentProblems(m, z, probs)
	if len(under) == 0 {
		return Step{}, false
	}
	rest, _, err := l.ZUSRest(m)
	if err != nil {
		return Step{}, false
	}
	why := MessageText(under[0])
	covered[why] = true
	s := Step{
		Title:    i18n.Sprintf("Pay the rest of ZUS for %s and record it", m),
		Why:      []string{why},
		Commands: []string{asExpected(date), typed(date, rest)},
	}
	if over := l.ZUSOverpaidMonths(m); len(over) > 0 {
		names := make([]string, len(over))
		for i, o := range over {
			names[i] = o.String()
		}
		s.Why = append(s.Why, i18n.Sprintf("if ZUS settled part of it from the overpayment of %s, record that part: aga books zus-paid --date YYYY-MM-DD --for %s --credit --social ... --labour-fund ... --health ...",
			strings.Join(names, ", "), m))
	}
	return s, true
}

// preStartZUSStep asks to pay the DRA of the month before the books when a
// status is in force there: it is paid in the books' first month and lowers
// its PPE, so only until that month is closed. Without a status there, it
// asks for the payment as made (preStartPaymentStep)
func (l *Ledger) preStartZUSStep(covered map[string]bool) (Step, bool) {
	pre, ok := l.PreStartMonth()
	if !ok || l.Opening == nil || l.IsClosed(l.Opening.Start) {
		return Step{}, false
	}
	if _, inForce := l.ZUSStatusFor(pre); !inForce {
		return l.preStartPaymentStep(pre)
	}
	s, ok := l.zusStep(pre, covered)
	if ok && l.writesZUSDRA(pre) {
		// the month before the books is never closed: its file is recorded
		// as filed by hand
		switch cur, written := l.ZUSDRACurrent(pre); {
		case !written:
			s.Commands = append(s.Commands, fmt.Sprintf("aga books zus-dra %s --validate   # %s", pre, i18n.T("the DRA to import in ePłatnik")))
		case !cur.IsFiled():
			s.Commands = append(s.Commands, fmt.Sprintf("aga books zus-dra %s --filed      # %s", pre, i18n.T("after filing it")))
		}
	}
	return s, ok
}

// preStartPaymentStep asks, when no ZUS status is recorded for month pre
// before the books, to record its payment if it was made in the books'
// first month, where it lowers PPE; aga cannot compute that DRA, so the
// amounts are the payment's. Nothing for a business known to have started
// after pre, nor once any payment for pre is recorded
func (l *Ledger) preStartPaymentStep(pre Month) (Step, bool) {
	if l.startedAfterMonth(pre) {
		return Step{}, false
	}
	for _, z := range l.ZUS {
		if z.ForMonth == pre {
			return Step{}, false
		}
	}
	start := l.Opening.Start
	date, amount := i18n.T("YYYY-MM-DD"), i18n.T("<amount>")
	return Step{
		Title: i18n.Sprintf("If you paid ZUS for %s in %s, record the payment", pre, start),
		Why: []string{
			i18n.Sprintf("ZUS paid in %s lowers that month's PPE: the social contributions in full, the health contribution by half", start),
			i18n.Sprintf("aga does not compute the DRA for %s, as no ZUS status is recorded for it: give the date and amounts of your payment, split as on the DRA your earlier bookkeeping filed", pre),
		},
		Commands: []string{fmt.Sprintf("aga books zus-paid --date %s --for %s --social %s --labour-fund %s --health %s", date, pre, amount, amount, amount)},
	}, true
}

// startedAfterMonth reports a business known to have started after month m:
// by a ZUS status record's business start, or by the exempt VAT record of the
// books' first year
func (l *Ledger) startedAfterMonth(m Month) bool {
	if l.startedAfter(m.LastDay()) != nil {
		return true
	}
	if l.Opening != nil {
		if b := l.BusinessStartIn(l.Opening.Start.Year()); b != nil && m.Before(b.Month()) {
			return true
		}
	}
	return false
}

// allProblems are the ledger's problems plus the per-month ones of every
// open month and of the current month, without duplicates
func (l *Ledger) allProblems(today Date) []Problem {
	all := append([]Problem(nil), l.Problems...)
	months := append([]Month(nil), l.Open...)
	if cur := today.Month(); l.inBooks(cur) && !l.IsClosed(cur) {
		months = append(months, cur)
	}
	// the DRA of the month before the books is filed and paid in the books'
	// first month, so it needs its parameters and health mode when a status
	// is in force there
	if pre, ok := l.PreStartMonth(); ok {
		if _, inForce := l.ZUSStatusFor(pre); inForce {
			months = append(months, pre)
		}
	}
	// a status that ran out is a problem of the open months, which end at the
	// latest month an input refers to: the current month asks for the next
	// status at once
	if cur := today.Month(); l.inBooks(cur) && !l.IsClosed(cur) {
		states := l.zusStates()
		if i := stateIndex(states, cur); i >= 0 {
			if p, out := runOutProblem(states, i, cur); out {
				all = append(all, p)
			}
		}
	}
	for _, m := range months {
		z, zus := l.ExpectedZUS(m)
		all = append(all, zus...)
		all = append(all, l.zusPaymentProblems(m, z, zus)...)
	}
	return sortProblems(all)
}

// messagesOf lists the problems of kind, once per message (the same missing
// parameters are reported for every month)
func messagesOf(probs []Problem, kind string) []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range probs {
		if p.Kind == kind && !seen[p.Message] {
			seen[p.Message] = true
			out = append(out, problemLine(p))
		}
	}
	return out
}

// problemLine is a problem as a step shows it: the message, and the subject
// when it says more than the month
func problemLine(p Problem) string {
	if strings.HasPrefix(p.Subject, "ZUS ") && p.Period != "" && p.Subject == "ZUS "+p.Period {
		return MessageText(p)
	}
	return ProblemText(p)
}

// closedKorekty are the commands the fix step gives for the korekty of the
// closed months its problems name
type closedKorekty struct {
	// jpk is the structure of the JPK korekty: JPK_V7K when any month that
	// needs one is filed quarterly; empty when no change needs a JPK korekta
	// (a VAT-9M's, the first JPK_V7M of a month that changed sides)
	jpk string
	// dra are the DRA korekty; month are the files of a month of its own (a
	// VAT-9M, the first JPK_V7M after a change of side), then its amend
	dra, month []string
	// overpaid are the overpayments of the holiday months among them
	overpaid []string
}

// closedKorektyOf works out the commands of the korekty the problems need
func (l *Ledger) closedKorektyOf(probs []Problem) closedKorekty {
	k := closedKorekty{dra: l.zusDRAKorekty(probs)}
	for _, m := range closedZUSMonths(probs) {
		if o, ok := l.HolidayOverpaid(m); ok {
			k.overpaid = append(k.overpaid, o.Line())
		}
	}
	side, vat9M := map[Month]sideDifference{}, map[Month]vat9MDifference{}
	for _, d := range l.sideDiffs {
		side[d.Period] = d
	}
	for _, d := range l.vat9MDiffs {
		vat9M[d.Period] = d
	}
	seen := map[Month]bool{}
	for _, p := range probs {
		m, err := ParseMonth(p.KorektaOf)
		if err != nil || p.Kind != KindClosedVATChanged && p.Kind != KindVATStatusSide {
			continue
		}
		d, sided := side[m]
		v, changed := vat9M[m]
		if !sided && !changed {
			if k.jpk != StructureV7K {
				k.jpk = l.JPKStructure(m)
			}
			continue
		}
		if seen[m] {
			continue
		}
		seen[m] = true
		writes := l.Settings != nil && l.Settings.JPK != nil
		switch {
		case sided && !d.ToActive:
			k.month = append(k.month, fmt.Sprintf(`aga books period amend %s --reason "%s"`, m, i18n.T("korekta filed by hand")))
		case sided:
			structure := l.JPKStructure(m)
			if writes {
				k.month = append(k.month, l.firstJPKCommand(m))
				if d.VAT9M && !m.Before(VAT9MStart) {
					k.month = append(k.month, fmt.Sprintf("aga books vat-9m %s --validate    # %s", m, i18n.T("the VAT-9M korekta to zero")))
				}
			}
			k.month = append(k.month, fmt.Sprintf(`aga books period amend %s --reason "%s"`, m, i18n.Sprintf("first %s filed", JPKForm(structure))))
		default:
			what := i18n.T("the VAT-9M to file")
			if v.FiledAny {
				what = i18n.T("the VAT-9M korekta to file")
			}
			if writes && !m.Before(VAT9MStart) {
				k.month = append(k.month, fmt.Sprintf("aga books vat-9m %s --validate    # %s", m, what))
			}
			k.month = append(k.month, fmt.Sprintf(`aga books period amend %s --reason "%s"`, m, i18n.T("VAT-9M filed")))
		}
	}
	return k
}

// firstJPKCommand writes the first JPK file of closed month m, closed exempt
// all month; the commands are literal, so aga next can explain their
// arguments
func (l *Ledger) firstJPKCommand(m Month) string {
	if l.JPKStructure(m) == StructureV7K {
		return fmt.Sprintf("aga books jpk-v7k %s --validate   # %s", m, i18n.Sprintf("the first %s of %s", "JPK_V7K", m))
	}
	return fmt.Sprintf("aga books jpk-v7m %s --validate   # %s", m, i18n.Sprintf("the first %s of %s", "JPK_V7M", m))
}

// closedZUSAmends are the amends of the closed months whose DRA or PPE needs
// a korekta, each with its month: earliest first, as the deductions carry
// from month to month, and one for a month that needs both
func closedZUSAmends(probs []Problem) []string {
	dra, ppe := map[Month]bool{}, map[Month]bool{}
	var months []Month
	for _, m := range closedZUSMonths(probs) {
		dra[m] = true
		months = append(months, m)
	}
	for _, p := range probs {
		if p.Kind != KindClosedPPEDeductions && p.Kind != KindClosedPPECarry {
			continue
		}
		m, err := ParseMonth(p.KorektaOf)
		if err != nil || ppe[m] {
			continue
		}
		ppe[m] = true
		if !dra[m] {
			months = append(months, m)
		}
	}
	slices.SortFunc(months, Month.Compare)
	var out []string
	for _, m := range months {
		reason := i18n.T("DRA korekta filed")
		switch {
		case dra[m] && ppe[m]:
			reason = i18n.T("DRA korekta and korekta of PPE filed")
		case ppe[m]:
			reason = i18n.T("korekta of PPE filed")
		}
		out = append(out, fmt.Sprintf(`aga books period amend %s --reason "%s"`, m, reason))
	}
	return out
}

// fixInputsStep collects the problems no other step deals with; k are the
// commands of the korekty of closed months they need
func fixInputsStep(probs []Problem, writesJPK bool, k closedKorekty) (Step, bool) {
	s := Step{Title: i18n.T("Fix the problems in the books")}
	kinds := map[string]bool{}
	seen := map[string]bool{}
	for _, p := range probs {
		if !steppedKinds[p.Kind] && !seen[p.String()] {
			seen[p.String()] = true
			s.Why = append(s.Why, ProblemText(p))
			kinds[p.Kind] = true
		}
	}
	if len(s.Why) == 0 {
		return s, false
	}
	if kinds[KindUnresolvedCorrection] {
		s.Commands = append(s.Commands, fmt.Sprintf(`aga books correct %s --period %s --target original --reason "%s"`,
			i18n.T("<invoice>"), i18n.T("YYYY-MM"), i18n.T("<why it changed>")))
	}
	if kinds[KindClosedZUSChanged] {
		s.Why = append(s.Why, k.overpaid...)
		s.Commands = append(s.Commands, k.dra...)
	}
	if kinds[KindClosedZUSChanged] || kinds[KindClosedPPEDeductions] || kinds[KindClosedPPECarry] {
		s.Commands = append(s.Commands, closedZUSAmends(probs)...)
	}
	if kinds[KindClosedVATChanged] && k.jpk != "" {
		// the commands are literal, so aga next can explain their arguments
		switch {
		case writesJPK && k.jpk == StructureV7K:
			s.Commands = append(s.Commands, fmt.Sprintf("aga books jpk-v7k %s --validate   # %s", i18n.T("YYYY-MM"), i18n.T("the JPK_V7K korekta to file")))
		case writesJPK:
			s.Commands = append(s.Commands, fmt.Sprintf("aga books jpk-v7m %s --validate   # %s", i18n.T("YYYY-MM"), i18n.T("the JPK_V7M korekta to file")))
		}
		filed := i18n.T("JPK_V7M korekta filed")
		if k.jpk == StructureV7K {
			filed = i18n.T("JPK_V7K korekta filed")
		}
		s.Commands = append(s.Commands, fmt.Sprintf(`aga books period amend %s --reason "%s"`, i18n.T("YYYY-MM"), filed))
	}
	s.Commands = append(s.Commands, k.month...)
	if kinds[KindInvalidZUSTransition] || kinds[KindZUSStatus] {
		s.Commands = append(s.Commands, "aga books zus-check")
	}
	notes := true
	for k := range kinds {
		notes = notes && nonBlockingKinds[k]
	}
	if !notes {
		s.Commands = append(s.Commands, fmt.Sprintf(`aga books replay --reason "%s"   # %s`, i18n.T("<what you fixed>"), i18n.T("after editing files under inputs/")))
	}
	return s, true
}

// paramsSteps asks for the yearly parameters of each year the books need but
// lack: the years of problems and the current year
//
// waiting are the steps that come after the months to file: in January the
// year's last figure is not out yet, December does not need it, and its own
// DRA is due in February
func (l *Ledger) paramsSteps(probs []Problem, today Date) (steps, waiting []Step) {
	years := map[int]bool{}
	for _, p := range probs {
		if p.Kind != KindMissingParams {
			continue
		}
		if y := problemYear(p); y > 0 {
			years[y] = true
		}
	}
	if y := today.Time().Year(); l.Opening == nil || l.Opening.Start.Year() <= y {
		if _, ok := l.Params[y]; !ok {
			years[y] = true
		}
	}

	var sorted []int
	for y := range years {
		sorted = append(sorted, y)
	}
	sort.Ints(sorted)
	for _, y := range sorted {
		s := Step{Title: i18n.Sprintf("Add the %d ZUS parameters", y)}
		_, exists := l.Params[y]
		if exists {
			s.Title = i18n.Sprintf("Complete the %d ZUS parameters", y)
		}
		for _, p := range probs {
			if p.Kind == KindMissingParams && problemYear(p) == y {
				s.Why = append(s.Why, problemLine(p))
			}
		}
		s.Why = unique(s.Why)
		if len(s.Why) == 0 {
			s.Why = []string{i18n.Sprintf("no parameters for %d: expected ZUS DRA cannot be computed", y)}
		}
		s.Why, s.Commands = paramsCommand(y, s.Why, exists)
		if _, shipped := ShippedWages(y); shipped || exists || y != today.Time().Year() {
			steps = append(steps, s)
			continue
		}
		january := NewMonth(y, time.January)
		early := today.Month() == january
		if early {
			s.Why = append(s.Why, i18n.T("the Q4 average wage comes in the Prezes GUS notice after 20 January: wait for it, do not enter an estimate"))
		}
		if due := january.Next().Day(20); l.inBooks(january) && !today.After(due) {
			s.Why = append(s.Why, i18n.Sprintf("the figures are first needed for the DRA for %s, due %s", january, due))
		}
		if early {
			waiting = append(waiting, s)
		} else {
			steps = append(steps, s)
		}
	}
	return steps, waiting
}

// problemYear is the year a missing_params problem is about: the year of its
// month (the month's own params, or a small_plus record's year)
func problemYear(p Problem) int {
	m, err := ParseMonth(p.Period)
	if err != nil {
		return 0
	}
	return m.Year()
}

// paramsCommand is how to get year's parameters: books params, with the three
// wages when aga has none for the year; a file that exists only needs
// completing by hand, and so does a year before the statutory figures
func paramsCommand(year int, why []string, exists bool) ([]string, []string) {
	replay := fmt.Sprintf(`aga books replay --reason %q`, i18n.Sprintf("%d parameters", year))
	if _, shipped := ShippedWages(year); shipped && !exists {
		return why, []string{fmt.Sprintf("aga books params %d", year)}
	}
	switch {
	case exists:
		return why, []string{replay}
	case year < FirstParamsYear():
		return append(why, i18n.Sprintf("aga knows the ZUS figures from %d on: write %s yourself", FirstParamsYear(), ParamsPath(year))), []string{replay}
	case year < ShippedWagesYears()[0]:
		why = append(why, i18n.Sprintf("aga ships figures from %d on: give the three wages of %d", ShippedWagesYears()[0], year))
	default:
		why = append(why, i18n.Sprintf("aga has no figures for %d yet: update aga, or give the three wages", year))
	}
	amount := i18n.T("<amount>")
	return why, []string{fmt.Sprintf("aga books params %d --minimum-wage %s --forecast-average-wage %s --q4-average-wage %s", year, amount, amount, amount)}
}

// zusStatusStep asks for a ZUS status when none is in force or one ran out,
// from the first month without one; a record that lacks its figures is
// completed by hand, as a second record of its month is refused
func (l *Ledger) zusStatusStep(probs []Problem, today Date) (Step, bool) {
	s := Step{Title: i18n.T("Record your ZUS status"), Why: messagesOf(probs, KindMissingZUSStatus)}
	var from Month
	var recorded []Month
	for _, p := range probs {
		if p.Kind != KindMissingZUSStatus {
			continue
		}
		m, err := ParseMonth(p.Period)
		switch {
		case err != nil:
		case l.hasZUSRecord(m):
			if !slices.Contains(recorded, m) {
				recorded = append(recorded, m)
			}
		case from.IsZero() || m.Before(from):
			from = m
		}
	}
	if len(s.Why) == 0 && l.Settings != nil {
		m := today.Month()
		if l.Opening != nil && m.Before(l.Opening.Start) {
			m = l.Opening.Start
		}
		if _, ok := l.ZUSStatusFor(m); !ok {
			from = m
			s.Why = []string{i18n.Sprintf("no ZUS status in force in %s", m)}
		}
	}
	if len(s.Why) == 0 {
		return Step{}, false
	}

	if !from.IsZero() {
		from = l.firstRunOut(from)
		before, had := l.ZUSStatusFor(from)
		if !had || before.Type == ZUSStartRelief {
			s.Why = append(s.Why, i18n.T("add --sickness if you pay voluntary sickness insurance (chorobowe)"))
		}
		s.Commands = l.zusStatusCommands(from)
	}
	for _, m := range recorded {
		s.Why = append(s.Why, i18n.Sprintf("the ZUS status from %s is recorded already: correct it in %s", m, ZUSStatusPath(m)))
	}
	if len(recorded) > 0 {
		s.Commands = append(s.Commands, fmt.Sprintf(`aga books replay --reason "%s"   # %s`, i18n.T("<what you fixed>"), i18n.T("after editing files under inputs/")))
	}
	return s, true
}

// zusStatusCommands check and record a ZUS status from m: one command for
// each type books zus-status would accept, with the sickness insurance of the
// status before
func (l *Ledger) zusStatusCommands(m Month) []string {
	before, had := l.ZUSStatusFor(m)
	cmds := []string{fmt.Sprintf("aga books zus-check --from %s   # %s", m, i18n.T("which statuses can be recorded, and from when"))}
	for _, t := range ZUSTypes {
		if l.zusTypeAllowed(t, m) != nil {
			continue
		}
		c := fmt.Sprintf("aga books zus-status --from %s --type %s", m, strings.ReplaceAll(t, "_", "-"))
		if t == ZUSStartRelief {
			c += " --business-start " + i18n.T("YYYY-MM-DD")
		}
		if t == ZUSSmallPlus && !l.incomeYearCovered(m.Year()-1) {
			c += " --revenue " + i18n.T("<amount>") + " --days " + i18n.T("<days>")
		}
		if had && before.Sickness && t != ZUSStartRelief {
			c += " --sickness"
		}
		if t == ZUSPreferential && !had {
			c += "   # " + i18n.Sprintf("with --preferential-since if it began before %s", m)
		}
		cmds = append(cmds, c)
	}
	return cmds
}

// smallPlusStep tells a payer on pełny ZUS, in january, that Mały ZUS Plus can
// start only now. The books must show that they qualify: the revenue of the
// whole year before, within the limit; books that cannot tell stay silent. It
// is the user's choice, made in ZUS first, so the check comes before the
// command that records it
func (l *Ledger) smallPlusStep(today Date) (Step, bool) {
	m := today.Month()
	year := m.Year() - 1
	state, ok := l.ZUSStatusFor(m)
	if !ok || state.Type != ZUSFull || m != NewMonth(m.Year(), time.January) || !l.inBooks(m) || l.IsClosed(m) ||
		!l.incomeYearCovered(year) || l.openingRevenueUnknown(year) || l.zusTypeAllowed(ZUSSmallPlus, m) != nil || !l.smallPlusYearLeft(m) {
		return Step{}, false
	}
	revenue, limit := l.smallPlusRevenue(year), l.smallPlusLimitOf(m.Year())
	if !revenue.IsPositive() || limit == nil {
		return Step{}, false
	}
	sickness := ""
	if state.Sickness {
		sickness = " --sickness"
	}
	return Step{
		Title: i18n.Sprintf("If you want Mały ZUS Plus in %d, register for it in ZUS by %s", m.Year(), m.LastDay()),
		Why: []string{
			i18n.T("after pełny ZUS it can start only in January; it lowers the social contributions, not the health contribution"),
			i18n.Sprintf("the %d revenue in the books, %s, is within its limit, %s", year, revenue.StringFixed(2), smallPlusLimit(limit.Decimal, year, l.businessDays(year)).StringFixed(2)),
			i18n.T("you register in eZUS yourself: ZWUA with your present insurance code, then ZUA with one starting 05 90 or 05 92"),
			i18n.T("the books cannot show the other conditions: the business does not do for an employer of this or last year what you did there as an employee, you have no other business such as a spółka jawna, and had Mały ZUS Plus for at most 36 of the last 60 months"),
		},
		Commands: []string{
			fmt.Sprintf("aga books zus-check --from %s --type small-plus   # %s", m, i18n.T("records nothing")),
			fmt.Sprintf("aga books zus-status --from %s --type small-plus%s   # %s", m, sickness, i18n.T("only once ZUS has your registration")),
		},
	}, true
}

// ImportCommands import an invoice issued elsewhere from invoice.json and
// fetch the NBP rate it needs
func ImportCommands() []string {
	return []string{
		fmt.Sprintf("aga books import %s --ksef-number %s --yes", i18n.T("<invoice.json>"), i18n.T("<KSeF number>")),
		fmt.Sprintf("aga books fx-fetch   # %s", i18n.T("the NBP rate the invoice needs")),
	}
}

// importStep shows the two ways to the first invoice: issue it through aga,
// or import one issued elsewhere, its PDF hashed with hash; with KSeF access
// that only reads, fetching it from KSeF in place of issuing it
func (l *Ledger) importStep(today Date, hash string, readOnly bool) Step {
	if hash == "" {
		hash = "shasum -a 256 " + i18n.T("<invoice.pdf>")
	}
	nip := "<your NIP>"
	if l.Settings != nil {
		nip = l.Settings.TaxpayerNIP
	}
	m := today.Month().Prev()
	if l.Opening != nil && m.Before(l.Opening.Start) {
		m = l.Opening.Start
	}
	if len(l.Open) > 0 && m.Before(l.Open[0]) {
		m = l.Open[0] // not a closed month
	}
	number := fmt.Sprintf("FV/%d/%02d/001", m.Year(), int(m.month))
	step := Step{
		Title: i18n.T("Issue or import your first invoice"),
		Why:   []string{i18n.T("no invoices yet")},
		Ways: []Way{{
			Title: i18n.T("issue it through aga"),
			Commands: []string{
				fmt.Sprintf("aga invoice setup --from %s   # %s", i18n.T("<earlier-invoice.xml>"), i18n.T("profile and client from an FA(3) XML")),
				fmt.Sprintf("aga invoice new --client %s", i18n.T("<client>")),
				fmt.Sprintf("aga invoice issue %s", i18n.T("<number>")),
			},
		}, {
			Title: i18n.T("or import one issued elsewhere, from its PDF"),
			File: &ExampleFile{Path: i18n.T("<invoice.json>"), Note: i18n.T("from the invoice PDF or your parser: only what is printed on the invoice"),
				Content: fmt.Sprintf(`{
  "schema": "sale-invoice/v1",
  "number": %q,
  "issue_date": %q,
  "service_period": {"from": %q, "to": %q},
  "currency": %q,
  "seller": {"name": %q, "nip": %q},
  "buyer": {"name": %q, "country": %q, "vat_id": %q},
  "items": [{"name": "Software development services", "quantity": "1", "unit": "service", "net_price": "5000.00"}],
  "net_total": "5000.00",
  "vat_treatment": "reverse_charge",
  "source": {"file": "invoice.pdf", "sha256": %q}
}`, number, m.Next().Day(5).String(), m.FirstDay().String(), m.LastDay().String(), i18n.T("<the invoice's currency, such as EUR>"),
					i18n.T("<your name>"), nip,
					i18n.T("<client>"), i18n.T("<client's country code>"), i18n.T("<client's EU VAT ID; outside the EU, a tax_id or none>"),
					i18n.Sprintf("<sha256 of the PDF: %s>", hash))},
			Commands: ImportCommands(),
		}},
	}
	if readOnly {
		// KSeF access that only reads: another program issues the invoices
		step.Title = i18n.T("Bring in your first invoice")
		step.Ways[0] = Way{Title: i18n.T("fetch it from KSeF: your other program issued it"), Commands: FetchCommands()}
	}
	return step
}

// FetchCommands bring in the invoices another program issued, once KSeF has
// them
func FetchCommands() []string {
	return []string{
		"aga invoice fetch",
		fmt.Sprintf("aga invoice book %s   # %s", i18n.T("<number>"), i18n.T("each sale fetch brings in")),
	}
}

// ksefStep lists invoices that need a KSeF number before their month closes
func (l *Ledger) ksefStep() (Step, bool) {
	s := Step{Title: i18n.T("Record the KSeF numbers")}
	for _, sale := range l.Sales {
		if sale.KSeFNumber == "" && l.requiresKSeF(sale) && !l.IsClosed(sale.RevenueDate().Month()) {
			from, _ := l.KSeFFrom()
			s.Why = append(s.Why, i18n.Sprintf("invoice %s has no KSeF number; invoices issued from %s on need one", sale.Invoice.Number, from))
			s.Commands = append(s.Commands, fmt.Sprintf("aga books set-ksef %s %s", sale.Invoice.Number, i18n.T("<KSeF number>")))
		}
	}
	return s, len(s.Why) > 0
}

// paymentsStep reminds of invoices not paid in full
func (l *Ledger) paymentsStep(today Date) (Step, bool) {
	s := Step{Title: i18n.T("Record payments when they arrive")}
	for _, sale := range l.Sales {
		if sale.Invoice.ForeignCurrency() {
			l.foreignPayments(&s, sale, today)
			continue
		}
		left := sale.CorrectedGross().Sub(sale.Paid.Decimal)
		if !left.IsPositive() {
			continue
		}
		s.Why = append(s.Why, i18n.Sprintf("invoice %s: %s %s not paid yet", sale.Invoice.Number, NewMoney(left).StringFixed(2), sale.Invoice.Currency))
		if note, ok := l.deadlineNote(sale, NewMoney(left), today); ok {
			s.Why = append(s.Why, note)
		}
		s.Commands = append(s.Commands, fmt.Sprintf("aga books pay %s --date %s --amount %s", sale.Invoice.Number, i18n.T("YYYY-MM-DD"), NewMoney(left).StringFixed(2)))
	}
	// under the cash method a Polish purchase's VAT waits for its payment; one
	// that lists its payments on the document is fixed by re-importing it
	for _, b := range l.DomesticPurchases {
		inv := b.Invoice
		left := inv.GrossTotal.Sub(b.Paid.Decimal)
		if !left.IsPositive() || len(inv.Payments) > 0 || !l.cashMethod(inv) {
			continue
		}
		s.Why = append(s.Why, i18n.Sprintf("purchase %s from %s: %s %s not paid yet; its VAT is deducted when you pay it (cash method)",
			inv.Number, inv.Supplier.Name, NewMoney(left).StringFixed(2), inv.Currency))
		flag := ""
		if l.hasSale(inv.Number) {
			flag = " --purchase"
		}
		s.Commands = append(s.Commands, fmt.Sprintf("aga books pay %s%s --date %s --amount %s", inv.Number, flag, i18n.T("YYYY-MM-DD"), NewMoney(left).StringFixed(2)))
	}
	return s, len(s.Why) > 0
}

// foreignPayments adds to the payments step what a Polish sale in another
// currency is still owed: with its VAT payable in PLN its net in the
// currency and its VAT in PLN, each with its command; without it the gross
// in the currency, its VAT in PLN its other way
func (l *Ledger) foreignPayments(s *Step, sale Sale, today Date) {
	owed := sale.Owed()
	inv := sale.Invoice
	cur, vat := owed.Currency.IsPositive(), owed.VATPLN.IsPositive()
	switch {
	case !cur && !vat:
		return
	case inv.VATPayableInPLN():
		s.Why = append(s.Why, i18n.Sprintf("invoice %s: %s %s and %s PLN (VAT) not paid yet", inv.Number, owed.Currency.StringFixed(2), inv.Currency, owed.VATPLN.StringFixed(2)))
	case !cur:
		return
	default:
		s.Why = append(s.Why, i18n.Sprintf("invoice %s: %s %s not paid yet; its VAT may come in PLN instead, up to %s PLN (books pay --vat-pln)", inv.Number, owed.Currency.StringFixed(2), inv.Currency, owed.VATPLN.StringFixed(2)))
	}
	if note, ok := l.deadlineNote(sale, owed.Currency, today); ok && cur {
		s.Why = append(s.Why, note)
	}
	if cur {
		s.Commands = append(s.Commands, fmt.Sprintf("aga books pay %s --date %s --amount %s", inv.Number, i18n.T("YYYY-MM-DD"), owed.Currency.StringFixed(2)))
	}
	if vat && inv.VATPayableInPLN() {
		s.Commands = append(s.Commands, fmt.Sprintf("aga books pay %s --date %s --vat-pln %s", inv.Number, i18n.T("YYYY-MM-DD"), owed.VATPLN.StringFixed(2)))
	}
}

// buyerStatusStep asks for the white-list status of the buyer of each
// cash-method domestic sale whose services have ended and whose status the
// books do not hold: without it the VAT still unpaid on day 180 is due then,
// as for a buyer that is not a czynny VAT payer
func (l *Ledger) buyerStatusStep(today Date) (Step, bool) {
	s := Step{Title: i18n.T("Record the VAT status of your Polish buyers")}
	for _, sale := range l.Sales {
		end := sale.Invoice.ServicePeriod.To
		if !sale.Invoice.PolishVAT() || sale.BuyerStatus != nil || !l.domesticCash(sale) || end.After(today) {
			continue
		}
		capped := false
		for _, p := range sale.VAT {
			if p.Cause == VATCauseCap {
				capped = true
				s.Why = append(s.Why, i18n.Sprintf("invoice %s: no white-list status of its buyer for %s is recorded, so its unpaid rest is taxed on day 180, %s, as for a buyer that is not a czynny VAT payer",
					sale.Invoice.Number, end, p.TaxPoint))
			}
		}
		if !capped {
			if sale.PaidInFull() {
				continue // paid in full: its VAT was due as paid, whatever the status
			}
			s.Why = append(s.Why, i18n.Sprintf("invoice %s: no white-list status of its buyer (NIP %s) for %s, the day its services ended, is recorded; unless the buyer was a czynny VAT payer then, the VAT still unpaid on %s, day 180, is due on that day",
				sale.Invoice.Number, sale.Invoice.Buyer.NIP, end, end.AddDays(179)))
		}
		s.Commands = append(s.Commands, "aga books buyer-status "+sale.Invoice.Number)
	}
	return s, len(s.Why) > 0
}

// deadlineNote warns of an unpaid kasowy PIT invoice whose two-year deadline
// (art. 14c ust. 2) falls within three months, or has passed while the books
// have not reached its month yet
func (l *Ledger) deadlineNote(sale Sale, left Money, today Date) (string, bool) {
	if sale.PITMethod != PITCash {
		return "", false
	}
	for _, p := range sale.PITPortions {
		if p.Cause == PITDeadline {
			return "", false // already revenue
		}
	}
	deadline := pitDeadline(sale.Invoice.IssueDate)
	switch {
	case deadline.Before(today):
		return i18n.Sprintf("kasowy PIT: what was unpaid of %s on %s, two years after the invoice, is revenue of %s: close the months up to it", sale.Invoice.Number, deadline, deadline.Month()), true
	case !today.AddMonths(3).Before(deadline) && sale.Invoice.PolishVAT():
		return i18n.Sprintf("kasowy PIT: the net of the %s %s still unpaid on %s, two years after the invoice, becomes revenue then", left.StringFixed(2), sale.Invoice.Currency, deadline), true
	case !today.AddMonths(3).Before(deadline):
		return i18n.Sprintf("kasowy PIT: %s %s still unpaid on %s, two years after the invoice, becomes revenue then", left.StringFixed(2), sale.Invoice.Currency, deadline), true
	}
	return "", false
}

// hasSale reports a sale invoice numbered number; books pay then needs
// --purchase for a purchase with the same number
func (l *Ledger) hasSale(number string) bool {
	for _, sale := range l.Sales {
		if sale.Invoice.Number == number {
			return true
		}
	}
	return false
}

// healthModeSteps ask for the health contribution mode of each year the
// books compute but lack it for; previous-year is offered only when the
// business ran through all of the year before
func (l *Ledger) healthModeSteps(probs []Problem, today Date) []Step {
	years := map[string]bool{}
	var steps []Step
	for _, p := range probs {
		if p.Kind != KindMissingHealthMode || len(p.Period) < 4 || years[p.Period[:4]] {
			continue
		}
		y := p.Period[:4]
		years[y] = true
		year, _ := strconv.Atoi(y)
		s := Step{
			Title: i18n.Sprintf("Choose the health contribution mode for %s", y),
			Why: []string{i18n.Sprintf("you chose it in the DRA for January %s; aga computes no składka zdrowotna in %s without it", y, y),
				i18n.T("current-year: each month by this year's revenue less social contributions, rising as thresholds are crossed")},
			Commands: []string{fmt.Sprintf("aga books health-mode %s --mode current-year", y)},
		}
		first, started := NewMonth(year, time.January), false
		if start := l.businessStartIn(year); start != nil && start.Time().Month() != time.January {
			first, started = start.Month(), true
		}
		// until that DRA is due the choice is still ahead
		due := first.Next().Day(20)
		switch ahead := !today.After(due); {
		case started && ahead:
			s.Why[0] = i18n.Sprintf("you choose it in your first DRA, for %s, due %s; aga computes no składka zdrowotna in %s without it", first, due, y)
		case started:
			s.Why[0] = i18n.Sprintf("you chose it in your first DRA, for %s; aga computes no składka zdrowotna in %s without it", first, y)
		case ahead:
			s.Why[0] = i18n.Sprintf("you choose it in the DRA for January %s, due %s; aga computes no składka zdrowotna in %s without it", y, due, y)
		}
		if l.startedAfter(NewDate(year-1, time.January, 1)) == nil {
			s.Why = append(s.Why, i18n.T("previous-year: the whole year by last year's revenue less social contributions; only if you ran the business all last year"))
			s.Commands = append(s.Commands, fmt.Sprintf("aga books health-mode %s --mode previous-year", y))
		}
		steps = append(steps, s)
	}
	sort.Slice(steps, func(i, j int) bool { return steps[i].Title < steps[j].Title })
	return steps
}

// healthDeclaredStep asks for the health contributions declared for the
// whole year before the books, which their first April DRA settles: at once
// when aga makes no DRA of that year; when it makes December's, once that
// DRA is filed or paid, so the year is complete, or once April asks for it
func (l *Ledger) healthDeclaredStep(probs []Problem) (Step, bool) {
	if l.Opening == nil {
		return Step{}, false
	}
	y := l.Opening.Start.Year() - 1
	if _, recorded := l.HealthDeclared[y]; recorded || !l.needsYearDeclared(y) {
		return Step{}, false
	}
	year := l.healthYearMonths(y)
	asked := slices.ContainsFunc(probs, func(p Problem) bool { return p.Kind == KindMissingHealthDeclared })
	if len(year.Own) > 0 && !asked && !l.draDone(year.Own[0]) {
		return Step{}, false
	}
	first := NewMonth(y, time.January)
	if b := l.businessStartIn(y); b != nil {
		first = b.Month()
	}
	s := Step{
		Title: i18n.Sprintf("Record the health contributions declared for %d", y),
		Why: []string{
			i18n.Sprintf("the rozliczenie roczne of %d, in the April DRA of %d, needs the health contributions declared for the whole of %d", y, y+1, y),
			i18n.Sprintf("if the April DRA of %d was filed already, take its block XII field 25; else add up the health contributions of the DRAs for %s", y+1, monthSpan(first, NewMonth(y, time.December))),
		},
		Commands: []string{fmt.Sprintf("aga books health-declared %d %s", y, i18n.T("<amount>"))},
	}
	if len(year.Own) > 0 {
		own := year.Own[0]
		z, _ := l.ExpectedZUS(own)
		s.Why = append(s.Why, i18n.Sprintf("the DRAs for %s are your earlier bookkeeping's; the one for %s, which aga made, has %s", monthSpan(first, own.Prev()), own, z.Expected.Health.StringFixed(2)))
	}
	return s, true
}

// draDone reports month m's DRA recorded as filed, or a ZUS payment for it
func (l *Ledger) draDone(m Month) bool {
	if cur, written := l.ZUSDRACurrent(m); written && cur.IsFiled() {
		return true
	}
	return slices.ContainsFunc(l.ZUS, func(z ZUSPayment) bool { return z.ForMonth == m })
}

// monthSpan names the months from a to b, or a alone
func monthSpan(a, b Month) string {
	if a == b {
		return a.String()
	}
	return a.String() + "–" + b.String()
}

// surplusStep reminds of a VAT surplus in an open month without a refund
// record: it is carried to the next month unless the taxpayer asks for a
// refund, which aga never does on its own
func (l *Ledger) surplusStep() (Step, bool) {
	s := Step{Title: i18n.T("Decide on the VAT surplus: carry it or ask for a refund")}
	for _, m := range l.Open {
		v, _ := l.VAT(m)
		if v.P53.IsZero() || !v.P54.IsZero() {
			continue
		}
		s.Why = append(s.Why, i18n.Sprintf("%s: a VAT surplus (nadwyżka) of %s PLN is carried to the next month", m, v.P53.StringFixed(0)))
		s.Commands = append(s.Commands, fmt.Sprintf("aga books vat-refund %s --amount %s --days %d   # %s", m, v.P53.StringFixed(0), RefundTerms(m)[0], i18n.T("only if you ask for a refund")))
	}
	return s, len(s.Why) > 0
}

// monthSteps covers the first open month: wait until it ends, record the ZUS
// paid for it, then file and close it. Blockers already in covered (shown by
// an earlier step) are left out.
func (l *Ledger) monthSteps(today Date, covered map[string]bool, o NextOptions) []Step {
	if len(l.Open) == 0 {
		return nil
	}
	m := l.Open[0]
	if !today.After(m.LastDay()) {
		why := i18n.Sprintf("%s ends on %s; import its invoices as you issue them and its purchases as you receive them", m, m.LastDay())
		if o.Issuing {
			why = i18n.Sprintf("%s ends on %s; record its purchases as you receive them", m, m.LastDay())
		}
		return []Step{{Title: i18n.Sprintf("Wait for %s to end", m),
			Why:      []string{why},
			Commands: []string{fmt.Sprintf("aga books period show %s", m)},
			Ways: []Way{
				{Title: i18n.T("Polish purchases, and sales issued elsewhere: fetch them from KSeF"), Commands: []string{"aga invoice fetch"}},
				{Title: i18n.T("a service bought from abroad, or a Polish invoice not in KSeF such as a paragon z NIP: import it from its JSON"), Commands: []string{fmt.Sprintf("aga books import-purchase %s --yes", i18n.T("<purchase.json>"))}},
			}}}
	}

	var steps []Step
	if s, ok := l.zusStep(m, covered); ok {
		steps = append(steps, s)
	}

	close := Step{Title: i18n.Sprintf("File %s and close it", m)}
	notes := append(l.cashMarkerNotes(m), o.CloseNotes[m]...)
	if _, err := l.Close(m); err != nil {
		close.Title = i18n.Sprintf("Clear what blocks closing %s", m)
		for _, b := range blockerLines(err) {
			if !covered[b] && !covered[strings.TrimPrefix(b, "ZUS "+m.String()+": ")] {
				close.Why = append(close.Why, b)
			}
		}
		if len(close.Why) == 0 && len(notes) == 0 {
			return steps // the steps above clear it
		}
		close.Why = append(close.Why, notes...)
		close.Commands = []string{fmt.Sprintf("aga books period show %s", m)}
	} else {
		// VAT-UE is named only in a month that has one to file: np II rows, or
		// a VAT-UE file written; np I and domestic sales are not in it
		ue := l.vatUEDue(m)
		_, vat9M := l.VAT9M(m)
		switch {
		case l.AllExempt(m) && vat9M && !l.hasSales(m):
			close.Why = []string{i18n.Sprintf("%s has no invoices: if you issued none, it is complete; PPE and DRA are due on %s, VAT-9M with its VAT on %s; no JPK_V7M, as you are exempt from VAT (art. 113) all month",
				m, m.Next().Day(20), m.Next().Day(25))}
		case l.AllExempt(m) && vat9M && ue:
			close.Why = []string{i18n.Sprintf("%s is complete: PPE and DRA are due on %s, VAT-9M with its VAT and VAT-UE on %s; no JPK_V7M, as you are exempt from VAT (art. 113) all month", m, m.Next().Day(20), m.Next().Day(25))}
		case l.AllExempt(m) && vat9M:
			close.Why = []string{i18n.Sprintf("%s is complete: PPE and DRA are due on %s, VAT-9M with its VAT on %s; no JPK_V7M, as you are exempt from VAT (art. 113) all month", m, m.Next().Day(20), m.Next().Day(25))}
		case l.AllExempt(m) && !l.hasSales(m):
			close.Why = []string{i18n.Sprintf("%s has no invoices: if you issued none, it is complete; PPE and DRA are due on %s; no JPK_V7M, as you are exempt from VAT (art. 113) all month",
				m, m.Next().Day(20))}
		case l.AllExempt(m) && ue:
			close.Why = []string{i18n.Sprintf("%s is complete: PPE and DRA are due on %s, VAT-UE on %s; no JPK_V7M, as you are exempt from VAT (art. 113) all month", m, m.Next().Day(20), m.Next().Day(25))}
		case l.AllExempt(m):
			close.Why = []string{i18n.Sprintf("%s is complete: PPE and DRA are due on %s; no JPK_V7M, as you are exempt from VAT (art. 113) all month", m, m.Next().Day(20))}
		case !l.hasSales(m):
			// an earlier step may still be importing this month's invoice
			close.Why = []string{i18n.Sprintf("%s has no invoices: if you issued none, it is complete; PPE and DRA are due on %s, JPK_V7M on %s",
				m, m.Next().Day(20), m.Next().Day(25))}
		case ue:
			close.Why = []string{i18n.Sprintf("%s is complete: PPE and DRA are due on %s, JPK_V7M and VAT-UE on %s", m, m.Next().Day(20), m.Next().Day(25))}
		default:
			close.Why = []string{i18n.Sprintf("%s is complete: PPE and DRA are due on %s, JPK_V7M on %s", m, m.Next().Day(20), m.Next().Day(25))}
		}
		close.Why = append(close.Why, l.vatStatusNotes(m)...)
		if l.JPKStructure(m) == StructureV7K && !l.AllExempt(m) {
			// the two rhythms of quarterly filing: the ledger and VAT-UE every
			// month, the VAT-7K and its VAT after the quarter
			done := i18n.Sprintf("%s is complete:", m)
			if !l.hasSales(m) {
				done = i18n.Sprintf("%s has no invoices: if you issued none, it is complete;", m)
			}
			switch {
			case m.IsQuarterEnd() && ue:
				close.Why = []string{i18n.Sprintf("%s PPE and DRA are due on %s; the JPK_V7K with the VAT-7K of %s, its VAT and VAT-UE on %s", done, m.Next().Day(20), m.QuarterLabel(), m.Next().Day(25))}
			case m.IsQuarterEnd():
				close.Why = []string{i18n.Sprintf("%s PPE and DRA are due on %s; the JPK_V7K with the VAT-7K of %s and its VAT on %s", done, m.Next().Day(20), m.QuarterLabel(), m.Next().Day(25))}
			case ue:
				close.Why = []string{i18n.Sprintf("%s PPE and DRA are due on %s, the JPK_V7K ledger and VAT-UE on %s; the VAT-7K of %s and its VAT on %s", done, m.Next().Day(20), m.Next().Day(25), m.QuarterLabel(), m.QuarterEnd().Next().Day(25))}
			default:
				close.Why = []string{i18n.Sprintf("%s PPE and DRA are due on %s, the JPK_V7K ledger on %s; the VAT-7K of %s and its VAT on %s", done, m.Next().Day(20), m.Next().Day(25), m.QuarterLabel(), m.QuarterEnd().Next().Day(25))}
			}
		}
		close.Why = append(close.Why, l.npINotes(m)...)
		if note, ok := l.vatToPayNote(m); ok {
			close.Why = append(close.Why, note)
		}
		close.Why = append(close.Why, l.vat9MPayNotes(m)...)
		close.Why = append(close.Why, notes...)
		close.Commands = []string{
			fmt.Sprintf("aga invoice fetch                      # %s", i18n.T("first: what KSeF has for the month")),
			fmt.Sprintf("aga books period show %s          # %s", m, i18n.T("the figures to file")),
			fmt.Sprintf("aga books period show %s --json   # %s", m, i18n.T("for a JPK/VAT-UE transformer")),
		}
		why, command := l.jpkV7MNotes(m)
		close.Why = append(close.Why, why...)
		if command != "" {
			close.Commands = append(close.Commands, command)
		}
		why, command = l.vatUENotes(m)
		close.Why = append(close.Why, why...)
		if command != "" {
			close.Commands = append(close.Commands, command)
		}
		why, command = l.vat9MNotes(m)
		close.Why = append(close.Why, why...)
		if command != "" {
			close.Commands = append(close.Commands, command)
		}
		why, commands := l.zusDRANotes(m)
		close.Why = append(close.Why, why...)
		close.Commands = append(close.Commands, commands...)
		if l.Settings != nil {
			close.Why = append(close.Why, l.FilingWarnings(m)...)
			close.Why = append(close.Why, l.filingReminder(m)...)
		}
		close.Commands = append(close.Commands, fmt.Sprintf("aga books period close %s         # %s", m, i18n.T("after filing")))
	}
	return append(steps, close)
}

// vatStatusNotes are what the close step of month m says of the VAT status:
// a month part exempt, part with Polish VAT, whose JPK_V7M lists the days with
// VAT only; a status recorded in the month, for the VAT-R; and in a month
// with a day of the exemption, what the limit leaves
func (l *Ledger) vatStatusNotes(m Month) []string {
	if len(l.VATStatuses) == 0 {
		return nil
	}
	var out []string
	exemptDay := l.StatusOn(m.FirstDay()).Exempt
	for _, v := range l.VATStatuses {
		if v.From.Month() != m {
			continue
		}
		exemptDay = exemptDay || v.Exempt()
		if v.Cause != "" {
			out = append(out, i18n.Sprintf("the VAT status changes on %s (%s, %s): file the VAT-R update with the tax office, if you have not", v.From, v.Status, v.Cause))
		}
	}
	if exemptDay && l.HasActiveDay(m) {
		out = append(out, i18n.Sprintf("%s has days exempt from VAT (art. 113) and days with Polish VAT: its JPK_V7M lists the sales of the days with VAT, VAT-UE the whole month", m))
	}
	if exemptDay {
		y := m.Year()
		count := decimal.Zero
		for _, e := range l.LimitEntries(y) {
			if !e.Day.After(m.LastDay()) {
				count = count.Add(e.Net.Decimal)
			}
		}
		limit := l.YearLimit(y)
		out = append(out, i18n.Sprintf("VAT exemption limit %d: %s of %s PLN counted by %s, %s PLN left (aga books vat-limit %d)",
			y, count.StringFixed(2), limit.StringFixed(2), m.LastDay(), limit.Sub(count).StringFixed(2), y))
	}
	return out
}

// monthNoteKinds are the notes the close step of their month says
var monthNoteKinds = map[string]bool{KindCashMarker: true, KindExchangeRateNote: true, KindVATInCurrencyNote: true,
	KindVATDeductionLost: true, KindVATStatusGTU12: true, KindVATReturnArt91: true, KindVAT9MByHand: true}

// cashMarkerNotes are month m's notes of a "metoda kasowa" that disagrees
// with the settings, of a printed exchange rate the books do not take as it
// stands and of VAT payable in PLN paid in the currency, each saying it is the last time aga says it: closed with no
// difference, the month carries none
func (l *Ledger) cashMarkerNotes(m Month) []string {
	var out []string
	for _, p := range l.Problems {
		if monthNoteKinds[p.Kind] && p.Period == m.String() {
			out = append(out, i18n.Sprintf("%s (aga says this until %s is closed, not after)", MessageText(p), m))
		}
	}
	return out
}

// vatToPayNote names the VAT to pay of month m's declaration (P_51) and the
// day it is due, when there is any: monthly the month's, quarterly the
// quarter's, with its third month; none in a quarter's first two months
func (l *Ledger) vatToPayNote(m Month) (string, bool) {
	if l.ledgerOnly(m) {
		return "", false
	}
	v, _ := l.VAT(m)
	if !v.VATDue.IsPositive() {
		return "", false
	}
	period := m.String()
	if l.JPKStructure(m) == StructureV7K {
		period = m.QuarterLabel()
	}
	return i18n.Sprintf("VAT to pay for %s: %s PLN (P_51), by %s, to your tax micro-account (mikrorachunek podatkowy)", period, v.VATDue.StringFixed(0), m.Next().Day(25)), true
}

// jpkV7MNotes says where month m's JPK_V7M stands, for the close step of
// books with a jpk block: what the block lacks, the file to write, or the
// file written and whether it still says what the books say, with the
// command that moves it on. Books without a jpk block file it by hand.
func (l *Ledger) jpkV7MNotes(m Month) (why []string, command string) {
	if m.Before(JPKV7M3Start) || l.Settings == nil || l.Settings.JPK == nil || l.AllExempt(m) {
		return nil, ""
	}
	structure := l.JPKStructure(m)
	form, cmd := JPKForm(structure), JPKCommand(structure)
	if err := l.Settings.JPK.CheckV7M(); err != nil {
		return []string{i18n.Sprintf("to have aga write the %s: %v", form, err)}, ""
	}
	if _, err := l.Settings.JPKV7MGTU(m); err != nil {
		return []string{i18n.Sprintf("to have aga write the %s: %v", form, err)}, ""
	}
	// the commands are literal, so aga next can explain their arguments
	write := fmt.Sprintf("aga books jpk-v7m %s --validate   # %s", m, i18n.T("the JPK_V7M to upload in Klient JPK WEB"))
	replace := fmt.Sprintf("aga books jpk-v7m %s --replace    # %s", m, i18n.T("if you did not file the one written before"))
	if structure == StructureV7K {
		write = fmt.Sprintf("aga books jpk-v7k %s --validate   # %s", m, i18n.T("the JPK_V7K to upload in Klient JPK WEB"))
		replace = fmt.Sprintf("aga books jpk-v7k %s --replace    # %s", m, i18n.T("if you did not file the one written before"))
	}
	current, ok := l.JPKV7MCurrent(m)
	if !ok {
		return nil, write
	}
	file, _ := current.Paths()
	if current.FileStructure() != structure && !current.IsFiled() {
		return []string{i18n.Sprintf("%s was written as %s, but %s is filed as %s now (vat_filing): write its %s with aga books %s %s --replace before closing", file, JPKForm(current.FileStructure()), m, form, form, cmd, m)}, replace
	}
	v, _ := l.VAT(m)
	matches := current.Matches(JPKV7MModelOf(m, v, current.GTU))
	switch {
	case matches && current.Status == FilingFiled:
		return []string{i18n.Sprintf("%s is filed", file)}, ""
	case matches:
		return []string{i18n.Sprintf("%s is written: upload it in Klient JPK WEB, then close the month", file)}, ""
	case current.Status == FilingFiled:
		return []string{i18n.Sprintf("%s, filed, no longer matches the books: file its korekta before closing", file)}, write
	}
	return []string{i18n.Sprintf("%s, written on %s, no longer matches the books: write it again, or record it as filed if you filed it (aga books %s %s --filed)", file, current.WrittenOn, cmd, m)}, replace
}

// vatUENotes says where month m's VAT-UE stands, for the close step of books
// with a jpk block. A month without one (no rows, no file, nothing filed)
// gets no note; else what the block lacks or why its rows cannot be written,
// the file to write, or the file written and whether it still says what the
// books say, with the command that moves it on.
func (l *Ledger) vatUENotes(m Month) (why []string, command string) {
	if !l.writesVATUE(m) {
		return nil, ""
	}
	_, ue := l.VAT(m)
	current, written := l.VATUECurrent(m)
	baseline, err := l.VATUEBaseline(m, "")
	filed := err == nil && baseline.Filed
	if len(ue.Services) == 0 && !written && !filed {
		return nil, ""
	}
	if err := l.Settings.JPK.Check(true); err != nil {
		return []string{i18n.Sprintf("to have aga write the VAT-UE: %v", err)}, ""
	}
	model, err := VATUEModelOf(m, ue)
	if err != nil {
		return []string{i18n.Sprintf("to have aga write the VAT-UE: %v", err)}, ""
	}
	write := fmt.Sprintf("aga books vat-ue %s --validate    # %s", m, i18n.T("the VAT-UE to upload in e-Deklaracje"))
	replace := fmt.Sprintf("aga books vat-ue %s --replace     # %s", m, i18n.T("if you did not file the one written before"))
	if !written {
		return nil, write
	}
	file, _ := VATUEPaths(m, current.Version, current.Form)
	matches := current.Matches(model)
	switch {
	case matches && current.IsFiled():
		return []string{i18n.Sprintf("%s is filed", file)}, ""
	case matches:
		return []string{i18n.Sprintf("%s is written: upload it in e-Deklaracje, then close the month", file)}, ""
	case current.IsFiled():
		return []string{i18n.Sprintf("%s, filed, no longer matches the books: file its VAT-UEK before closing", file)}, write
	case len(model.Rows) == 0 && !filed:
		return []string{i18n.Sprintf("%s, written on %s, is not needed any more: remove it, or record it as filed if you filed it (aga books vat-ue %s --filed)", file, current.WrittenOn, m)}, replace
	}
	return []string{i18n.Sprintf("%s, written on %s, no longer matches the books: write it again, or record it as filed if you filed it (aga books vat-ue %s --filed)", file, current.WrittenOn, m)}, replace
}

// vat9MPayNotes are what the close step of a month with a VAT-9M says of
// its VAT: the amount to pay and when, and, for an import from an EU
// business, the VAT-UE registration it needs
func (l *Ledger) vat9MPayNotes(m Month) []string {
	v, ok := l.VAT9M(m)
	if !ok {
		return nil
	}
	out := []string{i18n.Sprintf("VAT to pay for %s: %s PLN (VAT-9M P_18), with no right to deduct it, by %s, to your tax micro-account (mikrorachunek podatkowy)", m, v.P18.StringFixed(0), v.Due)}
	for _, r := range v.Rows {
		if r.Field == FieldVAT9MEU {
			out = append(out, i18n.T("an import of services from an EU business needs your registration for VAT-UE before it (art. 97 ust. 3 pkt 1): if you have not registered, file the VAT-R update with the tax office"))
			break
		}
	}
	return out
}

// vat9MNotes says where month m's VAT-9M stands, for the close step: in
// books without a jpk block its figures, filed by hand; else what the block
// lacks, the file to write, or the file written and whether it still says
// what the books say, with the command that moves it on. A month whose file
// was written or filed and whose imports then went gets it too, from the
// record. A month before VAT-9M(11) has its note instead.
func (l *Ledger) vat9MNotes(m Month) (why []string, command string) {
	v, has := l.VAT9M(m)
	current, written := l.VAT9MCurrent(m)
	if m.Before(VAT9MStart) || !has && !written || l.Settings == nil {
		return nil, ""
	}
	if l.Settings.JPK == nil {
		return []string{i18n.Sprintf("the VAT-9M of %s, to file by hand by %s in the e-Deklaracje XML tool: P_10 %s, P_11 %s, P_12 %s, P_13 %s, P_18 %s PLN (aga writes it with a jpk block in settings.json)",
			m, v.Due, v.P10.StringFixed(0), v.P11.StringFixed(0), v.P12.StringFixed(0), v.P13.StringFixed(0), v.P18.StringFixed(0))}, ""
	}
	if err := l.Settings.JPK.Check(true); err != nil {
		return []string{i18n.Sprintf("to have aga write the VAT-9M: %v", err)}, ""
	}
	// the commands are literal, so aga next can explain their arguments
	write := fmt.Sprintf("aga books vat-9m %s --validate    # %s", m, i18n.T("the VAT-9M to upload in e-Deklaracje"))
	replace := fmt.Sprintf("aga books vat-9m %s --replace     # %s", m, i18n.T("if you did not file the one written before"))
	if !written {
		return nil, write
	}
	var fresh *VAT9MMonth
	if has {
		fresh = &v
	}
	file, _ := VAT9MPaths(m, current.Version)
	matches := current.Matches(VAT9MFiguresOf(fresh))
	switch {
	case matches && current.IsFiled():
		return []string{i18n.Sprintf("%s is filed", file)}, ""
	case matches:
		return []string{i18n.Sprintf("%s is written: upload it in e-Deklaracje, then close the month", file)}, ""
	case current.IsFiled() && !has:
		return []string{i18n.Sprintf("%s, filed, is not needed any more, as %s has no import of services left: file its korekta to zero before closing", file, m)}, write
	case current.IsFiled():
		return []string{i18n.Sprintf("%s, filed, no longer matches the books: file its korekta before closing", file)}, write
	case !has:
		return []string{i18n.Sprintf("%s, written on %s, is not needed any more: remove it, or record it as filed if you filed it (aga books vat-9m %s --filed)", file, current.WrittenOn, m)}, replace
	}
	return []string{i18n.Sprintf("%s, written on %s, no longer matches the books: write it again, or record it as filed if you filed it (aga books vat-9m %s --filed)", file, current.WrittenOn, m)}, replace
}

// vatUEKorekta says what the korekta of a closed month's VAT-UE takes: the
// declaration a month filed by hand needs first, the file to write (a
// VAT-UEK, or a first VAT-UE when none was filed), or that its whole-PLN rows
// did not change after all
func (l *Ledger) vatUEKorekta(m Month) (note, command string) {
	_, ue := l.VAT(m)
	model, err := VATUEModelOf(m, ue)
	if err != nil {
		return i18n.Sprintf("to have aga write the VAT-UE: %v", err), ""
	}
	b, err := l.VATUEBaseline(m, "")
	var ambiguous *HandFiledAmbiguousError
	switch {
	case errors.As(err, &ambiguous):
		return err.Error(), fmt.Sprintf("aga books vat-ue %s --hand-filed <all|nonzero|none>", m)
	case err != nil:
		return err.Error(), ""
	case b.Filed && len(VATUECorrection(b.Rows, model.Rows)) == 0:
		return i18n.Sprintf("the VAT-UE of %s needs no VAT-UEK: its rows in whole PLN are as filed", m), ""
	case b.Filed:
		return "", fmt.Sprintf("aga books vat-ue %s --validate    # %s", m, i18n.T("the VAT-UEK to file"))
	case len(model.Rows) > 0:
		return "", fmt.Sprintf("aga books vat-ue %s --validate    # %s", m, i18n.T("the VAT-UE to file"))
	}
	return "", ""
}

// vatUEDue reports whether month m has a VAT-UE to file: services in it (np
// II sales), or a VAT-UE file written for it
func (l *Ledger) vatUEDue(m Month) bool {
	if _, ue := l.VAT(m); len(ue.Services) > 0 {
		return true
	}
	_, written := l.VATUECurrent(m)
	return written
}

// npINotes says, in a month with np I sales, how many and where they go:
// JPK K_11 only, never VAT-UE
func (l *Ledger) npINotes(m Month) []string {
	v, _ := l.VAT(m)
	sales := map[string]bool{}
	for _, r := range v.Rows {
		if r.NPKind() == NPI {
			sales[r.rowInvoice()] = true
		}
	}
	switch n := len(sales); n {
	case 0:
		return nil
	case 1:
		return []string{i18n.T("1 sale to a buyer outside the EU (np I): in JPK K_11, not in VAT-UE")}
	default:
		return []string{i18n.N("%d sales to buyers outside the EU (np I): in JPK K_11, not in VAT-UE", n, n)}
	}
}

// writesVATUE reports whether aga writes month m's VAT-UE for these books: a
// month of VAT-UE(5), and a jpk block, which a taxpayer filing by hand does
// not need
func (l *Ledger) writesVATUE(m Month) bool {
	return !m.Before(VATUEStart) && l.Settings != nil && l.Settings.JPK != nil
}

// writesZUSDRA reports whether aga writes month m's ZUS DRA for these books:
// a month from ZUSDRAStart, and a zus block, which a payer filing by hand does
// not need
func (l *Ledger) writesZUSDRA(m Month) bool {
	return !m.Before(ZUSDRAStart) && l.Settings != nil && l.Settings.ZUS != nil
}

// pendingHolidaySteps reminds of each RWS recorded as pending, oldest year
// first: where ZUS answers, what to file meanwhile (until aga knows the
// month's DRA is filed), a doubt the books raise, and the three answers as
// Ways. Built from the records, so a closed month and the month before the
// books get it too.
func (l *Ledger) pendingHolidaySteps(today Date) []Step {
	doubts := map[Month]Month{}
	for _, d := range l.PendingHolidayDoubts() {
		doubts[d.Month] = d.Insured
	}
	var steps []Step
	for _, y := range l.holidayYears() {
		h := l.ZUSHolidays[y]
		if !h.Pending() {
			continue
		}
		m := h.Month
		s := Step{Title: i18n.Sprintf("Check the RWS for %s in eZUS", m)}
		s.Why = append(s.Why, i18n.Sprintf("RWS filed on %s; ZUS answers in your eZUS payer account (Wnioski and correspondence), including any request for missing information", *h.AppliedOn))
		closed := l.IsClosed(m)
		switch {
		case closed || l.ZUSDRAFiling(m) == DRAFiled:
		case today.Before(m.Next().FirstDay()):
			s.Why = append(s.Why, i18n.Sprintf("if ZUS has not answered when you file the DRA of %s, file the ordinary DRA and pay as usual; a grant after you sent it needs a DRA korekta", m))
		default:
			s.Why = append(s.Why, i18n.Sprintf("if ZUS has not answered, file the DRA of %s by the usual deadline (%s) as an ordinary DRA and pay as usual; a grant after you sent it needs a DRA korekta", m, m.Next().Day(20)))
		}
		if insured, ok := doubts[m]; ok {
			s.Why = append(s.Why, i18n.Sprintf("the books show no social insurance in %s, which wakacje składkowe in %s need: ZUS's answer settles it", insured, m))
		}
		grant := func(sickness string) []string {
			if closed {
				return []string{fmt.Sprintf(`aga books zus-holiday %s --sickness %s --reason "%s"`, m, sickness, i18n.T("ZUS granted it after the DRA was filed"))}
			}
			return []string{fmt.Sprintf("aga books zus-holiday %s --sickness %s", m, sickness)}
		}
		s.Ways = []Way{
			{Title: i18n.T("granted, chorobowe exempt"), Commands: grant(HolidaySicknessExempt)},
			{Title: i18n.T("granted, chorobowe not exempt"), Commands: grant(HolidaySicknessDue)},
			{Title: i18n.T("refused"), Commands: []string{fmt.Sprintf(`aga books zus-holiday %s --cancel --reason "%s"`, m, i18n.T("ZUS refused the RWS"))}},
		}
		steps = append(steps, s)
	}
	return steps
}

// zusDRANotes says where month m's ZUS DRA stands, for the close step: in
// books with a zus block, what the settings lack, the file to write, or the
// file written and whether it still says what the books say, with the
// command that moves it on. Writing a file is optional, as close needs none;
// a file written that no longer says what the books say must be dealt with.
// Every month aga computes a DRA for may be compared with another program's
// file, with a zus block or without. A DRA aga cannot compute yet is the
// other steps' to explain.
func (l *Ledger) zusDRANotes(m Month) (why, commands []string) {
	if m.Before(ZUSDRAStart) {
		return nil, nil
	}
	z, probs := l.ExpectedZUS(m)
	if draUncomputable(z, probs) != nil {
		return nil, nil
	}
	compare := fmt.Sprintf("aga books zus-dra %s --html --compare %s   # %s", m, i18n.T("FILE.xml"), i18n.T("or compare aga's DRA with another program's file"))
	if !l.writesZUSDRA(m) {
		return nil, []string{compare}
	}
	if err := l.Settings.CheckZUSDRA(); err != nil {
		return []string{i18n.Sprintf("to have aga write the DRA: %v", err)}, []string{compare}
	}
	model, err := l.ZUSDRAModel(m, z)
	if err != nil {
		return []string{i18n.Sprintf("to have aga write the DRA: %v", err)}, nil
	}
	current, written := l.ZUSDRACurrent(m)
	if !written {
		return nil, []string{fmt.Sprintf("aga books zus-dra %s --validate   # %s", m, i18n.T("if you file the DRA from aga: the file to import in ePłatnik")), compare}
	}
	file, _ := ZUSDRAPaths(m, current.Version)
	matches := current.Matches(model)
	switch {
	case matches && current.IsFiled():
		return []string{i18n.Sprintf("%s is filed", file)}, nil
	case matches:
		return []string{i18n.Sprintf("%s is written: import it in ePłatnik, then close the month", file)}, nil
	case current.IsFiled():
		why := []string{i18n.Sprintf("%s, filed, no longer matches the books: file its korekta before closing", file)}
		if o, ok := l.HolidayOverpaid(m); ok {
			why = append(why, o.Line())
		}
		return why, []string{fmt.Sprintf("aga books zus-dra %s --validate   # %s", m, i18n.T("the DRA to import in ePłatnik"))}
	}
	return []string{i18n.Sprintf("%s, written on %s, no longer matches the books: write it again, or record it as filed if you filed it (aga books zus-dra %s --filed)", file, current.WrittenOn, m)},
		[]string{fmt.Sprintf("aga books zus-dra %s --replace    # %s", m, i18n.T("if you did not file the one written before"))}
}

// zusDRAKorekty are the commands that write the DRA korekty of the closed
// months whose ZUS figures changed (closed_zus_changed), for books with a zus
// block: with --replace when a candidate is waiting, with --identifier when
// the month's DRA was filed outside aga
func (l *Ledger) zusDRAKorekty(probs []Problem) []string {
	var out []string
	for _, m := range closedZUSMonths(probs) {
		if !l.writesZUSDRA(m) {
			continue
		}
		cmd := fmt.Sprintf("aga books zus-dra %s --validate   # %s", m, i18n.T("the DRA korekta to file"))
		if cur, ok := l.ZUSDRACurrent(m); ok && !cur.IsFiled() {
			cmd = fmt.Sprintf("aga books zus-dra %s --replace    # %s", m, i18n.T("the DRA korekta to file"))
		} else if l.zusDRANeedsIdentifier(m) {
			cmd = fmt.Sprintf("aga books zus-dra %s --identifier %s   # %s", m, i18n.T("NN"), i18n.T("the DRA korekta, the next number after the last one sent"))
		}
		out = append(out, cmd)
	}
	return out
}

// closedZUSMonths returns the closed months whose ZUS figures changed
// (closed_zus_changed), each once, in the problems' order
func closedZUSMonths(probs []Problem) []Month {
	var out []Month
	seen := map[Month]bool{}
	for _, p := range probs {
		if p.Kind != KindClosedZUSChanged {
			continue
		}
		m, err := ParseMonth(strings.TrimPrefix(p.Subject, "ZUS "))
		if err != nil || seen[m] {
			continue
		}
		seen[m] = true
		out = append(out, m)
	}
	return out
}

// zusDRANeedsIdentifier reports whether month m's next DRA is a korekta
// whose number aga cannot count
func (l *Ledger) zusDRANeedsIdentifier(m Month) bool {
	z, _ := l.ExpectedZUS(m)
	model, err := l.ZUSDRAModel(m, z)
	if err != nil {
		return false
	}
	_, err = l.ZUSDRAContent(m, model, "")
	var need *IdentifierNeededError
	return errors.As(err, &need)
}

// hasSales reports whether a sale's service ends in m
func (l *Ledger) hasSales(m Month) bool {
	for _, s := range l.Sales {
		if s.RevenueDate().Month() == m {
			return true
		}
	}
	return false
}

// blockerLines splits a Close error into its blockers
func blockerLines(err error) []string {
	var out []string
	for i, line := range strings.Split(err.Error(), "\n") {
		if line = strings.TrimSpace(line); line != "" && i > 0 {
			out = append(out, line)
		}
	}
	return out
}

func unique(list []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range list {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// declarationNames are the declarations a korekta corrects, as filed
var declarationNames = map[string]string{DeclPPE: "PPE", DeclJPK: "JPK_V7M", DeclVATUE: "VAT-UE", DeclZUSDRA: "ZUS DRA", DeclVAT9M: "VAT-9M"}

// korektaStep asks to file the korekty of closed months the books changed,
// then amend each month, which records what was filed
func (l *Ledger) korektaStep() (Step, bool) {
	s := Step{Title: i18n.T("File the korekty of closed months, then amend them")}
	amend := map[Month]bool{}
	jpk, ue := map[Month]bool{}, map[Month]bool{}
	var months []Month
	for _, k := range l.korekty() {
		for _, d := range k.Declarations {
			jpk[k.Period] = jpk[k.Period] || d == DeclJPK
			ue[k.Period] = ue[k.Period] || d == DeclVATUE
		}
		names := make([]string, len(k.Declarations))
		for i, d := range k.Declarations {
			names[i] = declarationNames[d]
		}
		subject := k.Invoice
		if len(k.Corrections) > 0 {
			subject += " (" + strings.Join(k.Corrections, ", ") + ")"
		}
		s.Why = append(s.Why, i18n.Sprintf("%s: %s changed; file the korekta of %s (%s -> %s PLN)",
			k.Period, subject, strings.Join(names, ", "), k.OldPLN.StringFixed(2), k.NewPLN.StringFixed(2)))
		if !amend[k.Period] {
			amend[k.Period] = true
			months = append(months, k.Period)
		}
	}
	sort.Slice(months, func(i, j int) bool { return months[i].Before(months[j]) })
	sided := map[Month]bool{}
	for _, d := range l.sideDiffs {
		sided[d.Period] = d.ToActive
	}
	for _, m := range months {
		switch {
		case jpk[m] && l.writesJPKV7M(m) && sided[m]:
			// closed exempt all month: its first JPK_V7M, not a korekta
			s.Commands = append(s.Commands, l.firstJPKCommand(m))
		case jpk[m] && l.writesJPKV7M(m) && l.JPKStructure(m) == StructureV7K:
			s.Commands = append(s.Commands, fmt.Sprintf("aga books jpk-v7k %s --validate   # %s", m, i18n.T("the JPK_V7K korekta to file")))
		case jpk[m] && l.writesJPKV7M(m):
			s.Commands = append(s.Commands, fmt.Sprintf("aga books jpk-v7m %s --validate   # %s", m, i18n.T("the JPK_V7M korekta to file")))
		}
		if ue[m] && l.writesVATUE(m) {
			note, command := l.vatUEKorekta(m)
			if note != "" {
				s.Why = append(s.Why, note)
			}
			if command != "" {
				s.Commands = append(s.Commands, command)
			}
		}
		s.Commands = append(s.Commands, fmt.Sprintf(`aga books period amend %s --reason "%s"`, m, i18n.T("korekta filed on YYYY-MM-DD")))
	}
	return s, len(s.Why) > 0
}

// writesJPKV7M reports whether aga writes month m's JPK_V7M for these books:
// a month of JPK_V7M(3), and a jpk block, which a taxpayer filing by hand
// does not need
func (l *Ledger) writesJPKV7M(m Month) bool {
	return !m.Before(JPKV7M3Start) && l.Settings != nil && l.Settings.JPK != nil
}
