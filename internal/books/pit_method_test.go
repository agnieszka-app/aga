package books

import (
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPITMethodValidate(t *testing.T) {
	recorded := mustDate("2026-02-10")
	for _, tc := range []struct {
		name string
		m    PITMethod
		want string
	}{
		{"cash", PITMethod{Year: 2026, Method: PITCash, RecordedOn: recorded}, ""},
		{"cash with boundary", PITMethod{Year: 2026, Method: PITCash, Boundary: BoundaryIssueYear, RecordedOn: recorded}, ""},
		{"accrual", PITMethod{Year: 2027, Method: PITAccrual, RecordedOn: recorded}, ""},
		{"before kasowy PIT", PITMethod{Year: 2024, Method: PITCash, RecordedOn: recorded}, "year from 2025 and recorded_on are required"},
		{"no recorded_on", PITMethod{Year: 2026, Method: PITCash}, "year from 2025 and recorded_on are required"},
		{"boundary on accrual", PITMethod{Year: 2026, Method: PITAccrual, Boundary: BoundaryKeepAccrual, RecordedOn: recorded}, "boundary is only for method cash"},
		{"unknown boundary", PITMethod{Year: 2026, Method: PITCash, Boundary: "later", RecordedOn: recorded}, `boundary "later" is not keep_accrual or issue_year`},
		{"unknown method", PITMethod{Year: 2026, Method: "kasowy", RecordedOn: recorded}, `method "kasowy" is not accrual or cash`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probs := tc.m.Validate()
			if tc.want == "" {
				assert.Empty(t, probs)
				return
			}
			require.Len(t, probs, 1)
			assert.Equal(t, tc.want, probs[0].Message)
		})
	}

	r := SaleRates{Invoice: "FV/1", Items: []ItemRate{{Item: 1, Rate: frac("0.12"), Source: RateSourceDefault}}, PITMethod: "kasowy"}
	require.Len(t, r.Validate(), 1)
	assert.Equal(t, `pit_method "kasowy" is not accrual or cash`, r.Validate()[0].Message)
}

func TestLoadPITMethod(t *testing.T) {
	fsys := validInputsFS()
	fsys[PITMethodPath(2026)] = &fstest.MapFile{Data: []byte(`{"schema":"pit-method/v1","year":2026,"method":"cash","recorded_on":"2026-02-10"}`)}
	in, probs, err := LoadInputs(fsys)
	require.NoError(t, err)
	assert.Empty(t, probs)
	require.Len(t, in.PITMethods, 1)
	assert.Equal(t, PITCash, in.PITMethods[0].Method)

	fsys[PITMethodPath(2027)] = &fstest.MapFile{Data: []byte(`{"schema":"pit-method/v1","year":2026,"method":"accrual","recorded_on":"2026-12-10"}`)}
	_, probs, err = LoadInputs(fsys)
	require.NoError(t, err, "a misplaced record is a problem")
	assert.Contains(t, joinProblems(probs), "PIT method for 2026 belongs at inputs/pit-method/2026.json")
}

// pitSale is a sale issued on issued for a service ending on ended, with an
// optional per-invoice method
func pitSale(issued, ended, override string) Sale {
	s := Sale{Invoice: SaleInvoice{Number: "FV/1", IssueDate: mustDate(issued), ServicePeriod: Period{From: mustDate(ended).Month().FirstDay(), To: mustDate(ended)}}}
	if override != "" {
		s.Rates = &SaleRates{PITMethod: override}
	}
	return s
}

func TestPITMethodOf(t *testing.T) {
	recorded := mustDate("2026-02-10")
	ledger := func(records ...PITMethod) *Ledger {
		l := &Ledger{PITMethods: map[int]PITMethod{}}
		for _, r := range records {
			r.RecordedOn = recorded
			l.PITMethods[r.Year] = r
		}
		return l
	}
	cash2026 := PITMethod{Year: 2026, Method: PITCash}
	accrual2027 := PITMethod{Year: 2027, Method: PITAccrual}

	for _, tc := range []struct {
		name    string
		l       *Ledger
		sale    Sale
		want    string
		comment string
	}{
		{"no record", ledger(), pitSale("2026-10-05", "2026-09-30", ""), PITAccrual, "accrual by default"},
		{"cash year", ledger(cash2026), pitSale("2026-10-05", "2026-09-30", ""), PITCash, ""},
		{"record continues", ledger(cash2026), pitSale("2028-03-05", "2028-02-29", ""), PITCash, "until the next record"},
		{"back to accrual", ledger(cash2026, accrual2027), pitSale("2027-02-05", "2027-01-31", ""), PITAccrual, ""},
		{"issue year decides on leaving cash", ledger(cash2026, accrual2027), pitSale("2026-12-30", "2027-01-31", ""), PITCash, "art. 14c ust. 8"},
		{"issue year decides on entering cash", ledger(cash2026), pitSale("2025-12-30", "2026-01-31", ""), PITAccrual, "art. 14c ust. 9"},
		{"reverse boundary", ledger(cash2026, accrual2027), pitSale("2027-01-05", "2026-12-31", ""), PITAccrual, "issued in an accrual year: revenue at the end of the service, in the cash year's December"},
		{"boundary keeps accrual", ledger(cash2026), pitSale("2026-01-05", "2025-12-31", ""), PITAccrual, "the record's default"},
		{"boundary issue year", ledger(PITMethod{Year: 2026, Method: PITCash, Boundary: BoundaryIssueYear}), pitSale("2026-01-05", "2025-12-31", ""), PITCash, ""},
		{"override issue year on a boundary", ledger(cash2026), pitSale("2026-01-05", "2025-12-31", PITCash), PITCash, ""},
		{"override keeps accrual on a boundary", ledger(PITMethod{Year: 2026, Method: PITCash, Boundary: BoundaryIssueYear}), pitSale("2026-01-05", "2025-12-31", PITAccrual), PITAccrual, ""},
		{"excluded invoice", ledger(cash2026), pitSale("2026-10-05", "2026-09-30", PITAccrual), PITAccrual, "related party, say"},
		{"cash override in an accrual year", ledger(), pitSale("2026-10-05", "2026-09-30", PITCash), PITAccrual, "refused, reported"},
		{"service before 2025", ledger(PITMethod{Year: 2025, Method: PITCash, Boundary: BoundaryIssueYear}), pitSale("2025-01-10", "2024-12-31", PITCash), PITAccrual, "art. 5: recognised before 2025"},
		{"issued before 2025", ledger(PITMethod{Year: 2025, Method: PITCash}), pitSale("2024-12-30", "2025-01-31", ""), PITAccrual, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, tc.l.pitMethodOf(tc.sale), tc.comment)
		})
	}

	l := ledger()
	l.Sales = []Sale{pitSale("2026-10-05", "2026-09-30", PITCash)}
	l.checkPITOverrides()
	require.Len(t, l.Problems, 1)
	assert.Equal(t, "pit_method cash: 2026 is not a kasowy PIT year (aga books pit-method 2026 --method cash)", l.Problems[0].Message)
	assert.Equal(t, "2026-09", l.Problems[0].Period)

	l = ledger(PITMethod{Year: 2025, Method: PITCash})
	l.Sales = []Sale{pitSale("2025-01-10", "2024-12-31", PITCash)}
	l.checkPITOverrides()
	require.Len(t, l.Problems, 1)
	assert.Equal(t, "pit_method cash: kasowy PIT applies to invoices issued from 2025 whose revenue did not arise before 2025", l.Problems[0].Message)
}
