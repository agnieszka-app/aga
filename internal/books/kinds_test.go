package books

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// kindConsts returns the constants of kinds.go by name, with their text
func kindConsts(t *testing.T) map[string]string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "kinds.go", nil, 0)
	require.NoError(t, err)
	consts := map[string]string{}
	for _, d := range file.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.CONST {
			continue
		}
		for _, s := range g.Specs {
			vs := s.(*ast.ValueSpec)
			for i, name := range vs.Names {
				lit, ok := vs.Values[i].(*ast.BasicLit)
				require.True(t, ok, "%s is not a string literal", name.Name)
				text, err := strconv.Unquote(lit.Value)
				require.NoError(t, err)
				consts[name.Name] = text
			}
		}
	}
	require.NotEmpty(t, consts)
	return consts
}

// every kind is a constant in kinds.go, with its own text, and says whether
// it touches JPK_V7M
func TestKinds_EveryKindIsClassified(t *testing.T) {
	consts := kindConsts(t)
	byText := map[string]string{}
	for name, text := range consts {
		assert.True(t, strings.HasPrefix(name, "Kind"), "%s in kinds.go is not a kind", name)
		_, ok := touchesJPKV7M[text]
		assert.True(t, ok, "%s is not in touchesJPKV7M", name)
		if other, dup := byText[text]; dup {
			t.Errorf("%s and %s are both %q", name, other, text)
		}
		byText[text] = name
	}
	assert.Len(t, touchesJPKV7M, len(consts), "touchesJPKV7M has a key that is not a kind constant")
	for name, text := range consts {
		_, ok := touchesVATUE[text]
		assert.True(t, ok, "%s is not in touchesVATUE", name)
	}
	assert.Len(t, touchesVATUE, len(consts), "touchesVATUE has a key that is not a kind constant")
	for name, text := range consts {
		_, ok := touchesZUSDRA[text]
		assert.True(t, ok, "%s is not in touchesZUSDRA", name)
	}
	assert.Len(t, touchesZUSDRA, len(consts), "touchesZUSDRA has a key that is not a kind constant")
	for name, text := range consts {
		_, ok := touchesVAT9M[text]
		assert.True(t, ok, "%s is not in touchesVAT9M", name)
	}
	assert.Len(t, touchesVAT9M, len(consts), "touchesVAT9M has a key that is not a kind constant")
	for kind := range vat9MFromTheirMonth {
		assert.True(t, touchesVAT9M[kind], "%s blocks from its month, so it touches VAT-9M", kind)
	}
}

// a kind is never written out: a function that raises a problem takes a
// constant (or forwards its own kind parameter), and no kind's text appears
// outside kinds.go but in struct tags and in constants of something else
// (StatusBeforeStart)
func TestKinds_NoKindWrittenOut(t *testing.T) {
	texts := map[string]bool{}
	for _, text := range kindConsts(t) {
		texts[text] = true
	}
	names, err := filepath.Glob("*.go")
	require.NoError(t, err)

	fset := token.NewFileSet()
	files := map[string]*ast.File{}
	// constructors: functions and function literals whose first parameter is
	// named kind
	ctors := map[string]bool{}
	firstIsKind := func(ft *ast.FuncType) bool {
		return ft.Params != nil && len(ft.Params.List) > 0 && len(ft.Params.List[0].Names) > 0 && ft.Params.List[0].Names[0].Name == "kind"
	}
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") || name == "kinds.go" {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		require.NoError(t, err)
		files[name] = f
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.FuncDecl:
				if firstIsKind(x.Type) {
					ctors[x.Name.Name] = true
				}
			case *ast.AssignStmt:
				for i, rhs := range x.Rhs {
					if fl, ok := rhs.(*ast.FuncLit); ok && firstIsKind(fl.Type) && i < len(x.Lhs) {
						if id, ok := x.Lhs[i].(*ast.Ident); ok {
							ctors[id.Name] = true
						}
					}
				}
			}
			return true
		})
	}
	require.True(t, ctors["newProblem"] && ctors["problem"] && ctors["add"], "the constructors are found: %v", ctors)

	for name, f := range files {
		skip := map[*ast.BasicLit]bool{}
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.Field:
				if x.Tag != nil {
					skip[x.Tag] = true
				}
			case *ast.GenDecl:
				if x.Tok == token.CONST {
					for _, s := range x.Specs {
						for _, v := range s.(*ast.ValueSpec).Values {
							if lit, ok := v.(*ast.BasicLit); ok {
								skip[lit] = true
							}
						}
					}
				}
			}
			return true
		})
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.CallExpr:
				callee := ""
				switch fn := x.Fun.(type) {
				case *ast.Ident:
					callee = fn.Name
				case *ast.SelectorExpr:
					callee = fn.Sel.Name
				}
				if ctors[callee] && len(x.Args) > 0 {
					if lit, ok := x.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
						t.Errorf("%s: %s(%s, ...) writes its kind out; add a constant to kinds.go", fset.Position(lit.Pos()), callee, lit.Value)
					}
				}
			case *ast.BasicLit:
				if x.Kind != token.STRING || skip[x] {
					return true
				}
				if text, err := strconv.Unquote(x.Value); err == nil && texts[text] {
					t.Errorf("%s: %s is a kind; use its constant from kinds.go", fset.Position(x.Pos()), x.Value)
				}
			}
			return true
		})
		_ = name
	}
}

func TestJPKV7MBlockers_ZUSDoesNotBlock(t *testing.T) {
	may := NewMonth(2026, time.May)
	in := newBusinessInputs(t, ZUSStatus{Schema: SchemaZUSStatus, From: may, Type: ZUSPreferential, BusinessStart: ptrDate("2026-05-01")})
	in.ZUS = []ZUSPayment{{Schema: SchemaZUSPayment, Date: mustDate("2026-06-10"), ForMonth: may, Social: NewMoney(dec("420.86")), Health: NewMoney(dec("432.54"))}}
	l := Replay(in, nil, nil)

	var kinds []string
	for _, p := range l.Export(may).Problems {
		kinds = append(kinds, p.Kind)
	}
	require.Contains(t, kinds, KindZUSUnderpaid)
	_, err := l.Close(may)
	require.Error(t, err, "close still refuses the underpaid DRA")
	assert.Empty(t, l.JPKV7MBlockers(may), "but the JPK_V7M can be filed on time")
	assert.False(t, touchesJPKV7M[KindMissingParams], "ZUS and health parameters are not VAT")
}

func TestJPKV7MBlockers_SaleWithoutItsKSeFNumber(t *testing.T) {
	in := closableInputs(t)
	in.KSeF = nil
	addSale(t, &in, "FV/2026/10/001", "2026-10-31", "1000", "2026-11-04")
	in.Sales[1].Invoice.IssueDate = mustDate("2026-11-04")
	in.Sales[0].Invoice.IssueDate = mustDate("2026-11-05") // September work invoiced after KSeF began
	in.KSeF = []KSeFNumber{{Invoice: "FV/2026/10/001", KSeFNumber: "K-10", RecordedOn: mustDate("2026-11-04")}}
	in.FX = append(in.FX, rates("2026-10-15", "2026-10-31"))
	l := Replay(in, nil, nil)

	assert.Equal(t, []string{"invoice FV/2026/09/001 has no KSeF number; invoices issued from 2026-11-04 on need one (aga books set-ksef)"},
		l.JPKV7MBlockers(september))
}

// month m's P_39 is the previous P_62: a JPK_V7M problem of an earlier open
// month blocks m, not the months before it
func TestJPKV7MBlockers_EarlierOpenMonth(t *testing.T) {
	in := chainInputs(t)
	in.VATRefunds = []VATRefund{refund(october, "100", 60)}
	l := Replay(in, nil, nil)
	require.Equal(t, []string{"2026-09", "2026-10", "2026-11"}, monthStrings(l.Open))

	assert.Empty(t, l.JPKV7MBlockers(september))
	want := "VAT refund 2026-10: recorded with a term of 60 days, but 2026-10 has 40 or 180 days; record it again: aga books vat-refund 2026-10 --amount 100 --days 40 --reason ..."
	assert.Equal(t, []string{want}, l.JPKV7MBlockers(october))
	assert.Equal(t, []string{want}, l.JPKV7MBlockers(november))
}

// the change behind a closed month asks for its korekta, so it does not block
// writing that korekta; it blocks the months after it
func TestJPKV7MBlockers_KorektaOfTheChangedMonth(t *testing.T) {
	in := closableAccrual(t)
	in.VATRefunds = []VATRefund{refund(september, "50", 40)}
	sep := closeMonth(t, Replay(in, nil, nil), september, "c1")

	in.VATRefunds = []VATRefund{refund(september, "40", 40)}
	l := Replay(in, nil, ClosedFrom([]PeriodExport{sep}))
	found := problemsOfKind(l, KindClosedVATChanged)
	require.Len(t, found, 1)
	assert.Equal(t, "2026-09", found[0].KorektaOf)
	assert.Empty(t, found[0].Period, "it blocks closing every month")

	assert.Empty(t, l.JPKV7MBlockers(september))
	blockers := l.JPKV7MBlockers(october)
	require.Len(t, blockers, 1)
	assert.Contains(t, blockers[0], "VAT carried into 2026-09")
}
