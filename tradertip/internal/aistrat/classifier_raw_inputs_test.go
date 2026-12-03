package aistrat

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestClassifierExternalInputsLoadTransferAndPublication(t *testing.T) {
	ctx := context.Background()
	cfg := trainingTestConfig(t)
	model := NewTradingModel(cfg.Model, FeatureDim(cfg))
	model.SetStrategyNames(cfg.StrategyNames)
	rows := []LabeledBar{trainingTestRow(0), trainingTestRow(1)}
	if err := model.train(rows, true); err != nil {
		t.Fatal(err)
	}
	entries := make(map[string]string, 14000)
	for i := 0; i < 14000; i++ {
		entries[fmt.Sprintf("raw/2026/10/01/T%05d.txt", i)] = trainingHash([]byte(fmt.Sprint(i)))
	}
	entries["raw/2026/09/30/SBER.txt"] = "" // A recorded absence is part of the proof.
	expected, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	if err := model.fit.bindRawInputs(ctx, cfg, entries); err != nil {
		t.Fatal(err)
	}
	ref := model.fit.rawInputReference()
	if len(model.fit.RawInputs) != 0 || ref.RawInputsFileCount != len(entries) || ref.RawInputsSHA256 != trainingHash(expected) {
		t.Fatal("large receipt was lost, inlined or changed", ref)
	}

	batch, err := beginTrainingBatch(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := batch.append(rows); err != nil {
		t.Fatal(err)
	}
	raw, err := model.modelBytes()
	if err != nil || len(raw) >= len(expected) {
		t.Fatal("candidate did not separate weights from the large input map", err)
	}
	receiptPath := trainingObject(cfg, ref.RawInputsSHA256)
	if err := os.Remove(receiptPath); err != nil {
		t.Fatal(err)
	}
	if _, err := batch.commit(raw); err == nil {
		t.Fatal("candidate with missing receipt was published")
	}
	if current := catchUpView(t, cfg); current.id != batch.base.id {
		t.Fatal("rejected publication changed the active training version")
	}
	if _, err := putTrainingBlob(cfg, expected); err != nil {
		t.Fatal(err)
	}
	wrongCount := model.detached()
	wrongCount.fit.RawInputsFileCount++
	wrongModel, err := wrongCount.modelBytes()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := batch.commit(wrongModel); err == nil {
		t.Fatal("candidate with incorrect receipt count was published")
	}
	view, err := batch.commit(raw)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := view.model(); err != nil {
		t.Fatal("committed receipt unavailable", err)
	}
	restored := NewTradingModel(cfg.Model, FeatureDim(cfg))
	if err := restored.LoadModel(trainingObject(cfg, view.Model)); err != nil {
		t.Fatal("cannot load the model object directly", err)
	}
	actual, err := restored.fit.readRawInputs(ctx, cfg)
	if err != nil || !maps.Equal(actual, entries) {
		t.Fatal("saved receipt lost present or absent paths", err)
	}

	parent := t.TempDir()
	bundle := filepath.Join(parent, "bundle")
	exported, err := ExportModelStoreBundle(cfg, bundle, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyModelStoreBundle(bundle, exported.ManifestSHA256); err != nil {
		t.Fatal(err)
	}
	relocated := cfg.Clone()
	relocated.Storage.Path = filepath.Join(bundle, "model-root")
	if err := NewAIStrategy(relocated, nil).LoadModelOnly(); err != nil {
		t.Fatal("verified bundle cannot load its classifier", err)
	}
	path := trainingObject(relocated, ref.RawInputsSHA256)
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyModelStoreBundle(bundle, exported.ManifestSHA256); err == nil {
		t.Fatal("damaged receipt was accepted in the bundle")
	}
	if err := NewAIStrategy(relocated, nil).LoadModelOnly(); err == nil {
		t.Fatal("damaged receipt bypassed native loading")
	}

	destination := filepath.Join(parent, "snapshot")
	if err := ExportTrainingSnapshot(cfg, destination); err != nil {
		t.Fatal(err)
	}
	oldLayout := cfg.Clone()
	oldLayout.Storage.Path = destination
	if err := NewAIStrategy(oldLayout, nil).LoadModelOnly(); err != nil {
		t.Fatal("snapshot copy lost its dependency", err)
	}
	if err := restored.LoadModel(filepath.Join(destination, "models", "model.json")); err != nil {
		t.Fatal("exported model with its dependency failed to load", err)
	}
	source := NewAIStrategy(cfg, nil)
	if err := source.LoadModelOnly(); err != nil {
		t.Fatal(err)
	}
	params, err := source.SnapshotParameters()
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := source.StageSandboxResearchCandidateContext(ctx, params.Artifact(), SandboxCandidateOptions{
		Classifier: true, Tickers: []string{"SBER"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if review, err := source.ReviewSandboxCandidateContext(ctx, candidate.ID, time.Now()); err != nil || !review.EligibleForObservation {
		t.Fatal("valid external proof failed technical review", review, err)
	}
	if err := os.Remove(receiptPath); err != nil {
		t.Fatal(err)
	}
	if _, err := view.model(); err == nil {
		t.Fatal("missing receipt bypassed active snapshot read")
	}
	if err := restored.LoadModel(trainingObject(cfg, view.Model)); err == nil {
		t.Fatal("missing receipt bypassed direct model load")
	}
	if review, err := source.ReviewSandboxCandidateContext(ctx, candidate.ID, time.Now()); err != nil ||
		review.EligibleForObservation || !strings.Contains(strings.Join(review.Rejections, " "), "classifier_raw_receipt_unavailable") {
		t.Fatal("missing receipt bypassed Sandbox technical review", review, err)
	}
}

func TestClassifierExternalInputsPreserveCatchUpSourceContinuity(t *testing.T) {
	ctx := context.Background()
	cfg := trainingTestConfig(t)
	model := NewTradingModel(cfg.Model, FeatureDim(cfg))
	model.SetStrategyNames(cfg.StrategyNames)
	if err := model.train([]LabeledBar{trainingTestRow(0), trainingTestRow(1)}, true); err != nil {
		t.Fatal(err)
	}
	// A compact fixture of the external representation exercises the old
	// raw-file continuity rule without opening thousands of raw files.
	key := "raw/2026/10/01/SBER.txt"
	proof, err := json.Marshal(map[string]string{key: trainingHash([]byte("original"))})
	if err != nil {
		t.Fatal(err)
	}
	id, err := putTrainingBlob(cfg, proof)
	if err != nil {
		t.Fatal(err)
	}
	model.fit.RawInputsSHA256, model.fit.RawInputsFileCount = id, 1
	raw, err := model.modelBytes()
	if err != nil {
		t.Fatal(err)
	}
	batch, err := beginTrainingBatch(cfg)
	if err != nil {
		t.Fatal(err)
	}
	published, err := batch.commit(raw)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(cfg.BaseDir(), filepath.FromSlash(key))
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	ai := NewAIStrategy(cfg, nil)
	report := ai.catchUpClassifierThroughContext(ctx, nil)
	if !strings.Contains(report.Error, "classifier source continuity failed") || report.Published || catchUpView(t, cfg).id != published.id {
		t.Fatal("catch-up ignored a changed raw input held outside the model", report)
	}
}
