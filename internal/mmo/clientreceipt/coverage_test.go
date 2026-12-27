package clientreceipt

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"testing"
)

// Check the source registry rather than maintaining a second manual list.
// The private client validator is required to reject unsupported commands;
// any newly added plain registry command must get its own typed validation.
// Cadence transport receipts are explicitly not part of this registry.
func TestPlainRegistryReceiptCoverage(t *testing.T) {
	fs := token.NewFileSet()
	reg, e := parser.ParseFile(fs, "../domain/registry.go", nil, 0)
	if e != nil {
		t.Fatal(e)
	}
	val, e := parser.ParseFile(fs, "validate.go", nil, 0)
	if e != nil {
		t.Fatal(e)
	}
	registered := map[string]bool{}
	ast.Inspect(reg, func(n ast.Node) bool {
		v, ok := n.(*ast.ValueSpec)
		if !ok || len(v.Names) != 1 || v.Names[0].Name != "commandRegistry" || len(v.Values) != 1 {
			return true
		}
		lit, ok := v.Values[0].(*ast.CompositeLit)
		if !ok {
			t.Fatal("registry is not a literal")
		}
		for _, el := range lit.Elts {
			kv, ok := el.(*ast.KeyValueExpr)
			if !ok {
				t.Fatal("registry entry lacks key")
			}
			key, ok := kv.Key.(*ast.SelectorExpr)
			if !ok || registered[key.Sel.Name] {
				t.Fatal("invalid/duplicate registry key")
			}
			registered[key.Sel.Name] = true
		}
		return false
	})
	validated := map[string]bool{}
	ast.Inspect(val, func(n ast.Node) bool {
		f, ok := n.(*ast.FuncDecl)
		if !ok || f.Name.Name != "Validate" {
			return true
		}
		ast.Inspect(f.Body, func(n ast.Node) bool {
			sw, ok := n.(*ast.SwitchStmt)
			if !ok {
				return true
			}
			id, ok := sw.Tag.(*ast.Ident)
			if !ok || id.Name != "kind" {
				return true
			}
			for _, stmt := range sw.Body.List {
				cc, ok := stmt.(*ast.CaseClause)
				if !ok {
					t.Fatal("invalid validator switch clause")
				}
				for _, label := range cc.List {
					sel, ok := label.(*ast.SelectorExpr)
					if !ok || validated[sel.Sel.Name] {
						t.Fatal("invalid/duplicate validator kind")
					}
					validated[sel.Sel.Name] = true
				}
			}
			return false
		})
		return false
	})
	if len(registered) != 73 || len(validated) != 73 {
		t.Fatal("unexpected plain command count", len(registered), len(validated))
	}
	for k := range registered {
		if !validated[k] {
			t.Error("missing receipt validator", k)
		}
	}
	for k := range validated {
		if !registered[k] {
			t.Error("validator outside plain registry", k)
		}
	}
}

func TestActualCoreReceiptProjections(t *testing.T) {
	raw, e := os.ReadFile("testdata/core-receipts.json")
	if e != nil {
		t.Fatal(e)
	}
	var rows []extensionFixture
	if e = json.Unmarshal(raw, &rows); e != nil {
		t.Fatal(e)
	}
	kinds := map[string]bool{}
	for _, f := range rows {
		kinds[string(f.Type)] = true
		if _, e = Validate(f.Type, f.Payload, f.Result); e != nil {
			t.Errorf("actual core %s %s result %s rejected: %v", f.Type, f.Payload, f.Result, e)
		}
	}
	if len(kinds) != 22 {
		t.Fatal("core actual receipt coverage", len(kinds))
	}
}
