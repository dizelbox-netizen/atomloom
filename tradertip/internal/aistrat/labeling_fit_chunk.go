package aistrat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

const relabelCompactFitSchema = "full-relabel-fitting-chunk-v2"

type relabelFitDiagnostics struct {
	GainPct     float64      `json:"gainPct"`
	ExitTime    *time.Time   `json:"exitTime,omitempty"`
	ExitPrice   float64      `json:"exitPrice,omitempty"`
	TakeProfits []TakeProfit `json:"takeProfits,omitempty"`
}

func (d relabelFitDiagnostics) restore(row LabeledBar) LabeledBar {
	row.GainPct, row.ExitPrice, row.TakeProfits = d.GainPct, d.ExitPrice, d.TakeProfits
	if d.ExitTime != nil {
		row.ExitTime = *d.ExitTime
	}
	return row
}

type relabelCompactFit struct {
	Schema      string                  `json:"schema"`
	LabelFile   string                  `json:"labelFile"`
	LabelSHA256 string                  `json:"labelSHA256"`
	Diagnostics []relabelFitDiagnostics `json:"diagnostics"`
}

// The published TSV already contains the observations and targets. Allow this
// reference only when adding back the omitted diagnostics reconstructs the
// exact rows used by fit lineage. Older or lossy rows retain the full chunk.
func compactRelabelFittingChunk(ctx context.Context, labelID string, rows []LabeledBar) (*relabelCompactFit, error) {
	if labelID == "" || len(rows) == 0 {
		return nil, nil
	}
	key, err := trainingLabelKey(rows[0])
	if err != nil {
		return nil, err
	}
	chunk := &relabelCompactFit{
		Schema: relabelCompactFitSchema, LabelFile: key, LabelSHA256: labelID,
		Diagnostics: make([]relabelFitDiagnostics, 0, len(rows)),
	}
	var previous time.Time
	for _, row := range rows {
		if err := workCheck(ctx); err != nil {
			return nil, err
		}
		rowKey, err := trainingLabelKey(row)
		if err != nil {
			return nil, err
		}
		if rowKey != key || !row.Bar.Time.After(previous) {
			return nil, nil
		}
		previous = row.Bar.Time
		d := relabelFitDiagnostics{GainPct: row.GainPct, ExitPrice: row.ExitPrice, TakeProfits: row.TakeProfits}
		if !row.ExitTime.IsZero() {
			at := row.ExitTime
			d.ExitTime = &at
		}
		disk, ok := decodeDatasetLine(row.Ticker, canonicalTrainingRow(row))
		if !ok {
			return nil, fmt.Errorf("cannot read staged label for fitting")
		}
		original, err := json.Marshal(normalizeFitRow(row))
		if err != nil {
			return nil, err
		}
		restored, err := json.Marshal(normalizeFitRow(d.restore(disk)))
		if err != nil {
			return nil, err
		}
		if !bytes.Equal(original, restored) {
			return nil, nil
		}
		chunk.Diagnostics = append(chunk.Diagnostics, d)
	}
	return chunk, nil
}

func readRelabelFittingChunk(ctx context.Context, cfg Config, day, id string, labelFiles map[string]string) ([]LabeledBar, error) {
	raw, err := trainingBlobContext(ctx, cfg, id)
	if err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) {
		var rows []LabeledBar
		if trainingJSON(raw, &rows) != nil {
			return nil, fmt.Errorf("staged fitting rows unavailable")
		}
		return rows, nil
	}
	var chunk relabelCompactFit
	if trainingJSON(raw, &chunk) != nil || chunk.Schema != relabelCompactFitSchema ||
		!trainingKey(chunk.LabelFile) || !strings.HasSuffix(chunk.LabelFile, ".txt") ||
		!strings.HasPrefix(chunk.LabelFile, strings.ReplaceAll(day, "-", "/")+"/") ||
		!trainingDigest(chunk.LabelSHA256) || labelFiles[chunk.LabelFile] != chunk.LabelSHA256 || len(chunk.Diagnostics) == 0 {
		return nil, fmt.Errorf("invalid staged fitting label reference")
	}
	labels, err := trainingBlobContext(ctx, cfg, chunk.LabelSHA256)
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.TrimSuffix(string(labels), "\n"), "\n")
	if len(lines) != len(chunk.Diagnostics) {
		return nil, fmt.Errorf("staged fitting diagnostics differ from label count")
	}
	ticker := strings.TrimSuffix(filepath.Base(chunk.LabelFile), ".txt")
	rows := make([]LabeledBar, 0, len(lines))
	for i, line := range lines {
		if err := workCheck(ctx); err != nil {
			return nil, err
		}
		row, ok := decodeDatasetLine(ticker, line)
		if !ok {
			return nil, fmt.Errorf("cannot read staged label for fitting")
		}
		rows = append(rows, chunk.Diagnostics[i].restore(row))
	}
	return rows, nil
}
