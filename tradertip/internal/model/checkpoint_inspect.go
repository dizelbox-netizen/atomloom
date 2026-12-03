package model

import (
	"bytes"
	"encoding/json"
	"fmt"
	"time"

	"tradertip/internal/strictjson"
)

type CheckpointInspection struct {
	Schema              string `json:"schema"`
	SourceSHA256        string `json:"sourceSHA256"`
	WeightsSHA256       string `json:"weightsSHA256"`
	DatasetSHA256       string `json:"datasetSHA256"`
	Records             int    `json:"records"`
	NeedsRebuild        bool   `json:"needsRebuild"`
	TrainingEligible    bool   `json:"trainingEligible"`
	ExecutionAuthorized bool   `json:"executionAuthorized"`
	ValidatedOOS        bool   `json:"validatedOOS"`
	LiveApproved        bool   `json:"liveApproved"`
}

// Inspect the persisted researcher checkpoint, not an inference snapshot. The
// native reader reconstructs statistics only; it never trains, writes or attaches
// the temporary object to a trading engine. Its path and channels remain empty.
func InspectCheckpoint(raw []byte, at time.Time) (CheckpointInspection, error) {
	if at.IsZero() || len(raw) == 0 || len(raw) > 64<<20 || strictjson.Check(raw) != nil {
		return CheckpointInspection{}, fmt.Errorf("model checkpoint: JSON_TIME_OR_BUDGET")
	}
	var wire persisted
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&wire) != nil {
		return CheckpointInspection{}, fmt.Errorf("model checkpoint: FIELDS")
	}
	var temporary Analyzer
	if temporary.loadAt(raw, at) != nil {
		return CheckpointInspection{}, fmt.Errorf("model checkpoint: NATIVE_RESTORE_FAILED")
	}
	return CheckpointInspection{Schema: "experience-checkpoint-inspection-v1", SourceSHA256: snapshotDigest(raw), WeightsSHA256: snapshotDigest(wire.Net), DatasetSHA256: wire.Training.DatasetSHA256, Records: temporary.nTr, NeedsRebuild: temporary.needsRebuild}, nil
}
