package ksef

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSleepCtx(t *testing.T) {
	require.NoError(t, sleepCtx(context.Background(), time.Millisecond))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	assert.ErrorIs(t, sleepCtx(ctx, time.Hour), context.Canceled)
}

func TestAPIErrorText(t *testing.T) {
	e := &APIError{Status: 400, Code: 21405, Description: "Błąd walidacji", Details: []string{"a", "b"}}
	assert.Equal(t, "400 21405 Błąd walidacji a; b", e.Error())
	assert.Equal(t, "502 0", (&APIError{Status: 502}).Error())
}

// the UPO is fetched raw; an expired access token is refreshed there too
func TestSendFetchesUPOAfterTokenExpiry(t *testing.T) {
	f, api, j := newSendTest(t)
	f.FailUPO = true
	xml := testXML("FV/1")
	sub := NewSubmission(EnvTest, testNIP, "FV/1", xml)
	require.Error(t, api.Send(context.Background(), xml, sub, j, sendWait))

	f.FailUPO = false
	f.ExpireAccessTokens()
	require.NoError(t, api.Send(context.Background(), xml, sub, j, sendWait))
	assert.Equal(t, "fv.upo.xml", sub.UPOFile)
	assert.Equal(t, 1, f.Count("POST /auth/token/refresh"))
}

func TestLoadSubmissionErrors(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "fv.ksef.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"schema":"ksef-submission/v1","status":"nope"}`), 0o600))
	_, err := LoadSubmission(path)
	assert.ErrorContains(t, err, path)
	assert.ErrorContains(t, err, `unknown status "nope"`)

	_, err = LoadSubmission(dir) // a directory cannot be read as a file
	assert.Error(t, err)
}

func TestFileJournalUnwritableDir(t *testing.T) {
	j := FileJournal{XMLPath: filepath.Join(t.TempDir(), "missing", "fv.xml")}
	assert.ErrorContains(t, j.Save(NewSubmission(EnvTest, testNIP, "FV/1", testXML("FV/1"))), "write ")
	_, err := j.WriteUPO([]byte("<x/>"))
	assert.Error(t, err)
}
