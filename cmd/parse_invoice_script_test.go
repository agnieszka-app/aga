package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// the inFakt parser refuses a line with a Polish VAT rate, pointing to the
// XML route; pypdf is stubbed, as parse_items reads text only
func TestParseInFaktScript_PolishInvoice(t *testing.T) {
	py := python(t)
	stub := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(stub, "pypdf.py"), []byte("PdfReader = None\n"), 0o600))
	script, err := filepath.Abs(filepath.Join("..", "scripts", "parse-infakt-invoice.py"))
	require.NoError(t, err)
	code := `import importlib.util, sys
sys.path.insert(0, sys.argv[1])
spec = importlib.util.spec_from_file_location("parser", sys.argv[2])
parser = importlib.util.module_from_spec(spec)
spec.loader.exec_module(parser)
text = "\n".join([
    "No. Name Qty Unit Net price Net value VAT rate VAT Gross",
    "1 Usługi programistyczne",
    "1 1 000,00 1 000,00 23% 230,00 1 230,00",
    "Total: 1 000,00 230,00 1 230,00",
])
parser.parse_items(text, "usł.")
`
	out, err := exec.Command(py[0], append(py[1:], "-I", "-B", "-c", code, stub, script)...).CombinedOutput()
	require.Error(t, err, string(out))
	assert.Contains(t, string(out), "has vat rate 23%: this script reads invoices to EU businesses")
	assert.Contains(t, string(out), "a Polish invoice in KSeF is booked from its XML (aga invoice fetch, aga invoice book)")
}

// both PDF parsers read invoices to EU businesses in EUR only: another
// currency, or a buyer outside the EU (np I), points to the XML route
func TestParseScripts_EUROrNPIIOnly(t *testing.T) {
	py := python(t)
	stub := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(stub, "pypdf.py"), []byte("PdfReader = None\n"), 0o600))
	for _, name := range []string{"parse-invoice.py", "parse-infakt-invoice.py"} {
		script, err := filepath.Abs(filepath.Join("..", "scripts", name))
		require.NoError(t, err)
		for args, want := range map[string]string{
			`"USD", "LT"`: "the invoice is in USD: this script reads invoices to EU businesses in EUR",
			`"EUR", "US"`: "the buyer's country is US: this script reads invoices to EU businesses (np II), not np I",
			`"EUR", "GR"`: "the buyer's country is GR",
		} {
			code := `import importlib.util, sys
sys.path.insert(0, sys.argv[1])
spec = importlib.util.spec_from_file_location("parser", sys.argv[2])
parser = importlib.util.module_from_spec(spec)
spec.loader.exec_module(parser)
parser.check_np_ii(` + args + `)
`
			out, err := exec.Command(py[0], append(py[1:], "-I", "-B", "-c", code, stub, script)...).CombinedOutput()
			require.Error(t, err, name+" "+args)
			assert.Contains(t, string(out), want, name)
			assert.Contains(t, string(out), "aga invoice fetch, aga invoice book", name)
		}
		code := `import importlib.util, sys
sys.path.insert(0, sys.argv[1])
spec = importlib.util.spec_from_file_location("parser", sys.argv[2])
parser = importlib.util.module_from_spec(spec)
spec.loader.exec_module(parser)
parser.check_np_ii("EUR", "LT")
`
		out, err := exec.Command(py[0], append(py[1:], "-I", "-B", "-c", code, stub, script)...).CombinedOutput()
		assert.NoError(t, err, name+": "+string(out))
	}
}
