package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"time"

	"tradertip/internal/executionprofile"
	"tradertip/internal/strategy"
	"tradertip/internal/strictjson"
)

type artifactModes struct {
	ComposeDefinition, ComposeObservation                            bool
	Strategy, Pipeline, At                                           string
	Definition, ExpectedDefinition, Observation, ExpectedObservation string
}

func (m artifactModes) used() bool {
	return m.ComposeDefinition || m.ComposeObservation || m.Strategy != "" || m.Pipeline != "" || m.At != "" || m.Definition != "" || m.ExpectedDefinition != "" || m.Observation != "" || m.ExpectedObservation != ""
}
func exactWrite(out io.Writer, raw []byte) error {
	n, err := out.Write(raw)
	if err != nil {
		return err
	}
	if n != len(raw) {
		return io.ErrShortWrite
	}
	return nil
}
func runArtifactMode(m artifactModes, sourcePath, expectedSource string, out io.Writer) error {
	count := 0
	for _, on := range []bool{m.ComposeDefinition, m.ComposeObservation, m.Definition != "", m.Observation != ""} {
		if on {
			count++
		}
	}
	if count != 1 {
		return fmt.Errorf("exactly one definition or observation mode required")
	}
	if m.ComposeDefinition || m.ComposeObservation {
		if sourcePath == "" || expectedSource == "" || m.Strategy == "" || m.Pipeline == "" || m.ExpectedDefinition != "" || m.ExpectedObservation != "" || m.ComposeDefinition && m.At != "" || m.ComposeObservation && m.At == "" {
			return fmt.Errorf("composition requires pinned profile, strategy, pipeline and explicit observation time only for observations")
		}
		raw, err := readRegular(sourcePath, executionprofile.MaxBytes)
		if err != nil {
			return err
		}
		source, err := executionprofile.Parse(raw)
		if err != nil {
			return err
		}
		if source.Info().ID != expectedSource {
			return fmt.Errorf("source profile identity mismatch")
		}
		raw, err = readRegular(m.Strategy, 1<<20)
		if err != nil {
			return err
		}
		parameters, err := strategy.ParseDefinition(raw)
		if err != nil {
			return err
		}
		raw, err = readRegular(m.Pipeline, 1<<20)
		if err != nil {
			return err
		}
		var fields map[string]json.RawMessage
		if strictjson.Check(raw) != nil || json.Unmarshal(raw, &fields) != nil || len(fields) != 5 {
			return fmt.Errorf("complete pipeline required")
		}
		for _, value := range fields {
			if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
				return fmt.Errorf("unknown pipeline value")
			}
		}
		var pipeline executionprofile.Pipeline
		d := json.NewDecoder(bytes.NewReader(raw))
		d.DisallowUnknownFields()
		if d.Decode(&pipeline) != nil {
			return fmt.Errorf("unknown pipeline field")
		}
		if m.ComposeDefinition {
			definition, err := executionprofile.CaptureDefinition(source, parameters, pipeline)
			if err != nil {
				return err
			}
			return exactWrite(out, definition.Artifact())
		}
		at, err := time.Parse(time.RFC3339Nano, m.At)
		if err != nil {
			return fmt.Errorf("explicit RFC3339Nano observation time required")
		}
		_, observation, err := executionprofile.CaptureObservation(source, parameters, pipeline, at)
		if err != nil {
			return err
		}
		return exactWrite(out, observation.Artifact())
	}
	if sourcePath != "" || expectedSource != "" || m.Strategy != "" || m.Pipeline != "" || m.At != "" {
		return fmt.Errorf("inspection cannot mix composition inputs")
	}
	if m.Definition != "" {
		if m.ExpectedDefinition == "" || m.ExpectedObservation != "" {
			return fmt.Errorf("independently expected definition identity required")
		}
		raw, err := readRegular(m.Definition, executionprofile.MaxBytes)
		if err != nil {
			return err
		}
		definition, err := executionprofile.ParseDefinition(raw)
		if err != nil {
			return err
		}
		if definition.Info().ID != m.ExpectedDefinition {
			return fmt.Errorf("definition identity mismatch")
		}
		return json.NewEncoder(out).Encode(struct {
			Status   string `json:"status"`
			ReadOnly bool   `json:"readOnly"`
			executionprofile.DefinitionInfo
		}{"VERIFIED_PARAMETERS_AND_FROZEN_MODELS", true, definition.Info()})
	}
	if m.ExpectedObservation == "" || m.ExpectedDefinition != "" {
		return fmt.Errorf("independently expected observation identity required")
	}
	raw, err := readRegular(m.Observation, executionprofile.ObservationMaxBytes)
	if err != nil {
		return err
	}
	_, observation, err := executionprofile.ParseObservation(raw)
	if err != nil {
		return err
	}
	if observation.Info().ID != m.ExpectedObservation {
		return fmt.Errorf("observation identity mismatch")
	}
	return json.NewEncoder(out).Encode(struct {
		Status   string `json:"status"`
		ReadOnly bool   `json:"readOnly"`
		executionprofile.ObservationInfo
	}{"VERIFIED_COMPONENT_STATE_ONLY", true, observation.Info()})
}
