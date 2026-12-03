package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tradertip/internal/behavior"
)

func startupBehaviorFixture(t *testing.T) (string, time.Time) {
	t.Helper()
	paths, res := behaviorCustomStudyFixture(t)
	draft, err := os.ReadFile(filepath.Join(paths.Data, "behavior", "research-drafts", res.Draft.ID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		CandidateRules json.RawMessage `json:"candidateRules"`
	}
	if json.Unmarshal(draft, &doc) != nil {
		t.Fatal("draft fixture")
	}
	if err := os.WriteFile(paths.rulesPath(), doc.CandidateRules, 0600); err != nil {
		t.Fatal(err)
	}
	return paths.Data, time.Now()
}

func TestBehaviorStartupOneOwnedSnapshotServesBothEngines(t *testing.T) {
	root, at := startupBehaviorFixture(t)
	source := newStartupBehaviorConfiguration(root, true, at)
	first := source.Evidence()
	if first.Status != "LOADED" {
		t.Fatal(first)
	}
	if err := os.WriteFile(filepath.Join(root, "behavior", "stock-behavior.json"), []byte("changed after startup observation"), 0600); err != nil {
		t.Fatal(err)
	}
	engines := make([]*Engine, 2)
	var wg sync.WaitGroup
	for i := range engines {
		engines[i] = recoveryEngine(t, "", &fakeBroker{}, nil)
		wg.Add(1)
		go func(i int) { defer wg.Done(); source.Apply(engines[i]) }(i)
	}
	wg.Wait()
	for _, engine := range engines {
		if len(engine.cfg.Behavior) != 1 || engine.cfg.Behavior["FIXTURE"] == nil {
			t.Fatal("mode ignored frozen source")
		}
	}
	engines[0].cfg.Behavior["FIXTURE"].Gaps[0].N++
	if engines[0].cfg.Behavior["FIXTURE"].Gaps[0].N == engines[1].cfg.Behavior["FIXTURE"].Gaps[0].N {
		t.Fatal("engine configurations alias")
	}
	copy := source.File()
	copy.Tickers["FIXTURE"].Ticker = "changed"
	view := source.Evidence()
	*view.SourceSHA256 = "changed"
	if source.File().Tickers["FIXTURE"].Ticker != "FIXTURE" || *source.Evidence().SourceSHA256 != *first.SourceSHA256 {
		t.Fatal("startup snapshot aliases public copy")
	}
}

func TestBehaviorStartupMissingOrInvalidLatchesDurableEntryOnlyHold(t *testing.T) {
	for _, kind := range []string{"missing", "invalid"} {
		t.Run(kind, func(t *testing.T) {
			root := t.TempDir()
			if kind == "invalid" {
				if err := os.Mkdir(filepath.Join(root, "behavior"), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(root, "behavior", "stock-behavior.json"), []byte("broken"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			path := filepath.Join(t.TempDir(), "engine.json")
			e := recoveryEngine(t, path, &fakeBroker{}, nil)
			e.saveState()
			e.RestoreState()
			source := newStartupBehaviorConfiguration(root, true, time.Now())
			source.Apply(e)
			entry := Action{Ticker: "A", IsBuy: true, Shares: 1, Price: 100}
			if err := e.checkSubmissionRisk(entry, nil, time.Now()); err == nil {
				t.Fatal("unknown behavior source allowed entry")
			}
			if !strings.Contains(e.accountingIssues["*"], "behavior startup") {
				t.Fatal("source failure not latched", e.accountingIssues)
			}
			e.ledger["A"] = &ledgerPos{qty: 10}
			if err := e.checkSubmissionRisk(Action{Ticker: "A", Shares: 5, Price: 100}, nil, time.Now()); err != nil {
				t.Fatal("hold blocked position reduction", err)
			}
			r := recoveryEngine(t, path, &fakeBroker{}, nil)
			r.RestoreState()
			if !strings.Contains(r.accountingIssues["*"], "behavior startup") {
				t.Fatal("restart lost source hold", r.accountingIssues)
			}
			newStartupBehaviorConfiguration(root, false, time.Now()).Apply(r)
			if err := r.checkSubmissionRisk(entry, nil, time.Now()); err == nil {
				t.Fatal("disabling filter silently cleared prior durable failure")
			}
		})
	}
}

func TestBehaviorStartupDisabledDoesNotObserveFile(t *testing.T) {
	root := filepath.Join(t.TempDir(), "absent")
	source := newStartupBehaviorConfiguration(root, false, time.Now())
	info := source.Evidence()
	if info.Status != "DISABLED" || info.Requested || info.EntryBlocked || info.FilePresent != nil || info.SourceSHA256 != nil || source.File() != nil {
		t.Fatal(info)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatal("disabled mode touched or created source")
	}
}

func TestBehaviorStartupAPIReportsFrozenSourceWithoutEngineOrBroker(t *testing.T) {
	root, at := startupBehaviorFixture(t)
	source := newStartupBehaviorConfiguration(root, true, at)
	source.Evidence()
	if err := os.Remove(filepath.Join(root, "behavior", "stock-behavior.json")); err != nil {
		t.Fatal(err)
	}
	d := &dashboard{behStartup: source}
	w := httptest.NewRecorder()
	d.apiBehaviorRuntimeHandler(w, httptest.NewRequest("GET", "/api/behavior/runtime", nil))
	var view struct {
		Source              behavior.SourceEvidence
		EngineAvailable     bool
		ExecutionAuthorized bool
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &view) != nil || view.Source.Status != "LOADED" || view.EngineAvailable || view.ExecutionAuthorized {
		t.Fatal(w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	d.apiBehaviorRuntimeHandler(w, httptest.NewRequest("POST", "/api/behavior/runtime", nil))
	if w.Code != 405 {
		t.Fatal("runtime accepted mutation")
	}
}

func TestBehaviorSourceCheckDoesNotReachNormalStartup(t *testing.T) {
	root, at := startupBehaviorFixture(t)
	var out, errOut bytes.Buffer
	if err := runBehaviorSourceCheck([]string{"--data", root, "--at", at.Format(time.RFC3339Nano)}, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	var info behavior.SourceEvidence
	if json.Unmarshal(out.Bytes(), &info) != nil || info.Status != "LOADED" || info.ExecutionAuthorized {
		t.Fatal(out.String())
	}
	for _, args := range [][]string{{}, {"--data", root, "--trade"}, {"--data", root, "--at", "invalid"}} {
		out.Reset()
		if runBehaviorSourceCheck(args, &out, &errOut) == nil {
			t.Fatal("invalid read-only command accepted")
		}
	}
}
