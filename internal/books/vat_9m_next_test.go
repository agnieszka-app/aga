package books

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// withJPKBlock names the taxpayer for the files aga writes
func withJPKBlock(in Inputs) Inputs {
	born := mustDate("1985-04-12")
	s := *in.Settings
	s.JPK = &JPKTaxpayer{FirstName: "Jan", Surname: "Kowalski", BirthDate: &born, TaxOfficeCode: "1471"}
	in.Settings = &s
	return in
}

// September, exempt, with an Irish and a US import and the np sale to
// Lithuania: the close step names VAT-9M with VAT-UE, the VAT to pay, the
// VAT-UE registration an EU import needs, and the command once the month has
// ended; no JPK_V7M
func TestNextSteps_VAT9MCloseStep(t *testing.T) {
	in := withJPKBlock(exemptClosable(t, importOn(t, "IE-1", "2026-09-20"), usImportOn(t, "INV-1", "2026-09-25")))
	l := Replay(in, nil, nil)
	v, ok := l.VAT9M(september)
	require.True(t, ok)
	close := stepTitled(t, l.NextSteps(mustDate("2026-10-10"), NextOptions{}), "File 2026-09 and close it")
	why := strings.Join(close.Why, "\n")
	assert.Contains(t, why, "2026-09 is complete: PPE and DRA are due on 2026-10-20, VAT-9M with its VAT and VAT-UE on 2026-10-25; no JPK_V7M, as you are exempt from VAT (art. 113) all month")
	assert.Contains(t, why, "VAT to pay for 2026-09: "+v.P18.StringFixed(0)+" PLN (VAT-9M P_18), with no right to deduct it, by 2026-10-25, to your tax micro-account (mikrorachunek podatkowy)")
	assert.Contains(t, why, "an import of services from an EU business needs your registration for VAT-UE before it (art. 97 ust. 3 pkt 1)")
	commands := strings.Join(close.Commands, "\n")
	assert.Contains(t, commands, "aga books vat-9m 2026-09 --validate    # the VAT-9M to upload in e-Deklaracje")
	assert.NotContains(t, commands, "jpk-v7m")

	// written, then filed
	l.VAT9MRecords = map[Month][]VAT9MRecord{september: {{FilingHeader: FilingHeader{Period: september, Version: 1, Status: FilingGenerated, WrittenOn: mustDate("2026-10-05")}, Purpose: 1, VAT9MFigures: v.Figures()}}}
	close = stepTitled(t, l.NextSteps(mustDate("2026-10-10"), NextOptions{}), "File 2026-09 and close it")
	assert.Contains(t, close.Why, "jpk/2026/VAT-9M_2026-09.xml is written: upload it in e-Deklaracje, then close the month")
	assert.NotContains(t, strings.Join(close.Commands, "\n"), "vat-9m")
	l.VAT9MRecords[september][0].Status = FilingFiled
	close = stepTitled(t, l.NextSteps(mustDate("2026-10-10"), NextOptions{}), "File 2026-09 and close it")
	assert.Contains(t, close.Why, "jpk/2026/VAT-9M_2026-09.xml is filed")

	// a US import alone needs no VAT-UE registration
	in = withJPKBlock(exemptClosable(t, usImportOn(t, "INV-1", "2026-09-25")))
	close = stepTitled(t, Replay(in, nil, nil).NextSteps(mustDate("2026-10-10"), NextOptions{}), "File 2026-09 and close it")
	why = strings.Join(close.Why, "\n")
	assert.Contains(t, why, "VAT-9M with its VAT and VAT-UE on 2026-10-25")
	assert.NotContains(t, why, "VAT-UE before it")
}

// before September ends there is nothing to write; without the jpk block the
// close step gives the figures and the 25th, no command
func TestNextSteps_VAT9MBeforeTheEndAndByHand(t *testing.T) {
	in := withJPKBlock(exemptClosable(t, importOn(t, "IE-1", "2026-09-20")))
	steps := Replay(in, nil, nil).NextSteps(mustDate("2026-09-28"), NextOptions{})
	for _, s := range steps {
		assert.NotContains(t, strings.Join(s.Commands, "\n"), "vat-9m", s.Title)
	}
	stepTitled(t, steps, "Wait for 2026-09 to end")

	in = exemptClosable(t, importOn(t, "IE-1", "2026-09-20"))
	close := stepTitled(t, Replay(in, nil, nil).NextSteps(mustDate("2026-10-10"), NextOptions{}), "File 2026-09 and close it")
	assert.Contains(t, close.Why, "the VAT-9M of 2026-09, to file by hand by 2026-10-25 in the e-Deklaracje XML tool: P_10 0, P_11 0, P_12 80, P_13 18, P_18 18 PLN (aga writes it with a jpk block in settings.json)")
	assert.NotContains(t, strings.Join(close.Commands, "\n"), "vat-9m")
}

// an open month whose VAT-9M was written or filed and whose only import then
// went: the file is not needed, or its korekta to zero is
func TestNextSteps_VAT9MImportGone(t *testing.T) {
	in := withJPKBlock(exemptClosable(t))
	l := Replay(in, nil, nil)
	figures := VAT9MFigures{P10: NewWholePLN(dec("0")), P11: NewWholePLN(dec("0")), P12: NewWholePLN(dec("80")), P13: NewWholePLN(dec("18")), P18: NewWholePLN(dec("18"))}
	l.VAT9MRecords = map[Month][]VAT9MRecord{september: {{FilingHeader: FilingHeader{Period: september, Version: 1, Status: FilingGenerated, WrittenOn: mustDate("2026-10-05")}, Purpose: 1, VAT9MFigures: figures}}}
	close := stepTitled(t, l.NextSteps(mustDate("2026-10-10"), NextOptions{}), "File 2026-09 and close it")
	assert.Contains(t, close.Why, "jpk/2026/VAT-9M_2026-09.xml, written on 2026-10-05, is not needed any more: remove it, or record it as filed if you filed it (aga books vat-9m 2026-09 --filed)")
	assert.Contains(t, close.Commands, "aga books vat-9m 2026-09 --replace     # if you did not file the one written before")

	l.VAT9MRecords[september][0].Status = FilingFiled
	close = stepTitled(t, l.NextSteps(mustDate("2026-10-10"), NextOptions{}), "File 2026-09 and close it")
	assert.Contains(t, close.Why, "jpk/2026/VAT-9M_2026-09.xml, filed, is not needed any more, as 2026-09 has no import of services left: file its korekta to zero before closing")
	assert.Contains(t, close.Commands, "aga books vat-9m 2026-09 --validate    # the VAT-9M to upload in e-Deklaracje")
}

// a closed exempt month's VAT-9M korekta and a month that changed sides get
// commands of their own, never the JPK_V7M korekta of an unnamed month
func TestNextSteps_VAT9MKorekty(t *testing.T) {
	in := withJPKBlock(exemptClosable(t, importOn(t, "IE-1", "2026-09-20")))
	sep := closeMonth(t, Replay(in, nil, nil), september, "c-sep")
	in = withPurchase(in, importOn(t, "IE-2", "2026-09-25"))
	fix := stepTitled(t, Replay(in, nil, ClosedFrom([]PeriodExport{sep})).NextSteps(mustDate("2026-10-10"), NextOptions{}), "Fix the problems in the books")
	assert.Contains(t, strings.Join(fix.Why, "\n"), "VAT-9M of 2026-09: closed with VAT-9M P_10 0, P_11 0, P_12 80, P_13 18 and P_18 18 PLN")
	assert.Equal(t, []string{
		"aga books vat-9m 2026-09 --validate    # the VAT-9M korekta to file",
		`aga books period amend 2026-09 --reason "VAT-9M filed"`,
		`aga books replay --reason "<what you fixed>"   # after editing files under inputs/`,
	}, fix.Commands)

	// September changed sides
	in = withJPKBlock(exemptClosable(t, importOn(t, "IE-1", "2026-09-20")))
	sep = closeMonth(t, Replay(in, nil, nil), september, "c-sep")
	in.VATStatuses = append(in.VATStatuses, activeFrom("2026-09-10", VATCauseExcluded))
	steps := Replay(in, nil, ClosedFrom([]PeriodExport{sep})).NextSteps(mustDate("2026-10-10"), NextOptions{})
	fix = stepTitled(t, steps, "Fix the problems in the books")
	assert.Equal(t, []string{
		"aga books jpk-v7m 2026-09 --validate   # the first JPK_V7M of 2026-09",
		"aga books vat-9m 2026-09 --validate    # the VAT-9M korekta to zero",
		`aga books period amend 2026-09 --reason "first JPK_V7M filed"`,
		`aga books replay --reason "<what you fixed>"   # after editing files under inputs/`,
	}, fix.Commands)
	korekty := stepTitled(t, steps, "File the korekty of closed months")
	assert.Contains(t, korekty.Commands, "aga books jpk-v7m 2026-09 --validate   # the first JPK_V7M of 2026-09", "the np sale's K_11, in the first JPK_V7M")
	for _, c := range korekty.Commands {
		assert.NotContains(t, c, "korekta to file")
	}
}

// the note of a month before VAT-9M(11) is said in its close step
func TestNextSteps_VAT9MByHandNote(t *testing.T) {
	defer func(start Month) { VAT9MStart = start }(VAT9MStart)
	VAT9MStart = october
	in := withJPKBlock(exemptClosable(t, importOn(t, "IE-1", "2026-09-20")))
	close := stepTitled(t, Replay(in, nil, nil).NextSteps(mustDate("2026-10-10"), NextOptions{}), "File 2026-09 and close it")
	why := strings.Join(close.Why, "\n")
	assert.Contains(t, why, "is declared on VAT-9M(10) for a month before March 2025, which aga does not write: file it by hand by 2026-10-25 with P_10 0, P_11 0, P_12 80, P_13 18 and P_18 18 PLN, the VAT to pay (aga says this until 2026-09 is closed, not after)")
	assert.NotContains(t, strings.Join(close.Commands, "\n"), "vat-9m")
	for _, s := range Replay(in, nil, nil).NextSteps(mustDate("2026-10-10"), NextOptions{}) {
		assert.NotEqual(t, "Fix the problems in the books", s.Title, "the note is the close step's")
	}
}
