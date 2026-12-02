package kedu

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/xsd"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var update = flag.Bool("update", false, "rewrite the golden files")

func money(s string) books.Money { return books.NewMoney(decimal.RequireFromString(s)) }

func header() Header {
	born := books.NewDate(1990, time.January, 1)
	return Header{NIP: "5555555555", Payer: books.ZUSPayer{PESEL: "90010112349", REGON: "123456785", ShortName: "Kowalski Uslugi IT"},
		Taxpayer: books.JPKTaxpayer{FirstName: "Jan", Surname: "Kowalski", BirthDate: &born}}
}

// full is pełny ZUS with sickness on 5652 zł (the ZUS guide's May 2026
// numbers) and the 60% ryczałt health bracket
func full() books.ZUSDRAModel {
	return books.ZUSDRAModel{Period: books.NewMonth(2026, time.May), Code: books.TitleFull, AccidentRate: books.Fraction{Decimal: decimal.RequireFromString("0.0167")},
		SocialBase: money("5652.00"), SicknessBase: money("5652.00"), AccidentBase: money("5652.00"), HealthBase: money("5537.18"),
		Insured:    books.ZUSDRAContributions{Pension: money("1103.27"), Disability: money("452.16"), Sickness: money("138.47"), Accident: money("94.39")},
		LabourFund: money("138.47"), Health: money("498.35"),
		Taxation: books.ZUSDRATaxation{Revenue: money("41250.00"), Base: money("5537.18"), Contribution: money("498.35")}}
}

func first() books.ZUSDRAContent { return books.ZUSDRAContent{DRA: true, DRAIdentifier: "01"} }

type golden struct {
	name    string
	model   books.ZUSDRAModel
	content books.ZUSDRAContent
	// document is the payer's identity document, if the case has one
	document *books.ZUSIDDocument
}

// passport is a foreigner's passport, written as the settings may hold it
var passport = &books.ZUSIDDocument{Type: books.ZUSPassport, Number: "ab 1234567"}

func goldens() []golden {
	preferential := full()
	preferential.Code, preferential.SocialBase, preferential.SicknessBase, preferential.AccidentBase = books.TitlePreferential, money("1441.80"), money("0.00"), money("1441.80")
	preferential.Insured = books.ZUSDRAContributions{Pension: money("281.44"), Disability: money("115.34"), Sickness: money("0.00"), Accident: money("24.08")}
	preferential.LabourFund = money("0.00")

	relief := full()
	relief.Code, relief.SocialBase, relief.SicknessBase, relief.AccidentBase = books.TitleStartRelief, money("0.00"), money("0.00"), money("0.00")
	relief.Insured, relief.LabourFund = books.ZUSDRAContributions{Pension: money("0.00"), Disability: money("0.00"), Sickness: money("0.00"), Accident: money("0.00")}, money("0.00")

	smallPlus := full()
	smallPlus.Period, smallPlus.Code = books.NewMonth(2027, time.January), books.TitleSmallPlus
	smallPlus.SocialBase, smallPlus.SicknessBase, smallPlus.AccidentBase = money("1726.03"), money("1726.03"), money("1726.03")
	smallPlus.Insured = books.ZUSDRAContributions{Pension: money("336.92"), Disability: money("138.08"), Sickness: money("42.29"), Accident: money("28.83")}
	smallPlus.LabourFund = money("0.00")
	smallPlus.SmallPlus = &books.ZUSDRASmallPlus{Year: 2026, Revenue: money("84000.00"), Income: money("42000.00"), Base: money("1726.03")}

	holiday := full()
	holiday.Period = books.NewMonth(2026, time.December)
	holiday.Holiday = &books.ZUSDRAHoliday{Code: books.TitleHolidayFull, SicknessExempt: true, Exempt: full().Insured}
	holiday.Insured = books.ZUSDRAContributions{Pension: money("0.00"), Disability: money("0.00"), Sickness: money("0.00"), Accident: money("0.00")}
	holiday.LabourFund = money("0.00")

	sicknessDue := holiday
	sicknessDue.Holiday = &books.ZUSDRAHoliday{Code: books.TitleHolidayFull,
		Exempt: books.ZUSDRAContributions{Pension: money("1103.27"), Disability: money("452.16"), Sickness: money("0.00"), Accident: money("94.39")}}
	sicknessDue.Insured.Sickness = money("138.47")

	april := full()
	april.Period, april.Health = books.NewMonth(2026, time.April), money("4191.59")
	april.Settlement = &books.ZUSDRASettlement{Year: 2025, Revenue: money("61900.00"), AnnualBase: money("102590.16"), Annual: money("9233.11"),
		Declared: money("5539.87"), TopUp: money("3693.24"), Refund: money("0.00")}

	refund := april
	refund.Health = money("498.35")
	refund.Settlement = &books.ZUSDRASettlement{Year: 2025, Revenue: money("41000.00"), AnnualBase: money("61554.10"), Annual: money("5539.87"),
		Declared: money("5854.83"), TopUp: money("0.00"), Refund: money("314.96")}

	previous := full()
	previous.Taxation.PreviousYear, previous.Taxation.Revenue = true, money("57000.00")

	aprilHoliday := holiday
	aprilHoliday.Period, aprilHoliday.Health, aprilHoliday.Settlement = books.NewMonth(2026, time.April), april.Health, april.Settlement

	withdrawn := full()
	withdrawn.Period = books.NewMonth(2026, time.December)

	return []golden{
		{"full", full(), first(), nil},
		{"preferential", preferential, first(), nil},
		{"start-relief", relief, first(), nil},
		{"small-plus-first-month", smallPlus, books.ZUSDRAContent{DRA: true, DRAIdentifier: "01", Cz2: true, Cz2Identifier: "01"}, nil},
		{"cz2-alone", smallPlus, books.ZUSDRAContent{Cz2: true, Cz2Identifier: "02"}, nil},
		{"holiday", holiday, first(), nil},
		{"holiday-sickness-due", sicknessDue, first(), nil},
		{"april-top-up", april, first(), nil},
		{"april-refund", refund, first(), nil},
		{"april-holiday", aprilHoliday, first(), nil},
		{"previous-year", previous, first(), nil},
		{"korekta", full(), books.ZUSDRAContent{DRA: true, DRAIdentifier: "02"}, nil},
		{"holiday-withdrawn", withdrawn, books.ZUSDRAContent{DRA: true, DRAIdentifier: "02", CancelHoliday: books.TitleHolidayFull}, nil},
		{"holiday-code-changed", holiday, books.ZUSDRAContent{DRA: true, DRAIdentifier: "02", CancelHoliday: books.TitleHolidayPreferential}, nil},
		{"passport", holiday, first(), passport},
	}
}

func build(t *testing.T, g golden) (Doc, []byte) {
	t.Helper()
	h := header()
	h.Payer.IDDocument = g.document
	doc, err := Build(File{Model: g.model, Content: g.content, Day: books.NewDate(2026, time.November, 6), Version: "dev"}, h)
	require.NoError(t, err)
	data, err := Marshal(doc)
	require.NoError(t, err)
	return doc, data
}

// every case has a golden file, valid against the official schema
func TestBuild_Goldens(t *testing.T) {
	hasXmllint := exec.Command("xmllint", "--version").Run() == nil
	for _, g := range goldens() {
		t.Run(g.name, func(t *testing.T) {
			_, data := build(t, g)
			path := filepath.Join("testdata", g.name+".xml")
			if *update {
				require.NoError(t, os.WriteFile(path, data, 0o644))
			}
			want, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, string(want), string(data))
			if hasXmllint {
				assert.NoError(t, xsd.Validate(context.Background(), data, Schema))
			}
			_, again := build(t, g)
			assert.True(t, bytes.Equal(data, again), "two builds give the same bytes")
		})
	}
}

func dec(s string) decimal.Decimal {
	if s == "" {
		return decimal.Zero
	}
	return decimal.RequireFromString(s)
}

func add(ss ...string) string {
	t := decimal.Zero
	for _, s := range ss {
		t = t.Add(dec(s))
	}
	return t.StringFixed(2)
}

// the equations between the fields hold, independent of the golden files
func TestBuild_Equations(t *testing.T) {
	for _, g := range goldens() {
		doc, _ := build(t, g)
		if d := doc.DRA; d != nil {
			iv := d.IV
			assert.Equal(t, add(iv.P1, iv.P2), iv.P3, g.name+" IV.03")
			assert.Equal(t, add(iv.P19, iv.P20), iv.P21, g.name+" IV.21")
			assert.Equal(t, add(iv.P4, iv.P10), iv.P1, g.name+" IV.01 is the insured and the budget")
			assert.Equal(t, add(iv.P22, iv.P28), iv.P19, g.name+" IV.19")
			if iv.P6 != "" {
				assert.Equal(t, add(iv.P4, iv.P5), iv.P6, g.name+" IV.06")
			}
			if iv.P24 != "" {
				assert.Equal(t, add(iv.P22, iv.P23), iv.P24, g.name+" IV.24")
			}
			assert.Equal(t, add(iv.P6, iv.P24), iv.P37, g.name+" IV.37")
			assert.Equal(t, d.VI.Payable, d.VI.ToPay, g.name+" VI.07")
			labour := ""
			if d.VII != nil {
				labour = d.VII.ToPay
			}
			assert.Equal(t, add(iv.P37, d.VI.ToPay, labour), d.IX.ToPay, g.name+" IX.02")
			assert.Equal(t, g.model.Due().StringFixed(2), d.IX.ToPay, g.name+" Due")
			assert.Equal(t, g.content.DRAIdentifier, d.I.Identifier.Number)
			if x := d.X; x != nil {
				assert.Equal(t, x.HealthBase, d.XI.Base, g.name+" X.05 is the base of XI")
			}
			if s := d.XII; s != nil {
				assert.True(t, (s.TotalTopUp == "") != (s.TotalRefund == ""), g.name+" one total of XII")
			}
		}
		for _, r := range doc.RCA {
			b := r.III.B
			assert.Equal(t, add(b.BudgetPension, b.BudgetDisability, b.BudgetSickness, b.BudgetAccident, b.InsuredSickness), b.Total, g.name+" RCA III.B 29")
			assert.Equal(t, g.content.DRAIdentifier, r.I.Identifier.Number, g.name+" an RCA takes the DRA's identifier")
		}
	}
}

// the layout of the documents a file holds
func TestBuild_Documents(t *testing.T) {
	for _, tt := range []struct {
		name string
		want string
	}{
		{"full", "DRA"}, {"small-plus-first-month", "DRA DRA2"}, {"cz2-alone", "DRA2"}, {"holiday", "DRA RCA:0514 RCA:0510"},
		{"holiday-withdrawn", "DRA RCA:0514"}, {"holiday-code-changed", "DRA RCA:0514 RCA:0510 RCA:0574"},
		{"passport", "DRA RCA:0514 RCA:0510"},
	} {
		var g golden
		for _, x := range goldens() {
			if x.name == tt.name {
				g = x
			}
		}
		doc, _ := build(t, g)
		got := ""
		ids := 0
		if doc.DRA != nil {
			got, ids = "DRA", 1
			assert.Equal(t, 1, doc.DRA.ID)
		}
		for _, r := range doc.RCA {
			ids++
			assert.Equal(t, ids, r.ID, tt.name)
			got += " RCA:" + r.III.B.Code.Code
		}
		if doc.DRA2 != nil {
			ids++
			assert.Equal(t, ids, doc.DRA2.ID, tt.name)
			got += " DRA2"
		}
		assert.Equal(t, tt.want, trimSpace(got), tt.name)
	}
}

func trimSpace(s string) string {
	for len(s) > 0 && s[0] == ' ' {
		s = s[1:]
	}
	return s
}

// a holiday month leaves blocks X–XII of the DRA to the RCAs; ulga na start
// has no accident rate; Fundusz Pracy only when due
func TestBuild_Blocks(t *testing.T) {
	byName := map[string]Doc{}
	for _, g := range goldens() {
		doc, _ := build(t, g)
		byName[g.name] = doc
	}
	h := byName["holiday"].DRA
	assert.Nil(t, h.X)
	assert.Nil(t, h.XI)
	assert.Equal(t, "0.00", h.IV.P37, "the budget pays it all")
	assert.Nil(t, byName["april-holiday"].DRA.XII, "the settlement goes in the RCA")
	assert.NotNil(t, byName["april-holiday"].RCA[1].III.F)
	assert.Equal(t, "", byName["start-relief"].DRA.III.AccidentRate)
	assert.Equal(t, "1.67", byName["full"].DRA.III.AccidentRate)
	assert.Nil(t, byName["preferential"].DRA.VII)
	assert.Equal(t, "true", byName["previous-year"].DRA.XI.PreviousYear)
	assert.Equal(t, "57000.00", byName["previous-year"].DRA.XI.PrevRevenue)
	assert.Equal(t, "", byName["previous-year"].DRA.XI.Revenue)
	r := byName["april-refund"].DRA.XII
	assert.Equal(t, "314.96 314.96", r.Refund+" "+r.TotalRefund)
	assert.Equal(t, "KOWALSKI JAN KOWALSKI USLUGI IT", h.II.Surname+" "+h.II.FirstName+" "+h.II.ShortName)
	assert.Equal(t, 2027, byName["small-plus-first-month"].DRA2.I.Year, "the year the base is for")
}

func TestBuild_Refused(t *testing.T) {
	f := File{Model: full(), Content: first(), Day: books.NewDate(2026, time.November, 6), Version: "dev"}
	h := header()
	h.Payer.PESEL = ""
	_, err := Build(f, h)
	assert.EqualError(t, err, "the KEDU file of 2026-05 needs the payer's PESEL and REGON (the zus block of settings.json)")

	f.Content = books.ZUSDRAContent{DRA: true, DRAIdentifier: "40"}
	_, err = Build(f, header())
	assert.EqualError(t, err, `identifier "40" must be 01 to 39`)

	f.Content = books.ZUSDRAContent{Nothing: true}
	_, err = Build(f, header())
	assert.EqualError(t, err, "the KEDU file of 2026-05 would hold no document")
}

func TestHeader_Digest(t *testing.T) {
	h := header()
	other := header()
	other.Payer.REGON = "12345678512347"
	assert.NotEqual(t, h.Digest(), other.Digest())
	assert.Equal(t, h.Digest(), header().Digest())

	// without a document the digest is the one files were written with
	// before the document existed
	data, err := json.Marshal([]string{"5555555555", "123456785", "90010112349", "KOWALSKI USLUGI IT", "KOWALSKI", "JAN", "1990-01-01"})
	require.NoError(t, err)
	sum := sha256.Sum256(data)
	assert.Equal(t, hex.EncodeToString(sum[:]), h.Digest())

	withPassport := header()
	withPassport.Payer.IDDocument = passport
	assert.NotEqual(t, h.Digest(), withPassport.Digest())
	newPassport := header()
	newPassport.Payer.IDDocument = &books.ZUSIDDocument{Type: books.ZUSPassport, Number: "CD7654321"}
	assert.NotEqual(t, withPassport.Digest(), newPassport.Digest(), "a new passport is another file")
	spaced := header()
	spaced.Payer.IDDocument = &books.ZUSIDDocument{Type: books.ZUSPassport, Number: "AB 123 4567"}
	assert.Equal(t, withPassport.Digest(), spaced.Digest(), "the digest is of what is written")
}

// every document's block II names the identity document: the DRA, both RCA
// of a holiday and a DRA cz. II
func TestBuild_IdentityDocument(t *testing.T) {
	var holiday, smallPlus golden
	for _, g := range goldens() {
		switch g.name {
		case "passport":
			holiday = g
		case "small-plus-first-month":
			smallPlus = g
		}
	}
	doc, _ := build(t, holiday)
	blocks := []payer{doc.DRA.II}
	for _, r := range doc.RCA {
		blocks = append(blocks, r.II)
	}
	smallPlus.document = &books.ZUSIDDocument{Type: books.ZUSIDCard, Number: "abs123456"}
	doc, _ = build(t, smallPlus)
	blocks = append(blocks, doc.DRA.II, doc.DRA2.II)
	want := []string{"2 AB1234567", "2 AB1234567", "2 AB1234567", "1 ABS123456", "1 ABS123456"}
	for i, b := range blocks {
		assert.Equal(t, want[i], b.DocKind+" "+b.DocNumber, i)
	}

	doc, _ = build(t, goldens()[0])
	assert.Equal(t, "", doc.DRA.II.DocKind+doc.DRA.II.DocNumber, "no document, no 04 and 05")
}

// a preview takes the payer as it is: without a PESEL or REGON Build refuses
// and BuildPreview leaves block II 02 and 03, and the insured's identifier,
// empty
func TestBuildPreview_NoIdentity(t *testing.T) {
	var holiday golden
	for _, g := range goldens() {
		if g.name == "holiday" {
			holiday = g
		}
	}
	require.NotEmpty(t, holiday.name)
	f := File{Model: holiday.model, Content: holiday.content, Day: books.NewDate(2026, 10, 6), Version: "test"}
	h := Header{NIP: "5250000001", Taxpayer: books.JPKTaxpayer{Surname: "Kowalski", FirstName: "Jan"}}
	_, err := Build(f, h)
	assert.EqualError(t, err, "the KEDU file of "+holiday.model.Period.String()+" needs the payer's PESEL and REGON (the zus block of settings.json)")

	doc, err := BuildPreview(f, h)
	require.NoError(t, err)
	assert.Equal(t, "", doc.DRA.II.PESEL)
	assert.Equal(t, "", doc.DRA.II.REGON)
	assert.Equal(t, "5250000001", doc.DRA.II.NIP)
	require.Len(t, doc.RCA, 2)
	assert.Equal(t, "", doc.RCA[0].III.A.Identifier)
	assert.Equal(t, "KOWALSKI", doc.RCA[0].III.A.Surname)
	data, err := Marshal(doc)
	require.NoError(t, err)
	assert.NotContains(t, string(data), "<p3></p3>", "an empty PESEL is left out of block II")
}
