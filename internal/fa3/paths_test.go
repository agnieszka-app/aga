package fa3

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/agnieszka-app/aga/internal/formview"
	"github.com/agnieszka-app/aga/internal/i18n"
)

// subsetLeaves are the paths of subsetPaths that hold a value: no other path
// goes below them; under Faktura, as a comparison names them
func subsetLeaves() []string {
	var out []string
	for p := range subsetPaths {
		leaf := true
		for q := range subsetPaths {
			if strings.HasPrefix(q, p+"/") {
				leaf = false
				break
			}
		}
		if leaf {
			out = append(out, strings.TrimPrefix(p, "Faktura/"))
		}
	}
	return out
}

func TestWrittenCoversSubset(t *testing.T) {
	leaves := subsetLeaves()
	for _, p := range leaves {
		assert.Contains(t, written, p, "a leaf aga writes without a label")
	}
	for p := range written {
		assert.Contains(t, leaves, p, "a label for an element aga does not write")
	}
}

func TestLabelAndKind(t *testing.T) {
	defer i18n.Set(i18n.EN)
	assert.Equal(t, "invoice number", Label("Fa/P_2"))
	assert.Equal(t, "item name", Label("Fa/FaWiersz[2]/P_7"), "positions are dropped")
	assert.Equal(t, "net at 23%", Label("Fa/P_13_1"))
	assert.Empty(t, Label("Stopka/Informacje[1]/StopkaFaktury"), "an element aga never writes")

	i18n.Set(i18n.PL)
	assert.Equal(t, "numer faktury", Label("Fa/P_2"))
	assert.Equal(t, "netto przy 23%", Label("Fa/P_13_1"))

	for _, p := range []string{"Fa/P_13_1", "Fa/P_14_1W", "Fa/P_13_9", "Fa/P_15", "Fa/FaWiersz[1]/P_8B", "Fa/FaWiersz[1]/P_9A", "Fa/FaWiersz[1]/P_11"} {
		assert.Equal(t, formview.Amount, KindOf(p), p)
	}
	assert.Equal(t, formview.Rate, KindOf("Fa/FaWiersz[1]/KursWaluty"))
	for _, p := range []string{"Fa/P_1", "Fa/OkresFa/P_6_Od", "Fa/OkresFa/P_6_Do", "Fa/Platnosc/TerminPlatnosci[1]/Termin"} {
		assert.Equal(t, formview.Date, KindOf(p), p)
	}
	for _, p := range []string{"Fa/P_2", "Fa/Platnosc/RachunekBankowy[1]/NrRB", "Podmiot2/DaneIdentyfikacyjne/NrVatUE", "Fa/Adnotacje/P_18", "Stopka/Informacje[1]/StopkaFaktury"} {
		assert.Equal(t, formview.Code, KindOf(p), p)
	}
}
