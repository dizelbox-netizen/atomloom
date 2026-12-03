package main

import (
	"errors"
	"time"

	"tradertip/internal/aistrat"
	"tradertip/internal/behavior"
	"tradertip/internal/executionprofile"
	"tradertip/internal/proactive"
	"tradertip/internal/tune"
)

// captureCandidateProfile names a detached research composition, not an atomic
// broker/runtime observation or a publication. Configuration and frozen model
// pointers come from the same configuration capture. Mutable learning is never
// queried; a busy policy yields an explicitly unavailable component.
func (e *Engine) captureCandidateProfile() (*executionprofile.Snapshot, error) {
	return e.captureCandidateProfileAt(time.Now())
}

func (e *Engine) captureCandidateProfileAt(at time.Time) (*executionprofile.Snapshot, error) {
	if e == nil {
		return nil, errors.New("engine absent")
	}
	if !e.cycleMu.TryLock() {
		return nil, errors.New("cycle or restore active; component capture unavailable")
	}
	defer e.cycleMu.Unlock()
	return e.captureProfileComponentsAt(at)
}

// Callers that already own the cycle can capture the owned configuration and
// detached component snapshots without taking the cycle mutex again.
func (e *Engine) captureProfileComponentsAt(at time.Time) (*executionprofile.Snapshot, error) {
	configuration, err := e.captureConfiguration()
	if err != nil {
		return nil, err
	}
	input := executionprofile.Input{Artifacts: map[string][]byte{"configuration": configuration.Artifact()}, Issues: map[string]string{}}
	dependencies := configuration.dependencies
	if dependencies.proactive != nil {
		state, captureErr := dependencies.proactive.TrySnapshotRuntime()
		if captureErr != nil {
			input.Issues["proactive"] = "snapshot_invalid"
			if errors.Is(captureErr, proactive.ErrRuntimeBusy) {
				input.Issues["proactive"] = "snapshot_busy"
			}
		} else {
			input.Artifacts["proactive"] = state.Artifact()
		}
	}
	if dependencies.ai != nil {
		view, captureErr := dependencies.ai.SnapshotParameters()
		if captureErr != nil {
			input.Issues["ai"] = "snapshot_invalid"
			if errors.Is(captureErr, aistrat.ErrParametersBusy) {
				input.Issues["ai"] = "snapshot_busy"
			}
		} else {
			input.Artifacts["ai"] = view.Artifact()
		}
	}
	if dependencies.ai2 != nil {
		view, captureErr := dependencies.ai2.tryRuntimeSnapshot()
		if captureErr != nil {
			input.Issues["ai2"] = "snapshot_invalid"
			if errors.Is(captureErr, errAI2SnapshotBusy) {
				input.Issues["ai2"] = "snapshot_busy"
			}
		} else {
			input.Artifacts["ai2"] = view.Artifact()
		}
	}
	if dependencies.experience != nil {
		input.Artifacts["experienceModel"] = dependencies.experience.Artifact()
	}
	if dependencies.experienceIssue != "" {
		input.Issues["experienceModel"] = dependencies.experienceIssue
	}
	if decisionNonNil(dependencies.policy) {
		var view *tune.ExecutionSnapshot
		var captureErr error
		switch provider := dependencies.policy.(type) {
		case *tune.ExecutionSnapshot:
			view = provider
		case tune.TryExecutionSnapshotProvider:
			view, captureErr = provider.TrySnapshotExecution(dependencies.bases)
		default:
			input.Issues["tuning"] = "snapshot_unsupported"
		}
		if captureErr != nil {
			input.Issues["tuning"] = "snapshot_invalid"
			if errors.Is(captureErr, tune.ErrExecutionSnapshotBusy) {
				input.Issues["tuning"] = "snapshot_busy"
			}
		} else if view != nil {
			input.Artifacts["tuning"] = view.Artifact()
		}
	}
	if dependencies.adaptive != nil {
		view, captureErr := dependencies.adaptive.snapshot(at)
		if captureErr != nil {
			input.Issues["adaptive"] = "snapshot_invalid"
			if errors.Is(captureErr, errAdaptiveSnapshotBusy) {
				input.Issues["adaptive"] = "snapshot_busy"
			}
		} else {
			input.Artifacts["adaptive"] = view.Artifact()
		}
	}
	if view, err := executionprofile.CaptureBehaviorParameters(configuration.Artifact()); err != nil {
		input.Issues["behavior"] = "snapshot_invalid"
	} else if view != nil {
		runtime, captureErr := behavior.CaptureRuntimeWithContexts(view, dependencies.behavior, dependencies.behaviorContext)
		if captureErr != nil {
			input.Issues["behavior"] = "snapshot_invalid"
		} else {
			input.BehaviorRuntime = runtime
		}
	}
	if dependencies.forecast != nil {
		view, err := dependencies.forecast.trySnapshot()
		if err != nil {
			input.Issues["forecastBuffer"] = "snapshot_invalid"
			if errors.Is(err, errForecastBufferBusy) {
				input.Issues["forecastBuffer"] = "snapshot_busy"
			}
		} else {
			input.Artifacts["forecastBuffer"] = view.Artifact()
		}
	}
	return executionprofile.Build(input)
}
