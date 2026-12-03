package model

import (
	"encoding/json"
	"testing"

	"tradertip/internal/trades"
)

func TestMLPRejectsIncompleteWeights(t *testing.T) {
	for _, field := range []string{"w1", "b1", "w2", "b2"} {
		t.Run(field, func(t *testing.T) {
			net := newMLP()
			before := *net
			data, _ := net.marshal()
			var payload map[string]json.RawMessage
			if err := json.Unmarshal(data, &payload); err != nil {
				t.Fatal(err)
			}
			delete(payload, field)
			bad, _ := json.Marshal(payload)
			if err := net.unmarshal(bad); err == nil {
				t.Fatalf("accepted checkpoint missing %s", field)
			}
			if *net != before {
				t.Fatal("failed load partially changed weights")
			}
		})
	}
}

func TestMLPRejectsTruncatedHiddenLayer(t *testing.T) {
	net := newMLP()
	data, _ := net.marshal()
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatal(err)
	}
	payload["w1"], _ = json.Marshal(net.W1[:nHidden-1])
	bad, _ := json.Marshal(payload)
	if err := net.unmarshal(bad); err == nil {
		t.Fatal("accepted truncated hidden layer")
	}
}

func TestCheckpointRejectsInconsistentProvenance(t *testing.T) {
	a, _ := NewAnalyzer("")
	a.Rebuild([]trades.Trade{mkWin("SBER")})
	weights, _ := a.net.marshal()
	for _, mutation := range []string{"hash", "counts", "negative_exclusion"} {
		t.Run(mutation, func(t *testing.T) {
			p := persisted{FeatureSchemaVersion: featureSchemaVersion, TrainingPolicyVersion: trainingPolicyVersion, NTr: a.nTr, History: a.history, Net: weights, Training: a.training.clone()}
			switch mutation {
			case "hash":
				p.Training.DatasetSHA256 = "wrong"
			case "counts":
				p.Training.InputRecords++
			case "negative_exclusion":
				p.Training.Excluded["duplicate"] = -1
				p.Training.InputRecords--
			}
			data, _ := json.Marshal(p)
			b, _ := NewAnalyzer("")
			if err := b.load(data); err == nil {
				t.Fatal("accepted corrupt training provenance")
			}
		})
	}
}
