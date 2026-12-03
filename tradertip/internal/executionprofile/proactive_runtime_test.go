package executionprofile

import (
	"encoding/json"
	"testing"
	"time"
	"tradertip/internal/proactive"
)

func proactiveRuntimeInput(t *testing.T, in Input, c *proactive.Controller) Input {
	t.Helper()
	var cfg map[string]json.RawMessage
	if e := json.Unmarshal(in.Artifacts["configuration"], &cfg); e != nil {
		t.Fatal(e)
	}
	raw, e := proactive.RuntimeNativeConfigArtifact(c.Config())
	if e != nil {
		t.Fatal(e)
	}
	cfg["activeProactiveConfig"] = raw
	raw, e = json.Marshal(cfg)
	if e != nil {
		t.Fatal(e)
	}
	in.Artifacts["configuration"] = raw
	s, e := c.TrySnapshotRuntime()
	if e != nil {
		t.Fatal(e)
	}
	in.Artifacts["proactive"] = s.Artifact()
	return in
}
func TestProactiveRuntimeStateAndRulesAreSeparate(t *testing.T) {
	input, parameters, pipeline := definitionFixture(t)
	c := proactive.NewIsolated(proactive.DefaultCfg())
	// Fill the same native field-name config used by an actual Engine capture.
	input = proactiveRuntimeInput(t, input, c)
	at := time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC)
	s, e := Build(input)
	if e != nil {
		t.Fatal(e)
	}
	d, o, e := CaptureObservation(s, parameters, pipeline, at)
	if e != nil {
		t.Fatal(e)
	}
	if _, e := ParseDefinition(d.Artifact()); e != nil {
		t.Fatal(e)
	}
	if _, _, e := ParseObservation(o.Artifact()); e != nil {
		t.Fatal(e)
	}
	c.OnEntry("SBER", nil)
	input = proactiveRuntimeInput(t, input, c)
	next, e := Build(input)
	if e != nil {
		t.Fatal(e)
	}
	other, obs, e := CaptureObservation(next, parameters, pipeline, at)
	if e != nil || other.Info().ID != d.Info().ID || obs.Info().ID == o.Info().ID || s.Info().ID == next.Info().ID || obs.Info().CompleteDecision || obs.Info().ExecutionAuthorized || other.Info().FullProfileReady {
		t.Fatal("state, rules or permission conflated", e)
	}
}
