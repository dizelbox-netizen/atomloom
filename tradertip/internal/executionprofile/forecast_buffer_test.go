package executionprofile

import (
	"encoding/json"
	"testing"
	"time"
	"tradertip/internal/forecastbuffer"
)

func TestForecastBufferDefinitionIsStableAcrossQueueChanges(t *testing.T) {
	input, parameters, pipeline := definitionFixture(t, "forecastBuffer")
	at := time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC)
	first, e := forecastbuffer.Capture(forecastbuffer.State{})
	if e != nil {
		t.Fatal(e)
	}
	input.Artifacts["forecastBuffer"] = first.Artifact()
	source, e := Build(input)
	if e != nil {
		t.Fatal(e)
	}
	definition, observation, e := CaptureObservation(source, parameters, pipeline, at)
	if e != nil {
		t.Fatal(e)
	}
	state := first.State()
	state.Held["SBER"] = 10
	next, e := forecastbuffer.Capture(state)
	if e != nil {
		t.Fatal(e)
	}
	input.Artifacts["forecastBuffer"] = next.Artifact()
	changed, e := Build(input)
	if e != nil {
		t.Fatal(e)
	}
	other, obs, e := CaptureObservation(changed, parameters, pipeline, at)
	if e != nil || source.Info().ID == changed.Info().ID || definition.Info().ID != other.Info().ID || observation.Info().ID == obs.Info().ID {
		t.Fatal("state and rules conflated", e)
	}
	if _, _, e := ParseObservation(obs.Artifact()); e != nil {
		t.Fatal(e)
	}
	if _, e := ParseDefinition(other.Artifact()); e != nil {
		t.Fatal(e)
	}
	if other.Info().FullProfileReady || obs.Info().ExecutionAuthorized || obs.Info().CompleteDecision {
		t.Fatal("queue capture granted authority")
	}
	state.LastFeed["SBER"] = at.Add(time.Second)
	future, _ := forecastbuffer.Capture(state)
	input.Artifacts["forecastBuffer"] = future.Artifact()
	unavailable, _ := Build(input)
	if _, _, e := CaptureObservation(unavailable, parameters, pipeline, at); e == nil {
		t.Fatal("future feed accepted")
	}
}
func TestForecastBufferLegacyUnsupportedRemainsReadable(t *testing.T) {
	input, _, _ := definitionFixture(t, "forecastBuffer")
	old, e := Build(input)
	if e != nil {
		t.Fatal(e)
	}
	if _, e := Parse(old.Artifact()); e != nil {
		t.Fatal(e)
	}
	var doc document
	if json.Unmarshal(old.Artifact(), &doc) != nil {
		t.Fatal("decode")
	}
	for _, c := range doc.Components {
		if c.Name == "forecastBuffer" && c.State != "UNSUPPORTED" {
			t.Fatal(c)
		}
	}
	input.Issues = map[string]string{"forecastBuffer": "snapshot_busy"}
	busy, e := Build(input)
	if e != nil {
		t.Fatal(e)
	}
	if _, e := Parse(busy.Artifact()); e != nil {
		t.Fatal(e)
	}
}
