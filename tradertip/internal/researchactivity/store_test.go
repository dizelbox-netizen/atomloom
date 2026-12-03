package researchactivity

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func activityWrite(t *testing.T, root, name string, raw []byte) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(name))
	if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(p, raw, 0600); e != nil {
		t.Fatal(e)
	}
}
func activityJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, e := json.Marshal(v)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func activitySpec(t *testing.T, root, kind string, objects map[string][]byte, extra map[string][]byte) Input {
	t.Helper()
	in := Input{Schema: Schema, Kind: kind, Title: "Synthetic code validation", Sources: map[string]Ref{}}
	inventory := map[string]string{}
	for name, raw := range extra {
		inventory[name] = Hash(raw)
		activityWrite(t, root, "research/fixture/"+name, raw)
	}
	for role, raw := range objects {
		name := role + ".json"
		in.Sources[role] = Ref{"research/fixture/" + name, Hash(raw)}
		inventory[name] = Hash(raw)
		activityWrite(t, root, "research/fixture/"+name, raw)
	}
	evidence := activityJSON(t, inventory)
	in.Sources["evidence"] = Ref{"research/fixture/evidence.json", Hash(evidence)}
	activityWrite(t, root, "research/fixture/evidence.json", evidence)
	return in
}
func activityEngineering(t *testing.T, root string, exit int) Input {
	t.Helper()
	code := []byte(`{"main.go":"` + strings.Repeat("a", 64) + `"}`)
	log := []byte("--- PASS: TestSynthetic (0.01s)\nok  synthetic/package 0.02s\n")
	expected := 0
	rows := []command{{Name: "go-test", Command: []string{"go", "test", "./...", "-race"}, Exit: &exit, Expected: &expected, SourceID: Hash(code), LogSHA256: Hash(log)}}
	return activitySpec(t, root, "ENGINEERING", map[string][]byte{"result": activityJSON(t, rows), "code": code}, map[string][]byte{"go-test.log": log})
}
func activityBacktest(t *testing.T, root string, mutate func(map[string]any, map[string]any)) Input {
	t.Helper()
	h := strings.Repeat("a", 64)
	row := map[string]any{"recorded_attempt_id": "ad045d9c-7759-46c9-a4dc-320d759581fe", "window": "A", "arm": "baseline", "run": "run1", "from_inclusive": "2023-01-01T00:00:00+03:00", "until_exclusive": "2023-05-01T00:00:00+03:00", "capital": 1000000, "net_rub": "-20000", "actual_return_pct": "-2", "minute_close_max_drawdown_pct": 2, "trades": 10, "data_id": h, "parameters_id": h, "result_id": h, "source_code_id": h, "validated_oos": false}
	r := map[string]any{"schema": "vw4-evaluation-v1", "disposition": "REJECTED_DIAGNOSTIC", "source_id": h, "code_id": h, "runs": []any{row}, "financial_portfolio_runs": 1, "validated_oos": false, "live_approved": false}
	reg := map[string]any{"schema": "vw4-preregistered-development-v1", "id": "Synthetic", "source_id": h, "declared_go_code_id": h, "primary_label": "run1", "replay_label": "replay1", "primary_cells": 1, "replay_cells": 0, "max_actual_portfolio_runs": 1, "validated_oos": false, "live_authorized": false}
	if mutate != nil {
		mutate(r, reg)
	}
	return activitySpec(t, root, "BACKTEST", map[string][]byte{"result": activityJSON(t, r), "registration": activityJSON(t, reg)}, nil)
}
func TestActivityPublishIdempotentSnapshotSurvivesSourceChanges(t *testing.T) {
	root := t.TempDir()
	in := activityEngineering(t, root, 0)
	now := time.Now().UTC()
	a, e := Publish(root, in, now)
	if e != nil {
		t.Fatal(e)
	}
	in.Title = "Changed display title"
	b, e := Publish(root, in, now.Add(time.Second))
	if e != nil || b.ID != a.ID || b.Title != a.Title {
		t.Fatal("idempotency", b, e)
	}
	activityWrite(t, root, in.Sources["result"].Path, []byte("mutated producer"))
	view, e := Load(root, 0, 20, "", now.Add(time.Minute))
	if e != nil || view.Records != 1 || !view.CompletePageCoverage || view.Items[0].Facts.Engineering.Packages != 1 || !view.Items[0].Facts.Engineering.Race {
		t.Fatal("snapshot", view, e)
	}
	if _, e := Publish(root, in, now); e == nil {
		t.Fatal("changed producer accepted")
	}
	if view.ValidatedOOS || view.LiveApproved || view.ExecutionAuthorized {
		t.Fatal("authority granted")
	}
}
func TestActivitySavedCorruptionNeverReappearsAsSuccess(t *testing.T) {
	root := t.TempDir()
	in := activityEngineering(t, root, 0)
	now := time.Now()
	a, e := Publish(root, in, now)
	if e != nil {
		t.Fatal(e)
	}
	activityWrite(t, root, Directory+"/objects/"+a.Sources["result"].SHA256, []byte("corrupt"))
	if _, e := Publish(root, in, now); e == nil {
		t.Fatal("dedup hid stored corruption")
	}
	v, e := Load(root, 0, 20, "", now)
	if e != nil || v.State != "PARTIAL" || len(v.Items) != 1 || v.Items[0].Facts != nil || v.Items[0].State != "UNAVAILABLE" || v.CompletePageCoverage {
		t.Fatal(v, e)
	}
}
func TestActivityFailureAndCorruptCatalogue(t *testing.T) {
	root := t.TempDir()
	in := activityEngineering(t, root, 1)
	now := time.Now()
	a, e := Publish(root, in, now)
	if e != nil || a.State != "RECORDED_FAILURE" || a.Facts.Engineering.FailedCommands != 1 {
		t.Fatal(a, e)
	}
	activityWrite(t, root, Directory+"/records/unexpected.json", []byte("{}"))
	if _, e := Publish(root, in, now); e == nil {
		t.Fatal("corrupt catalogue ignored by publisher")
	}
	v, e := Load(root, 0, 20, "", now)
	if e != nil || v.State != "PARTIAL" || v.Issues != 1 {
		t.Fatal(v, e)
	}
}
func TestActivityPathsAndIncompleteImports(t *testing.T) {
	for _, name := range []string{"../x", "research/../x", "research/.env", "research/a/.idea/x", "research/a\\x", "/research/x", "research//x"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			in := activityEngineering(t, root, 0)
			ref := in.Sources["result"]
			ref.Path = name
			in.Sources["result"] = ref
			if _, e := Publish(root, in, time.Now()); e == nil {
				t.Fatal("unsafe path accepted")
			}
			if _, e := os.Stat(filepath.Join(root, Directory)); !os.IsNotExist(e) {
				t.Fatal("bad input changed store")
			}
		})
	}
	root := t.TempDir()
	in := activityEngineering(t, root, 0)
	if e := os.Remove(filepath.Join(root, "research/fixture/go-test.log")); e != nil {
		t.Fatal(e)
	}
	if _, e := Publish(root, in, time.Now()); e == nil {
		t.Fatal("missing log accepted")
	}
	if _, e := Publish(root, in, time.Now().Add(2*time.Hour)); e == nil {
		t.Fatal("future import time accepted")
	}
}
func TestActivityLinkedSourceOrStoreRejected(t *testing.T) {
	for _, which := range []string{"source", "records", "objects"} {
		t.Run(which, func(t *testing.T) {
			root := t.TempDir()
			in := activityEngineering(t, root, 0)
			now := time.Now()
			if which == "source" {
				p := filepath.Join(root, in.Sources["result"].Path)
				raw, e := os.ReadFile(p)
				if e != nil {
					t.Fatal(e)
				}
				other := filepath.Join(root, "other.json")
				if e = os.WriteFile(other, raw, 0600); e != nil {
					t.Fatal(e)
				}
				if e = os.Remove(p); e != nil {
					t.Fatal(e)
				}
				if e = os.Symlink(other, p); e != nil {
					t.Fatal(e)
				}
			} else {
				if _, e := Publish(root, in, now); e != nil {
					t.Fatal(e)
				}
				p := filepath.Join(root, Directory, which)
				moved := p + "-saved"
				if e := os.Rename(p, moved); e != nil {
					t.Fatal(e)
				}
				if e := os.Symlink(moved, p); e != nil {
					t.Fatal(e)
				}
			}
			if _, e := Publish(root, in, now); e == nil {
				t.Fatal("linked evidence accepted")
			}
			if which != "source" {
				v, e := Load(root, 0, 20, "", now)
				if e == nil && v.State != "PARTIAL" {
					t.Fatal("reader followed link", v)
				}
			}
		})
	}
}
func TestActivityPaginationAndKinds(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	for i := 0; i < 3; i++ {
		in := activityEngineering(t, root, i)
		if _, e := Publish(root, in, now.Add(time.Duration(i)*time.Second)); e != nil {
			t.Fatal(e)
		}
	}
	v, e := Load(root, 0, 1, "", now.Add(time.Minute))
	if e != nil || v.Records != 3 || len(v.Items) != 1 || v.NextOffset == nil || *v.NextOffset != 1 || v.CompletePageCoverage {
		t.Fatal(v, e)
	}
	v, e = Load(root, 0, 20, "DIAGNOSTIC", now)
	if e != nil || v.State != "EMPTY" || v.CompletePageCoverage {
		t.Fatal(v, e)
	}
	for _, limit := range []int{0, 51} {
		if _, e := Load(root, 0, limit, "", now); e == nil {
			t.Fatal("invalid query")
		}
	}
}
func TestActivityConcurrentPublishDoesNotLoseRecords(t *testing.T) {
	root := t.TempDir()
	in := activityEngineering(t, root, 0)
	now := time.Now()
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := 0; n < 40; n++ {
				_, e := Publish(root, in, now)
				if e == nil {
					errs <- nil
					return
				}
				if !strings.Contains(e.Error(), "busy") {
					errs <- e
					return
				}
				time.Sleep(time.Millisecond * 5)
			}
			errs <- os.ErrDeadlineExceeded
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		if e != nil {
			t.Fatal(e)
		}
	}
	v, e := Load(root, 0, 20, "", now)
	if e != nil || v.Records != 1 {
		t.Fatal(v, e)
	}
}
func TestActivityFinancialProjectionRejectsUnsupportedClaims(t *testing.T) {
	for _, name := range []string{"valid", "return", "oos", "null-dd", "missing-dd", "duplicate-id", "budget", "label", "live", "schema"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			in := activityBacktest(t, root, func(r, reg map[string]any) {
				row := r["runs"].([]any)[0].(map[string]any)
				switch name {
				case "return":
					row["actual_return_pct"] = "2"
				case "oos":
					row["validated_oos"] = true
				case "null-dd":
					row["minute_close_max_drawdown_pct"] = nil
				case "missing-dd":
					delete(row, "minute_close_max_drawdown_pct")
				case "duplicate-id":
					r["runs"] = []any{row, row}
					r["financial_portfolio_runs"] = 2
					reg["primary_cells"] = 2
					reg["max_actual_portfolio_runs"] = 2
				case "budget":
					reg["max_actual_portfolio_runs"] = 0
				case "label":
					row["run"] = "other"
				case "live":
					reg["live_authorized"] = true
				case "schema":
					r["schema"] = "other"
				}
			})
			a, e := Publish(root, in, time.Now())
			if name == "valid" {
				if e != nil || len(a.Facts.Runs) != 1 || a.Facts.Runs[0].ReturnPct != "-2" {
					t.Fatal(a, e)
				}
			} else if e == nil {
				t.Fatal("unsupported financial claims imported")
			}
		})
	}
}
func TestActivityExactDiagnosticReconciliation(t *testing.T) {
	for _, net := range []string{"-10.125", "-10.124"} {
		t.Run(net, func(t *testing.T) {
			root := t.TempDir()
			h := strings.Repeat("a", 64)
			r := map[string]any{"schema": "saved-fill-exit-diagnosis-v1", "status": "DESCRIPTIVE_DIAGNOSTICS", "parent_source_id": h, "source_code_id": h, "source_cells": 1, "new_financial_runs": 0, "new_parameter_search": 0, "new_independent_observations": 0, "open_price_identity_is_executable_backtest": false, "validated_oos": false, "live_approved": false, "execution_authorized": false, "summaries": []any{map[string]any{"window": "A", "arm": "base", "from_inclusive": "2023-01-01T00:00:00Z", "until_exclusive": "2023-02-01T00:00:00Z", "capital_rub": "1000", "cycles": 1, "net_rub": net, "open_gross_rub": "1.000", "minute_adverse_rub": "2.025", "modeled_penalty_rub": "8.1", "commission_rub": "1", "mean_holding_minutes": 5}}}
			in := activitySpec(t, root, "DIAGNOSTIC", map[string][]byte{"result": activityJSON(t, r)}, nil)
			a, e := Publish(root, in, time.Now())
			if net == "-10.125" {
				if e != nil || a.Facts.Diagnosis.ClosedCycles != 1 {
					t.Fatal(a, e)
				}
			} else if e == nil {
				t.Fatal("wrong exact arithmetic accepted")
			}
		})
	}
}
func TestActivityDuplicateKeysRejected(t *testing.T) {
	if _, e := ParseInput([]byte(`{"schema":"a","schema":"research-activity-v1"}`)); e == nil {
		t.Fatal("ambiguous descriptor")
	}
}

func TestActivityRejectsUnexpectedAuthorityAnywhere(t *testing.T) {
	for _, raw := range []string{`{"execution_authorized":true}`, `{"nested":[{"training_eligible":true}]}`, `{"validated_oos":null}`, `{"liveApproved":false,"liveApproved":true}`} {
		if rejectAuthority([]byte(raw)) == nil {
			t.Fatal("authority accepted", raw)
		}
	}
	if e := rejectAuthority([]byte(`{"execution_authorized":false,"nested":[{"validated_oos":false}]}`)); e != nil {
		t.Fatal(e)
	}
}
func TestActivitySourceManifestAndTestOutcomeMustAgree(t *testing.T) {
	for _, name := range []string{"code-binding", "expected-failure", "bad-summary", "bad-browser"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			code := []byte(`{"main.go":"` + strings.Repeat("a", 64) + `"}`)
			log := []byte("ok  synthetic/package 0.1s\n")
			exit, expected := 0, 0
			id := Hash(code)
			if name == "code-binding" {
				id = strings.Repeat("b", 64)
			}
			if name == "expected-failure" {
				exit = 1
				expected = 1
			}
			rows := []command{{Name: "go-test", Command: []string{"go", "test", "./..."}, Exit: &exit, Expected: &expected, SourceID: id, LogSHA256: Hash(log)}}
			objects := map[string][]byte{"result": activityJSON(t, rows), "code": code}
			if name == "bad-summary" {
				objects["summary"] = []byte(`{"full_packages":9000}`)
			}
			if name == "bad-browser" {
				objects["browser0"] = []byte(`{"status":"PASS","checks":["x"],"errors":["error"]}`)
			}
			in := activitySpec(t, root, "ENGINEERING", objects, map[string][]byte{"go-test.log": log})
			if _, e := Publish(root, in, time.Now()); e == nil {
				t.Fatal("unsupported program evidence accepted")
			}
		})
	}
}
