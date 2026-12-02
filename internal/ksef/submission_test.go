package ksef

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testXML is enough of an invoice for the fake: it reads the number and NIP
func testXML(number string) []byte {
	return []byte(`<?xml version="1.0" encoding="UTF-8"?>
<Faktura xmlns="http://crd.gov.pl/wzor/2025/06/25/13775/"><Podmiot1><DaneIdentyfikacyjne><NIP>` + testNIP +
		`</NIP></DaneIdentyfikacyjne></Podmiot1><Fa><P_2>` + number + `</P_2></Fa></Faktura>
`)
}

func TestSubmissionPaths(t *testing.T) {
	assert.Equal(t, "dir/fv-10.ksef.json", SubmissionPath("dir/fv-10.xml"))
	assert.Equal(t, "dir/fv-10.upo.xml", UPOPath("dir/fv-10.xml"))
	assert.Equal(t, "fv.ksef.json", SubmissionPath("fv"))
}

func TestFileJournal(t *testing.T) {
	dir := t.TempDir()
	xmlPath := filepath.Join(dir, "fv.xml")
	j := FileJournal{XMLPath: xmlPath}

	missing, err := LoadSubmission(SubmissionPath(xmlPath))
	require.NoError(t, err)
	assert.Nil(t, missing)

	sub := NewSubmission(EnvTest, testNIP, "FV/1", testXML("FV/1"))
	at := testNow
	sub.Status, sub.SessionReference, sub.SendStartedAt = StatusSending, "S-1", &at
	require.NoError(t, j.Save(sub))
	got, err := LoadSubmission(SubmissionPath(xmlPath))
	require.NoError(t, err)
	assert.Equal(t, sub, got)

	name, err := j.WriteUPO([]byte("<UPO/>"))
	require.NoError(t, err)
	assert.Equal(t, "fv.upo.xml", name)
	data, err := os.ReadFile(UPOPath(xmlPath))
	require.NoError(t, err)
	assert.Equal(t, "<UPO/>", string(data))

	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 2, "no temporary file is left behind")
}

func TestDecodeSubmission(t *testing.T) {
	tests := map[string]string{
		`{"schema":"other","status":"pending"}`:                                                      `unsupported schema "other"`,
		`{"schema":"ksef-submission/v1","status":"done"}`:                                            `unknown status "done"`,
		`{"schema":"ksef-submission/v1","status":"accepted"}`:                                        "needs ksef_number and accepted_at",
		`{"schema":"ksef-submission/v1","status":"pending","x":1}`:                                   "unknown field",
		`{"schema":"ksef-submission/v1","status":"pending","ksef":1}`:                                "unknown field",
		`{"schema":"ksef-submission/v1","status":"rejected","taken_over_at":"2026-11-01T10:00:00Z"}`: "taken_over_at belongs to an accepted submission only",
	}
	for doc, want := range tests {
		_, err := DecodeSubmission([]byte(doc))
		assert.ErrorContains(t, err, want, doc)
	}
}

func TestSubmissionChecks(t *testing.T) {
	xml := testXML("FV/1")
	sub := NewSubmission(EnvTest, testNIP, "FV/1", xml)
	assert.NoError(t, sub.Check(xml, testNIP))
	assert.ErrorContains(t, sub.Check(testXML("FV/2"), testNIP), "was made for other XML bytes")
	assert.ErrorContains(t, sub.Check(xml, "1234563218"), "is for seller NIP 5555555555, the XML says 1234563218")

	assert.NoError(t, sub.CheckConfigured(testNIP, EnvTest))
	assert.ErrorContains(t, sub.CheckConfigured("1234563218", EnvTest), "but the books are for NIP 1234563218")
	assert.ErrorContains(t, sub.CheckConfigured(testNIP, EnvProd), "was sent to the KSeF test environment, but the books use the KSeF prod environment")
}

// the schema file and the Go decoder must agree on which fields are required
func TestSubmissionSchema_RequiredFieldsMatchGo(t *testing.T) {
	raw, err := os.ReadFile("../../schemas/ksef-submission.v1.json")
	require.NoError(t, err)
	var schema struct {
		Required   []string                   `json:"required"`
		Properties map[string]json.RawMessage `json:"properties"`
	}
	require.NoError(t, json.Unmarshal(raw, &schema))

	at := testNow
	full := NewSubmission(EnvTest, testNIP, "FV/1", testXML("FV/1"))
	full.Status, full.SendStartedAt, full.SessionReference, full.InvoiceReference = StatusAccepted, &at, "S", "I"
	full.StatusCode, full.StatusDescription, full.StatusDetails = 200, "Sukces", []string{"d"}
	full.KSeFNumber, full.AcceptedAt, full.SessionClosed, full.UPOFile = "K", &at, true, "fv.upo.xml"
	full.PreviousAttempts = []Attempt{{Reason: "resend", SessionReference: "S0", StatusCode: 440, SendStartedAt: &at}}
	full.TakenOverAt = &at
	data, err := json.Marshal(full)
	require.NoError(t, err)
	var doc map[string]any
	require.NoError(t, json.Unmarshal(data, &doc))
	for field := range doc {
		assert.Contains(t, schema.Properties, field, "Go writes %q, the schema must define it", field)
	}

	minimal, err := json.Marshal(NewSubmission(EnvTest, testNIP, "FV/1", testXML("FV/1")))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(minimal, &doc))
	for _, field := range schema.Required {
		assert.Contains(t, doc, field, "%q is required by the schema, Go must always write it", field)
	}
}

func TestTakenOver(t *testing.T) {
	xml := testXML("FV/1")
	accepted := testNow.Add(-48 * time.Hour)
	sub := TakenOver(EnvTest, testNIP, "FV/1", xml, "5555555555-20261029-0000000000A1-A1", accepted, testNow)
	assert.Equal(t, SchemaSubmission, sub.Schema)
	assert.Equal(t, StatusAccepted, sub.Status)
	assert.Equal(t, "5555555555-20261029-0000000000A1-A1", sub.KSeFNumber)
	assert.Equal(t, accepted.UTC(), *sub.AcceptedAt)
	assert.Equal(t, testNow.UTC().Truncate(time.Second), *sub.TakenOverAt)
	assert.Equal(t, 200, sub.StatusCode)
	assert.True(t, sub.SessionClosed, "no session of its own to close")
	assert.Empty(t, sub.SessionReference)
	assert.Empty(t, sub.UPOFile)
	assert.NoError(t, sub.Check(xml, testNIP))
	assert.True(t, sub.Finished(), "nothing to fetch without its session")

	data, err := json.Marshal(sub)
	require.NoError(t, err)
	decoded, err := DecodeSubmission(data)
	require.NoError(t, err)
	assert.Equal(t, sub.TakenOverAt.Unix(), decoded.TakenOverAt.Unix())
}

func TestSubmissionFinished(t *testing.T) {
	at := testNow
	sent := func(closed bool, upo string) *Submission {
		s := NewSubmission(EnvTest, testNIP, "FV/1", testXML("FV/1"))
		s.Status, s.KSeFNumber, s.AcceptedAt, s.SessionReference, s.SessionClosed, s.UPOFile = StatusAccepted, "K", &at, "S", closed, upo
		return s
	}
	assert.True(t, sent(true, "fv.upo.xml").Finished())
	assert.False(t, sent(true, "").Finished(), "its UPO is still to fetch")
	assert.False(t, sent(false, "fv.upo.xml").Finished(), "its session is still to close")
	pending := NewSubmission(EnvTest, testNIP, "FV/1", testXML("FV/1"))
	pending.Status = StatusPending
	assert.False(t, pending.Finished())

	// taken over through a 440 that named the session: its UPO can be fetched
	withSession := TakenOver(EnvTest, testNIP, "FV/1", testXML("FV/1"), "K", at, at)
	withSession.SessionReference = "S"
	assert.False(t, withSession.Finished())
	withSession.UPOFile = "fv.upo.xml"
	assert.True(t, withSession.Finished())
}
