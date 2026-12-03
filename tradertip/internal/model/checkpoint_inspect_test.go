package model

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCheckpointInspectionReadsPersistedResearcherWithoutMutation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "model.json")
	a, err := NewAnalyzer(path)
	if err != nil {
		t.Fatal(err)
	}
	a.Rebuild(nil)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	first, err := InspectCheckpoint(raw, time.Now())
	if err != nil || first.Records != 0 || first.SourceSHA256 != snapshotDigest(raw) || first.ExecutionAuthorized || first.TrainingEligible {
		t.Fatal(first, err)
	}
	second, err := InspectCheckpoint(raw, time.Now())
	if err != nil || second != first {
		t.Fatal("inspection is not stable", err)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(after) != string(raw) {
		t.Fatal("inspection changed checkpoint")
	}
	for _, kind := range []string{"duplicate", "unknown", "wrong-policy", "bad-net"} {
		t.Run(kind, func(t *testing.T) {
			var object map[string]json.RawMessage
			json.Unmarshal(raw, &object)
			body := append([]byte(nil), raw...)
			switch kind {
			case "duplicate":
				body = append([]byte(`{"nTr":99,`), raw[1:]...)
			case "unknown":
				object["unreviewed"] = json.RawMessage(`true`)
			case "wrong-policy":
				object["trainingPolicyVersion"] = json.RawMessage(`0`)
			case "bad-net":
				object["net"] = json.RawMessage(`{}`)
			}
			if kind != "duplicate" {
				body, _ = json.Marshal(object)
			}
			if _, err := InspectCheckpoint(body, time.Now()); err == nil {
				t.Fatal("invalid researcher checkpoint accepted")
			}
		})
	}
}
