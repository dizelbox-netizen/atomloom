package main

import (
	"flag"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"testing"

	"tradertip/internal/backtest"
)

func TestLegacyCrossFlagBoundary(t *testing.T) {
	for _, argument := range []string{"--cs-backtest", "--cs-backtest=false", "--cs-grid", "--cs-oos", "--cs-lookback=20", "--cs-rebalance=5", "--cs-topk=5", "--cs-bottomk=0", "--other"} {
		t.Run(argument, func(t *testing.T) {
			flags := flag.NewFlagSet("isolated", flag.ContinueOnError)
			flags.SetOutput(io.Discard)
			for _, name := range []string{"cs-backtest", "cs-grid", "cs-oos", "other"} {
				flags.Bool(name, false, "")
			}
			for _, name := range []string{"cs-lookback", "cs-rebalance", "cs-topk", "cs-bottomk"} {
				flags.Int(name, 0, "")
			}
			if err := rejectLegacyCrossSectionalFlags(flags); err != nil {
				t.Fatal("unused legacy defaults blocked a normal launch", err)
			}
			if err := flags.Parse([]string{argument}); err != nil {
				t.Fatal(err)
			}
			err := rejectLegacyCrossSectionalFlags(flags)
			if argument == "--other" {
				if err != nil {
					t.Fatal("unrelated option blocked", err)
				}
			} else if err == nil || err.Error() != backtest.LegacyCrossSectionalError {
				t.Fatal("legacy option failed to refuse with migration guidance", err)
			}
		})
	}
}

func TestLegacyCrossStartupCheckPrecedesConfiguration(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var boundary, configuration token.Pos
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		id, ok := call.Fun.(*ast.Ident)
		if !ok {
			return true
		}
		switch id.Name {
		case "rejectLegacyCrossSectionalFlags":
			if boundary.IsValid() {
				t.Fatal("ambiguous legacy startup boundary")
			}
			boundary = call.Pos()
		case "applyStartupRiskConfig":
			configuration = call.Pos()
		}
		return true
	})
	if !boundary.IsValid() || !configuration.IsValid() || boundary >= configuration {
		t.Fatal("legacy request can initialize configuration before refusal")
	}
}
