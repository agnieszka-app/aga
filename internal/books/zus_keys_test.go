package books

import (
	"testing"
	"testing/fstest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// a day's further ZUS record carries its month in its name; every record
// keeps the path it was loaded from, and older names load as before
func TestZUSKeys_LoadAndOrder(t *testing.T) {
	fsys := validInputsFS()
	fsys["inputs/zus/2026/2026-10-18_2026-09.json"] = &fstest.MapFile{Data: []byte(`{"schema":"zus-payment/v1","date":"2026-10-18","for_month":"2026-09","social":"100","labour_fund":"0","health":"10"}`)}
	fsys["inputs/zus/2026/2026-10-18.credit.json"] = &fstest.MapFile{Data: []byte(`{"schema":"zus-payment/v1","date":"2026-10-18","for_month":"2026-10","social":"5","labour_fund":"0","health":"0","credit":true}`)}
	in, probs, err := LoadInputs(fsys)
	require.NoError(t, err)
	assert.Empty(t, probs)
	require.Len(t, in.ZUS, 3)
	paths := map[string]bool{}
	for _, z := range in.ZUS {
		paths[z.Path] = true
	}
	assert.Equal(t, map[string]bool{"inputs/zus/2026/2026-10-18.json": true, "inputs/zus/2026/2026-10-18_2026-09.json": true, "inputs/zus/2026/2026-10-18.credit.json": true}, paths)

	sorted := sortedZUS(in.ZUS)
	assert.True(t, sorted[0].Credit, "a credit first, as the files are named")
	assert.Equal(t, NewMonth(2026, time.September), sorted[1].ForMonth)
	assert.Equal(t, NewMonth(2026, time.October), sorted[2].ForMonth)

	// both payments of the day are deducted in its month
	l := Replay(in, nil, nil)
	assert.Equal(t, "1700.00", l.Export(october).PIT.SocialPaid.StringFixed(2))
	assert.Equal(t, "inputs/zus/2026/2026-10-18_2026-09.json", ZUSPathFor(mustDate("2026-10-18"), september))
	assert.Equal(t, "inputs/zus/2026/2026-10-18_2026-09.credit.json", ZUSCreditPathFor(mustDate("2026-10-18"), september))
}
