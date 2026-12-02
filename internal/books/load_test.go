package books

import (
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const validMetaJSON = `{"schema":"import-meta/v1","invoice":"FV/2026/09/001","imported_on":"2026-10-06","source_file":"FV_2026_09_001.pdf"}`

func validInputsFS() fstest.MapFS {
	return fstest.MapFS{
		"inputs/settings.json":                                   {Data: []byte(validSettingsJSON)},
		"inputs/params/2026.json":                                {Data: []byte(validParamsJSON)},
		"inputs/sales/2026/FV-2026-09-001.json":                  {Data: []byte(validInvoiceJSON)},
		"inputs/sales/2026/FV-2026-09-001.meta.json":             {Data: []byte(validMetaJSON)},
		"inputs/ksef/FV-2026-09-001.json":                        {Data: []byte(`{"schema":"ksef-number/v1","invoice":"FV/2026/09/001","ksef_number":"K-1","recorded_on":"2026-10-06"}`)},
		"inputs/payments/2026/2026-10-14_FV-2026-09-001_01.json": {Data: []byte(`{"schema":"payment/v1","invoice":"FV/2026/09/001","date":"2026-10-14","amount":"5000","currency":"EUR","seq":1}`)},
		"inputs/zus/2026/2026-10-18.json":                        {Data: []byte(`{"schema":"zus-payment/v1","date":"2026-10-18","for_month":"2026-10","social":"1600","labour_fund":"0","health":"830"}`)},
		"inputs/fx/nbp/EUR/2026-09-20_2026-09-30.json":           {Data: []byte(`{"schema":"fx-rates/v1","source":"nbp","currency":"EUR","covered":{"from":"2026-09-20","to":"2026-09-30"},"rates":[{"table":"189/A/NBP/2026","effective_date":"2026-09-29","rate":"4.2700"}]}`)},
	}
}

func TestLoadInputs_Valid(t *testing.T) {
	in, probs, err := LoadInputs(validInputsFS())
	require.NoError(t, err)
	assert.Empty(t, probs)

	require.NotNil(t, in.Settings)
	assert.Contains(t, in.Params, 2026)
	require.Len(t, in.Sales, 1)
	assert.Equal(t, "2026-10-06", in.Sales[0].Meta.ImportedOn.String())
	assert.Len(t, in.KSeF, 1)
	assert.Len(t, in.Payments, 1)
	assert.Len(t, in.ZUS, 1)
	assert.Len(t, in.FX, 1)
	assert.Len(t, in.Hash, 64)
}

func TestLoadInputs_HashFollowsContent(t *testing.T) {
	a, _, err := LoadInputs(validInputsFS())
	require.NoError(t, err)
	b, _, err := LoadInputs(validInputsFS())
	require.NoError(t, err)
	assert.Equal(t, a.Hash, b.Hash)

	changed := validInputsFS()
	changed["inputs/zus/2026/2026-10-18.json"] = &fstest.MapFile{Data: []byte(`{"schema":"zus-payment/v1","date":"2026-10-18","for_month":"2026-10","social":"1600","labour_fund":"0","health":"831"}`)}
	c, _, err := LoadInputs(changed)
	require.NoError(t, err)
	assert.NotEqual(t, a.Hash, c.Hash)
}

func TestLoadInputs_Problems(t *testing.T) {
	fsys := validInputsFS()
	delete(fsys, "inputs/settings.json")
	delete(fsys, "inputs/sales/2026/FV-2026-09-001.meta.json")
	fsys["inputs/notes.txt"] = &fstest.MapFile{Data: []byte("hi")}
	fsys["inputs/params/2025.json"] = &fstest.MapFile{Data: []byte(validParamsJSON)}
	fsys["inputs/zus/2026/bad.json"] = &fstest.MapFile{Data: []byte(`{"schema":"zus-payment/v1","date":"x"}`)}
	fsys["inputs/sales/2026/wrong-name.json"] = &fstest.MapFile{Data: []byte(validInvoiceJSON)}
	fsys["inputs/other/x.json"] = &fstest.MapFile{Data: []byte(`{}`)}

	_, probs, err := LoadInputs(fsys)
	require.NoError(t, err, "bad documents are problems, not errors")

	msg := joinProblems(probs)
	assert.Contains(t, msg, "settings are missing")
	assert.Contains(t, msg, "missing import metadata")
	assert.Contains(t, msg, "inputs/notes.txt: unexpected file in inputs/")
	assert.Contains(t, msg, "inputs/params/2025.json: file name does not match year 2026")
	assert.Contains(t, msg, "inputs/zus/2026/bad.json: ")
	assert.Contains(t, msg, "belongs at inputs/sales/2026/FV-2026-09-001.json")
	assert.Contains(t, msg, "inputs/other/x.json: unexpected file in inputs/")
}

func TestLoadInputs_ValidationProblemsNameTheFile(t *testing.T) {
	fsys := validInputsFS()
	fsys["inputs/zus/2026/2026-10-18.json"] = &fstest.MapFile{Data: []byte(`{"schema":"zus-payment/v1","date":"2026-10-18","for_month":"2026-10","social":"-1","labour_fund":"0","health":"0"}`)}

	_, probs, err := LoadInputs(fsys)
	require.NoError(t, err)
	require.Len(t, probs, 1)
	assert.Equal(t, "inputs/zus/2026/2026-10-18.json: ZUS payment 2026-10-18", probs[0].Subject)
}

func TestPaths(t *testing.T) {
	assert.Equal(t, "inputs/sales/2026/FV-2026-09-001.json", SalePath(2026, "FV/2026/09/001"))
	assert.Equal(t, "inputs/payments/2026/2026-10-14_FV-1_02.json", PaymentPath(mustDate("2026-10-14"), "FV/1", 2))
	assert.Equal(t, "inputs/fx/nbp/EUR/2026-09-20_2026-09-30.json", FXPath("EUR", Period{From: mustDate("2026-09-20"), To: mustDate("2026-09-30")}))
}

func mustDate(s string) Date {
	d, err := ParseDate(s)
	if err != nil {
		panic(err)
	}
	return d
}

func TestLoadInputs_OpeningAndAdjustments(t *testing.T) {
	fsys := validInputsFS()
	fsys["inputs/opening.json"] = &fstest.MapFile{Data: []byte(`{"schema":"opening/v1","start":"2026-01","register_last_lp":0,"ytd_revenue":"0","pit_carry":"0"}`)}
	fsys["inputs/adjustments/2026-01-15_FV-2025-11-003.json"] = &fstest.MapFile{Data: []byte(`{"schema":"register-adjustment/v1","date":"2026-01-15","document":"FV/2025/11/003","amount":"-120.00","reason":"x"}`)}

	in, probs, err := LoadInputs(fsys)
	require.NoError(t, err)
	assert.Empty(t, probs)
	require.NotNil(t, in.Opening)
	assert.Equal(t, "2026-01", in.Opening.Start.String())
	require.Len(t, in.Adjustments, 1)
	assert.Equal(t, "inputs/adjustments/2026-01-15_FV-2025-11-003.json", AdjustmentPath(mustDate("2026-01-15"), "FV/2025/11/003"))

	fsys["inputs/opening.json"] = &fstest.MapFile{Data: []byte(`{"schema":"opening/v1","start":"2026-01","register_last_lp":3,"ytd_revenue":"0","pit_carry":"0"}`)}
	_, probs, err = LoadInputs(fsys)
	require.NoError(t, err)
	assert.Contains(t, joinProblems(probs), "a January start carries nothing over")
}
