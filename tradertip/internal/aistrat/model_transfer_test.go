package aistrat

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func modelTransferFixture(t *testing.T, root string) Config {
	t.Helper()
	cfg := trainingTestConfig(t)
	if root != "" {
		if err := os.Mkdir(root, 0700); err != nil {
			t.Fatal(err)
		}
		cfg.Storage.Path = root
	}
	a := NewDayAnalyzer(cfg, nil, nil)
	if err := a.AppendToDataset([]LabeledBar{trainingTestRow(0)}); err != nil {
		t.Fatal(err)
	}
	batch, err := beginTrainingBatch(cfg)
	if err != nil {
		t.Fatal(err)
	}
	rows := []LabeledBar{trainingTestRow(1), trainingTestRow(2)}
	if err = batch.append(rows); err != nil {
		t.Fatal(err)
	}
	m := NewTradingModel(cfg.Model, FeatureDim(cfg))
	m.SetStrategyNames(cfg.StrategyNames)
	if err = m.train(rows, true); err != nil {
		t.Fatal(err)
	}
	raw, err := m.modelBytes()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = batch.commit(raw); err != nil {
		t.Fatal(err)
	}
	s := NewAIStrategy(cfg, nil)
	forecastStoreCommit(t, s, 1)
	forecastStoreCommit(t, s, 2)
	if err := os.WriteFile(filepath.Join(cfg.BaseDir(), "unrelated.txt"), []byte("UNRELATED_DO_NOT_COPY"), 0600); err != nil {
		t.Fatal(err)
	}
	return cfg
}
func modelTransferTree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		out[filepath.ToSlash(rel)] = trainingHash(raw)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
func assertTransferNoAuthority(t *testing.T, r ModelTransferReceipt) {
	t.Helper()
	if r.TrainingEligible || r.ExecutionAuthorized || r.ValidatedOOS || r.LiveApproved || r.WholePlatformMigrated || r.CompletePriorHistoryProven {
		t.Fatal("copy gained authority or invented history", r)
	}
}

func TestModelTransferVersionedRoundTripRestoresExactModelsAndHistory(t *testing.T) {
	cfg := modelTransferFixture(t, "")
	before := modelTransferTree(t, cfg.BaseDir())
	tr, err := readTrainingSnapshot(cfg)
	if err != nil {
		t.Fatal(err)
	}
	fc, err := readForecastSnapshot(cfg)
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "bundle")
	receipt, err := ExportModelStoreBundle(cfg, dst, true)
	if err != nil {
		t.Fatal(err)
	}
	if receipt.Status != "COPIED_VERIFIED_NOT_INSTALLED" || !receipt.CurrentModelStoresVerified || receipt.Training.ID != tr.id || receipt.Forecast.ID != fc.id || !receipt.Training.Activated || !receipt.Forecast.Activated || receipt.Training.RetainedVersions < 2 || receipt.Forecast.RetainedVersions != 2 || len(receipt.Forecast.UnavailableLegacyParents) != 1 {
		t.Fatal(receipt)
	}
	assertTransferNoAuthority(t, receipt)
	if !reflect.DeepEqual(before, modelTransferTree(t, cfg.BaseDir())) {
		t.Fatal("export changed source")
	}
	if _, err := os.Stat(filepath.Join(dst, "model-root/unrelated.txt")); !os.IsNotExist(err) {
		t.Fatal("unrecognized source copied")
	}
	moved := cfg.Clone()
	moved.Storage.Path = filepath.Join(dst, "model-root")
	newTr, err := readTrainingSnapshot(moved)
	if err != nil || newTr.id != tr.id {
		t.Fatal(newTr, err)
	}
	newFc, err := readForecastSnapshot(moved)
	if err != nil || newFc.id != fc.id || newFc.network.B2 != fc.network.B2 || !reflect.DeepEqual(newFc.networkCalibration, fc.networkCalibration) || !reflect.DeepEqual(newFc.shapeCalibration, fc.shapeCalibration) {
		t.Fatal("model/calibration pair changed", err)
	}
	oldBytes, _ := tr.model()
	newBytes, _ := newTr.model()
	if !bytes.Equal(oldBytes, newBytes) {
		t.Fatal("classifier bytes changed")
	}
	// Use the production dataset reader directly: constructing a runtime AI
	// also creates its mutable accuracy directory, which is not bundle content.
	oldRows, err := loadTrainingDataset(tr, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	newRows, err := loadTrainingDataset(newTr, time.Time{})
	if err != nil || !reflect.DeepEqual(oldRows, newRows) || len(newRows) != 2 {
		t.Fatal("dataset restore differs", err)
	}
	if err := ExportTrainingSnapshotAt(moved, filepath.Join(t.TempDir(), "old-version"), tr.Parent); err != nil {
		t.Fatal("retained training version lost", err)
	}
	if _, err := VerifyModelStoreBundle(dst, receipt.ManifestSHA256); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(moved.BaseDir(), "training-store/current.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := readTrainingSnapshot(moved); err == nil {
		t.Fatal("relocated activation lost head protection")
	}
}

func TestModelTransferLegacyAndMixedLayoutsRemainExplicit(t *testing.T) {
	for _, mode := range []string{"empty", "legacy", "mixed", "unmarked"} {
		t.Run(mode, func(t *testing.T) {
			cfg := trainingTestConfig(t)
			if mode != "empty" {
				p := filepath.Join(cfg.BaseDir(), "labeled/2026/10/01/SBER.txt")
				if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(canonicalTrainingRow(trainingTestRow(0))), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(filepath.Dir(p), ".covered"), []byte("covered"), 0600); err != nil {
					t.Fatal(err)
				}
				s := NewAIStrategy(cfg, nil)
				if err := newFnet().save(s.forecastNetPath()); err != nil {
					t.Fatal(err)
				}
				if mode == "mixed" {
					forecastStoreCommit(t, s, 1)
				}
				if mode == "unmarked" {
					if err := NewDayAnalyzer(cfg, nil, nil).AppendToDataset([]LabeledBar{trainingTestRow(1)}); err != nil {
						t.Fatal(err)
					}
					if err := os.Remove(filepath.Join(trainingRoot(cfg), "activated.json")); err != nil {
						t.Fatal(err)
					}
				}
			}
			before := modelTransferTree(t, cfg.BaseDir())
			dst := filepath.Join(t.TempDir(), "bundle")
			r, err := ExportModelStoreBundle(cfg, dst, true)
			if err != nil {
				t.Fatal(err)
			}
			assertTransferNoAuthority(t, r)
			if mode != "unmarked" && r.Training.Mode != "LEGACY" || mode == "unmarked" && (r.Training.Mode != "VERSIONED" || r.Training.Activated) {
				t.Fatal(r)
			}
			if mode == "mixed" && r.Forecast.Mode != "VERSIONED" {
				t.Fatal(r)
			}
			if !reflect.DeepEqual(before, modelTransferTree(t, cfg.BaseDir())) {
				t.Fatal("legacy source mutated")
			}
		})
	}
}

func TestModelTransferSourceFailureDoesNotCreateBundle(t *testing.T) {
	for _, kind := range []string{"offline", "head-missing", "object-corrupt", "symlink", "nested", "existing"} {
		t.Run(kind, func(t *testing.T) {
			cfg := modelTransferFixture(t, "")
			dst := filepath.Join(t.TempDir(), "bundle")
			switch kind {
			case "head-missing":
				_ = os.Remove(filepath.Join(trainingRoot(cfg), "current.json"))
			case "object-corrupt":
				tr, _ := readTrainingSnapshot(cfg)
				if err := os.WriteFile(trainingObject(cfg, tr.Model), []byte("broken"), 0600); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				tr, _ := readTrainingSnapshot(cfg)
				p := trainingObject(cfg, tr.Model)
				if err := os.Remove(p); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Join(cfg.BaseDir(), "unrelated.txt"), p); err != nil {
					t.Fatal(err)
				}
			case "nested":
				dst = filepath.Join(cfg.BaseDir(), "nested")
			case "existing":
				if err := os.Mkdir(dst, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dst, "keep"), []byte("original"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := ExportModelStoreBundle(cfg, dst, kind != "offline"); err == nil {
				t.Fatal("bad source/destination accepted")
			}
			if kind != "existing" {
				if _, err := os.Stat(dst); !os.IsNotExist(err) {
					t.Fatal("invalid source created target", err)
				}
			} else {
				raw, _ := os.ReadFile(filepath.Join(dst, "keep"))
				if string(raw) != "original" {
					t.Fatal("existing target changed")
				}
			}
		})
	}
}

func TestModelTransferVerifierRejectsCorruptionAndCoherentPromotion(t *testing.T) {
	for _, kind := range []string{"wrong-pin", "payload", "missing", "extra", "authority", "identity", "traversal", "budget"} {
		t.Run(kind, func(t *testing.T) {
			cfg := modelTransferFixture(t, "")
			dst := filepath.Join(t.TempDir(), "bundle")
			receipt, err := ExportModelStoreBundle(cfg, dst, true)
			if err != nil {
				t.Fatal(err)
			}
			pin := receipt.ManifestSHA256
			path := filepath.Join(dst, "manifest.json")
			raw, _ := os.ReadFile(path)
			var m modelTransferManifest
			_ = json.Unmarshal(raw, &m)
			switch kind {
			case "wrong-pin":
				pin = strings.Repeat("0", 64)
			case "payload", "missing":
				for name := range m.Files {
					p := filepath.Join(dst, "model-root", filepath.FromSlash(name))
					if kind == "payload" {
						_ = os.WriteFile(p, []byte("corrupt"), 0600)
					} else {
						_ = os.Remove(p)
					}
					break
				}
			case "extra":
				_ = os.WriteFile(filepath.Join(dst, "model-root/unexpected.txt"), []byte("unrelated"), 0600)
			case "authority":
				m.ExecutionAuthorized = true
			case "identity":
				m.Training.ID = strings.Repeat("0", 64)
			case "traversal":
				m.Files["../outside"] = modelTransferFile{0, trainingHash(nil)}
			case "budget":
				m.Files["models/model.json"] = modelTransferFile{ModelTransferMaxBytes + 1, trainingHash(nil)}
			}
			if kind == "authority" || kind == "identity" || kind == "traversal" || kind == "budget" {
				raw, _ = json.Marshal(m)
				pin = trainingHash(raw)
				if err := os.WriteFile(path, raw, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := VerifyModelStoreBundle(dst, pin); err == nil {
				t.Fatal("bad/coherently promoted bundle accepted", kind)
			}
		})
	}
}

func TestModelTransferCompiledFixtureExport(t *testing.T) {
	root := os.Getenv("TRADERTIP_MODEL_TRANSFER_EXPORT")
	if root == "" {
		t.Skip("explicit isolated compiled fixture destination required")
	}
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	cfg := modelTransferFixture(t, filepath.Join(root, "source"))
	raw, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "config.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	summary, err := TrainingSnapshotInfo(cfg)
	if err != nil {
		t.Fatal(err)
	}
	fc, err := readForecastSnapshot(cfg)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(map[string]any{"training": summary, "forecastID": fc.id, "syntheticFixture": true, "brokerCalls": 0, "validatedOOS": false})
	if err := os.WriteFile(filepath.Join(root, "fixture.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestModelTransferConcurrentSourceChangeLeavesNoCompletionManifest(t *testing.T) {
	cfg := modelTransferFixture(t, "")
	dst := filepath.Join(t.TempDir(), "bundle")
	_, err := exportModelStoreBundle(cfg, dst, true, func() {
		if err := NewDayAnalyzer(cfg, nil, nil).AppendToDataset([]LabeledBar{trainingTestRow(3)}); err != nil {
			t.Fatal(err)
		}
	})
	if err == nil || !strings.Contains(err.Error(), "SOURCE_CHANGED_DURING_COPY") {
		t.Fatal("concurrent mutation accepted", err)
	}
	if _, err := os.Stat(filepath.Join(dst, "manifest.json")); !os.IsNotExist(err) {
		t.Fatal("failed copy looks complete", err)
	}
	if _, err := os.Stat(filepath.Join(dst, "model-root")); err != nil {
		t.Fatal("partial evidence was silently deleted", err)
	}
	rows, err := NewAIStrategy(cfg, nil).LoadDatasetFromDisk(time.Time{})
	if err != nil || len(rows) != 3 {
		t.Fatal("export reversed the concurrent writer", len(rows), err)
	}
}
