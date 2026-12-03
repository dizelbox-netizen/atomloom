package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/risk"
	"tradertip/internal/tune"
)

type runtimeRestoreFixture struct{ Account, State, Data, Layout, Parent, Source, Config string }

// Explicit test-only driver and exported synthetic model corpus are mandatory.
// Never copy, inspect or attach an actual account, model, key or broker adapter.
func runtimeRestoreBundle(t *testing.T, source string) runtimeRestoreFixture {
	t.Helper()
	python, driver, toolsFile, modelFixture := os.Getenv("TRADERTIP_MIGRATION_PYTHON"), os.Getenv("TRADERTIP_RUNTIME_RESTORE_DRIVER"), os.Getenv("TRADERTIP_RUNTIME_RESTORE_TOOLS"), os.Getenv("TRADERTIP_RUNTIME_RESTORE_MODELS")
	if python == "" || driver == "" || toolsFile == "" || modelFixture == "" {
		t.Skip("explicit isolated full-runtime restoration driver required")
	}
	beforeSource := migrationFiles(t, source)
	owned := t.TempDir()
	planPath := exportPlatformFixture(t, filepath.Join(owned, "scaffold"))
	raw, err := os.ReadFile(planPath)
	if err != nil {
		t.Fatal(err)
	}
	var plan map[string]any
	if json.Unmarshal(raw, &plan) != nil {
		t.Fatal("fixture plan")
	}
	roots := plan["roots"].(map[string]any)
	roots["account"] = source
	var marker struct {
		Synthetic bool `json:"syntheticFixture"`
	}
	raw, err = os.ReadFile(filepath.Join(modelFixture, "fixture.json"))
	if err != nil || json.Unmarshal(raw, &marker) != nil || !marker.Synthetic {
		t.Fatal("synthetic model fixture required", err)
	}
	modelRoot := filepath.Join(filepath.Dir(planPath), "ai")
	migrationWriteFiles(t, modelRoot, migrationFiles(t, filepath.Join(modelFixture, "source")))
	cfg, _, err := aistrat.ReadConfigSource(filepath.Join(modelFixture, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.Storage.Path = modelRoot
	raw, _ = json.Marshal(cfg)
	if err := os.WriteFile(roots["aiConfig"].(string), raw, 0600); err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(plan)
	if err := os.WriteFile(planPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	request := map[string]any{"schema": "synthetic-runtime-restore-request-v1", "syntheticFixture": true, "scenario": t.Name(), "ownedRoot": owned, "plan": planPath, "tools": toolsFile}
	raw, _ = json.Marshal(request)
	requestPath := filepath.Join(owned, "request.json")
	if err := os.WriteFile(requestPath, raw, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, "-I", "-B", driver, "--request", requestPath)
	cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "TMPDIR=/private/tmp"}
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("full restore preparation: %v: %s", err, output)
	}
	var receipt struct {
		Status, Layout, Parent, ManifestSHA256                string
		StartupAllowed, ExecutionAuthorized, SyntheticFixture bool
	}
	if json.Unmarshal(output, &receipt) != nil || receipt.Status != "SYNTHETIC_LAYOUT_PREFLIGHT_VERIFIED" || !receipt.SyntheticFixture || receipt.StartupAllowed || receipt.ExecutionAuthorized {
		t.Fatal("bad full-runtime fixture receipt", string(output))
	}
	parentBefore := migrationFiles(t, receipt.Parent)
	evidenceBefore := migrationFiles(t, filepath.Join(receipt.Layout, "evidence"))
	account := filepath.Join(receipt.Layout, "runtime", "data", filepath.Base(source))
	state := filepath.Join(account, "engine_state.json")
	for name, raw := range beforeSource {
		if copied, err := os.ReadFile(filepath.Join(account, name)); err != nil || !reflect.DeepEqual(copied, raw) {
			t.Fatal("original account bytes missing from prepared runtime", name, err)
		}
	}
	export := os.Getenv("TRADERTIP_RUNTIME_RESTORE_EXPORT")
	if export != "" {
		export = filepath.Join(export, strings.ReplaceAll(t.Name(), "/", "_"))
		migrationWriteFiles(t, filepath.Join(export, "original-account"), beforeSource)
		migrationWriteFiles(t, filepath.Join(export, "before"), migrationFiles(t, receipt.Layout))
		migrationWriteFiles(t, export, map[string][]byte{"preparation.json": output, "request.json": mustRuntimeJSON(t, request)})
	}
	t.Cleanup(func() {
		if !reflect.DeepEqual(beforeSource, migrationFiles(t, source)) {
			t.Error("rehearsal changed original account")
		}
		if !reflect.DeepEqual(parentBefore, migrationFiles(t, receipt.Parent)) || !reflect.DeepEqual(evidenceBefore, migrationFiles(t, filepath.Join(receipt.Layout, "evidence"))) {
			t.Error("rehearsal rewrote original platform evidence")
		}
		if export != "" {
			migrationWriteFiles(t, filepath.Join(export, "after"), migrationFiles(t, receipt.Layout))
			result := map[string]any{"status": "FAIL", "syntheticFixture": true, "scenario": t.Name(), "sourcePreserved": !t.Failed(), "preparationManifestSHA256": receipt.ManifestSHA256,
				"runtimeMutationIsExpected": true, "oldManifestIsPreStartOnly": true, "externalBrokerCalls": 0, "traderRestarts": 0, "newFinancialExperiments": 0, "startupAllowed": false, "executionAuthorized": false, "validatedOOS": false, "liveApproved": false}
			if !t.Failed() {
				result["status"] = "PASS_PREPARED_RUNTIME_RESTORE"
			}
			migrationWriteFiles(t, export, map[string][]byte{"result.json": mustRuntimeJSON(t, result)})
		}
	})
	return runtimeRestoreFixture{Account: account, State: state, Data: filepath.Join(receipt.Layout, "runtime/data"), Layout: receipt.Layout, Parent: receipt.Parent, Source: filepath.Dir(planPath), Config: filepath.Join(receipt.Layout, "runtime/config/ai-config.json")}
}

func mustRuntimeJSON(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return append(raw, '\n')
}

type restoreReductionBroker struct{ fakeBroker }

func (b *restoreReductionBroker) Sell(ticker string, shares int, _ float64) (*broker.Order, error) {
	b.sells++
	fee := 0.0
	return &broker.Order{ID: "restored-reduction", Ticker: ticker, Shares: shares, FilledShares: shares, Price: 100, Commission: &fee, Status: broker.StatusFilled}, nil
}

func TestRuntimeRestorePolicyHoldInAllModesAndAfterDetach(t *testing.T) {
	for _, mode := range []string{tune.ModeOff, tune.ModeObserve, tune.ModeApply} {
		t.Run(mode, func(t *testing.T) {
			source, path, _ := migrationAccount(t)
			original := recoveryEngine(t, path, &fakeBroker{}, nil)
			original.RestoreState()
			original.saveState()
			f := runtimeRestoreBundle(t, source)
			b := &fakeBroker{}
			r := recoveryEngine(t, f.State, b, nil)
			r.RestoreState()
			entry := Action{Ticker: "NEW", IsBuy: true, Shares: 1, Price: 100}
			if err := r.checkSubmissionRisk(entry, nil, time.Now()); err != nil {
				t.Fatal("positive control before policy attachment", err)
			}
			p, err := tune.NewLiveProvider(f.Data, mode, false)
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			hold, err := tune.LoadEntryHold(f.Data)
			if err != nil || hold == nil || p.EntryBlockReason() == "" {
				t.Fatal("restored policy hold missing", err)
			}
			r.SetParamProvider(p)
			if err := r.place(context.Background(), entry, nil); err == nil || b.buys+b.sells != 0 {
				t.Fatal("held entry reached fixture broker", err)
			}
			r.SetParamProvider(nil)
			r.saveState()
			again := recoveryEngine(t, f.State, b, nil)
			again.RestoreState()
			if err := again.checkSubmissionRisk(entry, nil, time.Now()); err == nil || !strings.Contains(err.Error(), "policy") {
				t.Fatal("detach/restart cleared restored policy hold", err)
			}
			after, err := tune.LoadEntryHold(f.Data)
			if err != nil || after.ID != hold.ID {
				t.Fatal("policy hold identity changed", err)
			}
		})
	}
}

func TestRuntimeRestoreStartupOrderKeepsHoldAndProtectiveReduction(t *testing.T) {
	for _, mode := range []string{"web", "non-web"} {
		t.Run(mode, func(t *testing.T) {
			source, path, _ := migrationAccount(t)
			entryFee := 1.0
			entryBroker := &fakeBroker{reportedCommission: &entryFee}
			e := recoveryEngine(t, path, entryBroker, nil)
			e.RestoreState()
			if err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 100, Reason: "synthetic broker-confirmed entry"}, nil); err != nil {
				t.Fatal(err)
			}
			if err := e.checkAccountingOrder(Action{Ticker: "A", Shares: 4, Price: 100}); err != nil {
				t.Fatal("known-position positive control", err)
			}
			e.saveState()
			f := runtimeRestoreBundle(t, source)
			b := &restoreReductionBroker{}
			p, err := tune.NewLiveProvider(f.Data, tune.ModeOff, false)
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			startup := newStartupBehaviorConfiguration(f.Data, true, time.Now())
			if startup.Evidence().Status != "LOADED" {
				t.Fatal(startup.Evidence())
			}
			// Match the production bootstrap shared by web and non-web branches:
			// account binding, provider, RestoreState, then frozen behavior Apply.
			riskConfig := risk.DefaultConfig()
			riskConfig.TradeOnGap = true // deterministic test session only
			r := newRuntimeEngine(f.State, EngineConfig{}, b, broker.NewJournal(""), risk.New(riskConfig), execution.CostModel{}, false)
			r.SetParamProvider(p)
			r.RestoreState()
			startup.Apply(r)
			if r.ledger["A"] == nil || r.ledger["A"].qty != 10 {
				t.Fatal("restored position missing")
			}
			if r.checkAccountingOrder(Action{Ticker: "NEW", IsBuy: true, Shares: 1, Price: 100}) == nil {
				t.Fatal("startup ordering lost policy restriction")
			}
			r.prevPrice["A"] = 100
			if err := r.ReducePosition(context.Background(), "A", 4, "long"); err != nil || b.sells != 1 || b.buys != 0 || r.ledger["A"].qty != 6 {
				t.Fatal("safe reduction failed after full startup", err)
			}
			p.Close()
			again := recoveryEngine(t, f.State, b, nil)
			again.RestoreState()
			if again.ledger["A"].qty != 6 || again.checkAccountingOrder(Action{Ticker: "NEW", IsBuy: true, Shares: 1, Price: 100}) == nil {
				t.Fatal("second restore changed position or cleared hold")
			}
		})
	}
}

func TestRuntimeRestoreUncertainSubmissionCannotReachReduction(t *testing.T) {
	source, path, _ := migrationAccount(t)
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.RestoreState()
	e.ledger["A"] = &ledgerPos{qty: 10, opened: 10, avg: 100}
	e.saveState()
	if _, err := e.beginSubmission(Action{Ticker: "A", Shares: 4, Price: 100}, 0); err != nil {
		t.Fatal(err)
	}
	f := runtimeRestoreBundle(t, source)
	b := &restoreReductionBroker{}
	r := recoveryEngine(t, f.State, b, nil)
	r.RestoreState()
	if err := r.ReducePosition(context.Background(), "A", 4, "long"); err == nil || b.buys+b.sells != 0 || r.ledger["A"].qty != 10 {
		t.Fatal("unresolved submission became safe to execute", err)
	}
}

func TestRuntimeRestoreModelsLoadFromNewRootWithoutTraining(t *testing.T) {
	source, path, _ := migrationAccount(t)
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	e.RestoreState()
	e.saveState()
	f := runtimeRestoreBundle(t, source)
	oldSource := f.Source + "-absent"
	if err := os.Rename(f.Source, oldSource); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := os.Rename(oldSource, f.Source); err != nil {
			t.Error(err)
		}
	}()
	cfg, _, err := aistrat.ReadConfigSource(f.Config)
	if err != nil || cfg.BaseDir() != filepath.Join(f.Layout, "runtime/ai") {
		t.Fatal("wrong relocated model selector", err)
	}
	before := migrationFiles(t, cfg.BaseDir())
	stored, err := aistrat.TrainingSnapshotInfo(cfg)
	if err != nil || stored["legacy"] != false {
		t.Fatal("versioned corpus missing", err)
	}
	ai := aistrat.NewAIStrategy(cfg, nil)
	ai.Open()
	info := ai.Info()
	if !info.Trained || info.Dataset != 2 || info.ModelArtifactID != stored["model"] || info.StorageError != "" || info.ForecastStorageID == "" || info.ForecastStorageError != "" {
		t.Fatal("native startup failed to load relocated models", info)
	}
	if issue := restoredModelStartupAuditIssue(before, migrationFiles(t, cfg.BaseDir())); issue != "" {
		t.Fatal("startup violated model/audit boundary", issue)
	}
	var forecastHead struct {
		Manifest string `json:"manifest"`
	}
	if json.Unmarshal(before["forecast-store/current.json"], &forecastHead) != nil || info.ForecastStorageID != forecastHead.Manifest {
		t.Fatal("startup changed selected forecast identity")
	}
	status := ai.LatestResearchStatus(context.Background())
	if status.Schema != "daily-research-evidence-v1" || !status.ReadOnly || status.Scope != "PUBLIC_WORKER_INVOCATION_ONLY" || status.Mode != "legacy_open" {
		t.Fatal("unexpected startup audit scope", status)
	}
	if status.ExecutionAuthorized || status.LiveApproved || status.WorkerLivenessAttested || status.RuntimeImageAttested || status.HistoryVerified {
		t.Fatal("startup audit granted execution authority", status)
	}
	r := recoveryEngine(t, f.State, &fakeBroker{}, nil)
	r.RestoreState()
	r.SetAI(ai)
	if r.ai != ai || ai.Info().Scope != "RESEARCH_ONLY" {
		t.Fatal("model attachment changed release scope")
	}
}

// Opening the current research worker may append its audit and acquire empty
// writer locks. Every existing byte and selected model/dataset must survive.
func restoredModelStartupAuditIssue(before, after map[string][]byte) string {
	for name, raw := range before {
		if restored, ok := after[name]; !ok || !reflect.DeepEqual(raw, restored) {
			return "preexisting_member_changed_or_removed:" + name
		}
	}
	added, addedBytes := 0, 0
	for name, raw := range after {
		if _, existed := before[name]; existed {
			continue
		}
		added++
		addedBytes += len(raw)
		if added > 128 || addedBytes > 1<<20 {
			return "startup_audit_fanout"
		}
		switch name {
		case "training-store/writer.lock", "forecast-store/writer.lock", "raw-recovery/writer.lock", "research-jobs/writer.lock":
			if len(raw) != 0 {
				return "lock_payload:" + name
			}
			continue
		}
		if strings.HasPrefix(name, "research-inputs/objects/") {
			id := filepath.Base(name)
			sum := sha256.Sum256(raw)
			if id != hex.EncodeToString(sum[:]) || name != "research-inputs/objects/"+id[:2]+"/"+id {
				return "invalid_input_object:" + name
			}
			continue
		}
		// Daily event indices contain a SHA256 plus newline, referring to the
		// immutable JSON event in that day's object store (daily_job_store.go).
		parts := strings.Split(name, "/")
		if len(parts) == 6 && parts[0] == "research-jobs" && parts[4] == "events" {
			_, dateErr := time.Parse("2006/01/02", strings.Join(parts[1:4], "/"))
			validIndex := len(parts[5]) == 6 && parts[5] != "000000"
			for _, ch := range parts[5] {
				validIndex = validIndex && ch >= '0' && ch <= '9'
			}
			if dateErr != nil || !validIndex || len(raw) != 65 || raw[64] != '\n' {
				return "invalid_job_index:" + name
			}
			id := string(raw[:64])
			object := strings.Join(parts[:4], "/") + "/objects/" + id[:2] + "/" + id
			content, exists := after[object]
			sum := sha256.Sum256(content)
			if !exists || id != hex.EncodeToString(sum[:]) || !json.Valid(content) {
				return "unbound_job_index:" + name
			}
			continue
		}
		if strings.HasPrefix(name, "research-jobs/") && json.Valid(raw) {
			if strings.Contains(name, "/objects/") {
				id := filepath.Base(name)
				sum := sha256.Sum256(raw)
				if id != hex.EncodeToString(sum[:]) || filepath.Base(filepath.Dir(name)) != id[:2] {
					return "invalid_job_object:" + name
				}
			}
			continue
		}
		return "unexpected_member:" + name
	}
	return ""
}

func TestRuntimeRestoreOrdersAPIKeepsPartialIdentity(t *testing.T) {
	source, path, _ := migrationAccount(t)
	e := recoveryEngine(t, path, &cumulativeFeeBroker{}, nil)
	e.jn = broker.NewJournal(filepath.Join(source, "journal.json"))
	if err := e.place(context.Background(), Action{Ticker: "A", IsBuy: true, Shares: 10, Price: 100}, nil); err != nil {
		t.Fatal(err)
	}
	f := runtimeRestoreBundle(t, source)
	b := validSnapshotBroker()
	b.snapshot.Cash = 9800
	b.snapshot.BlockedCash = 800
	b.snapshot.AvailableCash = 9000
	b.snapshot.Positions = []broker.Position{{Ticker: "A", Qty: 2, AvgPrice: 100}}
	r := recoveryEngine(t, f.State, b, nil)
	r.RestoreState()
	d := &dashboard{eng: r, br: b, jn: broker.NewJournal(filepath.Join(f.Account, "journal.json"))}
	w := httptest.NewRecorder()
	d.apiOrdersHandler(w, httptest.NewRequest(http.MethodGet, "/api/orders", nil))
	var orders ordersResp
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &orders) != nil || len(orders.Orders) != 1 {
		t.Fatal("restored pending not displayed", w.Body.String())
	}
	row := orders.Orders[0]
	if row.OrderID != "cumulative-fee" || row.Filled != 2 || row.Shares != 10 || row.FilledCommission != 5 || row.PfAvg != 100 || row.Status != statusPartial {
		t.Fatal("partial financial/order identity lost", row)
	}
	w = httptest.NewRecorder()
	d.apiPortfolioHandler(w, httptest.NewRequest(http.MethodGet, "/api/portfolio", nil))
	var portfolio portfolioResp
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &portfolio) != nil || len(portfolio.Positions) != 1 || portfolio.Positions[0].Qty != 2 || portfolio.Deposit != 10000 {
		t.Fatal("restored portfolio mismatch", w.Body.String())
	}
	if b.buys+b.sells != 0 {
		t.Fatal("read-only API submitted a fixture order")
	}
}

func TestRuntimeRestoreStartupAuditBoundaryCases(t *testing.T) {
	before := map[string][]byte{"training-store/current.json": []byte("head"), "models/model.json": []byte("weights"), "labeled/2020/01/01/FIXTURE.txt": []byte("dataset")}
	clone := func() map[string][]byte {
		out := map[string][]byte{}
		for name, raw := range before {
			out[name] = append([]byte(nil), raw...)
		}
		return out
	}
	payload := []byte("retained synthetic input")
	sum := sha256.Sum256(payload)
	id := hex.EncodeToString(sum[:])
	object := "research-inputs/objects/" + id[:2] + "/" + id
	good := clone()
	good[object] = payload
	good["research-jobs/current.json"] = []byte(`{"read_only":true}`)
	good["training-store/writer.lock"] = nil
	event := []byte(`{"version":1,"kind":"start","sequence":1}`)
	eventSum := sha256.Sum256(event)
	eventID := hex.EncodeToString(eventSum[:])
	eventObject := "research-jobs/2020/01/01/objects/" + eventID[:2] + "/" + eventID
	eventIndex := "research-jobs/2020/01/01/events/000001"
	good[eventObject] = event
	good[eventIndex] = []byte(eventID + "\n")
	if issue := restoredModelStartupAuditIssue(before, good); issue != "" {
		t.Fatal("valid audit refused", issue)
	}
	tests := []struct {
		name   string
		change func(map[string][]byte)
	}{
		{"changed-model", func(m map[string][]byte) { m["models/model.json"] = []byte("different") }},
		{"changed-head", func(m map[string][]byte) { m["training-store/current.json"] = []byte("new") }},
		{"removed-dataset", func(m map[string][]byte) { delete(m, "labeled/2020/01/01/FIXTURE.txt") }},
		{"new-model-object", func(m map[string][]byte) { m["training-store/objects/aa/unsupported"] = []byte("new model") }},
		{"new-label-data", func(m map[string][]byte) { m["labeled/new.txt"] = []byte("new data") }},
		{"unexpected-root", func(m map[string][]byte) { m["unbound.txt"] = []byte("unknown") }},
		{"wrong-input-hash", func(m map[string][]byte) { m[object] = []byte("changed") }},
		{"nonempty-lock", func(m map[string][]byte) { m["training-store/writer.lock"] = []byte("payload") }},
		{"invalid-job-json", func(m map[string][]byte) { m["research-jobs/current.json"] = []byte("not JSON") }},
		{"missing-index-object", func(m map[string][]byte) { m[eventIndex] = []byte(eventID + "\n") }},
		{"changed-index-object", func(m map[string][]byte) { m[eventIndex] = []byte(eventID + "\n"); m[eventObject] = []byte(`{}`) }},
		{"malformed-index", func(m map[string][]byte) { m[eventIndex] = []byte("bad index") }},
		{"oversized-audit", func(m map[string][]byte) { m["research-jobs/current.json"] = make([]byte, 1<<20+1) }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			after := clone()
			tc.change(after)
			if issue := restoredModelStartupAuditIssue(before, after); issue == "" {
				t.Fatal("invalid startup mutation accepted")
			}
		})
	}
}
