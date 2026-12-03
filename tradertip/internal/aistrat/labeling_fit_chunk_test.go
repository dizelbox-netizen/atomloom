package aistrat

import (
	"context"
	"encoding/json"
	"math"
	"testing"
)

func TestLabelingFitChunkReusesLosslessLabelsAndReadsLegacyChunks(t *testing.T) {
	ctx := context.Background()
	for _, scenario := range []struct {
		name    string
		prepare func(*LabeledBar)
		compact bool
	}{
		{"restores_diagnostics", func(*LabeledBar) {}, true},
		{"preserves_signed_zero", func(r *LabeledBar) { r.GainPct = math.Copysign(0, -1) }, true},
		{"retains_full_rows_for_lossy_label_file", func(r *LabeledBar) { r.IndN = []string{"other stored indicator order"} }, false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			cfg := trainingTestConfig(t)
			rows := snapshotSemanticRows()
			scenario.prepare(&rows[0])
			day := rows[0].Bar.Time.In(mskZone).Format("2006-01-02")
			key, err := trainingLabelKey(rows[0])
			if err != nil {
				t.Fatal(err)
			}
			labelID, err := putTrainingBlobContext(ctx, cfg, []byte(canonicalTrainingRow(rows[0])))
			if err != nil {
				t.Fatal(err)
			}
			stage := &fullRelabelStage{Schema: fullRelabelMonthlyStage, FitRows: map[string]string{}}
			if err := appendRelabelFittingChunk(ctx, cfg, stage, day, labelID, rows); err != nil {
				t.Fatal(err)
			}
			chunks, err := relabelFittingChunks(ctx, cfg, stage, stage.FitRows[day])
			if err != nil || len(chunks) != 1 {
				t.Fatal(chunks, err)
			}
			raw, err := trainingBlobContext(ctx, cfg, chunks[0])
			if err != nil {
				t.Fatal(err)
			}
			var compact relabelCompactFit
			gotCompact := json.Unmarshal(raw, &compact) == nil && compact.Schema == relabelCompactFitSchema
			if gotCompact != scenario.compact {
				t.Fatalf("compact = %t, expected %t", gotCompact, scenario.compact)
			}
			restored, err := readRelabelFittingChunk(ctx, cfg, day, chunks[0], map[string]string{key: labelID})
			if err != nil || len(restored) != 1 {
				t.Fatal(restored, err)
			}
			wantSHA, wantThrough, wantOK := knownLabelDataset(rows)
			gotSHA, gotThrough, gotOK := knownLabelDataset(restored)
			if !wantOK || !gotOK || wantSHA != gotSHA || !wantThrough.Equal(gotThrough) {
				t.Fatal("fit identity changed", wantSHA, gotSHA)
			}
			if gotCompact {
				if _, err := readRelabelFittingChunk(ctx, cfg, day, chunks[0], nil); err == nil {
					t.Fatal("compact chunk accepted a label file absent from the staged dataset")
				}
			}
		})
	}
}
