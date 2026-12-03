package executionprofile

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
	"tradertip/internal/behavior"
)

func behaviorParametersInput(t *testing.T) Input {
	t.Helper()
	input, _, _ := definitionFixture(t)
	var cfg map[string]json.RawMessage
	if e := json.Unmarshal(input.Artifacts["configuration"], &cfg); e != nil {
		t.Fatal(e)
	}
	cfg["behaviorPassports"] = json.RawMessage(`{"SBER":{"ADR":0,"Character":"","Days":120,"Drawdowns":null,"First":"2023-01-01T00:00:00Z","Gaps":null,"Last":"2023-12-31T00:00:00Z","Momentum":0,"RangeMed":0,"StreakDn":null,"StreakUp":null,"Ticker":"SBER","VolMed":0,"Week":null}}`)
	cfg["behaviorPolicy"], _ = json.Marshal(behavior.PolicySnapshot())
	raw, e := json.Marshal(cfg)
	if e != nil {
		t.Fatal(e)
	}
	input.Artifacts["configuration"] = raw
	v, e := CaptureBehaviorParameters(raw)
	if e != nil {
		t.Fatal(e)
	}
	input.Artifacts["behavior"] = v.Artifact()
	return input
}
func TestBehaviorParametersProfileDefinitionAndObservation(t *testing.T) {
	in := behaviorParametersInput(t)
	source, e := Build(in)
	if e != nil {
		t.Fatal(e)
	}
	_, parameters, pipeline := definitionFixture(t)
	at := time.Date(2024, 1, 2, 10, 0, 0, 0, time.UTC)
	d, o, e := CaptureObservation(source, parameters, pipeline, at)
	if e != nil {
		t.Fatal(e)
	}
	if len(o.Info().Holds) != 2 || !strings.Contains(strings.Join(source.Info().MissingBindings, ","), "behavior_market_context_unbound") {
		t.Fatal("missing blockers", o.Info(), source.Info())
	}
	if parsed, e := Parse(source.Artifact()); e != nil || parsed.Info().ID != source.Info().ID {
		t.Fatal(e)
	}
	if parsed, e := ParseDefinition(d.Artifact()); e != nil || parsed.Info().ID != d.Info().ID {
		t.Fatal(e)
	}
	if parsed, observation, e := ParseObservation(o.Artifact()); e != nil || parsed.Info().ID != d.Info().ID || observation.Info().ID != o.Info().ID {
		t.Fatal(e)
	}
	if _, _, e := CaptureObservation(source, parameters, pipeline, at.AddDate(0, 0, -2)); e == nil {
		t.Fatal("future passport made historical observation")
	}
	if d.Info().FullProfileReady || d.Info().ExecutionAuthorized || o.Info().CompleteDecision {
		t.Fatal("parameters became authority")
	}
}
func TestBehaviorParametersBoundToExactConfiguration(t *testing.T) {
	in := behaviorParametersInput(t)
	changed := strings.Replace(string(in.Artifacts["configuration"]), `"Days":120`, `"Days":121`, 1)
	in.Artifacts["configuration"] = []byte(changed)
	if _, e := Build(in); e == nil {
		t.Fatal("different configuration accepted old passport artifact")
	}
	in = behaviorParametersInput(t)
	delete(in.Artifacts, "behavior")
	legacy, e := Build(in)
	if e != nil {
		t.Fatal(e)
	}
	if c := legacy.Info().Components[len(orderedComponents)-1]; c.State != "UNSUPPORTED" {
		t.Fatal("legacy adapter state rewritten", c)
	}
	if parsed, e := Parse(legacy.Artifact()); e != nil || parsed.Info().ID != legacy.Info().ID {
		t.Fatal("old artifact not readable", e)
	}
	in.Issues = map[string]string{"behavior": "snapshot_invalid"}
	blocked, e := Build(in)
	if e != nil {
		t.Fatal(e)
	}
	if c := blocked.Info().Components[len(orderedComponents)-1]; c.State != "UNAVAILABLE" || c.Issue != "snapshot_invalid" {
		t.Fatal(c)
	}
	if _, e := Parse(blocked.Artifact()); e != nil {
		t.Fatal(e)
	}
	disabled, _, _ := definitionFixture(t)
	v, e := CaptureBehaviorParameters(disabled.Artifacts["configuration"])
	if e != nil || v != nil {
		t.Fatal("disabled component captured", e)
	}
	disabled.Artifacts["behavior"] = behaviorParametersInput(t).Artifacts["behavior"]
	if _, e := Build(disabled); e == nil {
		t.Fatal("artifact enabled disabled component")
	}
}
