package executionprofile

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestProfileIntegrityUnavailableReasonsRoundTrip(t *testing.T) {
	for _, component := range []string{"experienceModel", "tuning", "adaptive"} {
		for _, reason := range []string{"snapshot_busy", "snapshot_invalid", "snapshot_unsupported"} {
			t.Run(component+"/"+reason, func(t *testing.T) {
				original, err := Build(Input{Artifacts: map[string][]byte{
					"configuration": configurationFixture(t, component),
				}, Issues: map[string]string{component: reason}})
				if err != nil {
					t.Fatal(err)
				}
				parsed, err := Parse(original.Artifact())
				if err != nil || parsed == nil {
					t.Fatal("a genuine unavailable component cannot be independently read", err)
				}
				if !reflect.DeepEqual(original.Info(), parsed.Info()) || string(original.Artifact()) != string(parsed.Artifact()) {
					t.Fatal("unavailable reason or required dependency changed")
				}
			})
		}
	}
}

func TestProfileIntegrityRequiresBooleanDeclarations(t *testing.T) {
	for _, section := range []string{"configuredComponents", "safetyLatches"} {
		names := []string{"adaptive", "tuning", "ai", "ai2", "forecastBuffer", "experienceModel"}
		if section == "safetyLatches" {
			names = []string{"experienceRequired", "tuningRequired", "adaptiveRequired"}
		}
		for _, name := range names {
			t.Run(section+"/"+name, func(t *testing.T) {
				var doc map[string]any
				if err := json.Unmarshal(configurationFixture(t), &doc); err != nil {
					t.Fatal(err)
				}
				doc[section].(map[string]any)[name] = nil
				raw, err := json.Marshal(doc)
				if err != nil {
					t.Fatal(err)
				}
				if got, err := Build(Input{Artifacts: map[string][]byte{"configuration": raw}}); err == nil || got != nil {
					t.Fatal("null safety declaration silently became false")
				}
			})
		}
	}
}

func TestProfileIntegrityExplicitFalseRemainsDifferentFromMissing(t *testing.T) {
	for _, component := range []string{"adaptive", "tuning", "ai", "ai2", "forecastBuffer", "experienceModel"} {
		var doc map[string]any
		if err := json.Unmarshal(configurationFixture(t), &doc); err != nil {
			t.Fatal(err)
		}
		flags := doc["configuredComponents"].(map[string]any)
		flags[component] = false
		raw, _ := json.Marshal(doc)
		snapshot, err := Build(Input{Artifacts: map[string][]byte{"configuration": raw}})
		if err != nil || snapshot == nil {
			t.Fatal("explicit false is a valid disabled state", component, err)
		}
		delete(flags, component)
		raw, _ = json.Marshal(doc)
		if snapshot, err := Build(Input{Artifacts: map[string][]byte{"configuration": raw}}); err == nil || snapshot != nil {
			t.Fatal("missing component became optional", component)
		}
	}
}
