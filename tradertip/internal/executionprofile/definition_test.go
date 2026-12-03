package executionprofile

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"tradertip/internal/adaptation"
	"tradertip/internal/execution"
	"tradertip/internal/model"
	"tradertip/internal/risk"
	"tradertip/internal/strategy"
)

// A structural fixture; actual Engine capture is tested in the main package.
func definitionFixture(t *testing.T, enabled ...string) (Input, *strategy.DefinitionSnapshot, Pipeline) {
	t.Helper()
	var cfg map[string]any
	json.Unmarshal(configurationFixture(t, enabled...), &cfg)
	for _, key := range strings.Fields("intraday activeRules declaredRules declaredProactiveConfig behaviorPolicy aiResearchConfig observerContract intradayPolicy") {
		cfg[key] = nil
	}
	cfg["engine"] = map[string]any{"MinEntryScore": .5}
	cfg["fieldRoles"] = map[string]string{"MinEntryScore": "parameter"}
	cfg["regimeSizing"] = false
	cfg["ownerControls"] = map[string]bool{"manual": false, "short": false}
	cfg["risk"] = risk.Config{MaxPosShare: .05, PerTradeRisk: .01, MaxDailyLoss: .03}
	cfg["costs"] = execution.CostModel{}
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	p, err := strategy.NewSet(strategy.SetConfig{}).SnapshotDefinition()
	if err != nil {
		t.Fatal(err)
	}
	return Input{Artifacts: map[string][]byte{"configuration": raw}}, p, Pipeline{IntervalMinutes: 5, HistoryDays: 5, Universe: []string{"SBER", "LKOH"}}
}
func fixtureSource(t *testing.T, input Input) *Snapshot {
	t.Helper()
	s, err := Build(input)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
func adaptiveArtifact(t *testing.T, at time.Time, changed bool) []byte {
	t.Helper()
	s := adaptation.State{Day: at, DatasetSHA256: strings.Repeat("a", 64), Tickers: map[string]adaptation.Statistic{}, TickerResets: map[string]time.Time{}}
	if changed {
		s.Observations, s.Losses, s.LossStreak = 1, 1, 1
		s.LatestOutcomeAt = at
		s.NeedsRebuild = true
		s.Tickers["SBER"] = adaptation.Statistic{N: 1, PnL: -1}
	}
	v, err := adaptation.Capture(adaptation.Config{Streak: 1, Scale: .5, MinTrades: 1}, s)
	if err != nil {
		t.Fatal(err)
	}
	return v.Artifact()
}

func TestDefinitionStableUnderAdaptiveHistoryAndObservationChanges(t *testing.T) {
	at := time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC)
	input, parameters, pipeline := definitionFixture(t, "adaptive")
	input.Artifacts["adaptive"] = adaptiveArtifact(t, at, false)
	first, observation, err := CaptureObservation(fixtureSource(t, input), parameters, pipeline, at)
	if err != nil {
		t.Fatal(err)
	}
	input.Artifacts["adaptive"] = adaptiveArtifact(t, at, true)
	second, other, err := CaptureObservation(fixtureSource(t, input), parameters, pipeline, at)
	if err != nil {
		t.Fatal(err)
	}
	if first.Info().ID != second.Info().ID || observation.Info().ID == other.Info().ID || len(other.Info().Holds) != 1 {
		t.Fatal("rules and state are conflated")
	}
	_, later, err := CaptureObservation(fixtureSource(t, input), parameters, pipeline, at.Add(time.Minute))
	if err != nil || later.Info().ID == other.Info().ID {
		t.Fatal("observation time missing", err)
	}
	checked, err := ParseDefinition(first.Artifact())
	if err != nil || checked.Info().ID != first.Info().ID {
		t.Fatal("definition round trip", err)
	}
	checked, observed, err := ParseObservation(other.Artifact())
	if err != nil || checked.Info().ID != second.Info().ID || observed.Info().ID != other.Info().ID {
		t.Fatal("observation round trip", err)
	}
	if checked.Info().FullProfileReady || checked.Info().ExecutionAuthorized || observed.Info().CompleteDecision || observed.Info().LiveAuthorized || observed.Info().ExecutionAuthorized {
		t.Fatal("diagnostic received authority")
	}
	raw := first.Artifact()
	raw[0] = '!'
	info := first.Info()
	info.Components[0].ID = "edited"
	info.MissingBindings[0] = "edited"
	if first.Artifact()[0] != '{' || first.Info().Components[0].ID == "edited" || first.Info().MissingBindings[0] == "edited" {
		t.Fatal("definition does not own data")
	}
	o := other.Artifact()
	o[0] = '!'
	oi := other.Info()
	oi.Holds[0] = "edited"
	oi.MissingBindings[0] = "edited"
	if other.Artifact()[0] != '{' || other.Info().Holds[0] == "edited" || other.Info().MissingBindings[0] == "edited" {
		t.Fatal("observation does not own data")
	}
}

func TestDefinitionIdentityIncludesPipelineAndRejectsUnknownBindings(t *testing.T) {
	input, parameters, pipeline := definitionFixture(t)
	base, err := CaptureDefinition(fixtureSource(t, input), parameters, pipeline)
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*Pipeline){
		func(p *Pipeline) { p.IntervalMinutes++ }, func(p *Pipeline) { p.HistoryDays++ },
		func(p *Pipeline) { p.BuyBuffer = .1 }, func(p *Pipeline) { p.SellBuffer = .1 },
		func(p *Pipeline) { p.Universe = []string{"LKOH", "SBER"} },
	} {
		p := pipeline
		change(&p)
		other, err := CaptureDefinition(fixtureSource(t, input), parameters, p)
		if err != nil || other.Info().ID == base.Info().ID {
			t.Fatal("pipeline binding omitted", err)
		}
	}
	for _, p := range []Pipeline{{}, {IntervalMinutes: 5, HistoryDays: 1, Universe: []string{"SBER", "SBER"}}} {
		if _, err := CaptureDefinition(fixtureSource(t, input), parameters, p); err == nil {
			t.Fatal("invalid pipeline accepted")
		}
	}
	for _, name := range []string{"tuning", "adaptive", "experienceModel", "ai", "ai2", "forecastBuffer"} {
		in, params, p := definitionFixture(t, name)
		if _, err := CaptureDefinition(fixtureSource(t, in), params, p); err == nil {
			t.Fatal("unavailable or unsupported component omitted", name)
		}
	}
	s := strategy.NewSet(strategy.SetConfig{AISignal: func(string) strategy.Result { panic("must not evaluate") }})
	external, _ := s.SnapshotDefinition()
	if _, err := CaptureDefinition(fixtureSource(t, input), external, pipeline); err == nil {
		t.Fatal("external callback claimed as complete")
	}
}

func TestObservationRejectsFutureAdaptiveAndModelHistory(t *testing.T) {
	at := time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC)
	input, parameters, pipeline := definitionFixture(t, "adaptive")
	input.Artifacts["adaptive"] = adaptiveArtifact(t, at.Add(time.Second), true)
	if _, _, err := CaptureObservation(fixtureSource(t, input), parameters, pipeline, at); err == nil {
		t.Fatal("future adaptive state accepted")
	}
	input, parameters, pipeline = definitionFixture(t, "experienceModel")
	an, _ := model.NewAnalyzer("")
	view, err := an.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	input.Artifacts["experienceModel"] = view.Artifact()
	_, observed, err := CaptureObservation(fixtureSource(t, input), parameters, pipeline, at)
	if err != nil || len(observed.Info().Holds) != 1 || observed.Info().Holds[0] != "experience_model_unusable" {
		t.Fatal("unusable model hold missing", err)
	}
	if _, _, err := CaptureObservation(fixtureSource(t, input), parameters, pipeline, time.Time{}); err == nil {
		t.Fatal("missing time accepted")
	}
}

func TestDefinitionAndObservationRejectTamperingAndIncompleteFields(t *testing.T) {
	input, parameters, pipeline := definitionFixture(t)
	d, o, err := CaptureObservation(fixtureSource(t, input), parameters, pipeline, time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*definitionDocument){
		func(v *definitionDocument) { v.Components[0].State = "DISABLED" },
		func(v *definitionDocument) { v.Components[1].Artifact = "{}" },
		func(v *definitionDocument) { v.Components = v.Components[:8] },
		func(v *definitionDocument) { v.Strategy = "{}" },
		func(v *definitionDocument) { v.Pipeline.Universe = nil },
	} {
		var v definitionDocument
		json.Unmarshal(d.Artifact(), &v)
		change(&v)
		raw, _ := json.Marshal(v)
		if _, err := ParseDefinition(raw); err == nil {
			t.Fatal("forged definition accepted")
		}
	}
	for _, change := range []func(*observationDocument){
		func(v *observationDocument) { v.DefinitionID = strings.Repeat("a", 64) },
		func(v *observationDocument) { v.SourceProfileID = strings.Repeat("a", 64) },
		func(v *observationDocument) { v.Pipeline.BuyBuffer = .1 },
		func(v *observationDocument) { v.At = time.Time{} },
		func(v *observationDocument) { v.Strategy = "{}" },
	} {
		var v observationDocument
		json.Unmarshal(o.Artifact(), &v)
		change(&v)
		raw, _ := json.Marshal(v)
		if _, _, err := ParseObservation(raw); err == nil {
			t.Fatal("forged observation binding accepted")
		}
	}
	for _, raw := range [][]byte{
		append(d.Artifact(), '\n'), bytes.Replace(d.Artifact(), []byte(`"buyBuffer":0`), []byte(`"buyBuffer":null`), 1),
		bytes.Replace(d.Artifact(), []byte(`"buyBuffer":0,`), nil, 1), bytes.Replace(d.Artifact(), []byte(`"scope":`), []byte(`"executionAuthorized":true,"scope":`), 1),
	} {
		if _, err := ParseDefinition(raw); err == nil {
			t.Fatal("malformed definition accepted")
		}
	}
	for _, change := range []func(map[string]any){
		func(v map[string]any) { delete(v, "ownerControls") },
		func(v map[string]any) { v["ownerControls"].(map[string]any)["short"] = nil },
		func(v map[string]any) { v["risk"].(map[string]any)["MaxDailyLoss"] = nil },
		func(v map[string]any) { delete(v["costs"].(map[string]any), "CommissionPct") },
		func(v map[string]any) { v["extra"] = true },
	} {
		var cfg map[string]any
		json.Unmarshal(input.Artifacts["configuration"], &cfg)
		change(cfg)
		raw, _ := json.Marshal(cfg)
		in := Input{Artifacts: map[string][]byte{"configuration": raw}}
		source, err := Build(in)
		if err == nil {
			_, err = CaptureDefinition(source, parameters, pipeline)
		}
		if err == nil {
			t.Fatal("incomplete configuration accepted")
		}
	}
}
