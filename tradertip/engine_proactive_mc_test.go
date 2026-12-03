package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
	"tradertip/internal/moex"
	"tradertip/internal/proactive"
	"tradertip/internal/strategy"
)

func init() {
	mcObservedRegressionAdapter = func(cfg *proactive.Cfg, cs []moex.Candle, at time.Time) (bool, float64, float64) {
		return proactiveMC(cfg, cs, 100, nil, .01, true, 7, proactive.MCObservation{Ticker: "SBER", AsOf: at, ObservedAt: at, IntervalMinutes: 5})
	}
}

func TestProactiveMCWithoutObservationRefusesEnabledGate(t *testing.T) {
	cfg := proactive.DefaultCfg()
	cfg.MCSim = 100
	if reject, _, _ := proactiveMC(&cfg, mcRegressionBars(time.Now(), 100), 100, nil, .01, true, 7); !reject {
		t.Fatal("observation was inferred")
	}
	cfg.MCSim = 0
	if reject, scale, _ := proactiveMC(&cfg, nil, 0, nil, 0, true, 7); reject || scale != 1 {
		t.Fatal("disabled MC changed trading")
	}
}

func TestProactiveMCJournalDeduplicatesDataAndPreservesOriginalReceipt(t *testing.T) {
	at := time.Now()
	cs := mcRegressionBars(at, 120)
	cfg := proactive.DefaultCfg()
	cfg.MCSim = 100
	obs := proactive.MCObservation{Ticker: "SBER", AsOf: at, ObservedAt: at, IntervalMinutes: 5}
	report := proactiveMCReport(&cfg, cs, 100, nil, .01, true, 0, obs)
	if report.Status != "EVALUATED" {
		t.Fatal(report.Reason)
	}
	path := filepath.Join(t.TempDir(), "engine.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	if err := e.recordProactiveMC(report); err != nil {
		t.Fatal(err)
	}
	if err := e.recordProactiveMC(report); err != nil {
		t.Fatal(err)
	}
	objects, err := os.ReadDir(path + ".mc-data")
	if err != nil || len(objects) != 1 {
		t.Fatal("data not deduplicated", err)
	}
	raw, err := os.ReadFile(path + ".mc.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	var rows []map[string]any
	for _, line := range splitJSONLines(raw) {
		var row map[string]any
		if json.Unmarshal(line, &row) != nil {
			t.Fatal("invalid receipt")
		}
		rows = append(rows, row)
	}
	if len(rows) != 2 {
		t.Fatal("original receipts lost")
	}
	if err := os.WriteFile(filepath.Join(path+".mc-data", objects[0].Name()), []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if e.recordProactiveMC(report) == nil {
		t.Fatal("changed immutable data object accepted")
	}
}

func splitJSONLines(raw []byte) [][]byte {
	var out [][]byte
	start := 0
	for i, b := range raw {
		if b == '\n' {
			out = append(out, raw[start:i])
			start = i + 1
		}
	}
	return out
}

func TestProactiveMCRefusalIsVisibleWithoutInventingProbability(t *testing.T) {
	c := proactive.NewIsolated(proactive.DefaultCfg())
	c.NoteMCRefusal("SBER", time.Now(), "mc_closed_history_missing")
	s := c.Stats()
	if s.MCRun != 0 || s.Rejected != 1 || s.Reasons["MC: "+proactive.MCExplanation("mc_closed_history_missing")] != 1 {
		t.Fatal("unknown MC became a probability or hidden refusal", s)
	}
}

func TestProactiveMCIndependentVectorsAndAuditExport(t *testing.T) {
	at := time.Date(2026, 11, 10, 16, 0, 0, 0, time.FixedZone("MSK", 3*3600))
	var rows []proactive.MCGate
	for _, tc := range []struct {
		kind string
		long bool
	}{{"flat", true}, {"down", true}, {"up", true}, {"up", false}, {"down", false}, {"mixed", true}, {"mixed", false}} {
		cs := mcRegressionBars(at, 72)
		p := 100.0
		for i := range cs {
			switch tc.kind {
			case "down":
				p *= .99
			case "up":
				p *= 1.01
			case "mixed":
				if i%3 == 0 {
					p *= 1.004
				} else {
					p *= .997
				}
			}
			cs[i].Open, cs[i].High, cs[i].Low, cs[i].Close = p, p, p, p
		}
		cfg := proactive.DefaultCfg()
		cfg.MCSim = 128
		cfg.MCScale = true
		r := proactiveMCReport(&cfg, cs, 100, nil, .01, tc.long, 0, proactive.MCObservation{Ticker: "SBER", AsOf: at, ObservedAt: at, IntervalMinutes: 5})
		if !r.Result.Available {
			t.Fatal("independent fixture unavailable", tc.kind, r.Reason)
		}
		rows = append(rows, r)
	}
	if root := os.Getenv("TRADERTIP_PROACTIVE_MC_EXPORT"); root != "" {
		if err := os.MkdirAll(root, 0700); err != nil {
			t.Fatal(err)
		}
		raw, err := json.MarshalIndent(rows, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "vectors.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "state.json")
		e := recoveryEngine(t, path, &fakeBroker{}, nil)
		if err := e.recordProactiveMC(rows[0]); err != nil {
			t.Fatal(err)
		}
		for name, source := range map[string]string{"journal.jsonl": path + ".mc.jsonl", "data.json": filepath.Join(path+".mc-data", rows[0].Input.DataID+".json")} {
			raw, err := os.ReadFile(source)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, name), raw, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestProactiveMCJournalBudgetRefusesInsteadOfGrowingUnbounded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	e := recoveryEngine(t, path, &fakeBroker{}, nil)
	f, err := os.Create(path + ".mc.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Truncate(64 << 20); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := e.recordProactiveMC(proactive.MCGate{Status: "NO_TRADE", Reason: "fixture"}); err == nil {
		t.Fatal("audit grew beyond its storage budget")
	}
}

func TestProactiveMCRefusalActualBrowser(t *testing.T) {
	node, script, output := os.Getenv("PM1_BROWSER_NODE"), os.Getenv("PM1_BROWSER_SCRIPT"), os.Getenv("PM1_BROWSER_OUTPUT")
	if node == "" || script == "" || output == "" {
		t.Skip("explicit isolated browser driver required")
	}
	br := &workflowTestBroker{cash: 10000}
	e := recoveryEngine(t, "", br, nil)
	cfg := proactive.DefaultCfg()
	cfg.MCSim = 100
	e.cfg.Proactive = proactive.NewIsolated(cfg)
	e.cfg.ProactiveCfg = &cfg
	at := time.Now()
	e.cfg.Proactive.BeginSession(at.In(time.FixedZone("MSK", 3*3600)).Format("2006-01-02"))
	r := proactiveMCReport(&cfg, mcRegressionBars(at, 10), 100, nil, .01, true, 0, proactive.MCObservation{Ticker: "SBER", AsOf: at, ObservedAt: at, IntervalMinutes: 5})
	if r.Status != "NO_TRADE" || r.Result.Available {
		t.Fatal("fixture invented a probability")
	}
	e.cfg.Proactive.NoteMCRefusal("SBER", at, r.Reason)
	d := newDashboard(nil, workflowTestSource{}, mandatoryChoiceIndicator{strategy.Hold}, &Portfolio{Deposit: 10000}, br, e.jn, e, "fixture", 5, 1, 2, 0, 0, 0, false, false, 0, 0, "")
	d.ctx = context.Background()
	d.tuneDataDir = t.TempDir()
	h := d.handler()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "read-only fixture", 405)
			return
		}
		h.ServeHTTP(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 55*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, script, server.URL, output)
	cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin"}
	raw, err := cmd.CombinedOutput()
	t.Log(string(raw))
	if err != nil {
		t.Fatal("actual MC refusal page", err)
	}
	br.mu.Lock()
	requests := br.requests
	br.mu.Unlock()
	if requests != 0 {
		t.Fatal("browser submitted an order")
	}
}
