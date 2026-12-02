package ksef

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseEnvironment(t *testing.T) {
	for in, want := range map[string]Environment{
		"test": EnvTest, "demo": EnvDemo, "prod": EnvProd,
		// what the KSeF 1.0 configuration stored
		"production": EnvProd, " PROD ": EnvProd,
	} {
		got, err := ParseEnvironment(in)
		require.NoError(t, err, in)
		assert.Equal(t, want, got, in)
	}
	_, err := ParseEnvironment("staging")
	assert.ErrorContains(t, err, `KSeF environment "staging" is not test, demo or prod`)
}

func TestEnvironmentURLs(t *testing.T) {
	t.Setenv(BaseURLEnv, "")
	assert.Equal(t, "https://api-test.ksef.mf.gov.pl/v2", EnvTest.APIBaseURL())
	assert.Equal(t, "https://api-demo.ksef.mf.gov.pl/v2", EnvDemo.APIBaseURL())
	assert.Equal(t, "https://api.ksef.mf.gov.pl/v2", EnvProd.APIBaseURL())

	assert.Equal(t, "https://qr-test.ksef.mf.gov.pl", EnvTest.QRBaseURL())
	assert.Equal(t, "https://qr-demo.ksef.mf.gov.pl", EnvDemo.QRBaseURL())
	assert.Equal(t, "https://qr.ksef.mf.gov.pl", EnvProd.QRBaseURL())

	t.Setenv(BaseURLEnv, "http://127.0.0.1:9/v2/")
	assert.Equal(t, "http://127.0.0.1:9/v2", EnvProd.APIBaseURL())
	assert.Equal(t, "https://qr.ksef.mf.gov.pl", EnvProd.QRBaseURL(), "the override is for the API only")
}
