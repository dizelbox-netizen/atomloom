package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/forecastbuffer"
	"tradertip/internal/strategy"
)

func bufferOriginFixture(t *testing.T) (*aistrat.AIStrategy, *aistrat.ForecastOrigin) {
	t.Helper()
	cfg := aistrat.DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	cfg.Reversal.Enabled = false
	ai := aistrat.NewAIStrategy(cfg, func(string) {})
	in := aistrat.ParametersInput{Ticker: "SBER", Day: dayMSK, At: atMin(12, 0)}
	for i := 0; i < 24; i++ {
		in.Bars = append(in.Bars, aistrat.BarRecord{Ticker: "SBER", Bar: aistrat.Bar{Time: atMin(10, 0).Add(time.Duration(i*5) * time.Minute), DurationMinutes: 5, Open: 100, High: 100, Low: 100, Close: 100, Volume: 1000}})
	}
	in.Recommendation = &aistrat.Recommendation{Ticker: "SBER", Action: "BUY", Price: 100, TargetPrice: 110, Time: in.At, DataAvailableAt: in.At, BarBegin: in.At.Add(-5 * time.Minute)}
	p, err := ai.SnapshotParameters()
	if err != nil {
		t.Fatal(err)
	}
	origin, err := p.CaptureForecastOrigin(in, in.At.Add(time.Second))
	if err != nil || origin.Plan() == nil || origin.Plan().Signal != "BUY" {
		t.Fatal("no synthetic original BUY control", err, origin)
	}
	return ai, origin
}

func TestForecastOriginBufferPersistsSelectedCalculationAndReplays(t *testing.T) {
	_, origin := bufferOriginFixture(t)
	b := newForecastBuffer()
	path := filepath.Join(t.TempDir(), "aibuf.json")
	b.SetStatePath(path)
	task := b.feedForecastOrigin(origin)
	if task == nil || task.forecastOrigin.ID() != origin.ID() {
		t.Fatal("origin not attached to native task")
	}
	if entry, _, _ := b.offerEntryObserved("SBER", origin.ReceivedAt().Add(-time.Nanosecond), true); entry.Offered {
		t.Fatal("entry before receipt")
	}
	b.save()
	restored := newForecastBuffer()
	restored.SetStatePath(path)
	restored.restore()
	entry, observation, err := restored.offerEntryObserved("SBER", task.EntryAt, true)
	if err != nil || !entry.Offered || observation.Origin != string(origin.Artifact()) {
		t.Fatal("restart lost selected origin", err, entry)
	}
	snapshot, err := forecastbuffer.Parse([]byte(observation.State))
	if err != nil {
		t.Fatal(err)
	}
	selected := snapshot.State().Tasks["SBER"]
	id, err := verifyBufferOrigin(selected, observation.Origin, origin.Parameters())
	if err != nil || id != origin.ID() {
		t.Fatal("original math/task binding failed", err)
	}
	if _, err := verifyBufferOrigin(selected, "", origin.Parameters()); err == nil {
		t.Fatal("origin omission accepted")
	}
	changed := *selected
	changed.Score += .01
	if _, err := verifyBufferOrigin(&changed, observation.Origin, origin.Parameters()); err == nil {
		t.Fatal("rehashable task projection substitution accepted")
	}
	copy := observation.Origin
	var wire map[string]json.RawMessage
	_ = json.Unmarshal([]byte(copy), &wire)
	wire["parametersID"] = json.RawMessage(`"wrong"`)
	altered, _ := json.Marshal(wire)
	if _, err := verifyBufferOrigin(selected, string(altered), origin.Parameters()); err == nil {
		t.Fatal("altered origin accepted")
	}
	if root := os.Getenv("TRADERTIP_BUFFER_ORIGIN_EXPORT"); root != "" {
		if err := os.MkdirAll(root, 0700); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(observation)
		for name, data := range map[string][]byte{"origin.json": origin.Artifact(), "state.json": snapshot.Artifact(), "observation.json": raw} {
			if err := os.WriteFile(filepath.Join(root, name), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestForecastOriginBufferCorruptionRefusesEntryKeepsProtectiveExit(t *testing.T) {
	_, origin := bufferOriginFixture(t)
	b := newForecastBuffer()
	task := b.feedForecastOrigin(origin)
	path := filepath.Join(t.TempDir(), "aibuf.json")
	b.SetStatePath(path)
	b.save()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var persisted forecastBufferJSON
	if json.Unmarshal(raw, &persisted) != nil {
		t.Fatal("fixture JSON")
	}
	p := persisted.Tasks["SBER"]
	p.Origin = `{"schema":"corrupted"}`
	persisted.Tasks["SBER"] = p
	raw, _ = json.Marshal(persisted)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	restored := newForecastBuffer()
	restored.SetStatePath(path)
	restored.restore()
	entry, observation, err := restored.offerEntryObserved("SBER", task.EntryAt, true)
	if err != nil || entry.Offered || entry.Issue != "buffer_forecast_origin_invalid" || observation.Origin != "" {
		t.Fatal("corrupt origin authorized entry", err, entry)
	}
	restored.setHeld(map[string]int{"SBER": 10})
	if exits := restored.exitActions(task.ExitAt, nil, nil); len(exits) != 1 || exits[0].IsBuy || exits[0].Shares != 10 {
		t.Fatal("origin error blocked protective exit", exits)
	}
	restored.save()
	retained, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(retained, []byte("corrupted")) {
		t.Fatal("damaged evidence silently removed", err)
	}
}

func TestForecastOriginBufferConcurrentFeedCaptureAndForeignSource(t *testing.T) {
	_, origin := bufferOriginFixture(t)
	b := newForecastBuffer()
	b.feedForecastOrigin(origin)
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 4; j++ {
				b.feedForecastOrigin(origin)
				_, observation, err := b.offerEntryObserved("SBER", atMin(12, 5), true)
				if err != nil || observation == nil {
					t.Error("concurrent capture failed", err)
				}
			}
		}()
	}
	wg.Wait()
	foreign := newForecastBuffer()
	foreign.feedPlanSrc("SBER", fcPlan("BUY", .99, 12*60+5, 15*60), atMin(12, 0), "ai2")
	if foreign.feedForecastOrigin(origin) != nil || foreign.tasks["SBER"].Source != "ai2" {
		t.Fatal("weaker origin replaced independent AI2 source")
	}
	foreign.tasks["SBER"].ValidUntil = atMin(13, 0)
	if _, _, _, offered := foreign.offerEntry("SBER", atMin(12, 5)); offered {
		t.Fatal("origin bypassed AI2 transient authority")
	}
}

func TestHistoricalForecastOriginConsumedDecisionAndComponentChecker(t *testing.T) {
	ai, origin := bufferOriginFixture(t)
	b := newForecastBuffer()
	task := b.feedForecastOrigin(origin)
	at := task.EntryAt
	a := decisionTestArguments()
	a.At = at
	a.Instruments["SBER"] = decisionInstrument{Lot: 10, Tick: .01, KnownAt: at.Add(-time.Hour), Source: "synthetic-test-only"}
	e := recoveryEngine(t, "", &fakeBroker{}, nil)
	e.cfg = a.Config
	e.SetAI(ai)
	e.SetForecastBuffer(b)
	profile, err := e.captureCandidateProfileAt(at)
	if err != nil {
		t.Fatal(err)
	}
	var trace bufferProviderTrace
	provider := historicalForecastTrace(t, ai, b, "SBER", at, &trace)
	if !provider.Fired || trace.Buffer == nil || trace.Buffer.Origin == "" {
		t.Fatal("selected provider did not capture original forecast")
	}
	doc := forecastConsumed{Schema: forecastConsumedSchema, RequestedAt: at, ReceivedAt: at.Add(time.Millisecond), Trace: trace, Result: provider}
	raw, _ := json.Marshal(doc)
	a.Quotes[0].StratsMap = map[string]float64{strategy.AIProgName: provider.Score}
	a.Quotes[0].StratsFired = map[string]bool{strategy.AIProgName: provider.Fired}
	a.Quotes[0].Strats = nil
	a.Quotes[0].forecastObservation = string(raw)
	a.Quotes[0].forecastObservationID = ai2ObservationHash(string(raw))
	a.Quotes[0].forecastParameters = trace.parameters
	rows, parameters, err := collectConsumedForecasts(a.Quotes)
	if err != nil {
		t.Fatal(err)
	}
	code := decisionParametersCode()
	_, envelope, err := observeDecision(a, code, func(string) int { return 10 }, decisionDependencies{}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	bindings, err := verifyConsumedForecasts(profile.Artifact(), envelope, rows, parameters, nil, at.Add(2*time.Millisecond))
	if err != nil || len(bindings) != 1 || bindings[0].OriginID != origin.ID() {
		t.Fatal("consumed decision lost origin binding", err)
	}
	traceRaw, _ := json.Marshal(trace)
	decisionRaw, _ := json.Marshal(envelope)
	bound, err := verifyForecastBufferBinding(profile.Artifact(), traceRaw, decisionRaw, code)
	if err != nil || bound.OriginID != origin.ID() || bound.FullProfileReady || bound.ExecutionAuthorized || bound.LiveApproved {
		t.Fatal("component checker origin/authority differs", err)
	}
	changed := doc
	changed.Trace.Buffer = &bufferEntryObservation{}
	*changed.Trace.Buffer = *doc.Trace.Buffer
	changed.Trace.Buffer.Origin = ""
	altered, _ := json.Marshal(changed)
	copyEnvelope := *envelope
	copyEnvelope.Input.Quotes = append([]decisionQuote(nil), envelope.Input.Quotes...)
	copyEnvelope.Input.Quotes[0].Trace.ForecastObservationID = ai2ObservationHash(string(altered))
	if _, err := verifyConsumedForecasts(profile.Artifact(), &copyEnvelope, []string{string(altered)}, parameters, nil, at.Add(2*time.Millisecond)); err == nil {
		t.Fatal("resealed receipt accepted omitted original forecast")
	}
	if root := os.Getenv("TRADERTIP_BUFFER_ORIGIN_EXPORT"); root != "" {
		result, _ := json.Marshal(bound)
		for name, data := range map[string][]byte{"profile.json": profile.Artifact(), "trace.json": traceRaw, "decision.json": decisionRaw, "consumed.json": raw, "parameters.json": []byte(trace.parameters), "binding.json": result} {
			if err := os.WriteFile(filepath.Join(root, name), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestForecastOriginBufferBudgetCannotEvictForeignSource(t *testing.T) {
	_, origin := bufferOriginFixture(t)
	b := newForecastBuffer()
	foreign := b.feedPlanSrc("SBER", fcPlan("BUY", .1, 12*60+5, 15*60), atMin(12, 0), "ai2")
	n := forecastBufferOriginMaxBytes/origin.ByteLen() + 1
	if n > 8192 {
		t.Fatal("quota fixture exceeds queue budget")
	}
	for i := 0; i < n; i++ {
		b.tasks[fmt.Sprintf("X%d", i)] = &aiBufTask{forecastOrigin: origin}
	}
	if b.feedForecastOrigin(origin) != nil || b.tasks["SBER"] != foreign {
		t.Fatal("quota failure evicted another source or accepted oversized queue")
	}
}

func TestForecastOriginTransientRefusalReleasesOnlyItsOwnRefreshSlot(t *testing.T) {
	b := newForecastBuffer()
	request, newer := atMin(12, 0), atMin(12, 1)
	b.lastFeed["SBER"] = newer
	b.lastFeed2["SBER"] = newer
	b.releaseForecastRefreshSlot("SBER", request)
	if !b.lastFeed["SBER"].Equal(newer) {
		t.Fatal("old refusal cleared newer reservation")
	}
	b.releaseForecastRefreshSlot("SBER", newer)
	if !b.lastFeed["SBER"].IsZero() || !b.lastFeed2["SBER"].Equal(newer) {
		t.Fatal("transient refusal retained its slot or cleared independent AI2 throttle")
	}
}
