package cmd

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSubjectKind(t *testing.T) {
	tests := []struct {
		subject string
		want    revertKind
		word    string
	}{
		{"books: init", kindStop, "init"},
		{"books: replay", kindUndoable, "replay"},
		{"books: params 2026", kindUndoable, "params"},
		{"books: params 2026 (replaced)", kindUndoable, "params"},
		{"books: import FV/2026/09/001", kindUndoable, "import"},
		{"books: import FV/2026/09/01 replacing FV/2026/09/001", kindUndoable, "import"},
		{"books: import-purchase acme--INV-1 replacing acme--INV-01", kindUndoable, "import-purchase"},
		{"books: pay FV/2026/10/001 5000.00 EUR on 2026-11-14", kindUndoable, "pay"},
		{"books: pay purchase cloud--INV-1 20.00 USD on 2026-09-25", kindUndoable, "pay"},
		{"books: set-rate FV/1 item 2 8.5%", kindUndoable, "set-rate"},
		{"books: set-fx FV/2026/09/001 payment 2026-10-05: none", kindUndoable, "set-fx"},
		{"books: set-ksef FV/2026/09/001 K-1", kindUndoable, "set-ksef"},
		{"books: set-entered FV/2026/09/003 2026-10-09", kindUndoable, "set-entered"},
		{"books: set-pit FV/1 cash", kindUndoable, "set-pit"},
		{"books: fx-fetch EUR 2026-10-30", kindUndoable, "fx-fetch"},
		{"books: fx-fetch: store exchange differences", kindUndoable, "fx-fetch"},
		{"books: zus-paid 2026-11-18 for 2026-10", kindUndoable, "zus-paid"},
		{"books: zus-paid 2026-11-20 for 2026-11 (credit)", kindUndoable, "zus-paid"},
		{"books: zus-status small-plus from 2027-01", kindUndoable, "zus-status"},
		{"books: vat-status active from 2027-11-30 (limit)", kindUndoable, "vat-status"},
		{"books: zus-holiday 2026-12 applied", kindUndoable, "zus-holiday"},
		{"books: zus-holiday 2026-12 granted", kindUndoable, "zus-holiday"},
		{"books: zus-holiday 2026-12 cancelled", kindUndoable, "zus-holiday"},
		{"books: pit-method 2026 cash issue_year", kindUndoable, "pit-method"},
		{"books: health-mode 2026 previous_year", kindUndoable, "health-mode"},
		{"books: vat-refund 2026-10 1000 PLN 180 days", kindUndoable, "vat-refund"},
		{"books: adjust FV/2026/08/003 -120.00 on 2026-10-15", kindUndoable, "adjust"},
		{"books: correct FV/2026/09/001 in 2026-09 (original)", kindUndoable, "correct"},
		{"books: jpk-v7m 2026-09 v1", kindUndoable, "jpk-v7m"},
		{"books: vat-ue 2026-08 v1 removed", kindUndoable, "vat-ue"},
		{"books: zus-dra 2026-09 v2", kindUndoable, "zus-dra"},
		{"books: vat-ue 2026-09 v1 filed", kindStop, "vat-ue"},
		{"books: jpk-v7m 2026-09 v1 filed", kindStop, "jpk-v7m"},
		{"books: jpk-ewp 2026 v1", kindStop, "jpk-ewp"},
		{"books: close 2026-09", kindStop, "close"},
		{"books: amend 2026-09 (v2)", kindStop, "amend"},
		{"books: revert 11fb324 and 2 later changes", kindUndoable, "revert"},
		{"books: something-new 2027", kindStop, "something-new"},
		{"invoice: setup", kindUndoable, "setup"},
		{"invoice: client acme", kindUndoable, "client"},
		{"invoice: profile", kindUndoable, "profile"},
		{"invoice: draft FV/2026/10/001", kindUndoable, "draft"},
		{"invoice: replace FV/2026/10/001", kindUndoable, "replace"},
		{"invoice: delete FV/2026/10/001", kindUndoable, "delete"},
		{"invoice: fetch 2 invoices", kindUndoable, "fetch"},
		{"invoice: fetch 1 invoice", kindUndoable, "fetch"},
		{"invoice: book przestrzen--PB-0311-2026", kindUndoable, "book"},
		{"invoice: book 001/092026/1 (KSeF 5555555555-20260930-0A-01)", kindUndoable, "book"},
		{"invoice: skip sklep--SR-2026-11-0457", kindUndoable, "skip"},
		{"invoice: unskip sklep--SR-2026-11-0457", kindUndoable, "unskip"},
		{"invoice: correct FV/2026/10/001 (draft KOR/2026/11/001)", kindUndoable, "correct"},
		{"invoice: issue FV/2026/10/001 (KSeF 5555555555-20261031-000000000007-07)", kindKept, "issue"},
		{"invoice: issue FV/2026/10/001 (KSeF 5555555555-20261031-000000000007-07), not booked", kindKept, "issue"},
		{"invoice: issue FV/2026/10/001: unresolved in KSeF", kindKept, "issue"},
		{"invoice: issue KOR/2026/11/001 (KSeF 5555555555-20261120-000000000009-09)", kindKept, "issue"},
		{"config: language pl", kindUndoable, "language"},
		{"config: ksef test", kindKept, "ksef"},
		{"Merge branch 'laptop'", kindOutside, ""},
		{"fix the settings by hand", kindOutside, ""},
		{"books:no space", kindOutside, ""},
	}
	for _, tt := range tests {
		t.Run(tt.subject, func(t *testing.T) {
			kind, _, word := subjectKind(tt.subject)
			assert.Equal(t, tt.want, kind)
			assert.Equal(t, tt.word, word)
		})
	}
}

// TestSubjectKind_EverySubjectInCmd reads the subjects aga's commands build
// and checks every command word is in the table, so a new command fails here
// before it can end a revert's list as unknown
func TestSubjectKind_EverySubjectInCmd(t *testing.T) {
	words := commitSubjectWords(t)
	require.NotEmpty(t, words)
	for word, where := range words {
		known := false
		for _, table := range revertWords {
			if _, ok := table[word]; ok {
				known = true
			}
		}
		assert.True(t, known, "%s builds a commit subject with %q, which revertWords does not know", where, word)
	}
	for _, want := range []string{"pay", "issue", "replace", "unskip", "fx-fetch", "jpk-ewp", "close", "language", "ksef"} {
		assert.Contains(t, words, want, "the scan should find %q", want)
	}
}

// commitSubjectWords collects the command word of every subject literal in
// cmd/: booksChange subjects, subject variables, every commitf format and the
// arguments of commitBooks and commitConfig
func commitSubjectWords(t *testing.T) map[string]string {
	t.Helper()
	fset := token.NewFileSet()
	entries, err := os.ReadDir(".")
	require.NoError(t, err)
	words := map[string]string{}
	add := func(e ast.Expr) {
		lit := leadingLiteral(e)
		if lit == "" {
			return
		}
		for _, p := range []string{booksPrefix, invoicePrefix, configPrefix} {
			lit = strings.TrimPrefix(lit, p)
		}
		word := commandWord(lit)
		if word == "" || strings.HasPrefix(word, "%") {
			return // "%s %s v%d filed": the filed rule places it
		}
		words[word] = fset.Position(e.Pos()).String()
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		require.NoError(t, err)
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.KeyValueExpr:
				if key, ok := n.Key.(*ast.Ident); ok && key.Name == "subject" {
					add(n.Value)
				}
			case *ast.AssignStmt:
				for i, lhs := range n.Lhs {
					if id, ok := lhs.(*ast.Ident); ok && id.Name == "subject" && i < len(n.Rhs) {
						add(n.Rhs[i])
					}
				}
			case *ast.CallExpr:
				fn, ok := n.Fun.(*ast.Ident)
				if !ok {
					return true
				}
				switch {
				case fn.Name == "commitf":
					// commitf only ever builds commit subjects
					add(n)
				case fn.Name == "commitBooks" && len(n.Args) > 3:
					add(n.Args[3])
				case fn.Name == "commitConfig" && len(n.Args) > 3:
					add(n.Args[3])
				}
			}
			return true
		})
	}
	return words
}

// leadingLiteral is the string literal an expression starts with: the
// literal itself, the left end of a concatenation, or a commitf format
func leadingLiteral(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.BasicLit:
		if e.Kind == token.STRING {
			s, err := strconv.Unquote(e.Value)
			if err == nil {
				return s
			}
		}
	case *ast.BinaryExpr:
		return leadingLiteral(e.X)
	case *ast.CallExpr:
		if fn, ok := e.Fun.(*ast.Ident); ok && fn.Name == "commitf" && len(e.Args) > 0 {
			return leadingLiteral(e.Args[0])
		}
	}
	return ""
}
