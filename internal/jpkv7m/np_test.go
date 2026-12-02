package jpkv7m

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/agnieszka-app/aga/internal/books"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// npIMonthVAT: an np II sale to a German buyer and np I sales to buyers
// outside the EU, one without a tax ID, a Swiss one and one in Northern
// Ireland; P_12 counts the np II sale only
func npIMonthVAT() books.VATMonth {
	row := func(n, country, id, name, k11, k12, np string) books.JPKRow {
		return books.JPKRow{Invoice: "FV/2026/10/00" + n, KSeFNumber: "5555555555-20261031-0A1B2C3D4E5F-0" + n, BuyerCountry: country, BuyerVATID: id, BuyerName: name,
			IssueDate: date("2026-10-31"), SaleDate: date("2026-10-31"), TaxPoint: date("2026-10-31"), K11: money(k11), K12: money(k12), NP: np}
	}
	return books.VATMonth{
		Rows: []books.JPKRow{
			row("1", "DE", "123456789", "Acme GmbH", "21015.00", "21015.00", ""),
			row("2", "US", "", "Example Inc.", "4000.00", "0", books.NPI),
			row("3", "CH", "CHE123456789", "Beispiel AG", "900.00", "0", books.NPI),
			row("4", "XI", "XI123456789", "Example NI Ltd", "100.00", "0", books.NPI),
		},
		P11: whole("26015.00"), P12: whole("21015.00"), VATDue: whole("0"),
	}
}

func TestBuild_NPIRows(t *testing.T) {
	model := books.JPKV7MModelOf(month(2026, time.October), npIMonthVAT(), nil)
	d, err := Build(model, header(), both)
	require.NoError(t, err)
	out, err := Marshal(d)
	require.NoError(t, err)
	validate(t, out)
	xml := betweenTags.ReplaceAllString(string(out), "><")
	assert.Equal(t, 1, strings.Count(xml, "<K_12>"), "np I rows have K_11 only")
	assert.Equal(t, 4, strings.Count(xml, "<K_11>"))
	assert.Contains(t, xml, "<NrKontrahenta>BRAK</NrKontrahenta>")
	assert.Contains(t, xml, "<KodKrajuNadaniaTIN>CH</KodKrajuNadaniaTIN><NrKontrahenta>CHE123456789</NrKontrahenta>")
	assert.Contains(t, xml, "<KodKrajuNadaniaTIN>XI</KodKrajuNadaniaTIN><NrKontrahenta>XI123456789</NrKontrahenta>")
	assert.Contains(t, xml, "<P_11>26015</P_11><P_12>21015</P_12>")

	// the quarter's third month: the JPK_V7K with the VAT-7K
	model = books.JPKV7MModelOf(month(2026, time.December), npIMonthVAT(), nil)
	d, err = Build(model, headerV7K(), both)
	require.NoError(t, err)
	out, err = Marshal(d)
	require.NoError(t, err)
	validateAgainst(t, out, SchemaV7K)
	assert.Contains(t, betweenTags.ReplaceAllString(string(out), "><"), "<P_11>26015</P_11><P_12>21015</P_12>")
}

// betweenTags is the indentation between elements
var betweenTags = regexp.MustCompile(`>\s+<`)
