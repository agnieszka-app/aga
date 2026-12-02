package cmd

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseOutputFormat(t *testing.T) {
	for _, in := range []string{"table", "json", "csv", "JSON", " csv "} {
		got, err := parseOutputFormat(in)
		require.NoError(t, err, in)
		assert.Contains(t, []string{formatTable, formatJSON, formatCSV}, got)
	}

	for _, in := range []string{"", "yaml", "tabel"} {
		_, err := parseOutputFormat(in)
		assert.Error(t, err, in)
	}
}

func TestNonNil_MarshalsAsEmptyArray(t *testing.T) {
	var none []string

	data, err := json.Marshal(nonNil(none))

	require.NoError(t, err)
	assert.Equal(t, "[]", string(data))
}
