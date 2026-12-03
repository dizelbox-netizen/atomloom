package main

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"tradertip/internal/executionprofile"
	"tradertip/internal/proactive"
)

func captureDecisionProactiveBefore(reader decisionProactive, at time.Time) (string, string) {
	controller, ok := reader.(*proactive.Controller)
	if !ok || controller == nil {
		return "", ""
	}
	state, err := controller.TrySnapshotRuntime()
	switch {
	case errors.Is(err, proactive.ErrRuntimeBusy):
		return "", "snapshot_busy"
	case err != nil:
		return "", "snapshot_invalid"
	case state.AvailableAt(at) != nil:
		return "", "snapshot_after_decision"
	}
	var buffer bytes.Buffer
	writer, err := gzip.NewWriterLevel(&buffer, gzip.BestSpeed)
	if err != nil {
		return "", "snapshot_compression_failed"
	}
	_, writeErr := writer.Write(state.Artifact())
	if closeErr := writer.Close(); writeErr != nil || closeErr != nil {
		return "", "snapshot_compression_failed"
	}
	return base64.StdEncoding.EncodeToString(buffer.Bytes()), ""
}

func readDecisionProactiveBefore(encoded string) (*proactive.RuntimeSnapshot, error) {
	if encoded == "" || len(encoded) > base64.StdEncoding.EncodedLen(proactive.RuntimeMaxBytes) {
		return nil, fmt.Errorf("invalid proactive decision snapshot size")
	}
	compressed, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(compressed) > proactive.RuntimeMaxBytes {
		return nil, fmt.Errorf("invalid proactive decision snapshot encoding")
	}
	buffer := bytes.NewReader(compressed)
	reader, err := gzip.NewReader(buffer)
	if err != nil {
		return nil, fmt.Errorf("invalid proactive decision snapshot: %w", err)
	}
	defer reader.Close()
	reader.Multistream(false)
	raw, err := io.ReadAll(io.LimitReader(reader, proactive.RuntimeMaxBytes+1))
	if err != nil || len(raw) > proactive.RuntimeMaxBytes || buffer.Len() != 0 {
		return nil, fmt.Errorf("proactive decision snapshot is damaged or exceeds its limit")
	}
	return proactive.ParseRuntime(raw)
}

// Replace one component with evidence already captured at consumption. Every
// other component remains byte-identical; Build derives all remaining blockers.
// No research service, current engine or deployment operation is queried here.
func replaceObservedProfileComponent(profile *executionprofile.Snapshot, name string, artifact []byte, issue string) (*executionprofile.Snapshot, error) {
	if profile == nil {
		return nil, fmt.Errorf("original parameter profile absent")
	}
	var wire struct {
		Components []struct{ Name, State, Artifact, Issue string }
	}
	if json.Unmarshal(profile.Artifact(), &wire) != nil {
		return nil, fmt.Errorf("original parameter components unavailable")
	}
	input := executionprofile.Input{Artifacts: map[string][]byte{}, Issues: map[string]string{}}
	for _, part := range wire.Components {
		if part.Artifact != "" {
			input.Artifacts[part.Name] = []byte(part.Artifact)
		}
		if part.State == "UNAVAILABLE" && part.Issue != "" {
			input.Issues[part.Name] = part.Issue
		}
	}
	delete(input.Artifacts, name)
	delete(input.Issues, name)
	if len(artifact) != 0 {
		input.Artifacts[name] = artifact
	}
	if issue != "" {
		input.Issues[name] = issue
	}
	return executionprofile.Build(input)
}
