package vat9m11schema

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/agnieszka-app/aga/internal/xsd"
	jpkv7m3schema "github.com/agnieszka-app/aga/schemas/jpk_v7m3"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// the README table records the vendored hash of every file; a mismatch means
// the files changed (or git rewrote their line endings) without the table
func TestSchemaFilesMatchREADME(t *testing.T) {
	readme, err := os.ReadFile("README.md")
	require.NoError(t, err)
	row := regexp.MustCompile("(?m)^\\| `([^`]+\\.xsd)` \\| .+ \\| `([0-9a-f]{64})` \\| `([0-9a-f]{64})` \\|$")
	want := map[string]string{}
	for _, m := range row.FindAllStringSubmatch(string(readme), -1) {
		want[m[1]] = m[3]
	}

	names, err := fs.Glob(FS, "*.xsd")
	require.NoError(t, err)
	got := map[string]string{}
	for _, name := range names {
		data, err := FS.ReadFile(name)
		require.NoError(t, err)
		sum := sha256.Sum256(data)
		got[name] = hex.EncodeToString(sum[:])
	}
	assert.Equal(t, want, got)
}

// every import and include points at a file of the set, never at the network
func TestSchemasResolveLocally(t *testing.T) {
	loc := regexp.MustCompile(`schemaLocation="([^"]+)"`)
	names, err := fs.Glob(FS, "*.xsd")
	require.NoError(t, err)
	sort.Strings(names)
	require.Contains(t, names, VAT9M)

	imports := 0
	for _, name := range names {
		data, err := FS.ReadFile(name)
		require.NoError(t, err)
		for _, m := range loc.FindAllStringSubmatch(string(data), -1) {
			imports++
			assert.NotContains(t, m[1], "/", "%s imports %s", name, m[1])
			assert.Contains(t, names, m[1], "%s imports %s", name, m[1])
		}
	}
	assert.Equal(t, 4, imports, "three in the form, one in ORD-ZU")
}

// the two files the JPK_V7M(3) set also has are its bytes
func TestSharedFilesMatchJPK(t *testing.T) {
	for _, name := range []string{"StrukturyDanych_v12-0E.xsd", "KodyUrzedowSkarbowych_v8-0E.xsd"} {
		ours, err := FS.ReadFile(name)
		require.NoError(t, err)
		theirs, err := jpkv7m3schema.FS.ReadFile(name)
		require.NoError(t, err)
		assert.True(t, bytes.Equal(ours, theirs), name)
	}
}

func vat9m(purpose, fields string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<Deklaracja xmlns="http://crd.gov.pl/wzor/2025/02/26/13697/" xmlns:etd="http://crd.gov.pl/xml/schematy/dziedzinowe/mf/2022/09/13/eD/DefinicjeTypy/">` +
		`<Naglowek><KodFormularza kodSystemowy="VAT-9M (11)" kodPodatku="VAT" rodzajZobowiazania="Z" wersjaSchemy="1-0E">VAT-9M</KodFormularza>` +
		`<WariantFormularza>11</WariantFormularza><CelZlozenia poz="P_7">` + purpose + `</CelZlozenia><Rok>2026</Rok><Miesiac>10</Miesiac><KodUrzedu>1435</KodUrzedu></Naglowek>` +
		`<Podmiot1 rola="Podatnik"><etd:OsobaFizyczna><etd:NIP>5260250274</etd:NIP><etd:ImiePierwsze>JAN</etd:ImiePierwsze>` +
		`<etd:Nazwisko>KOWALSKI</etd:Nazwisko><etd:DataUrodzenia>1985-04-12</etd:DataUrodzenia></etd:OsobaFizyczna></Podmiot1>` +
		`<PozycjeSzczegolowe>` + fields + `</PozycjeSzczegolowe><Pouczenia>1</Pouczenia></Deklaracja>`
}

const allFields = `<P_10>215</P_10><P_11>49</P_11><P_12>430</P_12><P_13>99</P_13>` +
	`<P_14>0</P_14><P_15>0</P_15><P_16>0</P_16><P_17>0</P_17><P_18>148</P_18>`

// the root compiles offline and takes what aga writes: a first declaration
// and a korekta to zero; P_18 is required and fields come in pairs
func TestSchemaValidates(t *testing.T) {
	if _, err := exec.LookPath("xmllint"); err != nil {
		t.Skip("xmllint not installed")
	}
	ctx := context.Background()
	schema := xsd.Schema{Name: "VAT-9M(11)", FS: FS, Root: VAT9M}
	require.NoError(t, xsd.Validate(ctx, []byte(vat9m("1", allFields)), schema))
	zero := strings.NewReplacer("215", "0", "49", "0", "430", "0", "99", "0", "148", "0").Replace(allFields)
	require.NoError(t, xsd.Validate(ctx, []byte(vat9m("2", zero)), schema))

	err := xsd.Validate(ctx, []byte(vat9m("1", strings.Replace(allFields, "<P_18>148</P_18>", "", 1))), schema)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "P_18")
	assert.Error(t, xsd.Validate(ctx, []byte(vat9m("1", strings.Replace(allFields, "<P_11>49</P_11>", "", 1))), schema), "P_10 goes with P_11")
	assert.Error(t, xsd.Validate(ctx, []byte(vat9m("3", allFields)), schema))
	assert.Error(t, xsd.Validate(ctx, []byte(vat9m("1", strings.Replace(allFields, "<P_10>215</P_10>", "<P_10>215.40</P_10>", 1))), schema), "whole złoty")
}
