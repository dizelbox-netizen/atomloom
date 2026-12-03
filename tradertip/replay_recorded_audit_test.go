package main

// Test-binary-only audit entry point: main(), Engine.Cycle and broker creation
// are never called. Explicit paths, no defaults pointing at operational data.
import (
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"testing"

	"tradertip/internal/replay"
)

var recordedAuditDir = flag.String("recorded-audit-dir", "", "isolated legacy stream snapshot directory")
var recordedAuditOut = flag.String("recorded-audit-out", "", "new audit result file (never overwritten)")

func replayFieldCoverage(t *testing.T) map[string]any {
	t.Helper()
	parse := func(path string) *ast.File {
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		return file
	}
	usedCfg, usedQuote, savedCfg, restoredQuote := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	ast.Inspect(parse("engine_decide.go"), func(n ast.Node) bool {
		if s, ok := n.(*ast.SelectorExpr); ok {
			if x, ok := s.X.(*ast.Ident); ok {
				if x.Name == "cfg" {
					usedCfg[s.Sel.Name] = true
				}
				if x.Name == "q" {
					if _, ok := reflect.TypeOf(Quote{}).FieldByName(s.Sel.Name); ok {
						usedQuote[s.Sel.Name] = true
					}
				}
			}
		}
		return true
	})
	for _, decl := range parse("engine_stream.go").Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || (fn.Name.Name != "cfgToF" && fn.Name.Name != "cfgToB" && fn.Name.Name != "cfgToS") {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if kv, ok := n.(*ast.KeyValueExpr); ok {
				if lit, ok := kv.Key.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					name, _ := strconv.Unquote(lit.Value)
					savedCfg[name] = true
				}
			}
			return true
		})
	}
	for _, decl := range parse("replay_stream.go").Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "snapToQuote" {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if kv, ok := n.(*ast.KeyValueExpr); ok {
				if key, ok := kv.Key.(*ast.Ident); ok {
					restoredQuote[key.Name] = true
				}
			}
			return true
		})
	}
	missing := func(used, saved map[string]bool) []string {
		var out []string
		for name := range used {
			if !saved[name] {
				out = append(out, name)
			}
		}
		sort.Strings(out)
		return out
	}
	return map[string]any{"configuration_references": len(usedCfg), "quote_references": len(usedQuote),
		"configuration_missing_from_legacy": missing(usedCfg, savedCfg), "quote_fields_missing_from_restore": missing(usedQuote, restoredQuote),
		"method": "Go AST selector inventory; includes callbacks/helper methods, not a proof of complete transitive dependency coverage"}
}

func TestReplayFieldCoverageFindsKnownMissingInputs(t *testing.T) {
	coverage := replayFieldCoverage(t)
	contains := func(xs []string, key string) bool {
		for _, x := range xs {
			if x == key {
				return true
			}
		}
		return false
	}
	if !contains(coverage["configuration_missing_from_legacy"].([]string), "Cooldown") {
		t.Fatal("missing cooldown not detected")
	}
	if !contains(coverage["configuration_missing_from_legacy"].([]string), "MaxPositions") {
		t.Fatal("missing position limit not detected")
	}
}

func TestReplayRecordedDataAudit(t *testing.T) {
	if *recordedAuditDir == "" && *recordedAuditOut == "" {
		t.Skip("explicit isolated snapshot required")
	}
	if *recordedAuditDir == "" || *recordedAuditOut == "" {
		t.Fatal("both input and output must be explicit")
	}
	days := replay.ListDays(*recordedAuditDir)
	if len(days) == 0 {
		t.Fatal("no snapshot days")
	}
	type dayReport struct {
		Day             string           `json:"day"`
		SHA256          string           `json:"sha256"`
		Cycles          int              `json:"cycles"`
		StrictReadError string           `json:"strict_read_error,omitempty"`
		Comparison      replayComparison `json:"comparison"`
		RecordedActions map[string]int   `json:"recorded_actions"`
	}
	var results []dayReport
	for _, day := range days {
		p := filepath.Join(*recordedAuditDir, day[:4], day[5:7], day+".jsonl.gz")
		bytes, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		row := dayReport{Day: day, SHA256: fmt.Sprintf("%x", sha256.Sum256(bytes)), RecordedActions: map[string]int{}}
		snaps, err := replay.ReadDay(*recordedAuditDir, day)
		if err != nil {
			row.StrictReadError = err.Error()
			results = append(results, row)
			continue // diagnostic inventory retains failure, never claims a partial replay
		}
		row.Cycles = len(snaps)
		for _, snap := range snaps {
			acts, err := evaluateLegacyDecision(snap, "")
			if err != nil {
				row.StrictReadError = err.Error()
				break
			}
			c := compareReplayActions(snap.Ticks, acts)
			row.Comparison.Compared += c.Compared
			row.Comparison.DirectionMatches += c.DirectionMatches
			row.Comparison.ExactMatches += c.ExactMatches
			row.Comparison.QuantityMismatches += c.QuantityMismatches
			row.Comparison.UnknownRecorded += c.UnknownRecorded
			row.Comparison.ExtraActions += c.ExtraActions
			for _, detail := range c.Details {
				if len(row.Comparison.Details) < 8 {
					row.Comparison.Details = append(row.Comparison.Details, detail)
				}
			}
			for _, tick := range snap.Ticks {
				row.RecordedActions[tick.Action]++
			}
		}
		results = append(results, row)
	}
	sources := map[string]string{}
	for _, p := range []string{"engine_decide.go", "engine_stream.go", "replay_stream.go", "replay_integrity.go", "replay_recorded_audit_test.go", "internal/replay/stream.go"} {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		sources[p] = fmt.Sprintf("%x", sha256.Sum256(b))
	}
	report := map[string]any{"status": "DIAGNOSTIC_LEGACY_INCOMPLETE", "validated_oos": false, "broker_created": false,
		"limitations": legacyReplayLimitations(), "field_coverage": replayFieldCoverage(t), "days": results, "code_sha256": sources,
		"lot_assumption": 1, "historical_code_version_known": false}
	content, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(*recordedAuditOut, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Write(append(content, '\n')); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	t.Logf("audited %d day snapshots; no certification", len(results))
}
