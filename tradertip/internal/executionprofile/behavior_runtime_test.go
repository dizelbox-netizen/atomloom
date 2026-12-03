package executionprofile

import (
	"bytes"
	"testing"
	"time"
	"tradertip/internal/behavior"
)

func TestBehaviorRuntimeUnknownStateIsCapturedWithoutPermission(t *testing.T) {
	in := behaviorParametersInput(t)
	parameters, e := behavior.ParseParameters(in.Artifacts["behavior"])
	if e != nil {
		t.Fatal(e)
	}
	runtime, e := behavior.CaptureRuntime(parameters, nil)
	if e != nil {
		t.Fatal(e)
	}
	in.Artifacts["behavior"] = runtime.Artifact()
	source, e := Build(in)
	if e != nil {
		t.Fatal(e)
	}
	checked := Input{Artifacts: map[string][]byte{"configuration": in.Artifacts["configuration"]}, BehaviorRuntime: runtime}
	fromCapture, e := Build(checked)
	if e != nil || !bytes.Equal(source.Artifact(), fromCapture.Artifact()) {
		t.Fatal("verified capture differs from validation of the imported artifact", e)
	}
	if _, e = Build(Input{Artifacts: in.Artifacts, BehaviorRuntime: runtime}); e == nil {
		t.Fatal("two sources of behavior state were accepted")
	}
	_, p, pipeline := definitionFixture(t)
	definition, observation, e := CaptureObservation(source, p, pipeline, time.Date(2024, 1, 2, 10, 0, 0, 0, time.UTC))
	if e != nil {
		t.Fatal(e)
	}
	fromDefinition, fromObservation, e := CaptureObservation(fromCapture, p, pipeline, observation.Info().ObservedAt)
	if e != nil || !bytes.Equal(definition.Artifact(), fromDefinition.Artifact()) || !bytes.Equal(observation.Artifact(), fromObservation.Artifact()) {
		t.Fatal("verified capture changed the definition or observation", e)
	}
	if len(observation.Info().Holds) != 3 || observation.Info().CompleteDecision || definition.Info().ExecutionAuthorized {
		t.Fatal("unknown context became permission", observation.Info())
	}
	if _, _, e := ParseObservation(observation.Artifact()); e != nil {
		t.Fatal(e)
	}
	if _, e := ParseDefinition(definition.Artifact()); e != nil {
		t.Fatal(e)
	}
	old := in
	old.Artifacts = map[string][]byte{"configuration": in.Artifacts["configuration"], "behavior": parameters.Artifact()}
	before, e := Build(old)
	if e != nil {
		t.Fatal(e)
	}
	previous, e := CaptureDefinition(before, p, pipeline)
	if e != nil || previous.Info().ID != definition.Info().ID {
		t.Fatal("runtime changed immutable parameters", e)
	}
}
