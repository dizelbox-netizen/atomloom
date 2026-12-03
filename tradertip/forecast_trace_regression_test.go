package main

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
	"time"
)

func TestForecastConsumedStartupRegistersAfterBufferInitialization(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var initialized, registered token.Pos
	ast.Inspect(file, func(node ast.Node) bool {
		if assign, ok := node.(*ast.AssignStmt); ok && len(assign.Lhs) == 1 && len(assign.Rhs) == 1 {
			name, named := assign.Lhs[0].(*ast.Ident)
			call, called := assign.Rhs[0].(*ast.CallExpr)
			if named && called && name.Name == "fbuf" {
				if fn, ok := call.Fun.(*ast.Ident); ok && fn.Name == "newForecastBuffer" {
					initialized = assign.Pos()
				}
			}
		}
		if call, ok := node.(*ast.CallExpr); ok {
			if selector, ok := call.Fun.(*ast.SelectorExpr); ok && selector.Sel.Name == "SetNativeAIProgSignal" {
				if receiver, ok := selector.X.(*ast.Ident); ok && receiver.Name == "ind" {
					registered = call.Pos()
				}
			}
		}
		return true
	})
	if initialized == 0 || registered == 0 || registered < initialized {
		t.Fatal("forecast provider captures buffer before its initialization")
	}
}

func TestForecastConsumedBothStartupModesAttachBufferToEngine(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var engines, buffers, ai2 int
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if fn, ok := call.Fun.(*ast.Ident); ok && (fn.Name == "NewEngine" || fn.Name == "newRuntimeEngine") {
			engines++
		}
		if fn, ok := call.Fun.(*ast.SelectorExpr); ok && len(call.Args) == 1 {
			receiver, known := fn.X.(*ast.Ident)
			arg, named := call.Args[0].(*ast.Ident)
			if known && named && receiver.Name == "eng" {
				if fn.Sel.Name == "SetForecastBuffer" && arg.Name == "fbuf" {
					buffers++
				}
				if fn.Sel.Name == "SetAI2Store" && arg.Name == "ai2Store" {
					ai2++
				}
			}
		}
		return true
	})
	if engines != 2 || buffers != engines || ai2 != engines {
		t.Fatal("forecast buffer and AI2 store are not attached in both engine startup modes")
	}
}

// Original-parameter identity for explicit historical research observations.
// Current Sandbox admission is tested independently and cannot be backdated.
func TestHistoricalForecastTraceIdentifiesOriginalParameters(t *testing.T) {
	d, day := webForecastAvailabilityFixture(t)
	p, err := d.ai.SnapshotParameters()
	if err != nil {
		t.Fatal(err)
	}
	var trace bufferProviderTrace
	historicalForecastTrace(t, d.ai, nil, "SBER", day.Add(15*time.Hour), &trace)
	raw, err := json.Marshal(trace)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]json.RawMessage
	if json.Unmarshal(raw, &wire) != nil {
		t.Fatal("invalid trace")
	}
	var id string
	json.Unmarshal(wire["parametersID"], &id)
	if id != p.Info().ID {
		t.Fatal("forecast trace does not identify its original parameter set")
	}
}
