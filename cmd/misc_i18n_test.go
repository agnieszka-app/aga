package cmd

import (
	"io"
	"os"
	"testing"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// yes is y or yes in every output language: a Polish word is no
func TestConfirm_OnlyYes(t *testing.T) {
	for _, answer := range []string{"y", "YES", "yes"} {
		s, _, _ := testStreams(answer + "\n")
		assert.True(t, confirm(s, "? "), answer)
	}
	for _, answer := range []string{"n", "t", "tak", "Tak", "д", "Да"} {
		s, _, _ := testStreams(answer + "\n")
		assert.False(t, confirm(s, "? "), answer)
	}
}

func TestVersion_Translated(t *testing.T) {
	withLanguage(t)
	i18n.Set(i18n.PL)
	out := captureStdout(t, func() { versionCmd.Run(versionCmd, nil) })
	assert.Contains(t, out, "aga ")
	assert.Contains(t, out, "Data kompilacji: ")
	assert.Contains(t, out, "Wersja Go:       ")
}

// captureStdout runs fn and returns what it printed to os.Stdout
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	require.NoError(t, err)
	old := os.Stdout
	os.Stdout = w
	defer func() { os.Stdout = old }()
	fn()
	require.NoError(t, w.Close())
	out, err := io.ReadAll(r)
	require.NoError(t, err)
	return string(out)
}
