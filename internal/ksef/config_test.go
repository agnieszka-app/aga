package ksef

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/agnieszka-app/aga/internal/testenv"
	"github.com/agnieszka-app/aga/internal/types"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testID is a books' credentials id
const testID = "0123456789abcdef"

func TestLoadCredentials_NothingStored(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	t.Setenv("AGA_INSECURE_STORAGE", "true")
	books := t.TempDir()

	_, err := LoadCredentials(books, testID)
	assert.ErrorIs(t, err, ErrNoCredentials)
	assert.EqualError(t, err, "KSeF credentials not found. Please run: aga ksef config")
	_, err = LoadCredentials(books, "")
	assert.ErrorIs(t, err, ErrNoCredentials, "books without an id")

	creds := &types.KSeFCredentials{Token: testToken, Auth: types.AuthToken}
	require.NoError(t, SaveCredentials(books, testID, creds))
	loaded, err := LoadCredentials(books, testID)
	require.NoError(t, err)
	assert.Equal(t, creds, loaded)
	data, err := os.ReadFile(filepath.Join(books, ".credentials", "ksef_credentials."+testID+".cred"))
	require.NoError(t, err)
	var file struct{ Value string }
	require.NoError(t, json.Unmarshal(data, &file))
	var stored map[string]any
	require.NoError(t, json.Unmarshal([]byte(file.Value), &stored))
	assert.Equal(t, map[string]any{"token": testToken, "auth": "token"}, stored, "the NIP and environment are the books'")
}

func TestLoadCredentials_ByID(t *testing.T) {
	testenv.SetHome(t, t.TempDir())
	t.Setenv("AGA_INSECURE_STORAGE", "true")
	books := t.TempDir()
	other := "fedcba9876543210"
	require.NoError(t, SaveCredentials(books, testID, &types.KSeFCredentials{Token: "real-token"}))
	require.NoError(t, SaveCredentials(books, other, &types.KSeFCredentials{Token: "trial-token"}))

	real, err := LoadCredentials(books, testID)
	require.NoError(t, err)
	trial, err := LoadCredentials(books, other)
	require.NoError(t, err)
	assert.Equal(t, "real-token", real.Token)
	assert.Equal(t, "trial-token", trial.Token)

	for _, id := range []string{"../../etc", "ABCDEF0123456789", "0123"} {
		_, err := LoadCredentials(books, id)
		assert.EqualError(t, err, `KSeF credentials id "`+id+`" is not 16 hex digits`)
		assert.Error(t, SaveCredentials(books, id, &types.KSeFCredentials{Token: "x"}))
	}
}

func TestLoadCredentials_UnreadableStore(t *testing.T) {
	home := t.TempDir()
	testenv.SetHome(t, home)
	t.Setenv("AGA_INSECURE_STORAGE", "true")
	books := t.TempDir()
	dir := filepath.Join(books, ".credentials")
	require.NoError(t, os.MkdirAll(dir, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "ksef_credentials."+testID+".cred"), []byte("not json"), 0o600))

	_, err := LoadCredentials(books, testID)
	require.Error(t, err)
	assert.NotErrorIs(t, err, ErrNoCredentials, "a store that cannot be read is not an empty one")
	assert.ErrorContains(t, err, "failed to load KSeF credentials")
}

func TestLoadCredentials_IgnoresOldEntries(t *testing.T) {
	home := t.TempDir()
	testenv.SetHome(t, home)
	t.Setenv("AGA_INSECURE_STORAGE", "true")
	dir := filepath.Join(home, ".config", "aga")
	require.NoError(t, os.MkdirAll(dir, 0o700))
	// what older versions kept in the home directory: the global entry, their
	// ksef_credentials.json, and the books' entries before they moved into
	// the books
	for _, name := range []string{"ksef_credentials.cred", "ksef_credentials.json", "ksef_credentials." + testID + ".cred"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(`{"value": "{\"token\": \"`+testToken+`\"}"}`), 0o600))
	}

	_, err := LoadCredentials(t.TempDir(), testID)
	assert.ErrorIs(t, err, ErrNoCredentials, "nothing in the home directory is read")
	assert.FileExists(t, filepath.Join(dir, "ksef_credentials.json"), "nor moved")
}
