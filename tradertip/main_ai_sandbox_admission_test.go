package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/broker"
	"tradertip/internal/strategy"
)

var admissionFixtureScope = aistrat.SandboxAccountScope{Broker: "tinkoff", Account: "00000000-0000-4000-8000-000000000001"}

// Synthetic, explicitly selected observation generation. This does not fit a
// model, authorize an order or claim an economic advantage for the fixture.
func selectAISandboxForTest(t *testing.T, ai *aistrat.AIStrategy, tickers ...string) {
	t.Helper()
	p, err := ai.SnapshotParameters()
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := ai.StageSandboxResearchCandidateContext(context.Background(), p.Artifact(), aistrat.SandboxCandidateOptions{Tickers: tickers, Classifier: p.Info().ClassifierTrained, Forecast: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ai.SelectSandboxCandidateContext(context.Background(), candidate.ID, "NONE", admissionFixtureScope); err != nil {
		t.Fatal(err)
	}
}

func bindAISandboxForTest(t *testing.T, ai *aistrat.AIStrategy, tickers ...string) {
	t.Helper()
	selectAISandboxForTest(t, ai, tickers...)
	if err := ai.LoadSandboxAdmissionContext(context.Background(), admissionFixtureScope); err != nil {
		t.Fatal(err)
	}
}

type admissionIdentityBroker struct {
	fakeBroker
	actualLive bool
	account    string
}

func (b *admissionIdentityBroker) Live() bool                { return b.actualLive }
func (b *admissionIdentityBroker) SelectedAccountID() string { return b.account }

func TestAIAdmissionBootstrapUsesActualSandboxIdentityOnly(t *testing.T) {
	for _, name := range []string{"sandbox", "live_flag", "sandbox_flag_absent", "actual_live", "account_mismatch", "account_absent", "wrong_broker", "identity_absent", "canceled"} {
		t.Run(name, func(t *testing.T) {
			cfg := aistrat.DefaultConfig()
			cfg.Storage.Path = t.TempDir()
			ai := aistrat.NewAIStrategy(cfg, nil)
			selectAISandboxForTest(t, ai, "SBER")
			b := &admissionIdentityBroker{account: admissionFixtureScope.Account}
			var actual broker.Broker = b
			kind, sandbox, live := "tinkoff", true, false
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch name {
			case "live_flag":
				live = true
			case "sandbox_flag_absent":
				sandbox = false
			case "actual_live":
				b.actualLive = true
			case "account_mismatch":
				b.account = "00000000-0000-4000-8000-000000000002"
			case "account_absent":
				b.account = ""
			case "wrong_broker":
				kind = "other"
			case "identity_absent":
				actual = &fakeBroker{}
			case "canceled":
				cancel()
			}
			err := loadAISandboxGeneration(ctx, ai, actual, kind, sandbox, live)
			if (err == nil) != (name == "sandbox") {
				t.Fatal("bootstrap ignored actual endpoint/account", name, err)
			}
			status := ai.SandboxAdmissionStatus()
			if (status.State == "bound_for_sandbox_observation") != (name == "sandbox") || status.ExecutionAuthorized || status.LiveApproved || b.buys+b.sells+b.cancels != 0 {
				t.Fatal("bootstrap changed broker or escalated authority", status)
			}
		})
	}
}

func TestAIAdmissionFreshResearchBuyCannotEnterEitherProvider(t *testing.T) {
	ai := staleAIProviderFixture(t)
	at := time.Now()
	end := at.Truncate(5 * time.Minute)
	var bars []aistrat.Bar
	for i := 0; i < 400; i++ {
		bars = append(bars, aistrat.Bar{Time: end.Add(time.Duration(i-400) * time.Minute), DurationMinutes: 1, Open: 100, High: 100.1, Low: 99.9, Close: 100, Volume: 1000})
	}
	if r := ai.ProcessCandlesAt("SBER", bars, 1, at); r == nil || !r.Trained || r.Action != "BUY" {
		t.Fatal("fresh unselected positive research control absent", r)
	}
	for _, capture := range []bool{false, true} {
		for _, r := range []strategy.Result{aiStrategySignal(ai, capture)("SBER"), aiProgSignal(ai, nil, capture)("SBER")} {
			if r.Fired || r.Score != 0 || r.Signal != strategy.Hold || len((&strategy.Set{}).ProviderIssuesFrom([]strategy.Result{r})) != 1 {
				t.Fatal("unselected research weights reached native provider", capture, r)
			}
		}
	}
}

func TestAIAdmissionUnboundBufferAndHistoricalRequestCannotBypassSelection(t *testing.T) {
	d := admissionDashboardFixture(t)
	at := time.Now()
	b := newForecastBuffer()
	entry := aistrat.ForecastTradePoint{Time: at.Format(time.RFC3339Nano), Price: 100, Action: "BUY", Kind: "entry"}
	exit := aistrat.ForecastTradePoint{Time: at.Add(time.Hour).Format(time.RFC3339Nano), Price: 105, Action: "SELL", Kind: "exit"}
	b.feedPlan("SBER", &aistrat.ForecastTradePlan{Signal: "BUY", Score: .8, Entry: entry, Exit: exit, Points: []aistrat.ForecastTradePoint{entry, exit}}, at.Add(-time.Second))
	if _, _, _, offered := b.offerEntry("SBER", at); !offered {
		t.Fatal("positive plain research-buffer control absent")
	}
	for _, capture := range []bool{false, true} {
		var result strategy.Result
		if capture {
			var trace bufferProviderTrace
			result = aiProgResultTraceAt(d.ai, b, "SBER", at, &trace)
		} else {
			result = aiProgResultAt(d.ai, b, "SBER", at)
		}
		if result.Fired || len((&strategy.Set{}).ProviderIssuesFrom([]strategy.Result{result})) != 1 {
			t.Fatal("plain research queue bypassed origin admission", capture, result)
		}
	}
	if _, err := d.ai.TradingParametersForTickerAt("SBER", at.Add(-time.Hour)); err == nil {
		t.Fatal("current selection authorized a request in the past")
	}
	result := aiProgResultAt(d.ai, nil, "SBER", at.Add(-time.Hour))
	if result.Fired || len((&strategy.Set{}).ProviderIssuesFrom([]strategy.Result{result})) != 1 {
		t.Fatal("historical request bypassed current bootstrap time", result)
	}
}

func admissionDashboardFixture(t *testing.T) *dashboard {
	t.Helper()
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	ai := aistrat.NewAIStrategy(cfg, nil)
	bindAISandboxForTest(t, ai, "SBER")
	return &dashboard{ai: ai, ctx: context.Background(), stocks: []Stock{{Ticker: "SBER", Name: "Synthetic SBER"}}}
}

func TestAIAdmissionStatusHTTPKeepsResearchAndSandboxSeparate(t *testing.T) {
	d := admissionDashboardFixture(t)
	w := httptest.NewRecorder()
	d.handler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/ai-strategy?view=status", nil))
	var response struct {
		Info aistrat.ModelInfo `json:"info"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.Info.SandboxAdmission.State != "bound_for_sandbox_observation" || response.Info.Scope != "RESEARCH_ONLY" || response.Info.EODRuns != 0 {
		t.Fatal("actual HTTP confused weights, training or selected generation", w.Code, w.Body.String())
	}
	if response.Info.SandboxAdmission.ExecutionAuthorized || response.Info.SandboxAdmission.LiveApproved || response.Info.SandboxAdmission.ValidatedOOS {
		t.Fatal("technical observation selection gained authority")
	}
}

func TestAIAdmissionActualStatusBrowser(t *testing.T) {
	node, script, output := os.Getenv("TRADERTIP_ADMISSION_NODE"), os.Getenv("TRADERTIP_ADMISSION_SCRIPT"), os.Getenv("TRADERTIP_ADMISSION_OUTPUT")
	if node == "" || script == "" || output == "" {
		t.Skip("explicit isolated admission browser environment required")
	}
	d := admissionDashboardFixture(t)
	handler := d.handler()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "read-only fixture", http.StatusMethodNotAllowed)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, script, server.URL, output)
	cmd.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "TMPDIR=/private/tmp"}
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("actual admission browser failed: %v\n%s", err, raw)
	}
	t.Log(string(raw))
	if d.ai.Trained() || d.ai.EODRuns() != 0 || d.ai.SandboxAdmissionStatus().ExecutionAuthorized {
		t.Fatal("read-only browser trained model or gained authority")
	}
}
