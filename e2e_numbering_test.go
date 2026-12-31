package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var suggestedNumbering = regexp.MustCompile(`(?m)^  aga (invoice (?:profile|client) set .*)$`)

// the commands setup and client add print for the numbering of the earlier
// invoice run as printed, and the next draft goes on from its number
func TestE2E_NumberingOfAnEarlierInvoice(t *testing.T) {
	_, day := polishSalesUser(t)
	day("2026-10-05")
	aga(t, `books init --nip 5555555555 --start 2026-10 --zus-type full --health-mode current-year`)
	aga(t, `ksef config --token e2e-token --env test`)

	data, err := os.ReadFile("schemas/examples/invoice-draft.json")
	require.NoError(t, err)
	earlier := func(number string) string {
		path := filepath.Join(t.TempDir(), "earlier.json")
		draft := strings.Replace(string(data), "FV/2026/10/001", number, 1)
		draft = strings.Replace(draft, `"issue_date": "2026-10-31"`, `"issue_date": "2026-10-02"`, 1)
		require.NoError(t, os.WriteFile(path, []byte(draft), 0o600))
		return path
	}
	suggested := func(out string) string {
		m := suggestedNumbering.FindAllStringSubmatch(out, -1)
		require.NotEmpty(t, m, out)
		for _, c := range m {
			if strings.Contains(c[1], "--numbering") {
				return c[1]
			}
		}
		require.Fail(t, "no command for the numbering", out)
		return ""
	}

	out := aga(t, `invoice setup --from `+earlier("7/10/2026")+` --client-id uab`)
	assert.Contains(t, out, "Invoice 7/10/2026 is not in these books, so aga does not count on from it.")
	assert.Contains(t, out, `  aga invoice client set uab --numbering "{n}/{mm}/{yyyy}" `)
	assert.Contains(t, out, "Corrections follow the numbering you set, as KOR/{n}/{mm}/{yyyy}.")
	assert.Contains(t, aga(t, suggested(out)), "  KOR/1/10/2026   KOR/{n}/{mm}/{yyyy}: corrections, for every client\n")
	assert.Equal(t, "8/10/2026", newDraft(t, `--client uab --number 8/10/2026`))
	next := aga(t, `invoice numbering`)
	assert.Contains(t, next, "  9/10/2026       {n}/{mm}/{yyyy}: uab\n")
	assert.Contains(t, next, "  after 8/10/2026\n")
	assert.Equal(t, "9/10/2026", newDraft(t, `--client uab --again`), "it counts on from the first draft")

	out = aga(t, `invoice client add --id other --name Other --from `+earlier("OTH-2026-3"))
	command := suggested(out)
	assert.Contains(t, command, "invoice client set other")
	assert.Contains(t, aga(t, command), "  OTH-2026-1   OTH-{yyyy}-{n}: other\n")
	assert.Equal(t, "OTH-2026-1", newDraft(t, `--client other --again`))
}
