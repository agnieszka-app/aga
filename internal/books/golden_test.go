package books

import (
	"flag"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// go test ./internal/books -run TestGolden -update regenerates expected/ (and
// the closed snapshots of scenarios with a before/ directory); review the diff
var update = flag.Bool("update", false, "regenerate golden files")

// replayScenario replays a testdata scenario the way the commands do: inputs
// plus the snapshots under periods/
func replayScenario(t *testing.T, dir string) *Ledger {
	t.Helper()
	in, probs, err := LoadInputs(os.DirFS(dir))
	require.NoError(t, err)

	var snapshots []PeriodExport
	names, _ := filepath.Glob(filepath.Join(dir, PeriodsDir, "*.json"))
	for _, name := range names {
		data, err := os.ReadFile(name)
		require.NoError(t, err)
		snap, err := DecodeSnapshot(data)
		require.NoError(t, err)
		snapshots = append(snapshots, snap)
	}
	return Replay(in, probs, ClosedFrom(LatestSnapshots(snapshots)))
}

// closeBefore writes the snapshot of the month the scenario's before/ inputs
// closed: September 2026, or the month named in before/close-month
func closeBefore(t *testing.T, dir string) {
	t.Helper()
	m := september
	if data, err := os.ReadFile(filepath.Join(dir, "before", "close-month")); err == nil {
		m, err = ParseMonth(strings.TrimSpace(string(data)))
		require.NoError(t, err)
	}
	before := replayScenario(t, filepath.Join(dir, "before"))
	snap, err := before.Close(m)
	require.NoError(t, err)
	snap.InputCommit = "golden"
	data, err := MarshalExport(snap)
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(dir, PeriodsDir), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, PeriodsDir, m.String()+".json"), data, 0o644))
}

func TestGolden(t *testing.T) {
	scenarios, err := os.ReadDir("testdata")
	require.NoError(t, err)

	for _, sc := range scenarios {
		if !sc.IsDir() {
			continue // other goldens, such as the shipped params
		}
		dir := filepath.Join("testdata", sc.Name())
		t.Run(sc.Name(), func(t *testing.T) {
			if _, err := os.Stat(filepath.Join(dir, "before")); err == nil && *update {
				closeBefore(t, dir)
			}

			files, err := replayScenario(t, dir).Derived()
			require.NoError(t, err)

			expectedDir := filepath.Join(dir, "expected")
			if *update {
				require.NoError(t, os.RemoveAll(expectedDir))
				for name, data := range files {
					p := filepath.Join(expectedDir, filepath.FromSlash(name))
					require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
					require.NoError(t, os.WriteFile(p, data, 0o644))
				}
			}

			expected := map[string][]byte{}
			err = filepath.WalkDir(expectedDir, func(p string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}
				rel, _ := filepath.Rel(expectedDir, p)
				data, err := os.ReadFile(p)
				expected[filepath.ToSlash(rel)] = data
				return err
			})
			require.NoError(t, err, "missing expected files; run with -update")
			for _, m := range CompareDerived(files, expected) {
				t.Errorf("%s: %s (run with -update and review the diff)", m.Path, m.Issue)
			}
		})
	}
}

// spot checks pin the figures that matter, so a regenerated golden file
// cannot silently change them

func TestGolden_SeptemberEUR(t *testing.T) {
	l := replayScenario(t, "testdata/september-eur")
	require.Empty(t, l.Problems)
	e := l.Export(september)

	assert.Equal(t, "2026-09-29", e.FX[0].EffectiveDate.String())
	assert.Equal(t, "21014.50", e.Register[0].Amount.StringFixed(2))
	// 21014.50 - 1788.29 - 241.98 = 18984.23 -> 18984; 12% -> 2278
	assert.Equal(t, "2278", e.PIT.Tax.StringFixed(0))
	assert.Equal(t, "21015", e.VAT.P11.StringFixed(0))
	assert.Equal(t, "21015", e.VATUE.Services[0].Amount.StringFixed(0))
	assert.Equal(t, "483.95", e.ZUS.Expected.Health.StringFixed(2))
	assert.Equal(t, "1788.29", e.ZUS.Expected.SocialTotal.StringFixed(2))
}

func TestGolden_DeductionsCarry(t *testing.T) {
	l := replayScenario(t, "testdata/deductions-carry")
	require.Empty(t, l.Problems)

	feb := l.Export(NewMonth(2026, time.February))
	assert.Equal(t, "3000.00", feb.PIT.CarryOut.StringFixed(2))
	mar := l.Export(NewMonth(2026, time.March))
	assert.Equal(t, "0", mar.PIT.Tax.StringFixed(0), "5000 - 2000 - 3000")
	assert.Equal(t, "0.00", mar.PIT.CarryOut.StringFixed(2))
	assert.Equal(t, "420.86", mar.ZUS.Expected.SocialTotal.StringFixed(2), "preferential without sickness")
}

func TestGolden_Corrections(t *testing.T) {
	original := replayScenario(t, "testdata/correction-original")
	require.Empty(t, original.Problems)
	oct := original.Export(october)
	assert.True(t, oct.PIT.Revenue.IsZero())
	require.Len(t, oct.KorektaNeeded, 1)
	assert.Equal(t, []string{DeclPPE, DeclJPK, DeclVATUE}, oct.KorektaNeeded[0].Declarations)

	current := replayScenario(t, "testdata/correction-current")
	require.Empty(t, current.Problems)
	oct = current.Export(october)
	require.Len(t, oct.Register, 1)
	assert.Equal(t, "-840.58", oct.Register[0].Amount.StringFixed(2))
	assert.True(t, strings.HasPrefix(oct.Register[0].Notes, "korekta FV/2026/09/001"))
	assert.Equal(t, []string{DeclJPK, DeclVATUE}, oct.KorektaNeeded[0].Declarations)
}

func TestGolden_StartJanuary(t *testing.T) {
	jan := NewMonth(2026, time.January)

	completion := replayScenario(t, "testdata/start-january-completion")
	require.Empty(t, completion.Problems)
	assert.Equal(t, []string{"2026-01"}, monthStrings(completion.Open), "December is never a books month")
	e := completion.Export(jan)
	// December rate 4.2030 (30 Dec), January payment rate 4.2013 (13 Jan)
	assert.Equal(t, "-8.50", e.Register[0].Amount.StringFixed(2))
	assert.Equal(t, "21006.50", e.PIT.Revenue.StringFixed(2), "January invoice 21015.00 plus the December difference")
	assert.Equal(t, "1788.29", e.PIT.SocialPaid.StringFixed(2), "December ZUS paid in January")
	require.Len(t, e.VAT.Rows, 1, "only the January invoice; December's VAT was settled in December")
	assert.Equal(t, "FV/2026/01/001", e.VAT.Rows[0].Invoice)

}

func TestGolden_StartJuly(t *testing.T) {
	l := replayScenario(t, "testdata/start-july")
	require.Empty(t, l.Problems)
	e := l.Export(NewMonth(2026, time.July))
	assert.Equal(t, 8, e.Register[0].LP)
	assert.Equal(t, "500.00", e.PIT.CarryIn.StringFixed(2))
	assert.Equal(t, "602", e.PIT.Base.StringFixed(0))
	assert.Equal(t, "806.58", e.ZUS.Expected.Health.StringFixed(2), "opening YTD revenue moves the bracket")
}

func TestGolden_ZUSStartRelief(t *testing.T) {
	l := replayScenario(t, "testdata/zus-start-relief")
	require.Empty(t, l.Problems)

	// business started 2026-02-16: partial February plus March to August
	for _, m := range []time.Month{time.February, time.March, time.August} {
		z := l.Export(NewMonth(2026, m)).ZUS
		assert.Equal(t, ZUSStartRelief, z.ZUSType, m)
		assert.Equal(t, "2026-08-31", z.ReliefEnds.String(), m)
		assert.Equal(t, "0.00", z.Expected.SocialTotal.StringFixed(2), m)
		assert.Equal(t, "0.00", z.Expected.LabourFund.StringFixed(2), m)
		assert.Equal(t, "483.95", z.Expected.Health.StringFixed(2), "health is due under the ulga")
	}
	sep := l.Export(september).ZUS
	assert.Equal(t, ZUSPreferential, sep.ZUSType)
	assert.Equal(t, "420.86", sep.Expected.SocialTotal.StringFixed(2))
	assert.Equal(t, "0.00", sep.Difference.Social.StringFixed(2), "paid as expected")
}

func TestGolden_ZUSHoliday(t *testing.T) {
	l := replayScenario(t, "testdata/zus-holiday")
	require.Empty(t, l.Problems)

	// preferential ZUS from 2026-05-01, wakacje składkowe in July
	july := l.Export(NewMonth(2026, time.July))
	require.NotNil(t, july.ZUS.Holiday)
	assert.Equal(t, "420.86", july.ZUS.Holiday.Exempt.SocialTotal.StringFixed(2))
	assert.Equal(t, "0.00", july.ZUS.Expected.SocialTotal.StringFixed(2))
	assert.Equal(t, "0.00", july.ZUS.Expected.LabourFund.StringFixed(2))
	assert.Equal(t, "483.95", july.ZUS.Expected.Health.StringFixed(2), "health stays due")
	assert.Equal(t, "0.00", july.ZUS.Difference.Social.StringFixed(2), "paid as expected: health only")
	for _, m := range []time.Month{time.June, time.August} {
		z := l.Export(NewMonth(2026, m)).ZUS
		assert.Nil(t, z.Holiday, m)
		assert.Equal(t, "420.86", z.Expected.SocialTotal.StringFixed(2), m)
	}

	// PPE deducts by payment date: July and September deduct a full DRA,
	// August the holiday's health-only one
	for _, m := range []time.Month{time.July, time.September} {
		assert.Equal(t, "420.86", l.Export(NewMonth(2026, m)).PIT.SocialPaid.StringFixed(2), m)
	}
	aug := l.Export(NewMonth(2026, time.August)).PIT
	assert.Equal(t, "0.00", aug.SocialPaid.StringFixed(2))
	assert.Equal(t, "241.98", aug.HealthPaidHalf.StringFixed(2), "half of 483.95")
}

func TestGolden_ZUSPartialMonth(t *testing.T) {
	l := replayScenario(t, "testdata/zus-partial-month")
	require.Empty(t, l.Problems)

	// business started 2026-05-16 on preferential ZUS: 16 of May's 31 days
	may := l.Export(NewMonth(2026, time.May)).ZUS
	require.NotNil(t, may.PartialMonth)
	assert.Equal(t, "1441.80 16", may.PartialMonth.FullMonthBase.StringFixed(2)+" "+strconv.Itoa(may.PartialMonth.InsuredDays))
	assert.Equal(t, "744.15", may.SocialBase.StringFixed(2))
	assert.Equal(t, "217.22", may.Expected.SocialTotal.StringFixed(2))
	assert.Equal(t, "483.95", may.Expected.Health.StringFixed(2), "health is not reduced")
	assert.Equal(t, "0.00", may.Difference.Social.StringFixed(2), "paid as expected")

	june := l.Export(NewMonth(2026, time.June)).ZUS
	assert.Nil(t, june.PartialMonth)
	assert.Equal(t, "1441.80", june.SocialBase.StringFixed(2))
	assert.Equal(t, "420.86", june.Expected.SocialTotal.StringFixed(2))
	assert.Equal(t, "0.00", june.Difference.Social.StringFixed(2))
}

func TestGolden_ZUSSmallPlus(t *testing.T) {
	// the 2027 params are synthetic: the 2026 figures plus small_plus_revenue_limit
	l := replayScenario(t, "testdata/zus-small-plus")
	require.Empty(t, l.Problems)

	assert.Equal(t, ZUSFull, l.Export(september).ZUS.ZUSType)
	jan := l.Export(NewMonth(2027, time.January)).ZUS
	assert.Equal(t, ZUSSmallPlus, jan.ZUSType)
	require.NotNil(t, jan.SmallPlus)
	assert.Equal(t, "books", jan.SmallPlus.IncomeSource)
	require.NotNil(t, jan.SmallPlus.AnnualRevenue)
	assert.Equal(t, "21014.50", jan.SmallPlus.AnnualRevenue.StringFixed(2), "the 2026 register revenue")
	assert.Equal(t, "10507.25", jan.SmallPlus.AnnualIncome.StringFixed(2), "half the revenue")
	assert.Equal(t, 365, jan.SmallPlus.BusinessDays)
	// 10507.25 ÷ 365 × 30 = 863.61, halved 431.81, below the preferential
	// base 30% × 4806
	assert.Equal(t, "431.81", jan.SmallPlus.ComputedBase.StringFixed(2))
	assert.Equal(t, "1441.80", jan.SocialBase.StringFixed(2))
	assert.Equal(t, "420.86", jan.Expected.SocialTotal.StringFixed(2))
}

func TestGolden_FilesStayEnglishInEveryLanguage(t *testing.T) {
	l := replayScenario(t, "testdata/problems")
	require.Len(t, l.Problems, 4, "the scenario is about problems")
	english, err := l.Derived()
	require.NoError(t, err)

	old := i18n.Current()
	t.Cleanup(func() { i18n.Set(old) })
	for _, lang := range []i18n.Lang{i18n.PL} {
		i18n.Set(lang)
		files, err := replayScenario(t, "testdata/problems").Derived()
		require.NoError(t, err)
		assert.Empty(t, CompareDerived(english, files), "derived files under %s", lang)
	}
}

func TestGolden_PurchaseSaaS(t *testing.T) {
	l := replayScenario(t, "testdata/purchase-saas")
	require.Empty(t, l.Problems)
	assert.Equal(t, []string{"2026-08", "2026-09"}, monthStrings(l.Open), "the annual subscription opens no 2027 months")
	v := l.Export(september).VAT

	require.Len(t, v.ImportRows, 2)
	// 199.00 USD × 3.8002 (2 Sep, the day before the payment) = 756.24; 23% = 173.94
	assert.Equal(t, "K_27 756.24 173.94", v.ImportRows[0].Field+" "+v.ImportRows[0].Net.StringFixed(2)+" "+v.ImportRows[0].VAT.StringFixed(2))
	// 20.00 EUR × 4.2029 (29 Sep, the day before completion) = 84.06; 23% = 19.33
	assert.Equal(t, "K_29 84.06 19.33", v.ImportRows[1].Field+" "+v.ImportRows[1].Net.StringFixed(2)+" "+v.ImportRows[1].VAT.StringFixed(2))
	require.Len(t, v.PurchaseRows, 2)
	assert.Equal(t, "756 174 84 19 840 193", strings.Join([]string{v.P27.StringFixed(0), v.P28.StringFixed(0),
		v.P29.StringFixed(0), v.P30.StringFixed(0), v.P42.StringFixed(0), v.P43.StringFixed(0)}, " "))
	assert.Equal(t, "0", v.VATDue.StringFixed(0), "self-assessed and deducted in the same month")
	assert.True(t, v.P53.IsZero())
	assert.Equal(t, "193 193", v.P38.StringFixed(0)+" "+v.P48.StringFixed(0))
	assert.Equal(t, "21015", v.P11.StringFixed(0), "sales unchanged")
}

// vatLine lists a month's purchase totals and surplus chain
func vatLine(v VATMonth) string {
	return strings.Join([]string{v.P40.StringFixed(0), v.P41.StringFixed(0), v.P42.StringFixed(0), v.P43.StringFixed(0),
		v.P39.StringFixed(0), v.P48.StringFixed(0), v.P53.StringFixed(0), v.P54.StringFixed(0), v.P62.StringFixed(0), v.VATDue.StringFixed(0)}, " ")
}

func TestGolden_PurchaseDomestic(t *testing.T) {
	l := replayScenario(t, "testdata/purchase-domestic")
	require.Empty(t, l.Problems)

	// September: workstation 2760 in K_41; accounting 92 + half the fuel 23 in K_43
	sep, _ := l.VAT(september)
	assert.Equal(t, "12000 2760 500 115 0 2875 2875 0 2875 0", vatLine(sep))
	// October: the electricity paid on 5 October (supplier on the metoda kasowa)
	// and the correction lowering the accounting by 23, received 12 October
	oct, _ := l.VAT(october)
	assert.Equal(t, "0 0 900 207 2875 3082 3082 0 3082 0", vatLine(oct))
	require.Len(t, oct.PurchaseRows, 2)
	assert.Equal(t, "BFK MK", oct.PurchaseRows[1].KSeFMarker+" "+oct.PurchaseRows[1].DocumentType)
	// November: 3000 of the surplus refunded in 60 days, 82 carried on
	nov, _ := l.VAT(NewMonth(2026, time.November))
	assert.Equal(t, "0 0 0 0 3082 3082 3082 3000 82 0", vatLine(nov))
	assert.Equal(t, 40, nov.RefundDays)
	assert.Equal(t, "21015", sep.P11.StringFixed(0), "sales unchanged")
}

func TestGolden_PurchaseDomesticCash(t *testing.T) {
	l := replayScenario(t, "testdata/purchase-domestic-cash")
	require.Empty(t, l.Problems)

	sep, _ := l.VAT(september)
	assert.Empty(t, sep.PurchaseRows, "nothing paid in September, nothing deducted")
	// 10000 of 15498 paid in October: 64.52% of each amount, plus the electricity
	oct, _ := l.VAT(october)
	assert.Equal(t, "7743 1781 1323 304 0 2085 2085 0 2085 0", vatLine(oct))
	nov, _ := l.VAT(NewMonth(2026, time.November))
	assert.Equal(t, "4257 979 177 41 2085 3105 3105 0 3105 0", vatLine(nov), "the rest when paid in November")
}

func TestGolden_PurchaseDomesticClosed(t *testing.T) {
	l := replayScenario(t, "testdata/purchase-domestic-closed")
	found := problemsOfKind(l, KindClosedVATChanged)
	require.Len(t, found, 1)
	assert.Equal(t, "purchase biuro-rachunkowe-sp-z-o-o--FV-0412-09-2026 in 2026-09", found[0].Subject)
	assert.Equal(t, []Month{september}, l.ChangedClosedMonths())
	oct, _ := l.VAT(october)
	assert.Equal(t, "230", oct.P39.StringFixed(0), "October starts from the P_62 filed for September")
}
