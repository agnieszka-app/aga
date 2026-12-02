package ksef

import (
	"encoding/json"
	"errors"
	"regexp"

	"github.com/agnieszka-app/aga/internal/credentials"
	"github.com/agnieszka-app/aga/internal/i18n"
	"github.com/agnieszka-app/aga/internal/types"
)

// ErrNoCredentials means no KSeF credentials are stored yet, unlike a store
// that cannot be read (a locked keychain)
var ErrNoCredentials = i18n.NewError("KSeF credentials not found. Please run: aga ksef config")

// entries of the books' KSeF credentials in the credential store, each named
// with the books' credentials id: the token and the login method, and apart
// from them the certificate and its private key, as an entry holds a few KB
// at most
const (
	credentialsKey = "ksef_credentials"
	certificateKey = "ksef_certificate"
	privateKeyKey  = "ksef_private_key"
)

// credentialsID matches a books' credentials id; entry names, and with
// AGA_INSECURE_STORAGE file names, are made from it
var credentialsID = regexp.MustCompile(`^[0-9a-f]{16}$`)

// entry is the name of key for the credentials id
func entry(key, id string) (string, error) {
	if !credentialsID.MatchString(id) {
		return "", i18n.NewError("KSeF credentials id %q is not 16 hex digits", id)
	}
	return key + "." + id, nil
}

// LoadCredentials loads the KSeF credentials stored under a books' credentials
// id: the token, the login method and the certificate with its key. The NIP
// and the environment are the books', for the caller to fill in. Without an
// id, or nothing stored under it, it returns ErrNoCredentials. booksDir is the
// books directory, where AGA_INSECURE_STORAGE keeps them
func LoadCredentials(booksDir, id string) (*types.KSeFCredentials, error) {
	if id == "" {
		return nil, ErrNoCredentials
	}
	key, err := entry(credentialsKey, id)
	if err != nil {
		return nil, err
	}
	store := credentials.NewStore(booksDir)
	data, err := store.Load(key)
	if err != nil {
		// only a genuinely absent credential means "not configured yet"; a
		// locked keychain must not send the user to re-run setup
		if !errors.Is(err, credentials.ErrNotFound) {
			return nil, i18n.Errorf("failed to load KSeF credentials: %w", err)
		}
		return nil, ErrNoCredentials
	}

	var creds types.KSeFCredentials
	if err := json.Unmarshal([]byte(data), &creds); err != nil {
		return nil, i18n.Errorf("failed to load KSeF credentials: %w", err)
	}
	if creds.Certificate, err = loadOptional(store, certificateKey+"."+id); err != nil {
		return nil, err
	}
	if creds.PrivateKey, err = loadOptional(store, privateKeyKey+"."+id); err != nil {
		return nil, err
	}
	if (creds.Certificate == "") != (creds.PrivateKey == "") {
		return nil, i18n.NewError("the KSeF certificate is stored without its private key; store both again with aga ksef config")
	}
	return &creds, nil
}

// loadOptional is an entry of the store, or "" when it is absent
func loadOptional(store credentials.Store, key string) (string, error) {
	value, err := store.Load(key)
	if errors.Is(err, credentials.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", i18n.Errorf("failed to load KSeF credentials: %w", err)
	}
	return value, nil
}

// SaveCredentials stores creds under a books' credentials id, for the books
// in booksDir; a certificate stored before is removed when creds have none
func SaveCredentials(booksDir, id string, creds *types.KSeFCredentials) error {
	key, err := entry(credentialsKey, id)
	if err != nil {
		return err
	}
	store := credentials.NewStore(booksDir)
	data, err := json.MarshalIndent(creds, "", "  ")
	if err != nil {
		return err
	}
	for _, e := range []struct{ key, value string }{{privateKeyKey + "." + id, creds.PrivateKey}, {certificateKey + "." + id, creds.Certificate}} {
		if e.value == "" {
			err = store.Delete(e.key)
		} else {
			err = store.Save(e.key, e.value)
		}
		if err != nil {
			return err
		}
	}
	return store.Save(key, string(data))
}

// NewAuthenticator is how creds log in: with the certificate when one is
// stored, unless creds.Auth says token, else with the token
func NewAuthenticator(creds *types.KSeFCredentials) (Authenticator, error) {
	switch creds.AuthMethod() {
	case types.AuthCertificate:
		if creds.Certificate == "" {
			return nil, i18n.NewError("aga ksef config logs in with a certificate, but none is stored; store one with --cert and --key")
		}
		c, err := ReadCertificate([]byte(creds.Certificate), []byte(creds.PrivateKey), "")
		if err != nil {
			return nil, i18n.Errorf("the stored KSeF certificate: %w", err)
		}
		return CertificateAuthenticator{NIP: creds.NIP, Certificate: c}, nil
	case types.AuthToken:
		if creds.Token == "" {
			return nil, i18n.NewError("aga ksef config logs in with a KSeF token, but none is stored; store one with --token")
		}
		return TokenAuthenticator{NIP: creds.NIP, Token: creds.Token}, nil
	}
	return nil, i18n.NewError("KSeF login %q is not token or certificate", creds.Auth)
}
