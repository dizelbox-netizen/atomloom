package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

func TestBehaviorStartupRegressionBothEnginesUseCheckedSnapshot(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	apply, unchecked := 0, 0
	ast.Inspect(f, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		owner, ok := selector.X.(*ast.Ident)
		if !ok {
			return true
		}
		if owner.Name == "startupBehavior" && selector.Sel.Name == "Apply" {
			apply++
		}
		if owner.Name == "behavior" && selector.Sel.Name == "Load" {
			unchecked++
		}
		return true
	})
	if apply != 2 || unchecked != 0 {
		t.Fatalf("expected checked startup in both engines; apply=%d legacy=%d", apply, unchecked)
	}
}
