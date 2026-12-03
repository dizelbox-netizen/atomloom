package executionprofile

import (
	"testing"
	"time"
	"tradertip/internal/ai2runtime"
)

func TestAI2RuntimeDefinitionSeparatesForecastsFromRules(t *testing.T) {
	input, parameters, pipeline := definitionFixture(t, "ai2")
	state, e := ai2runtime.Capture(ai2runtime.Inputs{Policy: ai2runtime.BuiltinPolicy(.1), Display: `{"tickers":{}}`})
	if e != nil {
		t.Fatal(e)
	}
	input.Artifacts["ai2"] = state.Artifact()
	source, e := Build(input)
	if e != nil {
		t.Fatal(e)
	}
	at := time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC)
	d, o, e := CaptureObservation(source, parameters, pipeline, at)
	if e != nil {
		t.Fatal(e)
	}
	if _, e := ParseDefinition(d.Artifact()); e != nil {
		t.Fatal(e)
	}
	if _, _, e := ParseObservation(o.Artifact()); e != nil {
		t.Fatal(e)
	}
	changed, e := ai2runtime.Capture(ai2runtime.Inputs{Policy: ai2runtime.BuiltinPolicy(.1), Display: `{"tickers":{"SBER":{"direction":1}}}`})
	if e != nil {
		t.Fatal(e)
	}
	input.Artifacts["ai2"] = changed.Artifact()
	next, e := Build(input)
	if e != nil {
		t.Fatal(e)
	}
	other, obs, e := CaptureObservation(next, parameters, pipeline, at)
	if e != nil || other.Info().ID != d.Info().ID || source.Info().ID == next.Info().ID || obs.Info().ID == o.Info().ID || obs.Info().CompleteDecision || obs.Info().ExecutionAuthorized || other.Info().FullProfileReady {
		t.Fatal("state/rules/authority conflated", e)
	}
}
