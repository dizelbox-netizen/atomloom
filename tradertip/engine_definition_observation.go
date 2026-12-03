package main

import (
	"fmt"
	"time"

	"tradertip/internal/executionprofile"
	"tradertip/internal/strategy"
)

// captureExecutionObservation is a detached diagnostic. Component captures are
// sequential, not an atomic market/broker/decision snapshot. It invokes no
// strategy, broker, publisher or mutable model training method.
// On projection failure the source remains inspectable, but no old definition
// or observation is substituted. A single explicit time governs availability.
func (e *Engine) captureExecutionObservation(ind *strategy.Set, pipeline executionprofile.Pipeline, at time.Time) (*executionprofile.Snapshot, *executionprofile.Definition, *executionprofile.Observation, error) {
	if at.IsZero() {
		return nil, nil, nil, fmt.Errorf("explicit capture time required")
	}
	source, err := e.captureCandidateProfileAt(at)
	if err != nil {
		return nil, nil, nil, err
	}
	parameters, err := ind.SnapshotDefinition()
	if err != nil {
		return source, nil, nil, err
	}
	definition, observation, err := executionprofile.CaptureObservation(source, parameters, pipeline, at)
	return source, definition, observation, err
}
