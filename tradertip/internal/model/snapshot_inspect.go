package model

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"tradertip/internal/strictjson"
)

// InspectSnapshot checks exact canonical inference bytes. It neither creates
// a researcher nor attaches a model to execution. Data authenticity and OOS
// quality are deliberately outside this content inspection.
func InspectSnapshot(raw []byte) (SnapshotInfo, error) {
	if len(raw) == 0 || len(raw) > 8<<20 || strictjson.Check(raw) != nil {
		return SnapshotInfo{}, fmt.Errorf("invalid model artifact")
	}
	var state snapshotArtifact
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&state) != nil || state.Version != 1 || state.FeatureSchemaVersion != featureSchemaVersion ||
		state.TrainingPolicyVersion != trainingPolicyVersion && state.TrainingPolicyVersion != legacyTrainingPolicyVersion || state.Trades < 0 ||
		state.Statistics.ByTick == nil || state.Statistics.ByTickClean == nil || state.Statistics.Recent == nil {
		return SnapshotInfo{}, fmt.Errorf("invalid inference snapshot schema")
	}
	canonical, err := json.Marshal(state)
	if err != nil || !bytes.Equal(canonical, raw) {
		return SnapshotInfo{}, fmt.Errorf("model artifact missing fields, noncanonical or invalid dimensions")
	}
	if state.Trades == 0 && !state.LatestOutcomeAt.IsZero() {
		return SnapshotInfo{}, fmt.Errorf("empty model has outcome evidence")
	}
	if state.DatasetSHA256 != "" || state.Trades > 0 {
		digest, err := hex.DecodeString(state.DatasetSHA256)
		if err != nil || len(digest) != 32 || hex.EncodeToString(digest) != state.DatasetSHA256 || state.Trades > 0 && state.LatestOutcomeAt.IsZero() {
			return SnapshotInfo{}, fmt.Errorf("model training evidence missing")
		}
	}
	valid := func(s stat) bool { return s.N >= 0 && s.Wins >= 0 && s.Wins <= s.N }
	if !valid(state.Statistics.Global) || !valid(state.Statistics.GlobalClean) {
		return SnapshotInfo{}, fmt.Errorf("invalid model aggregates")
	}
	if state.Statistics.Global.N != state.Trades || state.Statistics.GlobalClean.N > state.Trades || len(state.Statistics.Recent) > min(state.Trades, maxStatTrades) {
		return SnapshotInfo{}, fmt.Errorf("inconsistent model observation counts")
	}
	for i, table := range []map[string]stat{state.Statistics.ByTick, state.Statistics.ByTickClean} {
		expected := state.Statistics.Global
		if i == 1 {
			expected = state.Statistics.GlobalClean
		}
		n, wins := 0, 0
		for ticker, value := range table {
			if strings.TrimSpace(ticker) == "" || !valid(value) || value.N > expected.N-n || value.Wins > expected.Wins-wins {
				return SnapshotInfo{}, fmt.Errorf("invalid model ticker aggregates")
			}
			n += value.N
			wins += value.Wins
		}
		if n != expected.N || wins != expected.Wins {
			return SnapshotInfo{}, fmt.Errorf("model aggregates do not reconcile")
		}
	}
	// Reuse the producer's exact metadata/usability semantics; this object has
	// no statistics backend and is never returned as an inference implementation.
	view := InferenceSnapshot{id: snapshotDigest(raw), state: state}
	return view.Info(), nil
}

func snapshotDigest(raw []byte) string {
	// Kept local to the model package to avoid importing a release authority.
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
