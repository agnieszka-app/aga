package i18n

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// keyArg is the index of the key argument of each i18n function
var keyArg = map[string]int{"T": 0, "Sprintf": 0, "Fprintf": 1, "Errorf": 0, "N": 0, "M": 0, "NewError": 0, "Wrap": 1}

// keyHelpers are package-local functions that take a catalog key, with the
// index of the key argument
var keyHelpers = map[string]int{"validationError": 1, "explain": 0, "differ": 0}

// convertedDirs are the packages whose output is fully translated; the
// reverse check fails on untranslated literals there. Paths are relative to
// the module root.
var convertedDirs = []string{"cmd", "internal/books", "internal/books/repo", "internal/books/nbp", "internal/nip", "internal/cli", "internal/types", "internal/ksef", "internal/fa3", "internal/invoices", "internal/xsd", "internal/jpkewp", "internal/jpkv7m", "internal/vatue", "internal/vat9m", "internal/kedu", "internal/zusid", "internal/credentials", "internal/i18n", "internal/whitelist", "."}

// printers are calls whose literal string argument is user output, by
// package identifier and function, with the index of that argument
var printers = map[string]map[string]int{
	"fmt":    {"Fprintf": 1, "Fprintln": 1, "Fprint": 1, "Printf": 0, "Println": 0, "Print": 0, "Sprintf": 0, "Errorf": 0},
	"errors": {"New": 0},
	"cli": {"PrintSuccess": 0, "FprintSuccess": 1, "PrintError": 0, "FprintError": 1,
		"PrintWarning": 0, "FprintWarning": 1, "PrintInfo": 0, "FprintInfo": 1},
}

// dataLiterals are literals with letters that are data, not text, and may
// be printed untranslated
var dataLiterals = map[string]bool{
	// internal document numbers of exchange differences
	"DW/RK/P/%s/%d": true,
	// a quarter's label, as months are YYYY-MM in every language
	"%04d-Q%d": true,
	// file and tag names
	"%s.v%d.json": true, "%s/register/%d.csv": true, "%s/periods/%s.json": true, "%s/%d/JPK_EWP_%d": true, "%s/%d/JPK_V7M_%s": true, "%s/%d/%s_%s": true, "%s/%d/ZUS_DRA_%s": true, "%s/%d/VAT-9M_%s": true, "%s, %s as declared": true, "v%d": true, "snapshot v%d": true, ".v%d": true,
	// a JPK_V7M declaration field and its amount
	"P_%d %s": true,
	// paths of the MF white-list API
	"/api/search/nip/%s?date=%s": true, "/api/check/nip/%s/bank-account/%s?date=%s": true,
	// mock KSeF reference and the credential file name
	"9876543210-%s-ABCD1234-EF": true, "%s.cred": true,
	// the program name and version
	"aga %s\n": true,
	// errors about the language itself are reported before a language is set
	"unsupported language %q: use en or pl": true, "--lang: %w": true, "AGA_LANG: %w": true, "AGA_TODAY: %w": true,
	"ignoring language in the books config: %v": true, "ignoring the language in the books: %v": true,
	// NBP API URL
	"%s/api/exchangerates/rates/A/%s/%s/%s/?format=json": true,
	// register notes, written to the register CSV
	"korekta %s z %s": true, "korekta %s": true, "różnice kursowe %s (wpłata %s)": true, "wpłata %s": true, "upływ 2 lat od wystawienia %s": true,
}

// dataPrefixes mark literals that are data by their start, such as paths of
// input files
var dataPrefixes = []string{
	"Warning: ",  // warnings on stderr before or outside the language stay English
	"inputs/",    // input file paths
	"documents/", // KSeF document paths
	"invoices/",  // invoice record paths
	"period/",    // git tags
	"aga ",       // example commands
	"FV/",        // example invoice numbers
	"{",          // example input files
	"`aga",       // example commands
	"  aga ",     // example commands
	"%s/online/", // KSeF API paths
}

func isData(s string) bool {
	if dataLiterals[s] {
		return true
	}
	for _, p := range dataPrefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// dynamicKeys are catalog keys built at run time, so no literal uses them
var dynamicKeys = map[string]bool{
	// positional argument names in aga next, from a map
	"<file>": true, "<YYYY-MM>": true, "<YYYY>": true, "<number>": true, "<number|id>": true,
	// the usage of every command's help flag, made by localizeHelp
	"help for %s": true,
	// cobra's own help and completion commands, translated by localizeHelp
	"Help about any command": true,
	"Help provides help for any command in the application.\nSimply type aga help [path to command] for full details.":                                   true,
	"Generate the autocompletion script for the specified shell":                                                                                         true,
	"Generate the autocompletion script for aga for the specified shell.\nSee each sub-command's help for details on how to use the generated script.\n": true,
	"Generate the autocompletion script for bash":                                                                                                        true,
	"Generate the autocompletion script for zsh":                                                                                                         true,
	"Generate the autocompletion script for fish":                                                                                                        true,
	"Generate the autocompletion script for powershell":                                                                                                  true,
	"disable completion descriptions":                                                                                                                    true,
	// period status, looked up by value in WriteSummary
	"open": true, "closed": true,
}

// scanResult is what a scan of Go sources finds
type scanResult struct {
	// keys maps each literal key to the i18n functions that use it
	keys map[string]map[string]bool
	// untranslated lists literal output in converted packages, as file:line text
	untranslated []string
}

func scanDir(t *testing.T, root string, converted []string) scanResult {
	t.Helper()
	res := scanResult{keys: map[string]map[string]bool{}}
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != root && (d.Name() == "testdata" || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		isConverted := false
		for _, dir := range converted {
			if filepath.Dir(rel) == dir || rel == dir {
				isConverted = true
			}
		}
		use := func(s string) {
			if res.keys[s] == nil {
				res.keys[s] = map[string]bool{}
			}
			res.keys[s]["T"] = true
		}
		ast.Inspect(f, func(n ast.Node) bool {
			// help texts: Short and Long of cobra commands, translated by
			// localizeHelp
			if kv, ok := n.(*ast.KeyValueExpr); ok {
				if key, ok := kv.Key.(*ast.Ident); ok && (key.Name == "Short" || key.Name == "Long") {
					if s, ok := stringLit(kv.Value); ok && s != "" {
						use(s)
					}
				}
				return true
			}
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			// flag usages: the last argument of cmd.Flags().XxxVar(...)
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
				if inner, ok := sel.X.(*ast.CallExpr); ok {
					if isel, ok := inner.Fun.(*ast.SelectorExpr); ok && (isel.Sel.Name == "Flags" || isel.Sel.Name == "PersistentFlags") && len(call.Args) > 1 {
						if s, ok := stringLit(call.Args[len(call.Args)-1]); ok && hasLetters(s) {
							use(s)
						}
					}
				}
			}
			if id, ok := call.Fun.(*ast.Ident); ok {
				if i, ok := keyHelpers[id.Name]; ok && i < len(call.Args) {
					if s, ok := stringLit(call.Args[i]); ok {
						if res.keys[s] == nil {
							res.keys[s] = map[string]bool{}
						}
						res.keys[s]["M"] = true
					}
				}
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			pkg, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			if pkg.Name == "i18n" {
				if i, ok := keyArg[sel.Sel.Name]; ok && i < len(call.Args) {
					if s, ok := stringLit(call.Args[i]); ok {
						if res.keys[s] == nil {
							res.keys[s] = map[string]bool{}
						}
						res.keys[s][sel.Sel.Name] = true
					}
				}
				return true
			}
			if fns, ok := printers[pkg.Name]; ok && isConverted {
				if i, ok := fns[sel.Sel.Name]; ok && i < len(call.Args) {
					if s, ok := stringLit(call.Args[i]); ok && hasLetters(s) && !isData(s) {
						res.untranslated = append(res.untranslated, fset.Position(call.Pos()).String()+" "+strconv.Quote(s))
					}
				}
			}
			return true
		})
		return nil
	})
	require.NoError(t, err)
	sort.Strings(res.untranslated)
	return res
}

func stringLit(e ast.Expr) (string, bool) {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return "", false
	}
	s, err := strconv.Unquote(lit.Value)
	return s, err == nil
}

var letters = regexp.MustCompile(`\p{L}`)

// hasLetters reports whether a literal has words, once format verbs and
// terminal colour codes are removed
func hasLetters(s string) bool {
	return letters.MatchString(verbPattern.ReplaceAllString(ansiCodes.ReplaceAllString(s, ""), ""))
}

var ansiCodes = regexp.MustCompile(`\x1b\[[0-9;]*m`)

var verbPattern = regexp.MustCompile(`%(\[\d+\])?[-+# 0]*(\d+|\*)?(\.(\d+|\*))?[a-zA-Z%]`)

// verbs lists the verb letters of a format, sorted, ignoring %%
func verbs(format string) []string {
	var out []string
	for _, v := range verbPattern.FindAllString(format, -1) {
		if v != "%%" {
			out = append(out, v[len(v)-1:])
		}
	}
	sort.Strings(out)
	return out
}

// forms returns every translated format of an entry
func forms(entry any) []string {
	switch e := entry.(type) {
	case string:
		return []string{e}
	case Plural:
		var out []string
		for _, f := range []string{e.One, e.Few, e.Many, e.Other} {
			if f != "" {
				out = append(out, f)
			}
		}
		return out
	}
	return nil
}

// formatted reports whether a key is used with a function that formats it
func formatted(fns map[string]bool) bool {
	for fn := range fns {
		if fn != "T" {
			return true
		}
	}
	return false
}

func TestCatalogs(t *testing.T) {
	res := scanDir(t, filepath.Join("..", ".."), convertedDirs)

	for key, fns := range res.keys {
		if !hasLetters(key) {
			continue // a bare format such as "%s: %v" needs no translation
		}
		assert.Contains(t, pl, key, "%s: no pl translation", strconv.Quote(key))
		if strings.Contains(key, "%w") {
			for fn := range fns {
				assert.Equal(t, "Errorf", fn, "%s: %%w key used with %s", strconv.Quote(key), fn)
			}
		}
	}
	for _, l := range []Lang{PL} {
		for key, entry := range pl {
			if _, used := res.keys[key]; !used && !dynamicKeys[key] {
				t.Errorf("%s catalog: %s is not used", l, strconv.Quote(key))
			}
			if !formatted(res.keys[key]) {
				continue // T only: never formatted, so % is plain text
			}
			for _, f := range forms(entry) {
				assert.Equal(t, verbs(key), verbs(f), "%s %s: translation %s has other verbs", l, strconv.Quote(key), strconv.Quote(f))
			}
		}
	}
	assert.Empty(t, res.untranslated, "untranslated output in converted packages")
}

func TestScanFixture(t *testing.T) {
	res := scanDir(t, filepath.Join("testdata", "scan"), []string{"."})
	var keys []string
	for k := range res.keys {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	assert.Equal(t, []string{"%d file(s)", "hello %s\n", "message %d", "plain text", "save %s: %w"}, keys)
	assert.True(t, res.keys["save %s: %w"]["Errorf"])
	require.Len(t, res.untranslated, 2)
	assert.Contains(t, res.untranslated[0], `"unwrapped text\n"`)
	assert.Contains(t, res.untranslated[1], `"unwrapped error"`)
}

func TestVerbs(t *testing.T) {
	assert.Equal(t, []string{"d", "s"}, verbs("%s has %3d%% of %%"))
	assert.Equal(t, []string{"s", "s"}, verbs("%[2]s po %[1]s"))
	assert.Equal(t, []string{"s", "w"}, verbs("save %s: %w"))
	assert.False(t, hasLetters("%s: %d\n"))
	assert.True(t, hasLetters("Błąd: %s"))
}
