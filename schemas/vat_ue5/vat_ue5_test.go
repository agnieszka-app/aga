package vatue5schema

import (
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
	jpkewp4schema "github.com/agnieszka-app/aga/schemas/jpk_ewp4"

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
	require.Contains(t, names, VATUE)
	require.Contains(t, names, VATUEK)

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
	assert.Equal(t, 7, imports, "two for each form, one in StrukturyDanych, two in ElementarneTypyDanych")
}

// the jpk settings are checked against the v8-0E office codes; VAT-UE takes
// the v6-0E list, which must not lack any of them
func TestTaxOfficeCodesMatchJPK(t *testing.T) {
	data, err := FS.ReadFile("KodyUrzedowSkarbowych_v6-0E.xsd")
	require.NoError(t, err)
	v6 := map[string]bool{}
	for _, m := range regexp.MustCompile(`<xsd:enumeration value="(\d{4})"`).FindAllSubmatch(data, -1) {
		v6[string(m[1])] = true
	}
	assert.Equal(t, jpkewp4schema.TaxOfficeCodes(), v6)
}

const podmiot = `<Podmiot1 rola="Podatnik"><etd:OsobaFizyczna><etd:NIP>5260250274</etd:NIP><etd:ImiePierwsze>JAN</etd:ImiePierwsze>` +
	`<etd:Nazwisko>KOWALSKI</etd:Nazwisko><etd:DataUrodzenia>1985-04-12</etd:DataUrodzenia></etd:OsobaFizyczna></Podmiot1>`

func vatUE(country string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>
<Deklaracja xmlns="http://crd.gov.pl/wzor/2021/01/12/10293/" xmlns:etd="http://crd.gov.pl/xml/schematy/dziedzinowe/mf/2020/03/11/eD/DefinicjeTypy/">` +
		`<Naglowek><KodFormularza kodSystemowy="VAT-UE (5)" wersjaSchemy="2-0E">VAT-UE</KodFormularza><WariantFormularza>5</WariantFormularza>` +
		`<Rok>2026</Rok><Miesiac>9</Miesiac><CelZlozenia>1</CelZlozenia><KodUrzedu>1435</KodUrzedu></Naglowek>` + podmiot +
		`<PozycjeSzczegolowe><Grupa3><P_Ua>` + country + `</P_Ua><P_Ub>100017725117</P_Ub><P_Uc>31777</P_Uc></Grupa3></PozycjeSzczegolowe>` +
		`<Pouczenie>1</Pouczenie></Deklaracja>`
}

const vatUEK = `<?xml version="1.0" encoding="UTF-8"?>
<Deklaracja xmlns="http://crd.gov.pl/wzor/2021/01/26/10316/" xmlns:etd="http://crd.gov.pl/xml/schematy/dziedzinowe/mf/2020/03/11/eD/DefinicjeTypy/">` +
	`<Naglowek><KodFormularza kodSystemowy="VATUEK (5)" wersjaSchemy="2-1E">VAT-UEK</KodFormularza><WariantFormularza>5</WariantFormularza>` +
	`<Rok>2026</Rok><Miesiac>9</Miesiac><CelZlozenia>1</CelZlozenia><KodUrzedu>1435</KodUrzedu></Naglowek>` + podmiot +
	`<PozycjeSzczegolowe>` +
	`<Grupa3><P_UBa>LT</P_UBa><P_UBb>100017725117</P_UBb><P_UBc>31777</P_UBc><P_UJa>LT</P_UJa><P_UJb>100017725117</P_UJb><P_UJc>-500</P_UJc></Grupa3>` +
	`<Grupa3><P_UBa>DE</P_UBa><P_UBb>123456789</P_UBb><P_UBc>100</P_UBc></Grupa3>` +
	`<Grupa3><P_UJa>EL</P_UJa><P_UJb>123456789</P_UJb><P_UJc>0</P_UJc></Grupa3>` +
	`</PozycjeSzczegolowe><Pouczenie>1</Pouczenie></Deklaracja>`

// both roots compile offline and take what aga writes: a services row, a
// correction with BYŁO and JEST, BYŁO alone, JEST alone, negative and zero
// amounts; XI is not a services country
func TestSchemasValidate(t *testing.T) {
	if _, err := exec.LookPath("xmllint"); err != nil {
		t.Skip("xmllint not installed")
	}
	ctx := context.Background()
	ue := xsd.Schema{Name: "VAT-UE(5)", FS: FS, Root: VATUE}
	uek := xsd.Schema{Name: "VAT-UEK(5)", FS: FS, Root: VATUEK}
	require.NoError(t, xsd.Validate(ctx, []byte(vatUE("LT")), ue))
	require.NoError(t, xsd.Validate(ctx, []byte(vatUEK), uek))

	err := xsd.Validate(ctx, []byte(vatUE("XI")), ue)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "P_Ua")
	assert.Error(t, xsd.Validate(ctx, []byte(strings.Replace(vatUEK, "<P_UJc>0</P_UJc>", "", 1)), uek), "a JEST triple is whole")
}
