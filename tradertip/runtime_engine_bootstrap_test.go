package main

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"testing"
	"time"

	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/risk"
	"tradertip/internal/tune"
)

func TestRuntimeBootstrapHoldUsesOwnedJournalBeforeRestore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engine_state.json")
	fee := 1.0
	original := recoveryEngine(t, path, &fakeBroker{reportedCommission: &fee}, nil)
	original.RestoreState()
	if err := original.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 100}, nil); err != nil {
		t.Fatal(err)
	}
	p, err := tune.NewLiveProvider(t.TempDir(), tune.ModeOff, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	p.Report(time.Now(), 0, 0)
	riskConfig := risk.DefaultConfig()
	riskConfig.TradeOnGap = true
	b := &restoreReductionBroker{}
	r := newRuntimeEngine(path, EngineConfig{}, b, broker.NewJournal(""), risk.New(riskConfig), execution.CostModel{}, false)
	r.SetParamProvider(p)
	if r.accountingOriginal == nil || r.accountingOriginal.path != path+".holds.jsonl" || !r.accountingOriginal.reference().Durable || r.accountingOriginal.failed {
		t.Fatal("startup hold is not bound to durable account source")
	}
	r.RestoreState()
	r.prevPrice["A"] = 100
	if r.checkAccountingOrder(Action{Ticker: "B", IsBuy: true, Shares: 1, Price: 100}) == nil {
		t.Fatal("provider hold lost")
	}
	if err := r.ReducePosition(context.Background(), "A", 4, "long"); err != nil || b.sells != 1 || r.ledger["A"].qty != 6 {
		t.Fatal("known reduction blocked by startup source rebinding", err)
	}
}

func TestRuntimeBootstrapLateJournalRebindRemainsUnknown(t *testing.T) {
	r := newExecutionTestEngine(EngineConfig{}, &fakeBroker{}, broker.NewJournal(""), nil, execution.CostModel{}, false)
	r.HoldNewEntries("synthetic pre-path hold")
	r.SetStatePath(filepath.Join(t.TempDir(), "engine_state.json"))
	r.RestoreState()
	r.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
	if r.checkAccountingOrder(Action{Ticker: "A", Shares: 4, Price: 100}) == nil || !r.uncertainTickers["*"] {
		t.Fatal("late source replacement was weakened into reduction permission")
	}
}

func TestRuntimeBootstrapBothMainBranchesBindAccount(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	bound, unbound, late := 0, 0, 0
	ast.Inspect(file, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if name, ok := call.Fun.(*ast.Ident); ok {
			if name.Name == "NewEngine" {
				unbound++
			}
			if name.Name == "newRuntimeEngine" {
				bound++
				arg, ok := call.Args[0].(*ast.Ident)
				if !ok || arg.Name != "statePath" {
					t.Error("runtime branch lacks selected account binding")
				}
			}
		}
		if name, ok := call.Fun.(*ast.SelectorExpr); ok && name.Sel.Name == "SetStatePath" {
			if receiver, ok := name.X.(*ast.Ident); ok && receiver.Name == "eng" {
				late++
			}
		}
		return true
	})
	if bound != 2 || unbound != 0 || late != 0 {
		t.Fatal("trading startup bypasses owned-account bootstrap", bound, unbound, late)
	}
}
