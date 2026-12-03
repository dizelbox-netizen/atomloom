package proactive

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func draftFixtureReport() *BranchMinReport {
	return &BranchMinReport{BuiltAt: "2026-11-12T10:00:00Z", Days: 30, Rules: []BranchRule{{Name: "S2_scale_out", State: "S2", Action: "exit_partial", Param: "scale_pct=0.5", Horizon: 60, Verdict: "ПРОШЕЛ ГЕЙТ synthetic fixture"}}}
}

func TestProactiveConfigRegressionDraftCannotReplaceActiveSettings(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tune/proactive.json")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	before := []byte(`{"soft_size_mul":0.125,"max_trades_per_day":2,"forbidden":[{"From":0,"To":20,"Reason":"fixture"}]}`)
	if err := os.WriteFile(path, before, 0600); err != nil {
		t.Fatal(err)
	}
	if err := SaveRulesDraft(dir, draftFixtureReport()); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("research draft overwrote executable settings", string(after), err)
	}
}

func TestProactiveConfigRegressionDraftCannotCreateActiveRules(t *testing.T) {
	dir := t.TempDir()
	if err := SaveRulesDraft(dir, draftFixtureReport()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "tune/proactive.json")); !os.IsNotExist(err) {
		t.Fatal("research created rules in startup execution path", err)
	}
}

func TestProactiveConfigRegressionRejectsAmbiguousOverlay(t *testing.T) {
	for _, raw := range []string{`{"max_trades_per_day":2,"max_trades_per_day":100}`, `{"soft_size_mul":0.25,"SOFT_SIZE_MUL":1}`, `{"soft_mode":null}`, `{"soft_szie_mul":0.25}`} {
		t.Run(raw, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "settings.json")
			if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			if _, ok := LoadCfgOverlay(path); ok {
				t.Fatal("ambiguous or unknown settings were accepted")
			}
		})
	}
}
