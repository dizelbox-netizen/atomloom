package aistrat

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"
	"time"
)

func snapshotRepeatFixture(t *testing.T) (*AIStrategy, int) {
	t.Helper()
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	var rows []LabeledBar
	for i := 0; i < 128; i++ {
		row := trainingTestRow(i % 60)
		day := 1
		if i >= 96 {
			day = 10
		}
		row.Bar.Time = time.Date(2026, 10, day, 10, i, 0, 0, mskZone)
		row.LabelKnownAt = row.Bar.Time.Add(time.Hour)
		row.IndN = append([]string(nil), indicatorOrder()...)
		for f := range row.Ind {
			row.Ind[f] = math.Sin(float64((i+1)*(f+2)) * .071)
		}
		for f, name := range cfg.StrategyNames {
			row.Strats = append(row.Strats, StrategyOut{Name: name, Signal: "Hold", Score: math.Cos(float64((i+3)*(f+1)) * .037)})
		}
		row.Target = []int{TargetBuy, TargetSell, TargetHold}[i%3]
		row.NoBuy = row.Target == TargetHold
		rows = append(rows, row)
	}
	raw, err := offlineDatasetBytesContext(context.Background(), rows)
	if err != nil || len(raw) <= 64<<10 {
		t.Fatal("registered small snapshot fixture differs", len(raw), err)
	}
	// Strictly smaller than the default allowance. The budget fits one
	// snapshots and the actually observed 1.06 MB default-tree model. The
	// earlier 4*snapshot+64 KiB oracle could not fit that model even alone.
	// This fixed, pre-run allowance stays below 3 MiB and exposes repeated
	// checkpoint/receipt/body work on the third unchanged invocation.
	cfg.CatchUpWork.MaxInputBytes = int64(4*len(raw)) + (2 << 20)
	if cfg.CatchUpWork.MaxInputBytes >= DefaultWorkLimits().MaxInputBytes {
		t.Fatal("fixture must not increase default limits")
	}
	t.Logf("SRI1_FIXTURE rows=%d bytes=%d sha256=%s trees=%d depth=%d limit=%d", len(rows), len(raw), trainingHash(raw), cfg.Model.Trees, cfg.Model.Depth, cfg.CatchUpWork.MaxInputBytes)
	s := NewAIStrategy(cfg, nil)
	s.dataset = rows
	return s, len(raw)
}

func snapshotReceiptFixture(t *testing.T) (Config, []byte, researchInputReceipt) {
	t.Helper()
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	raw := []byte(`{"schema":"sri1-source","value":"` + strings.Repeat("x", 4096) + `"}`)
	id, err := putResearchInput(context.Background(), cfg, raw)
	if err != nil {
		t.Fatal(err)
	}
	receipt := researchInputReceipt{Schema: researchReceiptSchema, Scope: "aistrat_context_file_and_directory_reads", Complete: true, Reads: 1,
		Entries: []researchInputEntry{{Path: "models/source.json", Kind: "file", Versions: []researchReadVersion{{State: "read", SHA256: id, Bytes: len(raw), Reads: 1}}}}}
	return cfg, raw, receipt
}

func TestOfflineSnapshotReceiptByteDeclarationsCannotConflict(t *testing.T) {
	cfg, _, receipt := snapshotReceiptFixture(t)
	other := receipt.Entries[0]
	other.Path = "models/other.json"
	other.Versions = append([]researchReadVersion(nil), other.Versions...)
	other.Versions[0].Bytes++
	receipt.Entries = append(receipt.Entries, other)
	receipt.Reads++
	ctx := withResearchCapture(context.Background(), newResearchCapture(cfg))
	if err := verifyResearchCopiesContext(ctx, cfg, receipt); err == nil {
		t.Fatal("SRI1 one content hash accepted conflicting byte declarations")
	}
}

func TestOfflineSnapshotRepeatFitsUnchangedInputBudget(t *testing.T) {
	s, size := snapshotRepeatFixture(t)
	var firstModel []byte
	for call := 1; call <= 3; call++ {
		out, err := s.TrainBackfillContext(context.Background())
		view := workerView(t, s.cfg)
		t.Logf("SRI1_CALL=%d snapshotBytes=%d limit=%d result=%+v usage=%+v issue=%s cause=%v", call, size, s.cfg.CatchUpWork.MaxInputBytes, out, view.last.End.Usage, view.last.End.Issue, err)
		if err != nil || !out.Published || out.Train != 96 || out.Validation != 32 {
			if receipt, readErr := readResearchReceipt(context.Background(), s.cfg, view.last.End.InputsSHA256); readErr == nil {
				for _, entry := range receipt.Entries {
					t.Logf("SRI1_INPUT path=%s versions=%+v", entry.Path, entry.Versions)
				}
			}
			t.Fatalf("SRI1 unchanged repeated input refused: call=%d err=%v", call, err)
		}
		raw, err := s.mdl.modelBytes()
		if err != nil {
			t.Fatal(err)
		}
		if call == 1 {
			firstModel = raw
			t.Logf("SRI1_MODEL bytes=%d sha256=%s", len(raw), trainingHash(raw))
		} else if trainingHash(firstModel) != trainingHash(raw) {
			var before, after map[string]interface{}
			json.Unmarshal(firstModel, &before)
			json.Unmarshal(raw, &after)
			t.Fatal("repeated fit changed deterministic model", before["fit"], after["fit"])
		}
	}
}
