package aistrat

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestConfigRelocationVersionedModelsKeepIDsAndParameters(t *testing.T) {
	cfg := modelTransferFixture(t, "")
	originalTree := modelTransferTree(t, cfg.BaseDir())
	raw, _ := json.Marshal(cfg)
	bundle := filepath.Join(t.TempDir(), "model-copy")
	old, err := ExportModelStoreBundle(cfg, bundle, true)
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(bundle, "model-root")
	prepared, receipt, err := RelocateConfigDocument(raw, root)
	if err != nil {
		t.Fatal(err)
	}
	if !receipt.StorageSelectorChanged || receipt.OriginalConfigurationSHA256 == receipt.RelocatedConfigurationSHA256 || receipt.HistoricalExecutionIDsRewritten || receipt.ExecutionAuthorized || receipt.TrainingEligible || receipt.LiveApproved || receipt.ValidatedOOS {
		t.Fatal(receipt)
	}
	relocated, _, err := DecodeConfigSource(prepared)
	if err != nil {
		t.Fatal(err)
	}
	expected := cfg.Clone()
	expected.Storage.Path = root
	if !reflect.DeepEqual(relocated, expected) {
		t.Fatal("nonstorage parameters changed")
	}
	plan, err := planModelTransfer(relocated)
	if err != nil || !reflect.DeepEqual(plan.manifest.Training, old.Training) || !reflect.DeepEqual(plan.manifest.Forecast, old.Forecast) || trainingHash(plan.manifest.Config) != receipt.ModelStoreConfigurationSHA256 {
		t.Fatal("model identity changed", err)
	}
	if !reflect.DeepEqual(originalTree, modelTransferTree(t, cfg.BaseDir())) {
		t.Fatal("original model state changed")
	}
	checked, err := CheckConfigRelocation(raw, prepared, root)
	if err != nil || checked.Status != "VERIFIED_NOT_ACTIVATED" || !checked.ReadOnly {
		t.Fatal(checked, err)
	}
	relocated.Model.DecisionThreshold += .01
	changed, _ := json.Marshal(relocated)
	if _, err := CheckConfigRelocation(raw, changed, root); err == nil {
		t.Fatal("parameter change accepted as storage relocation")
	}
	if _, err := CheckConfigRelocation(raw, prepared, filepath.Join(t.TempDir(), "elsewhere")); err == nil {
		t.Fatal("stale absolute selector accepted")
	}
}

func TestConfigRelocationExclusiveFileAndNoImplicitStorage(t *testing.T) {
	source := sourceConfigFixture(t, `{"model":{"decision_threshold":0.71},"data_dir":"preserve-legacy-selector","shape":{"amp_by_h":[],"path_horizons":[]}}`)
	original, _ := os.ReadFile(source)
	dir := t.TempDir()
	root := filepath.Join(dir, "storage-not-created")
	output := filepath.Join(dir, "relocated.json")
	result, err := WriteRelocatedConfigNew(source, output, root)
	if err != nil || result.Status != "CREATED_NOT_ACTIVATED" {
		t.Fatal(result, err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatal("storage created", err)
	}
	if info, err := os.Stat(output); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("output not private", err)
	}
	before, _ := os.ReadFile(output)
	if _, err := WriteRelocatedConfigNew(source, output, root); err == nil {
		t.Fatal("overwrote existing output")
	}
	after, _ := os.ReadFile(output)
	sourceAfter, _ := os.ReadFile(source)
	if !bytes.Equal(before, after) || !bytes.Equal(original, sourceAfter) {
		t.Fatal("existing source or output changed")
	}
	if _, err := ReadConfigRelocation(source, output, root); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteRelocatedConfigNew(source, source, root); err == nil {
		t.Fatal("source overwrite allowed")
	}
	missing := filepath.Join(dir, "missing", "config.json")
	if _, err := WriteRelocatedConfigNew(source, missing, root); err == nil {
		t.Fatal("parent implicitly created")
	}
	if _, err := os.Stat(filepath.Dir(missing)); !os.IsNotExist(err) {
		t.Fatal("missing parent created")
	}
}

func TestConfigRelocationRefusesUnsafeSourceRootAndSymlink(t *testing.T) {
	const marker = "SYNTHETIC_PRIVATE_MARKER"
	for _, raw := range []string{`{"api_key":"` + marker + `"}`, `{"storage":null}`, `{"storage":{"path":"a","Path":"b"}}`, `{bad`} {
		out := filepath.Join(t.TempDir(), "no-output.json")
		_, err := WriteRelocatedConfigNew(sourceConfigFixture(t, raw), out, filepath.Join(t.TempDir(), "root"))
		if err == nil || strings.Contains(err.Error(), marker) {
			t.Fatal("unsafe config accepted or disclosed")
		}
		if _, err := os.Stat(out); !os.IsNotExist(err) {
			t.Fatal("unsafe config created output")
		}
	}
	for _, root := range []string{"relative", "/private/tmp/../other", "/private/tmp/.restricted/root"} {
		if _, _, err := RelocateConfigDocument([]byte(`{}`), root); err == nil {
			t.Fatal("unsafe root accepted")
		}
	}
	source := sourceConfigFixture(t, `{}`)
	target := filepath.Join(t.TempDir(), "link.json")
	if err := os.Symlink(source, target); err != nil {
		t.Fatal(err)
	}
	if _, err := WriteRelocatedConfigNew(source, target, filepath.Join(t.TempDir(), "root")); err == nil {
		t.Fatal("destination symlink accepted")
	}
}
