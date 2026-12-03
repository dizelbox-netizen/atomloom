package main

import (
	"bytes"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
	"time"

	"tradertip/internal/backtest"
	"tradertip/internal/execution"
	"tradertip/internal/moex"
)

func TestOvernightDailyFlagPreflight(t *testing.T) {
	for _, interval := range []int{0, 1, 5, 60, 1440} {
		if err := validateOvernightDiagnosticFlags(false, interval); err != nil {
			t.Fatal("normal launch blocked", err)
		}
		err := validateOvernightDiagnosticFlags(true, interval)
		if (err == nil) != (interval == 1440) {
			t.Fatal("daily diagnostic accepted wrong clock", interval)
		}
	}
}

func TestOvernightDailyPreflightBeforeConfiguration(t *testing.T) {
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
		case "validateOvernightDiagnosticFlags":
			boundary = call.Pos()
		case "applyStartupRiskConfig":
			configuration = call.Pos()
		}
		return true
	})
	if !boundary.IsValid() || !configuration.IsValid() || boundary >= configuration {
		t.Fatal("daily clock guard can read owner configuration first")
	}
}

func overnightReportFixture() []backtest.BasketStock {
	s := backtest.BasketStock{Ticker: "A", Lot: 1, IntervalMinutes: 1440}
	for i := 0; i < 6; i++ {
		s.Candles = append(s.Candles, moex.Candle{Begin: time.Date(2026, 1, 11+i, 7, 0, 0, 0, time.UTC), Open: 100, High: 100, Low: 100, Close: 100})
	}
	return []backtest.BasketStock{s}
}

func TestOvernightReportKeepsCostsAndValidationLabelsExplicit(t *testing.T) {
	var out bytes.Buffer
	if err := writeOvernightDiagnostic(&out, overnightReportFixture(), 10000, execution.CostModel{CommissionPct: .01}); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, expected := range []string{"DIAGNOSTIC_NOT_VALIDATED", "net DD", "net Sharpe", "close→close", "независимая OOS-проверка не проводилась", "без выбора лучшего дня"} {
		if !strings.Contains(text, expected) {
			t.Fatal("report lost material scope", expected)
		}
	}
	if strings.Contains(text, "B&H") || strings.Contains(text, "OOS-раскол") || strings.Contains(text, "best день") {
		t.Fatal("descriptive report claims independent strategy evidence")
	}
	var invalid bytes.Buffer
	if err := writeOvernightDiagnostic(&invalid, nil, 10000, execution.CostModel{}); err == nil || invalid.Len() != 0 {
		t.Fatal("invalid inputs printed a successful summary")
	}
}

var overnightWriterError = errors.New("diagnostic writer unavailable")

type overnightFailedWriter struct{}

func (overnightFailedWriter) Write([]byte) (int, error) { return 0, overnightWriterError }

func TestOvernightReportPropagatesOutputFailure(t *testing.T) {
	if err := writeOvernightDiagnostic(overnightFailedWriter{}, overnightReportFixture(), 10000, execution.CostModel{}); !errors.Is(err, overnightWriterError) {
		t.Fatal("output failure hidden", err)
	}
}
