package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/broker"
	"tradertip/internal/execution"
	"tradertip/internal/forecastbuffer"
	"tradertip/internal/researchstore"
	"tradertip/internal/strategy"
)

// Historical component-replay fixture. A current Sandbox selection cannot
// authorize a request in this fixture's past. Build explicit historical
// observations from the public research-origin API and the queue reader;
// production admission/provider integration is exercised by TestAIAdmission*
// and the actual current-cycle tests, independently of these verifier fixtures.
func historicalForecastTrace(t *testing.T, ai *aistrat.AIStrategy, b *forecastBuffer, ticker string, at time.Time, trace *bufferProviderTrace) strategy.Result {
	t.Helper()
	origin, err := ai.ResearchForecastOriginAt(at, ticker, at)
	if err != nil {
		t.Fatal("historical research origin unavailable", err)
	}
	p := origin.Parameters()
	source, err := p.ForecastSourceAt(at, ticker, at)
	if err != nil {
		t.Fatal(err)
	}
	*trace = bufferProviderTrace{At: at, Ticker: ticker, ParametersID: p.Info().ID, parameters: string(p.Artifact()), Source: &source}
	if source.Issue != "" {
		code := "provider_source_unavailable"
		if source.Issue == "forecast_inputs_after_request" {
			code = "provider_inputs_after_request"
		}
		return strategy.UnavailableProviderResult(strategy.AIProgName, code)
	}
	if b != nil {
		entry, observed, err := b.offerEntryObserved(ticker, at, true)
		if err != nil {
			t.Fatal(err)
		}
		trace.Buffer = observed
		if entry.Offered {
			return forecastEntryResult(entry)
		}
	}
	input := origin.Input()
	trace.Fallback = &input
	return forecastPlanResult(origin.Plan())
}

// Generated observations test the independent verifier, never financial edge.
func forecastBufferDecisionFixture(t *testing.T, kind string) ([]byte, []byte, []byte, decisionArguments, string) {
	t.Helper()
	d, day := webForecastAvailabilityFixture(t)
	at := day.Add(15 * time.Hour)
	if kind == "source-refusal" {
		at = day.Add(12 * time.Hour)
	}
	b := newForecastBuffer()
	plan := &aistrat.ForecastTradePlan{Signal: "BUY", Score: .8, Entry: aistrat.ForecastTradePoint{Time: at.Format(time.RFC3339)}, Exit: aistrat.ForecastTradePoint{Time: at.Add(time.Hour).Format(time.RFC3339)}, Reason: "synthetic fixture"}
	if kind != "fallback" {
		src := "ai"
		if strings.HasPrefix(kind, "ai2") {
			src = "ai2"
		}
		b.feedPlanSrc("SBER", plan, at.Add(-time.Minute), src)
		if src == "ai2" {
			b.tasks["SBER"].ValidUntil = at.Add(time.Minute)
			if kind == "ai2-offered" {
				b.tasks["SBER"].ai2Authority = func(time.Time) bool { return true }
			}
			if kind == "ai2-refused" {
				b.tasks["SBER"].ai2Authority = func(time.Time) bool { return false }
			}
			if kind == "ai2-expired" {
				b.tasks["SBER"].ValidUntil = at
			}
		}
	}
	broker := &fakeBroker{}
	e := recoveryEngine(t, "", broker, nil)
	a := decisionTestArguments()
	a.At = at
	e.cfg = a.Config
	e.SetAI(d.ai)
	e.SetForecastBuffer(b)
	source, err := e.captureCandidateProfileAt(at)
	if err != nil {
		t.Fatal(err)
	}
	var trace bufferProviderTrace
	provider := historicalForecastTrace(t, d.ai, b, "SBER", at, &trace)
	a.Quotes[0].StratsMap = map[string]float64{strategy.AIProgName: provider.Score}
	a.Quotes[0].StratsFired = map[string]bool{strategy.AIProgName: provider.Fired}
	a.Quotes[0].Strats = make([]float64, strategy.NStrategies)
	a.Quotes[0].Strats[12] = provider.Score
	a.Instruments["SBER"] = decisionInstrument{Lot: 10, Tick: .01, KnownAt: at.Add(-time.Hour), Source: "synthetic-test-only"}
	code := os.Getenv("TRADERTIP_FORECAST_BUFFER_CODE_ID")
	if code == "" {
		code = decisionTestCode
	}
	_, envelope, err := observeDecision(a, code, func(string) int { return 10 }, decisionDependencies{}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	observation, err := json.Marshal(trace)
	if err != nil {
		t.Fatal(err)
	}
	if broker.buys+broker.sells+broker.cancels != 0 {
		t.Fatal("research touched broker")
	}
	return source.Artifact(), observation, raw, a, code
}

func TestHistoricalForecastBufferDecisionChain(t *testing.T) {
	for _, kind := range []string{"offered", "source-refusal", "fallback", "ai2-offered", "ai2-refused", "ai2-unobserved", "ai2-expired"} {
		t.Run(kind, func(t *testing.T) {
			profile, trace, decision, _, code := forecastBufferDecisionFixture(t, kind)
			var result forecastBufferBinding
			for repeat := 0; repeat < 2; repeat++ {
				var err error
				result, err = verifyForecastBufferBinding(profile, trace, decision, code)
				if err != nil {
					t.Fatal(err)
				}
			}
			branch := "live_forecast_fallback"
			if kind == "offered" || kind == "ai2-offered" {
				branch = "buffer"
			}
			if kind == "source-refusal" {
				branch = "source_refusal"
			}
			if result.Branch != branch || !result.ComponentOnly || !result.ReadOnly || result.FullProfileReady || result.IndependentlyAttested || result.ValidatedOOS || result.ExecutionAuthorized || result.LiveApproved {
				t.Fatal(result)
			}
			if folder := os.Getenv("TRADERTIP_FORECAST_BUFFER_EXPORT"); folder != "" {
				if err := os.MkdirAll(folder, 0700); err != nil {
					t.Fatal(err)
				}
				answer, _ := json.Marshal(result)
				for suffix, raw := range map[string][]byte{"profile.json": profile, "trace.json": trace, "decision.json": decision, "result.json": answer} {
					if err := os.WriteFile(filepath.Join(folder, kind+"-"+suffix), raw, 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
		})
	}
}

func TestForecastBufferBindingRejectsConsistentForeignDecision(t *testing.T) {
	profile, trace, _, args, code := forecastBufferDecisionFixture(t, "offered")
	args.Quotes[0].StratsMap[strategy.AIProgName] = .1
	args.Quotes[0].Strats[12] = .1
	_, envelope, err := observeDecision(args, code, func(string) int { return 10 }, decisionDependencies{}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(envelope)
	if _, err := replayDecisionEnvelope(raw, code); err != nil {
		t.Fatal("inconsistent negative control", err)
	}
	if _, err := verifyForecastBufferBinding(profile, trace, raw, code); err == nil {
		t.Fatal("foreign provider accepted")
	}
}

func TestForecastBufferBindingRejectsTraceSubstitution(t *testing.T) {
	profile, raw, decision, _, code := forecastBufferDecisionFixture(t, "offered")
	for _, kind := range []string{"clock", "source", "buffer", "result", "unstable", "fallback", "ticker", "code"} {
		t.Run(kind, func(t *testing.T) {
			var trace bufferProviderTrace
			if err := json.Unmarshal(raw, &trace); err != nil {
				t.Fatal(err)
			}
			expectedCode := code
			switch kind {
			case "clock":
				trace.At = trace.At.Add(time.Second)
			case "source":
				trace.Source.Issue = "forecast_inputs_after_request"
			case "buffer":
				trace.Buffer.State = strings.Replace(trace.Buffer.State, `"score":0.8`, `"score":0.1`, 1)
			case "result":
				trace.Buffer.Result.Score = .1
			case "unstable":
				trace.Buffer.Stable = false
			case "fallback":
				trace.Fallback = &aistrat.ParametersInput{}
			case "ticker":
				trace.Ticker = "GAZP"
			case "code":
				expectedCode = strings.Repeat("c", 64)
			}
			changed, _ := json.Marshal(trace)
			if _, err := verifyForecastBufferBinding(profile, changed, decision, expectedCode); err == nil {
				t.Fatal("substitution accepted")
			}
		})
	}
}

func TestForecastBufferCLIRequiresIndependentPins(t *testing.T) {
	profile, trace, decision, _, code := forecastBufferDecisionFixture(t, "offered")
	dir := t.TempDir()
	args := []string{}
	for _, file := range []struct {
		name string
		raw  []byte
	}{{"profile", profile}, {"trace", trace}, {"decision", decision}} {
		path := filepath.Join(dir, file.name+".json")
		if err := os.WriteFile(path, file.raw, 0600); err != nil {
			t.Fatal(err)
		}
		args = append(args, "--"+file.name, path, "--expected-"+file.name+"-sha256", researchstore.Hash(file.raw))
	}
	args = append(args, "--code-sha256", code)
	var out, stderr bytes.Buffer
	if err := runForecastBufferCheck(args, &out, &stderr); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]string{{}, {"--trade"}, {"--live"}, args[:len(args)-2], append(append([]string{}, args...), "extra")} {
		out.Reset()
		stderr.Reset()
		if err := runForecastBufferCheck(bad, &out, &stderr); err == nil || out.Len() != 0 {
			t.Fatal("invalid CLI accepted", bad)
		}
	}
	args[3] = strings.Repeat("b", 64)
	out.Reset()
	if err := runForecastBufferCheck(args, &out, &stderr); err == nil || out.Len() != 0 {
		t.Fatal("foreign input pin accepted")
	}
}

func TestForecastBufferReceiptPersistenceAndBusySnapshot(t *testing.T) {
	b := newForecastBuffer()
	request, received := atMin(10, 0), atMin(12, 1)
	b.feedPlanSrcReceived("SBER", fcPlan("BUY", .8, 12*60, 15*60), request, received, "ai")
	if _, _, _, ok := b.offerEntry("SBER", atMin(12, 0)); ok {
		t.Fatal("offer preceded receipt")
	}
	if _, _, _, ok := b.offerEntry("SBER", received); !ok {
		t.Fatal("receipt control refused")
	}
	b.SetStatePath(filepath.Join(t.TempDir(), "buffer.json"))
	b.save()
	restored := newForecastBuffer()
	restored.SetStatePath(b.path)
	restored.restore()
	if !restored.tasks["SBER"].AvailableAt.Equal(received) {
		t.Fatal("receipt lost")
	}
	if _, _, _, ok := restored.offerEntry("SBER", atMin(12, 0)); ok {
		t.Fatal("restore backdated receipt")
	}
	b.mu.Lock()
	_, err := b.trySnapshot()
	b.mu.Unlock()
	if err != errForecastBufferBusy {
		t.Fatal("busy capture blocked or silently succeeded", err)
	}
}

func TestForecastBufferAuthorityOutsideLockAndReplacementRefused(t *testing.T) {
	b := newForecastBuffer()
	b.feedPlanSrc("SBER", fcPlan("BUY", .8, 12*60, 15*60), atMin(10, 0), "ai2")
	b.tasks["SBER"].ValidUntil = atMin(13, 0)
	b.tasks["SBER"].ai2Authority = func(time.Time) bool {
		if !b.mu.TryLock() {
			t.Fatal("authority called under buffer lock")
		}
		b.mu.Unlock()
		b.feedPlanSrc("SBER", fcPlan("BUY", .9, 12*60, 15*60), atMin(11, 0), "ai2")
		return true
	}
	entry, observation, err := b.offerEntryObserved("SBER", atMin(12, 0), true)
	if err != nil || entry.Offered || entry.Issue != "buffer_changed_during_check" || observation.Stable {
		t.Fatal(entry, observation, err)
	}
	if b.tasks["SBER"].ai2Authority != nil {
		t.Fatal("replacement inherited authority")
	}
}

func TestForecastBufferOlderHoldCannotEraseFreshPlan(t *testing.T) {
	b := newForecastBuffer()
	b.feedPlan("SBER", fcPlan("BUY", .8, 14*60, 15*60), atMin(11, 0))
	b.feedPlanSrcReceived("SBER", &aistrat.ForecastTradePlan{Signal: "HOLD"}, atMin(10, 0), atMin(12, 0), "ai")
	if b.tasks["SBER"] == nil || b.tasks["SBER"].Score != .8 || !b.lastFeed["SBER"].Equal(atMin(11, 0)) {
		t.Fatal("stale hold erased fresh plan")
	}
}

func TestForecastBufferActualDashboardBrowser(t *testing.T) {
	node, script, output := os.Getenv("FB1_BROWSER_NODE"), os.Getenv("FB1_BROWSER_SCRIPT"), os.Getenv("FB1_BROWSER_OUTPUT")
	if node == "" || script == "" || output == "" {
		t.Skip("explicit isolated browser driver required")
	}
	br := &workflowTestBroker{cash: 10000}
	journal := broker.NewJournal("")
	e := newExecutionTestEngine(EngineConfig{Manual: true, MaxShare: .1}, br, journal, nil, execution.CostModel{}, false)
	b := newForecastBuffer()
	at := time.Now()
	for _, item := range []struct {
		ticker, source string
		entry          time.Time
	}{{"SBER", "ai2", at.Add(-time.Minute)}, {"GAZP", "ai2", at.Add(-time.Minute)}, {"LKOH", "ai", at.Add(10 * time.Minute)}, {"ROSN", "ai", at.Add(-time.Minute)}} {
		b.feedPlanSrc(item.ticker, &aistrat.ForecastTradePlan{Signal: "BUY", Score: .8, Entry: aistrat.ForecastTradePoint{Time: item.entry.Format(time.RFC3339)}, Exit: aistrat.ForecastTradePoint{Time: at.Add(time.Hour).Format(time.RFC3339)}}, at.Add(-2*time.Minute), item.source)
		if item.source == "ai2" {
			b.tasks[item.ticker].ValidUntil = at.Add(time.Hour)
		}
	}
	b.tasks["SBER"].ValidUntil = at.Add(-time.Second)
	b.tasks["SBER"].ai2Authority = func(time.Time) bool { t.Error("UI must never invoke authority callback"); return true }
	e.SetForecastBuffer(b)
	d := newDashboard(nil, workflowTestSource{}, mandatoryChoiceIndicator{strategy.Hold}, &Portfolio{Deposit: 10000}, br, journal, e, "fixture", 5, 1, 2, 0, 0, 0, false, false, 0, 0, "")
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
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, node, script, server.URL, output)
	command.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin"}
	raw, err := command.CombinedOutput()
	t.Log(string(raw))
	if err != nil {
		t.Fatal("actual forecast-buffer dashboard", err)
	}
	br.mu.Lock()
	requests := br.requests
	br.mu.Unlock()
	if requests != 0 {
		t.Fatal("browser submitted an order")
	}
}

func TestForecastBufferIndependentTransitionAndReductionVectors(t *testing.T) {
	at := atMin(12, 0)
	initial, err := forecastbuffer.Capture(forecastbuffer.State{})
	if err != nil {
		t.Fatal(err)
	}
	plan := func(score float64) *forecastbuffer.Plan {
		return &forecastbuffer.Plan{Signal: "BUY", Score: score, Entry: at.Add(time.Hour).Format(time.RFC3339), Exit: at.Add(2 * time.Hour).Format(time.RFC3339), Reason: "synthetic transition"}
	}
	type vector struct {
		Before   string               `json:"before"`
		Plan     *forecastbuffer.Plan `json:"plan"`
		Request  time.Time            `json:"request"`
		Received time.Time            `json:"received"`
		Source   string               `json:"source"`
		After    string               `json:"after"`
		Step     forecastbuffer.Feed  `json:"step"`
	}
	steps := []vector{}
	state := initial
	for _, item := range []struct {
		p                 *forecastbuffer.Plan
		request, received time.Time
		source            string
	}{
		{plan(.8), at, at.Add(10 * time.Second), "ai"},
		{plan(.9), at.Add(-time.Minute), at.Add(20 * time.Second), "ai"},
		{&forecastbuffer.Plan{Signal: "HOLD"}, at.Add(-time.Minute), at.Add(30 * time.Second), "ai"},
		{plan(.2), at.Add(time.Minute), at.Add(time.Minute), "ai2"},
		{plan(.9), at.Add(2 * time.Minute), at.Add(2 * time.Minute), "ai2"},
		{&forecastbuffer.Plan{Signal: "HOLD"}, at.Add(3 * time.Minute), at.Add(3 * time.Minute), "ai"},
		{nil, at.Add(4 * time.Minute), at.Add(4 * time.Minute), "ai2"},
		{&forecastbuffer.Plan{Signal: "BUY", Issue: "future"}, at.Add(5 * time.Minute), at.Add(5 * time.Minute), "ai2"},
		{plan(.8), at.Add(6 * time.Minute), at.Add(6*time.Minute - time.Second), "ai"},
		{plan(.8), at.Add(7 * time.Minute), at.Add(7 * time.Minute), "ai"},
	} {
		next, step, err := state.Feed("SBER", item.p, item.request, item.received, item.source)
		if err != nil {
			t.Fatal(err)
		}
		steps = append(steps, vector{string(state.Artifact()), item.p, item.request, item.received, item.source, string(next.Artifact()), step})
		state = next
	}
	task := state.State().Tasks["SBER"]
	type entryVector struct {
		Task      *forecastbuffer.Task `json:"task"`
		Held      int                  `json:"held"`
		At        time.Time            `json:"at"`
		Authority *bool                `json:"authority"`
		Result    forecastbuffer.Entry `json:"result"`
	}
	entries := []entryVector{}
	for _, stamp := range []time.Time{at.Add(time.Hour - time.Nanosecond), at.Add(time.Hour), at.Add(time.Hour + 45*time.Minute), at.Add(time.Hour + 45*time.Minute + time.Nanosecond)} {
		for _, held := range []int{0, 10} {
			entries = append(entries, entryVector{task, held, stamp, nil, forecastbuffer.EntryFor(task, held, stamp, nil)})
		}
	}
	type exitVector struct {
		Task    *forecastbuffer.Task `json:"task"`
		Held    int                  `json:"held"`
		At      time.Time            `json:"at"`
		Price   float64              `json:"price"`
		Average float64              `json:"average"`
		Result  *forecastbuffer.Exit `json:"result"`
	}
	exits := []exitVector{}
	for _, signal := range []string{"BUY", "SELL"} {
		copy := *task
		copy.Signal = signal
		copy.Source = "ai2"
		copy.ValidUntil = at.Add(time.Minute)
		for _, held := range []int{-5, 0, 10} {
			for _, price := range []float64{99, 100, 101} {
				stamp := at.Add(2 * time.Hour)
				exits = append(exits, exitVector{&copy, held, stamp, price, 100, forecastbuffer.ExitFor("SBER", &copy, held, stamp, price, 100)})
			}
		}
	}
	if folder := os.Getenv("TRADERTIP_FORECAST_BUFFER_EXPORT"); folder != "" {
		if err := os.MkdirAll(folder, 0700); err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(struct {
			Steps   []vector      `json:"steps"`
			Entries []entryVector `json:"entries"`
			Exits   []exitVector  `json:"exits"`
		}{steps, entries, exits})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, "state-vectors.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
