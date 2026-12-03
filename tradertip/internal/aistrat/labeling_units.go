package aistrat

import (
	"context"
	"encoding/json"
	"fmt"
)

type relabelFittingDay struct {
	Schema string   `json:"schema"`
	Chunks []string `json:"chunks"`
}

func relabelFileProgress(stage *fullRelabelStage) (done, total int) {
	for i, day := range stage.Days {
		n := len(stage.Catalog[day])
		total += n
		if i < stage.Done {
			done += n
		}
	}
	return done + stage.NextTicker, total
}

// Small immutable chunk indexes preserve the old day/ticker row order.
func appendRelabelFittingChunk(ctx context.Context, cfg Config, stage *fullRelabelStage, day, labelID string, rows []LabeledBar) error {
	chunks := relabelFittingDay{Schema: "full-relabel-fitting-day-v1", Chunks: []string{}}
	if id := stage.FitRows[day]; id != "" {
		raw, err := trainingBlobContext(ctx, cfg, id)
		if err != nil {
			return err
		}
		if trainingJSON(raw, &chunks) != nil || chunks.Schema != "full-relabel-fitting-day-v1" || chunks.Chunks == nil {
			return fmt.Errorf("invalid staged fitting chunk index")
		}
	}
	var value any = rows
	if chunk, err := compactRelabelFittingChunk(ctx, labelID, rows); err != nil {
		return err
	} else if chunk != nil {
		value = chunk
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	id, err := putTrainingBlobContext(ctx, cfg, raw)
	if err != nil {
		return err
	}
	chunks.Chunks = append(chunks.Chunks, id)
	raw, err = json.Marshal(chunks)
	if err != nil {
		return err
	}
	stage.FitRows[day], err = putTrainingBlobContext(ctx, cfg, raw)
	return err
}

func relabelFittingChunks(ctx context.Context, cfg Config, stage *fullRelabelStage, id string) ([]string, error) {
	if stage.Schema == "full-relabel-stage-v1" {
		return []string{id}, nil
	}
	raw, err := trainingBlobContext(ctx, cfg, id)
	if err != nil {
		return nil, err
	}
	var day relabelFittingDay
	if trainingJSON(raw, &day) != nil || day.Schema != "full-relabel-fitting-day-v1" || day.Chunks == nil || len(day.Chunks) > 100000 {
		return nil, fmt.Errorf("invalid staged fitting day")
	}
	for _, id := range day.Chunks {
		if !trainingDigest(id) {
			return nil, fmt.Errorf("invalid staged fitting chunk")
		}
	}
	return day.Chunks, nil
}

// A previous attempt is checked by reading its canonical metadata and copies.
// A bounded sealed bundle replaces per-node replay paths, so reserve space for
// those real reads rather than forcing a yield merely for a long catalog.
// Unretained prefixes still use the original conservative scheduling policy.
func relabelShouldYield(ctx context.Context, start WorkUsage) bool {
	w := workState(ctx)
	c := researchCapture(ctx)
	if w == nil || c == nil {
		return false
	}
	c.mu.Lock()
	events := 0
	compactable := false
	if c.checkpoint != nil {
		events = c.checkpoint.head.Count
		compactable = c.checkpoint.bundleReady()
	}
	c.mu.Unlock()
	nodes := w.limits.MaxInputFiles / 4
	if nodes < 1 {
		nodes = 1
	}
	fileShare := w.limits.MaxInputFiles / 4
	if compactable {
		events = 0
		fileShare = 3 * w.limits.MaxInputFiles / 4
	}
	usage := w.snapshot()
	return events >= nodes || usage.Bytes-start.Bytes >= w.limits.MaxInputBytes/4 || usage.Files-start.Files >= fileShare || usage.Rows-start.Rows >= w.limits.MaxRows/2
}

// Complete labeling and final fitting are independently resumable phases. A
// metadata-only yield replaces an expensive prior-attempt receipt, giving the
// final phase its configured allowance on the next invocation.
func relabelNeedsFinalPhaseTurn(ctx context.Context, start WorkUsage) bool {
	w := workState(ctx)
	return w != nil && (relabelShouldYield(ctx, start) || start.Files > w.limits.MaxInputFiles/8 || start.Bytes > w.limits.MaxInputBytes/8)
}
