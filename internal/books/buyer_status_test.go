package books

import (
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const validBuyerStatusJSON = `{"schema":"buyer-status/v1","invoice":"FV/2026/10/007","nip":"5260250274","for_date":"2026-10-31","asked_on":"2026-11-02","status":"active","request_id":"lOk2q-9997eba"}`

// domesticFS is validInputsFS with the domestic FV/2026/10/007 and its
// metadata
func domesticFS() fstest.MapFS {
	fsys := validInputsFS()
	fsys["inputs/sales/2026/FV-2026-10-007.json"] = &fstest.MapFile{Data: []byte(validDomesticJSON)}
	fsys["inputs/sales/2026/FV-2026-10-007.meta.json"] = &fstest.MapFile{Data: []byte(`{"schema":"import-meta/v1","invoice":"FV/2026/10/007","imported_on":"2026-11-03","source_file":"FV.xml"}`)}
	return fsys
}

func storedSale(t *testing.T, in Inputs, number string) StoredSale {
	t.Helper()
	for _, s := range in.Sales {
		if s.Invoice.Number == number {
			return s
		}
	}
	t.Fatalf("no sale %s", number)
	return StoredSale{}
}

func TestLoadInputs_BuyerStatus(t *testing.T) {
	fsys := domesticFS()
	fsys[BuyerStatusPath(2026, "FV/2026/10/007")] = &fstest.MapFile{Data: []byte(validBuyerStatusJSON)}
	in, probs, err := LoadInputs(fsys)
	require.NoError(t, err)
	assert.Empty(t, probs)
	b := storedSale(t, in, "FV/2026/10/007").BuyerStatus
	require.NotNil(t, b)
	assert.True(t, b.Active())
	assert.Equal(t, "lOk2q-9997eba", b.RequestID)
	assert.Equal(t, "inputs/sales/2026/FV-2026-10-007.buyer-status.json", BuyerStatusPath(2026, "FV/2026/10/007"))

	l := Replay(in, nil, nil)
	require.NotNil(t, saleOf(t, l, "FV/2026/10/007").BuyerStatus, "replay carries it")
	assert.Nil(t, saleOf(t, l, "FV/2026/09/001").BuyerStatus)
}

// evidence obtained another way is written by hand without a request id
func TestLoadInputs_BuyerStatusByHand(t *testing.T) {
	fsys := domesticFS()
	fsys[BuyerStatusPath(2026, "FV/2026/10/007")] = &fstest.MapFile{Data: []byte(`{"schema":"buyer-status/v1","invoice":"FV/2026/10/007","nip":"5260250274","for_date":"2026-10-31","asked_on":"2026-11-20","status":"exempt"}`)}
	in, probs, err := LoadInputs(fsys)
	require.NoError(t, err)
	assert.Empty(t, probs)
	assert.False(t, storedSale(t, in, "FV/2026/10/007").BuyerStatus.Active())
}

func TestLoadInputs_BuyerStatusRefused(t *testing.T) {
	path := BuyerStatusPath(2026, "FV/2026/10/007")
	tests := map[string]struct {
		fs   func() fstest.MapFS
		data string
		want string
	}{
		"orphan": {func() fstest.MapFS { return validInputsFS() }, validBuyerStatusJSON, "a buyer status without an invoice"},
		"another nip": {domesticFS, `{"schema":"buyer-status/v1","invoice":"FV/2026/10/007","nip":"1111111111","for_date":"2026-10-31","asked_on":"2026-11-02","status":"active"}`,
			"it is for NIP 1111111111, the buyer of FV/2026/10/007 is NIP 5260250274"},
		"another date": {domesticFS, `{"schema":"buyer-status/v1","invoice":"FV/2026/10/007","nip":"5260250274","for_date":"2026-10-30","asked_on":"2026-11-02","status":"active"}`,
			"it is for 2026-10-30, the services of FV/2026/10/007 end on 2026-10-31"},
		"another invoice": {domesticFS, `{"schema":"buyer-status/v1","invoice":"FV/2026/10/008","nip":"5260250274","for_date":"2026-10-31","asked_on":"2026-11-02","status":"active"}`,
			"it is the status of FV/2026/10/008, beside invoice FV/2026/10/007"},
		"asked before the day": {domesticFS, `{"schema":"buyer-status/v1","invoice":"FV/2026/10/007","nip":"5260250274","for_date":"2026-10-31","asked_on":"2026-10-30","status":"active"}`,
			"asked_on 2026-10-30 is before for_date 2026-10-31: the register answers only about past days"},
		"unknown status": {domesticFS, `{"schema":"buyer-status/v1","invoice":"FV/2026/10/007","nip":"5260250274","for_date":"2026-10-31","asked_on":"2026-11-02","status":"czynny"}`,
			`status "czynny" is not active, exempt, not_registered or not_found`},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			fsys := tt.fs()
			fsys[path] = &fstest.MapFile{Data: []byte(tt.data)}
			_, probs, err := LoadInputs(fsys)
			require.NoError(t, err)
			assert.Contains(t, joinProblems(probs), tt.want)
		})
	}

	// on an np sale it has no use
	fsys := validInputsFS()
	fsys[BuyerStatusPath(2026, "FV/2026/09/001")] = &fstest.MapFile{Data: []byte(`{"schema":"buyer-status/v1","invoice":"FV/2026/09/001","nip":"5260250274","for_date":"2026-09-30","asked_on":"2026-10-02","status":"active"}`)}
	_, probs, err := LoadInputs(fsys)
	require.NoError(t, err)
	assert.Contains(t, joinProblems(probs), "invoice FV/2026/09/001 is not a domestic sale, which alone needs its buyer's status")
}
