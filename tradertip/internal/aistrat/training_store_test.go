package aistrat

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func trainingTestConfig(t *testing.T) Config {
	t.Helper()
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	cfg.Model.Trees, cfg.Model.Depth = 4, 2
	return cfg
}

func trainingTestRow(minute int) LabeledBar {
	rec := mkBar(time.Date(2026, 10, 1, 12, minute, 0, 0, mskZone), 100+float64(minute)/10)
	return LabeledBar{BarRecord: rec, Target: TargetBuy, LabelKnownAt: rec.Bar.Time.Add(time.Hour)}
}

func TestTrainingStoreImmutableSnapshotAndStaleRebuild(t *testing.T) {
	cfg := trainingTestConfig(t)
	a := NewDayAnalyzer(cfg, nil, nil)
	if err := a.AppendToDataset([]LabeledBar{trainingTestRow(0)}); err != nil {
		t.Fatal(err)
	}
	old, err := readTrainingSnapshot(cfg)
	if err != nil {
		t.Fatal(err)
	}
	oldBytes, err := old.file("2026/10/01/SBER.txt")
	if err != nil {
		t.Fatal(err)
	}
	batch, err := beginTrainingBatch(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := batch.append([]LabeledBar{trainingTestRow(1)}); err != nil {
		t.Fatal(err)
	}
	other := NewDayAnalyzer(cfg, nil, nil)
	if err := other.AppendToDataset([]LabeledBar{trainingTestRow(2)}); err != nil {
		t.Fatal(err)
	}
	if _, err := batch.commit(nil); err == nil {
		t.Fatal("stale rebuild overwrote concurrent append")
	}
	rows, err := NewAIStrategy(cfg, nil).LoadDatasetFromDisk(time.Time{})
	if err != nil || len(rows) != 2 || rows[1].Bar.Time.Minute() != 2 {
		t.Fatal(rows, err)
	}
	again, err := old.file("2026/10/01/SBER.txt")
	if err != nil || !bytes.Equal(oldBytes, again) {
		t.Fatal("old snapshot mutated", err)
	}
}

func TestTrainingStoreAtomicDatasetAndModelReload(t *testing.T) {
	cfg := trainingTestConfig(t)
	a := NewDayAnalyzer(cfg, nil, nil)
	if err := a.AppendToDataset([]LabeledBar{trainingTestRow(0)}); err != nil {
		t.Fatal(err)
	}
	old, err := readTrainingSnapshot(cfg)
	if err != nil {
		t.Fatal(err)
	}
	batch, err := beginTrainingBatch(cfg)
	if err != nil {
		t.Fatal(err)
	}
	rows := []LabeledBar{trainingTestRow(1), trainingTestRow(2)}
	if err := batch.append(rows); err != nil {
		t.Fatal(err)
	}
	m := NewTradingModel(cfg.Model, FeatureDim(cfg))
	m.SetStrategyNames(cfg.StrategyNames)
	if err := m.train(rows, true); err != nil {
		t.Fatal(err)
	}
	raw, err := m.modelBytes()
	if err != nil {
		t.Fatal(err)
	}
	current, err := batch.commit(raw)
	if err != nil {
		t.Fatal(err)
	}
	if current.Model != trainingHash(raw) || current.Parent != old.id {
		t.Fatal("model/dataset not bound", current)
	}
	reloaded := NewAIStrategy(cfg, nil)
	reloaded.Open()
	if !reloaded.Trained() || reloaded.DatasetSize() != 2 {
		t.Fatal("restart lost the committed model/data", reloaded.Trained(), reloaded.DatasetSize())
	}
	oldExport := filepath.Join(t.TempDir(), "previous")
	if err := ExportTrainingSnapshotAt(cfg, oldExport, old.id); err != nil {
		t.Fatal(err)
	}
	oldCfg := cfg
	oldCfg.Storage.Path = oldExport
	oldRows, err := NewAIStrategy(oldCfg, nil).LoadDatasetFromDisk(time.Time{})
	if err != nil || len(oldRows) != 1 || oldRows[0].Bar.Time.Minute() != 0 {
		t.Fatal("previous version not recoverable", oldRows, err)
	}
}

func TestTrainingStoreLegacyImportAndExportRetainBytes(t *testing.T) {
	cfg := trainingTestConfig(t)
	legacy := filepath.Join(cfg.BaseDir(), "labeled", "2026", "10", "01", "SBER.txt")
	if err := os.MkdirAll(filepath.Dir(legacy), 0700); err != nil {
		t.Fatal(err)
	}
	before := []byte(canonicalTrainingRow(trainingTestRow(0)))
	if err := os.WriteFile(legacy, before, 0600); err != nil {
		t.Fatal(err)
	}
	initial, err := readTrainingSnapshot(cfg)
	if err != nil || !initial.legacy {
		t.Fatal(err)
	}
	if err := NewDayAnalyzer(cfg, nil, nil).AppendToDataset([]LabeledBar{trainingTestRow(1)}); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(legacy)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("legacy file changed", err)
	}
	if err := os.WriteFile(legacy, []byte("corrupt external legacy file"), 0600); err != nil {
		t.Fatal(err)
	}
	rows, err := NewAIStrategy(cfg, nil).LoadDatasetFromDisk(time.Time{})
	if err != nil || len(rows) != 2 {
		t.Fatal("fell back to legacy after migration", rows, err)
	}
	destination := filepath.Join(t.TempDir(), "export")
	if err := ExportTrainingSnapshot(cfg, destination); err != nil {
		t.Fatal(err)
	}
	exported := cfg
	exported.Storage.Path = destination
	roundTrip, err := NewAIStrategy(exported, nil).LoadDatasetFromDisk(time.Time{})
	x, _ := json.Marshal(rows)
	y, _ := json.Marshal(roundTrip)
	if err != nil || !bytes.Equal(x, y) {
		t.Fatal("export changed the data", err)
	}
	if err := ExportTrainingSnapshot(cfg, destination); err == nil {
		t.Fatal("existing export destination overwritten")
	}
	previous := filepath.Join(t.TempDir(), "legacy-version")
	if err := ExportTrainingSnapshotAt(cfg, previous, initial.id); err != nil {
		t.Fatal("legacy snapshot was not retained", err)
	}
}

func TestTrainingStoreCorruptionDoesNotFallback(t *testing.T) {
	for _, part := range []string{"head", "manifest", "label", "model", "missing_label"} {
		t.Run(part, func(t *testing.T) {
			cfg := trainingTestConfig(t)
			a := NewDayAnalyzer(cfg, nil, nil)
			if err := a.AppendToDataset([]LabeledBar{trainingTestRow(0)}); err != nil {
				t.Fatal(err)
			}
			s := NewAIStrategy(cfg, nil)
			if err := s.SaveModel(); err != nil {
				t.Fatal(err)
			}
			v, err := readTrainingSnapshot(cfg)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(trainingRoot(cfg), "current.json")
			switch part {
			case "manifest":
				path = trainingObject(cfg, v.id)
			case "label", "missing_label":
				path = trainingObject(cfg, v.Files["2026/10/01/SBER.txt"])
			case "model":
				path = trainingObject(cfg, v.Model)
			}
			if part == "missing_label" {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(path, []byte("corrupt"), 0600); err != nil {
				t.Fatal(err)
			}
			reloaded := NewAIStrategy(cfg, nil)
			if part == "model" {
				if _, err := reloaded.ModelArtifactPath(); err == nil {
					t.Fatal("corrupt model accepted")
				}
			} else if rows, err := reloaded.LoadDatasetFromDisk(time.Time{}); err == nil {
				t.Fatal("corrupt store silently accepted", rows)
			}
		})
	}
}

func TestTrainingStoreFailedHeadPublicationLeavesOldObjects(t *testing.T) {
	cfg := trainingTestConfig(t)
	a := NewDayAnalyzer(cfg, nil, nil)
	if err := a.AppendToDataset([]LabeledBar{trainingTestRow(0)}); err != nil {
		t.Fatal(err)
	}
	old, err := readTrainingSnapshot(cfg)
	if err != nil {
		t.Fatal(err)
	}
	_, err = withTrainingUpdate(cfg, func(v *trainingSnapshot) (*trainingSnapshot, error) {
		files := copyTrainingFiles(v)
		if err := appendTrainingRows(cfg, files, []LabeledBar{trainingTestRow(1)}, v.file); err != nil {
			return nil, err
		}
		head := filepath.Join(trainingRoot(cfg), "current.json")
		if err := os.Rename(head, head+".saved"); err != nil {
			return nil, err
		}
		if err := os.Mkdir(head, 0700); err != nil {
			return nil, err
		}
		defer func() {
			if err := os.Remove(head); err != nil {
				t.Error(err)
			}
			if err := os.Rename(head+".saved", head); err != nil {
				t.Error(err)
			}
		}()
		return commitTraining(v, files, v.Model)
	})
	if err == nil {
		t.Fatal("failed rename reported success")
	}
	current, err := readTrainingSnapshot(cfg)
	if err != nil || current.id != old.id {
		t.Fatal("old snapshot not recoverable after IO failure", err)
	}
	rows, err := NewAIStrategy(cfg, nil).LoadDatasetFromDisk(time.Time{})
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
}

func TestTrainingStoreRejectsConflictingDuplicate(t *testing.T) {
	cfg := trainingTestConfig(t)
	a := NewDayAnalyzer(cfg, nil, nil)
	row := trainingTestRow(0)
	if err := a.AppendToDataset([]LabeledBar{row}); err != nil {
		t.Fatal(err)
	}
	before, err := readTrainingSnapshot(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.AppendToDataset([]LabeledBar{row}); err != nil {
		t.Fatal("idempotent repeat failed", err)
	}
	unchanged, err := readTrainingSnapshot(cfg)
	if err != nil || unchanged.id != before.id {
		t.Fatal("duplicate created a new revision", err)
	}
	row.Target = TargetSell
	if err := a.AppendToDataset([]LabeledBar{row}); err == nil {
		t.Fatal("conflicting target accepted")
	}
	rows, err := NewAIStrategy(cfg, nil).LoadDatasetFromDisk(time.Time{})
	if err != nil || len(rows) != 1 || rows[0].Target != TargetBuy {
		t.Fatal(rows, err)
	}
}

func TestTrainingStoreProcessExitAndWriterLock(t *testing.T) {
	if root := os.Getenv("TRADERTIP_TRAINING_TEST_ROOT"); root != "" {
		cfg := DefaultConfig()
		cfg.Storage.Path = root
		switch os.Getenv("TRADERTIP_TRAINING_TEST_MODE") {
		case "staging":
			batch, err := beginTrainingBatch(cfg)
			if err != nil {
				t.Fatal(err)
			}
			if err := batch.append([]LabeledBar{trainingTestRow(9)}); err != nil {
				t.Fatal(err)
			}
			os.Exit(23)
		case "locked_exit":
			if _, err := lockTrainingStore(trainingRoot(cfg)); err != nil {
				t.Fatal(err)
			}
			os.Exit(23)
		case "busy":
			err := NewDayAnalyzer(cfg, nil, nil).AppendToDataset([]LabeledBar{trainingTestRow(9)})
			if err == nil || !strings.Contains(err.Error(), "busy") {
				t.Fatal("process lock bypassed", err)
			}
			return
		default:
			t.Fatal("invalid child mode")
		}
	}
	for _, mode := range []string{"staging", "locked_exit", "busy"} {
		t.Run(mode, func(t *testing.T) {
			cfg := trainingTestConfig(t)
			a := NewDayAnalyzer(cfg, nil, nil)
			if err := a.AppendToDataset([]LabeledBar{trainingTestRow(0)}); err != nil {
				t.Fatal(err)
			}
			before, err := readTrainingSnapshot(cfg)
			if err != nil {
				t.Fatal(err)
			}
			var unlock func()
			if mode == "busy" {
				unlock, err = lockTrainingStore(trainingRoot(cfg))
				if err != nil {
					t.Fatal(err)
				}
			}
			command := exec.Command(os.Args[0], "-test.run=^TestTrainingStoreProcessExitAndWriterLock$", "-test.timeout=20s")
			command.Env = []string{"PATH=/opt/homebrew/bin:/usr/bin:/bin", "TMPDIR=/private/tmp", "TRADERTIP_TRAINING_TEST_ROOT=" + cfg.BaseDir(), "TRADERTIP_TRAINING_TEST_MODE=" + mode}
			out, childErr := command.CombinedOutput()
			if unlock != nil {
				unlock()
			}
			if mode == "busy" {
				if childErr != nil {
					t.Fatal(childErr, string(out))
				}
			} else if exit, ok := childErr.(*exec.ExitError); !ok || exit.ExitCode() != 23 {
				t.Fatal("child did not exit at the intended boundary", childErr, string(out))
			}
			current, err := readTrainingSnapshot(cfg)
			if err != nil || current.id != before.id {
				t.Fatal("interrupted child changed the active snapshot", err)
			}
			if err := a.AppendToDataset([]LabeledBar{trainingTestRow(1)}); err != nil {
				t.Fatal("kernel lock survived process exit", err)
			}
		})
	}
}

func TestTrainingStoreResetDoesNotResurrectLegacyModel(t *testing.T) {
	cfg := trainingTestConfig(t)
	legacy := filepath.Join(cfg.BaseDir(), "models", "model.json")
	m := NewTradingModel(cfg.Model, FeatureDim(cfg))
	m.SetStrategyNames(cfg.StrategyNames)
	if err := m.train([]LabeledBar{trainingTestRow(0)}, true); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(legacy), 0700); err != nil {
		t.Fatal(err)
	}
	if err := m.SaveModel(legacy); err != nil {
		t.Fatal(err)
	}
	s := NewAIStrategy(cfg, nil)
	if err := s.ResetTrainingData(); err != nil {
		t.Fatal(err)
	}
	reloaded := NewAIStrategy(cfg, nil)
	reloaded.Open()
	if reloaded.Trained() {
		t.Fatal("reset resurrected the legacy model")
	}
	if _, err := os.Stat(legacy); err != nil {
		t.Fatal("reset deleted legacy bytes", err)
	}
}

func TestTrainingStoreOpenPinsLoadedModelIdentity(t *testing.T) {
	cfg := trainingTestConfig(t)
	rows := []LabeledBar{trainingTestRow(0), trainingTestRow(1)}
	if err := NewDayAnalyzer(cfg, nil, nil).AppendToDataset(rows); err != nil {
		t.Fatal(err)
	}
	writer := NewAIStrategy(cfg, nil)
	if err := writer.mdl.train(rows, true); err != nil {
		t.Fatal(err)
	}
	if err := writer.SaveModel(); err != nil {
		t.Fatal(err)
	}
	reader := NewAIStrategy(cfg, nil)
	if err := writer.mdl.train(rows[:1], true); err != nil {
		t.Fatal(err)
	}
	if err := writer.SaveModel(); err != nil {
		t.Fatal(err)
	}
	current, err := readTrainingSnapshot(cfg)
	if err != nil {
		t.Fatal(err)
	}
	reader.Open()
	if reader.modelStorageID != current.Model {
		t.Fatal("Open retained the constructor's stale identity")
	}
	if err := reader.SaveModel(); err != nil {
		t.Fatal("the loaded current model was rejected as stale", err)
	}
}

func TestTrainingStoreCorruptModelBlocksAutomaticColdStart(t *testing.T) {
	cfg := trainingTestConfig(t)
	cfg.Model.ValDays = 0
	rows := []LabeledBar{trainingTestRow(0), trainingTestRow(1)}
	if err := NewDayAnalyzer(cfg, nil, nil).AppendToDataset(rows); err != nil {
		t.Fatal(err)
	}
	s := NewAIStrategy(cfg, nil)
	s.dataset = rows
	if n, _, _ := s.TrainBackfill(); n == 0 {
		t.Fatal("training fixture unavailable")
	}
	before, err := readTrainingSnapshot(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(trainingObject(cfg, before.Model), []byte("corrupt model bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg.Model.Trees = 3 // A rebuild could otherwise create a different, uncorrupted object.
	restarted := NewAIStrategy(cfg, nil)
	restarted.Open()
	after, err := readTrainingSnapshot(cfg)
	if err != nil || after.id != before.id || restarted.Trained() || restarted.Info().StorageError == "" {
		t.Fatal("corrupt declared model treated as an empty cold start", err, restarted.Info())
	}
	restarted.dataset = rows
	if n, _, _ := restarted.TrainBackfill(); n != 0 || restarted.Trained() {
		t.Fatal("an automatic training path cleared the storage integrity failure", n, restarted.Info())
	}
}

func TestTrainingStoreCatchupWithoutTrainPreservesRetry(t *testing.T) {
	cfg := trainingTestConfig(t)
	s := NewAIStrategy(cfg, nil)
	raw, err := cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 3; i++ {
		writeWSDay(t, raw, time.Now().In(mskZone).AddDate(0, 0, -i), "SBER", vsDay(100))
	}
	before, err := readTrainingSnapshot(cfg)
	if err != nil {
		t.Fatal(err)
	}
	report := s.CatchUpRetrain()
	after, err := readTrainingSnapshot(cfg)
	if err != nil || report.Error == "" || report.Published || report.Days != 0 || report.PlannedDays != 3 || report.ModelTrained || s.Trained() || before.id != after.id || len(s.unlearnedRawDays()) != 3 {
		t.Fatal(fmt.Sprintf("misleading catchup: %+v", report))
	}
}

func TestTrainingStoreEODWriteFailureDoesNotAdvanceLearning(t *testing.T) {
	cfg := trainingTestConfig(t)
	s := NewAIStrategy(cfg, nil)
	day := time.Now().In(mskZone).AddDate(0, 0, -1)
	raw, err := cfg.Dir("raw")
	if err != nil {
		t.Fatal(err)
	}
	writeWSDay(t, raw, day, "SBER", vsDay(100))
	if err := s.rec.startRecording(); err != nil {
		t.Fatal(err)
	}
	s.running = true
	s.dataset = []LabeledBar{trainingTestRow(0)}
	unlock, err := lockTrainingStore(trainingRoot(cfg))
	if err != nil {
		t.Fatal(err)
	}
	s.CloseDay(day)
	unlock()
	if s.EODRuns() != 0 || s.DatasetSize() != 1 || s.Trained() {
		t.Fatal("failed day was admitted to learning", s.EODRuns(), s.DatasetSize(), s.Trained())
	}
}

func TestTrainingStoreCLIFixture(t *testing.T) {
	root := os.Getenv("TRADERTIP_TRAINING_CLI_FIXTURE")
	if root == "" {
		t.Skip("isolated CLI fixture output required")
	}
	if !strings.HasPrefix(filepath.Base(filepath.Dir(root)), "tradertip-main-integration-") {
		t.Fatal("fixture must be under the isolated runner tree")
	}
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.Storage.Path = filepath.Join(root, "data")
	cfg.Model.Trees, cfg.Model.Depth = 4, 2
	rows := []LabeledBar{trainingTestRow(0), trainingTestRow(1)}
	if err := NewDayAnalyzer(cfg, nil, nil).AppendToDataset(rows); err != nil {
		t.Fatal(err)
	}
	before, err := readTrainingSnapshot(cfg)
	if err != nil {
		t.Fatal(err)
	}
	s := NewAIStrategy(cfg, nil)
	if err := s.mdl.train(rows, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveModel(); err != nil {
		t.Fatal(err)
	}
	current, err := readTrainingSnapshot(cfg)
	if err != nil {
		t.Fatal(err)
	}
	config, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "config.json"), config, 0600); err != nil {
		t.Fatal(err)
	}
	receipt, err := json.Marshal(map[string]any{"version": current.id, "previous": before.id, "model": current.Model, "files": current.Files, "synthetic": true})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "expected.json"), receipt, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestTrainingStoreRejectedReplacementRetainsDataset(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Storage.Path = t.TempDir()
	a := NewDayAnalyzer(cfg, nil, nil)
	rec := mkBar(time.Date(2026, 10, 1, 12, 0, 0, 0, mskZone), 100)
	row := LabeledBar{BarRecord: rec, Target: TargetBuy, LabelKnownAt: rec.Bar.Time.Add(time.Hour)}
	if err := a.AppendToDataset([]LabeledBar{row}); err != nil {
		t.Fatal(err)
	}
	s := NewAIStrategy(cfg, nil)
	before, err := s.LoadDatasetFromDisk(time.Time{})
	if err != nil || len(before) != 1 {
		t.Fatal(before, err)
	}
	bad := row
	bad.Target = 99
	if err := a.WriteAllToDataset([]LabeledBar{bad}); err == nil {
		t.Fatal("invalid replacement accepted")
	}
	after, err := s.LoadDatasetFromDisk(time.Time{})
	x, _ := json.Marshal(before)
	y, _ := json.Marshal(after)
	if err != nil || string(x) != string(y) {
		t.Fatal("failed replacement changed the active dataset", err)
	}
}
