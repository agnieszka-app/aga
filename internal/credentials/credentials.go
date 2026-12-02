package credentials

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/agnieszka-app/aga/internal/i18n"

	"github.com/zalando/go-keyring"
)

const (
	// ServiceName is the name used for keychain entries
	ServiceName = "aga"
)

// ErrNotFound means no credential is stored under the given key. Callers must
// distinguish it from a backend failure: treating a locked keychain or an
// unreadable file as "not configured" sends users to re-run setup they have
// already completed.
var ErrNotFound = i18n.NewError("not found")

// Store defines the interface for storing and retrieving credentials
type Store interface {
	// Save stores a credential with the given key
	Save(key string, value string) error
	// Load retrieves a credential by key
	Load(key string) (string, error)
	// Delete removes a credential by key
	Delete(key string) error
	// Exists checks if a credential exists
	Exists(key string) bool
}

// Dir is the directory of the books that holds the files of
// AGA_INSECURE_STORAGE; the books' .gitignore keeps it out of git
const Dir = ".credentials"

// NewStore creates the credential storage of the books in booksDir: the OS
// keychain (secure, the default), or with AGA_INSECURE_STORAGE=true files in
// the books' .credentials directory (for development and tests)
func NewStore(booksDir string) Store {
	if Insecure() {
		return &FileStorage{BooksDir: booksDir}
	}
	return &KeychainStorage{}
}

// Insecure reports whether AGA_INSECURE_STORAGE selects file storage
func Insecure() bool {
	return os.Getenv("AGA_INSECURE_STORAGE") == "true"
}

// Location describes where the credential under key of the books in booksDir
// is kept, for messages
func Location(booksDir, key string) string {
	if Insecure() {
		return (&FileStorage{BooksDir: booksDir}).getFilePath(key) + " (insecure storage)"
	}
	return i18n.Sprintf("OS keychain (service %q, account %q)", ServiceName, key)
}

// KeychainStorage stores credentials in OS keychain (macOS Keychain, Windows
// Credential Manager, Linux Secret Service). A value longer than one entry
// holds, such as a 4096-bit RSA key, is split over numbered entries key#1,
// key#2, ..., and the entry key holds only how many there are.
type KeychainStorage struct{}

// maxEntry is the most aga puts in one keychain entry: Windows Credential
// Manager refuses more than 2560 bytes, and macOS's security command a line
// over 4096 characters, which 2560 bytes base64 encoded stay within
const maxEntry = 2560

// splitMarker starts the entry of a split value, followed by its part count
const splitMarker = "aga-chunks:"

// partKey is the entry of part i of the value under key
func partKey(key string, i int) string { return key + "#" + strconv.Itoa(i) }

// splitParts is the part count an entry's value names, 0 for a value that
// is not split
func splitParts(key, value string) (int, error) {
	count, ok := strings.CutPrefix(value, splitMarker)
	if !ok {
		return 0, nil
	}
	n, err := strconv.Atoi(count)
	if err != nil || n < 2 {
		return 0, i18n.NewError("credential %s is damaged (%q); store it again", key, value)
	}
	return n, nil
}

// errNoLogonSession is ERROR_NO_SUCH_LOGON_SESSION: Windows has no Credential
// Manager for the session, as for an ssh login with a key
const errNoLogonSession = syscall.Errno(1312)

// keychainCause is err, or what to do when the session has no keychain at all
func keychainCause(err error) error {
	if errors.Is(err, errNoLogonSession) {
		return i18n.Wrap(err, "this session has no Windows Credential Manager, as an ssh login with a key has none: run aga after a password login, or set AGA_INSECURE_STORAGE=true to keep the credentials in plain files")
	}
	return err
}

// Save stores a credential in the OS keychain: the parts of a long value
// first, the entry naming them last, then the parts an earlier, longer value
// left
func (k *KeychainStorage) Save(key string, value string) error {
	before := 0
	if stored, err := keyring.Get(ServiceName, key); err == nil {
		before, _ = splitParts(key, stored)
	}
	n := 0
	if len(value) > maxEntry {
		for start := 0; start < len(value); {
			end := min(start+maxEntry, len(value))
			for end < len(value) && !utf8.RuneStart(value[end]) {
				end-- // a part ends between characters
			}
			n++
			if err := keyring.Set(ServiceName, partKey(key, n), value[start:end]); err != nil {
				return i18n.Errorf("failed to save credential to keychain: %w", keychainCause(err))
			}
			start = end
		}
		value = splitMarker + strconv.Itoa(n)
	}
	if err := keyring.Set(ServiceName, key, value); err != nil {
		return i18n.Errorf("failed to save credential to keychain: %w", keychainCause(err))
	}
	for i := n + 1; i <= before; i++ {
		if err := deleteEntry(partKey(key, i)); err != nil {
			return err
		}
	}
	return nil
}

// Load retrieves a credential from the OS keychain, joining a split one
func (k *KeychainStorage) Load(key string) (string, error) {
	value, err := keyring.Get(ServiceName, key)
	if err != nil {
		if errors.Is(err, keyring.ErrNotFound) {
			return "", i18n.Errorf("credential %w: %s", ErrNotFound, key)
		}
		return "", i18n.Errorf("failed to load credential from keychain: %w", keychainCause(err))
	}
	n, err := splitParts(key, value)
	if err != nil || n == 0 {
		return value, err
	}
	var joined strings.Builder
	for i := 1; i <= n; i++ {
		part, err := keyring.Get(ServiceName, partKey(key, i))
		if errors.Is(err, keyring.ErrNotFound) {
			return "", i18n.NewError("credential %s is missing its part %d of %d; store it again", key, i, n)
		}
		if err != nil {
			return "", i18n.Errorf("failed to load credential from keychain: %w", keychainCause(err))
		}
		joined.WriteString(part)
	}
	return joined.String(), nil
}

// Delete removes a credential from the OS keychain, the parts of a split one
// first
func (k *KeychainStorage) Delete(key string) error {
	if stored, err := keyring.Get(ServiceName, key); err == nil {
		n, _ := splitParts(key, stored)
		for i := 1; i <= n; i++ {
			if err := deleteEntry(partKey(key, i)); err != nil {
				return err
			}
		}
	}
	return deleteEntry(key)
}

// deleteEntry removes one keychain entry; an absent one is not an error
func deleteEntry(key string) error {
	if err := keyring.Delete(ServiceName, key); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return i18n.Errorf("failed to delete credential from keychain: %w", keychainCause(err))
	}
	return nil
}

// Exists checks if a credential exists in the OS keychain
func (k *KeychainStorage) Exists(key string) bool {
	_, err := keyring.Get(ServiceName, key)
	return err == nil
}

// FileStorage stores credentials as JSON files in the .credentials directory
// of the books (INSECURE - for development and tests), which their
// .gitignore keeps out of git
type FileStorage struct {
	// BooksDir is the books directory
	BooksDir string
}

// getCredentialsDir returns the directory of the credential files
func (f *FileStorage) getCredentialsDir() string {
	return filepath.Join(f.BooksDir, Dir)
}

// getFilePath returns the path for a specific credential key
func (f *FileStorage) getFilePath(key string) string {
	return filepath.Join(f.getCredentialsDir(), fmt.Sprintf("%s.cred", key))
}

// Save stores a credential in a JSON file; only Save creates the directory
func (f *FileStorage) Save(key string, value string) error {
	if err := os.MkdirAll(f.getCredentialsDir(), 0o700); err != nil {
		return err
	}
	path := f.getFilePath(key)

	// Store as JSON for consistency
	data := map[string]string{"value": value}
	jsonData, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(path, jsonData, 0600)
}

// Load retrieves a credential from a JSON file
func (f *FileStorage) Load(key string) (string, error) {
	path := f.getFilePath(key)

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", i18n.Errorf("credential %w: %s", ErrNotFound, key)
		}
		return "", err
	}

	var result map[string]string
	if err := json.Unmarshal(data, &result); err != nil {
		return "", err
	}

	value, ok := result["value"]
	if !ok {
		return "", i18n.Errorf("invalid credential file format")
	}

	return value, nil
}

// Delete removes a credential file
func (f *FileStorage) Delete(key string) error {
	path := f.getFilePath(key)

	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}

	return nil
}

// Exists checks if a credential file exists
func (f *FileStorage) Exists(key string) bool {
	_, err := os.Stat(f.getFilePath(key))
	return err == nil
}
