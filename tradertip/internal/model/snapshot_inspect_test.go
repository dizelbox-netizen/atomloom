package model

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestSnapshotInspectionMatchesProducerWithoutAttachingModel(t *testing.T) {
	a, _, _, _ := snapshotModelFixture(t)
	s := mustModelSnapshot(t, a)
	info, err := InspectSnapshot(s.Artifact())
	if err != nil || !reflect.DeepEqual(info, s.Info()) {
		t.Fatal("inspection differs from frozen view", err)
	}
	empty, _ := NewAnalyzer("")
	empty.Rebuild(nil)
	view := mustModelSnapshot(t, empty)
	info, err = InspectSnapshot(view.Artifact())
	if err != nil || info.Usable || info.Trades != 0 {
		t.Fatal("empty dataset handling differs", err)
	}
}

func TestSnapshotInspectionRejectsMissingFieldsDimensionsAndEvidence(t *testing.T) {
	a, _, _, _ := snapshotModelFixture(t)
	s := mustModelSnapshot(t, a)
	for _, change := range []func(*snapshotArtifact){
		func(d *snapshotArtifact) { d.DatasetSHA256 = "" },
		func(d *snapshotArtifact) { d.Trades = 999 },
		func(d *snapshotArtifact) { d.FeatureSchemaVersion = 999 },
		func(d *snapshotArtifact) { d.Statistics.Global.Wins = d.Statistics.Global.N + 1 },
	} {
		var doc snapshotArtifact
		json.Unmarshal(s.Artifact(), &doc)
		change(&doc)
		raw, _ := json.Marshal(doc)
		if _, err := InspectSnapshot(raw); err == nil {
			t.Fatal("invalid or noncanonical model accepted")
		}
	}
	var doc snapshotArtifact
	json.Unmarshal(s.Artifact(), &doc)
	weights, _ := json.Marshal(doc.Net.W1)
	badDimensions := strings.Replace(string(s.Artifact()), `"W1":`+string(weights), `"W1":[]`, 1)
	if badDimensions == string(s.Artifact()) {
		t.Fatal("fixture did not alter dimensions")
	}
	if _, err := InspectSnapshot([]byte(badDimensions)); err == nil {
		t.Fatal("fixed-size array silently padded")
	}
	net, _ := json.Marshal(doc.Net)
	missingNet := strings.Replace(string(s.Artifact()), `"net":`+string(net)+`,`, "", 1)
	if missingNet == string(s.Artifact()) {
		t.Fatal("fixture did not remove weights")
	}
	if _, err := InspectSnapshot([]byte(missingNet)); err == nil {
		t.Fatal("missing weights silently defaulted")
	}
	if _, err := InspectSnapshot(append(s.Artifact(), '\n')); err == nil {
		t.Fatal("noncanonical artifact accepted")
	}
}
