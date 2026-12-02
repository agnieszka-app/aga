package cmd

import (
	"context"
	"errors"
	"testing"

	"github.com/agnieszka-app/aga/internal/books"
	"github.com/agnieszka-app/aga/internal/books/repo"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeFiling is a kind that confirms a record at path, or refuses with err
func fakeFiling(path string, err error, changed bool) filingKind {
	return filingKind{
		confirm: func(*repo.Repo, *booksState, books.Month, books.PeriodExport, string) (*filedRecord, error) {
			if err != nil {
				return nil, err
			}
			return &filedRecord{file: path + ".xml", path: path, version: 1, record: map[string]string{"schema": "fake/v1"}}, nil
		},
		changed: func(*booksState, books.Month, books.PeriodExport, books.PeriodExport) bool { return changed },
	}
}

func withFilingKinds(t *testing.T, kinds ...filingKind) {
	t.Helper()
	old := filingKinds
	filingKinds = kinds
	t.Cleanup(func() { filingKinds = old })
}

// every kind is checked before any record is written: a refusal by the
// second leaves the first one's record unwritten
func TestConfirmFilings_ChecksAllBeforeWriting(t *testing.T) {
	r := septemberBooks(t)
	m := books.NewMonth(2026, 9)
	withFilingKinds(t, fakeFiling("jpk/2026/A.json", nil, true), fakeFiling("jpk/2026/B.json", errors.New("B differs"), true))
	_, err := confirmFilings(r, nil, m, nil, books.PeriodExport{}, books.FiledByClose)
	require.EqualError(t, err, "B differs")
	assert.False(t, r.Exists("jpk/2026/A.json"), "nothing written")
	assert.NoError(t, r.RequireClean(context.Background()))

	withFilingKinds(t, fakeFiling("jpk/2026/A.json", nil, true), fakeFiling("jpk/2026/B.json", nil, true))
	filed, err := confirmFilings(r, nil, m, nil, books.PeriodExport{}, books.FiledByClose)
	require.NoError(t, err)
	assert.Len(t, filed, 2)
	assert.True(t, r.Exists("jpk/2026/A.json"))
	assert.True(t, r.Exists("jpk/2026/B.json"))
}

// an amend checks only the kinds it changes
func TestConfirmFilings_AmendChecksWhatChanged(t *testing.T) {
	r := septemberBooks(t)
	m := books.NewMonth(2026, 9)
	withFilingKinds(t, fakeFiling("jpk/2026/A.json", nil, true), fakeFiling("jpk/2026/B.json", errors.New("B differs"), false))
	before := books.PeriodExport{Period: m}
	filed, err := confirmFilings(r, nil, m, &before, books.PeriodExport{Period: m}, books.FiledByAmend)
	require.NoError(t, err, "B is unchanged by the amendment, so it is not checked")
	require.Len(t, filed, 1)
	assert.Equal(t, "jpk/2026/A.json", filed[0].path)

	r = septemberBooks(t)
	withFilingKinds(t, fakeFiling("jpk/2026/A.json", nil, true), fakeFiling("jpk/2026/B.json", errors.New("B differs"), true))
	_, err = confirmFilings(r, nil, m, &before, books.PeriodExport{Period: m}, books.FiledByAmend)
	require.EqualError(t, err, "B differs", "changed and stale: the amend is refused")
	assert.False(t, r.Exists("jpk/2026/A.json"), "nothing written")
}

// a close that a second kind refuses leaves the JPK_V7M file generated and
// the tree clean
func TestPeriodClose_SecondKindRefuses(t *testing.T) {
	r := v7mBooks(t)
	v7mSettings(t, r, true)
	ctx := context.Background()
	_, err := runJPKV7M(t, r, "2026-09")
	require.NoError(t, err)
	withFilingKinds(t, jpkV7MFiling, fakeFiling("jpk/2026/B.json", errors.New("the other file differs"), true))

	s, _, _ := testStreams("")
	err = closeBooksPeriod(ctx, r, "2026-09", s)
	require.ErrorIs(t, err, books.ErrCannotClose)
	assert.Contains(t, err.Error(), "the other file differs")
	assert.NoError(t, r.RequireClean(ctx), "the JPK_V7M record was not written")
	assert.Equal(t, books.FilingGenerated, readV7MRecord(t, r, "2026-09", 1).Status)

	withFilingKinds(t, jpkV7MFiling, fakeFiling("jpk/2026/B.json", nil, true))
	s, out, _ := testStreams("")
	require.NoError(t, closeBooksPeriod(ctx, r, "2026-09", s))
	assert.Contains(t, out.String(), "jpk/2026/JPK_V7M_2026-09.xml (v1) recorded as filed\njpk/2026/B.json.xml (v1) recorded as filed\n")
	assert.Equal(t, books.FilingFiled, readV7MRecord(t, r, "2026-09", 1).Status)
	assert.True(t, r.Exists("jpk/2026/B.json"))
	assert.NoError(t, r.RequireClean(ctx), "both in the close's commit")
}

// verify names each file by its form, and lists the kinds' files in month
// and version order
func TestVerifyFilingFiles(t *testing.T) {
	r := septemberBooks(t)
	writeVATUERecord(t, r, "2026-09", 1, books.FormVATUE, books.FormVATUE, []byte("<Deklaracja/>\n"))
	writeVATUERecord(t, r, "2026-09", 2, books.FormVATUEK, books.FormVATUEK, []byte("<Deklaracja/>\n"))
	recs, err := loadVATUE(r)
	require.NoError(t, err)
	files := filingFiles(recs, func(rec books.VATUERecord) (string, string) {
		file, _ := books.VATUEPaths(rec.Period, rec.Version, rec.Form)
		return rec.Form, file
	})
	require.Len(t, files, 2)
	assert.Equal(t, "VAT-UE jpk/2026/VAT-UE_2026-09.xml VAT-UEK jpk/2026/VAT-UEK_2026-09.v2.xml", files[0].name+" "+files[0].path+" "+files[1].name+" "+files[1].path)
	assert.Empty(t, verifyFilingFiles(r, files))

	require.NoError(t, r.WriteFile("jpk/2026/VAT-UEK_2026-09.v2.xml", []byte("<Deklaracja>edited</Deklaracja>\n")))
	require.NoError(t, r.RemoveFile("jpk/2026/VAT-UE_2026-09.xml"))
	issues := verifyFilingFiles(r, files)
	require.Len(t, issues, 2)
	assert.Contains(t, issues[0], "VAT-UE file jpk/2026/VAT-UE_2026-09.xml: ")
	assert.Equal(t, "VAT-UEK file jpk/2026/VAT-UEK_2026-09.v2.xml: changed since aga wrote it", issues[1])
}
