package ksef

import (
	"os"
	"strings"

	"github.com/agnieszka-app/aga/internal/i18n"
)

// Environment is a KSeF 2.0 environment
type Environment string

const (
	// EnvTest is the test environment (release candidates, fake data)
	EnvTest Environment = "test"
	// EnvDemo is the pre-production environment
	EnvDemo Environment = "demo"
	// EnvProd is production: invoices sent there are legally issued
	EnvProd Environment = "prod"
)

// BaseURLEnv overrides the API base URL of every environment, for tests
// against a fake server
const BaseURLEnv = "AGA_KSEF_URL"

// ParseEnvironment reads an environment name; "production", which the KSeF 1.0
// configuration stored, means prod
func ParseEnvironment(s string) (Environment, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "test":
		return EnvTest, nil
	case "demo":
		return EnvDemo, nil
	case "prod", "production":
		return EnvProd, nil
	}
	return "", i18n.NewError("KSeF environment %q is not test, demo or prod", s)
}

// APIBaseURL is the KSeF 2.0 API root, or the URL in AGA_KSEF_URL
func (e Environment) APIBaseURL() string {
	if u := os.Getenv(BaseURLEnv); u != "" {
		return strings.TrimRight(u, "/")
	}
	return "https://" + e.host("api") + "/v2"
}

// QRBaseURL is the host of the invoice verification links (KOD I)
func (e Environment) QRBaseURL() string {
	return "https://" + e.host("qr")
}

func (e Environment) host(service string) string {
	switch e {
	case EnvTest:
		return service + "-test.ksef.mf.gov.pl"
	case EnvDemo:
		return service + "-demo.ksef.mf.gov.pl"
	default:
		return service + ".ksef.mf.gov.pl"
	}
}
