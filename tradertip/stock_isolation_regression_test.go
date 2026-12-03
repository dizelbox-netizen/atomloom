package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

func TestStockIsolationNoInventedSourceLot(t *testing.T) {
	file, e := parser.ParseFile(token.NewFileSet(), "tune_stock_tune.go", nil, 0)
	if e != nil {
		t.Fatal(e)
	}
	ast.Inspect(file, func(n ast.Node) bool {
		kv, ok := n.(*ast.KeyValueExpr)
		if !ok {
			return true
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok || key.Name != "Lot" {
			return true
		}
		if value, ok := kv.Value.(*ast.BasicLit); ok && value.Value == "1" {
			t.Error("stock research invents source lot=1")
		}
		return true
	})
}
