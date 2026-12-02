package books

import (
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadConfig(t *testing.T) {
	c, err := LoadConfig(fstest.MapFS{})
	require.NoError(t, err)
	assert.Equal(t, NewConfig(), c, "no file is an empty config")

	c, err = LoadConfig(fstest.MapFS{ConfigFile: {Data: []byte(`{"schema":"config/v1","language":"pl"}`)}})
	require.NoError(t, err)
	assert.Equal(t, "pl", c.Language)

	for data, want := range map[string]string{
		`{"schema":"config/v1","language":"de"}`:                                       `config.json: language: unsupported language "de": use en or pl`,
		`{"schema":"config/v1","colour":"blue"}`:                                       `config.json: decode config/v1: json: unknown field "colour"`,
		`{"schema":"settings/v1","language":"pl"}`:                                     `config.json: unsupported schema "settings/v1", expected "config/v1"`,
		`{"schema":"config/v1","language":"pl"} {}`:                                    `config.json: decode config/v1: trailing data after the document`,
		`{"schema":"config/v1","ksef":{"environment":"staging"}}`:                      `config.json: ksef.environment: "staging" is not prod, test or demo`,
		`{"schema":"config/v1","ksef":{"environment":"test","credentials":"../../x"}}`: `config.json: ksef.credentials: "../../x" is not 16 hex digits`,
	} {
		_, err := LoadConfig(fstest.MapFS{ConfigFile: {Data: []byte(data)}})
		assert.EqualError(t, err, want, data)
	}
}

func TestConfigKSeF(t *testing.T) {
	assert.Equal(t, KSeFProd, NewConfig().KSeFEnvironment(), "books without a ksef block are on prod")

	id := NewCredentialsID()
	assert.Regexp(t, `^[0-9a-f]{16}$`, id)
	assert.NotEqual(t, id, NewCredentialsID())

	c := NewConfig()
	c.KSeF = &KSeFConfig{Environment: KSeFTest, Credentials: id}
	data, err := MarshalDocument(c)
	require.NoError(t, err)
	assert.Contains(t, string(data), `"ksef": {`)
	got, err := LoadConfig(fstest.MapFS{ConfigFile: {Data: data}})
	require.NoError(t, err)
	assert.Equal(t, c, got)
	assert.Equal(t, KSeFTest, got.KSeFEnvironment())
}

func TestConfigKSeFReadOnly(t *testing.T) {
	assert.False(t, NewConfig().KSeFReadOnly(), "books without a ksef block can issue")
	c, err := LoadConfig(fstest.MapFS{ConfigFile: {Data: []byte(`{"schema":"config/v1","ksef":{"environment":"prod"}}`)}})
	require.NoError(t, err)
	assert.False(t, c.KSeFReadOnly(), "books from before the field can issue")

	c, err = LoadConfig(fstest.MapFS{ConfigFile: {Data: []byte(`{"schema":"config/v1","ksef":{"environment":"prod","read_only":true}}`)}})
	require.NoError(t, err)
	assert.True(t, c.KSeFReadOnly())

	data, err := MarshalDocument(Config{Schema: SchemaConfig, KSeF: &KSeFConfig{Environment: KSeFProd}})
	require.NoError(t, err)
	assert.NotContains(t, string(data), "read_only", "omitted when false")
}
