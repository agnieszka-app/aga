package books

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// testFiling is a record of a made-up kind, to test the helpers alone
type testFiling struct {
	FilingHeader
	Tag string
}

func filing(version int, status, tag string) testFiling {
	return testFiling{FilingHeader: FilingHeader{Version: version, Status: status}, Tag: tag}
}

func TestCurrentFilingAndNextVersion(t *testing.T) {
	_, ok := CurrentFiling[testFiling](nil)
	assert.False(t, ok)
	assert.Equal(t, 1, NextFilingVersion[testFiling](nil), "nothing written: version 1")

	candidate := []testFiling{filing(1, FilingGenerated, "a")}
	current, ok := CurrentFiling(candidate)
	assert.True(t, ok)
	assert.Equal(t, "a", current.Tag)
	assert.Equal(t, 1, NextFilingVersion(candidate), "a candidate is replaced in place")

	filed := []testFiling{filing(1, FilingFiled, "a")}
	assert.Equal(t, 2, NextFilingVersion(filed), "a filed file is never rewritten")

	both := []testFiling{filing(1, FilingFiled, "a"), filing(2, FilingGenerated, "b")}
	current, _ = CurrentFiling(both)
	assert.Equal(t, "b", current.Tag)
	assert.Equal(t, 2, NextFilingVersion(both))
}

func TestLastFiled(t *testing.T) {
	recs := []testFiling{
		filing(1, FilingFiled, "x"),
		filing(2, FilingFiled, "y"),
		filing(3, FilingGenerated, "x"),
	}
	r, ok := LastFiled(recs, nil)
	assert.True(t, ok)
	assert.Equal(t, 2, r.Version, "the candidate does not count")

	r, ok = LastFiled(recs, func(r testFiling) bool { return r.Tag == "x" })
	assert.True(t, ok)
	assert.Equal(t, 1, r.Version, "the newest filed one that satisfies the predicate")

	_, ok = LastFiled(recs, func(r testFiling) bool { return r.Tag == "z" })
	assert.False(t, ok)
	_, ok = LastFiled([]testFiling{filing(1, FilingGenerated, "x")}, nil)
	assert.False(t, ok)
}

func TestFilingHeader_MarkFiled(t *testing.T) {
	r := filing(1, FilingGenerated, "a")
	assert.False(t, r.IsFiled())
	day := NewDate(2026, 11, 5)
	r.MarkFiled(FiledByMark, day)
	assert.True(t, r.IsFiled())
	assert.Equal(t, FiledByMark, r.FiledBy)
	assert.Equal(t, day, r.FiledOn)
}
