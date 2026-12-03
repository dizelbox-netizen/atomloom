package aistrat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"tradertip/internal/durablefile"
)

// OfflineTrainingResult retains committed progress even if a later phase fails.
// Diagnostic is a classification count, never an executable return estimate.
type OfflineTrainingResult struct {
	Train, Validation int
	Evaluation        *EvalResult
	Diagnostic        *NetEval
	Published         bool
}

// Snapshots explicitly describe locally observed memory. They are not asserted
// to be historical exchange data or a read from the original dataset on disk.
func offlineInputContext(ctx context.Context, cfg Config, raw []byte) ([]byte, error) {
	if len(raw) > trainingMaxBytes {
		return nil, fmt.Errorf("offline input snapshot exceeds byte boundary")
	}
	id := trainingHash(raw)
	path := filepath.Join(cfg.BaseDir(), "models", "research-snapshots", id+".json")
	if err := dailySafeDirectory(filepath.Dir(path)); err != nil {
		return nil, err
	}
	prior, err := trainingReadContext(ctx, path, trainingMaxBytes)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("offline input snapshot unavailable or changed: %w", err)
	}
	if err == nil && !bytes.Equal(prior, raw) {
		return nil, fmt.Errorf("offline input snapshot changed")
	}
	if err == nil {
		return prior, nil // this exact read is already durably captured
	}
	if os.IsNotExist(err) {
		if err := workCheck(ctx); err != nil {
			return nil, err
		}
		if err := trainingMkdir(filepath.Dir(path)); err != nil {
			return nil, err
		}
		if err := durablefile.Write(path, raw, 0600); err != nil {
			return nil, err
		}
	}
	owned, err := trainingReadContext(ctx, path, trainingMaxBytes)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(owned, raw) {
		return nil, fmt.Errorf("offline input changed before handoff")
	}
	return owned, nil
}

// Caller holds s.mu. Per-row encoding both freezes nested slices/maps and
// bounds work before building a large aggregate. No fitting occurs under mu.
func offlineDatasetBytesContext(ctx context.Context, rows []LabeledBar) ([]byte, error) {
	var raw bytes.Buffer
	raw.WriteString(`{"schema":"offline-memory-dataset-v1","origin":"current_process_memory","rows":[`)
	for i, row := range rows {
		if err := workSpend(ctx, "", 0, 1); err != nil {
			return nil, err
		}
		if !trainingOHLC(row.Bar) || row.Ticker != "" && !trainingTicker(row.Ticker) || row.Target != TargetBuy && row.Target != TargetSell && row.Target != TargetHold {
			return nil, fmt.Errorf("invalid offline memory row")
		}
		encoded, err := json.Marshal(row)
		if err != nil {
			return nil, err
		}
		if len(encoded) > trainingMaxBytes-raw.Len()-3 {
			return nil, fmt.Errorf("offline memory dataset exceeds byte boundary")
		}
		if err := workSpend(ctx, "", int64(len(encoded)), 0); err != nil {
			return nil, err
		}
		if i > 0 {
			raw.WriteByte(',')
		}
		raw.Write(encoded)
	}
	raw.WriteString(`]}`)
	return raw.Bytes(), workCheck(ctx)
}

func (s *AIStrategy) offlineClassifierContext(parent context.Context, mode string, cut time.Time, diagnostic bool, cost float64, expected ...importedTrainingSelection) (out OfflineTrainingResult, cause error) {
	ctx, cancel, work, err := s.workerContext(parent)
	if err != nil {
		return out, err
	}
	defer cancel()
	_, cause = s.runWorkerResearch(ctx, work, mode, func(ctx context.Context, report *CatchUpReport) error {
		if err := s.rawHistoryReadyContext(ctx); err != nil {
			return err
		}
		if err := catchUpLock(ctx, s.mu.TryRLock); err != nil {
			return err
		}
		previous, stored := s.mdl, s.modelStorageID
		if s.storageError != "" {
			s.mu.RUnlock()
			return fmt.Errorf("training storage integrity hold; explicit recovery required")
		}
		if err := catchUpLock(ctx, previous.mu.TryRLock); err != nil {
			s.mu.RUnlock()
			return err
		}
		generation, names := previous.generation, append([]string(nil), previous.names...)
		previous.mu.RUnlock()
		memory, err := offlineDatasetBytesContext(ctx, s.dataset)
		s.mu.RUnlock()
		if err != nil {
			return err
		}
		owned, err := offlineInputContext(ctx, s.cfg, memory)
		if err != nil {
			return err
		}
		var snapshot struct {
			Schema string       `json:"schema"`
			Origin string       `json:"origin"`
			Rows   []LabeledBar `json:"rows"`
		}
		if trainingJSON(owned, &snapshot) != nil || snapshot.Schema != "offline-memory-dataset-v1" || snapshot.Origin != "current_process_memory" {
			return fmt.Errorf("invalid offline memory input")
		}
		view, err := readTrainingSnapshotContext(ctx, s.cfg)
		if err != nil {
			return err
		}
		if len(expected) > 1 || len(expected) == 1 && view.id != expected[0].Version {
			return fmt.Errorf("imported training snapshot changed before fitting")
		}
		if view.Model != stored {
			return fmt.Errorf("stored classifier changed before offline training")
		}
		// Retain the detached captured rows for the publication fence. Window
		// trimming mutates its slice, so the fitting view needs its own array.
		ds := append([]LabeledBar(nil), snapshot.Rows...)
		if mode == "offline_disk" || mode == "offline_disk_offlock" {
			ds, err = loadTrainingDatasetContext(ctx, view, cut)
			if err != nil {
				return err
			}
		}
		if len(expected) == 1 {
			selection := expected[0]
			universe := map[string]bool{}
			for _, ticker := range selection.Tickers {
				universe[ticker] = true
			}
			var available []LabeledBar
			for _, row := range ds {
				if err := workSpend(ctx, "", 0, 1); err != nil {
					return err
				}
				if !universe[row.Ticker] {
					continue
				}
				if row.LabelKnownAt.IsZero() {
					return fmt.Errorf("imported training row has unknown label availability")
				}
				if !row.Bar.Time.After(selection.AsOf) && !row.LabelKnownAt.After(selection.AsOf) {
					available = append(available, row)
				}
			}
			ds = available
		}
		latest := latestLabelObservation(ds)
		for _, row := range ds {
			if err := workCheck(ctx); err != nil {
				return err
			}
			if row.Bar.Time.After(latest) {
				latest = row.Bar.Time
			}
		}
		if latest.After(time.Now()) {
			latest = time.Now()
		}
		ds = s.trimWindow(ds, latest)
		train, val := s.splitVal(ds, latest)
		out.Validation = len(val)
		if len(train) == 0 {
			report.WorkflowComplete = true
			return workCheck(ctx)
		}
		candidate := NewTradingModel(s.cfg.Model, FeatureDim(s.cfg))
		candidate.SetStrategyNames(names)
		if err := candidate.trainContext(ctx, train, true); err != nil {
			return err
		}
		if len(val) > 0 {
			out.Evaluation, err = candidate.evaluateCandidateContext(ctx, val)
			if err != nil {
				return err
			}
			if diagnostic {
				out.Diagnostic, err = candidate.EvaluateNetContext(ctx, val, cost)
				if err != nil {
					return err
				}
			}
		}
		batch := &trainingBatch{base: view, files: copyTrainingFiles(view), requireCleanStorage: true}
		batch.beforePublish = func(ctx context.Context) error {
			equal, err := offlineDatasetEqualContext(ctx, s.dataset, snapshot.Rows) // publish owns mu
			if err != nil {
				return err
			}
			if !equal {
				return fmt.Errorf("in-memory dataset changed during offline training")
			}
			return nil
		}
		s.log("[aistrat] кандидат обучен; публикация модели")
		if err := s.publishTrainingContext(ctx, previous, generation, candidate, ds, batch); err != nil {
			return err
		}
		out.Train, out.Published = len(train), true
		report.ModelTrained, report.Published = true, true
		s.log("[aistrat] offline classifier publication committed")
		if err := s.applyOfflineAccuracyContext(ctx, out.Evaluation); err != nil {
			return err
		}
		report.WorkflowComplete = true
		return nil
	})
	return out, cause
}

func (s *AIStrategy) offlineForecastContext(parent context.Context, mode string, cut time.Time) (n int, cause error) {
	ctx, cancel, work, err := s.workerContext(parent)
	if err != nil {
		return 0, err
	}
	defer cancel()
	_, cause = s.runWorkerResearch(ctx, work, mode, func(ctx context.Context, report *CatchUpReport) error {
		n, err = s.buildForecastNetContext(ctx, filepath.Join(s.cfg.BaseDir(), "raw"), cut)
		if err != nil {
			return err
		}
		report.ForecastRetrained, report.WorkflowComplete = true, true
		return nil
	})
	return n, cause
}

func (s *AIStrategy) TrainBackfillContext(ctx context.Context) (OfflineTrainingResult, error) {
	return s.offlineClassifierContext(ctx, "offline_backfill", time.Time{}, false, 0)
}
func (s *AIStrategy) TrainBackfillNetContext(ctx context.Context, cost float64) (OfflineTrainingResult, error) {
	return s.offlineClassifierContext(ctx, "offline_backfill_net", time.Time{}, true, cost)
}
func (s *AIStrategy) RetrainFromDiskContext(ctx context.Context, cut time.Time) (OfflineTrainingResult, error) {
	return s.offlineClassifierContext(ctx, "offline_disk", cut, false, 0)
}
func (s *AIStrategy) RetrainFromDiskOffLockContext(ctx context.Context, cut time.Time) (OfflineTrainingResult, error) {
	return s.offlineClassifierContext(ctx, "offline_disk_offlock", cut, false, 0)
}
func (s *AIStrategy) TrainForecastNetContext(ctx context.Context) (int, error) {
	return s.offlineForecastContext(ctx, "offline_forecast", time.Time{})
}
func (s *AIStrategy) RetrainForecastLiveContext(ctx context.Context) (int, error) {
	cut := time.Time{}
	if s.cfg.Model.ForecastRetrainDays > 0 {
		cut = time.Now().AddDate(0, 0, -s.cfg.Model.ForecastRetrainDays)
	}
	return s.offlineForecastContext(ctx, "offline_forecast_live", cut)
}

// Merge the same decay arithmetic into a detached store and persist before the
// in-memory swap. Cancellation cannot leave a queued accuracy write behind.
func (s *AIStrategy) applyOfflineAccuracyContext(ctx context.Context, evaluation *EvalResult) error {
	if evaluation == nil || len(evaluation.PerTicker) == 0 || s.accStore == nil {
		return workCheck(ctx)
	}
	ts := s.accStore
	if err := catchUpLock(ctx, ts.persistMu.TryLock); err != nil {
		return err
	}
	defer ts.persistMu.Unlock()
	if err := catchUpLock(ctx, ts.mu.TryLock); err != nil {
		return err
	}
	defer ts.mu.Unlock()
	if ts.issue != "" {
		return ErrAccuracyIntegrity
	}
	prior, err := json.Marshal(struct {
		Schema string                   `json:"schema"`
		Origin string                   `json:"origin"`
		Stats  map[string]TickerAccStat `json:"stats"`
	}{"offline-memory-accuracy-v1", "current_process_memory", ts.stats})
	if err != nil {
		return err
	}
	if err := workSpend(ctx, "", int64(len(prior)), len(ts.stats)); err != nil {
		return err
	}
	owned, err := offlineInputContext(ctx, s.cfg, prior)
	if err != nil {
		return err
	}
	var snapshot struct {
		Schema string                   `json:"schema"`
		Origin string                   `json:"origin"`
		Stats  map[string]TickerAccStat `json:"stats"`
	}
	if trainingJSON(owned, &snapshot) != nil || snapshot.Schema != "offline-memory-accuracy-v1" || snapshot.Origin != "current_process_memory" {
		return fmt.Errorf("invalid offline accuracy input")
	}
	staged := NewTickerAccuracyStore(ts.path)
	staged.stats = snapshot.Stats
	if err := staged.MergeChecked(evaluation.PerTicker, .7); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(staged.stats, "", " ")
	if err != nil || len(raw) > accuracyMaxBytes {
		return ErrAccuracyIntegrity
	}
	if err := workSpend(ctx, ts.path, int64(len(raw)), len(evaluation.PerTicker)); err != nil {
		return err
	}
	if err := accuracySafePath(ts.path); err != nil {
		return err
	}
	if err := workCheck(ctx); err != nil {
		return err
	}
	if err := durablefile.Write(ts.path, raw, 0600); err != nil {
		return err
	}
	ts.stats, ts.seen = staged.stats, true
	ts.generation++
	return nil
}
