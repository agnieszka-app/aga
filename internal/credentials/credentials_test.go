package credentials

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/agnieszka-app/aga/internal/testenv"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zalando/go-keyring"
)

// FileStorage is exercised on disk, in a books directory; KeychainStorage
// against go-keyring's in-memory mock, since CI has no OS keychain
func newFileStorage(t *testing.T) (*FileStorage, string) {
	t.Helper()
	books := t.TempDir()
	return &FileStorage{BooksDir: books}, books
}

func TestFileStorage_LoadMissingReturnsErrNotFound(t *testing.T) {
	store, _ := newFileStorage(t)

	_, err := store.Load("absent_key")

	require.Error(t, err)
	assert.ErrorIs(t, err, ErrNotFound, "a missing credential must match ErrNotFound")
	assert.Contains(t, err.Error(), "absent_key")
}

// a corrupt file is a real failure, not an absent credential: reporting it as
// "not found" would send the user to re-run setup they already completed
func TestFileStorage_LoadCorruptIsNotErrNotFound(t *testing.T) {
	store, books := newFileStorage(t)

	path := filepath.Join(books, Dir, "broken.cred")
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0700))
	require.NoError(t, os.WriteFile(path, []byte("{not json"), 0600))

	_, err := store.Load("broken")

	require.Error(t, err)
	assert.NotErrorIs(t, err, ErrNotFound, "corrupt data must not be reported as absent")
}

func TestFileStorage_RoundTrip(t *testing.T) {
	store, _ := newFileStorage(t)

	require.NoError(t, store.Save("token", `{"access_token":"secret"}`))

	got, err := store.Load("token")

	require.NoError(t, err)
	assert.Equal(t, `{"access_token":"secret"}`, got)
	assert.True(t, store.Exists("token"))
}

func TestFileStorage_Delete(t *testing.T) {
	store, _ := newFileStorage(t)

	require.NoError(t, store.Save("token", "value"))
	require.NoError(t, store.Delete("token"))

	assert.False(t, store.Exists("token"))

	// deleting an absent credential is not an error
	assert.NoError(t, store.Delete("token"))

	_, err := store.Load("token")
	assert.ErrorIs(t, err, ErrNotFound)
}

// the files go into the books' .credentials, nothing under the home
// directory, and only a save makes the directory: aga next reads without
// writing
func TestFileStorage_InTheBooks(t *testing.T) {
	home := t.TempDir()
	testenv.SetHome(t, home)
	store, books := newFileStorage(t)

	_, err := store.Load("token")
	assert.ErrorIs(t, err, ErrNotFound)
	assert.False(t, store.Exists("token"))
	assert.Equal(t, filepath.Join(books, Dir, "ksef_credentials.0123456789abcdef.cred")+" (insecure storage)",
		withInsecure(t, func() string { return Location(books, "ksef_credentials.0123456789abcdef") }))
	assert.NoDirExists(t, filepath.Join(books, Dir), "reading creates nothing")

	require.NoError(t, store.Save("token", "secret"))
	assert.FileExists(t, filepath.Join(books, Dir, "token.cred"))
	entries, err := os.ReadDir(home)
	require.NoError(t, err)
	assert.Empty(t, entries, "nothing in the home directory")
}

// withInsecure runs f with AGA_INSECURE_STORAGE=true
func withInsecure(t *testing.T, f func() string) string {
	t.Helper()
	t.Setenv("AGA_INSECURE_STORAGE", "true")
	return f()
}

func TestFileStorage_SavedFileIsNotWorldReadable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("windows has no unix permission bits; the profile directory's ACL protects the file")
	}
	store, books := newFileStorage(t)

	require.NoError(t, store.Save("token", "secret"))

	info, err := os.Stat(filepath.Join(books, Dir, "token.cred"))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0600), info.Mode().Perm(), "credentials must not be readable by other users")
	info, err = os.Stat(filepath.Join(books, Dir))
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0700), info.Mode().Perm(), "nor the directory")
}

func TestNewStorage_HonorsInsecureEnvVar(t *testing.T) {
	t.Setenv("AGA_INSECURE_STORAGE", "true")
	assert.Equal(t, &FileStorage{BooksDir: "/books"}, NewStore("/books"))
	assert.True(t, Insecure())

	t.Setenv("AGA_INSECURE_STORAGE", "")
	assert.IsType(t, &KeychainStorage{}, NewStore("/books"))
	assert.False(t, Insecure())
	assert.Equal(t, `OS keychain (service "aga", account "k")`, Location("/books", "k"))
}

// ErrNotFound must survive wrapping by callers such as ksef.LoadCredentials
func TestErrNotFoundSurvivesWrapping(t *testing.T) {
	store, _ := newFileStorage(t)

	_, err := store.Load("absent")
	wrapped := errors.Join(errors.New("failed to load KSeF credentials"), err)

	assert.ErrorIs(t, wrapped, ErrNotFound)
}

// entry is what the keychain holds under key, "" when nothing
func entry(t *testing.T, key string) string {
	t.Helper()
	v, err := keyring.Get(ServiceName, key)
	if errors.Is(err, keyring.ErrNotFound) {
		return ""
	}
	require.NoError(t, err)
	return v
}

func TestKeychainStorage_ValueThatFitsIsOneEntry(t *testing.T) {
	keyring.MockInit()
	store := &KeychainStorage{}
	value := strings.Repeat("k", maxEntry)

	require.NoError(t, store.Save("ksef_private_key", value))
	assert.Equal(t, value, entry(t, "ksef_private_key"))
	assert.Empty(t, entry(t, "ksef_private_key#1"))
	got, err := store.Load("ksef_private_key")
	require.NoError(t, err)
	assert.Equal(t, value, got)
}

// entries stored before values were split load as they are
func TestKeychainStorage_EntryFromBefore(t *testing.T) {
	keyring.MockInit()
	require.NoError(t, keyring.Set(ServiceName, "ksef_credentials", `{"token":"t"}`))
	got, err := (&KeychainStorage{}).Load("ksef_credentials")
	require.NoError(t, err)
	assert.Equal(t, `{"token":"t"}`, got)
}

// a 4096-bit RSA key is about 3.2 KB of PEM: more than Windows Credential
// Manager or macOS's security command takes in one entry
func TestKeychainStorage_LongValueIsSplit(t *testing.T) {
	keyring.MockInit()
	store := &KeychainStorage{}
	value := strings.Repeat("0123456789", 600)

	require.NoError(t, store.Save("ksef_private_key", value))
	assert.Equal(t, "aga-chunks:3", entry(t, "ksef_private_key"))
	for i := 1; i <= 3; i++ {
		assert.LessOrEqual(t, len(entry(t, partKey("ksef_private_key", i))), maxEntry, "part %d", i)
	}
	assert.Empty(t, entry(t, "ksef_private_key#4"))
	assert.True(t, store.Exists("ksef_private_key"))
	got, err := store.Load("ksef_private_key")
	require.NoError(t, err)
	assert.Equal(t, value, got)

	// parts end between characters
	multi := strings.Repeat("ż", maxEntry) // two bytes each
	require.NoError(t, store.Save("names", multi))
	assert.True(t, utf8.ValidString(entry(t, "names#1")))
	got, err = store.Load("names")
	require.NoError(t, err)
	assert.Equal(t, multi, got)
}

func TestKeychainStorage_ShorterValueLeavesNoParts(t *testing.T) {
	keyring.MockInit()
	store := &KeychainStorage{}
	require.NoError(t, store.Save("key", strings.Repeat("x", 3*maxEntry)))
	require.NoError(t, store.Save("key", strings.Repeat("y", 2*maxEntry)))
	assert.Equal(t, "aga-chunks:2", entry(t, "key"))
	assert.Empty(t, entry(t, "key#3"), "the third part of the longer value")

	require.NoError(t, store.Save("key", "short"))
	assert.Equal(t, "short", entry(t, "key"))
	assert.Empty(t, entry(t, "key#1"))
	assert.Empty(t, entry(t, "key#2"))
}

func TestKeychainStorage_DeleteRemovesTheParts(t *testing.T) {
	keyring.MockInit()
	store := &KeychainStorage{}
	require.NoError(t, store.Save("key", strings.Repeat("x", 2*maxEntry+1)))
	require.NoError(t, store.Delete("key"))
	for _, k := range []string{"key", "key#1", "key#2", "key#3"} {
		assert.Empty(t, entry(t, k), k)
	}
	assert.False(t, store.Exists("key"))
	assert.NoError(t, store.Delete("key"), "deleting again is not an error")
}

func TestKeychainStorage_DamagedSplit(t *testing.T) {
	keyring.MockInit()
	store := &KeychainStorage{}
	require.NoError(t, store.Save("key", strings.Repeat("x", 2*maxEntry)))
	require.NoError(t, keyring.Delete(ServiceName, "key#2"))
	_, err := store.Load("key")
	assert.EqualError(t, err, "credential key is missing its part 2 of 2; store it again")
	assert.NotErrorIs(t, err, ErrNotFound, "not the same as nothing stored")

	for _, marker := range []string{"aga-chunks:x", "aga-chunks:1", "aga-chunks:"} {
		require.NoError(t, keyring.Set(ServiceName, "key", marker))
		_, err = store.Load("key")
		assert.ErrorContains(t, err, "credential key is damaged", marker)
		assert.NotErrorIs(t, err, ErrNotFound)
	}

	_, err = store.Load("never_stored")
	assert.ErrorIs(t, err, ErrNotFound)
}

// over ssh with a key, Windows has no Credential Manager for the session and
// answers ERROR_NO_SUCH_LOGON_SESSION, which aga explains; any other error
// stays as it is
func TestKeychainStorage_NoCredentialManager(t *testing.T) {
	keyring.MockInitWithError(errNoLogonSession)
	t.Cleanup(keyring.MockInit)
	store := &KeychainStorage{}

	err := store.Save("ksef_credentials", "{}")
	require.ErrorIs(t, err, errNoLogonSession)
	assert.EqualError(t, err, "failed to save credential to keychain: this session has no Windows Credential Manager, as an ssh login with a key has none: run aga after a password login, or set AGA_INSECURE_STORAGE=true to keep the credentials in plain files")
	_, err = store.Load("ksef_credentials")
	assert.ErrorContains(t, err, "failed to load credential from keychain: this session has no Windows Credential Manager")
	assert.ErrorContains(t, store.Delete("ksef_credentials"), "failed to delete credential from keychain: this session has no Windows Credential Manager")

	keyring.MockInitWithError(errors.New("the keychain is locked"))
	assert.EqualError(t, store.Save("ksef_credentials", "{}"), "failed to save credential to keychain: the keychain is locked")
}
