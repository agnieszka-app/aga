package fake

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func get(t *testing.T, url string) (int, map[string]any) {
	t.Helper()
	resp, err := http.Get(url)
	require.NoError(t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	var out map[string]any
	require.NoError(t, json.Unmarshal(body, &out))
	return resp.StatusCode, out
}

func TestRefusalsAsTheRegister(t *testing.T) {
	s := New(t)
	for path, code := range map[string]string{
		"/api/search/nip/5260250274":                 "WL-101",
		"/api/search/nip/5260250274?date=2026-11-15": "WL-103",
		"/api/search/nip/5260250275?date=2026-11-14": "WL-115",
	} {
		status, body := get(t, s.URL+path)
		assert.Equal(t, http.StatusBadRequest, status, path)
		assert.Equal(t, code, body["code"], path)
	}
	assert.Len(t, s.Asked(), 3)
}

func TestSearchAndCheck(t *testing.T) {
	s := New(t)
	s.Add("5260250274", Entry{Name: "ACME", Status: Active, ResidenceAddress: "UL. A 1, 00-001 WARSZAWA", Accounts: []string{"59101010100075912222000000"}})
	s.Add("1111111111", Entry{Name: "NOWAK", Status: Exempt, Accounts: []string{"59101010100075912222000000"}})

	status, body := get(t, s.URL+"/api/search/nip/5555555555?date=2026-11-14")
	assert.Equal(t, http.StatusOK, status)
	result := body["result"].(map[string]any)
	assert.Nil(t, result["subject"], "a NIP not in the register")
	assert.Equal(t, "fake-0001", result["requestId"])
	assert.Equal(t, "14-11-2026 12:00:00", result["requestDateTime"])

	_, body = get(t, s.URL+"/api/search/nip/5260250274?date=2026-11-14")
	subject := body["result"].(map[string]any)["subject"].(map[string]any)
	assert.Equal(t, "Czynny", subject["statusVat"])
	assert.Nil(t, subject["workingAddress"])

	_, body = get(t, s.URL+"/api/check/nip/5260250274/bank-account/59101010100075912222000000?date=2026-11-14")
	assert.Equal(t, "TAK", body["result"].(map[string]any)["accountAssigned"])
	_, body = get(t, s.URL+"/api/check/nip/1111111111/bank-account/59101010100075912222000000?date=2026-11-14")
	assert.Equal(t, "NIE", body["result"].(map[string]any)["accountAssigned"], "only an active payer's accounts are assigned")
}

func TestFailAndRecover(t *testing.T) {
	s := New(t)
	s.Limit()
	status, _ := get(t, s.URL+"/api/search/nip/5260250274?date=2026-11-14")
	assert.Equal(t, http.StatusTooManyRequests, status)
	s.Fail(0, "", "")
	status, _ = get(t, s.URL+"/api/search/nip/5260250274?date=2026-11-14")
	assert.Equal(t, http.StatusOK, status)
}
