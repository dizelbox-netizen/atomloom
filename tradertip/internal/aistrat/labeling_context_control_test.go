package aistrat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"testing"
	"time"
)

type labelingContextDelta struct {
	Row     int       `json:"row"`
	Ticker  string    `json:"ticker"`
	Time    time.Time `json:"time"`
	Old     float64   `json:"old"`
	Current float64   `json:"current"`
}

type labelingContextCase struct {
	Rows          int                    `json:"rows"`
	LegacySHA256  string                 `json:"legacySHA256"`
	CurrentSHA256 string                 `json:"currentSHA256"`
	Deltas        []labelingContextDelta `json:"deltas"`
}

func labelingContextFixture(t *testing.T, name string) labelingContextCase {
	t.Helper()
	raw, err := os.ReadFile("testdata/labeling-context-v2.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Schema                  string                         `json:"schema"`
		IndependentRowsChecked  int                            `json:"independentRowsChecked"`
		MaximumIndependentError float64                        `json:"maximumIndependentError"`
		Cases                   map[string]labelingContextCase `json:"cases"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil || fixture.Schema != "labeling-causal-session-context-v2" || fixture.IndependentRowsChecked != 436 || fixture.MaximumIndependentError != 0 {
		t.Fatal("independent causal session control unavailable", err)
	}
	value, ok := fixture.Cases[name]
	if !ok || value.Rows == 0 || len(value.Deltas) == 0 {
		t.Fatal("missing session control", name)
	}
	return value
}

// Both digests are required. Only the exact independently measured PosDay
// differences can bridge the causal-session correction and the preserved v1
// whole-record control. No target, price, indicator or ordering is normalized.
func labelingContextLegacyDigest(raw []byte, control labelingContextCase) (string, error) {
	// Numerical comparison only: preserve all independently pinned old values,
	// replacing exactly one known schema string per row, with no data migration.
	currentSchema := []byte(`"schema":"` + DenseFeatureSchema + `"`)
	oldSchema := []byte(`"schema":"dense_observation_v2"`)
	if bytes.Count(raw, currentSchema) != control.Rows || bytes.Contains(raw, oldSchema) {
		return "", fmt.Errorf("current declared share schema differs")
	}
	raw = bytes.ReplaceAll(raw, currentSchema, oldSchema)
	if trainingHash(raw) != control.CurrentSHA256 {
		return "", fmt.Errorf("v2 current dataset changed")
	}
	var rows []LabeledBar
	if err := json.Unmarshal(raw, &rows); err != nil || len(rows) != control.Rows {
		return "", fmt.Errorf("v2 row inventory differs")
	}
	seen := map[int]bool{}
	for _, delta := range control.Deltas {
		if delta.Row < 0 || delta.Row >= len(rows) || seen[delta.Row] || math.IsNaN(delta.Old) || math.IsNaN(delta.Current) || math.IsInf(delta.Old, 0) || math.IsInf(delta.Current, 0) || delta.Old < 0 || delta.Old > 1 || delta.Current < 0 || delta.Current > 1 {
			return "", fmt.Errorf("invalid documented session difference")
		}
		seen[delta.Row] = true
		row := &rows[delta.Row]
		if row.Ticker != delta.Ticker || !row.Bar.Time.Equal(delta.Time) || row.PosDay != delta.Current {
			return "", fmt.Errorf("session difference identity changed")
		}
		row.PosDay = delta.Old
	}
	legacy, err := json.Marshal(rows)
	if err != nil || trainingHash(legacy) != control.LegacySHA256 {
		return "", fmt.Errorf("undocumented change relative to preserved v1 control")
	}
	return trainingHash(legacy), nil
}

func labelingContextControlHash(t *testing.T, raw []byte, name string) string {
	t.Helper()
	digest, err := labelingContextLegacyDigest(raw, labelingContextFixture(t, name))
	if err != nil {
		t.Fatal(err)
	}
	return digest
}

func TestLabelingContextV2RejectsChangedRowsAndControls(t *testing.T) {
	s, _ := labelingWorkerFixture(t)
	if _, err := s.LabelAllAndRetrainContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	rows, err := s.LoadDatasetFromDisk(time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	base := labelingContextFixture(t, "base")
	if _, err := labelingContextLegacyDigest(raw, base); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"target", "indicator", "new_pos_day", "duplicate_delta", "old_pos_day", "time_identity", "unit_schema"} {
		t.Run(kind, func(t *testing.T) {
			var altered []LabeledBar
			if err := json.Unmarshal(raw, &altered); err != nil {
				t.Fatal(err)
			}
			control := base
			control.Deltas = append([]labelingContextDelta(nil), base.Deltas...)
			switch kind {
			case "unit_schema":
				altered[0].Observation.Schema = "dense_observation_v2"
			case "target":
				altered[0].Target++
			case "indicator":
				altered[0].Ind[0] += 1
			case "new_pos_day":
				altered[control.Deltas[0].Row].PosDay += .01
			case "duplicate_delta":
				control.Deltas = append(control.Deltas, control.Deltas[0])
			case "old_pos_day":
				control.Deltas[0].Old += .001
			case "time_identity":
				control.Deltas[0].Time = control.Deltas[0].Time.Add(time.Minute)
			}
			encoded, err := json.Marshal(altered)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := labelingContextLegacyDigest(encoded, control); err == nil {
				t.Fatal("changed control accepted", kind)
			}
		})
	}
}
