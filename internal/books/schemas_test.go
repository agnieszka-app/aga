package books

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// every schema file names its format after itself: sale-invoice.v1.json is
// sale-invoice/v1 in title and in the schema field's const, and its $id ends
// with the file name
func TestSchemas_NamedAfterTheirFiles(t *testing.T) {
	paths, err := filepath.Glob("../../schemas/*.json")
	require.NoError(t, err)
	require.NotEmpty(t, paths)

	for _, p := range paths {
		file := filepath.Base(p)
		t.Run(file, func(t *testing.T) {
			raw, err := os.ReadFile(p)
			require.NoError(t, err)
			var schema struct {
				ID         string `json:"$id"`
				Title      string `json:"title"`
				Properties struct {
					Schema struct {
						Const string `json:"const"`
					} `json:"schema"`
				} `json:"properties"`
			}
			require.NoError(t, json.Unmarshal(raw, &schema))

			name, version, ok := strings.Cut(strings.TrimSuffix(file, ".json"), ".")
			require.True(t, ok, "file name is <name>.<version>.json")
			assert.Equal(t, name+"/"+version, schema.Title)
			assert.Equal(t, schema.Title, schema.Properties.Schema.Const)
			assert.True(t, strings.HasSuffix(schema.ID, "/"+file), "$id %q ends with /%s", schema.ID, file)
		})
	}
}
