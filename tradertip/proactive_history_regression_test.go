package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"tradertip/internal/proactive"
	"tradertip/internal/trades"
)

func historyFixtureLine(pnl string) []byte {
	return []byte(`{"date":"2026-01-12","ticker":"SBER","branch":"SBER|pullbackLevel|prevVWAP|100","kind":"pullbackLevel","dir":1,"pnl":` + pnl + "}\n")
}

func TestProactiveHistoryAccountAndMethodBoundaries(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "proactive"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "proactive/branches.jsonl"), historyFixtureLine("999"), 0600); err != nil {
		t.Fatal(err)
	}
	other, err := trades.NewStore(filepath.Join(root, "other-account"))
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []*dashboard{{tuneDataDir: root}, {tuneDataDir: root, account: "selected-account", tr: other}} {
		w := httptest.NewRecorder()
		d.apiProactiveStateHandler(w, httptest.NewRequest("GET", "/api/proactive/state", nil))
		var value proactiveStateResp
		if json.Unmarshal(w.Body.Bytes(), &value) != nil || value.Registry != nil || value.RegistryEvidence.Available || value.RegistryEvidence.Rows != nil || value.RegistrySource != "unavailable" {
			t.Fatal("account boundary inferred shared history", w.Body.String())
		}
	}
	d := &dashboard{tuneDataDir: root}
	for _, method := range []string{"POST", "DELETE"} {
		w := httptest.NewRecorder()
		d.apiProactiveStateHandler(w, httptest.NewRequest(method, "/api/proactive/state", nil))
		if w.Code != 405 {
			t.Fatal(method, w.Code)
		}
	}
	w := httptest.NewRecorder()
	d.apiProactiveStateHandler(w, httptest.NewRequest("GET", "/api/proactive/state?path=other", nil))
	if w.Code != 400 {
		t.Fatal(w.Code)
	}
}

func TestProactiveHistoryStartupBudgetIsUnknownBeforeSession(t *testing.T) {
	controller := proactive.New(proactive.Cfg{RegistryPath: filepath.Join(t.TempDir(), "missing.jsonl")})
	d := &dashboard{eng: &Engine{cfg: EngineConfig{Proactive: controller}}, tuneDataDir: t.TempDir()}
	w := httptest.NewRecorder()
	d.apiProactiveStateHandler(w, httptest.NewRequest("GET", "/api/proactive/state", nil))
	var result proactiveStateResp
	if json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Live.Budget != nil || result.Live.BudgetReason == "" {
		t.Fatal("uninitialized budget was serialized as restored zero state", w.Body.String())
	}
}

func TestMigrationProactiveRegistryObservationRemainsUnapproved(t *testing.T) {
	for _, damaged := range []bool{false, true} {
		name := "valid"
		if damaged {
			name = "damaged"
		}
		t.Run(name, func(t *testing.T) {
			source, path, _ := migrationAccount(t)
			state := engineStateJSON{Ledger: map[string]ledgerPosJSON{"SBER": {Qty: 5, Opened: 5, Avg: 100, Commission: 1}}}
			if err := SaveEngineState(path, state); err != nil {
				t.Fatal(err)
			}
			raw := historyFixtureLine("-7")
			if damaged {
				raw = append(raw, []byte("broken\n")...)
			}
			registry := filepath.Join(source, "proactive/branches.jsonl")
			if err := os.MkdirAll(filepath.Dir(registry), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(registry, raw, 0600); err != nil {
				t.Fatal(err)
			}
			account, moved := migrationBundle(t, source)
			controller := proactive.New(proactive.Cfg{RegistryPath: filepath.Join(account, "proactive/branches.jsonl")})
			loadErr := controller.LoadRegistry()
			history, err := controller.RegistryHistory()
			if damaged {
				if loadErr == nil || err == nil || history.Available || history.Rows != nil {
					t.Fatal("damaged relocated history became usable", history)
				}
			} else if loadErr != nil || err != nil || !history.Available || *history.Rows != 1 || *history.PnL != -7 {
				t.Fatal("relocated history lost", history, err)
			}
			if history.ExecutionAuthorized || history.TrainingEligible || history.BrokerReconciled || history.UniqueTradeIDsAvailable {
				t.Fatal("copy granted history authority")
			}
			r := recoveryEngine(t, moved, &fakeBroker{}, nil)
			r.cfg.Proactive = controller
			r.RestoreState()
			if r.ledger["SBER"] == nil || r.ledger["SBER"].qty != 5 || r.ledger["SBER"].commission != 1 {
				t.Fatal("history handling changed position recovery")
			}
			if !controller.BudgetState().Unknown {
				t.Fatal("legacy outcomes substituted for missing execution budget")
			}
		})
	}
}

func TestProactiveHistoryRegressionUsesRuntimeRegistry(t *testing.T) {
	root := t.TempDir()
	shared := filepath.Join(root, "proactive/branches.jsonl")
	owned := filepath.Join(root, "account/proactive/branches.jsonl")
	for path, raw := range map[string][]byte{shared: historyFixtureLine("999"), owned: historyFixtureLine("-7")} {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	engine, broker := inspectionEngine(t)
	engine.cfg.Proactive = proactive.New(proactive.Cfg{RegistryPath: owned})
	engine.cfg.Proactive.BeginSession("2026-01-12")
	d := &dashboard{eng: engine, br: broker, tuneDataDir: root, account: "account"}
	w := httptest.NewRecorder()
	d.apiProactiveStateHandler(w, httptest.NewRequest("GET", "/api/proactive/state", nil))
	var result struct {
		Registry *proactiveRegistry `json:"registry"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Registry == nil || result.Registry.PnL != -7 {
		t.Fatal("runtime registry was replaced by shared history", w.Code, w.Body.String())
	}
	if broker.reads != 0 || len(broker.requests) != 0 {
		t.Fatal("history read touched broker")
	}
}

func TestProactiveHistoryRegressionRejectsMalformedAndIncomplete(t *testing.T) {
	for _, tail := range []string{"broken\n", ""} {
		t.Run(tail, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "branches.jsonl")
			raw := historyFixtureLine("1")
			if tail == "" {
				raw = raw[:len(raw)-1]
			} else {
				raw = append(raw, []byte(tail)...)
			}
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			if loadProactiveRegistry(path) != nil {
				t.Fatal("malformed/incomplete registry reported as usable history")
			}
			controller := proactive.New(proactive.Cfg{RegistryPath: path})
			if controller.LoadRegistry() == nil {
				t.Fatal("startup validator silently accepted damaged registry")
			}
		})
	}
}
