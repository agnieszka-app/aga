package books

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"regexp"
	"slices"

	"github.com/agnieszka-app/aga/internal/i18n"
)

// ConfigFile holds aga's own settings for these books: the output language
// and where the books log in to KSeF. It is committed with the books but is
// not an input: replay and verify never read it; books import, invoice book
// and the KSeF commands read its KSeF environment
const ConfigFile = "config.json"

// SchemaConfig is the schema of ConfigFile
const SchemaConfig = "config/v1"

// Config is ConfigFile
type Config struct {
	Schema string `json:"schema"`
	// Language is the output language: en or pl; empty means not set
	Language string `json:"language,omitempty"`
	// KSeF is where the books log in to KSeF; nil means prod, with no
	// credentials stored yet
	KSeF *KSeFConfig `json:"ksef,omitempty"`
}

// KSeFConfig is the ksef block of ConfigFile
type KSeFConfig struct {
	// Environment is prod, test or demo; test and demo make trial books
	Environment string `json:"environment"`
	// Credentials names the keychain entries of the books' token, certificate
	// and key: 16 hex digits, made by aga ksef config
	Credentials string `json:"credentials,omitempty"`
	// ReadOnly is access that only reads KSeF, for books kept next to another
	// program that issues the invoices: aga drafts and sends nothing
	ReadOnly bool `json:"read_only,omitempty"`
}

// KSeFReadOnly reports whether the books only read KSeF
func (c Config) KSeFReadOnly() bool { return c.KSeF != nil && c.KSeF.ReadOnly }

// KSeF environments of the books, as aga ksef config writes them
const (
	KSeFProd = "prod"
	KSeFTest = "test"
	KSeFDemo = "demo"
)

// credentialsID matches the id of the books' KSeF credentials
var credentialsID = regexp.MustCompile(`^[0-9a-f]{16}$`)

// KSeFEnvironment is the books' KSeF environment, prod without a ksef block
func (c Config) KSeFEnvironment() string {
	if c.KSeF == nil {
		return KSeFProd
	}
	return c.KSeF.Environment
}

// NewCredentialsID returns a random id for the keychain entries of the books'
// KSeF credentials
func NewCredentialsID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// Validate checks the environment and the credentials id
func (k KSeFConfig) Validate() error {
	if !slices.Contains([]string{KSeFProd, KSeFTest, KSeFDemo}, k.Environment) {
		return i18n.NewError("ksef.environment: %q is not prod, test or demo", k.Environment)
	}
	if k.Credentials != "" && !credentialsID.MatchString(k.Credentials) {
		return i18n.NewError("ksef.credentials: %q is not 16 hex digits", k.Credentials)
	}
	return nil
}

func (Config) schemaName() string { return SchemaConfig }

// NewConfig returns an empty Config
func NewConfig() Config { return Config{Schema: SchemaConfig} }

// Validate checks the language and the ksef block
func (c Config) Validate() error {
	if c.Language != "" {
		if _, err := i18n.Parse(c.Language); err != nil {
			return i18n.Wrap(err, "language: %v", err)
		}
	}
	if c.KSeF != nil {
		return c.KSeF.Validate()
	}
	return nil
}

// LoadConfig reads ConfigFile from the books in fsys; without the file it
// returns an empty Config
func LoadConfig(fsys fs.FS) (Config, error) {
	data, err := fs.ReadFile(fsys, ConfigFile)
	if errors.Is(err, fs.ErrNotExist) {
		return NewConfig(), nil
	}
	if err != nil {
		return Config{}, err
	}
	c, err := Decode[Config](data)
	if err == nil {
		err = c.Validate()
	}
	if err != nil {
		return Config{}, i18n.Wrap(err, "%s: %v", ConfigFile, err)
	}
	return c, nil
}
